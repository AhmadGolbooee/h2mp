package helper

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"time"
)

// Client is a small framed Unix-socket helper client (used by tests and later
// by the unprivileged Agent; it never performs privileged work itself).
type Client struct {
	conn    *net.UnixConn
	reader  *bufio.Reader
	timeout time.Duration
	max     int
}

// Dial connects to the helper socket.
func Dial(socketPath string, timeout time.Duration) (*Client, error) {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	conn, err := net.DialTimeout("unix", socketPath, timeout)
	if err != nil {
		return nil, err
	}
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		_ = conn.Close()
		return nil, fmt.Errorf("helper: not a Unix socket")
	}
	return &Client{conn: unixConn, reader: bufio.NewReaderSize(unixConn, DefaultMaxFrame), timeout: timeout, max: DefaultMaxFrame}, nil
}

// Close closes the client connection.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// Call sends one request and reads one response frame.
func (c *Client) Call(ctx context.Context, id, op string, params any) (Response, error) {
	var zero Response
	if c == nil || c.conn == nil {
		return zero, fmt.Errorf("helper: client is closed")
	}
	if params == nil {
		params = map[string]any{}
	}
	request := map[string]any{"id": id, "op": op, "params": params}
	data, err := json.Marshal(request)
	if err != nil {
		return zero, err
	}
	if len(data)+1 > c.max {
		return zero, fmt.Errorf("helper: request exceeds frame limit")
	}
	deadline := time.Now().Add(c.timeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	_ = c.conn.SetDeadline(deadline)
	if _, err := c.conn.Write(append(data, '\n')); err != nil {
		return zero, err
	}
	line, err := c.reader.ReadBytes('\n')
	if err != nil {
		return zero, err
	}
	if len(line) > c.max {
		return zero, fmt.Errorf("helper: response exceeds frame limit")
	}
	if err := json.Unmarshal(line[:len(line)-1], &zero); err != nil {
		return zero, err
	}
	return zero, nil
}
