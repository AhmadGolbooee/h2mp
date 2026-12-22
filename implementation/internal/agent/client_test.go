package agent

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
)

func TestHTTPClientPollDecodesDeepFirewallParameters(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "cp.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"assignments":[{"assignment_id":"a1","task_id":"01a29af4-e5a6-7650-9e5c-d330f51d4fe4","attempt":1,"lease_id":"a1","type":"network.firewall.apply","target_type":"network","target_id":"01a29af4-c406-77b1-b07c-2caa90823fd8","server_id":"01a29af4-8189-7cee-993e-8b2e46afcb04","parameters":{"rules":{"chains":[{"name":"input","type":"filter","hook":"input","priority":0,"policy":"accept","rules":[{"protocol":"udp","destination_port":24443,"destination_port_end":24443,"action":"accept"}]}]}},"preconditions":{},"issued_at":"2026-12-22T00:00:00Z"}],"server_time":"2026-12-22T00:00:00Z"}`))
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	client, err := NewHTTPClient(sock, 2*time.Second, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	resp, err := client.Poll(context.Background(), "agent", agentproto.PollRequest{WaitSeconds: 0, MaxItems: 1})
	if err != nil {
		t.Fatalf("poll with nested firewall parameters failed: %v", err)
	}
	if len(resp.Assignments) != 1 || resp.Assignments[0].Type != "network.firewall.apply" {
		t.Fatalf("unexpected poll response: %+v", resp)
	}
}
