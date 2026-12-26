package storetest

import (
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func testM10Contracts(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	tenant := newTenant(t, ctx, st, "m10-tenant", "M10 Tenant", now)
	other := newTenant(t, ctx, st, "m10-other", "M10 Other", now)
	scope, err := domain.NewTenantScope(tenant.ID)
	reqNoErr(t, err, "scope")
	otherScope, err := domain.NewTenantScope(other.ID)
	reqNoErr(t, err, "other scope")
	refs := env.SeedReference(t, tenant.ID)

	// Certificates.
	cert := domain.Certificate{
		ID: newID(t), TenantID: tenant.ID, Name: "M10 cert", Kind: "self_signed", Origin: domain.CertificateOriginImported,
		ServerID: &refs.ServerID, InstanceID: &refs.InstanceID, Subject: "CN=vpn.example.com",
		SANs: []string{"vpn.example.com"}, FingerprintSHA256: strings.Repeat("a", 64), Serial: "01",
		Issuer: "CN=test", NotBefore: now, NotAfter: now.Add(90 * 24 * time.Hour), CertPEM: "-----BEGIN CERTIFICATE-----\ntest\n-----END CERTIFICATE-----\n",
		KeyCiphertext: []byte{1, 2, 3}, Status: "valid", Challenge: "http01", RenewalStatus: "none", KeyAlgorithm: "ecdsa-p256",
		CreatedAt: now, UpdatedAt: now,
	}
	reqNoErr(t, st.Certificates().Create(ctx, scope, cert), "create certificate")
	gotCert, err := st.Certificates().Get(ctx, scope, cert.ID)
	reqNoErr(t, err, "get certificate")
	reqEqual(t, gotCert.Origin, domain.CertificateOriginImported, "certificate origin")
	reqEqual(t, len(gotCert.SANs), 1, "certificate sans")
	reqEqual(t, len(gotCert.KeyCiphertext), 3, "certificate key ciphertext")
	certs, err := st.Certificates().List(ctx, scope, store.CertificateFilter{Origin: "imported", Limit: 10})
	reqNoErr(t, err, "list certificates")
	reqEqual(t, len(certs), 1, "certificate count")
	_, err = st.Certificates().Get(ctx, otherScope, cert.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant certificate")
	cert.Origin = domain.CertificateOriginACME
	cert.AutoRenew = true
	cert.RenewalStatus = "pending"
	cert.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.Certificates().Update(ctx, scope, cert), "update certificate")
	due, err := st.Certificates().ListRenewalDue(ctx, scope, now.Add(120*24*time.Hour), 10)
	reqNoErr(t, err, "list renewal due")
	reqEqual(t, len(due), 1, "renewal due count")
	reqNoErr(t, st.Certificates().Delete(ctx, scope, cert.ID), "delete certificate")
	_, err = st.Certificates().Get(ctx, scope, cert.ID)
	reqCode(t, err, domain.ProblemNotFound, "deleted certificate")

	// ACME accounts.
	account := domain.ACMEAccount{
		ID: newID(t), TenantID: tenant.ID, Name: "staging", DirectoryURL: "https://acme-staging.example/directory",
		ContactEmail: "ops@example.com", AccountKeyCiphertext: []byte{9, 8, 7}, Status: "active", CreatedAt: now, UpdatedAt: now,
	}
	reqNoErr(t, st.ACMEAccounts().Create(ctx, scope, account), "create ACME account")
	gotAccount, err := st.ACMEAccounts().Get(ctx, scope, account.ID)
	reqNoErr(t, err, "get ACME account")
	reqEqual(t, gotAccount.ContactEmail, "ops@example.com", "ACME email")
	reqEqual(t, len(gotAccount.AccountKeyCiphertext), 3, "ACME key ciphertext")
	_, err = st.ACMEAccounts().Get(ctx, otherScope, account.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant ACME account")
	account.LastUsedAt = &now
	account.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.ACMEAccounts().Update(ctx, scope, account), "update ACME account")
	accounts, err := st.ACMEAccounts().List(ctx, scope, 10)
	reqNoErr(t, err, "list ACME accounts")
	reqEqual(t, len(accounts), 1, "ACME account count")

	// Firewall rules and observed state.
	redirect := 24443
	rule := domain.FirewallRule{
		ID: newID(t), TenantID: tenant.ID, ServerID: refs.ServerID, InstanceID: &refs.InstanceID,
		RuleSetGeneration: 1, RuleGroup: "hopping", Description: "hop", Priority: 100, Family: "ipv4",
		Protocol: "udp", PortStart: 20000, PortEnd: 20010, Action: "redirect", RedirectToPort: &redirect,
		OwnerTag: "h2mp", Enabled: true, CreatedAt: now, UpdatedAt: now,
	}
	reqNoErr(t, st.Firewall().CreateRule(ctx, scope, rule), "create firewall rule")
	gotRule, err := st.Firewall().GetRule(ctx, scope, rule.ID)
	reqNoErr(t, err, "get firewall rule")
	reqEqual(t, gotRule.PortEnd, 20010, "rule port end")
	reqEqual(t, *gotRule.RedirectToPort, 24443, "rule redirect")
	reqEqual(t, len(gotRule.SourceCIDRs), 0, "rule source empty")
	_, err = st.Firewall().GetRule(ctx, otherScope, rule.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant firewall rule")
	rules, err := st.Firewall().ListRules(ctx, scope, &refs.ServerID, 10)
	reqNoErr(t, err, "list firewall rules")
	reqEqual(t, len(rules), 1, "firewall rule count")
	gen, err := st.Firewall().NextRuleGeneration(ctx, scope, refs.ServerID)
	reqNoErr(t, err, "next rule generation")
	reqEqual(t, gen, int64(2), "next generation")
	reqNoErr(t, st.Firewall().MarkRulesApplied(ctx, scope, refs.ServerID, 2, strings.Repeat("b", 64)), "mark rules applied")
	gotRule, _ = st.Firewall().GetRule(ctx, scope, rule.ID)
	reqEqual(t, gotRule.AppliedHash, strings.Repeat("b", 64), "applied hash")
	state := domain.FirewallState{ServerID: refs.ServerID, TenantID: tenant.ID, TablePresent: true, ActualSHA256: strings.Repeat("c", 64), DesiredSHA256: strings.Repeat("d", 64), ObservedAt: &now, Source: "apply"}
	reqNoErr(t, st.FirewallStates().Upsert(ctx, scope, state), "upsert firewall state")
	gotState, err := st.FirewallStates().Get(ctx, scope, refs.ServerID)
	reqNoErr(t, err, "get firewall state")
	reqEqual(t, gotState.ActualSHA256, strings.Repeat("c", 64), "state actual hash")
	reqEqual(t, gotState.DesiredSHA256, strings.Repeat("d", 64), "state desired hash")
	_, err = st.FirewallStates().Get(ctx, otherScope, refs.ServerID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant firewall state")
	reqNoErr(t, st.Firewall().DeleteRule(ctx, scope, rule.ID), "delete firewall rule")

	// Hopping profiles.
	profile := domain.HoppingProfile{
		ID: newID(t), TenantID: tenant.ID, ServerID: refs.ServerID, InstanceID: refs.InstanceID, Name: "hop",
		Protocol: "udp", PortSet: "20000-20010", PortStart: 20000, PortEnd: 20010, IntervalMode: "fixed", IntervalSeconds: ptr(30),
		Enabled: true, Status: "pending", Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	reqNoErr(t, st.Hopping().Create(ctx, scope, profile), "create hopping profile")
	dup := profile
	dup.ID = newID(t)
	reqCode(t, st.Hopping().Create(ctx, scope, dup), domain.ProblemConflict, "duplicate active hopping profile")
	gotProfile, err := st.Hopping().Get(ctx, scope, profile.ID)
	reqNoErr(t, err, "get hopping profile")
	reqEqual(t, *gotProfile.IntervalSeconds, 30, "hopping interval")
	reqEqual(t, gotProfile.PortSet, "20000-20010", "hopping port set")
	active, err := st.Hopping().GetActiveForInstance(ctx, scope, refs.InstanceID)
	reqNoErr(t, err, "get active hopping")
	reqEqual(t, active.ID, profile.ID, "active hopping id")
	_, err = st.Hopping().Get(ctx, otherScope, profile.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant hopping")
	profile.Status = "active"
	profile.LastSnapshotID = "abcdef0123456789"
	profile.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.Hopping().Update(ctx, scope, profile), "update hopping profile")
	gotProfile, _ = st.Hopping().Get(ctx, scope, profile.ID)
	reqEqual(t, gotProfile.Status, "active", "hopping status")
	reqEqual(t, gotProfile.LastSnapshotID, "abcdef0123456789", "hopping snapshot")
	profiles, err := st.Hopping().List(ctx, scope, &refs.InstanceID, false, 10)
	reqNoErr(t, err, "list hopping profiles")
	reqEqual(t, len(profiles), 1, "hopping list count")

	// Port inventory allocation, overlap, release and check status.
	alloc, err := st.PortInventory().AllocateRange(ctx, scope, refs.ServerID, &refs.InstanceID, "udp", "core", 40000, 40010, 4, now)
	reqNoErr(t, err, "allocate port range")
	reqEqual(t, alloc.PortStart, 40000, "allocated start")
	reqEqual(t, alloc.PortEnd, 40003, "allocated end")
	_, err = st.PortInventory().ReserveRange(ctx, scope, refs.ServerID, nil, "udp", "core", 40002, 40005, now)
	reqCode(t, err, domain.ProblemConflict, "overlapping port range")
	overlap, err := st.PortInventory().HasOverlap(ctx, scope, refs.ServerID, "udp", 40003, 40004, nil)
	reqNoErr(t, err, "has overlap")
	reqEqual(t, overlap, true, "overlap true")
	_, err = st.PortInventory().GetAllocation(ctx, otherScope, alloc.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant allocation")
	list, err := st.PortInventory().ListAllocations(ctx, scope, store.PortAllocationFilter{ServerID: &refs.ServerID, Purpose: "core", Limit: 10})
	reqNoErr(t, err, "list allocations")
	reqEqual(t, len(list), 1, "allocation list count")
	reqNoErr(t, st.PortInventory().UpdateCheckStatus(ctx, scope, alloc.ID, "unavailable", now), "update check")
	gotAlloc, _ := st.PortInventory().GetAllocation(ctx, scope, alloc.ID)
	reqEqual(t, gotAlloc.CheckStatus, "unavailable", "check status")
	reqNoErr(t, st.PortInventory().ReleaseAllocation(ctx, scope, alloc.ID, now), "release allocation")
	gotAlloc, _ = st.PortInventory().GetAllocation(ctx, scope, alloc.ID)
	reqEqual(t, gotAlloc.Status, "released", "released status")
	overlap, _ = st.PortInventory().HasOverlap(ctx, scope, refs.ServerID, "udp", 40000, 40003, nil)
	reqEqual(t, overlap, false, "released range reusable")
}
