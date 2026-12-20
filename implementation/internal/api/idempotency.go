package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/app"
	"h2mp.local/h2mp/internal/domain"
)

const idempotencyScopeVersion = 2

// idempotencyOperation is the canonical operation identity. Concrete resource
// IDs, route template, method, query parameters, tenant and principal are all
// bound so one idempotency key cannot replay an unrelated resource's response.
type idempotencyOperation struct {
	Version     int         `json:"v"`
	TenantID    string      `json:"tenant_id"`
	PrincipalID string      `json:"principal_id"`
	Method      string      `json:"method"`
	Route       string      `json:"route"`
	Path        string      `json:"path"`
	Query       [][2]string `json:"query"`
}

// idempotencyRequest binds the request payload and operation-defining
// conditional headers to the stored response.
type idempotencyRequest struct {
	Version     int    `json:"v"`
	BodySHA256  string `json:"body_sha256"`
	IfMatch     string `json:"if_match"`
	IfNoneMatch string `json:"if_none_match"`
}

func canonicalQuery(values url.Values) [][2]string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([][2]string, 0, len(keys))
	for _, key := range keys {
		vals := append([]string(nil), values[key]...)
		sort.Strings(vals)
		for _, value := range vals {
			out = append(out, [2]string{key, value})
		}
	}
	return out
}

func canonicalJSONHash(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		// All inputs are plain strings/slices, so marshal failure is not expected.
		// Use a deterministic fallback that cannot collide silently with v2 records.
		raw = []byte(`{"hash_error":true}`)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func idempotencyOperationScope(tenantID domain.ID, principalID, method, route, concretePath string, query url.Values) string {
	return "v2:" + canonicalJSONHash(idempotencyOperation{
		Version: idempotencyScopeVersion, TenantID: string(tenantID), PrincipalID: principalID,
		Method: method, Route: route, Path: concretePath, Query: canonicalQuery(query),
	})
}

func idempotencyRequestFingerprint(body []byte, ifMatch, ifNoneMatch string) string {
	bodySum := sha256.Sum256(body)
	return "v2:" + canonicalJSONHash(idempotencyRequest{
		Version: idempotencyScopeVersion, BodySHA256: hex.EncodeToString(bodySum[:]),
		IfMatch: strings.TrimSpace(ifMatch), IfNoneMatch: strings.TrimSpace(ifNoneMatch),
	})
}

type keyedMutexEntry struct {
	mu   sync.Mutex
	refs int
}

// keyedMutex serializes idempotent operations per canonical scope+key within
// this process. Different resources/queries/tenants/principals map to distinct
// keys and are not serialized against each other. Cross-process serialization
// is provided by the pending row in the idempotency store.
type keyedMutex struct {
	mu    sync.Mutex
	locks map[string]*keyedMutexEntry
}

func (k *keyedMutex) lock(key string) func() {
	k.mu.Lock()
	if k.locks == nil {
		k.locks = make(map[string]*keyedMutexEntry)
	}
	entry := k.locks[key]
	if entry == nil {
		entry = &keyedMutexEntry{}
		k.locks[key] = entry
	}
	entry.refs++
	k.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		k.mu.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(k.locks, key)
		}
		k.mu.Unlock()
	}
}

func (h *Handler) serveIdempotent(w http.ResponseWriter, r *http.Request, rt *route, principal *app.Principal, key string) {
	if len(key) > app.MaxIdempotencyKeyLength {
		h.writeProblem(w, r, domain.ValidationError("Idempotency-Key", "must be at most %d characters", app.MaxIdempotencyKeyLength))
		return
	}
	for _, ch := range key {
		if ch < 0x21 || ch > 0x7e {
			h.writeProblem(w, r, domain.ValidationError("Idempotency-Key", "contains invalid characters"))
			return
		}
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		h.writeProblem(w, r, err)
		return
	}
	principalKey := principalID(principal)
	endpointScope := idempotencyOperationScope(scope.TenantID, principalKey, rt.Method, rt.Path, r.URL.EscapedPath(), r.URL.Query())
	requestHash := idempotencyRequestFingerprint(bodyFromContext(r.Context()), r.Header.Get("If-Match"), r.Header.Get("If-None-Match"))

	unlock := h.idemLocks.lock(endpointScope + "\x00" + key)
	defer unlock()

	deadline := time.Now().Add(2 * time.Second)
	for {
		record, lookupErr := h.svc.LookupIdempotency(r.Context(), scope, principalKey, endpointScope, key)
		if lookupErr == nil {
			if !h.cfg.Clock.Now().UTC().Before(record.ExpiresAt) {
				if record.ResponseStatus == nil {
					// Stale pending reservation: release it and try to claim again.
					_ = h.svc.ReleaseIdempotency(r.Context(), scope, principalKey, endpointScope, key)
					continue
				}
				writeProblemCode(w, r, domain.ProblemIdempotencyConflict, "idempotency key has expired")
				return
			}
			if record.RequestHash != requestHash {
				writeProblemCode(w, r, domain.ProblemIdempotencyConflict, "idempotency key was used with a different request")
				return
			}
			if record.ResponseStatus != nil {
				h.replayIdempotent(w, record)
				return
			}
			// Another process has claimed this operation. Wait for completion
			// (in-process requests are already serialized by the keyed mutex).
			if time.Now().After(deadline) {
				writeProblemCode(w, r, domain.ProblemIdempotencyConflict, "idempotent operation is still in progress")
				return
			}
			select {
			case <-r.Context().Done():
				h.writeProblem(w, r, domain.NewError(domain.ProblemServiceUnavailable, "request canceled while waiting for idempotent operation"))
				return
			case <-time.After(15 * time.Millisecond):
				continue
			}
		}
		if !domain.IsCode(lookupErr, domain.ProblemNotFound) {
			h.writeProblem(w, r, lookupErr)
			return
		}
		if _, claimErr := h.svc.ClaimIdempotency(r.Context(), scope, principalKey, endpointScope, key, requestHash); claimErr != nil {
			if domain.IsCode(claimErr, domain.ProblemConflict) {
				if time.Now().After(deadline) {
					writeProblemCode(w, r, domain.ProblemIdempotencyConflict, "idempotent operation is still in progress")
					return
				}
				time.Sleep(10 * time.Millisecond)
				continue
			}
			h.writeProblem(w, r, claimErr)
			return
		}
		break
	}

	capture := newCaptureWriter()
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				_ = h.svc.ReleaseIdempotency(r.Context(), scope, principalKey, endpointScope, key)
				panic(rec)
			}
		}()
		rt.Handler(capture, r)
	}()
	if capture.status == 0 {
		capture.status = http.StatusOK
	}
	if capture.status >= 200 && capture.status < 300 {
		bodyCopy := append([]byte(nil), capture.body.Bytes()...)
		if err := h.svc.CompleteIdempotency(r.Context(), scope, principalKey, endpointScope, key, requestHash, capture.status, bodyCopy); err != nil {
			_ = h.svc.ReleaseIdempotency(r.Context(), scope, principalKey, endpointScope, key)
			h.writeProblem(w, r, domain.NewError(domain.ProblemInternalError, "failed to persist idempotency response"))
			return
		}
	} else {
		// Validation/authorization/conflict responses are not replay records.
		_ = h.svc.ReleaseIdempotency(r.Context(), scope, principalKey, endpointScope, key)
	}
	for k, values := range capture.header {
		for _, v := range values {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(capture.status)
	_, _ = w.Write(capture.body.Bytes())
}
