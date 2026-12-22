//go:build linux

package helper

import (
	"context"
	"errors"
	"os"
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
		// Preserve running Core intent across host reboot when the production
		// instance template is installed under /etc/systemd/system. Disabled
		// or explicitly stopped instances stay stopped after reboot.
		if _, statErr := os.Stat("/etc/systemd/system/h2mp-instance@.service"); statErr == nil {
			_ = exec.CommandContext(runCtx, s.cfg.SystemctlPath, "enable", unit).Run()
		}
	case "stop":
		if active != "inactive" && active != "failed" {
			return nil, rpcErr(CodeOperationFailed, "service did not reach inactive state")
		}
		if _, statErr := os.Stat("/etc/systemd/system/h2mp-instance@.service"); statErr == nil {
			_ = exec.CommandContext(runCtx, s.cfg.SystemctlPath, "disable", unit).Run()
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

var fixedServiceUnits = map[string]bool{
	"h2mp-helper.service": true, "h2mp-server.service": true,
	"h2mp-agent.service": true, "h2mp-authd.service": true,
}

func allowedServiceUnit(unit string) bool {
	if fixedServiceUnits[unit] {
		return true
	}
	const prefix = "h2mp-instance@"
	if len(unit) <= len(prefix)+len(".service") || !strings.HasPrefix(unit, prefix) || !strings.HasSuffix(unit, ".service") {
		return false
	}
	name := strings.TrimSuffix(strings.TrimPrefix(unit, prefix), ".service")
	if len(name) < 1 || len(name) > 32 {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

// Systemctl runs one allowlisted systemctl action on a fixed H2MP unit. It is
// used only by the privileged installer/upgrade/uninstall CLI paths, never by
// arbitrary RPC callers or shell strings.
func Systemctl(action, unit string) error {
	const path = "/usr/bin/systemctl"
	switch action {
	case "daemon-reload":
		if unit != "" {
			return errors.New("helper: daemon-reload takes no unit")
		}
		cmd := exec.Command(path, "daemon-reload")
		if out, err := cmd.CombinedOutput(); err != nil {
			return errors.New("helper: systemctl daemon-reload failed: " + strings.TrimSpace(string(out)))
		}
		return nil
	case "enable", "disable", "start", "stop", "restart", "reset-failed":
		if !allowedServiceUnit(unit) {
			return errors.New("helper: unit is not in the H2MP allowlist")
		}
		cmd := exec.Command(path, action, unit)
		if out, err := cmd.CombinedOutput(); err != nil {
			return errors.New("helper: systemctl " + action + " failed: " + strings.TrimSpace(string(out)))
		}
		return nil
	default:
		return errors.New("helper: systemctl action not allowed")
	}
}

// SystemctlActive reports whether an allowlisted unit is active.
func SystemctlActive(unit string) (bool, error) {
	if !allowedServiceUnit(unit) {
		return false, errors.New("helper: unit is not in the H2MP allowlist")
	}
	out, err := exec.Command("/usr/bin/systemctl", "is-active", unit).CombinedOutput()
	state := strings.TrimSpace(string(out))
	if err == nil && state == "active" {
		return true, nil
	}
	return false, nil
}

// SystemctlVersion returns the systemd version string for platform validation.
func SystemctlVersion() (string, error) {
	out, err := exec.Command("/usr/bin/systemctl", "--version").CombinedOutput()
	if err != nil {
		return "", errors.New("helper: systemctl version check failed")
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	if line == "" {
		return "", errors.New("helper: empty systemctl version")
	}
	return line, nil
}
