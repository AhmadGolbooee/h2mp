package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/helper"
	"h2mp.local/h2mp/internal/ops"
)

type desiredStateCP interface {
	DesiredState(ctx context.Context, agentID, instanceID string, generation int64) (agentproto.DesiredStateResponse, error)
}

type coreTaskResult struct {
	InstanceID             string `json:"instance_id"`
	InstanceName           string `json:"instance_name,omitempty"`
	Generation             int64  `json:"generation,omitempty"`
	ConfigSHA256           string `json:"config_sha256,omitempty"`
	CertificateFingerprint string `json:"certificate_fingerprint,omitempty"`
	Applied                bool   `json:"applied"`
	RolledBack             bool   `json:"rolled_back"`
	RolledBackGeneration   int64  `json:"rolled_back_generation,omitempty"`
	Restarted              bool   `json:"restarted"`
	CertificateReloaded    bool   `json:"certificate_reloaded"`
	UnitState              string `json:"unit_state,omitempty"`
	MainPID                int    `json:"main_pid,omitempty"`
	StatsOK                bool   `json:"stats_ok"`
	Healthy                bool   `json:"healthy"`
}

type helperServiceState struct {
	Unit          string `json:"unit"`
	ActiveState   string `json:"active_state"`
	SubState      string `json:"sub_state"`
	UnitFileState string `json:"unit_file_state"`
	MainPID       int    `json:"main_pid"`
}

type helperServiceActionResult struct {
	Unit   string             `json:"unit"`
	Action string             `json:"action"`
	State  helperServiceState `json:"state"`
}

type helperCoreWriteResult struct {
	Written string `json:"written"`
	Mode    string `json:"mode"`
	Bytes   int    `json:"bytes"`
}

func (rt *Runtime) executeAssignmentTask(ctx context.Context, a agentproto.Assignment, canonical string) executionOutcome {
	if strings.HasPrefix(a.Type, "core.") {
		return rt.executeCoreTask(ctx, a, canonical)
	}
	if strings.HasPrefix(a.Type, "network.") {
		return rt.executeNetworkTask(ctx, a, canonical)
	}
	if strings.HasPrefix(a.Type, "backup.") || strings.HasPrefix(a.Type, "update.") {
		return rt.executeNodeLifecycleTask(ctx, a, canonical)
	}
	return executeTask(ctx, rt.helper, a.TaskID, a.Attempt, a.Type, canonical)
}

func coreFailure(class, code, message string, res coreTaskResult) executionOutcome {
	data, _ := json.Marshal(res)
	return executionOutcome{Result: data, ErrorClass: class, ErrorCode: code, ErrorMessage: message}
}

func (rt *Runtime) nextCoreHelperID(taskID string, attempt int, step *int) string {
	*step++
	return helperRequestID(taskID, attempt) + "-" + strconv.Itoa(*step)
}

func (rt *Runtime) callHelperStep(ctx context.Context, taskID string, attempt int, step *int, op string, params any, dst any) executionOutcome {
	id := rt.nextCoreHelperID(taskID, attempt, step)
	resp, err := rt.helper.Call(ctx, id, op, params)
	if err != nil {
		return helperFailure(err)
	}
	return decodeHelperResult(resp, id, dst)
}

func (rt *Runtime) writeDesiredFiles(ctx context.Context, taskID string, attempt int, step *int, desired agentproto.DesiredStateResponse, includeConfig bool) executionOutcome {
	write := func(op, name, content, expectedWritten, expectedMode string) executionOutcome {
		params := map[string]any{"instance": desired.InstanceName, "content": content, "sha256": core.SHA256Hex([]byte(content))}
		if name != "" {
			params["name"] = name
		}
		var out helperCoreWriteResult
		oc := rt.callHelperStep(ctx, taskID, attempt, step, op, params, &out)
		if !oc.success() {
			return oc
		}
		if out.Written != expectedWritten || out.Mode != expectedMode || out.Bytes != len(content) {
			return failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "unexpected helper write result")
		}
		return executionOutcome{Result: oc.Result}
	}
	certBase := "instances/" + desired.InstanceName + "/tls/"
	if oc := write(helper.OpCoreCertWrite, "fullchain.pem", desired.Certificate.CertPEM, certBase+"fullchain.pem", "0640"); !oc.success() {
		return oc
	}
	if oc := write(helper.OpCoreCertWrite, "privkey.pem", desired.Certificate.KeyPEM, certBase+"privkey.pem", "0600"); !oc.success() {
		return oc
	}
	if desired.ClientCAPEM != "" {
		if oc := write(helper.OpCoreCertWrite, "client-ca.pem", desired.ClientCAPEM, certBase+"client-ca.pem", "0640"); !oc.success() {
			return oc
		}
	}
	if desired.ECHKeyPEM != "" {
		if oc := write(helper.OpCoreCertWrite, "ech-keys.pem", desired.ECHKeyPEM, certBase+"ech-keys.pem", "0600"); !oc.success() {
			return oc
		}
	}
	if includeConfig {
		if oc := write(helper.OpCoreConfigWrite, "", desired.ConfigYAML, "instances/"+desired.InstanceName+"/config.yaml", "0640"); !oc.success() {
			return oc
		}
	}
	return executionOutcome{Result: json.RawMessage(`{}`)}
}

func (rt *Runtime) coreServiceStatus(ctx context.Context, taskID string, attempt int, step *int, instanceName string) (helperServiceState, executionOutcome) {
	var state helperServiceState
	oc := rt.callHelperStep(ctx, taskID, attempt, step, helper.OpServiceStatus, map[string]any{"instance": instanceName}, &state)
	if !oc.success() {
		return state, oc
	}
	if state.ActiveState == "" {
		return state, failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed helper service status")
	}
	return state, executionOutcome{Result: oc.Result}
}

func (rt *Runtime) coreServiceAction(ctx context.Context, taskID string, attempt int, step *int, op, instanceName string) (helperServiceState, executionOutcome) {
	var out helperServiceActionResult
	oc := rt.callHelperStep(ctx, taskID, attempt, step, op, map[string]any{"instance": instanceName}, &out)
	if !oc.success() {
		return helperServiceState{}, oc
	}
	if out.State.ActiveState == "" {
		return out.State, failureOutcome(agentproto.ErrorClassPermanent, "helper_protocol_error", "malformed helper service result")
	}
	return out.State, executionOutcome{Result: oc.Result}
}

func classifyDesiredStateError(err error) executionOutcome {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		if apiErr.Code == agentproto.ProblemNotFound || apiErr.Code == agentproto.ProblemUnknownTask || apiErr.Status == 404 {
			return failureOutcome(agentproto.ErrorClassPermanent, "desired_state_missing", "desired state not found")
		}
		if apiErr.Status == 409 {
			return failureOutcome(agentproto.ErrorClassPrecondition, "desired_state_conflict", "desired state is not active")
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return failureOutcome(agentproto.ErrorClassTransient, "desired_state_timeout", "desired state request timed out")
	}
	if isTransientCPError(err) {
		return failureOutcome(agentproto.ErrorClassTransient, "desired_state_unavailable", "desired state temporarily unavailable")
	}
	return failureOutcome(agentproto.ErrorClassPermanent, "desired_state_unavailable", "desired state unavailable")
}

func (rt *Runtime) validateDesiredState(resp agentproto.DesiredStateResponse, instanceID string, generation int64) error {
	if resp.InstanceID != instanceID {
		return errors.New("instance mismatch")
	}
	if resp.Generation < 1 || (generation > 0 && resp.Generation != generation) {
		return errors.New("generation mismatch")
	}
	if _, err := core.PathsForInstance(resp.InstanceName); err != nil {
		return errors.New("invalid instance name")
	}
	if resp.UnitName != "h2mp-instance@"+resp.InstanceName+".service" {
		return errors.New("invalid unit name")
	}
	if err := core.VerifyConfigYAML(resp.ConfigYAML, resp.ConfigSHA256); err != nil {
		return err
	}
	if _, _, err := core.ExtractStatsEndpoint(resp.ConfigYAML); err != nil {
		return err
	}
	if _, err := core.ValidateCertificateBundle(resp.Certificate.CertPEM, resp.Certificate.KeyPEM, resp.Certificate.FingerprintSHA256, resp.Certificate.SANs, rt.now()); err != nil {
		return err
	}
	if resp.ClientCAPEM != "" {
		if err := core.ValidateClientCAPEM(resp.ClientCAPEM); err != nil {
			return err
		}
	}
	if resp.ECHKeyPEM != "" {
		if err := core.ValidateECHKeyPEM(resp.ECHKeyPEM); err != nil {
			return err
		}
		if !strings.Contains(resp.ConfigYAML, "ech:\n") {
			return errors.New("desired state ECH key without ECH server config")
		}
	}
	return nil
}

func (rt *Runtime) fetchDesiredState(ctx context.Context, client desiredStateCP, instanceID string, generation int64) (agentproto.DesiredStateResponse, executionOutcome) {
	var resp agentproto.DesiredStateResponse
	raw, err := client.DesiredState(ctx, rt.identity.AgentID, instanceID, generation)
	if err != nil {
		return resp, classifyDesiredStateError(err)
	}
	if err := rt.validateDesiredState(raw, instanceID, generation); err != nil {
		return resp, failureOutcome(agentproto.ErrorClassPermanent, "desired_state_invalid", "desired state failed validation")
	}
	return raw, executionOutcome{}
}

func checkDesiredPreconditions(pre ops.Preconditions, desired agentproto.DesiredStateResponse) *executionOutcome {
	if pre.ExpectedGeneration != nil && int64(*pre.ExpectedGeneration) != desired.Generation {
		out := failureOutcome(agentproto.ErrorClassPrecondition, "stale_generation", "expected generation does not match active configuration")
		return &out
	}
	if pre.ExpectedConfigSHA256 != nil && *pre.ExpectedConfigSHA256 != desired.ConfigSHA256 {
		out := failureOutcome(agentproto.ErrorClassPrecondition, "stale_generation", "expected config hash does not match active configuration")
		return &out
	}
	return nil
}

func (rt *Runtime) checkCoreHealth(ctx context.Context, desired agentproto.DesiredStateResponse) (helperServiceState, bool) {
	var state helperServiceState
	listen, secret, err := core.ExtractStatsEndpoint(desired.ConfigYAML)
	if err != nil {
		return state, false
	}
	statsTimeout := rt.coreHealthTimeout
	if statsTimeout > 2*time.Second {
		statsTimeout = 2 * time.Second
	}
	if statsTimeout <= 0 {
		statsTimeout = time.Second
	}
	statsClient, err := core.NewStatsClient(listen, secret, statsTimeout)
	if err != nil {
		return state, false
	}
	deadline := time.Now().Add(rt.coreHealthTimeout)
	step := 100
	for {
		if ctx.Err() != nil {
			return state, false
		}
		var oc executionOutcome
		state, oc = rt.coreServiceStatus(ctx, "core-health", 1, &step, desired.InstanceName)
		if oc.success() && state.ActiveState == "active" {
			callCtx, cancel := context.WithTimeout(ctx, statsTimeout)
			_, statsErr := statsClient.Traffic(callCtx)
			cancel()
			if statsErr == nil {
				return state, true
			}
		}
		if !time.Now().Before(deadline) {
			return state, false
		}
		timer := time.NewTimer(rt.coreHealthPoll)
		select {
		case <-ctx.Done():
			timer.Stop()
			return state, false
		case <-timer.C:
		}
	}
}

func (rt *Runtime) cacheDesiredMetadata(desired agentproto.DesiredStateResponse) {
	meta, err := json.Marshal(map[string]any{
		"generation": desired.Generation, "config_sha256": desired.ConfigSHA256,
		"certificate_fingerprint": desired.Certificate.FingerprintSHA256,
	})
	if err != nil {
		return
	}
	if _, err := rt.cache.Put(desired.InstanceName, desired.Generation, meta); err != nil {
		rt.logger.Error("agent_desired_cache_failed", "instance", desired.InstanceName, "generation", desired.Generation)
	}
}

func helperActionOutcomeError(oc executionOutcome, res coreTaskResult) executionOutcome {
	class := oc.ErrorClass
	code := oc.ErrorCode
	message := oc.ErrorMessage
	if code == "helper_operation_failed" || code == "helper_protocol_error" {
		class = agentproto.ErrorClassPermanent
		code = "core_startup_failed"
		message = "core service operation failed"
	}
	if class == "" {
		class = agentproto.ErrorClassPermanent
	}
	return coreFailure(class, code, message, res)
}

func (rt *Runtime) executeCoreTask(ctx context.Context, a agentproto.Assignment, canonical string) executionOutcome {
	pre, err := ops.ParsePreconditionsFull(string(a.Preconditions))
	if err != nil {
		return failureOutcome(agentproto.ErrorClassValidation, "invalid_preconditions", "task preconditions are invalid")
	}
	client, ok := rt.client.(desiredStateCP)
	if !ok {
		return failureOutcome(agentproto.ErrorClassPermanent, "desired_state_unavailable", "desired state client unavailable")
	}
	switch a.Type {
	case ops.TaskCoreConfigApply:
		return rt.executeCoreConfigApply(ctx, a, canonical, pre, client)
	case ops.TaskCoreInstanceStart, ops.TaskCoreInstanceStop, ops.TaskCoreInstanceRestart, ops.TaskCoreInstanceStatus:
		return rt.executeCoreLifecycle(ctx, a, canonical, pre, client)
	case ops.TaskCoreSessionsList:
		return rt.executeCoreSessionsList(ctx, a, canonical, client)
	case ops.TaskCoreSessionsKick:
		return rt.executeCoreSessionsKick(ctx, a, canonical, client)
	default:
		return failureOutcome(agentproto.ErrorClassValidation, "unsupported_operation", "unsupported operation type")
	}
}

func (rt *Runtime) executeCoreConfigApply(ctx context.Context, a agentproto.Assignment, canonical string, pre ops.Preconditions, client desiredStateCP) executionOutcome {
	params, err := ops.ParseCoreConfigApplyParams(canonical)
	if err != nil {
		return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "invalid config apply parameters")
	}
	if err := rt.syncAuthdBeforeApply(ctx); err != nil {
		return failureOutcome(agentproto.ErrorClassTransient, "authd_unavailable", "local authd policy sync failed")
	}
	target, fetchOut := rt.fetchDesiredState(ctx, client, params.InstanceID, params.Generation)
	if !fetchOut.success() {
		return fetchOut
	}
	if target.ConfigSHA256 != params.ConfigSHA256 || target.Certificate.FingerprintSHA256 != params.CertificateFingerprint {
		return failureOutcome(agentproto.ErrorClassPrecondition, "stale_generation", "desired state does not match operation parameters")
	}
	var previous *agentproto.DesiredStateResponse
	if params.PreviousGeneration > 0 {
		prev, prevOut := rt.fetchDesiredState(ctx, client, params.InstanceID, params.PreviousGeneration)
		if !prevOut.success() {
			return prevOut
		}
		if prev.InstanceName != target.InstanceName || prev.ConfigSHA256 != params.PreviousConfigSHA256 || prev.Certificate.FingerprintSHA256 != params.PreviousCertificateFingerprint {
			return failureOutcome(agentproto.ErrorClassPrecondition, "stale_generation", "previous desired state does not match operation parameters")
		}
		previous = &prev
	}
	if pre.ExpectedGeneration != nil && int64(*pre.ExpectedGeneration) != params.PreviousGeneration {
		return failureOutcome(agentproto.ErrorClassPrecondition, "stale_generation", "expected generation does not match active configuration")
	}
	if pre.ExpectedConfigSHA256 != nil {
		if params.PreviousGeneration == 0 || *pre.ExpectedConfigSHA256 != params.PreviousConfigSHA256 {
			return failureOutcome(agentproto.ErrorClassPrecondition, "stale_generation", "expected config hash does not match active configuration")
		}
	}
	baseResult := coreTaskResult{
		InstanceID: params.InstanceID, InstanceName: target.InstanceName, Generation: target.Generation,
		ConfigSHA256: target.ConfigSHA256, CertificateFingerprint: target.Certificate.FingerprintSHA256,
	}
	step := 0
	// Certificate-only change: same rendered config hash, different cert fingerprint.
	if previous != nil && target.ConfigSHA256 == previous.ConfigSHA256 && target.Certificate.FingerprintSHA256 != previous.Certificate.FingerprintSHA256 {
		if oc := rt.writeDesiredFiles(ctx, a.TaskID, a.Attempt, &step, target, false); !oc.success() {
			rbCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			rbOut := rt.writeDesiredFiles(rbCtx, a.TaskID, a.Attempt, &step, *previous, false)
			_, rbHealthy := rt.checkCoreHealth(rbCtx, *previous)
			cancel()
			res := baseResult
			res.RolledBack = rbOut.success() && rbHealthy
			if res.RolledBack {
				res.RolledBackGeneration = previous.Generation
				return coreFailure(agentproto.ErrorClassPermanent, "core_config_write_failed", "core certificate update failed; rolled back", res)
			}
			return coreFailure(agentproto.ErrorClassRollbackFailed, "core_rollback_failed", "core certificate update and rollback failed", res)
		}
		state, healthy := rt.checkCoreHealth(ctx, target)
		if healthy {
			rt.cacheDesiredMetadata(target)
			res := baseResult
			res.Applied = true
			res.Restarted = false
			res.CertificateReloaded = true
			res.UnitState = state.ActiveState
			res.MainPID = state.MainPID
			res.StatsOK = true
			res.Healthy = true
			data, _ := json.Marshal(res)
			return executionOutcome{Result: data}
		}
		rbCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		rbOut := rt.writeDesiredFiles(rbCtx, a.TaskID, a.Attempt, &step, *previous, false)
		_, rbHealthy := rt.checkCoreHealth(rbCtx, *previous)
		cancel()
		res := baseResult
		res.UnitState = state.ActiveState
		res.MainPID = state.MainPID
		res.RolledBack = rbOut.success() && rbHealthy
		if res.RolledBack {
			res.RolledBackGeneration = previous.Generation
			return coreFailure(agentproto.ErrorClassPermanent, "core_startup_failed", "core certificate update failed; rolled back", res)
		}
		return coreFailure(agentproto.ErrorClassRollbackFailed, "core_rollback_failed", "core certificate update and rollback failed", res)
	}

	if oc := rt.writeDesiredFiles(ctx, a.TaskID, a.Attempt, &step, target, true); !oc.success() {
		if previous != nil {
			rbCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			rbOut := rt.writeDesiredFiles(rbCtx, a.TaskID, a.Attempt, &step, *previous, true)
			cancel()
			res := baseResult
			res.RolledBack = rbOut.success()
			if res.RolledBack {
				res.RolledBackGeneration = previous.Generation
				return coreFailure(agentproto.ErrorClassPermanent, "core_config_write_failed", "core config write failed; rolled back", res)
			}
			return coreFailure(agentproto.ErrorClassRollbackFailed, "core_rollback_failed", "core config write and rollback failed", res)
		}
		return coreFailure(agentproto.ErrorClassPermanent, "core_config_write_failed", "core config write failed", baseResult)
	}
	state, actOut := rt.coreServiceAction(ctx, a.TaskID, a.Attempt, &step, helper.OpServiceRestart, target.InstanceName)
	healthy := false
	if actOut.success() {
		state, healthy = rt.checkCoreHealth(ctx, target)
	}
	if actOut.success() && healthy {
		rt.cacheDesiredMetadata(target)
		res := baseResult
		res.Applied = true
		res.Restarted = true
		res.UnitState = state.ActiveState
		res.MainPID = state.MainPID
		res.StatsOK = true
		res.Healthy = true
		data, _ := json.Marshal(res)
		return executionOutcome{Result: data}
	}
	// Startup/health failure: restore previous files/config or stop first apply.
	rbCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res := baseResult
	res.UnitState = state.ActiveState
	res.MainPID = state.MainPID
	if previous != nil {
		rbWrite := rt.writeDesiredFiles(rbCtx, a.TaskID, a.Attempt, &step, *previous, true)
		rbState, rbAct := rt.coreServiceAction(rbCtx, a.TaskID, a.Attempt, &step, helper.OpServiceRestart, previous.InstanceName)
		rbHealthy := false
		if rbWrite.success() && rbAct.success() {
			rbState, rbHealthy = rt.checkCoreHealth(rbCtx, *previous)
		}
		if rbWrite.success() && rbAct.success() && rbHealthy {
			res.RolledBack = true
			res.RolledBackGeneration = previous.Generation
			res.UnitState = rbState.ActiveState
			res.MainPID = rbState.MainPID
			res.StatsOK = true
			return coreFailure(agentproto.ErrorClassPermanent, "core_startup_failed", "core startup failed; rolled back", res)
		}
		res.RolledBack = false
		res.UnitState = rbState.ActiveState
		res.MainPID = rbState.MainPID
		return coreFailure(agentproto.ErrorClassRollbackFailed, "core_rollback_failed", "core startup failed and rollback failed", res)
	}
	stopState, stopOut := rt.coreServiceAction(rbCtx, a.TaskID, a.Attempt, &step, helper.OpServiceStop, target.InstanceName)
	if stopOut.success() {
		res.UnitState = stopState.ActiveState
		res.MainPID = stopState.MainPID
		res.RolledBack = false
		return coreFailure(agentproto.ErrorClassPermanent, "core_startup_failed", "core startup failed", res)
	}
	return coreFailure(agentproto.ErrorClassRollbackFailed, "core_rollback_failed", "core startup failed and cleanup failed", res)
}

func statsFailureOutcome(err error) executionOutcome {
	if err == nil {
		return failureOutcome(agentproto.ErrorClassPermanent, "stats_unavailable", "core stats unavailable")
	}
	var statsErr *core.StatsError
	if errors.As(err, &statsErr) {
		switch statsErr.Code {
		case core.StatsCodeTimeout, core.StatsCodeUnavailable:
			return failureOutcome(agentproto.ErrorClassTransient, statsErr.Code, "core stats temporarily unavailable")
		case core.StatsCodeUnauthorized, core.StatsCodeMalformed, core.StatsCodeProtocol, core.StatsCodeInvalidConfig:
			return failureOutcome(agentproto.ErrorClassPermanent, statsErr.Code, "core stats rejected or invalid")
		}
	}
	return failureOutcome(agentproto.ErrorClassTransient, "stats_unavailable", "core stats unavailable")
}

func (rt *Runtime) executeCoreSessionsList(ctx context.Context, a agentproto.Assignment, canonical string, client desiredStateCP) executionOutcome {
	params, err := ops.ParseCoreInstanceParams(canonical)
	if err != nil {
		return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "invalid session list parameters")
	}
	desired, fetchOut := rt.fetchDesiredState(ctx, client, params.InstanceID, 0)
	if !fetchOut.success() {
		return fetchOut
	}
	if desired.InstanceID != params.InstanceID || desired.InstanceName != params.InstanceName {
		return failureOutcome(agentproto.ErrorClassPermanent, "desired_state_invalid", "desired state instance mismatch")
	}
	listen, secret, err := core.ExtractStatsEndpoint(desired.ConfigYAML)
	if err != nil {
		return failureOutcome(agentproto.ErrorClassPermanent, "stats_invalid_config", "core stats endpoint unavailable")
	}
	clientStats, err := core.NewStatsClient(listen, secret, 2*time.Second)
	if err != nil {
		return statsFailureOutcome(err)
	}
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	online, err := clientStats.Online(callCtx)
	cancel()
	if err != nil {
		return statsFailureOutcome(err)
	}
	type session struct {
		SessionID   string `json:"session_id"`
		OnlineCount int64  `json:"online_count"`
	}
	sessions := make([]session, 0, len(online))
	for id, count := range online {
		if count > 0 {
			sessions = append(sessions, session{SessionID: id, OnlineCount: count})
		}
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].SessionID < sessions[j].SessionID })
	payload, _ := json.Marshal(map[string]any{
		"instance_id": desired.InstanceID, "instance_name": desired.InstanceName, "sessions": sessions,
	})
	return executionOutcome{Result: payload}
}

func (rt *Runtime) executeCoreSessionsKick(ctx context.Context, a agentproto.Assignment, canonical string, client desiredStateCP) executionOutcome {
	params, err := ops.ParseCoreSessionsKickParams(canonical)
	if err != nil {
		return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "invalid session kick parameters")
	}
	desired, fetchOut := rt.fetchDesiredState(ctx, client, params.InstanceID, 0)
	if !fetchOut.success() {
		return fetchOut
	}
	if desired.InstanceID != params.InstanceID || desired.InstanceName != params.InstanceName {
		return failureOutcome(agentproto.ErrorClassPermanent, "desired_state_invalid", "desired state instance mismatch")
	}
	listen, secret, err := core.ExtractStatsEndpoint(desired.ConfigYAML)
	if err != nil {
		return failureOutcome(agentproto.ErrorClassPermanent, "stats_invalid_config", "core stats endpoint unavailable")
	}
	clientStats, err := core.NewStatsClient(listen, secret, 2*time.Second)
	if err != nil {
		return statsFailureOutcome(err)
	}
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	err = clientStats.Kick(callCtx, params.AuthIDs)
	cancel()
	if err != nil {
		return statsFailureOutcome(err)
	}
	payload, _ := json.Marshal(map[string]any{
		"instance_id": desired.InstanceID, "instance_name": desired.InstanceName,
		"auth_ids": params.AuthIDs, "kicked": true, "one_shot": true,
	})
	return executionOutcome{Result: payload}
}

func (rt *Runtime) executeCoreLifecycle(ctx context.Context, a agentproto.Assignment, canonical string, pre ops.Preconditions, client desiredStateCP) executionOutcome {
	params, err := ops.ParseCoreInstanceParams(canonical)
	if err != nil {
		return failureOutcome(agentproto.ErrorClassValidation, "invalid_parameters", "invalid instance task parameters")
	}
	step := 0
	if a.Type == ops.TaskCoreInstanceStop {
		// If preconditions constrain active state, verify them when available.
		if pre.ExpectedGeneration != nil || pre.ExpectedConfigSHA256 != nil {
			desired, fetchOut := rt.fetchDesiredState(ctx, client, params.InstanceID, 0)
			if !fetchOut.success() {
				return fetchOut
			}
			if desired.InstanceName != params.InstanceName {
				return failureOutcome(agentproto.ErrorClassPermanent, "desired_state_invalid", "desired state instance mismatch")
			}
			if fail := checkDesiredPreconditions(pre, desired); fail != nil {
				return *fail
			}
		}
		state, actOut := rt.coreServiceAction(ctx, a.TaskID, a.Attempt, &step, helper.OpServiceStop, params.InstanceName)
		res := coreTaskResult{InstanceID: params.InstanceID, InstanceName: params.InstanceName, Healthy: false, StatsOK: false}
		if !actOut.success() {
			return helperActionOutcomeError(actOut, res)
		}
		res.UnitState = state.ActiveState
		res.MainPID = state.MainPID
		data, _ := json.Marshal(res)
		return executionOutcome{Result: data}
	}
	desired, fetchOut := rt.fetchDesiredState(ctx, client, params.InstanceID, 0)
	if !fetchOut.success() {
		return fetchOut
	}
	if desired.InstanceID != params.InstanceID || desired.InstanceName != params.InstanceName {
		return failureOutcome(agentproto.ErrorClassPermanent, "desired_state_invalid", "desired state instance mismatch")
	}
	if fail := checkDesiredPreconditions(pre, desired); fail != nil {
		return *fail
	}
	base := coreTaskResult{
		InstanceID: desired.InstanceID, InstanceName: desired.InstanceName, Generation: desired.Generation,
		ConfigSHA256: desired.ConfigSHA256, CertificateFingerprint: desired.Certificate.FingerprintSHA256,
	}
	switch a.Type {
	case ops.TaskCoreInstanceStatus:
		state, statusOut := rt.coreServiceStatus(ctx, a.TaskID, a.Attempt, &step, desired.InstanceName)
		if !statusOut.success() {
			return helperActionOutcomeError(statusOut, base)
		}
		base.UnitState = state.ActiveState
		base.MainPID = state.MainPID
		statsOK := false
		if state.ActiveState == "active" {
			if listen, secret, err := core.ExtractStatsEndpoint(desired.ConfigYAML); err == nil {
				timeout := rt.coreHealthTimeout
				if timeout > 2*time.Second {
					timeout = 2 * time.Second
				}
				if statsClient, err := core.NewStatsClient(listen, secret, timeout); err == nil {
					callCtx, cancel := context.WithTimeout(ctx, timeout)
					_, statsErr := statsClient.Traffic(callCtx)
					cancel()
					statsOK = statsErr == nil
				}
			}
		}
		base.StatsOK = statsOK
		base.Healthy = state.ActiveState == "active" && statsOK
		if base.Healthy {
			rt.cacheDesiredMetadata(desired)
		}
		data, _ := json.Marshal(base)
		return executionOutcome{Result: data}
	case ops.TaskCoreInstanceStart, ops.TaskCoreInstanceRestart:
		op := helper.OpServiceStart
		if a.Type == ops.TaskCoreInstanceRestart {
			op = helper.OpServiceRestart
			base.Restarted = true
		}
		state, actOut := rt.coreServiceAction(ctx, a.TaskID, a.Attempt, &step, op, desired.InstanceName)
		if !actOut.success() {
			return helperActionOutcomeError(actOut, base)
		}
		state, healthy := rt.checkCoreHealth(ctx, desired)
		base.UnitState = state.ActiveState
		base.MainPID = state.MainPID
		base.StatsOK = healthy
		base.Healthy = healthy
		if !healthy {
			// Ensure a failed start/restart does not leave a half-broken unit active.
			stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			stopState, stopOut := rt.coreServiceAction(stopCtx, a.TaskID, a.Attempt, &step, helper.OpServiceStop, desired.InstanceName)
			cancel()
			if stopOut.success() {
				base.UnitState = stopState.ActiveState
				base.MainPID = stopState.MainPID
			}
			return coreFailure(agentproto.ErrorClassPermanent, "core_startup_failed", "core did not become healthy", base)
		}
		rt.cacheDesiredMetadata(desired)
		data, _ := json.Marshal(base)
		return executionOutcome{Result: data}
	default:
		return failureOutcome(agentproto.ErrorClassValidation, "unsupported_operation", "unsupported operation type")
	}
}
