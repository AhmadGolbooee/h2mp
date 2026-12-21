package core

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStatsClientTrafficOnlineKickInternalOnly(t *testing.T) {
	const secret = "0123456789abcdef0123456789abcdef"
	var seen []string
	var kickBody []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != secret {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/traffic":
			if r.URL.RawQuery != "" {
				t.Errorf("traffic must not use query/clear: %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"u1":{"tx":10,"rx":20}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/online":
			_, _ = w.Write([]byte(`{"u1":2,"u2":1}`))
		case r.Method == http.MethodPost && r.URL.Path == "/kick":
			if err := json.NewDecoder(r.Body).Decode(&kickBody); err != nil {
				t.Errorf("kick body: %v", err)
			}
			w.WriteHeader(http.StatusOK)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	host, port, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("test server addr=%s err=%v", addr, err)
	}
	client, err := NewStatsClient(addr, secret, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	traffic, err := client.Traffic(context.Background())
	if err != nil || traffic["u1"].Tx != 10 || traffic["u1"].Rx != 20 {
		t.Fatalf("traffic=%+v err=%v", traffic, err)
	}
	online, err := client.Online(context.Background())
	if err != nil || online["u1"] != 2 || online["u2"] != 1 {
		t.Fatalf("online=%+v err=%v", online, err)
	}
	if err := client.Kick(context.Background(), []string{"u1", "u2"}); err != nil {
		t.Fatal(err)
	}
	if len(kickBody) != 2 || kickBody[0] != "u1" || kickBody[1] != "u2" {
		t.Fatalf("kick body=%v", kickBody)
	}
	// Invalid IDs / bounds rejected before request.
	if err := client.Kick(context.Background(), nil); err == nil {
		t.Fatal("empty kick should fail")
	}
	if err := client.Kick(context.Background(), []string{"u1", "u1"}); err == nil {
		t.Fatal("duplicate kick should fail")
	}
	// Wrong secret rejected by server; our client maps to safe code.
	bad, _ := NewStatsClient(addr, strings.Repeat("f", 32), time.Second)
	if _, err := bad.Online(context.Background()); err == nil {
		t.Fatal("wrong secret should fail")
	}
	for _, uri := range seen {
		if strings.Contains(uri, "clear") || strings.Contains(uri, "dump") {
			t.Fatalf("destructive/forbidden stats request: %s", uri)
		}
	}
	_ = port
}
