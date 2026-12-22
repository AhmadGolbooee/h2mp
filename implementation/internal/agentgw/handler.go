package agentgw

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

const agentEndpointScope = "agent.v1"

type result struct {
	status      int
	contentType string
	body        []byte
	replayed    bool
}

func jsonResult(status int, value any) result {
	body, err := json.Marshal(value)
	if err != nil {
		return problemResult(http.StatusInternalServerError, agentproto.ProblemInternal, "internal error", "")
	}
	return result{status: status, contentType: "application/json; charset=utf-8", body: body}
}

func problemResult(status int, code, detail, requestID string) result {
	body, _ := json.Marshal(agentproto.Problem{Code: code, Detail: detail, RequestID: requestID, Status: status})
	return result{status: status, contentType: "application/problem+json", body: body}
}

type parsedRoute struct {
	name   string
	taskID domain.ID
}

func parseRoute(method, path string) (parsedRoute, result, bool) {
	var route parsedRoute
	known := false
	requiredMethod := http.MethodPost
	switch path {
	case "/agent/v1/heartbeat":
		route.name = "heartbeat"
		known = true
	case "/agent/v1/channel/poll":
		route.name = "poll"
		known = true
	case "/agent/v1/accounting/targets":
		route.name = "accounting-targets"
		requiredMethod = http.MethodGet
		known = true
	case "/agent/v1/usage":
		route.name = "usage"
		known = true
	default:
		const prefix = "/agent/v1/operations/"
		const desiredPrefix = "/agent/v1/desired-state/"
		if strings.HasPrefix(path, prefix) {
			rest := strings.TrimPrefix(path, prefix)
			parts := strings.Split(rest, "/")
			if len(parts) == 2 && (parts[1] == "ack" || parts[1] == "result") {
				id, err := domain.ParseID(parts[0])
				if err != nil {
					return route, problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "invalid task id", ""), false
				}
				route.name = parts[1]
				route.taskID = id
				known = true
			}
		} else if strings.HasPrefix(path, desiredPrefix) {
			rest := strings.TrimPrefix(path, desiredPrefix)
			if rest != "" && !strings.Contains(rest, "/") {
				id, err := domain.ParseID(rest)
				if err != nil {
					return route, problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "invalid instance id", ""), false
				}
				route.name = "desired-state"
				route.taskID = id
				requiredMethod = http.MethodGet
				known = true
			}
		}
	}
	if !known {
		return route, problemResult(http.StatusNotFound, agentproto.ProblemNotFound, "endpoint not found", ""), false
	}
	if method != requiredMethod {
		return route, problemResult(http.StatusMethodNotAllowed, agentproto.ProblemMethodNotAllowed, "method not allowed", ""), false
	}
	return route, result{}, true
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	reqID := strings.TrimSpace(r.Header.Get(agentproto.HeaderRequestID))
	if !agentproto.ValidateRequestID(reqID) {
		reqID = ""
	}
	res := s.process(r, reqID)
	w.Header().Set("Content-Type", res.contentType)
	if reqID != "" {
		w.Header().Set("X-Request-Id", reqID)
	}
	if res.replayed {
		w.Header().Set("X-H2MP-Replayed", "true")
	}
	w.WriteHeader(res.status)
	_, _ = w.Write(res.body)
	path := r.URL.Path
	if len(path) > 128 {
		path = "[invalid]"
	}
	s.logger.Info("agentgw_request", "request_id", reqID, "method", r.Method, "path", path, "status", res.status, "duration_ms", time.Since(start).Milliseconds())
}

func (s *Server) process(r *http.Request, reqID string) result {
	// 1. Peer credentials are checked before any request body is interpreted.
	conn, _ := r.Context().Value(connContextKey{}).(net.Conn)
	if conn == nil {
		return problemResult(http.StatusForbidden, agentproto.ProblemPermissionDenied, "peer credentials unavailable", reqID)
	}
	uid, gid, allowed := s.peerAllowed(conn)
	if !allowed {
		s.logger.Info("agentgw_peer_denied", "uid", uid, "gid", gid)
		return problemResult(http.StatusForbidden, agentproto.ProblemPermissionDenied, "peer credentials not allowed", reqID)
	}
	// 2. Route and method.
	route, early, ok := parseRoute(r.Method, r.URL.Path)
	if !ok {
		early = withRequestID(early, reqID)
		return early
	}
	// 3. Request integrity headers.
	if reqID == "" {
		return problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "invalid request id", "")
	}
	tsRaw := strings.TrimSpace(r.Header.Get(agentproto.HeaderTimestamp))
	if tsRaw == "" {
		return problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "timestamp header required", reqID)
	}
	ts, err := time.Parse(time.RFC3339Nano, tsRaw)
	if err != nil {
		return problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "invalid timestamp", reqID)
	}
	if d := s.now().Sub(ts); d > agentproto.MaxSkew || d < -agentproto.MaxSkew {
		return problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "timestamp skew exceeded", reqID)
	}
	// 4. Content type and bounded body (read-only GET routes carry no body).
	var body []byte
	readOnlyGET := route.name == "desired-state" || route.name == "accounting-targets"
	if !readOnlyGET {
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			return problemResult(http.StatusUnsupportedMediaType, agentproto.ProblemInvalidRequest, "application/json required", reqID)
		}
		body, err = io.ReadAll(io.LimitReader(r.Body, agentproto.MaxBodyBytes+1))
		if err != nil {
			return problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "request body unreadable", reqID)
		}
		if len(body) > agentproto.MaxBodyBytes {
			return problemResult(http.StatusRequestEntityTooLarge, agentproto.ProblemPayloadTooLarge, "request body exceeds limit", reqID)
		}
	}
	// 5. Strict decode per route.
	var hbReq agentproto.HeartbeatRequest
	var pollReq agentproto.PollRequest
	var ackReq agentproto.AckRequest
	var resultReq agentproto.ResultRequest
	var usageReq agentproto.UsageUploadRequest
	switch route.name {
	case "desired-state":
		// GET with query generation; no JSON body.
	case "accounting-targets":
		// GET with no query parameters and no JSON body.
	case "usage":
		if err := agentproto.DecodeStrict(body, &usageReq, 8); err != nil {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid usage body", reqID)
		}
	case "heartbeat":
		if err := agentproto.DecodeStrict(body, &hbReq, 8); err != nil {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid heartbeat body", reqID)
		}
		if !agentproto.ValidateProtocol(hbReq.ProtocolVersion) {
			return problemResult(http.StatusUpgradeRequired, agentproto.ProblemProtocolMismatch, "unsupported protocol version", reqID)
		}
		if strings.TrimSpace(hbReq.AgentVersion) == "" || len(hbReq.AgentVersion) > 64 || hbReq.Sequence < 0 {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid heartbeat fields", reqID)
		}
		if hbReq.Host != nil {
			for _, value := range []string{hbReq.Host.OS, hbReq.Host.Arch, hbReq.Host.Kernel} {
				if len(value) > 64 || strings.ContainsAny(value, "\x00\r\n") {
					return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid host fields", reqID)
				}
			}
		}
	case "poll":
		if err := agentproto.DecodeStrict(body, &pollReq, 8); err != nil {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid poll body", reqID)
		}
	case "ack":
		if err := agentproto.DecodeStrict(body, &ackReq, 8); err != nil {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid ack body", reqID)
		}
	case "result":
		if err := agentproto.DecodeStrict(body, &resultReq, agentproto.MaxTaskPayloadDepth); err != nil {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid result body", reqID)
		}
	default:
		return problemResult(http.StatusNotFound, agentproto.ProblemNotFound, "endpoint not found", reqID)
	}
	// 6. Identity binding (Mode A local identity bootstrapped by heartbeat).
	var hbPtr *agentproto.HeartbeatRequest
	if route.name == "heartbeat" {
		hbPtr = &hbReq
	}
	scope, identity, err := s.ensureIdentity(r.Context(), hbPtr)
	if err != nil {
		return s.mapError(err, reqID)
	}
	headerAgentID := strings.TrimSpace(r.Header.Get(agentproto.HeaderAgentID))
	if route.name == "heartbeat" {
		if headerAgentID != "" && headerAgentID != string(identity.AgentID) {
			return problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "agent identity mismatch", reqID)
		}
	} else {
		if headerAgentID == "" || headerAgentID != string(identity.AgentID) {
			return problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "agent identity required", reqID)
		}
	}
	// 7. Replay protection via existing idempotency_keys table (no schema change).
	// Read-only desired-state responses carry write-only secrets and are never
	// persisted in idempotency_keys; they still require peercred/headers/identity.
	principal := "agent:" + string(identity.AgentID)
	requestHash := agentproto.RequestHash(r.Method, r.URL.Path, body)
	ctx := ops.WithRequestID(r.Context(), reqID)
	if !readOnlyGET {
		replay, replayResult, replayErr := s.claimReplay(ctx, scope, principal, reqID, requestHash)
		if replayErr != nil {
			return s.mapError(replayErr, reqID)
		}
		if replay {
			return replayResult
		}
	}
	// 8. Execute the typed endpoint.
	var res result
	switch route.name {
	case "desired-state":
		query := r.URL.Query()
		for key := range query {
			if key != "generation" {
				res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "unsupported query parameter", reqID)
				break
			}
		}
		if res.status != 0 {
			break
		}
		generation := int64(0)
		if raw := strings.TrimSpace(query.Get("generation")); raw != "" {
			parsed, parseErr := strconv.ParseInt(raw, 10, 64)
			if parseErr != nil || parsed < 0 {
				res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid generation", reqID)
				break
			}
			generation = parsed
		}
		if s.cfg.DesiredState == nil {
			res = problemResult(http.StatusServiceUnavailable, agentproto.ProblemTemporarilyUnavail, "desired state provider unavailable", reqID)
			break
		}
		desired, desiredErr := s.cfg.DesiredState.DesiredState(ctx, scope, route.taskID, generation)
		if desiredErr != nil {
			res = s.mapError(desiredErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, desired)
		if len(res.body) > agentproto.MaxBodyBytes {
			res = problemResult(http.StatusInternalServerError, agentproto.ProblemInternal, "desired state exceeds transport bound", reqID)
		}
	case "accounting-targets":
		if len(r.URL.RawQuery) != 0 {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "unsupported query parameter", reqID)
			break
		}
		if s.cfg.AccountingTargets == nil {
			res = problemResult(http.StatusServiceUnavailable, agentproto.ProblemTemporarilyUnavail, "accounting targets provider unavailable", reqID)
			break
		}
		targets, targetsErr := s.cfg.AccountingTargets.BuildAccountingTargets(ctx, scope)
		if targetsErr != nil {
			res = s.mapError(targetsErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, targets)
		if len(res.body) > agentproto.MaxBodyBytes {
			res = problemResult(http.StatusInternalServerError, agentproto.ProblemInternal, "accounting targets exceed transport bound", reqID)
		}
	case "usage":
		if s.cfg.Usage == nil {
			res = problemResult(http.StatusServiceUnavailable, agentproto.ProblemTemporarilyUnavail, "usage ingestion unavailable", reqID)
			break
		}
		usageResp, usageErr := s.cfg.Usage.IngestUsageBatch(ctx, scope, identity, usageReq)
		if usageErr != nil {
			res = s.mapError(usageErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, usageResp)
	case "heartbeat":
		updated, hbErr := s.cfg.Engine.Heartbeat(ctx, scope, identity, hbReq)
		if hbErr != nil {
			res = s.mapError(hbErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, agentproto.HeartbeatResponse{
			ServerTime: s.now(), NextHeartbeatSeconds: 15, ProtocolVersion: agentproto.ProtocolVersion,
			AgentID: string(updated.AgentID), ServerID: string(updated.ServerID), TenantID: string(updated.TenantID),
			Config: &agentproto.RuntimeConfig{PollTimeoutSeconds: s.cfg.Engine.MaxPollWaitSeconds(), MaxPollItems: s.cfg.Engine.MaxPollItems()},
		})
	case "poll":
		if pollReq.WaitSeconds < 0 || pollReq.WaitSeconds > agentprotoMaxPollWait(s) {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "wait_seconds out of range", reqID)
			break
		}
		if pollReq.MaxItems < 0 || pollReq.MaxItems > 20 {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "max_items out of range", reqID)
			break
		}
		if !s.acquirePoll(string(identity.AgentID)) {
			res = problemResult(http.StatusTooManyRequests, agentproto.ProblemTooManyPolls, "too many concurrent polls", reqID)
			break
		}
		assignments, pollErr := s.cfg.Engine.Poll(ctx, scope, identity, time.Duration(pollReq.WaitSeconds)*time.Second, pollReq.MaxItems)
		s.releasePoll(string(identity.AgentID))
		if pollErr != nil {
			res = s.mapError(pollErr, reqID)
			break
		}
		if assignments == nil {
			assignments = []agentproto.Assignment{}
		}
		res = jsonResult(http.StatusOK, agentproto.PollResponse{Assignments: assignments, ServerTime: s.now()})
	case "ack":
		if ackReq.Attempt < 1 || ackReq.LeaseID == "" || len(ackReq.LeaseID) > 128 {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid ack fields", reqID)
			break
		}
		ack, ackErr := s.cfg.Engine.Ack(ctx, scope, identity, route.taskID, ackReq.Attempt, ackReq.LeaseID)
		if ackErr != nil {
			res = s.mapError(ackErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, ack)
	case "result":
		if resultReq.Attempt < 1 || resultReq.LeaseID == "" || len(resultReq.LeaseID) > 128 {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid result fields", reqID)
			break
		}
		if resultReq.Success && (resultReq.ErrorClass != "" || resultReq.ErrorCode != "" || resultReq.ErrorMessage != "") {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "success result cannot carry error fields", reqID)
			break
		}
		if !resultReq.Success && !agentproto.ValidErrorClass(resultReq.ErrorClass) {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid error class", reqID)
			break
		}
		out, resErr := s.cfg.Engine.ReportResult(ctx, scope, identity, ops.ResultInput{
			TaskID: route.taskID, Attempt: resultReq.Attempt, LeaseID: resultReq.LeaseID,
			Success: resultReq.Success, Result: resultReq.Result, ErrorClass: resultReq.ErrorClass,
			ErrorCode: resultReq.ErrorCode, ErrorMessage: resultReq.ErrorMessage,
		})
		if resErr != nil {
			res = s.mapError(resErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, out)
	}
	// 9. Complete or release the replay reservation. 5xx responses are not
	// cached so transient failures can be retried with a fresh request id.
	if readOnlyGET {
		return res
	}
	if res.status >= 500 {
		_ = s.cfg.Store.Idempotency().DeletePending(ctx, scope, principal, agentEndpointScope, reqID)
	} else if err := s.cfg.Store.Idempotency().Complete(ctx, scope, principal, agentEndpointScope, reqID, requestHash, res.status, res.body); err != nil {
		s.logger.Error("agentgw_replay_complete_failed", "request_id", reqID)
	}
	return res
}

func agentprotoMaxPollWait(s *Server) int { return s.cfg.Engine.MaxPollWaitSeconds() }

func withRequestID(res result, reqID string) result {
	if res.status >= 400 && reqID != "" {
		var p agentproto.Problem
		if json.Unmarshal(res.body, &p) == nil {
			p.RequestID = reqID
			body, _ := json.Marshal(p)
			res.body = body
		}
	}
	return res
}

func (s *Server) claimReplay(ctx context.Context, scope domain.TenantScope, principal, reqID, requestHash string) (bool, result, error) {
	record, err := s.cfg.Store.Idempotency().Get(ctx, scope, principal, agentEndpointScope, reqID)
	if err == nil {
		return replayResultFor(record, requestHash, reqID)
	}
	if !domain.IsCode(err, domain.ProblemNotFound) {
		return false, result{}, err
	}
	id, err := s.nextID()
	if err != nil {
		return false, result{}, err
	}
	now := s.now()
	record = domain.IdempotencyRecord{
		ID: id, TenantID: scope.TenantID, PrincipalID: principal, EndpointScope: agentEndpointScope,
		Key: reqID, RequestHash: requestHash, CreatedAt: now, ExpiresAt: now.Add(agentproto.MaxReplayRetention),
	}
	if err := s.cfg.Store.Idempotency().Insert(ctx, record); err != nil {
		if domain.IsCode(err, domain.ProblemConflict) || domain.IsCode(err, domain.ProblemConstraintViolation) {
			existing, getErr := s.cfg.Store.Idempotency().Get(ctx, scope, principal, agentEndpointScope, reqID)
			if getErr != nil {
				return false, result{}, getErr
			}
			return replayResultFor(existing, requestHash, reqID)
		}
		return false, result{}, err
	}
	return false, result{}, nil
}

func replayResultFor(record domain.IdempotencyRecord, requestHash, reqID string) (bool, result, error) {
	if record.RequestHash != requestHash {
		return true, problemResult(http.StatusConflict, agentproto.ProblemReplay, "request id reused with a different request", reqID), nil
	}
	if record.ResponseStatus == nil {
		return true, problemResult(http.StatusConflict, agentproto.ProblemReplay, "request replay is already in progress", reqID), nil
	}
	status := *record.ResponseStatus
	contentType := "application/json; charset=utf-8"
	if status >= 400 {
		contentType = "application/problem+json"
	}
	body := record.ResponseBody
	if len(body) == 0 {
		body = []byte(`{}`)
	}
	return true, result{status: status, contentType: contentType, body: body, replayed: true}, nil
}

// mapError converts typed domain errors into safe closed agent problems.
func (s *Server) mapError(err error, reqID string) result {
	var typed *domain.Error
	if errors.As(err, &typed) {
		code := string(typed.Code)
		status := statusForAgentCode(code)
		detail := typed.Message
		if status >= 500 {
			detail = "internal error"
			s.logger.Error("agentgw_internal_error", "request_id", reqID, "code", code)
		}
		return problemResult(status, code, detail, reqID)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return problemResult(http.StatusServiceUnavailable, agentproto.ProblemTemporarilyUnavail, "request canceled", reqID)
	}
	s.logger.Error("agentgw_internal_error", "request_id", reqID, "code", agentproto.ProblemInternal)
	return problemResult(http.StatusInternalServerError, agentproto.ProblemInternal, "internal error", reqID)
}

func statusForAgentCode(code string) int {
	switch code {
	case agentproto.ProblemInvalidRequest, agentproto.ProblemSchemaInvalid, string(domain.ProblemValidationFailed):
		return http.StatusBadRequest
	case agentproto.ProblemAgentUnauthenticated, string(domain.ProblemUnauthenticated):
		return http.StatusUnauthorized
	case agentproto.ProblemPermissionDenied, string(domain.ProblemForbidden):
		return http.StatusForbidden
	case agentproto.ProblemNotFound, agentproto.ProblemUnknownTask:
		return http.StatusNotFound
	case agentproto.ProblemLeaseMismatch, agentproto.ProblemDuplicateResult, agentproto.ProblemTaskTerminal,
		agentproto.ProblemReplay, string(domain.ProblemConflict), string(domain.ProblemIdempotencyConflict),
		string(domain.ProblemConstraintViolation):
		return http.StatusConflict
	case agentproto.ProblemLeaseExpired:
		return http.StatusGone
	case agentproto.ProblemPayloadTooLarge:
		return http.StatusRequestEntityTooLarge
	case agentproto.ProblemTooManyPolls:
		return http.StatusTooManyRequests
	case agentproto.ProblemProtocolMismatch:
		return http.StatusUpgradeRequired
	case agentproto.ProblemTemporarilyUnavail, string(domain.ProblemServiceUnavailable):
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}
