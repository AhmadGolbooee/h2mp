package authd

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
)

const maxLocalAccountingResponse = 1024 * 1024

type agentAccountingClient struct {
	client *http.Client
}

func newAgentAccountingClient(socketPath string, timeout time.Duration) *agentAccountingClient {
	if timeout <= 0 {
		timeout = time.Second
	}
	dialer := &net.Dialer{Timeout: timeout}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		DisableCompression: true,
		MaxIdleConns:       2,
		IdleConnTimeout:    30 * time.Second,
	}
	return &agentAccountingClient{client: &http.Client{Transport: tr, Timeout: timeout}}
}

func (c *agentAccountingClient) Close() {
	if c == nil || c.client == nil {
		return
	}
	if tr, ok := c.client.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

func (c *agentAccountingClient) fetch(ctx context.Context, instanceID string, since time.Time) (OfflineLocalState, error) {
	var state OfflineLocalState
	if c == nil || c.client == nil {
		return state, errors.New("authd: agent accounting ipc unavailable")
	}
	q := url.Values{}
	q.Set("instance_id", instanceID)
	q.Set("since", since.UTC().Format(time.RFC3339Nano))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix/v1/accounting/local-state?"+q.Encode(), nil)
	if err != nil {
		return state, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return state, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxLocalAccountingResponse+1))
	if err != nil || len(data) > maxLocalAccountingResponse {
		return state, errors.New("authd: agent accounting ipc response too large")
	}
	if resp.StatusCode != http.StatusOK {
		return state, errors.New("authd: agent accounting ipc rejected request")
	}
	var out agentproto.LocalAccountingStateResponse
	if err := decodeStrictJSON(data, &out, maxLocalAccountingResponse, 8); err != nil {
		return state, errors.New("authd: agent accounting ipc invalid response")
	}
	if out.InstanceID != instanceID || out.GeneratedAt.IsZero() || len(out.Deltas) > 4096 {
		return state, errors.New("authd: agent accounting ipc response mismatch")
	}
	state.Available = true
	state.Overflow = out.Overflow
	state.Deltas = out.Deltas
	state.FetchedAt = out.GeneratedAt
	return state, nil
}
