package clientconfig

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"net/url"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
	"rsc.io/qr"

	"h2mp.local/h2mp/internal/domain"
)

func baseInput(format string) Input {
	return Input{
		SubscriptionID: "sub-1", Username: "alice", ProfileName: "Default",
		CredentialKind: domain.CredentialUserPass, CredentialSecret: "s3cret-pass",
		Template: Template{},
		Instances: []Instance{
			{ID: "inst-1", Name: "edge-1", ServerHost: "203.0.113.10", Port: 443, SNI: "vpn.example.com", ALPN: []string{"h3"}, Enabled: true},
		},
		Format: format,
	}
}

func TestParseTemplateAllowlistAndNoInsecure(t *testing.T) {
	// M6-compatible template remains valid.
	tmpl, err := ParseTemplate(`{"alpn":["h3"]}`)
	if err != nil || len(tmpl.ALPN) != 1 || tmpl.ALPN[0] != "h3" {
		t.Fatalf("M6 template: %+v err=%v", tmpl, err)
	}
	tmpl, err = ParseTemplate(`{"name":"edge","server":"vpn.example.com","sni":"sni.example.com","alpn":["h3","h2"],"pin_sha256":"AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99"}`)
	if err != nil || tmpl.PinSHA256 == "" || strings.Contains(tmpl.PinSHA256, ":") {
		t.Fatalf("full allowlisted template: %+v err=%v", tmpl, err)
	}
	for _, raw := range []string{
		`{"insecure":true}`,
		`{"skip-cert-verify":true}`,
		`{"password":"leak"}`,
		`{"token":"leak"}`,
		`{"unknown":"x"}`,
		`{"server":"bad host"}`,
		`{"server":"evil\r\nHost: x"}`,
		`{"pin_sha256":"nothex"}`,
		`{"alpn":["h3",""]}`,
		`[]`,
		`not-json`,
	} {
		if _, err := ParseTemplate(raw); err == nil {
			t.Fatalf("template %q should be rejected", raw)
		}
	}
}

func TestRenderURIFormat(t *testing.T) {
	body, contentType, err := Render(baseInput(domain.SubscriptionFormatURI))
	if err != nil {
		t.Fatalf("render uri: %v", err)
	}
	if contentType != "text/plain; charset=utf-8" {
		t.Fatalf("content type=%q", contentType)
	}
	line := strings.TrimSpace(string(body))
	if strings.Count(string(body), "\n") != 1 {
		t.Fatalf("expected single URI line: %q", string(body))
	}
	u, err := url.Parse(line)
	if err != nil || u.Scheme != "hysteria2" || u.Hostname() != "203.0.113.10" || u.Port() != "443" {
		t.Fatalf("uri parse=%v err=%v", u, err)
	}
	if u.User.Username() != "alice" {
		t.Fatalf("uri user=%q", u.User.Username())
	}
	if pass, _ := u.User.Password(); pass != "s3cret-pass" {
		t.Fatalf("uri password=%q", pass)
	}
	if u.Query().Get("sni") != "vpn.example.com" {
		t.Fatalf("uri sni=%q", u.Query().Get("sni"))
	}
	for _, forbidden := range []string{"insecure", "skip-cert-verify"} {
		if strings.Contains(strings.ToLower(line), forbidden) {
			t.Fatalf("uri must not contain %q: %s", forbidden, line)
		}
	}
	// proxy_password uses the secret as the URI userinfo username.
	in := baseInput(domain.SubscriptionFormatURI)
	in.CredentialKind = domain.CredentialProxyPassword
	in.CredentialSecret = "proxy-secret"
	body, _, err = Render(in)
	if err != nil {
		t.Fatalf("render proxy_password uri: %v", err)
	}
	u, err = url.Parse(strings.TrimSpace(string(body)))
	if err != nil || u.User.Username() != "proxy-secret" {
		t.Fatalf("proxy_password userinfo=%v err=%v", u, err)
	}
	if _, hasPass := u.User.Password(); hasPass {
		t.Fatalf("proxy_password must not emit user:pass form")
	}
	// Template pin and server override.
	in = baseInput(domain.SubscriptionFormatURI)
	in.Template = Template{Server: "edge.example.com", PinSHA256: strings.Repeat("ab", 32)}
	body, _, err = Render(in)
	if err != nil {
		t.Fatalf("render pinned uri: %v", err)
	}
	u, err = url.Parse(strings.TrimSpace(string(body)))
	if err != nil || u.Hostname() != "edge.example.com" || u.Query().Get("pinSHA256") != strings.Repeat("ab", 32) {
		t.Fatalf("pinned uri=%v err=%v", u, err)
	}
}

func TestRenderObfsSalamanderAllFormats(t *testing.T) {
	in := baseInput(domain.SubscriptionFormatURI)
	in.Instances[0].ObfsType = "salamander"
	in.Instances[0].ObfsPassword = "obfs-secret-2026"
	body, _, err := Render(in)
	if err != nil {
		t.Fatalf("render obfs uri: %v", err)
	}
	u, err := url.Parse(strings.TrimSpace(string(body)))
	if err != nil || u.Query().Get("obfs") != "salamander" || u.Query().Get("obfs-password") != "obfs-secret-2026" {
		t.Fatalf("obfs uri=%q err=%v", string(body), err)
	}

	clash, _, err := Render(baseInputWithObfs(domain.SubscriptionFormatClash))
	if err != nil {
		t.Fatalf("render obfs clash: %v", err)
	}
	var clashDoc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(clash, &clashDoc); err != nil {
		t.Fatalf("clash obfs yaml: %v\n%s", err, clash)
	}
	if len(clashDoc.Proxies) != 1 || clashDoc.Proxies[0]["obfs"] != "salamander" || clashDoc.Proxies[0]["obfs-password"] != "obfs-secret-2026" {
		t.Fatalf("clash obfs proxy=%+v", clashDoc.Proxies)
	}

	sb, _, err := Render(baseInputWithObfs(domain.SubscriptionFormatSingBox))
	if err != nil {
		t.Fatalf("render obfs singbox: %v", err)
	}
	var sbDoc struct {
		Outbounds []struct {
			Obfs struct {
				Type     string `json:"type"`
				Password string `json:"password"`
			} `json:"obfs"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(sb, &sbDoc); err != nil || len(sbDoc.Outbounds) != 1 ||
		sbDoc.Outbounds[0].Obfs.Type != "salamander" || sbDoc.Outbounds[0].Obfs.Password != "obfs-secret-2026" {
		t.Fatalf("singbox obfs=%s err=%v", sb, err)
	}

	js, _, err := Render(baseInputWithObfs(domain.SubscriptionFormatJSON))
	if err != nil {
		t.Fatalf("render obfs json: %v", err)
	}
	if !strings.Contains(string(js), `"obfs"`) || !strings.Contains(string(js), `"salamander"`) || !strings.Contains(string(js), `obfs-password=obfs-secret-2026`) {
		t.Fatalf("json obfs missing: %s", js)
	}
}

func baseInputWithObfs(format string) Input {
	in := baseInput(format)
	in.Instances[0].ObfsType = "salamander"
	in.Instances[0].ObfsPassword = "obfs-secret-2026"
	return in
}

func TestRenderClashSingBoxJSONNoInsecure(t *testing.T) {
	clash, contentType, err := Render(baseInput(domain.SubscriptionFormatClash))
	if err != nil {
		t.Fatalf("render clash: %v", err)
	}
	if contentType != "text/yaml; charset=utf-8" {
		t.Fatalf("clash content type=%q", contentType)
	}
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal(clash, &doc); err != nil {
		t.Fatalf("clash fixture YAML parse: %v\n%s", err, clash)
	}
	if len(doc.Proxies) != 1 || doc.Proxies[0]["type"] != "hysteria2" || doc.Proxies[0]["server"] != "203.0.113.10" {
		t.Fatalf("clash proxies=%+v", doc.Proxies)
	}
	if doc.Proxies[0]["skip-cert-verify"] != false {
		t.Fatalf("clash skip-cert-verify=%v want false", doc.Proxies[0]["skip-cert-verify"])
	}
	if doc.Proxies[0]["password"] != "alice:s3cret-pass" {
		t.Fatalf("clash password=%v", doc.Proxies[0]["password"])
	}
	if _, exists := doc.Proxies[0]["insecure"]; exists {
		t.Fatalf("clash must not contain insecure key")
	}

	singbox, contentType, err := Render(baseInput(domain.SubscriptionFormatSingBox))
	if err != nil {
		t.Fatalf("render singbox: %v", err)
	}
	if contentType != "application/json; charset=utf-8" {
		t.Fatalf("singbox content type=%q", contentType)
	}
	var sb struct {
		Outbounds []struct {
			Type       string `json:"type"`
			Tag        string `json:"tag"`
			Server     string `json:"server"`
			ServerPort int    `json:"server_port"`
			Password   string `json:"password"`
			TLS        struct {
				Enabled    bool     `json:"enabled"`
				ServerName string   `json:"server_name"`
				Insecure   bool     `json:"insecure"`
				ALPN       []string `json:"alpn"`
			} `json:"tls"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(singbox, &sb); err != nil {
		t.Fatalf("singbox fixture JSON parse: %v\n%s", err, singbox)
	}
	if len(sb.Outbounds) != 1 || sb.Outbounds[0].Type != "hysteria2" || sb.Outbounds[0].ServerPort != 443 {
		t.Fatalf("singbox outbounds=%+v", sb.Outbounds)
	}
	if !sb.Outbounds[0].TLS.Enabled || sb.Outbounds[0].TLS.Insecure || sb.Outbounds[0].TLS.ServerName != "vpn.example.com" {
		t.Fatalf("singbox tls=%+v", sb.Outbounds[0].TLS)
	}

	jsonBody, contentType, err := Render(baseInput(domain.SubscriptionFormatJSON))
	if err != nil {
		t.Fatalf("render json: %v", err)
	}
	if contentType != "application/json; charset=utf-8" {
		t.Fatalf("json content type=%q", contentType)
	}
	var js struct {
		Version int `json:"version"`
		Servers []struct {
			Type string         `json:"type"`
			URI  string         `json:"uri"`
			TLS  map[string]any `json:"tls"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(jsonBody, &js); err != nil || js.Version != 1 || len(js.Servers) != 1 {
		t.Fatalf("json fixture=%+v err=%v", js, err)
	}
	if js.Servers[0].TLS["insecure"] != false || js.Servers[0].Type != "hysteria2" {
		t.Fatalf("json tls/type=%+v", js.Servers[0])
	}
	uriLine, _, err := Render(baseInput(domain.SubscriptionFormatURI))
	if err != nil {
		t.Fatal(err)
	}
	if js.Servers[0].URI != strings.TrimSpace(string(uriLine)) {
		t.Fatalf("json uri=%q want %q", js.Servers[0].URI, strings.TrimSpace(string(uriLine)))
	}
	for name, body := range map[string][]byte{"clash": clash, "singbox": singbox, "json": jsonBody} {
		lower := strings.ToLower(string(body))
		for _, forbidden := range []string{`"insecure": true`, `"insecure":true`, `insecure: true`, `insecure: 1`, `skip-cert-verify: true`} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("%s emitted forbidden insecure setting %q:\n%s", name, forbidden, body)
			}
		}
	}
}

func TestRenderRejectsMissingInputs(t *testing.T) {
	in := baseInput(domain.SubscriptionFormatURI)
	in.Instances = nil
	if _, _, err := Render(in); err == nil {
		t.Fatal("render without linked instances must fail")
	}
	in = baseInput(domain.SubscriptionFormatURI)
	in.CredentialSecret = ""
	if _, _, err := Render(in); err == nil {
		t.Fatal("render without recoverable credential must fail")
	}
	in = baseInput("unknown")
	if _, _, err := Render(in); err == nil {
		t.Fatal("render unknown format must fail")
	}
	// YAML/JSON injection safety: names with newlines are rejected.
	in = baseInput(domain.SubscriptionFormatClash)
	in.Instances[0].Name = "edge\n  malicious: true"
	if _, _, err := Render(in); err == nil {
		t.Fatal("render with newline in instance name must fail")
	}
}

func TestQRPNGAndSVG(t *testing.T) {
	payload := "hysteria2://alice:s3cret@203.0.113.10:443/?sni=vpn.example.com"
	data, err := QRPNG(payload, 256)
	if err != nil {
		t.Fatalf("qr png: %v", err)
	}
	if !bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		t.Fatal("QR PNG signature missing")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode QR PNG: %v", err)
	}
	bounds := img.Bounds()
	if bounds.Dx() != bounds.Dy() || bounds.Dx() < 64 {
		t.Fatalf("QR PNG bounds=%v", bounds)
	}
	code, err := qr.Encode(payload, qr.M)
	if err != nil {
		t.Fatalf("encode reference QR: %v", err)
	}
	moduleSize := bounds.Dx() / (code.Size + 8)
	if moduleSize < 1 {
		t.Fatalf("QR module size=%d", moduleSize)
	}
	// Structural verification: sample module centers and compare the rendered
	// QR matrix with the reference encoder matrix (quiet zone = 4 modules).
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			px := (x+4)*moduleSize + moduleSize/2
			py := (y+4)*moduleSize + moduleSize/2
			r, _, _, _ := img.At(px, py).RGBA()
			black := r < 0x8000
			if black != code.Black(x, y) {
				t.Fatalf("QR module (%d,%d) mismatch: rendered=%v want=%v", x, y, black, code.Black(x, y))
			}
		}
	}
	// Quiet zone must be white.
	r, _, _, _ := img.At(0, 0).RGBA()
	if r < 0x8000 {
		t.Fatal("QR quiet zone not white")
	}
	svg, err := QRSVG(payload, 256)
	if err != nil {
		t.Fatalf("qr svg: %v", err)
	}
	text := string(svg)
	if !strings.HasPrefix(text, "<svg ") || !strings.Contains(text, `xmlns="http://www.w3.org/2000/svg"`) || !strings.Contains(text, "<path fill=\"#000000\"") {
		t.Fatalf("invalid QR SVG: %s", text[:minInt(len(text), 160)])
	}
	if strings.Contains(strings.ToLower(text), "<script") {
		t.Fatal("QR SVG must not contain script")
	}
	if _, err := QRPNG("", 256); err == nil {
		t.Fatal("empty QR payload must fail")
	}
	if _, err := QRPNG(strings.Repeat("a", 5000), 256); err == nil {
		t.Fatal("oversized QR payload must fail")
	}
	if _, err := QRSVG("", 256); err == nil {
		t.Fatal("empty QR SVG payload must fail")
	}
	_ = image.Rect
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
