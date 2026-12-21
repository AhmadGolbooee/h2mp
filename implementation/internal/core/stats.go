package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const (
	DefaultStatsTimeout = 2 * time.Second
	MaxStatsResponse    = 512 * 1024
	MinStatsSecretLen   = 32
)

// Closed stats client error codes (safe; never include URL or secret).
const (
	StatsCodeInvalidConfig = "stats_invalid_config"
	StatsCodeUnauthorized  = "stats_unauthorized"
	StatsCodeTimeout       = "stats_timeout"
	StatsCodeUnavailable   = "stats_unavailable"
	StatsCodeMalformed     = "stats_malformed_response"
	StatsCodeProtocol      = "stats_protocol_error"
)

// StatsError is a closed-code safe error.
type StatsError struct {
	Code  string
	cause error
}

func (e *StatsError) Error() string {
	if e == nil {
		return ""
	}
	return "core stats: " + e.Code
}

// Unwrap exposes the cause only internally (callers must not log it with secrets).
func (e *StatsError) Unwrap() error { return e.cause }

func statsErr(code string, cause error) *StatsError { return &StatsError{Code: code, cause: cause} }

// ValidateStatsListen validates a loopback-only stats listen address.
func ValidateStatsListen(listen string) (string, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(listen))
	if err != nil || port == "" {
		return "", errors.New("core: invalid stats listen")
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return "", errors.New("core: stats listen must be a loopback IP")
	}
	for _, ch := range port {
		if ch < '0' || ch > '9' {
			return "", errors.New("core: invalid stats port")
		}
	}
	portNum := 0
	for _, ch := range port {
		portNum = portNum*10 + int(ch-'0')
		if portNum > 65535 {
			return "", errors.New("core: invalid stats port")
		}
	}
	if portNum < 1 {
		return "", errors.New("core: invalid stats port")
	}
	return net.JoinHostPort(host, port), nil
}

// ValidateStatsSecret enforces a strong non-empty exact-header secret.
func ValidateStatsSecret(secret string) error {
	if len(secret) < MinStatsSecretLen || len(secret) > 256 {
		return errors.New("core: stats secret must be 32-256 characters")
	}
	for _, ch := range secret {
		if ch <= 0x20 || ch >= 0x7f {
			return errors.New("core: stats secret contains invalid characters")
		}
	}
	return nil
}

// TrafficEntry is one user's cumulative in-memory traffic counters.
type TrafficEntry struct {
	Tx uint64 `json:"tx"`
	Rx uint64 `json:"rx"`
}

// StatsClient is the loopback-only, read-only Core `/traffic` client foundation.
// It deliberately exposes no clear/kick/online/dump-streams operations.
type StatsClient struct {
	baseURL string
	secret  string
	client  *http.Client
}

// NewStatsClient creates a stats client for a validated loopback listen address.
func NewStatsClient(listen, secret string, timeout time.Duration) (*StatsClient, error) {
	normalized, err := ValidateStatsListen(listen)
	if err != nil {
		return nil, statsErr(StatsCodeInvalidConfig, err)
	}
	if err := ValidateStatsSecret(secret); err != nil {
		return nil, statsErr(StatsCodeInvalidConfig, err)
	}
	if timeout <= 0 {
		timeout = DefaultStatsTimeout
	}
	if timeout > 10*time.Second {
		timeout = 10 * time.Second
	}
	dialer := &net.Dialer{Timeout: timeout}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			// Fixed loopback address only; no DNS or redirect/proxy surface.
			return dialer.DialContext(ctx, "tcp", normalized)
		},
		DisableCompression: true,
		MaxIdleConns:       1,
		IdleConnTimeout:    10 * time.Second,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &StatsClient{baseURL: "http://" + normalized, secret: secret, client: client}, nil
}

// Traffic performs GET /traffic with the exact Authorization header and no
// query parameters. It never requests clear=true.
func (c *StatsClient) Traffic(ctx context.Context) (map[string]TrafficEntry, error) {
	out := map[string]TrafficEntry{}
	if c == nil || c.client == nil || c.baseURL == "" {
		return out, statsErr(StatsCodeInvalidConfig, errors.New("stats client is closed"))
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/traffic", nil)
	if err != nil {
		return out, statsErr(StatsCodeInvalidConfig, err)
	}
	req.Header.Set("Authorization", c.secret)
	resp, err := c.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return out, statsErr(StatsCodeTimeout, err)
		}
		return out, statsErr(StatsCodeUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		return out, statsErr(StatsCodeUnauthorized, nil)
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		return out, statsErr(StatsCodeUnavailable, nil)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxStatsResponse+1))
	if err != nil {
		return out, statsErr(StatsCodeUnavailable, err)
	}
	if len(body) > MaxStatsResponse {
		return out, statsErr(StatsCodeMalformed, errors.New("response too large"))
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	var parsed map[string]TrafficEntry
	if err := dec.Decode(&parsed); err != nil || parsed == nil {
		return out, statsErr(StatsCodeMalformed, errors.New("invalid traffic response"))
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return out, statsErr(StatsCodeMalformed, errors.New("trailing traffic response"))
	}
	return parsed, nil
}

// Online performs internal-only GET /online with exact Authorization. It is
// used by the Agent for session view and evidence-based reservation
// reconciliation; it never exposes Core statistics publicly.
func (c *StatsClient) Online(ctx context.Context) (map[string]int64, error) {
	out := map[string]int64{}
	if c == nil || c.client == nil || c.baseURL == "" {
		return out, statsErr(StatsCodeInvalidConfig, errors.New("stats client is closed"))
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/online", nil)
	if err != nil {
		return out, statsErr(StatsCodeInvalidConfig, err)
	}
	req.Header.Set("Authorization", c.secret)
	resp, err := c.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return out, statsErr(StatsCodeTimeout, err)
		}
		return out, statsErr(StatsCodeUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		return out, statsErr(StatsCodeUnauthorized, nil)
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
		return out, statsErr(StatsCodeUnavailable, nil)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxStatsResponse+1))
	if err != nil {
		return out, statsErr(StatsCodeUnavailable, err)
	}
	if len(body) > MaxStatsResponse {
		return out, statsErr(StatsCodeMalformed, errors.New("response too large"))
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var parsed map[string]int64
	if err := dec.Decode(&parsed); err != nil || parsed == nil {
		return out, statsErr(StatsCodeMalformed, errors.New("invalid online response"))
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return out, statsErr(StatsCodeMalformed, errors.New("trailing online response"))
	}
	for id, count := range parsed {
		if strings.TrimSpace(id) == "" || len(id) > 128 || count < 0 {
			return out, statsErr(StatsCodeMalformed, errors.New("invalid online entry"))
		}
	}
	return parsed, nil
}

// Kick performs internal-only POST /kick with exact Authorization and a
// bounded array of Core auth IDs. Core /kick is one-shot (consumed on next
// traffic log), never a ban; callers must enforce durable auth denial.
func (c *StatsClient) Kick(ctx context.Context, ids []string) error {
	if c == nil || c.client == nil || c.baseURL == "" {
		return statsErr(StatsCodeInvalidConfig, errors.New("stats client is closed"))
	}
	if len(ids) < 1 || len(ids) > 64 {
		return statsErr(StatsCodeInvalidConfig, errors.New("kick requires 1-64 ids"))
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || len(id) > 128 || strings.ContainsAny(id, "\x00\r\n") || seen[id] {
			return statsErr(StatsCodeInvalidConfig, errors.New("invalid kick id"))
		}
		seen[id] = true
	}
	if ctx == nil {
		ctx = context.Background()
	}
	payload, err := json.Marshal(ids)
	if err != nil {
		return statsErr(StatsCodeInvalidConfig, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/kick", bytes.NewReader(payload))
	if err != nil {
		return statsErr(StatsCodeInvalidConfig, err)
	}
	req.Header.Set("Authorization", c.secret)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return statsErr(StatsCodeTimeout, err)
		}
		return statsErr(StatsCodeUnavailable, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return statsErr(StatsCodeUnauthorized, nil)
	}
	if resp.StatusCode != http.StatusOK {
		return statsErr(StatsCodeUnavailable, nil)
	}
	return nil
}
