// Package ops implements the M4 durable operations engine: closed typed task
// registry, leases/claims, dispatch/ack/result dedupe, retries and audit.
package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
)

const (
	TaskTestHelperPing     = "test.helper_ping"
	TaskDiagnosticsCollect = "diagnostics.collect"
	TaskTestEcho           = "test.echo"
)

// Closed M4 task type registry. M5+ product types are intentionally absent.
var allowedTaskTypes = map[string]bool{
	TaskTestHelperPing:     true,
	TaskDiagnosticsCollect: true,
	TaskTestEcho:           true,
}

var (
	targetIDPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	errorCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
)

// KnownTaskType reports whether type is in the M4 closed task registry.
func KnownTaskType(taskType string) bool { return allowedTaskTypes[taskType] }

// TaskTypes returns the closed M4 task type list.
func TaskTypes() []string {
	return []string{TaskDiagnosticsCollect, TaskTestEcho, TaskTestHelperPing}
}

// Capabilities returns the compiled task capabilities advertised by the Agent.
func Capabilities() []string { return TaskTypes() }

type emptyParams struct{}
type diagnosticsParams struct {
	Topic string `json:"topic"`
}
type echoParams struct {
	Message string `json:"message"`
}

// ValidateTaskParameters validates and canonicalizes closed task parameters.
func ValidateTaskParameters(taskType, raw string) (string, error) {
	if !KnownTaskType(taskType) {
		return "", domain.NewError(domain.ProblemValidationFailed, "unsupported operation type")
	}
	if strings.TrimSpace(raw) == "" {
		raw = "{}"
	}
	if len(raw) > 4096 {
		return "", domain.ValidationError("parameters", "parameters exceed limit")
	}
	switch taskType {
	case TaskTestHelperPing:
		var params emptyParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 8); err != nil {
			return "", domain.ValidationError("parameters", "invalid parameters")
		}
		return "{}", nil
	case TaskDiagnosticsCollect:
		var params diagnosticsParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 8); err != nil {
			return "", domain.ValidationError("parameters", "invalid parameters")
		}
		if params.Topic != "helper" {
			return "", domain.ValidationError("parameters", "diagnostics topic not allowed")
		}
		data, _ := json.Marshal(params)
		return string(data), nil
	case TaskTestEcho:
		var params echoParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 8); err != nil {
			return "", domain.ValidationError("parameters", "invalid parameters")
		}
		if len(params.Message) < 1 || len(params.Message) > 256 || !utf8.ValidString(params.Message) || strings.ContainsRune(params.Message, 0) {
			return "", domain.ValidationError("parameters", "invalid echo message")
		}
		data, _ := json.Marshal(params)
		return string(data), nil
	default:
		return "", domain.NewError(domain.ProblemValidationFailed, "unsupported operation type")
	}
}

type preconditionsParams struct {
	ExpectedGeneration *int64 `json:"expected_generation,omitempty"`
}

// ValidatePreconditions validates and canonicalizes the M4 precondition object.
func ValidatePreconditions(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		raw = "{}"
	}
	if len(raw) > 2048 {
		return "", domain.ValidationError("preconditions", "preconditions exceed limit")
	}
	var params preconditionsParams
	if err := agentproto.DecodeStrict([]byte(raw), &params, 8); err != nil {
		return "", domain.ValidationError("preconditions", "invalid preconditions")
	}
	if params.ExpectedGeneration != nil && *params.ExpectedGeneration < 0 {
		return "", domain.ValidationError("preconditions", "expected_generation must be non-negative")
	}
	data, _ := json.Marshal(params)
	return string(data), nil
}

// ParsePreconditions returns expected generation (0 if not constrained).
func ParsePreconditions(raw string) (int64, bool, error) {
	if strings.TrimSpace(raw) == "" {
		return 0, false, nil
	}
	var params preconditionsParams
	if err := agentproto.DecodeStrict([]byte(raw), &params, 8); err != nil {
		return 0, false, err
	}
	if params.ExpectedGeneration == nil {
		return 0, false, nil
	}
	return *params.ExpectedGeneration, true, nil
}

// ValidateTarget validates target type/id for M4 local tasks.
func ValidateTarget(targetType, targetID string) error {
	switch targetType {
	case "server", "instance", "test":
	default:
		return domain.ValidationError("target_type", "target_type not allowed")
	}
	if !targetIDPattern.MatchString(targetID) {
		return domain.ValidationError("target_id", "invalid target_id")
	}
	return nil
}

// ValidateErrorCode validates an Agent error code.
func ValidateErrorCode(code string) error {
	if code == "" {
		return nil
	}
	if !errorCodePattern.MatchString(code) {
		return errors.New("invalid error code")
	}
	return nil
}

// CanonicalResult validates a result payload and returns compact canonical JSON.
func CanonicalResult(raw json.RawMessage, maxBytes int) (string, error) {
	if len(raw) == 0 {
		return "{}", nil
	}
	if len(raw) > maxBytes {
		return "", fmt.Errorf("result exceeds limit")
	}
	var parsed map[string]any
	if err := agentproto.DecodeStrict(raw, &parsed, 8); err != nil || parsed == nil {
		return "", errors.New("result must be a JSON object")
	}
	canonical, err := json.Marshal(parsed)
	if err != nil {
		return "", err
	}
	return string(canonical), nil
}
