package clientconfig

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Native client renderers emit complete, standalone configurations for Xray,
// sing-box, and Mihomo. Every config contains multiple curated Hysteria 2
// variants, automatic selection/fallback where the core supports it, DNS and
// routing defaults, and never enables insecure TLS or guessed Brutal rates.

type nativeVariant struct {
	Key        string
	Label      string
	Kind       string // bbr, reno, brutal, hopping
	BBRProfile string
	Hop        bool
}

type nativeEntry struct {
	Server  renderedServer
	Variant nativeVariant
	Tag     string
}

func nativeVariants(s renderedServer, core string) []nativeVariant {
	variants := []nativeVariant{
		{Key: "bbr-standard", Label: "BBR standard", Kind: "bbr", BBRProfile: "standard"},
		{Key: "bbr-conservative", Label: "BBR conservative", Kind: "bbr", BBRProfile: "conservative"},
		{Key: "bbr-aggressive", Label: "BBR aggressive", Kind: "bbr", BBRProfile: "aggressive"},
	}
	if core == "xray" {
		variants = append(variants, nativeVariant{Key: "reno", Label: "Reno fallback", Kind: "reno"})
	}
	if !s.IgnoreClientBandwidth && s.BandwidthUpMbps > 0 && s.BandwidthDownMbps > 0 {
		variants = append(variants, nativeVariant{Key: "brutal", Label: "Brutal explicit bandwidth", Kind: "brutal"})
	}
	if s.hasHop() {
		variants = append(variants, nativeVariant{Key: "hopping", Label: "Port hopping BBR standard", Kind: "bbr", BBRProfile: "standard", Hop: true})
	}
	return variants
}

func buildNativeEntries(servers []renderedServer, core string) []nativeEntry {
	used := map[string]bool{}
	entries := make([]nativeEntry, 0, len(servers)*4)
	for _, server := range servers {
		for _, variant := range nativeVariants(server, core) {
			base := server.Name + " - " + variant.Label
			tag := base
			if used[tag] {
				for i := 2; ; i++ {
					candidate := fmt.Sprintf("%s (%d)", base, i)
					if !used[candidate] {
						tag = candidate
						break
					}
				}
			}
			used[tag] = true
			entries = append(entries, nativeEntry{Server: server, Variant: variant, Tag: tag})
		}
	}
	return entries
}

func nativeTags(entries []nativeEntry) []string {
	tags := make([]string, 0, len(entries))
	for _, entry := range entries {
		tags = append(tags, entry.Tag)
	}
	return tags
}

func xrayPrefixes(servers []renderedServer) []string {
	out := make([]string, 0, len(servers))
	seen := map[string]bool{}
	for _, s := range servers {
		prefix := s.Name + " - "
		if !seen[prefix] {
			seen[prefix] = true
			out = append(out, prefix)
		}
	}
	return out
}

func nativeHopRange(s renderedServer) string {
	return s.portString()
}

func xrayHopInterval(s renderedServer) string {
	if s.HopMin > 0 || s.HopMax > 0 {
		return fmt.Sprintf("%d-%d", s.HopMin, s.HopMax)
	}
	if s.HopFixed > 0 {
		return strconv.Itoa(s.HopFixed)
	}
	return ""
}

func xrayFinalMask(s renderedServer, v nativeVariant) map[string]any {
	udp := make([]any, 0, 2)
	if v.Hop && s.hasHop() {
		settings := map[string]any{
			"mode":        "intervalremote",
			"remotePorts": nativeHopRange(s),
		}
		if interval := xrayHopInterval(s); interval != "" {
			settings["interval"] = interval
		}
		udp = append(udp, map[string]any{"type": "udphop", "settings": settings})
	}
	if s.ObfsType != "" {
		settings := map[string]any{"password": s.ObfsPassword}
		if s.ObfsType == "gecko" {
			settings["packetSize"] = fmt.Sprintf("%d-%d", s.ObfsMinPacketSize, s.ObfsMaxPacketSize)
		}
		udp = append(udp, map[string]any{"type": "salamander", "settings": settings})
	}
	quicParams := map[string]any{}
	switch v.Kind {
	case "bbr":
		quicParams["congestion"] = "bbr"
		quicParams["bbrProfile"] = v.BBRProfile
	case "reno":
		quicParams["congestion"] = "reno"
	case "brutal":
		quicParams["congestion"] = "brutal"
		quicParams["brutalUp"] = fmt.Sprintf("%d mbps", s.BandwidthUpMbps)
		quicParams["brutalDown"] = fmt.Sprintf("%d mbps", s.BandwidthDownMbps)
	}
	mask := map[string]any{}
	if len(udp) > 0 {
		mask["udp"] = udp
	}
	if len(quicParams) > 0 {
		mask["quicParams"] = quicParams
	}
	return mask
}

func xrayOutbound(entry nativeEntry) map[string]any {
	s := entry.Server
	v := entry.Variant
	tls := map[string]any{
		"serverName": s.SNI,
		"alpn":       append([]string(nil), s.ALPN...),
	}
	if s.Pin != "" {
		tls["pinnedPeerCertSha256"] = s.Pin
	}
	host := strings.Trim(s.Host, "[]")
	outbound := map[string]any{
		"tag":      entry.Tag,
		"protocol": "hysteria",
		"settings": map[string]any{
			"version": 2,
			"address": host,
			"port":    s.Port,
		},
		"streamSettings": map[string]any{
			"method":           "hysteria",
			"security":         "tls",
			"tlsSettings":      tls,
			"hysteriaSettings": map[string]any{"version": 2, "auth": s.Auth},
			"finalmask":        xrayFinalMask(s, v),
		},
	}
	return outbound
}

func renderXray(servers []renderedServer) ([]byte, error) {
	entries := buildNativeEntries(servers, "xray")
	if len(entries) == 0 {
		return nil, fmt.Errorf("no native variants available")
	}
	outbounds := make([]any, 0, len(entries)+1)
	for _, entry := range entries {
		outbounds = append(outbounds, xrayOutbound(entry))
	}
	outbounds = append(outbounds, map[string]any{
		"tag": "direct", "protocol": "freedom", "settings": map[string]any{},
	})
	prefixes := xrayPrefixes(servers)
	fallbackTag := entries[0].Tag
	doc := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"dns": map[string]any{
			"servers":       []string{"https+local://1.1.1.1/dns-query", "https+local://8.8.8.8/dns-query", "localhost"},
			"queryStrategy": "UseIP",
		},
		"inbounds": []any{
			map[string]any{
				"tag": "mixed-in", "listen": "127.0.0.1", "port": 10808, "protocol": "socks",
				"settings": map[string]any{"auth": "noauth", "udp": true},
			},
		},
		"outbounds": outbounds,
		"routing": map[string]any{
			"domainStrategy": "IPIfNonMatch",
			"rules": []any{
				map[string]any{
					"type": "field",
					"ip": []string{
						"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16",
						"::1/128", "fc00::/7", "fe80::/10",
					},
					"outboundTag": "direct",
				},
				map[string]any{"type": "field", "network": "tcp,udp", "balancerTag": "h2mp-auto"},
			},
			"balancers": []any{
				map[string]any{
					"tag":         "h2mp-auto",
					"selector":    prefixes,
					"fallbackTag": fallbackTag,
					"strategy":    map[string]any{"type": "leastPing"},
				},
			},
		},
		"burstObservatory": map[string]any{
			"subjectSelector": prefixes,
			"pingConfig": map[string]any{
				"destination": "https://www.gstatic.com/generate_204",
				"interval":    "1m",
				"sampling":    10,
				"timeout":     "5s",
				"httpMethod":  "HEAD",
			},
		},
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func singBoxServerPort(s renderedServer) any {
	if !s.hasHop() {
		return s.Port
	}
	if s.HopPortStart == s.HopPortEnd {
		return strconv.Itoa(s.HopPortStart)
	}
	return fmt.Sprintf("%d:%d", s.HopPortStart, s.HopPortEnd)
}

func singBoxOutbound(entry nativeEntry) map[string]any {
	s := entry.Server
	v := entry.Variant
	tls := map[string]any{
		"enabled":     true,
		"server_name": s.SNI,
		"insecure":    false,
		"alpn":        append([]string(nil), s.ALPN...),
	}
	if s.Pin != "" && s.Pin == s.CertFingerprint && s.CertPublicKeySHA256 != "" {
		tls["certificate_public_key_sha256"] = []string{s.CertPublicKeySHA256}
	}
	outbound := map[string]any{
		"type": "hysteria2", "tag": entry.Tag,
		"server": s.Host, "password": s.Auth, "tls": tls,
	}
	if v.Hop && s.hasHop() {
		outbound["server_ports"] = []string{fmt.Sprint(singBoxServerPort(s))}
		if s.HopMin > 0 || s.HopMax > 0 {
			outbound["hop_interval"] = fmt.Sprintf("%ds", s.HopMin)
			outbound["hop_interval_max"] = fmt.Sprintf("%ds", s.HopMax)
		} else if s.HopFixed > 0 {
			outbound["hop_interval"] = fmt.Sprintf("%ds", s.HopFixed)
		}
	} else {
		outbound["server_port"] = s.Port
	}
	if s.ObfsType != "" {
		obfs := map[string]any{"type": s.ObfsType, "password": s.ObfsPassword}
		if s.ObfsType == "gecko" {
			obfs["min_packet_size"] = s.ObfsMinPacketSize
			obfs["max_packet_size"] = s.ObfsMaxPacketSize
		}
		outbound["obfs"] = obfs
	}
	switch v.Kind {
	case "bbr":
		outbound["bbr_profile"] = v.BBRProfile
	case "brutal":
		outbound["up_mbps"] = s.BandwidthUpMbps
		outbound["down_mbps"] = s.BandwidthDownMbps
	}
	return outbound
}

func renderSingBoxFull(servers []renderedServer) ([]byte, error) {
	entries := buildNativeEntries(servers, "singbox")
	if len(entries) == 0 {
		return nil, fmt.Errorf("no native variants available")
	}
	tags := nativeTags(entries)
	outbounds := make([]any, 0, len(entries)+3)
	for _, entry := range entries {
		outbounds = append(outbounds, singBoxOutbound(entry))
	}
	selectorOptions := append([]string{"auto"}, tags...)
	selectorOptions = append(selectorOptions, "direct")
	outbounds = append(outbounds,
		map[string]any{
			"type": "urltest", "tag": "auto", "outbounds": tags,
			"url": "https://www.gstatic.com/generate_204", "interval": "3m", "tolerance": 50, "idle_timeout": "30m",
		},
		map[string]any{
			"type": "selector", "tag": "select", "outbounds": selectorOptions, "default": "auto",
		},
		map[string]any{"type": "direct", "tag": "direct"},
	)
	doc := map[string]any{
		"log": map[string]any{"level": "warn", "timestamp": false},
		"dns": map[string]any{
			"servers": []any{
				map[string]any{"type": "https", "tag": "dns-remote", "server": "1.1.1.1", "detour": "select"},
				map[string]any{"type": "local", "tag": "dns-local"},
			},
			"final":    "dns-remote",
			"strategy": "prefer_ipv4",
		},
		"inbounds": []any{
			map[string]any{
				"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 2080,
				"set_system_proxy": false,
			},
		},
		"outbounds": outbounds,
		"route": map[string]any{
			"auto_detect_interface":   true,
			"default_domain_resolver": "dns-local",
			"rules": []any{
				map[string]any{"action": "sniff"},
				map[string]any{"ip_is_private": true, "outbound": "direct"},
				map[string]any{"protocol": "dns", "action": "hijack-dns"},
			},
			"final": "select",
		},
		"experimental": map[string]any{
			"clash_api": map[string]any{
				"external_controller": "127.0.0.1:9090",
				"default_mode":        "Rule",
			},
		},
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func mihomoHopInterval(s renderedServer) string {
	if s.HopMin > 0 || s.HopMax > 0 {
		return fmt.Sprintf("%d-%d", s.HopMin, s.HopMax)
	}
	if s.HopFixed > 0 {
		return strconv.Itoa(s.HopFixed)
	}
	return ""
}

func writeMihomoProxy(b *strings.Builder, entry nativeEntry) {
	s := entry.Server
	v := entry.Variant
	b.WriteString("  - name: " + yamlString(entry.Tag) + "\n")
	b.WriteString("    type: hysteria2\n")
	b.WriteString("    server: " + yamlString(s.Host) + "\n")
	b.WriteString("    port: " + strconv.Itoa(s.Port) + "\n")
	if v.Hop && s.hasHop() {
		b.WriteString("    ports: " + yamlString(nativeHopRange(s)) + "\n")
		if interval := mihomoHopInterval(s); interval != "" {
			if s.HopMin > 0 || s.HopMax > 0 {
				b.WriteString("    hop-interval: " + yamlString(interval) + "\n")
			} else {
				b.WriteString("    hop-interval: " + interval + "\n")
			}
		}
	}
	b.WriteString("    password: " + yamlString(s.Auth) + "\n")
	switch v.Kind {
	case "bbr":
		b.WriteString("    bbr-profile: " + yamlString(v.BBRProfile) + "\n")
	case "brutal":
		b.WriteString("    up: " + yamlString(fmt.Sprintf("%d Mbps", s.BandwidthUpMbps)) + "\n")
		b.WriteString("    down: " + yamlString(fmt.Sprintf("%d Mbps", s.BandwidthDownMbps)) + "\n")
	}
	if s.ObfsType != "" {
		b.WriteString("    obfs: " + yamlString(s.ObfsType) + "\n")
		b.WriteString("    obfs-password: " + yamlString(s.ObfsPassword) + "\n")
		if s.ObfsType == "gecko" {
			b.WriteString("    obfs-min-packet-size: " + strconv.Itoa(s.ObfsMinPacketSize) + "\n")
			b.WriteString("    obfs-max-packet-size: " + strconv.Itoa(s.ObfsMaxPacketSize) + "\n")
		}
	}
	b.WriteString("    sni: " + yamlString(s.SNI) + "\n")
	b.WriteString("    skip-cert-verify: false\n")
	if s.Pin != "" {
		b.WriteString("    fingerprint: " + yamlString(s.Pin) + "\n")
	}
	b.WriteString("    alpn:\n")
	for _, a := range s.ALPN {
		b.WriteString("      - " + yamlString(a) + "\n")
	}
}

func writeMihomoGroupProxies(b *strings.Builder, names []string) {
	for _, name := range names {
		b.WriteString("      - " + yamlString(name) + "\n")
	}
}

func renderMihomo(servers []renderedServer) ([]byte, error) {
	entries := buildNativeEntries(servers, "mihomo")
	if len(entries) == 0 {
		return nil, fmt.Errorf("no native variants available")
	}
	tags := nativeTags(entries)
	var b strings.Builder
	b.WriteString("mixed-port: 7890\n")
	b.WriteString("allow-lan: false\n")
	b.WriteString("bind-address: 127.0.0.1\n")
	b.WriteString("mode: rule\n")
	b.WriteString("log-level: info\n")
	b.WriteString("ipv6: true\n")
	b.WriteString("unified-delay: true\n")
	b.WriteString("tcp-concurrent: true\n")
	b.WriteString("dns:\n")
	b.WriteString("  enable: true\n")
	b.WriteString("  listen: 127.0.0.1:1053\n")
	b.WriteString("  ipv6: true\n")
	b.WriteString("  enhanced-mode: fake-ip\n")
	b.WriteString("  fake-ip-range: 198.18.0.1/16\n")
	b.WriteString("  default-nameserver:\n")
	b.WriteString("    - 1.1.1.1\n")
	b.WriteString("    - 8.8.8.8\n")
	b.WriteString("  nameserver:\n")
	b.WriteString("    - https://1.1.1.1/dns-query\n")
	b.WriteString("    - https://8.8.8.8/dns-query\n")
	b.WriteString("  fallback:\n")
	b.WriteString("    - https://1.1.1.1/dns-query\n")
	b.WriteString("proxies:\n")
	for _, entry := range entries {
		writeMihomoProxy(&b, entry)
	}
	b.WriteString("proxy-groups:\n")
	b.WriteString("  - name: \"H2MP\"\n")
	b.WriteString("    type: select\n")
	b.WriteString("    proxies:\n")
	selectOptions := []string{"Auto", "Fallback"}
	selectOptions = append(selectOptions, tags...)
	selectOptions = append(selectOptions, "DIRECT")
	writeMihomoGroupProxies(&b, selectOptions)
	b.WriteString("  - name: \"Auto\"\n")
	b.WriteString("    type: url-test\n")
	b.WriteString("    proxies:\n")
	writeMihomoGroupProxies(&b, tags)
	b.WriteString("    url: \"https://www.gstatic.com/generate_204\"\n")
	b.WriteString("    interval: 180\n")
	b.WriteString("    tolerance: 50\n")
	b.WriteString("    lazy: true\n")
	b.WriteString("    expected-status: 204\n")
	b.WriteString("  - name: \"Fallback\"\n")
	b.WriteString("    type: fallback\n")
	b.WriteString("    proxies:\n")
	writeMihomoGroupProxies(&b, tags)
	b.WriteString("    url: \"https://www.gstatic.com/generate_204\"\n")
	b.WriteString("    interval: 180\n")
	b.WriteString("    lazy: true\n")
	b.WriteString("    expected-status: 204\n")
	b.WriteString("rules:\n")
	for _, cidr := range []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"} {
		b.WriteString("  - IP-CIDR," + cidr + ",DIRECT,no-resolve\n")
	}
	for _, cidr := range []string{"::1/128", "fc00::/7", "fe80::/10"} {
		b.WriteString("  - IP-CIDR6," + cidr + ",DIRECT,no-resolve\n")
	}
	b.WriteString("  - MATCH,H2MP\n")
	return []byte(b.String()), nil
}
