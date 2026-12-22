package agent

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/ops"
)

// HelperCaller is the typed M3 helper RPC client surface used by the Agent.
type HelperCaller interface {
	Call(ctx context.Context, id, op string, params any) (helper.Response, error)
	Close() error
}

// HelperFactory creates a helper client connection.
type HelperFactory func(socketPath string, timeout time.Duration) (HelperCaller, error)

func defaultHelperFactory(socketPath string, timeout time.Duration) (HelperCaller, error) {
	return helper.Dial(socketPath, timeout)
}

type helperSession struct {
	mu      sync.Mutex
	socket  string
	timeout time.Duration
	factory HelperFactory
	client  HelperCaller
}

func newHelperSession(socket string, timeout time.Duration, factory HelperFactory) *helperSession { //nolint:unparam
	if factory == nil {
		factory = defaultHelperFactory
	}
	return &helperSession{socket: socket, timeout: timeout, factory: factory}
}

func (h *helperSession) closeClientLocked() {
	if h.client != nil {
		_ = h.client.Close()
		h.client = nil
	}
}

func (h *helperSession) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closeClientLocked()
	return nil
}

func (h *helperSession) Call(ctx context.Context, id, op string, params any) (helper.Response, error) {
	var zero helper.Response
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if h.client == nil {
		client, err := h.factory(h.socket, h.timeout)
		if err != nil {
			return zero, err
		}
		h.client = client
	}
	callCtx := ctx
	var cancel context.CancelFunc
	if _, ok := ctx.Deadline(); !ok {
		callCtx, cancel = context.WithTimeout(ctx, h.timeout)
		defer cancel()
	}
	resp, err := h.client.Call(callCtx, id, op, params)
	// The helper enforces an idle request timeout and may close a persistent
	// connection between calls. Do not reuse the connection after a response:
	// otherwise the next RPC can be written into a half-closed socket before
	// the client notices that the helper has already dropped it.
	h.closeClientLocked()
	if err != nil {
		return zero, err
	}
	return resp, nil
}

type executionOutcome struct {
	Result       json.RawMessage
	ErrorClass   string
	ErrorCode    string
	ErrorMessage string
}

func (o executionOutcome) success() bool { return o.ErrorClass == "" }

func failureOutcome(class, code, message string) executionOutcome {
	if len(message) > 512 {
		message = message[:512]
	}
	return executionOutcome{ErrorClass: class, ErrorCode: code, ErrorMessage: message}
}

func helperFailure(err error) executionOutcome {
	if err == nil {
		return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "helper protocol error")
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return failureOutcome(agentproto.ErrorClassTransient, "helper_timeout", "helper request timed out")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return failureOutcome(agentproto.ErrorClassTransient, "helper_timeout", "helper request timed out")
	}
	return failureOutcome(agentproto.ErrorClassTransient, "helper_unavailable", "helper unavailable")
}

func helperRPCFailure(rpcErr *helper.RPCError) executionOutcome {
	if rpcErr == nil {
		return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "helper protocol error")
	}
	code := "helper_" + strings.NewReplacer(".", "_", "-", "_").Replace(rpcErr.Code)
	switch rpcErr.Code {
	case helper.CodeTimeout, helper.CodeUnavailable:
		return failureOutcome(agentproto.ErrorClassTransient, code, "helper temporarily unavailable")
	case helper.CodePermissionDenied:
		return failureOutcome(agentproto.ErrorClassPermission, code, "helper permission denied")
	case helper.CodeInvalidParams, helper.CodeUnknownOp, helper.CodeBadRequest, helper.CodeBadJSON, helper.CodeBadFrame, helper.CodeFrameTooLarge, helper.CodeNotFound:
		return failureOutcome(agentproto.ErrorClassValidation, code, "helper rejected request")
	default:
		return failureOutcome(agentproto.ErrorClassPermanent, code, "helper operation failed")
	}
}

func decodeHelperResult(resp helper.Response, expectedID string, result any) executionOutcome {
	if resp.ID != expectedID || resp.OK != (resp.Error == nil) {
		return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed helper response")
	}
	if resp.Error != nil {
		return helperRPCFailure(resp.Error)
	}
	data, err := json.Marshal(resp.Result)
	if err != nil {
		return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed helper response")
	}
	if len(data) > agentproto.MaxResultBytes {
		return failureOutcome(agentproto.ErrorClassPermanent, "helper_result_too_large", "helper result exceeds limit")
	}
	if err := json.Unmarshal(data, result); err != nil {
		return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed helper result")
	}
	return executionOutcome{Result: data}
}

func callHelperTyped(ctx context.Context, session *helperSession, requestID, op string, params any, result any) executionOutcome {
	resp, err := session.Call(ctx, requestID, op, params)
	if err != nil {
		return helperFailure(err)
	}
	return decodeHelperResult(resp, requestID, result)
}

func helperRequestID(taskID string, attempt int) string {
	return "task-" + taskID + "-" + itoa(attempt)
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// executeTask maps only compiled M4 safe task types to fixed helper RPC calls
// or local echo. Unknown types are rejected without touching the helper.
func executeTask(ctx context.Context, session *helperSession, taskID string, attempt int, taskType, params string) executionOutcome {
	canonical, err := ops.ValidateTaskParameters(taskType, params)
	if err != nil {
		return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "task parameters are invalid")
	}
	requestID := helperRequestID(taskID, attempt)
	switch taskType {
	case ops.TaskTestHelperPing:
		var result struct {
			Pong          bool   `json:"pong"`
			Protocol      int    `json:"protocol"`
			HelperVersion string `json:"helper_version"`
		}
		out := callHelperTyped(ctx, session, requestID, helper.OpPing, map[string]any{}, &result)
		if !out.success() {
			return out
		}
		if !result.Pong || result.Protocol != helper.ProtocolVersion || result.HelperVersion == "" || len(result.HelperVersion) > 64 {
			return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed helper ping result")
		}
		payload, _ := json.Marshal(map[string]any{"pong": true, "protocol": result.Protocol, "helper_version": result.HelperVersion})
		return executionOutcome{Result: payload}
	case ops.TaskDiagnosticsCollect:
		var p struct {
			Topic string `json:"topic"`
		}
		if err := json.Unmarshal([]byte(canonical), &p); err != nil || p.Topic != "helper" {
			return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "diagnostics topic not allowed")
		}
		var result map[string]any
		out := callHelperTyped(ctx, session, requestID, helper.OpDiagnosticsRead, map[string]any{"topic": "helper"}, &result)
		if !out.success() {
			return out
		}
		if result == nil || result["helper_version"] == nil || result["protocol"] == nil {
			return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed helper diagnostics result")
		}
		payload, err := json.Marshal(result)
		if err != nil || len(payload) > agentproto.MaxResultBytes {
			return failureOutcome(agentproto.ErrorClassPermanent, "helper_result_too_large", "helper result exceeds limit")
		}
		return executionOutcome{Result: payload}
	case ops.TaskTestEcho:
		var p struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal([]byte(canonical), &p); err != nil || p.Message == "" || len(p.Message) > 256 {
			return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "invalid echo parameters")
		}
		payload, _ := json.Marshal(map[string]any{"echo": p.Message})
		return executionOutcome{Result: payload}
	default:
		return failureOutcome(agentproto.ErrorClassValidation, "unsupported_operation", "unsupported operation type")
	}
}
