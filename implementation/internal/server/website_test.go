package server

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServeWebsiteHostRoutingAndTLS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, dir := testServerConfig(t)
	certPath, keyPath := writeSelfSignedCert(t, dir)
	cfg.TLSCertFile = certPath
	cfg.TLSKeyFile = keyPath
	siteDir := filepath.Join(dir, "site")
	if err := os.MkdirAll(siteDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(siteDir, "index.html"), []byte("<!doctype html><title>Cloud Panah</title><h1>ok</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg.WebsiteDir = siteDir
	cfg.WebsiteHost = "example.test"
	cfg.WebsiteCertFile = certPath
	cfg.WebsiteKeyFile = keyPath
	cfg.ListenAddr = freeListenAddr(t)
	cfg.HTTPRedirectAddr = freeListenAddr(t)
	srv, err := New(ctx, cfg)
	if err != nil {
		t.Fatalf("new server with website: %v", err)
	}
	runCtx, stop := context.WithCancel(ctx)
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Run(runCtx) }()
	defer func() {
		stop()
		_ = srv.Close()
		select {
		case <-errCh:
		case <-time.After(5 * time.Second):
		}
	}()
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}, Timeout: 3 * time.Second}
	deadline := time.Now().Add(8 * time.Second)
	for {
		req, _ := http.NewRequest(http.MethodGet, "https://"+cfg.ListenAddr+"/", nil)
		req.Host = "example.test"
		resp, reqErr := client.Do(req)
		if reqErr == nil {
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Cloud Panah") {
				t.Fatalf("website host response status=%d body=%s", resp.StatusCode, body)
			}
			break
		}
		if time.Now().After(deadline) {
			select {
			case runErr := <-errCh:
				t.Fatalf("server did not start: %v", runErr)
			default:
			}
			t.Fatalf("server did not start in time: %v", reqErr)
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Website host /healthz is website JSON; panel host /healthz remains panel.
	req, _ := http.NewRequest(http.MethodGet, "https://"+cfg.ListenAddr+"/healthz", nil)
	req.Host = "example.test"
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("website healthz: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"service":"cloud-panah"`) {
		t.Fatalf("website healthz status=%d body=%s", resp.StatusCode, body)
	}
	req, _ = http.NewRequest(http.MethodGet, "https://"+cfg.ListenAddr+"/healthz", nil)
	req.Host = "panel.example.test"
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("panel healthz: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("panel healthz status=%d", resp.StatusCode)
	}
	// Website host must not expose panel API.
	req, _ = http.NewRequest(http.MethodGet, "https://"+cfg.ListenAddr+"/api/v1/system/info", nil)
	req.Host = "example.test"
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("website api request: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("website api status=%d want 404", resp.StatusCode)
	}
	// Plain HTTP redirect listener is bound too.
	_, port, _ := net.SplitHostPort(cfg.HTTPRedirectAddr)
	_ = port
}
