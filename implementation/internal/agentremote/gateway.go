package agentremote

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/logging"
	"h2mp.local/h2mp/internal/ops"
	"h2mp.local/h2mp/internal/store"
)

const remoteEndpointScope = "agent.v1"

type DesiredStateProvider interface {
	DesiredStateForAgent(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, instanceID domain.ID, generation int64) (agentproto.DesiredStateResponse, error)
}

type AccountingTargetsProvider interface {
	BuildAccountingTargetsForAgent(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent) (agentproto.AccountingTargetsResponse, error)
}

type UsageIngest interface {
	IngestUsageBatch(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, req agentproto.UsageUploadRequest) (agentproto.UsageUploadResponse, error)
}

type AuthdStateProvider interface {
	BuildAuthdStateForServer(ctx context.Context, serverID domain.ID) (authd.AuthdState, error)
}

// BackupKeyProvider releases a wrapped node-backup key only to the owning
// Agent over mTLS. Implementations must verify tenant/server binding and that
// the referenced backup belongs to that server.
type BackupKeyProvider interface {
	BackupKeyForAgent(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, backupID domain.ID) (agentproto.BackupKeyResponse, error)
}

// UpdateArtifactProvider returns a verified signed Agent update archive to an
// authenticated Agent in the same tenant. Artifacts are public signed bundles;
// they are still delivered only over mTLS.
type UpdateArtifactProvider interface {
	UpdateArtifactForAgent(ctx context.Context, scope domain.TenantScope, identity domain.LocalAgent, updateID domain.ID) ([]byte, string, error)
}

// Config configures the remote mTLS /agent/v1 gateway.
type Config struct {
	Store             store.Store
	Engine            *ops.Engine
	Clock             domain.Clock
	IDs               domain.IDGenerator
	CA                *CA
	HashToken         func(string) string
	DesiredState      DesiredStateProvider
	AccountingTargets AccountingTargetsProvider
	Usage             UsageIngest
	AuthdState        AuthdStateProvider
	BackupKeys        BackupKeyProvider
	UpdateArtifacts   UpdateArtifactProvider
	Logger            logging.Logger
	MaxPollsPerAgent  int
	CertificateTTL    time.Duration
	RotationOverlap   time.Duration
	HeartbeatInterval int
	MaxPollItems      int
}

type Gateway struct {
	cfg        Config
	logger     logging.Logger
	pollMu     sync.Mutex
	activePoll map[string]int
}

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

func NewGateway(cfg Config) (*Gateway, error) {
	if cfg.Store == nil {
		return nil, errors.New("agentremote: store is required")
	}
	if cfg.Engine == nil {
		return nil, errors.New("agentremote: operations engine is required")
	}
	if cfg.CA == nil {
		return nil, errors.New("agentremote: Agent CA is required")
	}
	if cfg.HashToken == nil {
		return nil, errors.New("agentremote: token hash function is required")
	}
	if cfg.Clock == nil {
		cfg.Clock = domain.SystemClock{}
	}
	if cfg.IDs == nil {
		cfg.IDs = domain.NewIDGenerator(cfg.Clock)
	}
	if cfg.MaxPollsPerAgent <= 0 || cfg.MaxPollsPerAgent > 8 {
		cfg.MaxPollsPerAgent = 2
	}
	if cfg.CertificateTTL <= 0 || cfg.CertificateTTL > MaxCertificateTTL {
		cfg.CertificateTTL = DefaultCertificateTTL
	}
	if cfg.RotationOverlap <= 0 || cfg.RotationOverlap > DefaultRotationOverlap {
		cfg.RotationOverlap = DefaultRotationOverlap
	}
	if cfg.HeartbeatInterval < 5 || cfg.HeartbeatInterval > 300 {
		cfg.HeartbeatInterval = 15
	}
	if cfg.MaxPollItems <= 0 || cfg.MaxPollItems > 20 {
		cfg.MaxPollItems = ops.DefaultMaxPollItems
	}
	if cfg.Logger == nil {
		var err error
		cfg.Logger, err = logging.New(io.Discard, logging.Options{Service: "h2mp-server"})
		if err != nil {
			return nil, err
		}
	}
	return &Gateway{cfg: cfg, logger: cfg.Logger, activePoll: make(map[string]int)}, nil
}

func (g *Gateway) now() time.Time { return g.cfg.Clock.Now().UTC() }

func (g *Gateway) nextID() (domain.ID, error) { return g.cfg.IDs.NewID() }

type parsedRoute struct {
	name   string
	taskID domain.ID
}

func parseRoute(method, path string) (parsedRoute, result, bool) {
	var route parsedRoute
	known := false
	requiredMethod := http.MethodPost
	switch path {
	case "/agent/v1/enroll":
		route.name = "enroll"
		known = true
	case "/agent/v1/heartbeat":
		route.name = "heartbeat"
		known = true
	case "/agent/v1/channel/poll":
		route.name = "poll"
		known = true
	case "/agent/v1/credentials/rotate":
		route.name = "rotate"
		known = true
	case "/agent/v1/accounting/targets":
		route.name = "accounting-targets"
		requiredMethod = http.MethodGet
		known = true
	case "/agent/v1/authd/state":
		route.name = "authd-state"
		requiredMethod = http.MethodGet
		known = true
	case "/agent/v1/usage":
		route.name = "usage"
		known = true
	default:
		const opsPrefix = "/agent/v1/operations/"
		const desiredPrefix = "/agent/v1/desired-state/"
		const backupsPrefix = "/agent/v1/backups/"
		const updatesPrefix = "/agent/v1/updates/"
		if strings.HasPrefix(path, backupsPrefix) {
			rest := strings.TrimPrefix(path, backupsPrefix)
			parts := strings.Split(rest, "/")
			if len(parts) == 2 && parts[1] == "key" {
				id, err := domain.ParseID(parts[0])
				if err != nil {
					return route, problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "invalid backup id", ""), false
				}
				route.name = "backup-key"
				route.taskID = id
				requiredMethod = http.MethodGet
				known = true
			}
		} else if strings.HasPrefix(path, updatesPrefix) {
			rest := strings.TrimPrefix(path, updatesPrefix)
			parts := strings.Split(rest, "/")
			if len(parts) == 2 && parts[1] == "artifact" {
				id, err := domain.ParseID(parts[0])
				if err != nil {
					return route, problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "invalid update id", ""), false
				}
				route.name = "update-artifact"
				route.taskID = id
				requiredMethod = http.MethodGet
				known = true
			}
		} else if strings.HasPrefix(path, opsPrefix) {
			rest := strings.TrimPrefix(path, opsPrefix)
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

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	reqID := strings.TrimSpace(r.Header.Get(agentproto.HeaderRequestID))
	if !agentproto.ValidateRequestID(reqID) {
		reqID = ""
	}
	res := g.process(r, reqID)
	w.Header().Set("Content-Type", res.contentType)
	w.Header().Set("Cache-Control", "no-store")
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
	g.logger.Info("agentgw_remote_request", "request_id", reqID, "method", r.Method, "path", path, "status", res.status, "duration_ms", time.Since(start).Milliseconds())
}

type authIdentity struct {
	Scope       domain.TenantScope
	Identity    domain.LocalAgent
	Credential  domain.ServerCredential
	Binding     CertificateBinding
	Fingerprint string
}

func (g *Gateway) authenticate(r *http.Request) (authIdentity, *result) {
	var out authIdentity
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "client certificate required", "")
		return out, &res
	}
	cert := r.TLS.PeerCertificates[0]
	binding, err := g.cfg.CA.VerifyClientCertificate(cert, g.now())
	if err != nil {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "client certificate rejected", "")
		return out, &res
	}
	scope, err := domain.NewTenantScope(binding.TenantID)
	if err != nil {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "client certificate rejected", "")
		return out, &res
	}
	tenant, err := g.cfg.Store.Tenants().Get(r.Context(), binding.TenantID)
	if err != nil || tenant.Status != domain.TenantActive {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "tenant unavailable", "")
		return out, &res
	}
	server, err := g.cfg.Store.Servers().Get(r.Context(), scope, binding.ServerID)
	if err != nil {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "node unavailable", "")
		return out, &res
	}
	if server.Status == domain.ServerRevoked || server.RevokedAt != nil || server.DecommissionedAt != nil {
		res := problemResult(http.StatusForbidden, agentproto.ProblemServerRevoked, "node is revoked", "")
		return out, &res
	}
	if server.Kind != domain.ServerKindRemote {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "client certificate rejected", "")
		return out, &res
	}
	fingerprint := FingerprintSHA256(cert)
	cred, err := g.cfg.Store.AgentCredentials().GetByFingerprint(r.Context(), scope, fingerprint)
	if err != nil || cred.Kind != domain.ServerCredentialClientCert || cred.AgentID == nil {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "credential unknown", "")
		return out, &res
	}
	now := g.now()
	if cred.RevokedAt != nil {
		res := problemResult(http.StatusForbidden, agentproto.ProblemCertRevoked, "credential revoked", "")
		return out, &res
	}
	if cred.ExpiresAt == nil || !now.Before(*cred.ExpiresAt) || (cred.NotBefore != nil && now.Before(*cred.NotBefore)) {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "credential expired", "")
		return out, &res
	}
	if cred.ServerID != binding.ServerID || *cred.AgentID != binding.AgentID || cred.CertFingerprintSHA256 == nil || !strings.EqualFold(*cred.CertFingerprintSHA256, fingerprint) {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "credential binding mismatch", "")
		return out, &res
	}
	if cred.CertSerial == nil || !strings.EqualFold(strings.TrimSpace(*cred.CertSerial), cert.SerialNumber.Text(16)) {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "credential serial mismatch", "")
		return out, &res
	}
	identity, err := g.cfg.Store.LocalAgents().GetAgent(r.Context(), scope, binding.AgentID)
	if err != nil || identity.ServerID != binding.ServerID || identity.TenantID != binding.TenantID {
		res := problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "agent identity unavailable", "")
		return out, &res
	}
	if err := g.cfg.Store.AgentCredentials().MarkUsed(r.Context(), scope, cred.ID, now); err != nil {
		// Last-used bookkeeping is best effort; authorization checks above are authoritative.
		g.logger.Info("agentgw_remote_last_used_failed", "agent_id", string(identity.AgentID))
	}
	return authIdentity{Scope: scope, Identity: identity, Credential: cred, Binding: binding, Fingerprint: fingerprint}, nil
}

func (g *Gateway) process(r *http.Request, reqID string) result {
	if r.TLS == nil {
		return problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "TLS required", reqID)
	}
	route, early, ok := parseRoute(r.Method, r.URL.Path)
	if !ok {
		return withRequestID(early, reqID)
	}
	if route.name == "enroll" {
		return g.handleEnroll(r, reqID)
	}
	auth, authErr := g.authenticate(r)
	if authErr != nil {
		return withRequestID(*authErr, reqID)
	}
	if reqID == "" {
		return problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "invalid request id", "")
	}
	headerAgentID := strings.TrimSpace(r.Header.Get(agentproto.HeaderAgentID))
	if route.name == "heartbeat" {
		// First remote heartbeat bootstraps the Agent's local identity; the
		// mTLS certificate is authoritative. Subsequent heartbeats must match.
		if headerAgentID != "" && headerAgentID != string(auth.Identity.AgentID) {
			return problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "agent identity mismatch", reqID)
		}
	} else if headerAgentID == "" || headerAgentID != string(auth.Identity.AgentID) {
		return problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "agent identity required", reqID)
	}
	tsRaw := strings.TrimSpace(r.Header.Get(agentproto.HeaderTimestamp))
	if tsRaw == "" {
		return problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "timestamp header required", reqID)
	}
	ts, err := time.Parse(time.RFC3339Nano, tsRaw)
	if err != nil {
		return problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "invalid timestamp", reqID)
	}
	if d := g.now().Sub(ts); d > agentproto.MaxSkew || d < -agentproto.MaxSkew {
		return problemResult(http.StatusUnauthorized, agentproto.ProblemAgentUnauthenticated, "timestamp skew exceeded", reqID)
	}
	readOnlyGET := route.name == "desired-state" || route.name == "accounting-targets" || route.name == "authd-state" || route.name == "backup-key" || route.name == "update-artifact"
	var body []byte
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
	var hbReq agentproto.HeartbeatRequest
	var pollReq agentproto.PollRequest
	var ackReq agentproto.AckRequest
	var resultReq agentproto.ResultRequest
	var usageReq agentproto.UsageUploadRequest
	var rotateReq agentproto.RotateCredentialRequest
	switch route.name {
	case "heartbeat":
		if err := agentproto.DecodeStrict(body, &hbReq, 8); err != nil {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid heartbeat body", reqID)
		}
		if !agentproto.ValidateProtocol(hbReq.ProtocolVersion) {
			return problemResult(http.StatusUpgradeRequired, agentproto.ProblemProtocolMismatch, "unsupported protocol version", reqID)
		}
		if strings.TrimSpace(hbReq.AgentVersion) == "" || len(hbReq.AgentVersion) > 64 || hbReq.Sequence < 0 || len(hbReq.Capabilities) > 32 {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid heartbeat fields", reqID)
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
	case "usage":
		if err := agentproto.DecodeStrict(body, &usageReq, 8); err != nil {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid usage body", reqID)
		}
	case "rotate":
		if err := agentproto.DecodeStrict(body, &rotateReq, 8); err != nil {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid rotation body", reqID)
		}
	case "backup-key", "update-artifact":
		if len(r.URL.RawQuery) > 0 {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "unsupported query parameter", reqID)
		}
	}
	principal := "agent:" + string(auth.Identity.AgentID)
	requestHash := agentproto.RequestHash(r.Method, r.URL.Path, body)
	ctx := ops.WithRequestID(r.Context(), reqID)
	if !readOnlyGET {
		replay, replayResult, replayErr := g.claimReplay(ctx, auth.Scope, principal, reqID, requestHash)
		if replayErr != nil {
			return g.mapError(replayErr, reqID)
		}
		if replay {
			return replayResult
		}
	}
	var res result
	switch route.name {
	case "heartbeat":
		updated, hbErr := g.cfg.Engine.Heartbeat(ctx, auth.Scope, auth.Identity, hbReq)
		if hbErr != nil {
			res = g.mapError(hbErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, agentproto.HeartbeatResponse{
			ServerTime: g.now(), NextHeartbeatSeconds: g.cfg.HeartbeatInterval, ProtocolVersion: agentproto.ProtocolVersion,
			AgentID: string(updated.AgentID), ServerID: string(updated.ServerID), TenantID: string(updated.TenantID),
			Config: &agentproto.RuntimeConfig{PollTimeoutSeconds: g.cfg.Engine.MaxPollWaitSeconds(), MaxPollItems: g.cfg.MaxPollItems},
		})
	case "poll":
		if pollReq.WaitSeconds < 0 || pollReq.WaitSeconds > g.cfg.Engine.MaxPollWaitSeconds() {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "wait_seconds out of range", reqID)
			break
		}
		if pollReq.MaxItems < 0 || pollReq.MaxItems > 20 {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "max_items out of range", reqID)
			break
		}
		if !g.acquirePoll(string(auth.Identity.AgentID)) {
			res = problemResult(http.StatusTooManyRequests, agentproto.ProblemTooManyPolls, "too many concurrent polls", reqID)
			break
		}
		assignments, pollErr := g.cfg.Engine.Poll(ctx, auth.Scope, auth.Identity, time.Duration(pollReq.WaitSeconds)*time.Second, pollReq.MaxItems)
		g.releasePoll(string(auth.Identity.AgentID))
		if pollErr != nil {
			res = g.mapError(pollErr, reqID)
			break
		}
		if g.credentialRevoked(ctx, auth) {
			res = problemResult(http.StatusForbidden, agentproto.ProblemCertRevoked, "credential revoked", reqID)
			break
		}
		if assignments == nil {
			assignments = []agentproto.Assignment{}
		}
		res = jsonResult(http.StatusOK, agentproto.PollResponse{Assignments: assignments, ServerTime: g.now()})
	case "ack":
		if ackReq.Attempt < 1 || ackReq.LeaseID == "" || len(ackReq.LeaseID) > 128 {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid ack fields", reqID)
			break
		}
		ack, ackErr := g.cfg.Engine.Ack(ctx, auth.Scope, auth.Identity, route.taskID, ackReq.Attempt, ackReq.LeaseID)
		if ackErr != nil {
			res = g.mapError(ackErr, reqID)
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
		out, resErr := g.cfg.Engine.ReportResult(ctx, auth.Scope, auth.Identity, ops.ResultInput{
			TaskID: route.taskID, Attempt: resultReq.Attempt, LeaseID: resultReq.LeaseID,
			Success: resultReq.Success, Result: resultReq.Result, ErrorClass: resultReq.ErrorClass,
			ErrorCode: resultReq.ErrorCode, ErrorMessage: resultReq.ErrorMessage,
		})
		if resErr != nil {
			res = g.mapError(resErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, out)
	case "usage":
		if g.cfg.Usage == nil {
			res = problemResult(http.StatusServiceUnavailable, agentproto.ProblemTemporarilyUnavail, "usage ingestion unavailable", reqID)
			break
		}
		out, usageErr := g.cfg.Usage.IngestUsageBatch(ctx, auth.Scope, auth.Identity, usageReq)
		if usageErr != nil {
			res = g.mapError(usageErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, out)
	case "backup-key":
		if g.cfg.BackupKeys == nil {
			res = problemResult(http.StatusServiceUnavailable, agentproto.ProblemTemporarilyUnavail, "backup key provider unavailable", reqID)
			break
		}
		out, keyErr := g.cfg.BackupKeys.BackupKeyForAgent(ctx, auth.Scope, auth.Identity, route.taskID)
		if keyErr != nil {
			res = g.mapError(keyErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, out)
	case "update-artifact":
		if g.cfg.UpdateArtifacts == nil {
			res = problemResult(http.StatusServiceUnavailable, agentproto.ProblemArtifactUnavailable, "update artifact provider unavailable", reqID)
			break
		}
		data, sum, artErr := g.cfg.UpdateArtifacts.UpdateArtifactForAgent(ctx, auth.Scope, auth.Identity, route.taskID)
		if artErr != nil {
			res = g.mapError(artErr, reqID)
			break
		}
		if len(data) == 0 || len(data) > 64*1024*1024 || sum == "" {
			res = problemResult(http.StatusServiceUnavailable, agentproto.ProblemArtifactUnavailable, "update artifact unavailable", reqID)
			break
		}
		res = result{status: http.StatusOK, contentType: "application/octet-stream", body: append([]byte(nil), data...)}
	case "desired-state":
		query := r.URL.Query()
		if len(query) > 1 || (len(query) == 1 && query.Get("generation") == "") {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "unsupported query parameter", reqID)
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
		if g.cfg.DesiredState == nil {
			res = problemResult(http.StatusServiceUnavailable, agentproto.ProblemTemporarilyUnavail, "desired state provider unavailable", reqID)
			break
		}
		out, dErr := g.cfg.DesiredState.DesiredStateForAgent(ctx, auth.Scope, auth.Identity, route.taskID, generation)
		if dErr != nil {
			res = g.mapError(dErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, out)
		if len(res.body) > agentproto.MaxBodyBytes {
			res = problemResult(http.StatusInternalServerError, agentproto.ProblemInternal, "desired state exceeds transport bound", reqID)
		}
	case "accounting-targets":
		if len(r.URL.RawQuery) != 0 {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "unsupported query parameter", reqID)
			break
		}
		if g.cfg.AccountingTargets == nil {
			res = problemResult(http.StatusServiceUnavailable, agentproto.ProblemTemporarilyUnavail, "accounting targets unavailable", reqID)
			break
		}
		out, tErr := g.cfg.AccountingTargets.BuildAccountingTargetsForAgent(ctx, auth.Scope, auth.Identity)
		if tErr != nil {
			res = g.mapError(tErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, out)
		if len(res.body) > agentproto.MaxBodyBytes {
			res = problemResult(http.StatusInternalServerError, agentproto.ProblemInternal, "accounting targets exceed transport bound", reqID)
		}
	case "authd-state":
		if len(r.URL.RawQuery) != 0 {
			res = problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "unsupported query parameter", reqID)
			break
		}
		if g.cfg.AuthdState == nil {
			res = problemResult(http.StatusServiceUnavailable, agentproto.ProblemTemporarilyUnavail, "authd state unavailable", reqID)
			break
		}
		state, sErr := g.cfg.AuthdState.BuildAuthdStateForServer(ctx, auth.Identity.ServerID)
		if sErr != nil {
			res = g.mapError(sErr, reqID)
			break
		}
		res = jsonResult(http.StatusOK, state)
		if len(res.body) > agentproto.MaxBodyBytes {
			res = problemResult(http.StatusInternalServerError, agentproto.ProblemInternal, "authd state exceeds transport bound", reqID)
		}
	case "rotate":
		res = g.rotateCredential(ctx, auth, rotateReq, reqID)
	}
	if readOnlyGET {
		return res
	}
	if res.status >= 500 {
		_ = g.cfg.Store.Idempotency().DeletePending(ctx, auth.Scope, principal, remoteEndpointScope, reqID)
	} else if err := g.cfg.Store.Idempotency().Complete(ctx, auth.Scope, principal, remoteEndpointScope, reqID, requestHash, res.status, res.body); err != nil {
		g.logger.Error("agentgw_remote_replay_complete_failed", "request_id", reqID)
	}
	return res
}

func (g *Gateway) handleEnroll(r *http.Request, reqID string) result {
	if reqID == "" {
		return problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "invalid request id", "")
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		return problemResult(http.StatusUnsupportedMediaType, agentproto.ProblemInvalidRequest, "application/json required", reqID)
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, agentproto.MaxBodyBytes+1))
	if err != nil || len(body) > agentproto.MaxBodyBytes {
		return problemResult(http.StatusBadRequest, agentproto.ProblemInvalidRequest, "enrollment body invalid", reqID)
	}
	var req agentproto.EnrollRequest
	if err := agentproto.DecodeStrict(body, &req, 8); err != nil {
		return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid enrollment body", reqID)
	}
	if !agentproto.ValidateProtocol(req.ProtocolVersion) {
		return problemResult(http.StatusUpgradeRequired, agentproto.ProblemProtocolMismatch, "unsupported protocol version", reqID)
	}
	if len(req.EnrollmentToken) < 16 || len(req.EnrollmentToken) > 256 || strings.TrimSpace(req.AgentVersion) == "" || len(req.AgentVersion) > 64 {
		return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid enrollment fields", reqID)
	}
	if len(req.Capabilities) > 32 {
		return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "too many capabilities", reqID)
	}
	for _, cap := range req.Capabilities {
		if !ops.KnownTaskType(cap) {
			return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "unsupported capability", reqID)
		}
	}
	if len(req.Nonce) < 16 || len(req.Nonce) > 128 || req.Timestamp.IsZero() || g.now().Sub(req.Timestamp) > agentproto.MaxSkew || g.now().Sub(req.Timestamp) < -agentproto.MaxSkew {
		return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "stale or invalid enrollment proof", reqID)
	}
	csr, _, err := ParseCSR(req.CSR)
	if err != nil {
		return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid CSR", reqID)
	}
	now := g.now()
	cred, err := g.cfg.Store.AgentCredentials().GetByTokenHash(r.Context(), g.cfg.HashToken(req.EnrollmentToken))
	if err != nil {
		return problemResult(http.StatusUnauthorized, agentproto.ProblemInvalidEnrollment, "enrollment rejected", reqID)
	}
	if cred.Kind != domain.ServerCredentialEnrollment || cred.UsedAt != nil || cred.RevokedAt != nil || cred.ExpiresAt == nil || !now.Before(*cred.ExpiresAt) {
		return problemResult(http.StatusUnauthorized, agentproto.ProblemInvalidEnrollment, "enrollment rejected", reqID)
	}
	scope, err := domain.NewTenantScope(cred.TenantID)
	if err != nil {
		return problemResult(http.StatusUnauthorized, agentproto.ProblemInvalidEnrollment, "enrollment rejected", reqID)
	}
	tenant, err := g.cfg.Store.Tenants().Get(r.Context(), cred.TenantID)
	if err != nil || tenant.Status != domain.TenantActive {
		return problemResult(http.StatusUnauthorized, agentproto.ProblemInvalidEnrollment, "enrollment rejected", reqID)
	}
	server, err := g.cfg.Store.Servers().Get(r.Context(), scope, cred.ServerID)
	if err != nil || server.Kind != domain.ServerKindRemote || server.Status == domain.ServerRevoked || server.RevokedAt != nil || server.DecommissionedAt != nil {
		return problemResult(http.StatusUnauthorized, agentproto.ProblemInvalidEnrollment, "enrollment rejected", reqID)
	}
	agentID, err := g.nextID()
	if err != nil {
		return problemResult(http.StatusInternalServerError, agentproto.ProblemInternal, "internal error", reqID)
	}
	certPEM, serialHex, fingerprint, notBefore, notAfter, err := g.cfg.CA.IssueClientCert(csr, agentID, cred.ServerID, cred.TenantID, now, g.cfg.CertificateTTL)
	if err != nil {
		return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "CSR rejected", reqID)
	}
	var enrolled bool
	err = g.cfg.Store.WithTx(r.Context(), func(tx store.Store) error {
		consumed, consumeErr := tx.AgentCredentials().ConsumeEnrollmentToken(r.Context(), scope, cred.ID, now)
		if consumeErr != nil {
			return consumeErr
		}
		if !consumed {
			return domain.NewError(agentproto.ProblemInvalidEnrollment, "enrollment rejected")
		}
		osName, arch := req.OS, req.Arch
		if len(osName) > 32 {
			osName = osName[:32]
		}
		if len(arch) > 32 {
			arch = arch[:32]
		}
		if _, err := tx.AgentCredentials().CreateAgent(r.Context(), scope, cred.ServerID, agentID, req.ProtocolVersion, req.AgentVersion, osName, arch, req.Capabilities, now); err != nil {
			if domain.IsCode(err, domain.ProblemConflict) {
				return domain.NewError(agentproto.ProblemInvalidEnrollment, "enrollment rejected")
			}
			return err
		}
		credID, idErr := g.nextID()
		if idErr != nil {
			return idErr
		}
		certCred := domain.ServerCredential{
			ID: credID, TenantID: cred.TenantID, ServerID: cred.ServerID, AgentID: &agentID,
			Kind: domain.ServerCredentialClientCert, CertSerial: &serialHex, CertFingerprintSHA256: &fingerprint,
			NotBefore: &notBefore, ExpiresAt: &notAfter, IssuedBy: stringPtr("enrollment"), CreatedAt: now,
		}
		if err := tx.AgentCredentials().CreateClientCertificate(r.Context(), scope, certCred); err != nil {
			return err
		}
		enrolled = true
		return nil
	})
	if err != nil {
		if domain.IsCode(err, agentproto.ProblemInvalidEnrollment) || domain.IsCode(err, domain.ProblemConflict) {
			return problemResult(http.StatusUnauthorized, agentproto.ProblemInvalidEnrollment, "enrollment rejected", reqID)
		}
		return g.mapError(err, reqID)
	}
	if !enrolled {
		return problemResult(http.StatusUnauthorized, agentproto.ProblemInvalidEnrollment, "enrollment rejected", reqID)
	}
	return jsonResult(http.StatusOK, agentproto.EnrollResponse{
		AgentID: string(agentID), ServerID: string(cred.ServerID), TenantID: string(cred.TenantID),
		CertificatePEM: string(certPEM), CABundlePEM: string(g.cfg.CA.CertPEM), CertificateExpiresAt: notAfter,
		ProtocolVersion: agentproto.ProtocolVersion, HeartbeatIntervalSeconds: g.cfg.HeartbeatInterval,
		PollTimeoutSeconds: g.cfg.Engine.MaxPollWaitSeconds(), MaxPollItems: g.cfg.MaxPollItems,
	})
}

func (g *Gateway) rotateCredential(ctx context.Context, auth authIdentity, req agentproto.RotateCredentialRequest, reqID string) result {
	if req.Timestamp.IsZero() || g.now().Sub(req.Timestamp) > agentproto.MaxSkew || g.now().Sub(req.Timestamp) < -agentproto.MaxSkew {
		return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "stale rotation request", reqID)
	}
	csr, _, err := ParseCSR(req.CSR)
	if err != nil {
		return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "invalid CSR", reqID)
	}
	now := g.now()
	certPEM, serialHex, fingerprint, notBefore, notAfter, err := g.cfg.CA.IssueClientCert(csr, auth.Identity.AgentID, auth.Identity.ServerID, auth.Identity.TenantID, now, g.cfg.CertificateTTL)
	if err != nil {
		return problemResult(http.StatusBadRequest, agentproto.ProblemSchemaInvalid, "CSR rejected", reqID)
	}
	overlapUntil := now.Add(g.cfg.RotationOverlap)
	if auth.Credential.ExpiresAt != nil && auth.Credential.ExpiresAt.Before(overlapUntil) {
		overlapUntil = *auth.Credential.ExpiresAt
	}
	err = g.cfg.Store.WithTx(ctx, func(tx store.Store) error {
		// Re-check revocation inside the transaction so a concurrent revoke wins.
		current, getErr := tx.AgentCredentials().GetByFingerprint(ctx, auth.Scope, auth.Fingerprint)
		if getErr != nil || current.RevokedAt != nil || current.ExpiresAt == nil || !now.Before(*current.ExpiresAt) {
			return domain.NewError(agentproto.ProblemCertRevoked, "credential revoked")
		}
		credID, idErr := g.nextID()
		if idErr != nil {
			return idErr
		}
		oldID := current.ID
		newCred := domain.ServerCredential{
			ID: credID, TenantID: auth.Identity.TenantID, ServerID: auth.Identity.ServerID, AgentID: &auth.Identity.AgentID,
			Kind: domain.ServerCredentialClientCert, CertSerial: &serialHex, CertFingerprintSHA256: &fingerprint,
			NotBefore: &notBefore, ExpiresAt: &notAfter, IssuedBy: stringPtr("rotation"), RotatedFrom: &oldID, CreatedAt: now,
		}
		if err := tx.AgentCredentials().CreateClientCertificate(ctx, auth.Scope, newCred); err != nil {
			return err
		}
		return tx.AgentCredentials().SetExpiry(ctx, auth.Scope, oldID, overlapUntil)
	})
	if err != nil {
		if domain.IsCode(err, agentproto.ProblemCertRevoked) {
			return problemResult(http.StatusForbidden, agentproto.ProblemCertRevoked, "credential revoked", reqID)
		}
		return g.mapError(err, reqID)
	}
	return jsonResult(http.StatusOK, agentproto.RotateCredentialResponse{
		CertificatePEM: string(certPEM), CABundlePEM: string(g.cfg.CA.CertPEM),
		CertificateExpiresAt: notAfter, OverlapUntil: overlapUntil,
	})
}

func (g *Gateway) credentialRevoked(ctx context.Context, auth authIdentity) bool {
	cred, err := g.cfg.Store.AgentCredentials().GetByFingerprint(ctx, auth.Scope, auth.Fingerprint)
	if err != nil {
		return true
	}
	if cred.RevokedAt != nil || cred.ExpiresAt == nil || !g.now().Before(*cred.ExpiresAt) {
		return true
	}
	server, err := g.cfg.Store.Servers().Get(ctx, auth.Scope, auth.Binding.ServerID)
	if err != nil || server.Status == domain.ServerRevoked || server.RevokedAt != nil {
		return true
	}
	return false
}

func (g *Gateway) acquirePoll(agentID string) bool {
	g.pollMu.Lock()
	defer g.pollMu.Unlock()
	if g.activePoll[agentID] >= g.cfg.MaxPollsPerAgent {
		return false
	}
	g.activePoll[agentID]++
	return true
}

func (g *Gateway) releasePoll(agentID string) {
	g.pollMu.Lock()
	defer g.pollMu.Unlock()
	if g.activePoll[agentID] <= 1 {
		delete(g.activePoll, agentID)
		return
	}
	g.activePoll[agentID]--
}

// ActivePollCount reports the current in-flight poll count for an Agent. It is
// used by integration tests to synchronize on the per-Agent concurrency cap.
func (g *Gateway) ActivePollCount(agentID string) int {
	g.pollMu.Lock()
	defer g.pollMu.Unlock()
	return g.activePoll[agentID]
}

func (g *Gateway) claimReplay(ctx context.Context, scope domain.TenantScope, principal, reqID, requestHash string) (bool, result, error) {
	record, err := g.cfg.Store.Idempotency().Get(ctx, scope, principal, remoteEndpointScope, reqID)
	if err == nil {
		return replayResultFor(record, requestHash, reqID)
	}
	if !domain.IsCode(err, domain.ProblemNotFound) {
		return false, result{}, err
	}
	id, err := g.nextID()
	if err != nil {
		return false, result{}, err
	}
	now := g.now()
	record = domain.IdempotencyRecord{
		ID: id, TenantID: scope.TenantID, PrincipalID: principal, EndpointScope: remoteEndpointScope,
		Key: reqID, RequestHash: requestHash, CreatedAt: now, ExpiresAt: now.Add(agentproto.MaxReplayRetention),
	}
	if err := g.cfg.Store.Idempotency().Insert(ctx, record); err != nil {
		if domain.IsCode(err, domain.ProblemConflict) || domain.IsCode(err, domain.ProblemConstraintViolation) {
			existing, getErr := g.cfg.Store.Idempotency().Get(ctx, scope, principal, remoteEndpointScope, reqID)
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

func (g *Gateway) mapError(err error, reqID string) result {
	var typed *domain.Error
	if errors.As(err, &typed) {
		code := string(typed.Code)
		status := statusForAgentCode(code)
		detail := typed.Message
		if status >= 500 {
			detail = "internal error"
			g.logger.Error("agentgw_remote_internal_error", "request_id", reqID, "code", code)
		}
		return problemResult(status, code, detail, reqID)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return problemResult(http.StatusServiceUnavailable, agentproto.ProblemTemporarilyUnavail, "request canceled", reqID)
	}
	g.logger.Error("agentgw_remote_internal_error", "request_id", reqID, "code", agentproto.ProblemInternal)
	return problemResult(http.StatusInternalServerError, agentproto.ProblemInternal, "internal error", reqID)
}

func statusForAgentCode(code string) int {
	switch code {
	case agentproto.ProblemInvalidRequest, agentproto.ProblemSchemaInvalid, string(domain.ProblemValidationFailed):
		return http.StatusBadRequest
	case agentproto.ProblemInvalidEnrollment:
		return http.StatusUnauthorized
	case agentproto.ProblemAgentUnauthenticated, string(domain.ProblemUnauthenticated):
		return http.StatusUnauthorized
	case agentproto.ProblemCertRevoked, agentproto.ProblemServerRevoked, agentproto.ProblemPermissionDenied, string(domain.ProblemForbidden):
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

func stringPtr(v string) *string { return &v }
