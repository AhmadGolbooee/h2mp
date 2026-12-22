package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/authd"
)

type authdStateCP interface {
	AuthdState(ctx context.Context, agentID string) (authd.AuthdState, error)
}

type authdSyncer struct {
	rt       *Runtime
	socket   string
	client   *http.Client
	interval time.Duration

	mu           sync.Mutex
	lastRevision string
	lastErr      string
}

func newAuthdSyncer(rt *Runtime, socket string, interval time.Duration) *authdSyncer {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socket)
		},
		DisableCompression: true, MaxIdleConns: 2, IdleConnTimeout: 30 * time.Second,
	}
	return &authdSyncer{rt: rt, socket: socket, client: &http.Client{Transport: tr, Timeout: 5 * time.Second}, interval: interval}
}

func (s *authdSyncer) run(ctx context.Context) {
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	_ = s.syncNow(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.syncNow(ctx); err != nil && ctx.Err() == nil {
				s.rt.logger.Error("agent_authd_sync_failed", "code", syncErrorCode(err))
			}
		}
	}
}

func syncErrorCode(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "timeout"
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Code != "" {
		return apiErr.Code
	}
	return "authd_sync_failed"
}

// syncNow fetches this node's signed offline policy state and pushes it to the
// independent local authd control socket. The previous valid snapshot remains
// in force if this fails.
func (s *authdSyncer) syncNow(ctx context.Context) error {
	if s == nil || s.rt == nil {
		return nil
	}
	identity, ok, err := loadIdentity(s.rt.cfg.StateDir)
	if err != nil || !ok || identity.AgentID == "" {
		return nil
	}
	provider, ok := s.rt.client.(authdStateCP)
	if !ok {
		return nil
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	state, err := provider.AuthdState(callCtx, identity.AgentID)
	cancel()
	if err != nil {
		return err
	}
	if state.Revision == "" || len(state.Instances) > 128 {
		return errors.New("invalid authd state")
	}
	for _, inst := range state.Instances {
		if inst.TenantID != identity.TenantID {
			return errors.New("authd state tenant mismatch")
		}
		if len(inst.SecretHash) == 0 || len(inst.SecretHash) > 128 || inst.Port < 1 || inst.Port > 65535 {
			return errors.New("authd state instance invalid")
		}
	}
	body, err := jsonMarshal(state)
	if err != nil || len(body) > authd.MaxControlBodyBytes {
		return errors.New("authd state exceeds bound")
	}
	s.mu.Lock()
	lastRevision := s.lastRevision
	s.mu.Unlock()
	if lastRevision == state.Revision {
		return nil
	}
	pushCtx, pushCancel := context.WithTimeout(ctx, 5*time.Second)
	defer pushCancel()
	req, err := http.NewRequestWithContext(pushCtx, http.MethodPut, "http://unix/v1/state", bytes.NewReader(body))
	if err != nil {
		return errors.New("authd state request build failed")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return errors.New("authd control unavailable")
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode != http.StatusOK {
		return errors.New("authd rejected state")
	}
	var applied authd.StateApplyResponse
	if err := agentproto.DecodeStrict(data, &applied, 8); err != nil || applied.Revision != state.Revision {
		return errors.New("authd state acknowledgement invalid")
	}
	s.mu.Lock()
	s.lastRevision = state.Revision
	s.lastErr = ""
	s.mu.Unlock()
	return nil
}

func jsonMarshal(value any) ([]byte, error) {
	return json.Marshal(value)
}

// Ensure authd state is current before a remote config apply that changes the
// Core auth callback; otherwise Core could start before local policy exists.
func (rt *Runtime) syncAuthdBeforeApply(ctx context.Context) error {
	if rt.authdSync == nil {
		return nil
	}
	return rt.authdSync.syncNow(ctx)
}

// authdControlSocketSet reports whether the optional sync path is configured.
func (s *authdSyncer) configured() bool { return s != nil && strings.TrimSpace(s.socket) != "" }
