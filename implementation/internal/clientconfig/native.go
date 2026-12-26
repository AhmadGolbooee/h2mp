package clientconfig

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"h2mp.local/h2mp/internal/domain"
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
	ID      string
}

func nativeVariantID(format string, server renderedServer, variantKey string) string {
	instanceKey := server.ID
	if instanceKey == "" {
		instanceKey = server.Name
	}
	return format + ":" + instanceKey + ":" + variantKey
}

func buildNativeEntries(servers []renderedServer, core string) []nativeEntry {
	used := map[string]bool{}
	format := formatForCore(core)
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
			entries = append(entries, nativeEntry{
				Server: server, Variant: variant, Tag: tag,
				ID: nativeVariantID(format, server, variant.Key),
			})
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

func xrayFinalMask(s renderedServer, v nativeVariant, fragment bool) map[string]any {
	// Xray v26.12.22 NewFinalMask reverses the configured UDP mask list
	// internally, and DialUDP requires the dial-handling mask (udphop) at
	// internal index 0. Emit outer-to-inner JSON order: salamander (Gecko)
	// first, udphop last, so the runtime order is [udphop, salamander].
	udp := make([]any, 0, 2)
	if s.ObfsType != "" {
		settings := map[string]any{"password": s.ObfsPassword}
		if s.ObfsType == "gecko" {
			settings["packetSize"] = fmt.Sprintf("%d-%d", s.ObfsMinPacketSize, s.ObfsMaxPacketSize)
		}
		udp = append(udp, map[string]any{"type": "salamander", "settings": settings})
	}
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
	if fragment {
		mask["tcp"] = []any{map[string]any{
			"type": "fragment",
			"settings": map[string]any{
				"packets": "1-3",
				"length":  "5-40",
				"delay":   "1-2",
			},
		}}
	}
	return mask
}

func xrayOutbound(entry nativeEntry, tag string, fragment bool) map[string]any {
	s := entry.Server
	v := entry.Variant
	tls := map[string]any{
		"serverName":  s.SNI,
		"fingerprint": "chrome",
		"alpn":        append([]string(nil), s.ALPN...),
	}
	if s.Pin != "" {
		tls["pinnedPeerCertSha256"] = s.Pin
	}
	if s.ECHConfigList != "" {
		tls["echConfigList"] = s.ECHConfigList
	}
	host := strings.Trim(s.Host, "[]")
	outbound := map[string]any{
		"tag":      tag,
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
			"sockopt": map[string]any{
				"domainStrategy": "UseIP",
				"tcpFastOpen":    true,
				"happyEyeballs": map[string]any{
					"tryDelayMs":       250,
					"prioritizeIPv6":   false,
					"interleave":       2,
					"maxConcurrentTry": 4,
				},
			},
			"finalmask": xrayFinalMask(s, v, fragment),
		},
	}
	return outbound
}

func xrayCompleteConfig(entries []nativeEntry, remarks string, aggregate bool, fragment bool, servers []renderedServer) map[string]any {
	outbounds := make([]any, 0, len(entries)+4)
	if aggregate {
		for _, entry := range entries {
			outbounds = append(outbounds, xrayOutbound(entry, entry.Tag, fragment))
		}
	} else {
		outbounds = append(outbounds, xrayOutbound(entries[0], "proxy", fragment))
	}
	outbounds = append(outbounds,
		map[string]any{
			"tag": "dns-out", "protocol": "dns",
			"settings": map[string]any{"rules": []any{map[string]any{"action": "hijack"}}},
		},
		map[string]any{
			"tag": "direct", "protocol": "freedom",
			"settings": map[string]any{"domainStrategy": "UseIP"},
		},
		map[string]any{
			"tag": "block", "protocol": "blackhole",
			"settings": map[string]any{"response": map[string]any{"type": "http"}},
		},
	)
	directDNSDomains := make([]string, 0, len(servers))
	seenHosts := map[string]bool{}
	for _, s := range servers {
		host := strings.Trim(s.Host, "[]")
		if host == "" || seenHosts[host] {
			continue
		}
		seenHosts[host] = true
		directDNSDomains = append(directDNSDomains, "full:"+host)
	}
	proxyRule := map[string]any{"type": "field", "inboundTag": []string{"remote-dns"}}
	trafficRule := map[string]any{"type": "field", "network": "tcp,udp"}
	if aggregate {
		proxyRule["balancerTag"] = "h2mp-auto"
		trafficRule["balancerTag"] = "h2mp-auto"
	} else {
		proxyRule["outboundTag"] = "proxy"
		trafficRule["outboundTag"] = "proxy"
	}
	routing := map[string]any{
		"domainStrategy": "IPIfNonMatch",
		"rules": []any{
			map[string]any{"type": "field", "inboundTag": []string{"mixed-in"}, "port": 53, "outboundTag": "dns-out"},
			map[string]any{"type": "field", "inboundTag": []string{"dns-in"}, "outboundTag": "dns-out"},
			proxyRule,
			map[string]any{"type": "field", "inboundTag": []string{"dns"}, "outboundTag": "direct"},
			map[string]any{
				"type": "field",
				"ip": []string{
					"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16",
					"::1/128", "fc00::/7", "fe80::/10",
				},
				"outboundTag": "direct",
			},
			trafficRule,
		},
	}
	prefixes := xrayPrefixes(servers)
	if aggregate {
		routing["balancers"] = []any{
			map[string]any{
				"tag":         "h2mp-auto",
				"selector":    prefixes,
				"fallbackTag": entries[0].Tag,
				"strategy":    map[string]any{"type": "leastPing"},
			},
		}
	}
	doc := map[string]any{
		"remarks": remarks,
		"version": map[string]any{"min": "26.2.6"},
		"log":     map[string]any{"loglevel": "warning"},
		"dns": map[string]any{
			"servers": []any{
				map[string]any{"address": "https://1.1.1.1/dns-query", "tag": "remote-dns"},
				// Xray's special "localhost" DNS server uses the host system
				// resolver. It resolves the Hysteria server hostname before
				// the tunnel exists, avoiding a bootstrap DNS loop when public
				// DoH/UDP resolvers are blocked on the client network.
				map[string]any{"address": "localhost", "domains": directDNSDomains, "skipFallback": true},
			},
			"queryStrategy": "UseIP",
		},
		"inbounds": []any{
			map[string]any{
				"tag": "mixed-in", "listen": "127.0.0.1", "port": 10808, "protocol": "mixed",
				"settings": map[string]any{"auth": "noauth", "udp": true},
				"sniffing": map[string]any{
					"destOverride": []string{"http", "tls"}, "enabled": true, "routeOnly": true,
				},
			},
			map[string]any{
				"tag": "dns-in", "listen": "127.0.0.1", "port": 10853, "protocol": "dokodemo-door",
				"settings": map[string]any{"address": "1.1.1.1", "network": "tcp,udp", "port": 53},
			},
		},
		"outbounds": outbounds,
		"routing":   routing,
		"policy": map[string]any{
			"levels": map[string]any{
				"0": map[string]any{"connIdle": 300, "handshake": 4, "uplinkOnly": 1, "downlinkOnly": 1},
			},
			"system": map[string]any{"statsOutboundUplink": true, "statsOutboundDownlink": true},
		},
		"stats": map[string]any{},
	}
	if aggregate {
		doc["observatory"] = map[string]any{
			"subjectSelector":   prefixes,
			"probeUrl":          "https://www.gstatic.com/generate_204",
			"probeInterval":     "30s",
			"enableConcurrency": true,
		}
	}
	return doc
}

func renderXray(servers []renderedServer, fragment bool) ([]byte, error) {
	entries := buildNativeEntries(servers, "xray")
	if len(entries) == 0 {
		return nil, fmt.Errorf("no native variants available")
	}
	docs := make([]any, 0, len(entries)+1)
	for _, entry := range entries {
		remarks := entry.Tag
		if fragment {
			remarks += " F"
		}
		docs = append(docs, xrayCompleteConfig([]nativeEntry{entry}, remarks, false, fragment, servers))
	}
	aggregateRemarks := "H2MP Best Ping"
	if fragment {
		aggregateRemarks += " F"
	}
	docs = append(docs, xrayCompleteConfig(entries, aggregateRemarks, true, fragment, servers))
	data, err := json.MarshalIndent(docs, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// singBoxServerPorts returns the exact sing-box v1.14.11 server_ports list.
// sing-quic requires every entry to contain ":" (start:end); single ports are
// encoded as "N:N" and each normalized interval becomes its own list entry.
func singBoxServerPorts(s renderedServer) []string {
	if !s.hasHop() {
		return nil
	}
	intervals, err := domain.ParsePortSet(s.HopSet)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(intervals))
	for _, interval := range intervals {
		out = append(out, fmt.Sprintf("%d:%d", interval.Start, interval.End))
	}
	return out
}

func singBoxOutbound(entry nativeEntry, fragment bool) (map[string]any, error) {
	s := entry.Server
	v := entry.Variant
	tls := map[string]any{
		"enabled":         true,
		"server_name":     s.SNI,
		"record_fragment": fragment,
		"insecure":        false,
		"alpn":            append([]string(nil), s.ALPN...),
	}
	if s.Pin != "" {
		if !singBoxPinSupported(s) {
			return nil, fmt.Errorf("sing-box cannot map whole-certificate pin to SPKI SHA-256 for instance %s", s.Name)
		}
		tls["certificate_public_key_sha256"] = []string{s.CertPublicKeySHA256}
	}
	if s.ECHConfigList != "" {
		lines, err := echConfigPEMLines(s.ECHConfigList)
		if err != nil {
			return nil, fmt.Errorf("sing-box ECH config list invalid for instance %s", s.Name)
		}
		tls["ech"] = map[string]any{"enabled": true, "config": lines}
	}
	outbound := map[string]any{
		"type": "hysteria2", "tag": entry.Tag,
		"server": s.Host, "password": s.Auth, "tls": tls,
		"tcp_fast_open":   true,
		"domain_resolver": "dns-direct",
	}
	if v.Hop && s.hasHop() {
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
	return outbound, nil
}

func renderSingBoxFull(servers []renderedServer, fragment bool) ([]byte, error) {
	entries := buildNativeEntries(servers, "singbox")
	if len(entries) == 0 {
		return nil, fmt.Errorf("no native variants available")
	}
	tags := nativeTags(entries)
	outbounds := make([]any, 0, len(entries)+3)
	for _, entry := range entries {
		ob, err := singBoxOutbound(entry, fragment)
		if err != nil {
			return nil, err
		}
		outbounds = append(outbounds, ob)
	}
	selectorOptions := append([]string{"auto"}, tags...)
	selectorOptions = append(selectorOptions, "direct")
	outbounds = append(outbounds,
		map[string]any{
			"type": "selector", "tag": "select", "outbounds": selectorOptions, "default": "auto",
			"interrupt_exist_connections": false,
		},
		map[string]any{
			"type": "urltest", "tag": "auto", "outbounds": tags,
			"url": "https://www.gstatic.com/generate_204", "interval": "30s", "tolerance": 50,
			"interrupt_exist_connections": false,
		},
		map[string]any{"type": "direct", "tag": "direct", "domain_resolver": "dns-direct"},
	)
	doc := map[string]any{
		"log": map[string]any{"disabled": false, "level": "warn", "timestamp": true},
		"dns": map[string]any{
			"servers": []any{
				map[string]any{"type": "https", "server": "8.8.8.8", "detour": "select", "tag": "dns-remote"},
				map[string]any{"type": "udp", "server": "8.8.8.8", "tag": "dns-direct"},
			},
			"rules": []any{
				map[string]any{"clash_mode": "Direct", "server": "dns-direct"},
				map[string]any{"clash_mode": "Global", "server": "dns-remote"},
			},
			"strategy":          "ipv4_only",
			"independent_cache": true,
		},
		"inbounds": []any{
			map[string]any{
				"type": "tun", "tag": "tun-in", "address": []string{"172.19.0.1/28"}, "mtu": 9000,
				"auto_route": true, "strict_route": true, "stack": "mixed",
			},
			map[string]any{
				"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 2080,
			},
		},
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": []any{
				map[string]any{"ip_cidr": "172.19.0.2", "action": "hijack-dns"},
				map[string]any{"action": "sniff"},
				map[string]any{"protocol": "dns", "action": "hijack-dns"},
				map[string]any{"ip_is_private": true, "outbound": "direct"},
				map[string]any{"clash_mode": "Direct", "outbound": "direct"},
				map[string]any{"clash_mode": "Global", "outbound": "select"},
			},
			"auto_detect_interface": true,
			"final":                 "select",
		},
		"ntp": map[string]any{
			"enabled": true, "server": "time.cloudflare.com", "server_port": 123,
			"domain_resolver": "dns-direct", "interval": "30m", "write_to_system": false,
		},
		"experimental": map[string]any{
			"cache_file": map[string]any{"enabled": true, "store_fakeip": true},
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
	if s.ECHConfigList != "" {
		b.WriteString("    ech-opts:\n")
		b.WriteString("      enable: true\n")
		b.WriteString("      config: " + yamlString(s.ECHConfigList) + "\n")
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
	b.WriteString("  proxy-server-nameserver:\n")
	b.WriteString("    - system://\n")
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
