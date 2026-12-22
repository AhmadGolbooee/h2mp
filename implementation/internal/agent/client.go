package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
)

// CPClient is the typed Mode A Agent protocol client contract.
type CPClient interface {
	Heartbeat(ctx context.Context, agentID string, req agentproto.HeartbeatRequest) (agentproto.HeartbeatResponse, error)
	Poll(ctx context.Context, agentID string, req agentproto.PollRequest) (agentproto.PollResponse, error)
	Ack(ctx context.Context, agentID, taskID string, req agentproto.AckRequest) (agentproto.AckResponse, error)
	Result(ctx context.Context, agentID, taskID string, req agentproto.ResultRequest) (agentproto.ResultResponse, error)
	Close() error
}

// APIError is a closed, safe CP error (never contains response body payloads).
type APIError struct {
	Status int
	Code   string
}

func (e *APIError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("agent api status=%d code=%s", e.Status, e.Code)
}

// HTTPClient speaks the canonical /agent/v1 JSON protocol over a Unix socket.
type HTTPClient struct {
	socketPath string
	timeout    time.Duration
	clock      domain.Clock
	ids        domain.IDGenerator
	client     *http.Client
}

// NewHTTPClient creates a Mode A Unix-socket protocol client.
func NewHTTPClient(socketPath string, timeout time.Duration, clock domain.Clock, ids domain.IDGenerator) (*HTTPClient, error) {
	if strings.TrimSpace(socketPath) == "" {
		return nil, errors.New("agent: server socket is required")
	}
	if timeout <= 0 {
		timeout = DefaultRequestTimeout * time.Second
	}
	if clock == nil {
		clock = domain.SystemClock{}
	}
	if ids == nil {
		ids = domain.NewIDGenerator(clock)
	}
	dialer := &net.Dialer{Timeout: timeout}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		DisableCompression: true,
		MaxIdleConns:       2,
		IdleConnTimeout:    30 * time.Second,
	}
	return &HTTPClient{
		socketPath: socketPath, timeout: timeout, clock: clock, ids: ids,
		client: &http.Client{Transport: transport, Timeout: timeout},
	}, nil
}

func (c *HTTPClient) Close() error {
	if c != nil && c.client != nil {
		if transport, ok := c.client.Transport.(*http.Transport); ok {
			transport.CloseIdleConnections()
		}
	}
	return nil
}

func (c *HTTPClient) call(ctx context.Context, method, path, agentID string, body any, out any) error {
	if c == nil || c.client == nil {
		return errors.New("agent: client is closed")
	}
	var payload []byte
	var err error
	if method == http.MethodGet {
		payload = nil
	} else if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return errors.New("agent: encode request")
		}
	} else {
		payload = []byte("{}")
	}
	if len(payload) > agentproto.MaxBodyBytes {
		return &APIError{Status: 0, Code: "request_too_large"}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	callCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		callCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	var bodyReader io.Reader
	if payload != nil {
		bodyReader = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(callCtx, method, "http://unix"+path, bodyReader)
	if err != nil {
		return errors.New("agent: build request")
	}
	reqID, err := c.ids.NewID()
	if err != nil {
		return errors.New("agent: request id")
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(agentproto.HeaderRequestID, string(reqID))
	req.Header.Set(agentproto.HeaderTimestamp, c.clock.Now().UTC().Format(time.RFC3339Nano))
	if agentID != "" {
		req.Header.Set(agentproto.HeaderAgentID, agentID)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, agentproto.MaxBodyBytes+1))
	if err != nil {
		return &APIError{Status: resp.StatusCode, Code: "malformed_response"}
	}
	if len(data) > agentproto.MaxBodyBytes {
		return &APIError{Status: resp.StatusCode, Code: "malformed_response"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var problem agentproto.Problem
		if err := agentproto.DecodeStrict(data, &problem, 4); err != nil || problem.Code == "" {
			return &APIError{Status: resp.StatusCode, Code: "malformed_response"}
		}
		return &APIError{Status: resp.StatusCode, Code: problem.Code}
	}
	if out == nil {
		return nil
	}
	if err := agentproto.DecodeStrict(data, out, agentproto.MaxTaskPayloadDepth); err != nil {
		return &APIError{Status: resp.StatusCode, Code: "malformed_response"}
	}
	return nil
}

func validTaskPathID(taskID string) (string, error) {
	if _, err := domain.ParseID(taskID); err != nil {
		return "", errors.New("agent: invalid task id")
	}
	return taskID, nil
}

// Heartbeat sends POST /agent/v1/heartbeat.
func (c *HTTPClient) Heartbeat(ctx context.Context, agentID string, req agentproto.HeartbeatRequest) (agentproto.HeartbeatResponse, error) {
	var out agentproto.HeartbeatResponse
	err := c.call(ctx, http.MethodPost, "/agent/v1/heartbeat", agentID, req, &out)
	return out, err
}

// Poll sends POST /agent/v1/channel/poll.
func (c *HTTPClient) Poll(ctx context.Context, agentID string, req agentproto.PollRequest) (agentproto.PollResponse, error) {
	var out agentproto.PollResponse
	err := c.call(ctx, http.MethodPost, "/agent/v1/channel/poll", agentID, req, &out)
	return out, err
}

// Ack sends POST /agent/v1/operations/{task_id}/ack.
func (c *HTTPClient) Ack(ctx context.Context, agentID, taskID string, req agentproto.AckRequest) (agentproto.AckResponse, error) {
	var out agentproto.AckResponse
	id, err := validTaskPathID(taskID)
	if err != nil {
		return out, err
	}
	err = c.call(ctx, http.MethodPost, "/agent/v1/operations/"+id+"/ack", agentID, req, &out)
	return out, err
}

// Result sends POST /agent/v1/operations/{task_id}/result.
func (c *HTTPClient) Result(ctx context.Context, agentID, taskID string, req agentproto.ResultRequest) (agentproto.ResultResponse, error) {
	var out agentproto.ResultResponse
	id, err := validTaskPathID(taskID)
	if err != nil {
		return out, err
	}
	err = c.call(ctx, http.MethodPost, "/agent/v1/operations/"+id+"/result", agentID, req, &out)
	return out, err
}

// AccountingTargets fetches GET /agent/v1/accounting/targets.
func (c *HTTPClient) AccountingTargets(ctx context.Context, agentID string) (agentproto.AccountingTargetsResponse, error) {
	var out agentproto.AccountingTargetsResponse
	err := c.call(ctx, http.MethodGet, "/agent/v1/accounting/targets", agentID, nil, &out)
	return out, err
}

// UploadUsage sends POST /agent/v1/usage (idempotent event/gap batch).
func (c *HTTPClient) UploadUsage(ctx context.Context, agentID string, req agentproto.UsageUploadRequest) (agentproto.UsageUploadResponse, error) {
	var out agentproto.UsageUploadResponse
	err := c.call(ctx, http.MethodPost, "/agent/v1/usage", agentID, req, &out)
	return out, err
}

// DesiredState fetches GET /agent/v1/desired-state/{instance_id}?generation=N.
func (c *HTTPClient) DesiredState(ctx context.Context, agentID, instanceID string, generation int64) (agentproto.DesiredStateResponse, error) {
	var out agentproto.DesiredStateResponse
	id, err := validTaskPathID(instanceID)
	if err != nil {
		return out, errors.New("agent: invalid instance id")
	}
	if generation < 0 {
		return out, errors.New("agent: invalid desired-state generation")
	}
	path := "/agent/v1/desired-state/" + id + "?generation=" + strconv.FormatInt(generation, 10)
	err = c.call(ctx, http.MethodGet, path, agentID, nil, &out)
	return out, err
}
