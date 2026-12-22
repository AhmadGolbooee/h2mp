package agent

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/agentremote"
	"h2mp.local/h2mp/internal/authd"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

// RemoteHTTPClient speaks the canonical /agent/v1 DTOs over outbound HTTPS
// with mutual TLS. It never disables TLS verification or falls back to HTTP.
type RemoteHTTPClient struct {
	base    *url.URL
	timeout time.Duration
	clock   domain.Clock
	ids     domain.IDGenerator
	client  *http.Client
}

func ensureTLSKeyDir(path string) error {
	dir := filepath.Dir(path)
	if info, err := os.Lstat(dir); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("remote Agent TLS directory is not a safe directory")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return errors.New("create remote Agent TLS directory failed")
		}
	} else {
		return errors.New("stat remote Agent TLS directory failed")
	}
	if os.PathSeparator != '\\' {
		if err := os.Chmod(dir, 0o700); err != nil {
			return errors.New("secure remote Agent TLS directory failed")
		}
	}
	return nil
}

func checkPrivateKeyFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("remote Agent key must be a regular non-symlink file")
	}
	if os.PathSeparator != '\\' && info.Mode().Perm()&0o077 != 0 {
		return errors.New("remote Agent key file mode must not grant group/world access")
	}
	return nil
}

func loadRootPool(path string) (*x509.CertPool, []byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read CA file: %w", err)
	}
	if len(data) > 128*1024 {
		return nil, nil, errors.New("CA file exceeds limit")
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		return nil, nil, errors.New("CA file contains no valid certificates")
	}
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, nil, errors.New("CA file is not a PEM certificate")
	}
	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		return nil, nil, errors.New("CA certificate invalid")
	}
	return pool, block.Bytes, nil
}

func newRemoteTransport(baseHost string, roots *x509.CertPool, certs []tls.Certificate, timeout time.Duration) *http.Client {
	tlsCfg := &tls.Config{
		RootCAs: roots, Certificates: certs, ServerName: baseHost,
		MinVersion: tls.VersionTLS12, InsecureSkipVerify: false,
	}
	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true,
		TLSClientConfig: tlsCfg, DialContext: dialer.DialContext,
		DisableCompression: true, MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second,
	}
	return &http.Client{Transport: tr}
}

// NewRemoteHTTPClient constructs a Mode B client from 0600 key/cert files and
// a pinned CP CA bundle. mTLS is mandatory; no insecure option exists.
func NewRemoteHTTPClient(cfg Config, timeout time.Duration, clock domain.Clock, ids domain.IDGenerator) (*RemoteHTTPClient, error) {
	if !cfg.IsRemote() {
		return nil, errors.New("remote client requires remote Agent mode")
	}
	u, err := url.Parse(strings.TrimSpace(cfg.ControlPlaneURL))
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("remote client requires a clean https control plane URL")
	}
	if timeout <= 0 {
		timeout = time.Duration(cfg.RequestTimeoutSeconds) * time.Second
	}
	if clock == nil {
		clock = domain.SystemClock{}
	}
	if ids == nil {
		ids = domain.NewIDGenerator(clock)
	}
	roots, _, err := loadRootPool(cfg.TLSCAFile)
	if err != nil {
		return nil, err
	}
	if err := checkPrivateKeyFile(cfg.TLSKeyFile); err != nil {
		return nil, err
	}
	pair, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		return nil, fmt.Errorf("load Agent client certificate: %w", err)
	}
	return &RemoteHTTPClient{
		base: u, timeout: timeout, clock: clock, ids: ids,
		client: newRemoteTransport(u.Hostname(), roots, []tls.Certificate{pair}, timeout),
	}, nil
}

func (c *RemoteHTTPClient) Close() error {
	if c != nil && c.client != nil {
		if tr, ok := c.client.Transport.(*http.Transport); ok {
			tr.CloseIdleConnections()
		}
	}
	return nil
}

func (c *RemoteHTTPClient) call(ctx context.Context, method, path, agentID string, body any, out any) error {
	if c == nil || c.client == nil {
		return errors.New("agent: remote client is closed")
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
	if _, ok := ctx.Deadline(); !ok {
		callCtx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}
	u := *c.base
	pathPart, rawQuery, hasQuery := strings.Cut(path, "?")
	u.Path = strings.TrimSuffix(c.base.Path, "/") + pathPart
	if hasQuery {
		u.RawQuery = rawQuery
	}
	req, err := http.NewRequestWithContext(callCtx, method, u.String(), reader)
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
	if err != nil || len(data) > agentproto.MaxBodyBytes {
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

func (c *RemoteHTTPClient) Heartbeat(ctx context.Context, agentID string, req agentproto.HeartbeatRequest) (agentproto.HeartbeatResponse, error) {
	var out agentproto.HeartbeatResponse
	err := c.call(ctx, http.MethodPost, "/agent/v1/heartbeat", agentID, req, &out)
	return out, err
}

func (c *RemoteHTTPClient) Poll(ctx context.Context, agentID string, req agentproto.PollRequest) (agentproto.PollResponse, error) {
	var out agentproto.PollResponse
	err := c.call(ctx, http.MethodPost, "/agent/v1/channel/poll", agentID, req, &out)
	return out, err
}

func (c *RemoteHTTPClient) Ack(ctx context.Context, agentID, taskID string, req agentproto.AckRequest) (agentproto.AckResponse, error) {
	var out agentproto.AckResponse
	id, err := validTaskPathID(taskID)
	if err != nil {
		return out, err
	}
	err = c.call(ctx, http.MethodPost, "/agent/v1/operations/"+id+"/ack", agentID, req, &out)
	return out, err
}

func (c *RemoteHTTPClient) Result(ctx context.Context, agentID, taskID string, req agentproto.ResultRequest) (agentproto.ResultResponse, error) {
	var out agentproto.ResultResponse
	id, err := validTaskPathID(taskID)
	if err != nil {
		return out, err
	}
	err = c.call(ctx, http.MethodPost, "/agent/v1/operations/"+id+"/result", agentID, req, &out)
	return out, err
}

func (c *RemoteHTTPClient) AccountingTargets(ctx context.Context, agentID string) (agentproto.AccountingTargetsResponse, error) {
	var out agentproto.AccountingTargetsResponse
	err := c.call(ctx, http.MethodGet, "/agent/v1/accounting/targets", agentID, nil, &out)
	return out, err
}

func (c *RemoteHTTPClient) UploadUsage(ctx context.Context, agentID string, req agentproto.UsageUploadRequest) (agentproto.UsageUploadResponse, error) {
	var out agentproto.UsageUploadResponse
	err := c.call(ctx, http.MethodPost, "/agent/v1/usage", agentID, req, &out)
	return out, err
}

func (c *RemoteHTTPClient) DesiredState(ctx context.Context, agentID, instanceID string, generation int64) (agentproto.DesiredStateResponse, error) {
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

// BackupKey fetches the wrapped-to-mTLS node backup key for an assigned task.
func (c *RemoteHTTPClient) BackupKey(ctx context.Context, agentID, backupID string) (agentproto.BackupKeyResponse, error) {
	var out agentproto.BackupKeyResponse
	id, err := validTaskPathID(backupID)
	if err != nil {
		return out, errors.New("agent: invalid backup id")
	}
	err = c.call(ctx, http.MethodGet, "/agent/v1/backups/"+id+"/key", agentID, nil, &out)
	return out, err
}

// DownloadUpdate fetches a tenant-scoped signed Agent update archive over mTLS.
func (c *RemoteHTTPClient) DownloadUpdate(ctx context.Context, agentID, updateID string) ([]byte, string, error) {
	if c == nil || c.client == nil {
		return nil, "", errors.New("agent: remote client is closed")
	}
	id, err := validTaskPathID(updateID)
	if err != nil {
		return nil, "", errors.New("agent: invalid update id")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	callCtx := ctx
	var cancel context.CancelFunc
	if _, ok := ctx.Deadline(); !ok {
		callCtx, cancel = context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
	}
	u := *c.base
	u.Path = strings.TrimSuffix(c.base.Path, "/") + "/agent/v1/updates/" + id + "/artifact"
	u.RawQuery = ""
	req, err := http.NewRequestWithContext(callCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", errors.New("agent: build update request")
	}
	reqID, err := c.ids.NewID()
	if err != nil {
		return nil, "", errors.New("agent: request id")
	}
	req.Header.Set(agentproto.HeaderRequestID, string(reqID))
	req.Header.Set(agentproto.HeaderTimestamp, c.clock.Now().UTC().Format(time.RFC3339Nano))
	if agentID != "" {
		req.Header.Set(agentproto.HeaderAgentID, agentID)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	const maxUpdateBytes = 64 * 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxUpdateBytes+1))
	if err != nil || len(data) > maxUpdateBytes {
		return nil, "", &APIError{Status: resp.StatusCode, Code: "malformed_response"}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var problem agentproto.Problem
		if agentproto.DecodeStrict(data, &problem, 4) == nil && problem.Code != "" {
			return nil, "", &APIError{Status: resp.StatusCode, Code: problem.Code}
		}
		return nil, "", &APIError{Status: resp.StatusCode, Code: "malformed_response"}
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:]), nil
}

// AuthdState fetches the server-scoped signed offline policy state.
func (c *RemoteHTTPClient) AuthdState(ctx context.Context, agentID string) (authd.AuthdState, error) {
	var out authd.AuthdState
	err := c.call(ctx, http.MethodGet, "/agent/v1/authd/state", agentID, nil, &out)
	return out, err
}

// RotateCredential submits a CSR using the current mTLS identity and returns
// the replacement certificate. The caller must persist cert/key atomically.
func (c *RemoteHTTPClient) RotateCredential(ctx context.Context, agentID string, req agentproto.RotateCredentialRequest) (agentproto.RotateCredentialResponse, error) {
	var out agentproto.RotateCredentialResponse
	err := c.call(ctx, http.MethodPost, "/agent/v1/credentials/rotate", agentID, req, &out)
	return out, err
}

// RemoteEnrollmentResult is the durable outcome of one-time enrollment.
type RemoteEnrollmentResult struct {
	AgentID     string
	ServerID    string
	TenantID    string
	ExpiresAt   time.Time
	Certificate []byte
}

// EnrollRemote performs one-time outbound enrollment using the configured
// enrollment token file. It stores the private key (0600) before the request,
// verifies the CP-pinned CA and returned certificate, then atomically stores
// the certificate and removes the single-use token file.
func EnrollRemote(ctx context.Context, cfg Config) (RemoteEnrollmentResult, error) {
	var result RemoteEnrollmentResult
	if !cfg.IsRemote() {
		return result, errors.New("enrollment requires remote Agent mode")
	}
	u, err := url.Parse(strings.TrimSpace(cfg.ControlPlaneURL))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return result, errors.New("invalid control_plane_url")
	}
	roots, _, err := loadRootPool(cfg.TLSCAFile)
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(cfg.EnrollmentTokenFile) == "" {
		return result, errors.New("enrollment token file is required")
	}
	tokenInfo, err := os.Lstat(cfg.EnrollmentTokenFile)
	if err != nil {
		return result, fmt.Errorf("enrollment token file: %w", err)
	}
	if !tokenInfo.Mode().IsRegular() || tokenInfo.Mode()&os.ModeSymlink != 0 {
		return result, errors.New("enrollment token must be a regular non-symlink file")
	}
	if os.PathSeparator != '\\' && tokenInfo.Mode().Perm()&0o077 != 0 {
		return result, errors.New("enrollment token file mode must not grant group/world access")
	}
	tokenRaw, err := os.ReadFile(cfg.EnrollmentTokenFile)
	if err != nil {
		return result, errors.New("read enrollment token failed")
	}
	token := strings.TrimSpace(string(tokenRaw))
	if len(token) < 32 || len(token) > 256 {
		return result, errors.New("invalid enrollment token")
	}
	if err := prepareStateDir(cfg.StateDir); err != nil {
		return result, err
	}
	if err := ensureTLSKeyDir(cfg.TLSKeyFile); err != nil {
		return result, err
	}
	if err := ensureTLSKeyDir(cfg.TLSCertFile); err != nil {
		return result, err
	}
	keyPEM, csrPEM, err := agentremote.GenerateKeyAndCSR()
	if err != nil {
		return result, err
	}
	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil {
		return result, errors.New("generated Agent key invalid")
	}
	keyAny, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		return result, errors.New("generated Agent key invalid")
	}
	keyPub, err := x509.MarshalPKIXPublicKey(publicKeyOf(keyAny))
	if err != nil {
		return result, errors.New("generated Agent key invalid")
	}
	if err := writeFileAtomic(cfg.TLSKeyFile, keyPEM, 0o600); err != nil {
		return result, fmt.Errorf("write Agent key: %w", err)
	}
	hostname, _ := os.Hostname()
	if len(hostname) > 128 {
		hostname = hostname[:128]
	}
	reqBody := agentproto.EnrollRequest{
		ProtocolVersion: agentproto.ProtocolVersion, EnrollmentToken: token, CSR: string(csrPEM),
		AgentVersion: Version, OS: runtime.GOOS, Arch: runtime.GOARCH, Hostname: hostname,
		Capabilities: ops.Capabilities(), Nonce: randomNonce(), Timestamp: time.Now().UTC(),
	}
	payload, err := json.Marshal(reqBody)
	if err != nil {
		return result, errors.New("encode enrollment request")
	}
	enrollURL := *u
	enrollURL.Path = strings.TrimSuffix(u.Path, "/") + "/agent/v1/enroll"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, enrollURL.String(), bytes.NewReader(payload))
	if err != nil {
		return result, errors.New("build enrollment request")
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("User-Agent", "h2mp-agent/"+Version)
	httpReq.Header.Set(agentproto.HeaderRequestID, "enroll-"+randomNonce())
	httpReq.Header.Set(agentproto.HeaderTimestamp, time.Now().UTC().Format(time.RFC3339Nano))
	client := newRemoteTransport(u.Hostname(), roots, nil, 15*time.Second)
	resp, err := client.Do(httpReq)
	if err != nil {
		return result, errors.New("control plane enrollment endpoint unavailable")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, agentproto.MaxBodyBytes+1))
	if err != nil || len(data) > agentproto.MaxBodyBytes {
		return result, errors.New("invalid enrollment response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var problem agentproto.Problem
		if agentproto.DecodeStrict(data, &problem, 4) == nil && problem.Code != "" {
			return result, &APIError{Status: resp.StatusCode, Code: problem.Code}
		}
		return result, &APIError{Status: resp.StatusCode, Code: "malformed_response"}
	}
	var enroll agentproto.EnrollResponse
	if err := agentproto.DecodeStrict(data, &enroll, 8); err != nil {
		return result, errors.New("invalid enrollment response")
	}
	if enroll.AgentID == "" || enroll.ServerID == "" || enroll.CertificatePEM == "" || enroll.CABundlePEM == "" {
		return result, errors.New("incomplete enrollment response")
	}
	if _, err := domain.ParseID(enroll.AgentID); err != nil {
		return result, errors.New("invalid enrolled agent id")
	}
	if _, err := domain.ParseID(enroll.ServerID); err != nil {
		return result, errors.New("invalid enrolled server id")
	}
	// The Agent CA bundle is informational for future rotation; it is not the
	// CP server TLS trust root (that trust root is pinned in tls_ca_file).
	block, rest := pem.Decode([]byte(enroll.CABundlePEM))
	if block == nil || block.Type != "CERTIFICATE" || len(strings.TrimSpace(string(rest))) != 0 {
		return result, errors.New("invalid enrollment CA bundle")
	}
	certBlock, certRest := pem.Decode([]byte(enroll.CertificatePEM))
	if certBlock == nil || certBlock.Type != "CERTIFICATE" || len(strings.TrimSpace(string(certRest))) != 0 {
		return result, errors.New("invalid enrollment certificate")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil || cert.IsCA {
		return result, errors.New("invalid enrollment certificate")
	}
	certPub, err := x509.MarshalPKIXPublicKey(cert.PublicKey)
	if err != nil || !bytes.Equal(certPub, keyPub) {
		return result, errors.New("enrollment certificate public key mismatch")
	}
	bind, bindErr := agentremote.ParseCertificateBinding(cert)
	if bindErr != nil || bind.AgentID != domain.ID(enroll.AgentID) || bind.ServerID != domain.ID(enroll.ServerID) {
		return result, errors.New("enrollment certificate binding mismatch")
	}
	if enroll.TenantID != "" && bind.TenantID != domain.ID(enroll.TenantID) {
		return result, errors.New("enrollment certificate tenant mismatch")
	}
	if err := writeFileAtomic(cfg.TLSCertFile, []byte(enroll.CertificatePEM), 0o600); err != nil {
		return result, fmt.Errorf("write Agent certificate: %w", err)
	}
	if err := os.Remove(cfg.EnrollmentTokenFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return result, errors.New("Agent enrolled but failed to remove one-time enrollment token file")
	}
	result = RemoteEnrollmentResult{AgentID: enroll.AgentID, ServerID: enroll.ServerID, TenantID: enroll.TenantID, ExpiresAt: enroll.CertificateExpiresAt, Certificate: []byte(enroll.CertificatePEM)}
	return result, nil
}

// RotateRemoteCredential uses the current mTLS identity to obtain a
// replacement certificate, verifies that the returned certificate matches the
// newly generated key and persists key/certificate atomically.
func RotateRemoteCredential(ctx context.Context, cfg Config) error {
	if !cfg.IsRemote() {
		return errors.New("credential rotation requires remote Agent mode")
	}
	identity, ok, err := loadIdentity(cfg.StateDir)
	if err != nil || !ok || identity.AgentID == "" {
		return errors.New("agent identity is not established")
	}
	client, err := NewRemoteHTTPClient(cfg, 10*time.Second, nil, nil)
	if err != nil {
		return err
	}
	defer client.Close()
	keyPEM, csrPEM, err := agentremote.GenerateKeyAndCSR()
	if err != nil {
		return err
	}
	keyBlock, _ := pem.Decode(keyPEM)
	if keyBlock == nil {
		return errors.New("generated Agent key invalid")
	}
	keyAny, err := x509.ParsePKCS8PrivateKey(keyBlock.Bytes)
	if err != nil {
		return errors.New("generated Agent key invalid")
	}
	keyPub, err := x509.MarshalPKIXPublicKey(publicKeyOf(keyAny))
	if err != nil {
		return errors.New("generated Agent key invalid")
	}
	resp, err := client.RotateCredential(ctx, identity.AgentID, agentproto.RotateCredentialRequest{
		CSR: string(csrPEM), Nonce: randomNonce(), Timestamp: time.Now().UTC(),
	})
	if err != nil {
		return err
	}
	certBlock, rest := pem.Decode([]byte(resp.CertificatePEM))
	if certBlock == nil || certBlock.Type != "CERTIFICATE" || len(strings.TrimSpace(string(rest))) != 0 {
		return errors.New("invalid rotated certificate")
	}
	cert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return errors.New("invalid rotated certificate")
	}
	certPub, err := x509.MarshalPKIXPublicKey(cert.PublicKey)
	if err != nil || !bytes.Equal(certPub, keyPub) {
		return errors.New("rotated certificate public key mismatch")
	}
	binding, err := agentremote.ParseCertificateBinding(cert)
	if err != nil || string(binding.AgentID) != identity.AgentID || string(binding.ServerID) != identity.ServerID || string(binding.TenantID) != identity.TenantID {
		return errors.New("rotated certificate binding mismatch")
	}
	if err := ensureTLSKeyDir(cfg.TLSKeyFile); err != nil {
		return err
	}
	if err := ensureTLSKeyDir(cfg.TLSCertFile); err != nil {
		return err
	}
	if err := writeFileAtomic(cfg.TLSKeyFile, keyPEM, 0o600); err != nil {
		return errors.New("persist rotated Agent key failed")
	}
	if err := writeFileAtomic(cfg.TLSCertFile, []byte(resp.CertificatePEM), 0o600); err != nil {
		return errors.New("persist rotated Agent certificate failed")
	}
	return nil
}

func publicKeyOf(key any) any {
	if k, ok := key.(*ecdsa.PrivateKey); ok {
		return &k.PublicKey
	}
	return nil
}

func randomNonce() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return ""
	}
	return hex.EncodeToString(buf)
}
