package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestM10OpenAPIRequestSchemasAndSecretRedaction(t *testing.T) {
	e := newAPIEnv(t, nil)
	resp, body := e.request(e.newClient(), http.MethodGet, "/api/v1/openapi.json", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("openapi: %d", resp.StatusCode)
	}
	var spec struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
		Paths      map[string]map[string]map[string]any `json:"paths"`
		Components struct {
			Schemas map[string]map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(body, &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Info.Version != "1.0.0-m12" {
		t.Fatalf("openapi version=%q", spec.Info.Version)
	}
	required := []string{
		"CertificateImportRequest", "CertificateGenerateRequest", "CertificateAssignmentRequest",
		"ACMEAccountRequest", "ACMEIssueRequest", "ACMERenewRequest",
		"FirewallRuleRequest", "FirewallConfirmRequest", "FirewallRollbackRequest",
		"PortAllocationRequest", "HoppingProfileRequest",
	}
	for _, name := range required {
		schema, ok := spec.Components.Schemas[name]
		if !ok {
			t.Fatalf("missing OpenAPI schema %s", name)
		}
		if props, _ := schema["properties"].(map[string]any); len(props) == 0 {
			t.Fatalf("schema %s has no properties", name)
		}
	}
	// Every M10 operation requestBody must resolve to a documented component schema.
	m10Paths := []string{
		"/api/v1/certificates/import", "/api/v1/certificates/generate", "/api/v1/certificates/acme/issue",
		"/api/v1/certificates/{id}/renew", "/api/v1/certificates/{id}/assignment/preview",
		"/api/v1/certificates/{id}/assign", "/api/v1/acme-accounts",
		"/api/v1/firewall-rules", "/api/v1/firewall/apply", "/api/v1/firewall/rollback",
		"/api/v1/ports", "/api/v1/hopping-profiles",
		"/api/v1/hopping-profiles/{id}/apply", "/api/v1/hopping-profiles/{id}/disable",
		"/api/v1/hopping-profiles/{id}/rollback",
	}
	for _, path := range m10Paths {
		item, ok := spec.Paths[path]
		if !ok {
			t.Fatalf("missing M10 path %s", path)
		}
		foundBody := false
		for method, op := range item {
			if method == "get" || method == "delete" {
				continue
			}
			reqBody, ok := op["requestBody"].(map[string]any)
			if !ok {
				t.Fatalf("%s %s missing requestBody", strings.ToUpper(method), path)
			}
			foundBody = true
			content, _ := reqBody["content"].(map[string]any)
			appJSON, _ := content["application/json"].(map[string]any)
			schema, _ := appJSON["schema"].(map[string]any)
			ref, _ := schema["$ref"].(string)
			if !strings.HasPrefix(ref, "#/components/schemas/") {
				t.Fatalf("%s %s requestBody schema is not a documented ref: %+v", strings.ToUpper(method), path, schema)
			}
			name := strings.TrimPrefix(ref, "#/components/schemas/")
			if _, ok := spec.Components.Schemas[name]; !ok {
				t.Fatalf("%s %s references missing schema %s", strings.ToUpper(method), path, name)
			}
		}
		if !foundBody {
			t.Fatalf("no mutating operation documented for %s", path)
		}
	}
	// No published schema may carry private-key/ciphertext output fields. The
	// one-time import key input is explicitly writeOnly.
	serialized, _ := json.Marshal(spec.Components.Schemas)
	text := string(serialized)
	for _, forbidden := range []string{"key_ciphertext", "account_key_ciphertext", "private_key_pem", "private_key "} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("OpenAPI schemas expose secret field %q", forbidden)
		}
	}
	importSchema := spec.Components.Schemas["CertificateImportRequest"]
	props, _ := importSchema["properties"].(map[string]any)
	keyPEM, _ := props["key_pem"].(map[string]any)
	if keyPEM["writeOnly"] != true {
		t.Fatalf("CertificateImportRequest.key_pem must be writeOnly: %+v", keyPEM)
	}
}
