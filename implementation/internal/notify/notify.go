// Package notify implements SSRF-hardened outbound webhook delivery for H2MP.
// It is the only application package permitted to use outbound net/http for
// notification egress; callers pass already-validated tenant configuration.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const maxResponseBody = 4096

// ValidateWebhookURL validates a webhook URL and rejects SSRF-sensitive target
// addresses. allowLocal exists only for disposable loopback test sinks.
func ValidateWebhookURL(raw string, allowLocal bool) error {
	_, err := parseAndValidate(raw, allowLocal)
	return err
}

func parseAndValidate(raw string, allowLocal bool) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2048 || strings.ContainsAny(raw, "\x00\r\n") {
		return nil, errors.New("webhook URL is invalid")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("webhook URL is invalid")
	}
	if u.User != nil {
		return nil, errors.New("webhook URL must not contain credentials")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" {
		if !(allowLocal && scheme == "http") {
			return nil, errors.New("webhook URL must use https")
		}
	}
	if u.Hostname() == "" {
		return nil, errors.New("webhook URL host is required")
	}
	if u.Port() != "" {
		p, err := strconv.Atoi(u.Port())
		if err != nil || p < 1 || p > 65535 {
			return nil, errors.New("webhook URL port is invalid")
		}
	}
	if err := validateHost(u.Hostname(), allowLocal); err != nil {
		return nil, err
	}
	return u, nil
}

func validateHost(host string, allowLocal bool) error {
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		if !allowedIP(ip, allowLocal) {
			return errors.New("webhook URL target address is not allowed")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(addrs) == 0 {
		return errors.New("webhook host resolution failed")
	}
	for _, addr := range addrs {
		if !allowedIP(addr.IP, allowLocal) {
			return errors.New("webhook URL resolves to a disallowed address")
		}
	}
	return nil
}

func allowedIP(ip net.IP, allowLocal bool) bool {
	if ip == nil {
		return false
	}
	if allowLocal && ip.IsLoopback() {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	return true
}

func safeDialContext(allowLocal bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, errors.New("invalid webhook address")
		}
		var ips []net.IP
		if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
			ips = []net.IP{ip}
		} else {
			lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			addrs, lookupErr := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
			cancel()
			if lookupErr != nil || len(addrs) == 0 {
				return nil, errors.New("webhook host resolution failed")
			}
			for _, a := range addrs {
				ips = append(ips, a.IP)
			}
		}
		for _, ip := range ips {
			if !allowedIP(ip, allowLocal) {
				return nil, errors.New("webhook target address is not allowed")
			}
		}
		dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
		var lastErr error
		for _, ip := range ips {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		if lastErr == nil {
			lastErr = errors.New("webhook dial failed")
		}
		return nil, lastErr
	}
}

// DeliverWebhook posts payload to a validated webhook URL. Redirects are not
// followed; each dial re-validates the resolved destination. When secret is
// non-empty an HMAC-SHA256 signature over timestamp + "." + body is sent.
func DeliverWebhook(ctx context.Context, rawURL string, payload, secret []byte, allowLocal bool, timeout time.Duration) (int, error) {
	u, err := parseAndValidate(rawURL, allowLocal)
	if err != nil {
		return 0, err
	}
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 5 * time.Second
	}
	if len(payload) > 64*1024 {
		return 0, errors.New("webhook payload exceeds limit")
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return 0, errors.New("construct webhook request failed")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "H2MP-Webhook/1")
	now := time.Now().UTC()
	req.Header.Set("X-H2MP-Timestamp", strconv.FormatInt(now.Unix(), 10))
	if len(secret) > 0 {
		mac := hmac.New(sha256.New, secret)
		_, _ = mac.Write([]byte(req.Header.Get("X-H2MP-Timestamp")))
		_, _ = mac.Write([]byte("."))
		_, _ = mac.Write(payload)
		req.Header.Set("X-H2MP-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	tr := &http.Transport{
		Proxy:               nil,
		DialContext:         safeDialContext(allowLocal),
		ForceAttemptHTTP2:   true,
		TLSHandshakeTimeout: 5 * time.Second,
		MaxIdleConns:        4,
		IdleConnTimeout:     30 * time.Second,
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Transport: tr,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, errors.New("webhook request failed")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxResponseBody))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}
