package storetest

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/store"
)

func jsonSemanticEqual(a, b string) bool {
	var av, bv any
	if json.Unmarshal([]byte(a), &av) != nil || json.Unmarshal([]byte(b), &bv) != nil {
		return a == b
	}
	return reflect.DeepEqual(av, bv)
}

func testM5Contracts(t *testing.T, env *Env) {
	ctx := ctxT(t)
	st := env.Store
	now := time.Date(2026, 12, 20, 6, 0, 0, 0, time.UTC)
	tenant := newTenant(t, ctx, st, "m5-tenant", "M5", now)
	scope, err := domain.NewTenantScope(tenant.ID)
	reqNoErr(t, err, "scope")

	// Core version catalog.
	version := domain.CoreVersion{
		ID: newID(t), Version: "v2.14.1", Channel: "stable", OS: "linux", Arch: "amd64",
		ArtifactURL: "https://github.com/apernet/hysteria/releases/tag/app/v2.14.1",
		SHA256:      strings.Repeat("a", 64), Signature: "commit:9e099131c474a699d2c310bab676d0d717c497f0",
		Manifest: `{"source":"reproducible"}`, ReleasedAt: now, Status: domain.CoreVersionAvailable, CreatedAt: now,
	}
	reqNoErr(t, st.CoreVersions().Create(ctx, version), "create core version")
	gotVersion, err := st.CoreVersions().Get(ctx, version.ID)
	reqNoErr(t, err, "get core version")
	if gotVersion.Version != version.Version || gotVersion.SHA256 != version.SHA256 || !jsonSemanticEqual(gotVersion.Manifest, version.Manifest) {
		t.Fatalf("core version mismatch: %+v", gotVersion)
	}
	byVer, err := st.CoreVersions().GetByVersion(ctx, "v2.14.1", "linux", "amd64")
	reqNoErr(t, err, "get core version by version")
	if byVer.ID != version.ID {
		t.Fatalf("core version lookup mismatch: %+v", byVer)
	}
	dup := version
	dup.ID = newID(t)
	reqErr(t, st.CoreVersions().Create(ctx, dup), "duplicate core version")
	listedVersions, err := st.CoreVersions().List(ctx)
	reqNoErr(t, err, "list core versions")
	if len(listedVersions) != 1 {
		t.Fatalf("core version list len=%d", len(listedVersions))
	}

	// Local server identity prerequisite.
	agent, err := st.LocalAgents().EnsureLocalAgent(ctx, scope, "local", "1.0", "0.5.0", "linux", "amd64", []string{"core.config.apply"})
	reqNoErr(t, err, "ensure local agent")

	instance := domain.HysteriaInstance{
		ID: newID(t), TenantID: tenant.ID, ServerID: agent.ServerID, Name: "node-1",
		CoreVersionID: version.ID, Status: domain.InstanceProvisioning, AuthMode: domain.AuthModeStaticPassword,
		UnitName: "h2mp-instance@node-1.service", Enabled: true, CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	reqNoErr(t, st.Instances().Create(ctx, scope, instance), "create instance")
	gotInstance, err := st.Instances().Get(ctx, scope, instance.ID)
	reqNoErr(t, err, "get instance")
	if gotInstance.Name != "node-1" || gotInstance.Status != domain.InstanceProvisioning || !gotInstance.Enabled || gotInstance.Version != 1 {
		t.Fatalf("instance mismatch: %+v", gotInstance)
	}
	instances, err := st.Instances().List(ctx, scope, 10)
	reqNoErr(t, err, "list instances")
	if len(instances) != 1 || instances[0].ID != instance.ID {
		t.Fatalf("instance list mismatch: %+v", instances)
	}
	dupInstance := instance
	dupInstance.ID = newID(t)
	reqErr(t, st.Instances().Create(ctx, scope, dupInstance), "duplicate instance name")

	config1 := domain.ServerConfiguration{
		ID: newID(t), TenantID: tenant.ID, InstanceID: instance.ID, Generation: 1, Status: domain.ConfigValidated,
		ConfigDocument: []byte("encrypted-config-1"), ConfigSHA256: strings.Repeat("b", 64), ValidationResult: `{"valid":true}`, CreatedAt: now,
	}
	reqNoErr(t, st.Configurations().Create(ctx, scope, config1), "create config 1")
	gotConfig, err := st.Configurations().GetByInstanceGeneration(ctx, scope, instance.ID, 1)
	reqNoErr(t, err, "get config 1")
	if gotConfig.ID != config1.ID || string(gotConfig.ConfigDocument) != "encrypted-config-1" || !jsonSemanticEqual(gotConfig.ValidationResult, `{"valid":true}`) {
		t.Fatalf("config mismatch: %+v", gotConfig)
	}
	reqNoErr(t, st.Configurations().UpdateStatus(ctx, scope, config1.ID, domain.ConfigActive, &now, nil), "activate config 1")
	gotInstance.ActiveConfigID = &config1.ID
	sha := strings.Repeat("b", 64)
	gotInstance.ObservedConfigSHA256 = &sha
	gotInstance.Status = domain.InstanceRunning
	gotInstance.UpdatedAt = now.Add(time.Minute)
	reqNoErr(t, st.Instances().Update(ctx, scope, gotInstance), "update instance")
	updated, err := st.Instances().Get(ctx, scope, instance.ID)
	reqNoErr(t, err, "get updated instance")
	if updated.Status != domain.InstanceRunning || updated.Version != 2 || updated.ActiveConfigID == nil || *updated.ActiveConfigID != config1.ID || updated.ObservedConfigSHA256 == nil || *updated.ObservedConfigSHA256 != sha {
		t.Fatalf("updated instance mismatch: %+v", updated)
	}
	stale := updated
	stale.Version = 1
	reqCode(t, st.Instances().Update(ctx, scope, stale), domain.ProblemConflict, "stale instance version")

	config2 := config1
	config2.ID = newID(t)
	config2.Generation = 2
	config2.Status = domain.ConfigValidated
	config2.ConfigDocument = []byte("encrypted-config-2")
	config2.ConfigSHA256 = strings.Repeat("c", 64)
	reqNoErr(t, st.Configurations().Create(ctx, scope, config2), "create config 2")
	// Only one active config per instance (partial unique index).
	reqCode(t, st.Configurations().UpdateStatus(ctx, scope, config2.ID, domain.ConfigActive, &now, nil), domain.ProblemConflict, "duplicate active config")
	reqNoErr(t, st.WithTx(ctx, func(tx store.Store) error {
		if err := tx.Configurations().UpdateStatus(ctx, scope, config1.ID, domain.ConfigSuperseded, &now, &config2.ID); err != nil {
			return err
		}
		return tx.Configurations().UpdateStatus(ctx, scope, config2.ID, domain.ConfigActive, &now, nil)
	}), "supersede and activate config 2")
	revs, err := st.Configurations().ListByInstance(ctx, scope, instance.ID)
	reqNoErr(t, err, "list config revisions")
	if len(revs) != 2 || revs[0].Generation != 2 || revs[0].Status != domain.ConfigActive || revs[1].Status != domain.ConfigSuperseded || revs[1].SupersededBy == nil || *revs[1].SupersededBy != config2.ID {
		t.Fatalf("revision list mismatch: %+v", revs)
	}
	// Tenant isolation for instances/configs.
	otherTenant := newTenant(t, ctx, st, "m5-other", "Other", now)
	otherScope, _ := domain.NewTenantScope(otherTenant.ID)
	_, err = st.Instances().Get(ctx, otherScope, instance.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant instance")
	if list, err := st.Instances().List(ctx, otherScope, 10); err != nil || len(list) != 0 {
		t.Fatalf("cross-tenant list leak: %+v err=%v", list, err)
	}
	_, err = st.Configurations().Get(ctx, otherScope, config1.ID)
	reqCode(t, err, domain.ProblemNotFound, "cross-tenant config")
}
