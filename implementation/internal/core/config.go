package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/agentproto"
)

const (
	MaxConfigInputBytes    = 16 * 1024
	MaxConfigYAMLBytes     = 24 * 1024
	MaxClientCAPEMBytes    = 16 * 1024
	MaxUserPassEntries     = 64
	MaxStatsSecretHexBytes = 32
	statsSecretHexLength   = 64
)

var instanceNameRegexp = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ConfigInput is the strict typed M5 managed instance configuration input.
// Secrets are write-only and are never returned by API redaction.
type ConfigInput struct {
	Listen                string           `json:"listen"`
	TLS                   TLSInput         `json:"tls"`
	Auth                  AuthInput        `json:"auth"`
	Obfs                  *ObfsInput       `json:"obfs,omitempty"`
	Congestion            *CongestionInput `json:"congestion,omitempty"`
	Bandwidth             *BandwidthInput  `json:"bandwidth,omitempty"`
	IgnoreClientBandwidth bool             `json:"ignore_client_bandwidth,omitempty"`
	TrafficStatsPort      int              `json:"traffic_stats_port"`
}

// ObfsInput holds optional Hysteria 2 QUIC obfuscation settings. Salamander
// and Gecko are supported; the password is write-only and redacted from API
// responses. Gecko packet-size bounds apply only to Gecko.
type ObfsInput struct {
	Type          string `json:"type,omitempty"`
	Password      string `json:"password,omitempty"`
	MinPacketSize int    `json:"min_packet_size,omitempty"`
	MaxPacketSize int    `json:"max_packet_size,omitempty"`
}

// CongestionInput selects the Hysteria 2 non-Brutal congestion controller and
// optional BBR profile. It is local to the server endpoint.
type CongestionInput struct {
	Type       string `json:"type,omitempty"`
	BBRProfile string `json:"bbr_profile,omitempty"`
}

// BandwidthInput configures Hysteria 2 server-side Brutal bandwidth limits in
// Mbps. Server upload is client download and server download is client upload.
type BandwidthInput struct {
	UpMbps                  int  `json:"up_mbps,omitempty"`
	DownMbps                int  `json:"down_mbps,omitempty"`
	DisableLossCompensation bool `json:"disable_loss_compensation,omitempty"`
}

// TLSInput holds managed TLS settings. Certificate/key paths are fixed by H2MP.
type TLSInput struct {
	SNIGuard    string    `json:"sni_guard,omitempty"`
	SANs        []string  `json:"sans,omitempty"`
	ClientCAPEM string    `json:"client_ca_pem,omitempty"`
	ECH         *ECHInput `json:"ech,omitempty"`
}

// AuthInput holds the managed Core authenticator configuration.
type AuthInput struct {
	Type     string            `json:"type"`
	Password string            `json:"password,omitempty"`
	UserPass map[string]string `json:"userpass,omitempty"`
	HTTP     *AuthHTTPInput    `json:"http,omitempty"`
}

// AuthHTTPInput is a placeholder M5 HTTP auth config (M6 wires authd).
type AuthHTTPInput struct {
	URL      string `json:"url"`
	Insecure bool   `json:"insecure"`
}

// ConfigPaths are fixed helper-managed paths for one instance.
type ConfigPaths struct {
	InstanceName string
	ConfigPath   string
	TLSDir       string
	CertPath     string
	KeyPath      string
	ClientCAPath string
	ECHKeyPath   string
}

// PathsForInstance returns the fixed allowlisted paths for instanceName.
func PathsForInstance(instanceName string) (ConfigPaths, error) {
	if !instanceNameRegexp.MatchString(instanceName) {
		return ConfigPaths{}, errors.New("core: invalid instance name")
	}
	base := "/etc/h2mp/instances/" + instanceName
	return ConfigPaths{
		InstanceName: instanceName, ConfigPath: base + "/config.yaml", TLSDir: base + "/tls",
		CertPath: base + "/tls/fullchain.pem", KeyPath: base + "/tls/privkey.pem",
		ClientCAPath: base + "/tls/client-ca.pem", ECHKeyPath: base + "/tls/ech-keys.pem",
	}, nil
}

// ParseConfigInput strictly decodes strict JSON input.
func ParseConfigInput(raw []byte) (ConfigInput, error) {
	var input ConfigInput
	if len(raw) == 0 || len(raw) > MaxConfigInputBytes {
		return input, errors.New("core: config input missing or exceeds limit")
	}
	if err := agentproto.DecodeStrict(raw, &input, 8); err != nil {
		return input, errors.New("core: invalid strict JSON config")
	}
	if err := ValidateConfigInput(&input); err != nil {
		return input, err
	}
	return input, nil
}

// ValidateConfigInput validates and normalizes managed options in place.
func ValidateConfigInput(input *ConfigInput) error {
	if input == nil {
		return errors.New("core: config input is nil")
	}
	listen, err := validateListen(input.Listen)
	if err != nil {
		return err
	}
	input.Listen = listen
	guard := strings.ToLower(strings.TrimSpace(input.TLS.SNIGuard))
	if guard == "" {
		guard = "strict"
	}
	switch guard {
	case "strict", "dns-san", "disable":
	default:
		return errors.New("core: tls.sni_guard must be strict, dns-san or disable")
	}
	input.TLS.SNIGuard = guard
	if len(input.TLS.SANs) == 0 {
		input.TLS.SANs = []string{"localhost", "127.0.0.1"}
	}
	sans, err := normalizeSANs(input.TLS.SANs)
	if err != nil {
		return err
	}
	input.TLS.SANs = sans
	if input.TLS.ClientCAPEM != "" {
		if err := ValidateClientCAPEM(input.TLS.ClientCAPEM); err != nil {
			return err
		}
		input.TLS.ClientCAPEM = strings.TrimSpace(input.TLS.ClientCAPEM) + "\n"
	}
	if input.TrafficStatsPort < 1 || input.TrafficStatsPort > 65535 {
		return errors.New("core: traffic_stats_port must be between 1 and 65535")
	}
	if err := normalizeECHInput(input); err != nil {
		return err
	}
	authType := strings.ToLower(strings.TrimSpace(input.Auth.Type))
	switch authType {
	case "password":
		if len(input.Auth.Password) < 8 || len(input.Auth.Password) > 256 || !safeSecretString(input.Auth.Password) {
			return errors.New("core: password authentication requires a strong 8-256 character password")
		}
		if len(input.Auth.UserPass) > 0 || input.Auth.HTTP != nil {
			return errors.New("core: only one authentication mode may be configured")
		}
		input.Auth.Type = "password"
	case "userpass":
		if len(input.Auth.UserPass) < 1 || len(input.Auth.UserPass) > MaxUserPassEntries {
			return errors.New("core: userpass requires 1-64 users")
		}
		if input.Auth.Password != "" || input.Auth.HTTP != nil {
			return errors.New("core: only one authentication mode may be configured")
		}
		normalized := make(map[string]string, len(input.Auth.UserPass))
		for user, pass := range input.Auth.UserPass {
			u := strings.ToLower(strings.TrimSpace(user))
			if !validUsername(u) {
				return errors.New("core: invalid userpass username")
			}
			if _, dup := normalized[u]; dup {
				return errors.New("core: duplicate userpass username")
			}
			if len(pass) < 8 || len(pass) > 256 || !safeSecretString(pass) {
				return errors.New("core: invalid userpass password")
			}
			normalized[u] = pass
		}
		input.Auth.UserPass = normalized
		input.Auth.Type = "userpass"
	case "http", "https":
		if input.Auth.Password != "" || len(input.Auth.UserPass) > 0 {
			return errors.New("core: invalid http authentication configuration")
		}
		if input.Auth.HTTP == nil {
			// M6 CP supplies the authd callback URL/secret during config generation.
			input.Auth.HTTP = &AuthHTTPInput{}
			input.Auth.Type = "http"
			break
		}
		if input.Auth.HTTP.Insecure {
			return errors.New("core: auth.http.insecure=true is forbidden for managed instances")
		}
		if input.Auth.HTTP.URL == "" {
			// Auto-configured by CP for authd; RenderYAML requires a finalized URL.
			input.Auth.Type = "http"
			break
		}
		if err := validateCallbackURL(input.Auth.HTTP.URL, false); err != nil {
			return err
		}
		input.Auth.Type = "http"
	default:
		return errors.New("core: unsupported or forbidden auth type")
	}
	if input.Obfs != nil {
		obfsType := strings.ToLower(strings.TrimSpace(input.Obfs.Type))
		if obfsType == "" {
			if strings.TrimSpace(input.Obfs.Password) != "" || input.Obfs.MinPacketSize != 0 || input.Obfs.MaxPacketSize != 0 {
				return errors.New("core: obfs.type is required when obfs options are set")
			}
			input.Obfs = nil
		} else {
			switch obfsType {
			case "salamander":
				if input.Obfs.MinPacketSize != 0 || input.Obfs.MaxPacketSize != 0 {
					return errors.New("core: obfs packet sizes are only supported for gecko")
				}
			case "gecko":
				if input.Obfs.MinPacketSize == 0 {
					input.Obfs.MinPacketSize = 512
				}
				if input.Obfs.MaxPacketSize == 0 {
					input.Obfs.MaxPacketSize = 1200
				}
				if input.Obfs.MinPacketSize < 1 || input.Obfs.MaxPacketSize < input.Obfs.MinPacketSize || input.Obfs.MaxPacketSize > 2048 {
					return errors.New("core: obfs gecko packet sizes must satisfy 1 <= min <= max <= 2048")
				}
			default:
				return errors.New("core: obfs.type must be salamander or gecko")
			}
			if len(input.Obfs.Password) < 8 || len(input.Obfs.Password) > 256 || !safeSecretString(input.Obfs.Password) {
				return errors.New("core: obfs requires an 8-256 character password")
			}
			input.Obfs.Type = obfsType
		}
	}
	if input.Congestion != nil {
		congestionType := strings.ToLower(strings.TrimSpace(input.Congestion.Type))
		profile := strings.ToLower(strings.TrimSpace(input.Congestion.BBRProfile))
		if congestionType == "" && profile == "" {
			input.Congestion = nil
		} else {
			if congestionType == "" {
				congestionType = "bbr"
			}
			switch congestionType {
			case "bbr":
				if profile == "" {
					profile = "standard"
				}
				switch profile {
				case "conservative", "standard", "aggressive":
				default:
					return errors.New("core: congestion.bbr_profile must be conservative, standard or aggressive")
				}
			case "reno":
				if profile != "" {
					return errors.New("core: congestion.bbr_profile is only valid for bbr")
				}
			default:
				return errors.New("core: congestion.type must be bbr or reno")
			}
			input.Congestion.Type = congestionType
			input.Congestion.BBRProfile = profile
		}
	}
	if input.Bandwidth != nil {
		if input.Bandwidth.UpMbps == 0 && input.Bandwidth.DownMbps == 0 && !input.Bandwidth.DisableLossCompensation {
			input.Bandwidth = nil
		} else {
			if input.Bandwidth.UpMbps < 0 || input.Bandwidth.DownMbps < 0 || input.Bandwidth.UpMbps > 100000 || input.Bandwidth.DownMbps > 100000 {
				return errors.New("core: bandwidth up_mbps and down_mbps must be between 0 and 100000")
			}
			if input.Bandwidth.UpMbps == 0 && input.Bandwidth.DownMbps == 0 {
				return errors.New("core: bandwidth requires up_mbps or down_mbps when loss compensation is configured")
			}
		}
	}
	return nil
}

func validateListen(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" || len(value) > 255 || strings.ContainsAny(value, "\r\n\x00") {
		return "", errors.New("core: listen must be a non-empty host:port")
	}
	if strings.ContainsAny(value, "-,") {
		return "", errors.New("core: port ranges/hopping are not supported in M5")
	}
	host, portStr, err := net.SplitHostPort(value)
	if err != nil {
		return "", errors.New("core: listen must be host:port")
	}
	if host != "" && net.ParseIP(host) == nil {
		return "", errors.New("core: listen host must be an IP address or empty")
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("core: invalid listen port")
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

func safeSecretString(value string) bool {
	if !utf8Valid(value) {
		return false
	}
	for _, ch := range value {
		if ch < 0x20 || ch == 0x7f {
			return false
		}
	}
	return true
}

func utf8Valid(value string) bool {
	for _, r := range value {
		if r == '\uFFFD' {
			return false
		}
	}
	return true
}

func validUsername(value string) bool {
	if len(value) < 1 || len(value) > 64 {
		return false
	}
	for _, ch := range value {
		if !((ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.') {
			return false
		}
	}
	return true
}

var dnsLabelRegexp = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func normalizeSANs(values []string) ([]string, error) {
	if len(values) > 32 {
		return nil, errors.New("core: too many TLS SANs")
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, raw := range values {
		s := strings.ToLower(strings.TrimSpace(raw))
		if s == "" || len(s) > 253 || strings.ContainsAny(s, "\x00\r\n /\\:") {
			return nil, errors.New("core: invalid TLS SAN")
		}
		if net.ParseIP(s) != nil {
			if !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
			continue
		}
		host := strings.TrimPrefix(s, "*.")
		if strings.Contains(host, "*") || len(host) > 253 {
			return nil, errors.New("core: invalid TLS SAN")
		}
		labels := strings.Split(host, ".")
		if len(host) == 0 || len(host) > 253 {
			return nil, errors.New("core: invalid TLS SAN")
		}
		if s != host && len(labels) < 2 {
			return nil, errors.New("core: wildcard SAN requires a domain")
		}
		for _, label := range labels {
			if !dnsLabelRegexp.MatchString(label) {
				return nil, errors.New("core: invalid TLS SAN")
			}
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("core: at least one TLS SAN is required")
	}
	return out, nil
}

func yamlString(value string) string {
	data, _ := json.Marshal(value)
	return string(data)
}

// RenderYAML renders deterministic Core-compatible YAML from validated input.
func RenderYAML(input ConfigInput, statsSecret, instanceName string) (string, error) {
	if err := ValidateConfigInput(&input); err != nil {
		return "", err
	}
	paths, err := PathsForInstance(instanceName)
	if err != nil {
		return "", err
	}
	if len(statsSecret) != statsSecretHexLength || !isLowerHex(statsSecret) {
		return "", errors.New("core: invalid stats secret")
	}
	var b strings.Builder
	b.WriteString("listen: " + yamlString(input.Listen) + "\n")
	b.WriteString("tls:\n")
	b.WriteString("  cert: " + yamlString(paths.CertPath) + "\n")
	b.WriteString("  key: " + yamlString(paths.KeyPath) + "\n")
	b.WriteString("  sniGuard: " + yamlString(input.TLS.SNIGuard) + "\n")
	if input.TLS.ClientCAPEM != "" {
		b.WriteString("  clientCA: " + yamlString(paths.ClientCAPath) + "\n")
	}
	if input.TLS.ECH != nil && input.TLS.ECH.Enabled {
		if input.TLS.ECH.KeyPEM == "" || input.TLS.ECH.KeyPEM == "[REDACTED]" {
			return "", errors.New("core: ech key material is not finalized")
		}
		if err := ValidateECHKeyPEM(input.TLS.ECH.KeyPEM); err != nil {
			return "", err
		}
		b.WriteString("ech:\n")
		b.WriteString("  keyPath: " + yamlString(paths.ECHKeyPath) + "\n")
	}
	b.WriteString("auth:\n")
	b.WriteString("  type: " + yamlString(input.Auth.Type) + "\n")
	switch input.Auth.Type {
	case "password":
		b.WriteString("  password: " + yamlString(input.Auth.Password) + "\n")
	case "userpass":
		b.WriteString("  userpass:\n")
		users := make([]string, 0, len(input.Auth.UserPass))
		for user := range input.Auth.UserPass {
			users = append(users, user)
		}
		sort.Strings(users)
		for _, user := range users {
			b.WriteString("    " + yamlString(user) + ": " + yamlString(input.Auth.UserPass[user]) + "\n")
		}
	case "http":
		if input.Auth.HTTP == nil || input.Auth.HTTP.URL == "" {
			return "", errors.New("core: auth.http.url is not finalized")
		}
		if err := validateCallbackURL(input.Auth.HTTP.URL, false); err != nil {
			return "", err
		}
		b.WriteString("  http:\n")
		b.WriteString("    url: " + yamlString(input.Auth.HTTP.URL) + "\n")
		b.WriteString("    insecure: false\n")
	}
	if input.Obfs != nil {
		switch input.Obfs.Type {
		case "salamander":
			b.WriteString("obfs:\n")
			b.WriteString("  type: " + yamlString(input.Obfs.Type) + "\n")
			b.WriteString("  salamander:\n")
			b.WriteString("    password: " + yamlString(input.Obfs.Password) + "\n")
		case "gecko":
			b.WriteString("obfs:\n")
			b.WriteString("  type: " + yamlString(input.Obfs.Type) + "\n")
			b.WriteString("  gecko:\n")
			b.WriteString("    password: " + yamlString(input.Obfs.Password) + "\n")
			b.WriteString("    minPacketSize: " + strconv.Itoa(input.Obfs.MinPacketSize) + "\n")
			b.WriteString("    maxPacketSize: " + strconv.Itoa(input.Obfs.MaxPacketSize) + "\n")
		}
	}
	if input.Congestion != nil {
		b.WriteString("congestion:\n")
		b.WriteString("  type: " + yamlString(input.Congestion.Type) + "\n")
		if input.Congestion.Type == "bbr" {
			b.WriteString("  bbrProfile: " + yamlString(input.Congestion.BBRProfile) + "\n")
		}
	}
	if input.Bandwidth != nil {
		b.WriteString("bandwidth:\n")
		if input.Bandwidth.UpMbps > 0 {
			b.WriteString("  up: " + yamlString(strconv.Itoa(input.Bandwidth.UpMbps)+" mbps") + "\n")
		}
		if input.Bandwidth.DownMbps > 0 {
			b.WriteString("  down: " + yamlString(strconv.Itoa(input.Bandwidth.DownMbps)+" mbps") + "\n")
		}
		if input.Bandwidth.DisableLossCompensation {
			b.WriteString("  disableLossCompensation: true\n")
		}
	}
	if input.IgnoreClientBandwidth {
		b.WriteString("ignoreClientBandwidth: true\n")
	} else if input.Bandwidth != nil {
		// Explicitly record the ineffective-default false so Brutal
		// negotiation intent is visible and verifiable in materialized YAML.
		b.WriteString("ignoreClientBandwidth: false\n")
	}
	b.WriteString("trafficStats:\n")
	b.WriteString("  listen: " + yamlString(fmt.Sprintf("127.0.0.1:%d", input.TrafficStatsPort)) + "\n")
	b.WriteString("  secret: " + yamlString(statsSecret) + "\n")
	out := b.String()
	if len(out) > MaxConfigYAMLBytes {
		return "", errors.New("core: rendered config exceeds limit")
	}
	if err := ValidateRenderedInvariants(out); err != nil {
		return "", err
	}
	return out, nil
}

func isLowerHex(value string) bool {
	for _, ch := range value {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			return false
		}
	}
	return value != ""
}

// SHA256Hex returns lowercase SHA-256 hex of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ValidateRenderedInvariants applies defense-in-depth checks to rendered YAML.
func ValidateRenderedInvariants(yamlConfig string) error {
	if yamlConfig == "" || len(yamlConfig) > MaxConfigYAMLBytes || strings.ContainsRune(yamlConfig, 0) {
		return errors.New("core: rendered config invalid or exceeds limit")
	}
	lower := strings.ToLower(yamlConfig)
	if strings.Contains(lower, "insecure: true") || strings.Contains(lower, "insecure:true") {
		return errors.New("core: rendered config contains forbidden insecure=true")
	}
	if strings.Contains(lower, `type: "command"`) || strings.Contains(lower, `type: "cmd"`) || strings.Contains(lower, "type: command") {
		return errors.New("core: rendered config contains forbidden command authentication")
	}
	if !strings.Contains(yamlConfig, "trafficStats:\n") || !strings.Contains(yamlConfig, `listen: "127.0.0.1:`) {
		return errors.New("core: rendered config lacks loopback trafficStats listener")
	}
	if !strings.Contains(yamlConfig, "secret: \"") {
		return errors.New("core: rendered config lacks stats secret")
	}
	if !strings.Contains(yamlConfig, `sniGuard: "strict"`) && !strings.Contains(yamlConfig, `sniGuard: "dns-san"`) && !strings.Contains(yamlConfig, `sniGuard: "disable"`) {
		return errors.New("core: rendered config lacks allowed SNI guard")
	}
	if strings.Contains(yamlConfig, "\nech:\n") || strings.HasPrefix(yamlConfig, "ech:\n") {
		if !strings.Contains(yamlConfig, `keyPath: "/etc/h2mp/instances/`) || !strings.Contains(yamlConfig, `/tls/ech-keys.pem"`) {
			return errors.New("core: rendered ECH keyPath is not allowlisted")
		}
	}
	return nil
}

// ExtractStatsEndpoint parses the fixed loopback trafficStats listen/secret
// from an H2MP-rendered config for health checks. It never logs the secret.
func ExtractStatsEndpoint(yamlConfig string) (string, string, error) {
	if err := ValidateRenderedInvariants(yamlConfig); err != nil {
		return "", "", err
	}
	lines := strings.Split(yamlConfig, "\n")
	inStats := false
	var listen, secret string
	for _, line := range lines {
		if line == "trafficStats:" {
			inStats = true
			continue
		}
		if !inStats {
			continue
		}
		if !strings.HasPrefix(line, "  ") {
			break
		}
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "listen:"):
			raw := strings.TrimSpace(strings.TrimPrefix(trimmed, "listen:"))
			if err := json.Unmarshal([]byte(raw), &listen); err != nil {
				return "", "", errors.New("core: invalid rendered stats listen")
			}
		case strings.HasPrefix(trimmed, "secret:"):
			raw := strings.TrimSpace(strings.TrimPrefix(trimmed, "secret:"))
			if err := json.Unmarshal([]byte(raw), &secret); err != nil {
				return "", "", errors.New("core: invalid rendered stats secret")
			}
		}
	}
	if listen == "" || secret == "" {
		return "", "", errors.New("core: rendered stats endpoint missing")
	}
	if _, err := ValidateStatsListen(listen); err != nil {
		return "", "", err
	}
	if err := ValidateStatsSecret(secret); err != nil {
		return "", "", err
	}
	return listen, secret, nil
}

// VerifyConfigYAML verifies hash and invariants of a desired-state YAML document.
func VerifyConfigYAML(yamlConfig, expectedSHA256 string) error {
	if len(expectedSHA256) != 64 || !isLowerHex(expectedSHA256) {
		return errors.New("core: invalid expected config sha256")
	}
	if SHA256Hex([]byte(yamlConfig)) != expectedSHA256 {
		return errors.New("core: config sha256 mismatch")
	}
	return ValidateRenderedInvariants(yamlConfig)
}

// RedactedConfig removes all write-only secrets for API responses.
func RedactedConfig(input ConfigInput) map[string]any {
	out := map[string]any{
		"listen": input.Listen,
		"tls": map[string]any{
			"sni_guard": input.TLS.SNIGuard,
			"sans":      append([]string(nil), input.TLS.SANs...),
			"client_ca": input.TLS.ClientCAPEM != "",
		},
		"auth":               map[string]any{"type": input.Auth.Type, "users": len(input.Auth.UserPass)},
		"traffic_stats":      map[string]any{"listen": fmt.Sprintf("127.0.0.1:%d", input.TrafficStatsPort), "secret": "[REDACTED]"},
		"traffic_stats_port": input.TrafficStatsPort,
	}
	if input.Auth.HTTP != nil {
		out["auth"].(map[string]any)["http_url"] = RedactCallbackURL(input.Auth.HTTP.URL)
		out["auth"].(map[string]any)["http_credentials_configured"] = CallbackURLHasCredentials(input.Auth.HTTP.URL)
	}
	if len(input.TLS.ClientCAPEM) > 0 {
		out["tls"].(map[string]any)["client_ca_pem"] = "[REDACTED]"
	}
	if input.Obfs != nil && input.Obfs.Type != "" {
		obfs := map[string]any{
			"type": input.Obfs.Type, "password": "[REDACTED]",
			"password_configured": input.Obfs.Password != "" && input.Obfs.Password != "[REDACTED]",
		}
		if input.Obfs.Type == "gecko" {
			obfs["min_packet_size"] = input.Obfs.MinPacketSize
			obfs["max_packet_size"] = input.Obfs.MaxPacketSize
		}
		out["obfs"] = obfs
	}
	if input.Congestion != nil && input.Congestion.Type != "" {
		congestion := map[string]any{"type": input.Congestion.Type}
		if input.Congestion.Type == "bbr" {
			congestion["bbr_profile"] = input.Congestion.BBRProfile
		}
		out["congestion"] = congestion
	}
	if input.Bandwidth != nil {
		out["bandwidth"] = map[string]any{
			"up_mbps":                   input.Bandwidth.UpMbps,
			"down_mbps":                 input.Bandwidth.DownMbps,
			"disable_loss_compensation": input.Bandwidth.DisableLossCompensation,
		}
	}
	if input.TLS.ECH != nil && input.TLS.ECH.Enabled {
		ech := map[string]any{
			"enabled":        true,
			"key_pem":        "[REDACTED]",
			"key_configured": input.TLS.ECH.KeyPEM != "" && input.TLS.ECH.KeyPEM != "[REDACTED]",
		}
		if input.TLS.ECH.PublicName != "" {
			ech["public_name"] = input.TLS.ECH.PublicName
		}
		if input.TLS.ECH.MaxNameLength != 0 {
			ech["max_name_length"] = input.TLS.ECH.MaxNameLength
		}
		if len(input.TLS.ECH.AEADs) > 0 {
			ech["aeads"] = append([]string(nil), input.TLS.ECH.AEADs...)
		}
		if input.TLS.ECH.ConfigID != nil {
			ech["config_id"] = *input.TLS.ECH.ConfigID
		}
		if input.TLS.ECH.KeyPEM != "" && input.TLS.ECH.KeyPEM != "[REDACTED]" {
			if publicList, listErr := ECHConfigListBase64(input.TLS.ECH.KeyPEM); listErr == nil {
				ech["ech_config_list"] = publicList
			}
		}
		out["tls"].(map[string]any)["ech"] = ech
	}
	out["ignore_client_bandwidth"] = input.IgnoreClientBandwidth
	return out
}

// ValidateConfigHashHex validates a config sha256 hex string.
func ValidateConfigHashHex(value string) error {
	if len(value) != 64 || !isLowerHex(value) {
		return errors.New("core: invalid config sha256")
	}
	return nil
}

// ConfigRevisionMeta is non-secret metadata returned by config APIs.
type ConfigRevisionMeta struct {
	ID           string
	Generation   int64
	Status       string
	ConfigSHA256 string
	Certificate  PublicCertificate
	CreatedAt    time.Time
	AppliedAt    *time.Time
	SupersededBy *string
	Input        map[string]any
}

// PublicCertificate is public certificate metadata (never the private key).
type PublicCertificate struct {
	CertPEM           string    `json:"cert_pem"`
	FingerprintSHA256 string    `json:"fingerprint_sha256"`
	Serial            string    `json:"serial"`
	SANs              []string  `json:"sans"`
	NotBefore         time.Time `json:"not_before"`
	NotAfter          time.Time `json:"not_after"`
}

// ValidatePublicCertificate verifies public cert metadata shape.
func ValidatePublicCertificate(c PublicCertificate) error {
	if len(c.CertPEM) == 0 || len(c.CertPEM) > 32*1024 || len(c.FingerprintSHA256) != 64 || !isLowerHex(c.FingerprintSHA256) {
		return errors.New("core: invalid certificate metadata")
	}
	return nil
}

// RequiredCertificateSANs returns the TLS SANs that the server certificate
// must cover: the configured TLS SANs plus the ECH public name when ECH is
// enabled. ECH requires the certificate to authenticate the plaintext outer
// SNI as well as the inner server name.
func RequiredCertificateSANs(input ConfigInput) []string {
	out := make([]string, 0, len(input.TLS.SANs)+1)
	seen := map[string]bool{}
	add := func(raw string) {
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" || seen[v] {
			return
		}
		seen[v] = true
		out = append(out, v)
	}
	for _, san := range input.TLS.SANs {
		add(san)
	}
	if input.TLS.ECH != nil && input.TLS.ECH.Enabled {
		add(input.TLS.ECH.PublicName)
	}
	return out
}

// CleanPathForTest is a small helper for internally constructed fixed paths.
func CleanPathForTest(value string) bool { return path.Clean(value) == value }
