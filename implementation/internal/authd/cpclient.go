package authd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"time"
)

var (
	errCPUnavailable = errors.New("authd: cp unavailable")
	errCPMalformed   = errors.New("authd: cp response invalid")
)

type cpClient struct {
	socketPath string
	client     *http.Client
}

func newCPClient(socketPath string, timeout time.Duration) *cpClient {
	if timeout <= 0 {
		timeout = time.Second
	}
	dialer := &net.Dialer{Timeout: timeout}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		DisableCompression: true,
		MaxIdleConns:       4,
		IdleConnTimeout:    30 * time.Second,
	}
	return &cpClient{socketPath: socketPath, client: &http.Client{Transport: tr, Timeout: timeout}}
}

func (c *cpClient) Close() {
	if c == nil || c.client == nil {
		return
	}
	if tr, ok := c.client.Transport.(*http.Transport); ok {
		tr.CloseIdleConnections()
	}
}

func (c *cpClient) post(ctx context.Context, path string, payload any, out any, maxResponse int) error {
	if c == nil || c.client == nil {
		return errCPUnavailable
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return errCPMalformed
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://unix"+path, bytes.NewReader(body))
	if err != nil {
		return errCPMalformed
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return errCPUnavailable
	}
	defer resp.Body.Close()
	data, readErr := io.ReadAll(io.LimitReader(resp.Body, int64(maxResponse)+1))
	if readErr != nil || len(data) > maxResponse {
		return errCPMalformed
	}
	if resp.StatusCode == http.StatusServiceUnavailable {
		return errCPUnavailable
	}
	if resp.StatusCode != http.StatusOK {
		return errCPMalformed
	}
	if err := decodeStrictJSON(data, out, maxResponse, 8); err != nil {
		return errCPMalformed
	}
	return nil
}

func (c *cpClient) decide(ctx context.Context, req CPDecisionRequest) (CPDecisionResponse, error) {
	var out CPDecisionResponse
	err := c.post(ctx, "/internal/authd/v1/decision", req, &out, 8*1024)
	if err != nil {
		return out, err
	}
	if out.Allow && out.ID == "" {
		return out, errCPMalformed
	}
	if out.Reason == "" {
		return out, errCPMalformed
	}
	return out, nil
}

func (c *cpClient) ingestAudit(ctx context.Context, events []DecisionEvent) (int, error) {
	var out AuditIngestResponse
	if err := c.post(ctx, "/internal/authd/v1/audit", AuditIngestRequest{Events: events}, &out, 8*1024); err != nil {
		return 0, err
	}
	return out.Accepted, nil
}

func (c *cpClient) reconcileOffline(ctx context.Context, report OfflineAccountingReport) (OfflineAccountingAck, error) {
	var out OfflineAccountingAck
	err := c.post(ctx, "/internal/authd/v1/reconcile", report, &out, 32*1024)
	return out, err
}
