//go:build linux

package helper

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

func (s *Server) service(ctx context.Context, op, instance string) (any, *RPCError) {
	if err := validateInstance(instance); err != nil {
		return nil, err
	}
	unit := unitForInstance(instance)
	if op == OpServiceStatus {
		state, err := s.systemdState(ctx, unit)
		if err != nil {
			return nil, err
		}
		return state, nil
	}
	var action string
	switch op {
	case OpServiceStart:
		action = "start"
	case OpServiceStop:
		action = "stop"
	case OpServiceRestart:
		action = "restart"
	case OpServiceReload:
		action = "reload"
	default:
		return nil, rpcErr(CodeUnknownOp, "operation not allowed")
	}
	runCtx, cancel := context.WithTimeout(ctx, s.cfg.CommandTimeout)
	defer cancel()
	if action == "start" || action == "restart" {
		// Clear a prior failed/start-limit state so an explicit rollback or
		// lifecycle start can recover the allowlisted instance unit.
		_ = exec.CommandContext(runCtx, s.cfg.SystemctlPath, "reset-failed", unit).Run()
	}
	cmd := exec.CommandContext(runCtx, s.cfg.SystemctlPath, action, unit)
	if _, err := cmd.CombinedOutput(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return nil, rpcErr(CodeTimeout, "systemd operation timed out")
		}
		s.logger.Error("helper_systemd_failed", "unit", unit, "action", action, "error", err.Error())
		return nil, rpcErr(CodeOperationFailed, "systemd operation failed")
	}
	state, stateErr := s.systemdState(ctx, unit)
	if stateErr != nil {
		return nil, stateErr
	}
	active, _ := state["active_state"].(string)
	switch action {
	case "start", "restart", "reload":
		if active != "active" {
			return nil, rpcErr(CodeOperationFailed, "service did not reach active state")
		}
	case "stop":
		if active != "inactive" && active != "failed" {
			return nil, rpcErr(CodeOperationFailed, "service did not reach inactive state")
		}
	}
	return map[string]any{"unit": unit, "action": action, "state": state}, nil
}

func (s *Server) systemdState(ctx context.Context, unit string) (map[string]any, *RPCError) {
	runCtx, cancel := context.WithTimeout(ctx, s.cfg.CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, s.cfg.SystemctlPath, "show", "--no-pager", "--property=ActiveState,SubState,UnitFileState,MainPID", unit)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return nil, rpcErr(CodeTimeout, "systemd status timed out")
		}
		return nil, rpcErr(CodeOperationFailed, "systemd status failed")
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(output), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			values[key] = value
		}
	}
	mainPID := 0
	for _, ch := range values["MainPID"] {
		if ch < '0' || ch > '9' {
			mainPID = 0
			break
		}
		mainPID = mainPID*10 + int(ch-'0')
	}
	return map[string]any{
		"unit": unit, "active_state": values["ActiveState"], "sub_state": values["SubState"],
		"unit_file_state": values["UnitFileState"], "main_pid": mainPID,
	}, nil
}

func executablePath(path string) bool {
	info, err := exec.LookPath(path)
	return err == nil && info == path
}
