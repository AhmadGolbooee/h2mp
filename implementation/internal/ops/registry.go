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
	"h2mp.local/h2mp/internal/network"
	"h2mp.local/h2mp/internal/release"
)

const (
	TaskTestHelperPing      = "test.helper_ping"
	TaskDiagnosticsCollect  = "diagnostics.collect"
	TaskTestEcho            = "test.echo"
	TaskCoreConfigApply     = "core.config.apply"
	TaskCoreInstanceStart   = "core.instance.start"
	TaskCoreInstanceStop    = "core.instance.stop"
	TaskCoreInstanceRestart = "core.instance.restart"
	TaskCoreInstanceStatus  = "core.instance.status"
	TaskCoreSessionsList    = "core.sessions.list"
	TaskCoreSessionsKick    = "core.sessions.kick"
	TaskFirewallObserve     = "network.firewall.observe"
	TaskFirewallApply       = "network.firewall.apply"
	TaskFirewallRollback    = "network.firewall.rollback"
	TaskPortCheck           = "network.ports.check"
	TaskNodeBackupCreate    = "backup.node.create"
	TaskNodeBackupVerify    = "backup.node.verify"
	TaskNodeBackupRestore   = "backup.node.restore"
	TaskNodeUpdateApply     = "update.node.apply"
)

// NodeBackupParams is the closed schema for node-scoped backup/verify/restore.
type NodeBackupParams struct {
	BackupID  string `json:"backup_id"`
	RestoreID string `json:"restore_id,omitempty"`
}

// NodeUpdateApplyParams is the closed schema for Agent-only signed updates.
// public_key_hex is a public release verification key (not a secret).
type NodeUpdateApplyParams struct {
	UpdateID     string `json:"update_id"`
	PlanID       string `json:"plan_id,omitempty"`
	Version      string `json:"version"`
	BundleSHA256 string `json:"bundle_sha256"`
	PublicKeyHex string `json:"public_key_hex"`
}

// FirewallApplyParams is the closed parameter schema for network.firewall.apply.
type FirewallApplyParams struct {
	Rules     network.FirewallRules `json:"rules"`
	ProfileID string                `json:"profile_id,omitempty"`
}

// FirewallRollbackParams is the closed parameter schema for network.firewall.rollback.
type FirewallRollbackParams struct {
	SnapshotID string `json:"snapshot_id"`
}

// PortCheckParams is the closed parameter schema for network.ports.check.
type PortCheckParams struct {
	Protocol     string `json:"protocol"`
	Ports        []int  `json:"ports"`
	AllocationID string `json:"allocation_id,omitempty"`
}

// Closed M5 task type registry (M4 test tasks + M5 core instance lifecycle).
var allowedTaskTypes = map[string]bool{
	TaskTestHelperPing:      true,
	TaskDiagnosticsCollect:  true,
	TaskTestEcho:            true,
	TaskCoreConfigApply:     true,
	TaskCoreInstanceStart:   true,
	TaskCoreInstanceStop:    true,
	TaskCoreInstanceRestart: true,
	TaskCoreInstanceStatus:  true,
	TaskCoreSessionsList:    true,
	TaskCoreSessionsKick:    true,
	TaskFirewallObserve:     true,
	TaskFirewallApply:       true,
	TaskFirewallRollback:    true,
	TaskPortCheck:           true,
	TaskNodeBackupCreate:    true,
	TaskNodeBackupVerify:    true,
	TaskNodeBackupRestore:   true,
	TaskNodeUpdateApply:     true,
}

// CoreSessionsKickParams is the closed parameter schema for internal
// Agent-mediated Core /kick. AuthIDs are Core auth IDs (client user UUIDs);
// all active connections for each auth ID are one-shot kicked.
type CoreSessionsKickParams struct {
	InstanceID   string   `json:"instance_id"`
	InstanceName string   `json:"instance_name"`
	AuthIDs      []string `json:"auth_ids"`
}

// CoreConfigApplyParams is the closed parameter schema for core.config.apply.
type CoreConfigApplyParams struct {
	InstanceID                     string `json:"instance_id"`
	Generation                     int64  `json:"generation"`
	ConfigSHA256                   string `json:"config_sha256"`
	CertificateFingerprint         string `json:"certificate_fingerprint"`
	PreviousGeneration             int64  `json:"previous_generation,omitempty"`
	PreviousConfigSHA256           string `json:"previous_config_sha256,omitempty"`
	PreviousCertificateFingerprint string `json:"previous_certificate_fingerprint,omitempty"`
}

// CoreInstanceParams is the closed parameter schema for lifecycle tasks.
type CoreInstanceParams struct {
	InstanceID   string `json:"instance_id"`
	InstanceName string `json:"instance_name"`
}

// ParseCoreSessionsKickParams strictly parses validated session kick params.
func ParseCoreSessionsKickParams(raw string) (CoreSessionsKickParams, error) {
	var params CoreSessionsKickParams
	canonical, err := ValidateTaskParameters(TaskCoreSessionsKick, raw)
	if err != nil {
		return params, err
	}
	if err := agentproto.DecodeStrict([]byte(canonical), &params, 4); err != nil {
		return params, domain.ValidationError("parameters", "invalid session kick parameters")
	}
	return params, nil
}

// ParseNodeBackupParams strictly parses validated node backup/restore params.
func ParseNodeBackupParams(raw string) (NodeBackupParams, error) {
	var params NodeBackupParams
	canonical, err := ValidateTaskParameters(TaskNodeBackupCreate, raw)
	if err != nil {
		return params, err
	}
	if err := agentproto.DecodeStrict([]byte(canonical), &params, 4); err != nil {
		return params, domain.ValidationError("parameters", "invalid node backup parameters")
	}
	return params, nil
}

// ParseNodeUpdateApplyParams strictly parses validated node update params.
func ParseNodeUpdateApplyParams(raw string) (NodeUpdateApplyParams, error) {
	var params NodeUpdateApplyParams
	canonical, err := ValidateTaskParameters(TaskNodeUpdateApply, raw)
	if err != nil {
		return params, err
	}
	if err := agentproto.DecodeStrict([]byte(canonical), &params, 4); err != nil {
		return params, domain.ValidationError("parameters", "invalid node update parameters")
	}
	return params, nil
}

// ParseCoreConfigApplyParams strictly parses validated config.apply params.
func ParseCoreConfigApplyParams(raw string) (CoreConfigApplyParams, error) {
	var params CoreConfigApplyParams
	if err := agentproto.DecodeStrict([]byte(raw), &params, 4); err != nil {
		return params, domain.ValidationError("parameters", "invalid config apply parameters")
	}
	if err := validateCoreConfigApplyParams(params); err != nil {
		return params, err
	}
	return params, nil
}

// ParseCoreInstanceParams strictly parses validated lifecycle params.
func ParseCoreInstanceParams(raw string) (CoreInstanceParams, error) {
	var params CoreInstanceParams
	if err := agentproto.DecodeStrict([]byte(raw), &params, 4); err != nil {
		return params, domain.ValidationError("parameters", "invalid instance task parameters")
	}
	if err := validateCoreInstanceParams(params); err != nil {
		return params, err
	}
	return params, nil
}

func validateCoreInstanceParams(params CoreInstanceParams) error {
	if _, err := domain.ParseID(params.InstanceID); err != nil {
		return domain.ValidationError("parameters", "invalid instance_id")
	}
	if err := domain.ValidateInstanceName(params.InstanceName); err != nil {
		return domain.ValidationError("parameters", "invalid instance_name")
	}
	return nil
}

func validateCoreConfigApplyParams(params CoreConfigApplyParams) error {
	if _, err := domain.ParseID(params.InstanceID); err != nil {
		return domain.ValidationError("parameters", "invalid instance_id")
	}
	if params.Generation < 1 {
		return domain.ValidationError("parameters", "generation must be >= 1")
	}
	if err := domain.ValidateSHA256Hex("config_sha256", params.ConfigSHA256); err != nil {
		return domain.ValidationError("parameters", "invalid config_sha256")
	}
	if err := domain.ValidateSHA256Hex("certificate_fingerprint", params.CertificateFingerprint); err != nil {
		return domain.ValidationError("parameters", "invalid certificate_fingerprint")
	}
	if params.PreviousGeneration < 0 {
		return domain.ValidationError("parameters", "invalid previous_generation")
	}
	if params.PreviousGeneration == 0 {
		if params.PreviousConfigSHA256 != "" || params.PreviousCertificateFingerprint != "" {
			return domain.ValidationError("parameters", "previous fields require previous_generation")
		}
		return nil
	}
	if err := domain.ValidateSHA256Hex("previous_config_sha256", params.PreviousConfigSHA256); err != nil {
		return domain.ValidationError("parameters", "invalid previous_config_sha256")
	}
	if err := domain.ValidateSHA256Hex("previous_certificate_fingerprint", params.PreviousCertificateFingerprint); err != nil {
		return domain.ValidationError("parameters", "invalid previous_certificate_fingerprint")
	}
	return nil
}

var (
	targetIDPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	errorCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)
)

// KnownTaskType reports whether type is in the M4 closed task registry.
func KnownTaskType(taskType string) bool { return allowedTaskTypes[taskType] }

// TaskTypes returns the closed M4 task type list.
func TaskTypes() []string {
	return []string{
		TaskDiagnosticsCollect, TaskTestEcho, TaskTestHelperPing,
		TaskCoreConfigApply, TaskCoreInstanceStart, TaskCoreInstanceStop,
		TaskCoreInstanceRestart, TaskCoreInstanceStatus,
		TaskCoreSessionsList, TaskCoreSessionsKick,
		TaskFirewallObserve, TaskFirewallApply, TaskFirewallRollback, TaskPortCheck,
		TaskNodeBackupCreate, TaskNodeBackupVerify, TaskNodeBackupRestore, TaskNodeUpdateApply,
	}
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
	if len(raw) > 16384 {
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
	case TaskCoreConfigApply:
		var params CoreConfigApplyParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 4); err != nil {
			return "", domain.ValidationError("parameters", "invalid config apply parameters")
		}
		if err := validateCoreConfigApplyParams(params); err != nil {
			return "", err
		}
		data, _ := json.Marshal(params)
		return string(data), nil
	case TaskCoreInstanceStart, TaskCoreInstanceStop, TaskCoreInstanceRestart, TaskCoreInstanceStatus, TaskCoreSessionsList:
		var params CoreInstanceParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 4); err != nil {
			return "", domain.ValidationError("parameters", "invalid instance task parameters")
		}
		if err := validateCoreInstanceParams(params); err != nil {
			return "", err
		}
		data, _ := json.Marshal(params)
		return string(data), nil
	case TaskFirewallObserve:
		var params emptyParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 8); err != nil {
			return "", domain.ValidationError("parameters", "invalid parameters")
		}
		return "{}", nil
	case TaskFirewallApply:
		var params FirewallApplyParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 8); err != nil {
			return "", domain.ValidationError("parameters", "invalid firewall parameters")
		}
		if err := network.Validate(params.Rules); err != nil {
			return "", domain.ValidationError("parameters", "invalid firewall rules")
		}
		if params.ProfileID != "" {
			if _, err := domain.ParseID(params.ProfileID); err != nil {
				return "", domain.ValidationError("parameters", "invalid profile_id")
			}
		}
		data, _ := json.Marshal(params)
		return string(data), nil
	case TaskFirewallRollback:
		var params FirewallRollbackParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 4); err != nil {
			return "", domain.ValidationError("parameters", "invalid firewall rollback parameters")
		}
		if len(params.SnapshotID) < 16 || len(params.SnapshotID) > 64 {
			return "", domain.ValidationError("parameters", "invalid snapshot_id")
		}
		for _, ch := range params.SnapshotID {
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
				return "", domain.ValidationError("parameters", "invalid snapshot_id")
			}
		}
		data, _ := json.Marshal(params)
		return string(data), nil
	case TaskPortCheck:
		var params PortCheckParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 4); err != nil {
			return "", domain.ValidationError("parameters", "invalid port check parameters")
		}
		if params.Protocol != "udp" && params.Protocol != "tcp" {
			return "", domain.ValidationError("parameters", "protocol must be udp or tcp")
		}
		if len(params.Ports) < 1 || len(params.Ports) > 64 {
			return "", domain.ValidationError("parameters", "ports must contain 1-64 entries")
		}
		seen := map[int]bool{}
		for _, port := range params.Ports {
			if port < 1 || port > 65535 || seen[port] {
				return "", domain.ValidationError("parameters", "invalid or duplicate port")
			}
			seen[port] = true
		}
		if params.AllocationID != "" {
			if _, err := domain.ParseID(params.AllocationID); err != nil {
				return "", domain.ValidationError("parameters", "invalid allocation_id")
			}
		}
		data, _ := json.Marshal(params)
		return string(data), nil
	case TaskNodeBackupCreate, TaskNodeBackupVerify, TaskNodeBackupRestore:
		var params NodeBackupParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 4); err != nil {
			return "", domain.ValidationError("parameters", "invalid node backup parameters")
		}
		if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{7,63}$`).MatchString(params.BackupID) {
			return "", domain.ValidationError("parameters", "invalid backup_id")
		}
		if params.RestoreID != "" {
			if _, err := domain.ParseID(params.RestoreID); err != nil {
				return "", domain.ValidationError("parameters", "invalid restore_id")
			}
		}
		data, _ := json.Marshal(params)
		return string(data), nil
	case TaskNodeUpdateApply:
		var params NodeUpdateApplyParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 4); err != nil {
			return "", domain.ValidationError("parameters", "invalid node update parameters")
		}
		if _, err := domain.ParseID(params.UpdateID); err != nil {
			return "", domain.ValidationError("parameters", "invalid update_id")
		}
		if params.PlanID != "" {
			if _, err := domain.ParseID(params.PlanID); err != nil {
				return "", domain.ValidationError("parameters", "invalid plan_id")
			}
		}
		if _, err := release.CompareVersions(params.Version, params.Version); err != nil {
			return "", domain.ValidationError("parameters", "invalid version")
		}
		if err := domain.ValidateSHA256Hex("parameters", params.BundleSHA256); err != nil {
			return "", domain.ValidationError("parameters", "invalid bundle_sha256")
		}
		if len(params.PublicKeyHex) != 64 || strings.ToLower(params.PublicKeyHex) != params.PublicKeyHex {
			return "", domain.ValidationError("parameters", "invalid public_key_hex")
		}
		for _, ch := range params.PublicKeyHex {
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
				return "", domain.ValidationError("parameters", "invalid public_key_hex")
			}
		}
		data, _ := json.Marshal(params)
		return string(data), nil
	case TaskCoreSessionsKick:
		var params CoreSessionsKickParams
		if err := agentproto.DecodeStrict([]byte(raw), &params, 4); err != nil {
			return "", domain.ValidationError("parameters", "invalid session kick parameters")
		}
		if err := validateCoreInstanceParams(CoreInstanceParams{InstanceID: params.InstanceID, InstanceName: params.InstanceName}); err != nil {
			return "", err
		}
		if len(params.AuthIDs) < 1 || len(params.AuthIDs) > 64 {
			return "", domain.ValidationError("parameters", "auth_ids must contain 1-64 ids")
		}
		seen := map[string]bool{}
		for i, id := range params.AuthIDs {
			if _, err := domain.ParseID(id); err != nil {
				return "", domain.ValidationError("parameters", "invalid auth id")
			}
			if seen[id] {
				return "", domain.ValidationError("parameters", "duplicate auth id")
			}
			seen[id] = true
			params.AuthIDs[i] = id
		}
		data, _ := json.Marshal(params)
		return string(data), nil
	default:
		return "", domain.NewError(domain.ProblemValidationFailed, "unsupported operation type")
	}
}

type preconditionsParams struct {
	ExpectedGeneration   *int64  `json:"expected_generation,omitempty"`
	ExpectedConfigSHA256 *string `json:"expected_config_sha256,omitempty"`
}

// Preconditions is the parsed M5 precondition object.
type Preconditions struct {
	ExpectedGeneration   *int64
	ExpectedConfigSHA256 *string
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
	if params.ExpectedConfigSHA256 != nil {
		if err := domain.ValidateSHA256Hex("preconditions", *params.ExpectedConfigSHA256); err != nil {
			return "", domain.ValidationError("preconditions", "expected_config_sha256 must be 64 lowercase hex characters")
		}
	}
	data, _ := json.Marshal(params)
	return string(data), nil
}

// ParsePreconditionsFull returns the full validated precondition object.
func ParsePreconditionsFull(raw string) (Preconditions, error) {
	var out Preconditions
	if strings.TrimSpace(raw) == "" {
		return out, nil
	}
	var params preconditionsParams
	if err := agentproto.DecodeStrict([]byte(raw), &params, 8); err != nil {
		return out, err
	}
	if params.ExpectedGeneration != nil && *params.ExpectedGeneration < 0 {
		return out, domain.ValidationError("preconditions", "expected_generation must be non-negative")
	}
	if params.ExpectedConfigSHA256 != nil {
		if err := domain.ValidateSHA256Hex("preconditions", *params.ExpectedConfigSHA256); err != nil {
			return out, err
		}
	}
	out.ExpectedGeneration = params.ExpectedGeneration
	out.ExpectedConfigSHA256 = params.ExpectedConfigSHA256
	return out, nil
}

// ParsePreconditions returns expected generation (0 if not constrained).
func ParsePreconditions(raw string) (int64, bool, error) {
	full, err := ParsePreconditionsFull(raw)
	if err != nil {
		return 0, false, err
	}
	if full.ExpectedGeneration == nil {
		return 0, false, nil
	}
	return *full.ExpectedGeneration, true, nil
}

// ValidateTarget validates target type/id for M4 local tasks.
func ValidateTarget(targetType, targetID string) error {
	switch targetType {
	case "server", "instance", "test", "session", "network", "network_observe", "network_probe":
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
