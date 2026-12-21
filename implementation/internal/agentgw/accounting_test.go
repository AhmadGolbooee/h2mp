package agentgw

import (
	"context"
	"net/http"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/ops"
)

type fakeUsageProvider struct {
	targetsResp agentproto.AccountingTargetsResponse
	usageResp   agentproto.UsageUploadResponse
	gotScope    domain.TenantScope
	gotAgent    domain.LocalAgent
	gotUsage    agentproto.UsageUploadRequest
	usageCalls  int
}

func (f *fakeUsageProvider) BuildAccountingTargets(_ context.Context, scope domain.TenantScope) (agentproto.AccountingTargetsResponse, error) {
	f.gotScope = scope
	return f.targetsResp, nil
}

func (f *fakeUsageProvider) IngestUsageBatch(_ context.Context, scope domain.TenantScope, identity domain.LocalAgent, req agentproto.UsageUploadRequest) (agentproto.UsageUploadResponse, error) {
	f.gotScope = scope
	f.gotAgent = identity
	f.gotUsage = req
	f.usageCalls++
	return f.usageResp, nil
}

func TestAgentAccountingTargetsAndUsageEndpoint(t *testing.T) {
	env := newAdapterEnv(t)
	hb := env.bootstrap()
	now := env.clock.Now().UTC()
	provider := &fakeUsageProvider{
		targetsResp: agentproto.AccountingTargetsResponse{
			Targets: []agentproto.AccountingTarget{{
				InstanceID: string(mustID(t)), InstanceName: "node-1", TenantID: string(env.tenantID), ServerID: hb.ServerID,
				StatsListen: "127.0.0.1:29001", StatsSecret: "0123456789abcdef0123456789abcdef", PollIntervalSeconds: 5,
			}},
			ServerTime: now, GeneratedAt: now,
		},
		usageResp: agentproto.UsageUploadResponse{
			Results:        []agentproto.UsageEventResult{{EventID: "evt-1", Outcome: "applied"}},
			AcceptedGapIDs: []string{"gap-1"}, AcceptedThroughSequence: 1, ServerTime: now,
		},
	}
	env.srv.cfg.AccountingTargets = provider
	env.srv.cfg.Usage = provider
	// GET targets requires JSON content-type? GET routes must not require it.
	rec := env.do(http.MethodGet, "/agent/v1/accounting/targets", nil, headers{reqID: env.nextReqID(), agentID: hb.AgentID, ct: "-"})
	if rec.Code != http.StatusOK || !containsAll(rec.Body.String(), "127.0.0.1:29001", "0123456789abcdef0123456789abcdef") {
		t.Fatalf("targets status=%d body=%s", rec.Code, rec.Body.String())
	}
	if provider.gotScope.TenantID != env.tenantID {
		t.Fatalf("scope tenant=%s", provider.gotScope.TenantID)
	}
	// Method mismatch and query rejection.
	rec = env.do(http.MethodPost, "/agent/v1/accounting/targets", []byte(`{}`), headers{reqID: env.nextReqID(), agentID: hb.AgentID})
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("targets POST status=%d", rec.Code)
	}
	// Usage upload success delegates identity/scope/body.
	payload := env.jsonBody(agentproto.UsageUploadRequest{
		Events: []agentproto.UsageEvent{{
			EventID: "evt-1", AgentSequence: 1, InstanceID: string(mustID(t)), UserID: string(mustID(t)),
			TxBytes: 1, RxBytes: 2, WindowStart: now, WindowEnd: now.Add(time.Second), CounterReset: false,
			Source: "core.traffic", PayloadHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		}},
		Gaps: []agentproto.UsageGap{{GapID: "gap-1", Kind: "wal_overflow", ObservedAt: now}},
	})
	rec = env.do(http.MethodPost, "/agent/v1/usage", payload, headers{reqID: env.nextReqID(), agentID: hb.AgentID})
	if rec.Code != http.StatusOK || provider.usageCalls != 1 || string(provider.gotAgent.AgentID) != hb.AgentID {
		t.Fatalf("usage status=%d body=%s calls=%d agent=%v", rec.Code, rec.Body.String(), provider.usageCalls, provider.gotAgent)
	}
	// Strict body validation and identity requirement.
	rec = env.do(http.MethodPost, "/agent/v1/usage", []byte(`{"unknown":1}`), headers{reqID: env.nextReqID(), agentID: hb.AgentID})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown usage body status=%d", rec.Code)
	}
	rec = env.do(http.MethodGet, "/agent/v1/accounting/targets", nil, headers{reqID: env.nextReqID(), ct: "-"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("targets without agent id status=%d", rec.Code)
	}
	// Providers unavailable -> 503 not success.
	env.srv.cfg.Usage = nil
	env.srv.cfg.AccountingTargets = nil
	rec = env.do(http.MethodPost, "/agent/v1/usage", payload, headers{reqID: env.nextReqID(), agentID: hb.AgentID})
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("usage without provider status=%d", rec.Code)
	}
	_ = ops.Capabilities()
}

func containsAll(haystack string, parts ...string) bool {
	for _, part := range parts {
		found := false
		for i := 0; i+len(part) <= len(haystack); i++ {
			if haystack[i:i+len(part)] == part {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
