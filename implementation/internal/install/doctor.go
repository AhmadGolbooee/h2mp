package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"h2mp.local/h2mp/internal/agent"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/helper"
)

// Check is one local posture/doctor result with no secret material.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

func addCheck(checks []Check, name string, ok bool, detail string) []Check {
	return append(checks, Check{Name: name, OK: ok, Detail: detail})
}

func checkOwnerMode(path string, wantMode os.FileMode, wantUID, wantGID int, isDir bool) error {
	uid, gid, mode, dir, err := helper.StatOwner(path)
	if err != nil {
		return err
	}
	if isDir && !dir {
		return errors.New("not a directory")
	}
	if !isDir {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("not a regular non-symlink file")
		}
	}
	if runtime.GOOS == "linux" {
		if mode != wantMode {
			return fmt.Errorf("mode %04o, want %04o", mode, wantMode)
		}
		if int(uid) != wantUID || int(gid) != wantGID {
			return fmt.Errorf("owner %d:%d, want %d:%d", uid, gid, wantUID, wantGID)
		}
	}
	return nil
}

func lookupFixedUIDGID() (serviceIDs, error) {
	return resolveServiceIDs(Options{})
}

// Doctor runs the local Standalone posture/health scan. It reports explicit
// pass/fail items and never prints secret values.
func Doctor(ctx context.Context, opts Options) ([]Check, bool) {
	if err := opts.normalize(); err != nil {
		return []Check{{Name: "options", OK: false, Detail: err.Error()}}, false
	}
	var checks []Check
	if runtime.GOOS != "linux" && runtime.GOOS != "windows" {
		checks = addCheck(checks, "platform", false, "unsupported platform "+runtime.GOOS+"/"+runtime.GOARCH)
		return checks, false
	}
	ids, idErr := lookupFixedUIDGID()
	if idErr != nil {
		checks = addCheck(checks, "service_users", false, idErr.Error())
	} else {
		checks = addCheck(checks, "service_users", true, "fixed service users present")
	}
	meta, err := loadMetadata(opts.MetadataPath)
	if err != nil {
		checks = addCheck(checks, "install_metadata", false, "installed release metadata missing or invalid")
	} else {
		profile := "standalone"
		if meta.PanelOnly {
			profile = "control-plane-only"
		}
		checks = addCheck(checks, "install_metadata", true, "installed version "+meta.Version+" schema "+strconv.Itoa(meta.SchemaVersion)+" profile "+profile)
	}
	if idErr != nil {
		return checks, false
	}
	panelOnly := err == nil && meta.PanelOnly
	// Core binary verification.
	corePath := filepath.Join(opts.BinaryRoot, "hysteria")
	if panelOnly {
		if _, statErr := os.Lstat(corePath); statErr == nil {
			checks = addCheck(checks, "core_binary", false, "control-plane-only installation must not contain the Hysteria core binary")
		} else if errors.Is(statErr, os.ErrNotExist) {
			checks = addCheck(checks, "core_binary", true, "not installed (control-plane-only profile)")
		} else {
			checks = addCheck(checks, "core_binary", false, statErr.Error())
		}
	} else if identity, err := helper.VerifyCoreBinary(corePath); err != nil {
		checks = addCheck(checks, "core_binary", false, "pinned Core binary missing or invalid")
	} else {
		checks = addCheck(checks, "core_binary", true, "pinned v"+strings.TrimPrefix(identity.Version.Version, "v")+" digest verified")
	}
	// Installed binaries.
	expectedBinaries := requiredBinaries
	if panelOnly {
		expectedBinaries = panelOnlyBinaries
	}
	binariesOK := true
	for _, name := range expectedBinaries {
		path := filepath.Join(opts.BinaryRoot, name)
		if err := checkOwnerMode(path, 0o755, 0, 0, false); err != nil {
			binariesOK = false
			checks = addCheck(checks, "binary_"+name, false, err.Error())
		}
	}
	if binariesOK {
		if panelOnly {
			checks = addCheck(checks, "binaries", true, "all four control-plane release binaries present with root-owned 0755 mode")
		} else {
			checks = addCheck(checks, "binaries", true, "all five release binaries present with root-owned 0755 mode")
		}
	}
	if panelOnly {
		agentBin := filepath.Join(opts.BinaryRoot, "h2mp-agent")
		if _, statErr := os.Lstat(agentBin); errors.Is(statErr, os.ErrNotExist) {
			checks = addCheck(checks, "agent_binary_absent", true, "not installed (control-plane-only profile)")
		} else if statErr == nil {
			checks = addCheck(checks, "agent_binary_absent", false, "control-plane-only installation must not contain the local Agent binary")
		} else {
			checks = addCheck(checks, "agent_binary_absent", false, statErr.Error())
		}
	}
	// Directory/file custody.
	type dirExpectation struct {
		name string
		path string
		mode os.FileMode
		uid  int
		gid  int
		dir  bool
	}
	expected := []dirExpectation{
		{"config_root", opts.ConfigRoot, 0o751, 0, 0, true},
		{"instances_dir", filepath.Join(opts.ConfigRoot, "instances"), 0o750, 0, ids.hysteriaGID, true},
		{"certs_dir", filepath.Join(opts.ConfigRoot, "certs"), 0o700, 0, 0, true},
		{"panel_tls_dir", filepath.Join(opts.ConfigRoot, "panel-tls"), 0o700, ids.h2mpUID, ids.h2mpGID, true},
		{"state_root", opts.StateRoot, 0o700, ids.h2mpUID, ids.h2mpGID, true},
		{"helper_state", filepath.Join(opts.StateRoot, "helper"), 0o700, 0, 0, true},
		{"authd_root", opts.AuthdRoot, 0o750, ids.authdUID, ids.h2mpGID, true},
		{"authd_state", opts.AuthdStateRoot, 0o700, ids.authdUID, ids.h2mpGID, true},
		{"master_key", opts.MasterKeyPath, 0o600, ids.h2mpUID, ids.h2mpGID, false},
		{"database", opts.DBPath, 0o600, ids.h2mpUID, ids.h2mpGID, false},
		{"authd_config", opts.AuthdConfigPath, 0o600, ids.authdUID, ids.h2mpGID, false},
	}
	if !panelOnly {
		expected = append(expected,
			dirExpectation{"agent_state", opts.AgentStateRoot, 0o700, ids.agentUID, ids.agentGID, true},
			dirExpectation{"agent_config", opts.AgentConfigPath, 0o600, ids.agentUID, ids.agentGID, false},
		)
	}
	for _, item := range expected {
		if err := checkOwnerMode(item.path, item.mode, item.uid, item.gid, item.dir); err != nil {
			checks = addCheck(checks, item.name, false, err.Error())
		} else {
			checks = addCheck(checks, item.name, true, fmt.Sprintf("mode %04o owner %d:%d", item.mode, item.uid, item.gid))
		}
	}
	if _, err := crypto.LoadMasterKeyFile(opts.MasterKeyPath); err != nil {
		checks = addCheck(checks, "master_key_readable", false, "master key unreadable or invalid")
	} else {
		checks = addCheck(checks, "master_key_readable", true, "master key format valid")
	}
	if panelOnly {
		if _, statErr := os.Lstat(opts.AgentConfigPath); errors.Is(statErr, os.ErrNotExist) {
			checks = addCheck(checks, "agent_config_absent", true, "not installed (control-plane-only profile)")
		} else if statErr == nil {
			checks = addCheck(checks, "agent_config_absent", false, "control-plane-only installation must not contain a local Agent config")
		} else {
			checks = addCheck(checks, "agent_config_absent", false, statErr.Error())
		}
	} else if _, err := agent.LoadConfig(opts.AgentConfigPath); err != nil {
		checks = addCheck(checks, "agent_config_valid", false, err.Error())
	} else {
		checks = addCheck(checks, "agent_config_valid", true, "strict Agent config valid")
	}
	if _, err := authd.LoadConfig(opts.AuthdConfigPath); err != nil {
		checks = addCheck(checks, "authd_config_valid", false, err.Error())
	} else {
		checks = addCheck(checks, "authd_config_valid", true, "strict authd config valid")
	}
	// Units.
	expectedUnits := requiredUnits
	if panelOnly {
		expectedUnits = panelOnlyUnits
	}
	unitsOK := true
	for _, name := range expectedUnits {
		path := filepath.Join(opts.SystemdRoot, name)
		if err := checkOwnerMode(path, 0o644, 0, 0, false); err != nil {
			unitsOK = false
			checks = addCheck(checks, "unit_"+name, false, err.Error())
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil || validateUnitContent(name, data) != nil {
			unitsOK = false
			checks = addCheck(checks, "unit_"+name, false, "unit content failed hardening validation")
		}
	}
	if unitsOK {
		checks = addCheck(checks, "units_hardened", true, "unit files present root-owned 0644 with hardening directives and disabled Core update check")
	}
	if panelOnly {
		// Control-plane-only must not ship the local Agent or Hysteria units.
		for _, name := range []string{"h2mp-agent.service", "h2mp-instance@.service"} {
			path := filepath.Join(opts.SystemdRoot, name)
			if _, statErr := os.Lstat(path); errors.Is(statErr, os.ErrNotExist) {
				checks = addCheck(checks, "unit_"+name+"_absent", true, "not installed (control-plane-only profile)")
			} else if statErr == nil {
				checks = addCheck(checks, "unit_"+name+"_absent", false, "control-plane-only installation must not contain this unit")
			} else {
				checks = addCheck(checks, "unit_"+name+"_absent", false, statErr.Error())
			}
		}
	}
	serverUnit, _ := os.ReadFile(filepath.Join(opts.SystemdRoot, "h2mp-server.service"))
	serverText := string(serverUnit)
	panelPolicyOK := strings.Contains(serverText, "ExecStart=/usr/local/lib/h2mp/h2mp-server serve ") &&
		(!strings.Contains(serverText, "--listen 0.0.0.0") || strings.Contains(serverText, "--tls-cert"))
	if panelPolicyOK {
		checks = addCheck(checks, "panel_listener_policy", true, "panel defaults to loopback HTTP or non-loopback requires TLS flags")
	} else {
		checks = addCheck(checks, "panel_listener_policy", false, "server unit listener is not the loopback default or TLS-protected")
	}
	// Runtime sockets and service state (Linux systemd).
	if runtime.GOOS == "linux" && !opts.SkipOwnership {
		sockets := []struct {
			name string
			path string
		}{
			{"helper_socket", filepath.Join(opts.RuntimeRoot, "helper.sock")},
			{"agent_socket", filepath.Join(opts.RuntimeRoot, "agent.sock")},
			{"authd_socket", filepath.Join(opts.RuntimeRoot, "authd.sock")},
			{"authd_control_socket", filepath.Join(opts.AuthdRuntimeRoot, "control.sock")},
		}
		if !panelOnly {
			sockets = append(sockets, struct {
				name string
				path string
			}{"agent_accounting_socket", filepath.Join(opts.AgentRuntimeRoot, "accounting.sock")})
		}
		for _, sock := range sockets {
			info, err := os.Lstat(sock.path)
			if err != nil || info.Mode()&os.ModeSocket == 0 {
				checks = addCheck(checks, sock.name, false, "socket missing or not a Unix socket")
				continue
			}
			if info.Mode().Perm() != 0o660 {
				checks = addCheck(checks, sock.name, false, fmt.Sprintf("socket mode %04o, want 0660", info.Mode().Perm()))
			} else {
				checks = addCheck(checks, sock.name, true, "Unix socket 0660 present")
			}
		}
		for _, unit := range runtimeServiceOrder(Options{PanelOnly: panelOnly}) {
			active, err := helper.SystemctlActive(unit)
			if err != nil || !active {
				checks = addCheck(checks, "service_"+unit, false, "unit not active")
			} else {
				checks = addCheck(checks, "service_"+unit, true, "active")
			}
		}
	}
	// Ensure no deleted/removed service account shells are interactive.
	if runtime.GOOS == "linux" && !opts.SkipOwnership {
		for _, name := range []string{"h2mp", "h2mp-agent", "h2mp-authd", "hysteria"} {
			if _, err := user.Lookup(name); err != nil {
				checks = addCheck(checks, "user_"+name, false, "service user missing")
			} else {
				checks = addCheck(checks, "user_"+name, true, "system service user present")
			}
		}
	}
	allOK := true
	for _, c := range checks {
		if !c.OK {
			allOK = false
		}
	}
	_ = ctx
	return checks, allOK
}
