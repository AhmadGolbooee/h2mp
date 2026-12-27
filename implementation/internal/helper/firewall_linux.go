//go:build linux

package helper

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/network"
)

type firewallSnapshot struct {
	ID        string    `json:"id"`
	Present   bool      `json:"present"`
	Content   string    `json:"content,omitempty"`
	SHA256    string    `json:"sha256"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Server) firewall(ctx context.Context, op string, rawParams any) (any, *RPCError) {
	params, ok := rawParams.(map[string]any)
	if !ok {
		return nil, rpcErr(CodeInvalidParams, "invalid params")
	}
	switch op {
	case OpFirewallSnapshot:
		if len(params) != 0 {
			return nil, rpcErr(CodeInvalidParams, "firewall.snapshot takes no params")
		}
		snapshot, err := s.captureFirewall(ctx)
		if err != nil {
			return nil, err
		}
		if err := s.storeFirewallSnapshot(snapshot); err != nil {
			return nil, rpcErr(CodeOperationFailed, "failed to store firewall snapshot")
		}
		return map[string]any{"snapshot_id": snapshot.ID, "present": snapshot.Present, "sha256": snapshot.SHA256}, nil
	case OpFirewallPlan, OpFirewallApply:
		var fp firewallRulesParams
		if paramErr := decodeParams(rawParams, &fp); paramErr != nil {
			return nil, paramErr
		}
		script, err := compileFirewallRules(fp.Rules)
		if err != nil {
			return nil, rpcErr(CodeInvalidParams, "invalid firewall rules")
		}
		sum := sha256.Sum256([]byte(script))
		plan := map[string]any{
			"table": "inet h2mp", "sha256": hex.EncodeToString(sum[:]),
			"chains": len(fp.Rules.Chains),
		}
		if op == OpFirewallPlan {
			return plan, nil
		}
		before, captureErr := s.captureFirewall(ctx)
		if captureErr != nil {
			return nil, captureErr
		}
		if err := s.storeFirewallSnapshot(before); err != nil {
			return nil, rpcErr(CodeOperationFailed, "failed to store firewall snapshot")
		}
		if applyErr := s.applyFirewallScript(ctx, before.Present, script); applyErr != nil {
			_ = s.restoreFirewallSnapshot(ctx, before)
			return nil, applyErr
		}
		after, verifyErr := s.captureFirewall(ctx)
		if verifyErr != nil {
			_ = s.restoreFirewallSnapshot(ctx, before)
			return nil, verifyErr
		}
		if len(fp.Rules.Chains) == 0 {
			if after.Present {
				_ = s.restoreFirewallSnapshot(ctx, before)
				return nil, rpcErr(CodeOperationFailed, "firewall table was not removed")
			}
		} else if !after.Present || !strings.Contains(after.Content, "table inet h2mp") {
			_ = s.restoreFirewallSnapshot(ctx, before)
			return nil, rpcErr(CodeOperationFailed, "firewall table verification failed")
		}
		if err := s.storeDesiredFirewall(script); err != nil {
			_ = s.restoreFirewallSnapshot(ctx, before)
			return nil, rpcErr(CodeOperationFailed, "failed to persist desired firewall state")
		}
		plan["applied"] = true
		plan["snapshot_id"] = before.ID
		plan["present"] = after.Present
		plan["after_sha256"] = after.SHA256
		plan["verified_rules"] = network.ParseObservedRules(after.Content)
		return plan, nil
	case OpFirewallObserve:
		if len(params) != 0 {
			return nil, rpcErr(CodeInvalidParams, "firewall.observe takes no params")
		}
		observed, err := s.captureFirewall(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"present": observed.Present, "sha256": observed.SHA256, "observed_at": observed.CreatedAt, "verified_rules": network.ParseObservedRules(observed.Content)}, nil
	case OpFirewallRollback:
		var rp rollbackParams
		if paramErr := decodeParams(rawParams, &rp); paramErr != nil || !validateSnapshotID(rp.SnapshotID) {
			return nil, rpcErr(CodeInvalidParams, "invalid snapshot_id")
		}
		snapshot, err := s.loadFirewallSnapshot(rp.SnapshotID)
		if err != nil {
			return nil, rpcErr(CodeNotFound, "firewall snapshot not found")
		}
		if err := s.restoreFirewallSnapshot(ctx, snapshot); err != nil {
			return nil, err
		}
		after, captureErr := s.captureFirewall(ctx)
		if captureErr != nil {
			return nil, captureErr
		}
		return map[string]any{"snapshot_id": snapshot.ID, "restored": true, "present": after.Present, "sha256": after.SHA256}, nil
	default:
		return nil, rpcErr(CodeUnknownOp, "operation not allowed")
	}
}

func (s *Server) captureFirewall(ctx context.Context) (firewallSnapshot, *RPCError) {
	runCtx, cancel := context.WithTimeout(ctx, s.cfg.CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, s.cfg.NFTablesPath, "list", "table", "inet", "h2mp")
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return firewallSnapshot{}, rpcErr(CodeTimeout, "nftables snapshot timed out")
		}
		text := stderr.String() + stdout.String()
		if strings.Contains(text, "No such file or directory") || strings.Contains(text, "does not exist") {
			sum := sha256.Sum256(nil)
			return newFirewallSnapshot(false, "", hex.EncodeToString(sum[:])), nil
		}
		s.logger.Error("helper_nft_capture_failed", "error", err.Error())
		return firewallSnapshot{}, rpcErr(CodeOperationFailed, "nftables snapshot failed")
	}
	content := stdout.String()
	sum := sha256.Sum256([]byte(content))
	return newFirewallSnapshot(true, content, hex.EncodeToString(sum[:])), nil
}

func newFirewallSnapshot(present bool, content, digest string) firewallSnapshot {
	random := make([]byte, 16)
	if _, err := rand.Read(random); err != nil {
		return firewallSnapshot{Present: present, Content: content, SHA256: digest, CreatedAt: time.Now().UTC()}
	}
	return firewallSnapshot{ID: hex.EncodeToString(random), Present: present, Content: content, SHA256: digest, CreatedAt: time.Now().UTC()}
}

func (s *Server) applyFirewallScript(ctx context.Context, present bool, script string) *RPCError {
	var batch strings.Builder
	if present {
		batch.WriteString("delete table inet h2mp\n")
	}
	batch.WriteString(script)
	if batch.Len() == 0 {
		return nil
	}
	runCtx, cancel := context.WithTimeout(ctx, s.cfg.CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, s.cfg.NFTablesPath, "-f", "-")
	cmd.Stdin = strings.NewReader(batch.String())
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return rpcErr(CodeTimeout, "nftables apply timed out")
		}
		s.logger.Error("helper_nft_apply_failed", "error", err.Error())
		return rpcErr(CodeOperationFailed, "nftables apply failed")
	}
	return nil
}

func (s *Server) restoreFirewallSnapshot(ctx context.Context, snapshot firewallSnapshot) *RPCError {
	current, err := s.captureFirewall(ctx)
	if err != nil {
		return err
	}
	if !snapshot.Present {
		if !current.Present {
			return nil
		}
		return s.applyFirewallScript(ctx, true, "")
	}
	script := snapshot.Content
	if current.Present {
		script = "delete table inet h2mp\n" + script
	}
	runCtx, cancel := context.WithTimeout(ctx, s.cfg.CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, s.cfg.NFTablesPath, "-f", "-")
	cmd.Stdin = strings.NewReader(script)
	if err := cmd.Run(); err != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			return rpcErr(CodeTimeout, "nftables rollback timed out")
		}
		s.logger.Error("helper_nft_rollback_failed", "error", err.Error())
		return rpcErr(CodeOperationFailed, "nftables rollback failed")
	}
	return nil
}

func (s *Server) storeFirewallSnapshot(snapshot firewallSnapshot) error {
	data, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	dir := filepath.Join(s.cfg.StateDir, "firewall")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".snap-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, filepath.Join(dir, "snap-"+snapshot.ID+".json"))
}

func (s *Server) loadFirewallSnapshot(id string) (firewallSnapshot, error) {
	if !validateSnapshotID(id) {
		return firewallSnapshot{}, fmt.Errorf("invalid snapshot id")
	}
	path := filepath.Join(s.cfg.StateDir, "firewall", "snap-"+id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return firewallSnapshot{}, err
	}
	var snapshot firewallSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return firewallSnapshot{}, err
	}
	if snapshot.ID != id {
		return firewallSnapshot{}, fmt.Errorf("snapshot id mismatch")
	}
	sum := sha256.Sum256([]byte(snapshot.Content))
	if hex.EncodeToString(sum[:]) != snapshot.SHA256 {
		return firewallSnapshot{}, fmt.Errorf("snapshot digest mismatch")
	}
	return snapshot, nil
}

// desiredFirewall is the last successfully applied H2MP-owned table script.
// It is persisted (root-only, digest-verified) so the Helper can restore the
// desired inet h2mp table after a host reboot clears runtime nftables state.
type desiredFirewall struct {
	Script    string    `json:"script"`
	SHA256    string    `json:"sha256"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Server) desiredFirewallPath() string {
	return filepath.Join(s.cfg.StateDir, "firewall", "desired.json")
}

func (s *Server) storeDesiredFirewall(script string) error {
	path := s.desiredFirewallPath()
	if script == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	sum := sha256.Sum256([]byte(script))
	doc := desiredFirewall{Script: script, SHA256: hex.EncodeToString(sum[:]), UpdatedAt: time.Now().UTC()}
	data, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".desired-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func (s *Server) loadDesiredFirewall() (string, bool, error) {
	data, err := os.ReadFile(s.desiredFirewallPath())
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	var doc desiredFirewall
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", false, err
	}
	sum := sha256.Sum256([]byte(doc.Script))
	if doc.Script == "" || hex.EncodeToString(sum[:]) != doc.SHA256 {
		return "", false, fmt.Errorf("desired firewall digest mismatch")
	}
	if _, err := compileFirewallRulesFromScript(doc.Script); err != nil {
		return "", false, err
	}
	return doc.Script, true, nil
}

// compileFirewallRulesFromScript validates the persisted script shape without
// executing it: the script must be exactly an H2MP-owned inet h2mp table
// generated by the typed compiler (no other table/flush/include directives).
func compileFirewallRulesFromScript(script string) (string, error) {
	if !strings.HasPrefix(script, "table inet h2mp {\n") || !strings.HasSuffix(script, "}\n") {
		return "", fmt.Errorf("invalid desired firewall script")
	}
	tableLines := 0
	for _, line := range strings.Split(script, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "table ") {
			tableLines++
			if trimmed != "table inet h2mp {" {
				return "", fmt.Errorf("invalid desired firewall script")
			}
		}
	}
	if tableLines != 1 {
		return "", fmt.Errorf("invalid desired firewall script")
	}
	for _, forbidden := range []string{"flush ruleset", "include", "\x00"} {
		if strings.Contains(script, forbidden) {
			return "", fmt.Errorf("invalid desired firewall script")
		}
	}
	if strings.Count(script, "{") != strings.Count(script, "}") {
		return "", fmt.Errorf("invalid desired firewall script")
	}
	return script, nil
}

// restoreFirewallOnStartup reapplies the last desired H2MP table when runtime
// nftables state is absent (for example after a reboot). It never touches
// unrelated tables and never overrides a present H2MP table on service restart.
func (s *Server) restoreFirewallOnStartup() {
	script, ok, err := s.loadDesiredFirewall()
	if err != nil {
		s.logger.Error("helper_firewall_desired_invalid")
		return
	}
	if !ok {
		return
	}
	observed, rpcError := s.captureFirewall(s.ctx)
	if rpcError != nil {
		s.logger.Error("helper_firewall_restore_observe_failed", "code", rpcError.Code)
		return
	}
	if observed.Present {
		return
	}
	if applyError := s.applyFirewallScript(s.ctx, false, script); applyError != nil {
		s.logger.Error("helper_firewall_restore_failed", "code", applyError.Code)
		return
	}
	after, rpcError := s.captureFirewall(s.ctx)
	if rpcError != nil || !after.Present || !strings.Contains(after.Content, "table inet h2mp") {
		s.logger.Error("helper_firewall_restore_verify_failed")
		return
	}
	s.logger.Info("helper_firewall_restored", "sha256", after.SHA256)
}
