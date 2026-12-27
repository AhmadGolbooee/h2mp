// Package clientconfig renders Hysteria 2 client configurations from validated
// access-profile templates and instance metadata. It never emits insecure TLS
// options by default and performs no external network/QR service calls.
package clientconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"rsc.io/qr"

	"h2mp.local/h2mp/internal/domain"
)

// Instance is the non-secret instance projection used by the renderer.
type Instance struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	ServerHost string   `json:"server_host"`
	Port       int      `json:"port"`
	SNI        string   `json:"sni,omitempty"`
	ALPN       []string `json:"alpn,omitempty"`
	Enabled    bool     `json:"enabled"`
	// Active certificate metadata used to manage pinSHA256 automatically:
	// trusted certificates need no pin, self-signed certificates use the
	// current active fingerprint so pins never go stale after re-apply/renewal.
	CertificateFingerprint string `json:"certificate_fingerprint,omitempty"`
	CertificateTrusted     bool   `json:"certificate_trusted,omitempty"`
	// Optional Hysteria 2 Salamander/Gecko obfuscation shared with clients.
	ObfsType          string `json:"obfs_type,omitempty"`
	ObfsPassword      string `json:"obfs_password,omitempty"`
	ObfsMinPacketSize int    `json:"obfs_min_packet_size,omitempty"`
	ObfsMaxPacketSize int    `json:"obfs_max_packet_size,omitempty"`
	// IgnoreClientBandwidth mirrors the server setting: when true, client
	// bandwidth hints are ignored and Brutal variants are omitted.
	IgnoreClientBandwidth bool `json:"ignore_client_bandwidth,omitempty"`
	// ServerBandwidthUpMbps/ServerBandwidthDownMbps mirror the Interface's
	// Brutal limits. Directional semantics: server upload = client download;
	// server download = client upload. When both are set, the subscription
	// derives explicit client Brutal hints automatically (reversed) so the
	// Interface configuration stays authoritative.
	ServerBandwidthUpMbps   int `json:"server_bandwidth_up_mbps,omitempty"`
	ServerBandwidthDownMbps int `json:"server_bandwidth_down_mbps,omitempty"`
	// RequiresClientCert mirrors server tls.clientCA (mTLS). Subscriptions do
	// not carry client certificates/keys, so rendering fails closed.
	RequiresClientCert bool `json:"requires_client_cert,omitempty"`
	// Base64 SHA-256 of the server certificate's DER SubjectPublicKeyInfo,
	// used by sing-box native configs for certificate pinning.
	CertificatePublicKeySHA256 string `json:"certificate_public_key_sha256,omitempty"`
	// Base64 ECHConfigList derived from the server's matching ECH key. When
	// set, native client configs emit ECH; when empty, ECH is not emitted.
	ECHConfigList string `json:"ech_config_list,omitempty"`
	// Optional active Hysteria 2 UDP port-hopping profile. The server Core
	// listens on Port; the helper redirects every port in HopPortSet (except
	// the base listen port, which Core serves directly) to Port.
	// HopPortSet is canonical (individual ports/ranges, comma-separated).
	// HopPortStart/HopPortEnd are legacy range inputs still accepted by tests
	// and older callers; HopPortSet takes precedence when both are present.
	HopPortSet         string `json:"hop_port_set,omitempty"`
	HopPortStart       int    `json:"hop_port_start,omitempty"`
	HopPortEnd         int    `json:"hop_port_end,omitempty"`
	HopIntervalSeconds int    `json:"hop_interval_seconds,omitempty"`
	HopMinInterval     int    `json:"hop_min_interval_seconds,omitempty"`
	HopMaxInterval     int    `json:"hop_max_interval_seconds,omitempty"`
}

// Template is the allowlisted non-secret client template from AccessProfile.
// Bandwidth hints are explicit admin-provided Mbps values used only for the
// optional Brutal variant; they are never guessed.
type Template struct {
	Name              string   `json:"name,omitempty"`
	Server            string   `json:"server,omitempty"`
	SNI               string   `json:"sni,omitempty"`
	ALPN              []string `json:"alpn,omitempty"`
	PinSHA256         string   `json:"pin_sha256,omitempty"`
	BandwidthUpMbps   int      `json:"bandwidth_up_mbps,omitempty"`
	BandwidthDownMbps int      `json:"bandwidth_down_mbps,omitempty"`
}

// ParseTemplate validates the allowlisted profile client_template JSON.
// Unknown keys, insecure flags and secret-like keys are rejected.
func ParseTemplate(raw string) (Template, error) {
	var tmpl Template
	if strings.TrimSpace(raw) == "" {
		return tmpl, nil
	}
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || parsed == nil {
		return tmpl, errors.New("client_template must be a JSON object")
	}
	allowed := map[string]bool{
		"name": true, "server": true, "sni": true, "alpn": true, "pin_sha256": true,
		"bandwidth_up_mbps": true, "bandwidth_down_mbps": true,
	}
	for key := range parsed {
		lower := strings.ToLower(strings.TrimSpace(key))
		if !allowed[key] {
			return tmpl, fmt.Errorf("client_template key %q is not supported", key)
		}
		if strings.Contains(lower, "insecure") || strings.Contains(lower, "skip") || strings.Contains(lower, "password") || strings.Contains(lower, "secret") || strings.Contains(lower, "token") {
			return tmpl, errors.New("client_template contains a forbidden key")
		}
	}
	decode := func(key string, dst any) error {
		rawValue, ok := parsed[key]
		if !ok {
			return nil
		}
		if err := json.Unmarshal(rawValue, dst); err != nil {
			return fmt.Errorf("client_template.%s is invalid", key)
		}
		return nil
	}
	if err := decode("name", &tmpl.Name); err != nil {
		return tmpl, err
	}
	if err := decode("server", &tmpl.Server); err != nil {
		return tmpl, err
	}
	if err := decode("sni", &tmpl.SNI); err != nil {
		return tmpl, err
	}
	if err := decode("alpn", &tmpl.ALPN); err != nil {
		return tmpl, err
	}
	if err := decode("pin_sha256", &tmpl.PinSHA256); err != nil {
		return tmpl, err
	}
	if err := decode("bandwidth_up_mbps", &tmpl.BandwidthUpMbps); err != nil {
		return tmpl, err
	}
	if err := decode("bandwidth_down_mbps", &tmpl.BandwidthDownMbps); err != nil {
		return tmpl, err
	}
	if tmpl.BandwidthUpMbps < 0 || tmpl.BandwidthDownMbps < 0 || tmpl.BandwidthUpMbps > 100000 || tmpl.BandwidthDownMbps > 100000 {
		return tmpl, errors.New("client_template bandwidth hints must be between 1 and 100000 Mbps")
	}
	if (tmpl.BandwidthUpMbps == 0) != (tmpl.BandwidthDownMbps == 0) {
		return tmpl, errors.New("client_template bandwidth_up_mbps and bandwidth_down_mbps must both be set")
	}
	if len(tmpl.Name) > 128 || len(tmpl.Server) > 253 || len(tmpl.SNI) > 253 {
		return tmpl, errors.New("client_template values exceed bounds")
	}
	for _, value := range []string{tmpl.Name, tmpl.Server, tmpl.SNI} {
		if strings.ContainsAny(value, "\x00\r\n") {
			return tmpl, errors.New("client_template contains control characters")
		}
	}
	if tmpl.Server != "" {
		if err := validateHost(tmpl.Server); err != nil {
			return tmpl, err
		}
	}
	if tmpl.SNI != "" {
		if err := validateHost(tmpl.SNI); err != nil {
			return tmpl, err
		}
	}
	if len(tmpl.ALPN) > 8 {
		return tmpl, errors.New("client_template.alpn has too many entries")
	}
	for _, v := range tmpl.ALPN {
		if v == "" || len(v) > 32 || strings.ContainsAny(v, "\x00\r\n") {
			return tmpl, errors.New("client_template.alpn contains an invalid entry")
		}
	}
	if tmpl.PinSHA256 != "" {
		normalized, err := NormalizePin(tmpl.PinSHA256)
		if err != nil {
			return tmpl, err
		}
		tmpl.PinSHA256 = normalized
	}
	return tmpl, nil
}

func validateHost(host string) error {
	if host == "" || strings.ContainsAny(host, " \t/:?#[]@\x00\r\n") {
		// IPv6 literals with colons/brackets are handled separately.
		if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
			return nil
		}
		return errors.New("invalid client template host")
	}
	return nil
}

// NormalizePin validates and normalizes a SHA-256 certificate pin (colon
// separators allowed, lowercase hex without separators).
func NormalizePin(value string) (string, error) {
	clean := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(value), ":", ""))
	if len(clean) != 64 {
		return "", errors.New("pin_sha256 must be a 64-character SHA-256 hex digest")
	}
	for _, ch := range clean {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return "", errors.New("pin_sha256 must be hexadecimal")
		}
	}
	return clean, nil
}

// Input contains the validated subscription render inputs. CredentialSecret
// is the decrypted proxy credential and must never be logged.
type Input struct {
	SubscriptionID   string
	Username         string
	ProfileName      string
	CredentialKind   domain.UserCredentialKind
	CredentialSecret string
	Template         Template
	Instances        []Instance
	Format           string
}

type renderedServer struct {
	ID       string
	Name     string
	Host     string
	Port     int
	SNI      string
	ALPN     []string
	Pin      string
	Auth     string
	User     string
	Secret   string
	AuthKind domain.UserCredentialKind

	ObfsType          string
	ObfsPassword      string
	ObfsMinPacketSize int
	ObfsMaxPacketSize int

	IgnoreClientBandwidth bool
	BandwidthUpMbps       int
	BandwidthDownMbps     int
	BandwidthSource       string
	CertFingerprint       string
	CertPublicKeySHA256   string
	ECHConfigList         string
	RequiresClientCert    bool

	HopSet   string
	HopFixed int
	HopMin   int
	HopMax   int
}

func (s renderedServer) hasHop() bool {
	return s.HopSet != ""
}

func (s renderedServer) portString() string {
	if !s.hasHop() {
		return strconv.Itoa(s.Port)
	}
	return s.HopSet
}

func (in Input) servers() ([]renderedServer, error) {
	return in.buildServers(true)
}

func (in Input) diagnosticServers() ([]renderedServer, error) {
	return in.buildServers(false)
}

func (in Input) buildServers(requireCredential bool) ([]renderedServer, error) {
	if len(in.Instances) == 0 {
		return nil, errors.New("subscription has no linked instances")
	}
	if requireCredential && in.CredentialSecret == "" {
		return nil, errors.New("subscription has no recoverable proxy credential")
	}
	instances := append([]Instance(nil), in.Instances...)
	sort.SliceStable(instances, func(i, j int) bool {
		if instances[i].Name != instances[j].Name {
			return instances[i].Name < instances[j].Name
		}
		return instances[i].ID < instances[j].ID
	})
	out := make([]renderedServer, 0, len(instances))
	for _, inst := range instances {
		if !inst.Enabled {
			continue
		}
		host := inst.ServerHost
		if in.Template.Server != "" {
			host = in.Template.Server
		}
		if host == "" {
			return nil, fmt.Errorf("instance %s has no client server address", inst.Name)
		}
		host = strings.TrimSpace(host)
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
			host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
		}
		if err := validateHost(host); err != nil {
			return nil, err
		}
		if inst.Port < 1 || inst.Port > 65535 {
			return nil, fmt.Errorf("instance %s has an invalid port", inst.Name)
		}
		hopSet := strings.TrimSpace(inst.HopPortSet)
		if hopSet == "" && (inst.HopPortStart != 0 || inst.HopPortEnd != 0) {
			if inst.HopPortStart < 1 || inst.HopPortEnd > 65535 || inst.HopPortStart > inst.HopPortEnd {
				return nil, fmt.Errorf("instance %s has an invalid hopping port range", inst.Name)
			}
			hopSet = domain.PortSetFromRange(inst.HopPortStart, inst.HopPortEnd)
		}
		if hopSet != "" {
			intervals, parseErr := domain.ParsePortSet(hopSet)
			if parseErr != nil {
				return nil, fmt.Errorf("instance %s has an invalid hopping port set", inst.Name)
			}
			hopSet = domain.FormatPortSet(intervals)
			if inst.HopMinInterval > 0 || inst.HopMaxInterval > 0 {
				if inst.HopMinInterval < 5 || inst.HopMaxInterval < inst.HopMinInterval || inst.HopMaxInterval > 86400 {
					return nil, fmt.Errorf("instance %s has an invalid hopping interval", inst.Name)
				}
			} else if inst.HopIntervalSeconds != 0 && (inst.HopIntervalSeconds < 5 || inst.HopIntervalSeconds > 86400) {
				return nil, fmt.Errorf("instance %s has an invalid hopping interval", inst.Name)
			}
		} else if inst.HopIntervalSeconds != 0 || inst.HopMinInterval != 0 || inst.HopMaxInterval != 0 {
			return nil, fmt.Errorf("instance %s has hopping interval without a port set", inst.Name)
		}
		name := in.Template.Name
		switch {
		case name == "":
			if in.ProfileName != "" {
				name = in.ProfileName + "-" + inst.Name
			} else {
				name = inst.Name
			}
		case len(instances) > 1:
			name = name + "-" + inst.Name
		}
		if len(name) > 128 || strings.ContainsAny(name, "\x00\r\n") {
			return nil, errors.New("rendered server name invalid")
		}
		sni := in.Template.SNI
		if sni == "" {
			sni = inst.SNI
		}
		if sni == "" {
			sni = host
		}
		if err := validateHost(sni); err != nil {
			return nil, err
		}
		alpn := in.Template.ALPN
		if len(alpn) == 0 {
			alpn = inst.ALPN
		}
		if len(alpn) == 0 {
			alpn = []string{"h3"}
		}
		auth := in.CredentialSecret
		user := ""
		secret := in.CredentialSecret
		if !requireCredential && auth == "" {
			auth = "[REDACTED]"
			secret = "[REDACTED]"
		}
		if in.CredentialKind == domain.CredentialUserPass {
			user = in.Username
			auth = user + ":" + secret
		}
		pin := in.Template.PinSHA256
		if inst.CertificateTrusted {
			pin = ""
		} else if inst.CertificateFingerprint != "" {
			pin = inst.CertificateFingerprint
		}
		obfsType := strings.ToLower(strings.TrimSpace(inst.ObfsType))
		obfsMin, obfsMax := 0, 0
		switch obfsType {
		case "":
		case "salamander":
			if inst.ObfsPassword == "" {
				return nil, fmt.Errorf("instance %s has obfs without a password", inst.Name)
			}
		case "gecko":
			if inst.ObfsPassword == "" {
				return nil, fmt.Errorf("instance %s has obfs without a password", inst.Name)
			}
			obfsMin, obfsMax = inst.ObfsMinPacketSize, inst.ObfsMaxPacketSize
			if obfsMin == 0 {
				obfsMin = 512
			}
			if obfsMax == 0 {
				obfsMax = 1200
			}
			if obfsMin < 1 || obfsMax < obfsMin || obfsMax > 2048 {
				return nil, fmt.Errorf("instance %s has invalid gecko packet sizes", inst.Name)
			}
		default:
			return nil, fmt.Errorf("instance %s has an unsupported obfs type", inst.Name)
		}
		echList := strings.TrimSpace(inst.ECHConfigList)
		if echList != "" {
			if err := validateECHConfigListBase64(echList); err != nil {
				return nil, fmt.Errorf("instance %s has an invalid ECH config list", inst.Name)
			}
		}
		// Client bandwidth hints: the Interface's server bandwidth is
		// authoritative when both directions are configured (server upload ->
		// client download, server download -> client upload). Otherwise fall
		// back to explicit profile template hints; rates are never guessed.
		clientUp, clientDown := in.Template.BandwidthUpMbps, in.Template.BandwidthDownMbps
		bandwidthSource := ""
		if clientUp > 0 && clientDown > 0 {
			bandwidthSource = "access_profile_template"
		}
		if inst.ServerBandwidthUpMbps > 0 && inst.ServerBandwidthDownMbps > 0 {
			clientUp = inst.ServerBandwidthDownMbps
			clientDown = inst.ServerBandwidthUpMbps
			bandwidthSource = "server_config"
		}
		out = append(out, renderedServer{
			ID: inst.ID, Name: name, Host: host, Port: inst.Port, SNI: sni, ALPN: append([]string(nil), alpn...),
			Pin: pin, Auth: auth, User: user, Secret: secret, AuthKind: in.CredentialKind,
			ObfsType: obfsType, ObfsPassword: inst.ObfsPassword, ObfsMinPacketSize: obfsMin, ObfsMaxPacketSize: obfsMax,
			IgnoreClientBandwidth: inst.IgnoreClientBandwidth,
			BandwidthUpMbps:       clientUp, BandwidthDownMbps: clientDown, BandwidthSource: bandwidthSource,
			CertFingerprint: inst.CertificateFingerprint, CertPublicKeySHA256: inst.CertificatePublicKeySHA256,
			ECHConfigList: echList, RequiresClientCert: inst.RequiresClientCert,
			HopSet: hopSet, HopFixed: inst.HopIntervalSeconds,
			HopMin: inst.HopMinInterval, HopMax: inst.HopMaxInterval,
		})
	}
	if len(out) == 0 {
		return nil, errors.New("subscription has no enabled linked instances")
	}
	return out, nil
}

func uriForServer(s renderedServer) string {
	q := url.Values{}
	if s.SNI != "" {
		q.Set("sni", s.SNI)
	}
	if s.Pin != "" {
		q.Set("pinSHA256", s.Pin)
	}
	if s.ObfsType != "" {
		q.Set("obfs", s.ObfsType)
		if s.ObfsPassword != "" {
			q.Set("obfs-password", s.ObfsPassword)
		}
	}
	var user *url.Userinfo
	if s.AuthKind == domain.CredentialUserPass {
		user = url.UserPassword(s.User, s.Secret)
	} else {
		user = url.User(s.Auth)
	}
	host := strings.Trim(s.Host, "[]")
	u := url.URL{Scheme: "hysteria2", User: user, Host: net.JoinHostPort(host, s.portString()), Path: "/", RawQuery: q.Encode()}
	return u.String()
}

// Render returns the formatted client configuration bytes and content type.
func Render(in Input) ([]byte, string, error) {
	servers, err := in.servers()
	if err != nil {
		return nil, "", err
	}
	for _, s := range servers {
		if s.RequiresClientCert {
			return nil, "", fmt.Errorf("instance %s requires mTLS client certificates that subscriptions cannot deliver", s.Name)
		}
	}
	format, fragment := domain.NormalizeSubscriptionFormat(in.Format)
	switch format {
	case domain.SubscriptionFormatURI:
		lines := make([]string, 0, len(servers))
		for _, s := range servers {
			lines = append(lines, uriForServer(s))
		}
		return []byte(strings.Join(lines, "\n") + "\n"), "text/plain; charset=utf-8", nil
	case domain.SubscriptionFormatClash:
		return renderClash(servers), "text/yaml; charset=utf-8", nil
	case domain.SubscriptionFormatSingBox:
		data, err := renderSingBox(servers)
		return data, "application/json; charset=utf-8", err
	case domain.SubscriptionFormatJSON:
		data, err := renderJSON(in, servers)
		return data, "application/json; charset=utf-8", err
	case domain.SubscriptionFormatXray:
		data, err := renderXray(servers, fragment)
		return data, "application/json; charset=utf-8", err
	case domain.SubscriptionFormatSingBoxFull:
		data, err := renderSingBoxFull(servers, fragment)
		return data, "application/json; charset=utf-8", err
	case domain.SubscriptionFormatMihomo:
		data, err := renderMihomo(servers)
		return data, "text/yaml; charset=utf-8", err
	default:
		return nil, "", errors.New("unsupported subscription format")
	}
}

func yamlString(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func renderClash(servers []renderedServer) []byte {
	var b strings.Builder
	b.WriteString("proxies:\n")
	for _, s := range servers {
		b.WriteString("  - name: " + yamlString(s.Name) + "\n")
		b.WriteString("    type: hysteria2\n")
		b.WriteString("    server: " + yamlString(s.Host) + "\n")
		b.WriteString("    port: " + strconv.Itoa(s.Port) + "\n")
		if s.hasHop() {
			b.WriteString("    ports: " + yamlString(s.portString()) + "\n")
			if s.HopMin > 0 || s.HopMax > 0 {
				b.WriteString("    hop-interval: " + yamlString(fmt.Sprintf("%d-%d", s.HopMin, s.HopMax)) + "\n")
			} else if s.HopFixed > 0 {
				b.WriteString("    hop-interval: " + strconv.Itoa(s.HopFixed) + "\n")
			}
		}
		b.WriteString("    password: " + yamlString(s.Auth) + "\n")
		b.WriteString("    sni: " + yamlString(s.SNI) + "\n")
		if s.ObfsType != "" {
			b.WriteString("    obfs: " + yamlString(s.ObfsType) + "\n")
			b.WriteString("    obfs-password: " + yamlString(s.ObfsPassword) + "\n")
			if s.ObfsType == "gecko" {
				b.WriteString("    obfs-min-packet-size: " + strconv.Itoa(s.ObfsMinPacketSize) + "\n")
				b.WriteString("    obfs-max-packet-size: " + strconv.Itoa(s.ObfsMaxPacketSize) + "\n")
			}
		}
		b.WriteString("    skip-cert-verify: false\n")
		if s.ECHConfigList != "" {
			b.WriteString("    ech-opts:\n")
			b.WriteString("      enable: true\n")
			b.WriteString("      config: " + yamlString(s.ECHConfigList) + "\n")
		}
		b.WriteString("    alpn:\n")
		for _, a := range s.ALPN {
			b.WriteString("      - " + yamlString(a) + "\n")
		}
		// Pin-only is not offered; Clash/Mihomo fixtures intentionally omit
		// fingerprint when only CA verification is configured.
	}
	return []byte(b.String())
}

func renderSingBox(servers []renderedServer) ([]byte, error) {
	outbounds := make([]map[string]any, 0, len(servers))
	for _, s := range servers {
		tls := map[string]any{
			"enabled":     true,
			"server_name": s.SNI,
			"insecure":    false,
			"alpn":        s.ALPN,
		}
		if s.ECHConfigList != "" {
			lines, err := echConfigPEMLines(s.ECHConfigList)
			if err != nil {
				return nil, err
			}
			tls["ech"] = map[string]any{"enabled": true, "config": lines}
		}
		outbound := map[string]any{
			"type": "hysteria2", "tag": s.Name, "server": s.Host,
			"password": s.Auth, "tls": tls,
		}
		if s.ObfsType != "" {
			obfs := map[string]any{"type": s.ObfsType, "password": s.ObfsPassword}
			if s.ObfsType == "gecko" {
				obfs["min_packet_size"] = s.ObfsMinPacketSize
				obfs["max_packet_size"] = s.ObfsMaxPacketSize
			}
			outbound["obfs"] = obfs
		}
		if s.hasHop() {
			outbound["server_ports"] = singBoxServerPorts(s)
			if s.HopMin > 0 || s.HopMax > 0 {
				outbound["hop_interval"] = fmt.Sprintf("%ds", s.HopMin)
				outbound["hop_interval_max"] = fmt.Sprintf("%ds", s.HopMax)
			} else if s.HopFixed > 0 {
				outbound["hop_interval"] = fmt.Sprintf("%ds", s.HopFixed)
			}
		} else {
			outbound["server_port"] = s.Port
		}
		outbounds = append(outbounds, outbound)
	}
	doc := map[string]any{"outbounds": outbounds}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func renderJSON(in Input, servers []renderedServer) ([]byte, error) {
	type brutalJSON struct {
		UpMbps   int `json:"up_mbps"`
		DownMbps int `json:"down_mbps"`
	}
	type serverJSON struct {
		Name                  string         `json:"name"`
		Type                  string         `json:"type"`
		Server                string         `json:"server"`
		Port                  int            `json:"port"`
		PortRange             string         `json:"port_range,omitempty"`
		PortSet               string         `json:"port_set,omitempty"`
		PortRanges            []string       `json:"port_ranges,omitempty"`
		HopInterval           map[string]any `json:"hop_interval,omitempty"`
		Brutal                *brutalJSON    `json:"brutal,omitempty"`
		IgnoreClientBandwidth bool           `json:"ignore_client_bandwidth,omitempty"`
		Auth                  string         `json:"auth"`
		URI                   string         `json:"uri"`
		TLS                   map[string]any `json:"tls"`
		Obfs                  map[string]any `json:"obfs,omitempty"`
	}
	list := make([]serverJSON, 0, len(servers))
	for _, s := range servers {
		tls := map[string]any{"sni": s.SNI, "insecure": false, "alpn": s.ALPN}
		if s.Pin != "" {
			tls["pin_sha256"] = s.Pin
		}
		if s.ECHConfigList != "" {
			tls["ech_config_list"] = s.ECHConfigList
		}
		item := serverJSON{
			Name: s.Name, Type: "hysteria2", Server: s.Host, Port: s.Port, Auth: s.Auth, URI: uriForServer(s), TLS: tls,
			IgnoreClientBandwidth: s.IgnoreClientBandwidth,
		}
		if !s.IgnoreClientBandwidth && s.BandwidthUpMbps > 0 && s.BandwidthDownMbps > 0 {
			item.Brutal = &brutalJSON{UpMbps: s.BandwidthUpMbps, DownMbps: s.BandwidthDownMbps}
		}
		if s.ObfsType != "" {
			obfs := map[string]any{"type": s.ObfsType, "password": s.ObfsPassword}
			if s.ObfsType == "gecko" {
				obfs["min_packet_size"] = s.ObfsMinPacketSize
				obfs["max_packet_size"] = s.ObfsMaxPacketSize
			}
			item.Obfs = obfs
		}
		if s.hasHop() {
			item.PortRange = s.portString()
			item.PortSet = s.portString()
			intervals, _ := domain.ParsePortSet(s.HopSet)
			item.PortRanges = make([]string, 0, len(intervals))
			for _, iv := range intervals {
				item.PortRanges = append(item.PortRanges, domain.FormatPortSet([]domain.PortInterval{iv}))
			}
			if s.HopMin > 0 || s.HopMax > 0 {
				item.HopInterval = map[string]any{"mode": "random", "min_seconds": s.HopMin, "max_seconds": s.HopMax}
			} else if s.HopFixed > 0 {
				item.HopInterval = map[string]any{"mode": "fixed", "seconds": s.HopFixed}
			}
		}
		list = append(list, item)
	}
	doc := map[string]any{
		"version": 1, "subscription_id": in.SubscriptionID, "username": in.Username,
		"profile": in.ProfileName, "servers": list,
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// QRPNG returns a PNG QR code for text. It uses the local pure-Go encoder;
// no external service is involved.
func QRPNG(text string, size int) ([]byte, error) {
	if len(text) == 0 || len(text) > 4096 {
		return nil, errors.New("QR payload missing or too large")
	}
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	if size <= 0 {
		size = 256
	}
	// Scale to roughly the requested pixel size, bounded for safety.
	scale := int(math.Ceil(float64(size) / float64(code.Size+8)))
	if scale < 1 {
		scale = 1
	}
	if scale > 20 {
		scale = 20
	}
	code.Scale = scale
	return code.PNG(), nil
}

// QRSVG returns a self-contained SVG QR code for text.
func QRSVG(text string, size int) ([]byte, error) {
	if len(text) == 0 || len(text) > 4096 {
		return nil, errors.New("QR payload missing or too large")
	}
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	if size <= 0 {
		size = 256
	}
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 `)
	b.WriteString(strconv.Itoa(code.Size + 8))
	b.WriteString(` `)
	b.WriteString(strconv.Itoa(code.Size + 8))
	b.WriteString(`" width="`)
	b.WriteString(strconv.Itoa(size))
	b.WriteString(`" height="`)
	b.WriteString(strconv.Itoa(size))
	b.WriteString(`" shape-rendering="crispEdges"><rect width="100%" height="100%" fill="#ffffff"/><path fill="#000000" d="`)
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				b.WriteString("M")
				b.WriteString(strconv.Itoa(x + 4))
				b.WriteByte(' ')
				b.WriteString(strconv.Itoa(y + 4))
				b.WriteString("h1v1h-1z")
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return []byte(b.String()), nil
}
