// Package helper implements the M3 privileged helper boundary: strict typed
// RPC over a protected Unix socket, fixed allowlisted file/systemd/nftables
// operations, and no shell or arbitrary command/path surface.
package helper

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	// ProtocolVersion is the framed helper protocol version.
	ProtocolVersion = 1
	// DefaultMaxFrame bounds one newline-delimited request frame.
	DefaultMaxFrame = 256 * 1024
	// DefaultMaxContent bounds file-write content.
	DefaultMaxContent = 128 * 1024
	// DefaultMaxDepth bounds JSON nesting.
	DefaultMaxDepth = 8
	// DefaultMaxRequests bounds requests on one connection.
	DefaultMaxRequests = 128
)

// Closed error codes. Responses never include stack traces, file contents, or
// caller-controlled strings in error messages.
const (
	CodeBadFrame         = "bad_frame"
	CodeFrameTooLarge    = "frame_too_large"
	CodeBadJSON          = "bad_json"
	CodeBadRequest       = "bad_request"
	CodeUnknownOp        = "unknown_op"
	CodeInvalidParams    = "invalid_params"
	CodePermissionDenied = "permission_denied"
	CodeNotFound         = "not_found"
	CodeTimeout          = "timeout"
	CodeUnavailable      = "unavailable"
	CodeOperationFailed  = "operation_failed"
	CodeDigestMismatch   = "digest_mismatch"
	CodeInternalError    = "internal_error"
)

// Operation identifiers are a closed enum.
const (
	OpPing               = "ping"
	OpStatusGet          = "status.get"
	OpConfigWrite        = "config.write"
	OpCertWrite          = "cert.write"
	OpCoreConfigWrite    = "core.config.write"
	OpCoreCertWrite      = "core.cert.write"
	OpCoreBinaryVerify   = "core.binary.verify"
	OpServiceStart       = "service.start"
	OpServiceStop        = "service.stop"
	OpServiceRestart     = "service.restart"
	OpServiceReload      = "service.reload"
	OpServiceStatus      = "service.status"
	OpFirewallSnapshot   = "firewall.snapshot"
	OpFirewallPlan       = "firewall.plan"
	OpFirewallApply      = "firewall.apply"
	OpFirewallRollback   = "firewall.rollback"
	OpFirewallObserve    = "firewall.observe"
	OpNetworkPortCheck   = "network.ports.check"
	OpDiagnosticsRead    = "diagnostics.read"
	OpNodeBackupCreate   = "backup.create"
	OpNodeBackupVerify   = "backup.verify"
	OpNodeBackupRestore  = "backup.restore"
	OpNodeUpdateApply    = "update.apply"
	OpNodeUpdateActivate = "update.activate"
)

var knownOps = map[string]bool{
	OpPing: true, OpStatusGet: true, OpConfigWrite: true, OpCertWrite: true,
	OpCoreConfigWrite: true, OpCoreCertWrite: true, OpCoreBinaryVerify: true,
	OpServiceStart: true, OpServiceStop: true, OpServiceRestart: true, OpServiceReload: true, OpServiceStatus: true,
	OpFirewallSnapshot: true, OpFirewallPlan: true, OpFirewallApply: true, OpFirewallRollback: true, OpFirewallObserve: true,
	OpNetworkPortCheck:   true,
	OpDiagnosticsRead:    true,
	OpNodeBackupCreate:   true,
	OpNodeBackupVerify:   true,
	OpNodeBackupRestore:  true,
	OpNodeUpdateApply:    true,
	OpNodeUpdateActivate: true,
}

var (
	requestIDPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	instancePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	snapshotIDPattern = regexp.MustCompile(`^[a-f0-9]{16,64}$`)
)

// RPCError is a safe closed-code error.
type RPCError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return ""
	}
	return e.Code + ": " + e.Message
}

func rpcErr(code, message string) *RPCError {
	return &RPCError{Code: code, Message: message}
}

// Response is the framed RPC response. Exactly one of Result/Error is set.
type Response struct {
	ID     string      `json:"id,omitempty"`
	OK     bool        `json:"ok"`
	Result interface{} `json:"result,omitempty"`
	Error  *RPCError   `json:"error,omitempty"`
}

// SuccessResponse builds a successful response.
func SuccessResponse(id string, result interface{}) Response {
	return Response{ID: id, OK: true, Result: result}
}

// ErrorResponse builds a safe error response.
func ErrorResponse(id, code, message string) Response {
	return Response{ID: id, OK: false, Error: rpcErr(code, message)}
}

type instanceParams struct {
	Instance string `json:"instance"`
}

type writeParams struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	SHA256  string `json:"sha256"`
}

type emptyParams struct{}

type coreWriteParams struct {
	Instance string `json:"instance"`
	Name     string `json:"name,omitempty"`
	Content  string `json:"content"`
	SHA256   string `json:"sha256"`
}

type firewallRulesParams struct {
	Rules FirewallRules `json:"rules"`
}

type rollbackParams struct {
	SnapshotID string `json:"snapshot_id"`
}

type diagnosticsParams struct {
	Topic string `json:"topic"`
}

type nodeBackupParams struct {
	BackupID string `json:"backup_id"`
	KeyHex   string `json:"key_hex"`
}

type nodeUpdateParams struct {
	UpdateID     string `json:"update_id"`
	BundleSHA256 string `json:"bundle_sha256"`
	PublicKeyHex string `json:"public_key_hex"`
}

type parsedRequest struct {
	ID     string
	Op     string
	Params any
}

// decodeStrictFrame parses one frame with UTF-8, duplicate-key, depth, and
// top-level-object checks. It does not dispatch unknown operations.
func decodeStrictFrame(data []byte, maxDepth int) (parsedRequest, *RPCError) {
	var out parsedRequest
	if len(data) == 0 {
		return out, rpcErr(CodeBadFrame, "empty request frame")
	}
	if !utf8.Valid(data) {
		return out, rpcErr(CodeBadFrame, "request is not valid UTF-8")
	}
	if maxDepth <= 0 {
		maxDepth = DefaultMaxDepth
	}
	value, err := parseStrictValue(data, maxDepth)
	if err != nil {
		if errors.Is(err, errDepth) || errors.Is(err, errDuplicate) {
			return out, rpcErr(CodeBadJSON, "request is not valid strict JSON object")
		}
		return out, rpcErr(CodeBadJSON, "request is not valid strict JSON object")
	}
	obj, ok := value.(map[string]any)
	if !ok {
		return out, rpcErr(CodeBadRequest, "request must be a JSON object")
	}
	if len(obj) != 3 {
		return out, rpcErr(CodeBadRequest, "request must contain exactly id, op, params")
	}
	id, ok := obj["id"].(string)
	if !ok || !requestIDPattern.MatchString(id) {
		return out, rpcErr(CodeBadRequest, "invalid request id")
	}
	op, ok := obj["op"].(string)
	if !ok {
		return out, rpcErr(CodeBadRequest, "invalid op type")
	}
	if !knownOps[op] {
		return out, rpcErr(CodeUnknownOp, "operation not allowed")
	}
	params, ok := obj["params"].(map[string]any)
	if !ok {
		return out, rpcErr(CodeInvalidParams, "params must be an object")
	}
	out = parsedRequest{ID: id, Op: op, Params: params}
	return out, nil
}

var (
	errDepth     = errors.New("nesting too deep")
	errDuplicate = errors.New("duplicate key")
)

func parseStrictValue(data []byte, maxDepth int) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := parseStrictToken(dec, 0, maxDepth)
	if err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("trailing data")
	}
	return value, nil
}

func parseStrictToken(dec *json.Decoder, depth, maxDepth int) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok := token.(type) {
	case json.Delim:
		switch tok {
		case '{':
			if depth+1 > maxDepth {
				return nil, errDepth
			}
			out := make(map[string]any)
			for dec.More() {
				keyToken, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, ok := keyToken.(string)
				if !ok {
					return nil, errors.New("object key is not a string")
				}
				if _, exists := out[key]; exists {
					return nil, errDuplicate
				}
				value, err := parseStrictToken(dec, depth+1, maxDepth)
				if err != nil {
					return nil, err
				}
				out[key] = value
			}
			end, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if end != json.Delim('}') {
				return nil, errors.New("unterminated object")
			}
			return out, nil
		case '[':
			if depth+1 > maxDepth {
				return nil, errDepth
			}
			var out []any
			for dec.More() {
				value, err := parseStrictToken(dec, depth+1, maxDepth)
				if err != nil {
					return nil, err
				}
				out = append(out, value)
			}
			end, err := dec.Token()
			if err != nil {
				return nil, err
			}
			if end != json.Delim(']') {
				return nil, errors.New("unterminated array")
			}
			return out, nil
		default:
			return nil, errors.New("unexpected delimiter")
		}
	default:
		return token, nil
	}
}

func decodeParams(raw any, dst any) *RPCError {
	data, err := json.Marshal(raw)
	if err != nil {
		return rpcErr(CodeInvalidParams, "invalid params")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return rpcErr(CodeInvalidParams, "invalid params")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return rpcErr(CodeInvalidParams, "invalid params")
	}
	return nil
}

func validateInstance(instance string) *RPCError {
	if !instancePattern.MatchString(instance) {
		return rpcErr(CodeInvalidParams, "invalid instance identifier")
	}
	return nil
}

func validateSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, ch := range value {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return true
}

func validateSnapshotID(value string) bool {
	return snapshotIDPattern.MatchString(value)
}

func unitForInstance(instance string) string {
	return "h2mp-instance@" + instance + ".service"
}

func safeErrorMessage(fallback string) string {
	if strings.TrimSpace(fallback) == "" {
		return "operation failed"
	}
	return fallback
}

// EncodeResponse renders one newline-delimited frame.
func EncodeResponse(resp Response) ([]byte, error) {
	data, err := json.Marshal(resp)
	if err != nil {
		return nil, err
	}
	if len(data) > DefaultMaxFrame-1 {
		return nil, fmt.Errorf("response exceeds frame limit")
	}
	return append(data, '\n'), nil
}
