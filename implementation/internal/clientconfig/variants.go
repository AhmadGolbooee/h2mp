package clientconfig

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"h2mp.local/h2mp/internal/domain"
)

// Native client cores and the subscription format that carries each complete
// configuration.
type nativeCoreSpec struct {
	Core   string
	Format string
}

var nativeCoreSpecs = []nativeCoreSpec{
	{Core: "xray", Format: domain.SubscriptionFormatXray},
	{Core: "singbox", Format: domain.SubscriptionFormatSingBoxFull},
	{Core: "mihomo", Format: domain.SubscriptionFormatMihomo},
}

func formatForCore(core string) string {
	for _, spec := range nativeCoreSpecs {
		if spec.Core == core {
			return spec.Format
		}
	}
	return core
}

type congestionOption struct {
	Key        string
	Label      string
	Kind       string
	BBRProfile string
}

type variantUnavailable struct {
	Key     string
	Kind    string
	Code    string
	Message string
}

// congestionDimension returns every valid congestion controller/profile option
// for a core and machine-readable exclusions for unavailable options.
func congestionDimension(s renderedServer, core string) ([]congestionOption, []variantUnavailable) {
	options := []congestionOption{
		{Key: "bbr-standard", Label: "BBR standard", Kind: "bbr", BBRProfile: "standard"},
		{Key: "bbr-conservative", Label: "BBR conservative", Kind: "bbr", BBRProfile: "conservative"},
		{Key: "bbr-aggressive", Label: "BBR aggressive", Kind: "bbr", BBRProfile: "aggressive"},
	}
	var unavailable []variantUnavailable
	if core == "xray" {
		options = append(options, congestionOption{Key: "reno", Label: "Reno fallback", Kind: "reno"})
	} else {
		unavailable = append(unavailable, variantUnavailable{
			Key: "reno", Kind: "reno", Code: "reno_unsupported_by_core",
			Message: fmt.Sprintf("%s Hysteria2 does not expose a Reno congestion selector", core),
		})
	}
	if s.IgnoreClientBandwidth {
		unavailable = append(unavailable, variantUnavailable{
			Key: "brutal", Kind: "brutal", Code: "brutal_ignored_by_server",
			Message: "Server has ignoreClientBandwidth=true; client Brutal bandwidth hints are ignored",
		})
	} else if s.BandwidthUpMbps <= 0 || s.BandwidthDownMbps <= 0 {
		unavailable = append(unavailable, variantUnavailable{
			Key: "brutal", Kind: "brutal", Code: "brutal_bandwidth_not_configured",
			Message: "Access profile has no explicit bandwidth_up_mbps/bandwidth_down_mbps hints; rates are never guessed",
		})
	} else {
		options = append(options, congestionOption{Key: "brutal", Label: "Brutal explicit bandwidth", Kind: "brutal"})
	}
	return options, unavailable
}

// nativeVariants generates every valid Cartesian combination of congestion
// controller/profile and (when active) port hopping. Server-authoritative
// settings (obfuscation, TLS/pin/ECH, hopping range/interval) are fixed and
// never permuted.
func nativeVariants(s renderedServer, core string) []nativeVariant {
	options, _ := congestionDimension(s, core)
	variants := make([]nativeVariant, 0, len(options)*2)
	for _, opt := range options {
		variants = append(variants, nativeVariant{
			Key: opt.Key, Label: opt.Label, Kind: opt.Kind, BBRProfile: opt.BBRProfile,
		})
	}
	if s.hasHop() {
		for _, opt := range options {
			variants = append(variants, nativeVariant{
				Key: opt.Key + "-hop", Label: "Port hopping " + opt.Label,
				Kind: opt.Kind, BBRProfile: opt.BBRProfile, Hop: true,
			})
		}
	}
	return variants
}

// --- ECH config list validation and sing-box PEM rendering ---

func validateECHConfigListBytes(list []byte) error {
	if len(list) < 2 {
		return errors.New("ECH config list too short")
	}
	n := int(binary.BigEndian.Uint16(list[:2]))
	if n == 0 || len(list) != 2+n {
		return errors.New("ECH config list length mismatch")
	}
	body := list[2:]
	count := 0
	for len(body) > 0 {
		if len(body) < 4 {
			return errors.New("truncated ECH config header")
		}
		if binary.BigEndian.Uint16(body[:2]) != 0xfe0d {
			return errors.New("unsupported ECH config version")
		}
		ln := int(binary.BigEndian.Uint16(body[2:4]))
		if ln == 0 || len(body) < 4+ln {
			return errors.New("truncated ECH config body")
		}
		body = body[4+ln:]
		count++
	}
	if count == 0 {
		return errors.New("ECH config list empty")
	}
	return nil
}

func validateECHConfigListBase64(value string) error {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return err
	}
	return validateECHConfigListBytes(raw)
}

// echConfigPEMLines returns the PEM "ECH CONFIGS" block as lines for sing-box
// v1.14.11 tls.ech.config (which joins lines with newlines and decodes PEM).
func echConfigPEMLines(value string) ([]string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return nil, err
	}
	if err := validateECHConfigListBytes(raw); err != nil {
		return nil, err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "ECH CONFIGS", Bytes: raw})
	return strings.Split(string(pemBytes), "\n"), nil
}

func singBoxPinSupported(s renderedServer) bool {
	if s.Pin == "" {
		return true
	}
	return s.Pin == s.CertFingerprint && s.CertPublicKeySHA256 != ""
}

// --- diagnostics model ---

type VariantWarning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type VariantReason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type VariantExclusion struct {
	Core   string        `json:"core"`
	Format string        `json:"format"`
	Key    string        `json:"key"`
	Kind   string        `json:"kind"`
	Reason VariantReason `json:"reason"`
}

type BrutalEffective struct {
	UpMbps   int    `json:"up_mbps"`   // client upload (server download)
	DownMbps int    `json:"down_mbps"` // client download (server upload)
	Source   string `json:"source,omitempty"`
}

type HoppingEffective struct {
	Enabled            bool     `json:"enabled"`
	PortSet            string   `json:"port_set,omitempty"`
	PortRange          string   `json:"port_range,omitempty"` // compatibility alias of port_set
	PortRanges         []string `json:"port_ranges,omitempty"`
	Mode               string   `json:"mode,omitempty"`
	IntervalSeconds    int      `json:"interval_seconds,omitempty"`
	MinIntervalSeconds int      `json:"min_interval_seconds,omitempty"`
	MaxIntervalSeconds int      `json:"max_interval_seconds,omitempty"`
}

type ObfsEffective struct {
	Type               string `json:"type"`
	PasswordConfigured bool   `json:"password_configured"`
	Experimental       bool   `json:"experimental,omitempty"`
	MinPacketSize      int    `json:"min_packet_size,omitempty"`
	MaxPacketSize      int    `json:"max_packet_size,omitempty"`
}

type TLSEffective struct {
	Verification              string   `json:"verification"`
	PinConfigured             bool     `json:"pin_configured"`
	PinKind                   string   `json:"pin_kind"`
	Insecure                  bool     `json:"insecure"`
	ALPN                      []string `json:"alpn"`
	SNI                       string   `json:"sni,omitempty"`
	ClientCertificateRequired bool     `json:"client_certificate_required,omitempty"`
}

type ECHEffective struct {
	Enabled              bool   `json:"enabled"`
	Source               string `json:"source"`
	ConfigListConfigured bool   `json:"config_list_configured"`
}

type VariantEffectiveSettings struct {
	Core       string           `json:"core"`
	Format     string           `json:"format"`
	Congestion string           `json:"congestion"`
	BBRProfile string           `json:"bbr_profile,omitempty"`
	Brutal     *BrutalEffective `json:"brutal,omitempty"`
	Hopping    HoppingEffective `json:"hopping"`
	Obfs       ObfsEffective    `json:"obfs"`
	TLS        TLSEffective     `json:"tls"`
	ECH        ECHEffective     `json:"ech"`
}

type VariantCompatibility struct {
	Status       string   `json:"status"`
	Experimental bool     `json:"experimental"`
	Limitations  []string `json:"limitations"`
}

type VariantDescriptor struct {
	ID            string                   `json:"id"`
	Tag           string                   `json:"tag"`
	Name          string                   `json:"name"`
	Core          string                   `json:"core"`
	Format        string                   `json:"format"`
	InstanceID    string                   `json:"instance_id"`
	InstanceName  string                   `json:"instance_name"`
	VariantKey    string                   `json:"variant_key"`
	Kind          string                   `json:"kind"`
	Effective     VariantEffectiveSettings `json:"effective"`
	Compatibility VariantCompatibility     `json:"compatibility"`
	Warnings      []VariantWarning         `json:"warnings"`
}

type VariantCounts struct {
	Variants     int `json:"variants"`
	Excluded     int `json:"excluded"`
	Experimental int `json:"experimental"`
	Formats      int `json:"formats,omitempty"`
}

type CoreVariantDiagnostics struct {
	Core        string              `json:"core"`
	Format      string              `json:"format"`
	Variants    []VariantDescriptor `json:"variants"`
	Excluded    []VariantExclusion  `json:"excluded"`
	Warnings    []VariantWarning    `json:"warnings"`
	Limitations []string            `json:"limitations"`
	Counts      VariantCounts       `json:"counts"`
}

type FormatDiagnostic struct {
	Format              string           `json:"format"`
	Label               string           `json:"label"`
	ExactRepresentation bool             `json:"exact_representation"`
	Deprecated          bool             `json:"deprecated"`
	InertForHysteria2   bool             `json:"inert_for_hysteria2,omitempty"`
	Warnings            []VariantWarning `json:"warnings"`
}

type VariantDiagnostics struct {
	Cores   []CoreVariantDiagnostics `json:"cores"`
	Formats []FormatDiagnostic       `json:"formats"`
	Notes   []string                 `json:"notes"`
	Counts  VariantCounts            `json:"counts"`
}

func coreLimitations(core string) []string {
	switch core {
	case "xray":
		return []string{
			"Xray Hysteria inbound does not expose ignoreClientBandwidth or official server bandwidth/ACL parity.",
			"finalmask.tcp.fragment is TCP/TLS-only and inert for Hysteria2 QUIC/UDP.",
			"pinned Xray source uses finalmask.udp udphop mask; quicParams.udpHop is absent.",
			"Xray Hysteria outbound has no multiplex field; native QUIC streams are used.",
		}
	case "singbox":
		return []string{
			"sing-box Hysteria2 has no Reno selector and no loss-compensation toggle.",
			"stream_receive_window/connection_receive_window set both initial and maximum window to one value.",
			"tls.fragment/record_fragment are TLS-over-TCP-only and inert for Hysteria2 QUIC; only ECH is supported in QUIC.",
			"udp_fragment is generic UDP fragmentation, not QUIC/TLS handshake shaping.",
		}
	case "mihomo":
		return []string{
			"Mihomo Hysteria2 has no Reno selector and no loss-compensation toggle.",
			"Mihomo Hysteria2 has no TLS fragment/record_fragment and no Chrome parrot toggle.",
			"Mihomo Hysteria2 client realm-opts lacks ip-version, port-mapping and STUN/punch timeout knobs.",
			"smux and client-fingerprint do not apply to Hysteria2.",
		}
	default:
		return []string{}
	}
}

func effectiveSettings(s renderedServer, v nativeVariant, core, format string) VariantEffectiveSettings {
	eff := VariantEffectiveSettings{
		Core: core, Format: format,
		Hopping: HoppingEffective{Enabled: v.Hop && s.hasHop()},
		Obfs:    ObfsEffective{Type: "none"},
		TLS: TLSEffective{
			Insecure:                  false,
			ALPN:                      append([]string(nil), s.ALPN...),
			SNI:                       s.SNI,
			ClientCertificateRequired: s.RequiresClientCert,
		},
		ECH: ECHEffective{Enabled: s.ECHConfigList != "", Source: "none"},
	}
	if s.ECHConfigList != "" {
		eff.ECH.Source = "server"
		eff.ECH.ConfigListConfigured = true
	}
	if v.Hop && s.hasHop() {
		eff.Hopping.PortSet = s.portString()
		eff.Hopping.PortRange = s.portString()
		if intervals, parseErr := domain.ParsePortSet(s.HopSet); parseErr == nil {
			for _, iv := range intervals {
				eff.Hopping.PortRanges = append(eff.Hopping.PortRanges, domain.FormatPortSet([]domain.PortInterval{iv}))
			}
		}
		if s.HopMin > 0 || s.HopMax > 0 {
			eff.Hopping.Mode = "random"
			eff.Hopping.MinIntervalSeconds = s.HopMin
			eff.Hopping.MaxIntervalSeconds = s.HopMax
		} else if s.HopFixed > 0 {
			eff.Hopping.Mode = "fixed"
			eff.Hopping.IntervalSeconds = s.HopFixed
		}
	}
	if s.ObfsType != "" {
		eff.Obfs = ObfsEffective{Type: s.ObfsType, PasswordConfigured: true}
		if s.ObfsType == "gecko" {
			eff.Obfs.Experimental = true
			eff.Obfs.MinPacketSize = s.ObfsMinPacketSize
			eff.Obfs.MaxPacketSize = s.ObfsMaxPacketSize
		}
	}
	switch v.Kind {
	case "bbr":
		eff.Congestion = "bbr"
		eff.BBRProfile = v.BBRProfile
	case "reno":
		eff.Congestion = "reno"
	case "brutal":
		eff.Congestion = "brutal"
		eff.Brutal = &BrutalEffective{UpMbps: s.BandwidthUpMbps, DownMbps: s.BandwidthDownMbps, Source: s.BandwidthSource}
	}
	if s.Pin != "" {
		eff.TLS.PinConfigured = true
		switch core {
		case "singbox":
			if singBoxPinSupported(s) {
				eff.TLS.PinKind = "spki_sha256_base64"
				eff.TLS.Verification = "pinned_spki"
			} else {
				eff.TLS.PinKind = "unmappable_whole_cert_sha256"
				eff.TLS.Verification = "system_ca_fail_closed"
			}
		default:
			eff.TLS.PinKind = "whole_cert_sha256_hex"
			eff.TLS.Verification = "pinned_cert"
		}
	} else {
		eff.TLS.PinKind = "none"
		eff.TLS.Verification = "system_ca"
	}
	return eff
}

func variantWarnings(s renderedServer, v nativeVariant, core string) []VariantWarning {
	warnings := []VariantWarning{}
	if s.ObfsType == "gecko" {
		warnings = append(warnings, VariantWarning{
			Code: "gecko_experimental",
			Message: "Gecko is experimental protocol-native Hysteria2 QUIC long-header handshake fragmentation/padding " +
				"(not TCP/TLS ClientHello fragmentation); server and client bounds/password must match.",
		})
	}
	if v.Kind == "brutal" && core == "mihomo" {
		warnings = append(warnings, VariantWarning{
			Code:    "mihomo_loss_compensation_unavailable",
			Message: "Mihomo Hysteria2 does not expose a Brutal loss-compensation toggle; other settings match.",
		})
	}
	return warnings
}

func variantCompatibility(s renderedServer, v nativeVariant, core string) VariantCompatibility {
	comp := VariantCompatibility{Status: "supported", Experimental: false, Limitations: []string{}}
	if s.ObfsType == "gecko" {
		comp.Status = "experimental"
		comp.Experimental = true
	}
	if v.Kind == "brutal" && core == "mihomo" {
		comp.Limitations = append(comp.Limitations, "No Brutal loss-compensation toggle in Mihomo Hysteria2.")
	}
	return comp
}

func addExclusion(list *[]VariantExclusion, core, format, key, kind, code, message string) {
	*list = append(*list, VariantExclusion{
		Core: core, Format: format, Key: key, Kind: kind,
		Reason: VariantReason{Code: code, Message: message},
	})
}

// Diagnose builds the complete non-secret variant catalog, exclusions and
// format diagnostics. It never includes credential secrets, obfuscation
// passwords, ECH private keys or certificate pins.
func Diagnose(in Input) (VariantDiagnostics, error) {
	var out VariantDiagnostics
	servers, err := in.diagnosticServers()
	if err != nil {
		return out, err
	}
	out.Cores = make([]CoreVariantDiagnostics, 0, len(nativeCoreSpecs))
	for _, spec := range nativeCoreSpecs {
		coreDiag := CoreVariantDiagnostics{
			Core: spec.Core, Format: spec.Format,
			Variants: []VariantDescriptor{}, Excluded: []VariantExclusion{},
			Warnings: []VariantWarning{}, Limitations: coreLimitations(spec.Core),
		}
		coreWarningsSeen := map[string]bool{}
		addCoreWarning := func(code, message string) {
			if coreWarningsSeen[code] {
				return
			}
			coreWarningsSeen[code] = true
			coreDiag.Warnings = append(coreDiag.Warnings, VariantWarning{Code: code, Message: message})
		}
		addCoreWarning("external_tls_fragmentation_not_hysteria2",
			"Starifly/Exclave GUI fragmentation is external TLS-over-TCP-only tooling and is not a Hysteria2 QUIC option; ByeDPI is a separate DPI tool. H2MP cannot encode these GUI toggles in subscriptions.")
		addCoreWarning("tls_fragment_inert_for_quic",
			"Xray finalmask.tcp.fragment and sing-box tls.fragment/record_fragment operate on TLS-over-TCP only and have no effect on Hysteria2 QUIC/UDP; they are not generated as effective variants.")
		hasGecko := false
		echEnabled := false
		entries := buildNativeEntries(servers, spec.Core)
		// Render-time fail-closed check for sing-box whole-cert pin mapping.
		singBoxPinBroken := false
		if spec.Core == "singbox" {
			for _, s := range servers {
				if !singBoxPinSupported(s) {
					singBoxPinBroken = true
					break
				}
			}
		}
		entryByID := map[string]nativeEntry{}
		for _, entry := range entries {
			entryByID[entry.ID] = entry
		}
		for _, s := range servers {
			if s.ObfsType == "gecko" {
				hasGecko = true
			}
			if s.ECHConfigList != "" {
				echEnabled = true
			}
			options, unavailable := congestionDimension(s, spec.Core)
			hopStates := []bool{false}
			if s.hasHop() {
				hopStates = append(hopStates, true)
			} else {
				for _, opt := range options {
					addExclusion(&coreDiag.Excluded, spec.Core, spec.Format, opt.Key+"-hop", opt.Kind,
						"port_hopping_not_active",
						"No active applied port-hopping profile exists for this instance; hopping variants are omitted.")
				}
			}
			for _, un := range unavailable {
				for _, hop := range hopStates {
					key := un.Key
					if hop {
						key += "-hop"
					}
					addExclusion(&coreDiag.Excluded, spec.Core, spec.Format, key, un.Kind, un.Code, un.Message)
				}
			}
			if s.ObfsType != "" {
				addExclusion(&coreDiag.Excluded, spec.Core, spec.Format, "obfs-none", "obfs",
					"obfs_required_by_server",
					fmt.Sprintf("Server requires %s obfuscation; every generated variant matches the server type, password and bounds.", s.ObfsType))
			}
			if s.IgnoreClientBandwidth {
				addCoreWarning("server_ignores_client_bandwidth",
					"Server ignoreClientBandwidth=true: client Brutal bandwidth hints are ignored by the server and Brutal variants are omitted.")
			}
			if s.ECHConfigList == "" {
				addExclusion(&coreDiag.Excluded, spec.Core, spec.Format, "ech", "ech",
					"ech_not_configured_on_server",
					"Server has no enabled ECH key material; ECH is omitted rather than guessed.")
			}
			// Exclusions for TLS fragment and unsupported pin mapping.
			fragmentCode := "tls_fragment_unsupported_by_core"
			fragmentMsg := fmt.Sprintf("%s Hysteria2 has no TLS/TCP fragmentation field; not applicable to QUIC/UDP.", spec.Core)
			if spec.Core == "xray" || spec.Core == "singbox" {
				fragmentCode = "tls_fragment_inert_for_quic"
				fragmentMsg = fmt.Sprintf("%s TCP/TLS fragmentation fields are inert for Hysteria2 QUIC/UDP and are not generated as effective variants.", spec.Core)
			}
			addExclusion(&coreDiag.Excluded, spec.Core, spec.Format, "fragment", "tls_fragment", fragmentCode, fragmentMsg)
			if s.RequiresClientCert {
				addExclusion(&coreDiag.Excluded, spec.Core, spec.Format, "mtls", "mtls",
					"mtls_client_certificate_required",
					"Server tls.clientCA requires mTLS client certificates; H2MP subscriptions do not store/deliver client certificates or keys, so rendering fails closed.")
				addCoreWarning("mtls_client_certificate_required",
					"Server mTLS (tls.clientCA) is enabled; subscription rendering fails closed because client certificates/keys are not part of H2MP subscription state.")
				continue
			}
			if spec.Core == "singbox" && singBoxPinBroken {
				for _, opt := range options {
					for _, hop := range hopStates {
						key := opt.Key
						if hop {
							key += "-hop"
						}
						addExclusion(&coreDiag.Excluded, spec.Core, spec.Format, key, opt.Kind,
							"tls_pin_unmappable_for_singbox",
							"sing-box v1.14.11 requires SPKI SHA-256 base64 pin; the configured whole-certificate pin cannot be mapped, so sing-box rendering fails closed.")
					}
				}
				continue
			}
			for _, v := range nativeVariants(s, spec.Core) {
				id := nativeVariantID(spec.Format, s, v.Key)
				entry, ok := entryByID[id]
				if !ok {
					continue
				}
				eff := effectiveSettings(s, v, spec.Core, spec.Format)
				coreDiag.Variants = append(coreDiag.Variants, VariantDescriptor{
					ID: id, Tag: entry.Tag, Name: entry.Tag,
					Core: spec.Core, Format: spec.Format,
					InstanceID: s.ID, InstanceName: s.Name,
					VariantKey: v.Key, Kind: v.Kind,
					Effective:     eff,
					Compatibility: variantCompatibility(s, v, spec.Core),
					Warnings:      variantWarnings(s, v, spec.Core),
				})
			}
		}
		if hasGecko {
			addCoreWarning("gecko_experimental",
				"Gecko obfuscation is enabled and experimental: it fragments/pads QUIC long-header handshake datagrams (2-8 chunks, configured min/max bounds) and is not TCP/TLS fragmentation.")
		}
		if echEnabled {
			addCoreWarning("ech_matches_server",
				"Server ECH key material is configured; native client configs emit the matching ECHConfigList for this core.")
		}
		coreDiag.Counts = VariantCounts{Variants: len(coreDiag.Variants), Excluded: len(coreDiag.Excluded)}
		for _, v := range coreDiag.Variants {
			if v.Compatibility.Experimental {
				coreDiag.Counts.Experimental++
			}
		}
		out.Counts.Variants += coreDiag.Counts.Variants
		out.Counts.Excluded += coreDiag.Counts.Excluded
		out.Counts.Experimental += coreDiag.Counts.Experimental
		// Keep diagnostics deterministic even when multiple instances exist.
		out.Cores = append(out.Cores, coreDiag)
	}
	out.Formats = buildFormatDiagnostics()
	out.Counts.Formats = len(out.Formats)
	out.Notes = []string{
		"Hysteria2 transport is QUIC/UDP. Xray finalmask.tcp.fragment and sing-box tls.fragment/record_fragment are TCP/TLS-only and inert for Hysteria2; they are never generated as effective Hysteria2 variants.",
		"Gecko is the only protocol-native Hysteria2 QUIC handshake fragmentation/padding option (experimental) and is matched to server password and packet-size bounds.",
		"Starifly/Exclave are external Android GUI TLS-over-TCP-only fragmentation features; ByeDPI is a separate DPI tool. They are not embeddable in H2MP subscriptions and do not fragment Hysteria2 QUIC.",
		"Pinned baselines: Hysteria Core v2.14.1, sing-box v1.14.11, Xray v26.12.22, Mihomo v1.19.36.",
	}
	return out, nil
}

func buildFormatDiagnostics() []FormatDiagnostic {
	external := VariantWarning{
		Code:    "external_tls_fragmentation_not_hysteria2",
		Message: "Starifly/Exclave/ByeDPI GUI fragmentation is external and TLS-over-TCP-only (or a separate DPI tool), not a Hysteria2 QUIC option and not embeddable in subscriptions.",
	}
	legacy := func(format, label, msg string) FormatDiagnostic {
		return FormatDiagnostic{
			Format: format, Label: label, ExactRepresentation: false, Deprecated: false,
			Warnings: []VariantWarning{
				{Code: "exact_representation_limited", Message: msg},
				external,
			},
		}
	}
	return []FormatDiagnostic{
		legacy("uri", "Hysteria 2 legacy URI",
			"Legacy URI encodes comma-separated hopping port sets in host:port but cannot represent Gecko packet-size bounds, hop interval, ECH, BBR profiles/Reno, Brutal rates or multi-variant selection; one URI per instance is emitted. Omitted settings are listed here rather than silently invented."),
		legacy("clash", "Clash/Mihomo minimal proxy list",
			"Legacy clash format emits one minimal Hysteria2 proxy per instance with ECH when configured, but no BBR/Reno/Brutal variants, no certificate fingerprint pin (self-signed instances fail unless trusted), no groups/fallback; BBR/Reno/Brutal selection is excluded."),
		legacy("singbox", "sing-box minimal outbounds",
			"Legacy sing-box format emits one minimal Hysteria2 outbound per instance with ECH when configured, but no BBR/Reno/Brutal variants, no SPKI certificate pin (self-signed instances fail unless trusted), no selector/urltest; BBR/Reno/Brutal selection is excluded."),
		legacy("json", "H2MP metadata JSON",
			"Metadata/reference JSON includes URI, obfs bounds, hopping, ECHConfigList and pin metadata but no BBR/Reno/Brutal variants or client selector; not directly importable by a core."),
		{
			Format: domain.SubscriptionFormatXray, Label: "Xray JSON complete configuration",
			ExactRepresentation: true, Deprecated: false,
			Warnings: []VariantWarning{
				{Code: "xray_quic_udphop_mask", Message: "Port hopping uses the pinned-source finalmask.udp udphop mask; quicParams.udpHop is absent in Xray v26.12.22. H2MP emits salamander then udphop in JSON because Xray reverses the UDP mask list internally so udphop becomes the dial-handling base mask."},
				{Code: "tls_fragment_inert_for_quic", Message: "The xray-fragment alias emits finalmask.tcp.fragment for backward compatibility only; it is deprecated and inert for Hysteria2 QUIC/UDP."},
				external,
			},
		},
		{
			Format: domain.SubscriptionFormatSingBoxFull, Label: "sing-box JSON complete configuration",
			ExactRepresentation: true, Deprecated: false,
			Warnings: []VariantWarning{
				{Code: "singbox_quic_window_semantics", Message: "sing-box v1.14.11 stream_receive_window/connection_receive_window set both initial and maximum window; Chrome parrot overrides some QUIC values."},
				{Code: "tls_fragment_inert_for_quic", Message: "The singbox-full-fragment alias emits tls.record_fragment (v1.14.11 boolean) for backward compatibility only; it is deprecated and inert for Hysteria2 QUIC/UDP."},
				external,
			},
		},
		{
			Format: domain.SubscriptionFormatMihomo, Label: "Mihomo YAML complete configuration",
			ExactRepresentation: true, Deprecated: false,
			Warnings: []VariantWarning{
				{Code: "mihomo_hysteria2_limitations", Message: "Mihomo Hysteria2 lacks Reno, Brutal loss-compensation toggle, TLS fragment and Chrome parrot toggle; fingerprint is whole-certificate SHA-256 hex."},
				external,
			},
		},
		{
			Format: domain.SubscriptionFormatXrayFragment, Label: "Xray JSON fragment alias (deprecated/inert for Hysteria2)",
			ExactRepresentation: false, Deprecated: true, InertForHysteria2: true,
			Warnings: []VariantWarning{
				{Code: "fragment_alias_deprecated", Message: "Deprecated compatibility alias; not recommended and never auto-selected."},
				{Code: "tls_fragment_inert_for_quic", Message: "Xray finalmask.tcp.fragment applies to TCP/TLS transports only and has no effect on Hysteria2 QUIC/UDP."},
				external,
			},
		},
		{
			Format: domain.SubscriptionFormatSingBoxFullFragment, Label: "sing-box JSON fragment alias (deprecated/inert for Hysteria2)",
			ExactRepresentation: false, Deprecated: true, InertForHysteria2: true,
			Warnings: []VariantWarning{
				{Code: "fragment_alias_deprecated", Message: "Deprecated compatibility alias; not recommended and never auto-selected."},
				{Code: "tls_fragment_inert_for_quic", Message: "sing-box v1.14.11 tls.record_fragment is TLS-over-TCP-only and has no effect on Hysteria2 QUIC/UDP."},
				external,
			},
		},
	}
}
