package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"

	"h2mp.local/h2mp/internal/api"
	"h2mp.local/h2mp/internal/crypto"
	"h2mp.local/h2mp/internal/domain"
	"h2mp.local/h2mp/internal/testutil"
)

type concurrentHTTPResult struct {
	status   int
	body     []byte
	replayed string
	err      error
}

func concurrentRequest(client *http.Client, baseURL, csrf, method, path string, body any, idemKey string) concurrentHTTPResult {
	var result concurrentHTTPResult
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			result.err = err
			return result
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, baseURL+path, reader)
	if err != nil {
		result.err = err
		return result
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Origin", baseURL)
	req.Header.Set("X-CSRF-Token", csrf)
	req.Header.Set("Idempotency-Key", idemKey)
	resp, err := client.Do(req)
	if err != nil {
		result.err = err
		return result
	}
	defer resp.Body.Close()
	result.status = resp.StatusCode
	result.replayed = resp.Header.Get("Idempotent-Replayed")
	result.body, result.err = io.ReadAll(resp.Body)
	return result
}

func createTenantOwnerForAPI(t *testing.T, e *apiEnv, slug, username, password string) {
	t.Helper()
	ctx := context.Background()
	now := e.clock.Now().UTC()
	tenantID, err := domain.NewID()
	testutil.RequireNoError(t, err, "tenant id")
	adminID, err := domain.NewID()
	testutil.RequireNoError(t, err, "admin id")
	hash, err := crypto.HashPassword(password, e.appCfg.PasswordParams)
	testutil.RequireNoError(t, err, "hash password")
	tenant := domain.Tenant{ID: tenantID, Slug: slug, Name: slug, Status: domain.TenantActive, Settings: "{}", CreatedAt: now, UpdatedAt: now}
	admin := domain.Administrator{
		ID: adminID, TenantID: tenantID, Username: username, DisplayName: username, PasswordHash: hash,
		Status: domain.AdministratorActive, Locale: "en", CreatedAt: now, UpdatedAt: now, Version: 1,
	}
	scope, err := domain.NewTenantScope(tenantID)
	testutil.RequireNoError(t, err, "scope")
	testutil.RequireNoError(t, e.st.Tenants().Create(ctx, tenant), "create tenant")
	testutil.RequireNoError(t, e.st.Administrators().Create(ctx, scope, admin), "create tenant admin")
	testutil.RequireNoError(t, e.svc.SeedTenantRBAC(ctx, scope), "seed tenant RBAC")
	ownerRole, err := e.svc.OwnerRole(ctx, scope)
	testutil.RequireNoError(t, err, "owner role")
	bindingID, err := domain.NewID()
	testutil.RequireNoError(t, err, "binding id")
	binding := domain.RoleBinding{ID: bindingID, TenantID: tenantID, AdministratorID: adminID, RoleID: ownerRole.ID, CreatedAt: now}
	testutil.RequireNoError(t, e.st.Roles().AssignRole(ctx, scope, binding), "assign tenant owner")
}

func TestIdempotencyConcurrentAcrossHandlerInstancesExecutesOnce(t *testing.T) {
	e := newAPIEnv(t, nil)
	_, ownerPassword := e.loggedInOwner()
	secondHandler, err := api.New(e.svc, api.Config{Clock: e.clock})
	testutil.RequireNoError(t, err, "second handler")
	var calls atomic.Uint64
	wrapper := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1)%2 == 0 {
			secondHandler.ServeHTTP(w, r)
			return
		}
		e.h.ServeHTTP(w, r)
	})
	ts := httptest.NewTLSServer(wrapper)
	defer ts.Close()
	baseClient := ts.Client()
	client := *baseClient
	jar, err := cookiejar.New(nil)
	testutil.RequireNoError(t, err, "cookie jar")
	client.Jar = jar
	u, err := url.Parse(ts.URL)
	testutil.RequireNoError(t, err, "server url")
	csrf := func() string {
		for _, cookie := range jar.Cookies(u) {
			if cookie.Name == "h2mp_csrf" {
				return cookie.Value
			}
		}
		return ""
	}
	do := func(method, path string, body any, withCSRF bool, idemKey string) (*http.Response, []byte) {
		var reader io.Reader
		if body != nil {
			raw, marshalErr := json.Marshal(body)
			testutil.RequireNoError(t, marshalErr, "marshal")
			reader = bytes.NewReader(raw)
		}
		req, reqErr := http.NewRequest(method, ts.URL+path, reader)
		testutil.RequireNoError(t, reqErr, "request")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if withCSRF {
			req.Header.Set("Origin", ts.URL)
			req.Header.Set("X-CSRF-Token", csrf())
		}
		if idemKey != "" {
			req.Header.Set("Idempotency-Key", idemKey)
		}
		resp, doErr := client.Do(req)
		testutil.RequireNoError(t, doErr, "do")
		defer resp.Body.Close()
		out, _ := io.ReadAll(resp.Body)
		return resp, out
	}
	resp, body := do(http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "owner", "password": ownerPassword}, false, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status=%d body=%s", resp.StatusCode, body)
	}
	csrfToken := csrf()
	roleBody := map[string]any{"name": "cross-handler-concurrent-role", "permissions": []string{"server:read"}}
	const key = "cross-handler-concurrent-key"
	start := make(chan struct{})
	results := make([]concurrentHTTPResult, 4)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i] = concurrentRequest(&client, ts.URL, csrfToken, http.MethodPost, "/api/v1/roles", roleBody, key)
		}(i)
	}
	close(start)
	wg.Wait()
	ids := map[string]bool{}
	nonReplay := 0
	for i, result := range results {
		if result.err != nil || result.status != http.StatusCreated {
			t.Fatalf("cross-handler request %d status=%d err=%v body=%s", i, result.status, result.err, result.body)
		}
		if result.replayed != "true" {
			nonReplay++
		}
		var parsed struct {
			ID string `json:"id"`
		}
		testutil.RequireNoError(t, json.Unmarshal(result.body, &parsed), "decode role")
		ids[parsed.ID] = true
	}
	if len(ids) != 1 || nonReplay != 1 {
		t.Fatalf("cross-handler idempotency executed more than once: ids=%v nonReplay=%d", ids, nonReplay)
	}
	resp, body = do(http.MethodGet, "/api/v1/roles", nil, false, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list roles status=%d body=%s", resp.StatusCode, body)
	}
	var list struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	testutil.RequireNoError(t, json.Unmarshal(body, &list), "decode roles")
	count := 0
	for _, role := range list.Items {
		if role.Name == "cross-handler-concurrent-role" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("cross-handler concurrent role count=%d want 1", count)
	}
}

func TestIdempotencyScopeBindingRegression(t *testing.T) {
	e := newAPIEnv(t, nil)
	owner, _ := e.loggedInOwner()
	createRole := func(client *http.Client, name, key string) string {
		t.Helper()
		opts := []func(*http.Request){withCSRF(e, client)}
		if key != "" {
			opts = append(opts, withHeader("Idempotency-Key", key))
		}
		resp, body := e.request(client, http.MethodPost, "/api/v1/roles", map[string]any{
			"name": name, "permissions": []string{"server:read"},
		}, opts...)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create role %s status=%d body=%s", name, resp.StatusCode, body)
		}
		var parsed struct {
			ID string `json:"id"`
		}
		testutil.RequireNoError(t, json.Unmarshal(body, &parsed), "decode role")
		return parsed.ID
	}
	del := func(client *http.Client, roleID, key, query string) (*http.Response, []byte) {
		t.Helper()
		return e.request(client, http.MethodDelete, "/api/v1/roles/"+roleID+query, nil,
			withCSRF(e, client), withHeader("Idempotency-Key", key))
	}
	roleExists := func(client *http.Client, roleID string) bool {
		t.Helper()
		resp, _ := e.request(client, http.MethodGet, "/api/v1/roles/"+roleID, nil)
		return resp.StatusCode == http.StatusOK
	}

	// Original failure reproduction: same key, two concrete role IDs.
	r1 := createRole(owner, "scope-role-one", "")
	r2 := createRole(owner, "scope-role-two", "")
	resp, _ := del(owner, r1, "scope-shared-key", "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete role1 status=%d", resp.StatusCode)
	}
	resp, body := del(owner, r2, "scope-shared-key", "")
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("delete role2 same key unexpectedly replayed: status=%d hdr=%q body=%s", resp.StatusCode, resp.Header.Get("Idempotent-Replayed"), body)
	}
	if roleExists(owner, r1) || roleExists(owner, r2) {
		t.Fatal("role1/role2 not both deleted after same idempotency key on distinct resources")
	}
	// Same operation repeated with the same key replays the stored response.
	resp, _ = del(owner, r1, "scope-shared-key", "")
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("same operation did not replay: status=%d hdr=%q", resp.StatusCode, resp.Header.Get("Idempotent-Replayed"))
	}

	// Different HTTP methods are distinct idempotency scopes.
	methodRole := createRole(owner, "scope-method-role", "")
	resp, _ = del(owner, methodRole, "scope-method-key", "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("method delete status=%d", resp.StatusCode)
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{
		"name": "scope-method-created", "permissions": []string{"server:read"},
	}, withCSRF(e, owner), withHeader("Idempotency-Key", "scope-method-key"))
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("different method replayed: status=%d hdr=%q body=%s", resp.StatusCode, resp.Header.Get("Idempotent-Replayed"), body)
	}

	// Different concrete query parameters are distinct operation scopes.
	queryRole := createRole(owner, "scope-query-role", "")
	resp, _ = del(owner, queryRole, "scope-query-key", "?reason=first")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("query delete first status=%d", resp.StatusCode)
	}
	resp, body = del(owner, queryRole, "scope-query-key", "?reason=second")
	if resp.StatusCode != http.StatusNotFound || resp.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("different query replayed: status=%d hdr=%q body=%s", resp.StatusCode, resp.Header.Get("Idempotent-Replayed"), body)
	}

	// If-Match is part of the fingerprint: same path/body with a different
	// conditional header conflicts rather than replaying.
	resp, body = e.request(owner, http.MethodGet, "/api/v1/auth/me", nil)
	var me struct {
		Administrator struct {
			ID      string `json:"id"`
			Version uint64 `json:"version"`
		} `json:"administrator"`
	}
	testutil.RequireNoError(t, json.Unmarshal(body, &me), "decode me")
	ifMatch := fmt.Sprintf(`"%d"`, me.Administrator.Version)
	patchBody := map[string]any{"display_name": "Scope IfMatch One"}
	patchOpts := []func(*http.Request){
		withCSRF(e, owner), withHeader("Idempotency-Key", "scope-ifmatch-key"), withHeader("If-Match", ifMatch),
	}
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/admins/"+me.Administrator.ID, patchBody, patchOpts...)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("if-match patch status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/admins/"+me.Administrator.ID, patchBody,
		withCSRF(e, owner), withHeader("Idempotency-Key", "scope-ifmatch-key"), withHeader("If-Match", `"999"`))
	expectProblem(t, resp, body, http.StatusConflict, "idempotency_conflict")
	resp, body = e.request(owner, http.MethodPatch, "/api/v1/admins/"+me.Administrator.ID, patchBody, patchOpts...)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("same If-Match operation did not replay: status=%d hdr=%q body=%s", resp.StatusCode, resp.Header.Get("Idempotent-Replayed"), body)
	}

	// Different principals are distinct scopes.
	rolesResp, rolesBody := e.request(owner, http.MethodGet, "/api/v1/roles", nil)
	if rolesResp.StatusCode != http.StatusOK {
		t.Fatalf("list roles status=%d body=%s", rolesResp.StatusCode, rolesBody)
	}
	var roles struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	testutil.RequireNoError(t, json.Unmarshal(rolesBody, &roles), "decode roles")
	var ownerRoleID string
	for _, role := range roles.Items {
		if role.Name == "Owner" {
			ownerRoleID = role.ID
		}
	}
	if ownerRoleID == "" {
		t.Fatal("Owner role missing")
	}
	resp, body = e.request(owner, http.MethodPost, "/api/v1/admins", map[string]any{
		"username": "scope-owner2", "role_ids": []string{ownerRoleID},
	}, withCSRF(e, owner))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create second owner status=%d body=%s", resp.StatusCode, body)
	}
	var created struct {
		OneTimePassword string `json:"one_time_password"`
	}
	testutil.RequireNoError(t, json.Unmarshal(body, &created), "decode second owner")
	second := e.newClient()
	resp, body = e.request(second, http.MethodPost, "/api/v1/auth/login", map[string]string{"username": "scope-owner2", "password": created.OneTimePassword})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second owner login status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = e.request(second, http.MethodPost, "/api/v1/auth/password/change", map[string]string{
		"current_password": created.OneTimePassword, "new_password": "scope-owner2-passphrase",
	}, withCSRF(e, second))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second owner password change status=%d body=%s", resp.StatusCode, body)
	}
	principalRole := createRole(owner, "scope-principal-role", "")
	resp, _ = del(owner, principalRole, "scope-principal-key", "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("principal delete status=%d", resp.StatusCode)
	}
	resp, body = del(second, principalRole, "scope-principal-key", "")
	if resp.StatusCode != http.StatusNotFound || resp.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("principal scope replayed: status=%d hdr=%q body=%s", resp.StatusCode, resp.Header.Get("Idempotent-Replayed"), body)
	}

	// Different tenants are distinct scopes even for identical path/body/key.
	createTenantOwnerForAPI(t, e, "scope-tenant-b", "scope-owner-b", "scope-tenant-b-passphrase")
	tenantB := e.newClient()
	resp, body = e.request(tenantB, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"tenant_slug": "scope-tenant-b", "username": "scope-owner-b", "password": "scope-tenant-b-passphrase",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("tenant B login status=%d body=%s", resp.StatusCode, body)
	}
	tenantRoleA := createRole(owner, "scope-tenant-role", "scope-tenant-key")
	tenantRoleB := createRole(tenantB, "scope-tenant-role", "scope-tenant-key")
	if tenantRoleA == tenantRoleB {
		t.Fatal("tenant B create replayed tenant A response")
	}

	// Concurrent identical requests execute once and replay for all waiters.
	const concurrentKey = "scope-concurrent-key"
	concurrentBody := map[string]any{"name": "scope-concurrent-role", "permissions": []string{"server:read"}}
	csrf := e.csrfCookie(owner)
	results := make([]concurrentHTTPResult, 4)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = concurrentRequest(owner, e.ts.URL, csrf, http.MethodPost, "/api/v1/roles", concurrentBody, concurrentKey)
		}(i)
	}
	wg.Wait()
	ids := map[string]bool{}
	nonReplay := 0
	for i, result := range results {
		if result.err != nil || result.status != http.StatusCreated {
			t.Fatalf("concurrent identical request %d status=%d err=%v body=%s", i, result.status, result.err, result.body)
		}
		if result.replayed != "true" {
			nonReplay++
		}
		var parsed struct {
			ID string `json:"id"`
		}
		testutil.RequireNoError(t, json.Unmarshal(result.body, &parsed), "decode concurrent role")
		ids[parsed.ID] = true
	}
	if len(ids) != 1 || nonReplay != 1 {
		t.Fatalf("concurrent identical requests executed more than once: ids=%v nonReplay=%d", ids, nonReplay)
	}
	resp, body = e.request(owner, http.MethodGet, "/api/v1/roles", nil)
	testutil.RequireNoError(t, json.Unmarshal(body, &roles), "decode roles after concurrency")
	count := 0
	for _, role := range roles.Items {
		if role.Name == "scope-concurrent-role" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("concurrent identical creation count=%d want 1", count)
	}

	// Concurrent requests sharing a key but targeting different resources
	// execute independently (scopes differ by concrete path).
	concurrentA := createRole(owner, "scope-concurrent-a", "")
	concurrentB := createRole(owner, "scope-concurrent-b", "")
	resultsA := make(chan concurrentHTTPResult, 1)
	resultsB := make(chan concurrentHTTPResult, 1)
	go func() {
		resultsA <- concurrentRequest(owner, e.ts.URL, csrf, http.MethodDelete, "/api/v1/roles/"+concurrentA, nil, "scope-concurrent-shared")
	}()
	go func() {
		resultsB <- concurrentRequest(owner, e.ts.URL, csrf, http.MethodDelete, "/api/v1/roles/"+concurrentB, nil, "scope-concurrent-shared")
	}()
	ra, rb := <-resultsA, <-resultsB
	if ra.err != nil || rb.err != nil || ra.status != http.StatusNoContent || rb.status != http.StatusNoContent {
		t.Fatalf("concurrent different-resource deletes: a=%d/%v b=%d/%v", ra.status, ra.err, rb.status, rb.err)
	}
	if ra.replayed == "true" || rb.replayed == "true" {
		t.Fatalf("different resources replayed each other: a=%q b=%q", ra.replayed, rb.replayed)
	}
	if roleExists(owner, concurrentA) || roleExists(owner, concurrentB) {
		t.Fatal("concurrent different-resource delete skipped a resource")
	}

	// Failed/incomplete operation releases its reservation: same key can retry.
	retryKey := "scope-retry-key"
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{
		"name": "scope-retry-invalid", "permissions": []string{"not:a:permission"},
	}, withCSRF(e, owner), withHeader("Idempotency-Key", retryKey))
	expectProblem(t, resp, body, http.StatusUnprocessableEntity, "validation_failed")
	resp, body = e.request(owner, http.MethodPost, "/api/v1/roles", map[string]any{
		"name": "scope-retry-valid", "permissions": []string{"server:read"},
	}, withCSRF(e, owner), withHeader("Idempotency-Key", retryKey))
	if resp.StatusCode != http.StatusCreated || resp.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("retry after failure did not execute: status=%d hdr=%q body=%s", resp.StatusCode, resp.Header.Get("Idempotent-Replayed"), body)
	}

}
