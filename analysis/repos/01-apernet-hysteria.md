# Technical Report #1 — `apernet/hysteria` (official Hysteria 2 core)

- Repository: `https://github.com/apernet/hysteria` (canonical redirect `HyNetworks/hysteria`), default branch `master`, HEAD inspected read-only from `repositories/apernet-hysteria`.
- Licence: MIT (`LICENSE.md`, `app/LICENSE.md`). Language: Go (multi-module workspace: `core`, `extras`, `app`).
- Role in study: authoritative engine and protocol definition. Everything the panels configure must ultimately be expressible in the server/client YAML parsed by `app/cmd/server.go` and `app/cmd/client.go`; anything a panel exposes beyond these fields is either injected via external files/processes or is not a core capability.
- Static inspection only. No binaries or scripts were executed.

## 1. High-level architecture

| Layer | Path | Responsibility |
|---|---|---|
| Protocol spec | `PROTOCOL.md` (153 lines) | Wire protocol (HTTP/3-based authentication, TCP/UDP request framing, UDP message framing). |
| Core server | `core/server/server.go`, `core/server/config.go`, `core/server/copy.go` | QUIC listener, HTTP/3 authentication handshake, TCP/UDP proxying, hooks, traffic accounting, masquerade fallback, stream stats. |
| Core client | `core/client/client.go`, `core/client/config.go`, `core/client/udp.go`, `core/client/reconnect.go` | QUIC client, stream open (`openStream`, `TCP`, `UDP`), reconnect wrapper. |
| Congestion | `core/internal/congestion/brutal/brutal.go`, `core/internal/congestion/bbr/`, `core/internal/congestion/utils.go` | Brutal fixed-bandwidth congestion control and BBR (with profiles); `NormalizeType` accepts only `bbr` (default) and `reno` at the QUIC layer, while `CongestionConfig` carries Brutal/BBR settings. |
| Extras libraries | `extras/auth`, `extras/outbounds`, `extras/obfs`, `extras/transport/udphop`, `extras/realm`, `extras/trafficlogger`, `extras/masq`, `extras/sniff`, `extras/utils` | Pluggable authenticators, outbounds/ACL engine, obfuscators, UDP port hopping, NAT traversal "realm", traffic stats HTTP API, TCP masquerade server, protocol sniffers. |
| CLI app | `app/cmd/*.go`, `app/internal/*`, `app/main.go` | `hysteria server`, `client`, `cert`, `share`, `acl`, `ping`, `speedtest`, `update`, `version` commands; config parsing via Viper/Mapstructure; system integration (firewall redirect, TUN, TProxy, mimic, QR). |
| Packaging | `Dockerfile`, `.github/workflows/*`, `app/pprof.go` | Multi-stage Docker build, CI (test/release/docker/autotag), optional pprof. |

## 2. Server execution flow

`runServer` (`app/cmd/server.go:1714`) reads YAML via Viper, unmarshals `serverConfig` (`app/cmd/server.go:74-96`), then `serverConfig.Config()` (`app/cmd/server.go:1682-1706`) runs fillers in this exact order: `fillConn → fillTLSConfig → fillQUICConfig → fillRequestHook → fillOutboundConfig → fillCongestionConfig → fillBandwidthConfig → fillIgnoreClientBandwidth → fillDisableUDP → fillUDPIdleTimeout → fillAuthenticator → fillEventLogger → fillTrafficLogger → fillMasqHandler`. `runServer` then optionally starts mimic (`mimic.Start`, `app/internal/mimic/mimic.go`), calls `server.NewServer(hyConfig)` (`core/server/server.go:49`), `Serve()`, and launches `runCheckUpdateServer` unless disabled.

`server.NewServer` validates config (`Config.fill`, `core/server/config.go:48-137`) and creates the QUIC listener/HTTP/3 server; `handleClient` (`core/server/server.go:124`) registers connections, `h3sHandler.ServeHTTP` (`:163`) implements the Hysteria authentication handshake (HTTP/3 POST to `https://hysteria/` with `Hysteria-Auth`, `Hysteria-CC-RX`, `Hysteria-Padding` headers, response status 233 on success per `PROTOCOL.md`), and `ProxyStreamHijacker` (`:247`) hands hijacked streams to `handleTCPRequest` (`:268`). UDP uses QUIC datagrams handled by `udpIOImpl` (`:381-443`). Masquerade fallback is served by `h3sHandler.masqHandler` (`:360`).

## 3. Capability extraction

Status vocabulary: **Fully implemented**, **Partially implemented**, **Documentation only**, **Placeholder/mock**, **Broken or deprecated**, **Unsupported by core**, **Not found**.

| Capability | Status | Evidence (path:line) | Notes |
|---|---|---|---|
| Hysteria2 server/client protocol | Fully implemented | `PROTOCOL.md`; `core/server/server.go:49-268`; `core/client/client.go:45-241` | HTTP/3 auth + TCP/UDP proxying; integration tests in `core/internal/integration_tests/`. |
| Server YAML config surface | Fully implemented | `app/cmd/server.go:74-96`, `:1682-1706` | `listen`, `realm`, `obfs`, `tls`, `acme`, `ech`, `quic`, `mimic`, `congestion`, `bandwidth`, `ignoreClientBandwidth`, `speedTest`, `disableUDP`, `udpIdleTimeout`, `auth`, `resolver`, `sniff`, `acl`, `outbounds`, `trafficStats`, `masquerade`. |
| Client YAML config surface | Fully implemented | `app/cmd/client.go:74-95` | Includes `server`, `auth`, `realm`, `transport`, `obfs`, `tls`, `quic`, `mimic`, `congestion`, `bandwidth`, `fastOpen`, `lazy`, `socks5`, `http`, `tcpForwarding`, `udpForwarding`, `tcpTProxy`, `udpTProxy`, `tcpRedirect`, `tun`. |
| Authentication: password | Fully implemented | `app/cmd/server.go:1480-1484`; `extras/auth/password.go:12-20` | Constant comparison, returns id `"nobody"`/empty semantics per implementation; single shared secret. |
| Authentication: userpass | Fully implemented | `app/cmd/server.go:1485-1489`; `extras/auth/userpass.go:18-48` | `user:pass` string, map lookup; auth id = username (used by ACL `auth.id` and traffic stats keys). |
| Authentication: HTTP callback | Fully implemented | `app/cmd/server.go:1490-1494`; `extras/auth/http.go:24-95` | POSTs `{addr, auth, tx}` to configured URL; supports `insecure` TLS; returns `{ok, id}`. This is the hook panels use for per-user traffic/expiry/kick. |
| Authentication: external command | Fully implemented | `app/cmd/server.go:1495-1499`; `extras/auth/command.go:14-30` | Executes configured command per auth attempt; output is auth id. Operational caution: process spawn per connection attempt. |
| Per-user traffic accounting (TrafficLogger interface) | Fully implemented | `core/server/config.go:269-296`; `core/server/copy.go:52,59`; `core/server/server.go:395,408` | `LogTraffic(id, tx, rx) bool`; returning `false` terminates the stream/datagram (kick mechanism). TCP counted in `copy.go`, UDP in `server.go`. |
| Built-in HTTP traffic-stats API | Fully implemented | `app/cmd/server.go:282-285`, `:1514-1520`; `extras/trafficlogger/http.go:21-135` | Endpoints: `GET /` info page, `GET /traffic[?clear=true]`, `POST /kick`, `GET /online`, `GET /dump/streams`. Optional `secret` checked as exact `Authorization` header (`http.go:103`). |
| Online state / stream tracing / kick | Fully implemented | `extras/trafficlogger/http.go:74-99` (`LogOnlineState`, `TraceStream`), `:110-135`; `core/server/config.go:242-267` (EventLogger) | In-memory only; lost on restart. |
| ACL: legacy syntax (file/inline) | Fully implemented | `app/cmd/server.go:251-254`; `app/cmd/acl.go:37-136`; `extras/outbounds/acl/parse.go`, `translate.go` | Legacy rules translated into expr rules (`translateLegacyACL`, `acl.go:184`). |
| ACL: expr-based rules | Fully implemented | `app/cmd/acl.go:26-35`, `:73-119`; `extras/outbounds/acl/expr_compile.go:21-135`, `expr_env.go:11-90`, `expr_funcs.go` | Fields `proto`, `dst.host/port/ipv4/ipv6`, `auth.id/auth.user`, `client.ip/client.port`; matchers for domain/suffix/geoip/geosite; `outbound`, optional `match`, optional `hijack`. LRU match cache keyed by proto/host/port/IP/auth/client. |
| ACL outbounds: direct, SOCKS5, HTTP | Fully implemented | `app/cmd/server.go:255-280`, `:1222-1377`; `extras/outbounds/ob_direct.go`, `ob_socks5.go`, `ob_http.go`, `acl.go:25-124` | `reject` outbound built into ACL engine (`acl.go:114-124`). Outbounds may be chained via ACL. |
| GeoIP/GeoSite loading | Fully implemented | `app/cmd/server.go:1379-1388`; `extras/outbounds/acl/v2geo/load.go`; `app/internal/utils/geoloader.go` | Requires external geo files or download; `geoUpdateInterval` config. |
| DNS resolver for outbound/ACL | Fully implemented | `app/cmd/server.go:205-249`, `:1390-1424`; `extras/outbounds/dns_standard.go`, `dns_https.go`, `dns_system.go`, `tinydoh/resolver.go` | Types: udp/tcp/tls/https/system; wraps outbound so DNS queries can also follow ACL/outbound routing. |
| Sniffing (TLS SNI / QUIC / HTTP?) | Fully implemented | `app/cmd/server.go:250-256`, `:1275-1296`; `extras/sniff/sniff.go`, `tls.go`, `quic.go` | Optional sniff to recover domain and optionally rewrite request domain (`rewriteDomain`), with port filters/timeouts. |
| TLS: local cert/key, SNI guard | Fully implemented | `app/cmd/server.go:124-129`, `:954-1050`; `app/internal/utils/certloader.go` | `sniGuard`: `dns-san` (default), `strict`, `disable`; optional `clientCA` for mTLS. |
| ACME (HTTP-01, TLS-ALPN-01, DNS-01) | Fully implemented | `app/cmd/server.go:135-168`, `:1050-1204`; imports `certmagic`/`lego` DNS providers | Type selection with legacy flags `disableHTTP`, `disableTLSALPN`, alt ports; DNS provider config map. |
| ECH (server key + client ECH config) | Fully implemented | `app/cmd/server.go:131-133`; `app/cmd/ech.go`; `app/internal/utils/ech.go`, `ech_generate.go` | Server `tls.ech.keyPath` (or ACME-managed); client `tls.ech`; tests `ech_test.go`, `ech_integration_test.go`. |
| QUIC tuning | Fully implemented | `app/cmd/server.go:170-179`, `:1206-1273`; `core/server/config.go:16-25` | Stream/connection receive windows, idle timeout, max incoming streams, PathMTU toggle, stateless reset. Client adds `keepAlivePeriod`, `disableChromeParrot`, socket options. |
| Congestion: Brutal + BBR/Reno | Fully implemented | `app/cmd/server.go:181-190`, `:1426-1458`; `core/internal/congestion/brutal/`, `bbr/`, `utils.go` | `bandwidth.up/down`, `disableLossCompensation`, `congestion.type`, `bbrProfile`; `ignoreClientBandwidth`. |
| Obfuscation: Salamander | Fully implemented | `app/cmd/server.go:108-116`, `:435-477`; `extras/obfs/salamander.go` | Shared password; wraps UDP PacketConn on both sides. |
| Obfuscation: Gecko | Fully implemented | `app/cmd/server.go:112-116`; `extras/obfs/gecko.go`, `gecko_frame.go` | Layered on Salamander; fragments/pads QUIC long-header packets; min/max packet size. |
| Server port hopping (UDP listen port ranges) | Fully implemented | `app/cmd/server.go:339-389`; `app/internal/firewall/firewall_linux.go`; `extras/utils/portunion.go` | `listen` accepts port union; sets up firewall redirect (nftables/iptables backend via `HYSTERIA_FIREWALL_BACKEND`) on Linux; non-Linux builds use `firewall_others.go`. |
| Client UDP port hopping | Fully implemented | `app/cmd/client.go:128-134`, `:247-317`; `extras/transport/udphop/addr.go`, `conn.go` | `transport.type: udp`, `hopInterval`, `minHopInterval`, `maxHopInterval`; `udphop` address syntax. |
| Realm (NAT traversal / hole punching) | Fully implemented | `app/cmd/server.go:98-106`, `:391-433`, `:479-540`; `app/cmd/realm_portmap.go`; `extras/realm/*.go` | STUN/punch/heartbeat/port mapping; both server (`listen` realm URL) and client (`realm` block) support. |
| Masquerade (404/file/proxy/string, TCP HTTP/HTTPS server) | Fully implemented | `app/cmd/server.go:287-334`, `:1618-1680`; `extras/masq/server.go` | `file` rejects CONNECT; `proxy` supports http/https/unix sockets, optional insecure TLS, `rewriteHost`, `xForwarded`; optional separate `listenHTTP`/`listenHTTPS` with `forceHTTPS`; status 233 reserved. |
| Speed test mode | Fully implemented | `app/cmd/server.go:88`; `app/cmd/speedtest.go`; `extras/outbounds/speedtest/*` | Server-side `speedTest: true`; CLI `speedtest` command. |
| Client proxy modes: SOCKS5, HTTP proxy | Fully implemented | `app/cmd/client.go:96-109`; `app/internal/socks5/server.go`; `app/internal/http/server.go` | HTTP proxy has Basic `Proxy-Authorization` support (`http/server.go:55-80`). |
| Client forwarding modes | Fully implemented | `app/cmd/client.go:110-121`; `app/internal/forwarding/tcp.go`, `udp.go` | TCP/UDP forwarding entries. |
| Client TProxy / Redirect / TUN | Fully implemented | `app/cmd/client.go:115-121`; `app/internal/tproxy/*`, `app/internal/redirect/*`, `app/internal/tun/server.go` | Linux-specific for TProxy/redirect (`*_others.go` stubs); TUN has platform checks. |
| Mimic (external traffic mimicry process) | Fully implemented | `app/cmd/client.go:90-100`, `:451-462`, `:1540-1590`; `app/internal/mimic/mimic.go`, `mimic_linux.go` | Launches external process; configurable interface/XDP mode/path/extraArgs. |
| Client connection modes (`lazy`, `fastOpen`) | Fully implemented | `app/cmd/client.go:91-93`, `:516-529` | `fastOpen` sets TCP fast open socket option; `lazy` defers connection until first use. |
| Share URI + QR | Fully implemented | `app/cmd/share.go:1-70`; `app/cmd/client.go:531-625` (`URI`, `parseURI`); `app/internal/utils/qr.go` | `hysteria share [--qr] [--notext]`; client accepts `hysteria2://` URI. |
| Self-signed cert generation | Fully implemented | `app/cmd/cert.go:34-200` | ECDSA P-256 self-signed cert, SAN parsing (DNS/IP), SHA-256 pin output, `--overwrite`; key file mode 0600, cert 0644. |
| Update checker | Partially implemented | `app/cmd/update.go`; `app/internal/utils/update.go:15-80` | Server checks `https://api.hy2.io/v1/update` directly; client routes update check through the Hysteria tunnel (`NewClientUpdateChecker`) to avoid censorship detection; no auto-install, just notification/CLI guidance. |
| ACL legacy translation / test CLI | Fully implemented | `app/cmd/acl.go:142-508` | `hysteria acl translate`, `hysteria acl test` (with `aclTestRecorder`, `aclTestProbe`). |
| Ping CLI | Fully implemented | `app/cmd/ping.go` | — |
| Management UI / multi-user DB / subscriptions / QR panel | Not found | — | Core intentionally has no persistent storage, no user database, no web admin UI, no subscription server, no multi-node orchestration. Traffic stats are in-memory only. |
| Built-in service installation (systemd/install script) | Not found | — | Core repo ships binary/Docker image only; installers live in third-party repos (#10–#18, Blitz, etc.). |
| Prometheus/metrics export | Not found | — | Only the simple JSON traffic logger and zap logs (`serverLogger`, `fillEventLogger` at `app/cmd/server.go:1509-1512`). |
| Webhooks/Telegram | Not found | — | Out of scope of core. |
| Backup/restore | Not found | — | Out of scope of core. |

## 4. Deep dives

### 4.1 Authentication and per-user accounting (the integration contract panels rely on)

- Interface: `Authenticator.Authenticate(addr net.Addr, auth string, tx uint64) (ok bool, id string)` (`core/server/config.go:237-240`).
- Interface: `TrafficLogger.LogTraffic(id string, tx, rx uint64) (ok bool)` (`core/server/config.go:269-271`). The `ok=false` return is the core's only native per-user kick signal: `copy.go:52/59` and `server.go:395/408` return the result; UDP path treats it as fatal for the session. `extras/trafficlogger/http.go:52-71` implements kick by deleting from `KickMap` and returning false on the next accounting call.
- HTTP authenticator request body: `{addr, auth, tx}` (`extras/auth/http.go:43-52`), response `{ok, id}` (`:49`). It uses a default `http.Client` with `Timeout`? Checked struct at `http.go:24-41`; supports `insecure` TLS skip verify. Panels implement an HTTP endpoint in Python/Node that returns `id=username` and tracks tx/rx or device limits.
- `id` returned by the authenticator becomes `AuthID` in `RequestInfo` and is what ACL `auth.id`/`auth.user` and the TrafficLogger key on. For `userpass`, `splitUserPass` (`extras/auth/userpass.go:44`) yields user id; for password auth, id is `"nobody"` in the traffic logger test (`core/internal/integration_tests/trafficlogger_test.go:71`) — i.e. no per-user identity.
- Security considerations: `PasswordAuthenticator` and `UserPassAuthenticator` are in-process static credentials; HTTP authenticator sends the plaintext `auth` credential to the configured URL over the network (TLS optional, `insecure` allowed); command authenticator spawns a process per attempt. The built-in traffic stats API compares `Authorization` with `!=` (non-constant-time, `http.go:103`) and is unauthenticated if `secret` is empty; it should be bound to loopback/firewalled.
- Reusability: this HTTP-auth + traffic-stats HTTP contract is directly reusable by a new platform as the core integration boundary, but a production platform should replace the built-in traffic stats server with its own `TrafficLogger`-equivalent accounting (or protect `/traffic` and `/kick` tightly) and should not rely on in-memory stats.

### 4.2 ACL engine

- Config forms: exactly one of `acl.file` (legacy), `acl.inline` (legacy), `acl.rules`, `acl.rulesFile` may be set (`app/cmd/acl.go:37-72`). Rule entries can be expr (`outbound`, `match`, `hijack`) or splice legacy rules (`legacy`, `legacyFile`) (`acl.go:26-35`).
- Expression environment (`extras/outbounds/acl/expr_env.go:11-90`): `proto` ("tcp"/"udp"), `dst.host`, `dst.port`, `dst.ipv4`, `dst.ipv6`, `auth.id`, `auth.user`, `client.ip`, `client.port`. Matcher functions (`expr_funcs.go:22-240`) include domain/suffix/geoip/geosite style one-argument matchers with AST-based usage analysis to avoid resolving unused fields and to build the cache key.
- Compilation and caching (`expr_compile.go:21-135`): first matching rule wins; returns outbound plus optional hijack IP; LRU cache of match results. `NewACLEngine` (`extras/outbounds/acl.go:36-43`) maps outbound names to implementations and wires reject outbound.
- Legacy ACL: `translateLegacyACL` (`app/cmd/acl.go:184-215`) converts old text rules to expr rules; `hysteria acl translate`/`acl test` CLI allows offline validation.
- Dependencies: `github.com/expr-lang/expr`, `hashicorp/golang-lru/v2`, geo loader (`v2geo` protobuf).
- Limitations: geo databases must be supplied/downloaded; no per-user rate limit inside ACL (rate limiting is congestion-level or external auth); no native load-balancing/health-check across outbounds (each named outbound is one direct/socks5/http); no domain resolution caching config exposed beyond resolver block.
- Security: `hijack` can redirect destinations (powerful, must be trusted admin config); proxy outbound with `insecure` TLS option; `geoUpdateInterval` implies network downloads by server process.
- Reusability: high as a reference for a routing/ACL model; a management platform can template `acl.rules` per node.

### 4.3 Obfuscation, port hopping, realm

- Salamander (`extras/obfs/salamander.go`): XOR/stream obfuscation of QUIC packets keyed by shared password; wire-compatible requirement between client and server.
- Gecko (`extras/obfs/gecko.go:11-80`, `gecko_frame.go`): wraps Salamander; only long-header (handshake) packets are fragmented/padded into random chunks with reassembly TTL 8s, max 4096 reassembly entries, 8 per source, buffer 2048, default packet range 512–1200. Server/client config `obfs.type: gecko` with password and min/max sizes.
- Server port hopping: `resolveServerListenAddr` accepts a port union; `firewall.SetupUDPPortRedirect` (`app/internal/firewall/firewall_linux.go:59-...`) programs nftables/iptables DNAT/redirect to the main listen port and returns cleanup. Backend overridable via `HYSTERIA_FIREWALL_BACKEND`; requires root/CAP_NET_ADMIN on Linux. Non-Linux has `firewall_others.go`.
- Client UDP hop: `udphop.ResolveUDPHopAddr` parses comma/range port lists (`extras/transport/udphop/addr.go`), `NewUDPHopPacketConn` switches server port at intervals (`app/cmd/client.go:278-317`); `hopInterval` default and `minHopInterval`/`maxHopInterval` randomisation.
- Realm (`extras/realm/`): NAT traversal using STUN discovery, registration/heartbeat with a realm server, hole-punching metadata exchange, port mapping (UPnP/NAT-PMP/PCP via `portmap.go`), punch engine and server-side punch. This is a newer core feature; panels do not yet expose it (see per-panel reports).
- Quality: well-factored, tested (`*_test.go` in obfs/realm/udphop/firewall, integration tests). Limitations: firewall redirect is Linux-only; realm depends on external realm service URL.

### 4.4 TLS / ACME / ECH

- TLS config: local cert/key with `LocalCertificateLoader` cache and `SNIGuard` (`dns-san`/`strict`/`disable`) plus optional `clientCA` for mTLS (`server.go:954-1050`). Client TLS: `sni`, `insecure`, `pinSHA256` (cert pinning), `ca`, mTLS `clientCertificate`/`clientKey`, `ech` (`client.go:153-161`, `:387-449`).
- ACME: certmagic with HTTP-01, TLS-ALPN-01 and DNS-01 providers; legacy flags kept for compatibility (`server.go:135-168`).
- ECH: server loads/generates HPKE key via `ech.keyPath`; client accepts ECH config string. `cert` command generates self-signed cert and prints sample pinSHA256 config.
- Security: `tls.insecure` disables verification (client); masquerade proxy `insecure` disables upstream TLS verification; `clientCA` enables mutual TLS; SNI guard defaults to `dns-san` (not strict) which allows handshakes for any name present in the cert SANs.

### 4.5 Masquerade

- Types: `404` default, `file` (static dir, rejects CONNECT), `proxy` (reverse proxy to http/https/unix socket, optional `rewriteHost`, `xForwarded`, `insecure`), `string` (content/headers/status code, 233 reserved) (`server.go:1618-1680`).
- Optional real TCP HTTP/HTTPS server on `listenHTTP`/`listenHTTPS` reusing the QUIC port for probe resistance; `forceHTTPS` redirects; HTTPS listener uses same cert and ECH keys. `extras/masq/server.go` implements the masquerade TCP server.
- Security: `proxy.insecure` disables upstream verification; proxy may be pointed at unix socket; separate TCP listeners expand attack surface and must be firewalled/managed.

### 4.6 Operations inside core

- Dockerfile: multi-stage Go build; runs `hysteria server` with config mount. CI workflows test/build/release/docker/autotag.
- Update check: `app/cmd/update.go` + `app/internal/utils/update.go`; server-side direct HTTPS to `api.hy2.io`; client-side proxied through Hysteria. No self-update binary replacement.
- Logging: zap structured logs (`logger` in `app/cmd/root.go`), event logger `serverLogger` (`fillEventLogger`), no log rotation in core.
- pprof: `app/pprof.go` optional.
- No systemd unit, no installer, no backup/restore, no monitoring exporter, no admin API beyond traffic stats.

## 5. Dependencies and build

- Go modules in `app/go.mod`, `core/go.mod`, `extras/go.mod` (workspace via `go.work`? check: repo root has `app`, `core`, `extras` each with go.mod; CI uses Go). External notable deps: `apernet/quic-go` fork, `certmagic`, `lego` DNS providers, `expr-lang/expr`, `hashicorp/golang-lru/v2`, `spf13/cobra`/`viper`, `zap`, `pion`? (not needed to enumerate fully).
- Platform-specific files use Go build tags (`_linux.go`, `_others.go`), so Windows builds stub out TProxy/redirect/firewall/mimic.

## 6. Security assessment (initial)

Strengths:
- Protocol-level auth over HTTP/3 with explicit 233 status and padding header for traffic shaping (`PROTOCOL.md`, `h3sHandler.ServeHTTP`).
- SNI guard, cert pinning, ECH, mTLS, obfuscation, port hopping all first-class.
- ACL engine is allow/route-based, **not deny-by-default**: `aclEngine.handle` (`extras/outbounds/acl.go:67-98`) returns `a.Default` when no rule matches, where `default` maps to `direct` if no explicit `default` outbound exists (`extras/outbounds/acl.go:45-64`). Operators who want deny-by-default must add an explicit `reject` rule as fallback.
- No shell invocation from config except `auth.command` (admin-controlled, documented) and firewall commands (admin-controlled, argument arrays built from parsed ports; `osCommandRunner` uses `exec.Command` without a shell).

Weaknesses / cautions:
- Built-in traffic stats API: secret compared non-constant-time; empty secret = open; exposes per-user traffic, online state, stream dump (addresses/auth IDs!) and kick endpoint. `GET /dump/streams` leaks requested/hooked addresses and auth IDs to anyone who can reach the listener. Must bind to loopback and/or set secret.
- `auth.command` spawns a process per authentication attempt — DoS risk if exposed to unauthenticated QUIC traffic (each connection triggers it).
- HTTP authenticator sends credentials in plaintext unless URL is HTTPS; `insecure` allowed.
- ACL `hijack` and masquerade proxy `insecure` are footguns but admin-controlled.
- Update check leaks version/platform to `api.hy2.io` from server (direct); client check intentionally proxied.
- No built-in rate limiting per auth attempt or per user.

## 7. Quality, maintainability, reusability

- Quality: high. Clear module split, many unit/integration tests (`core/internal/integration_tests/*`, `app/cmd/*_test.go`, `extras/*/*_test.go`), strong typing, explicit config validation errors with field names (`configError{Field: ...}`).
- Maintainability: active project, CI matrix, conventional Go layout. Config surface is large but documented in `PROTOCOL.md`/website.
- Reusability for our platform:
  - Use official binary unmodified as data plane.
  - Integrate through: HTTP auth callback (`auth.type: http`), server-side `trafficStats.listen` (or better, own traffic accounting via HTTP auth callback + `/traffic`), ACL rule generation, TLS/ACME/ECH fields, obfs/udphop/realm fields.
  - Avoid depending on in-memory traffic stats for billing; poll `/traffic?clear=true` or implement platform-side accounting via auth callback's `tx` and periodic `/traffic` pull, but be aware of crash data loss and kick semantics.
  - Do not expose `/dump/streams` or `/kick` beyond loopback/internal network.

## 8. Recommended approach for the platform

1. Treat `apernet/hysteria` binary as the node runtime; generate server YAML from a versioned schema that mirrors `serverConfig` (`app/cmd/server.go:74-96`) and validate with the binary's own `server` startup (or schema tests).
2. Use `auth.type: http` pointing at the panel's node-side agent or directly at the controller over a private link; return `id=username`; enforce expiry/device/concurrency there.
3. For traffic quotas/kick, use the `/traffic` + `/kick` contract only as a compatibility layer, or run a sidecar that owns accounting and returns `LogTraffic=false` (the built-in HTTP traffic logger already does this via `KickMap`).
4. Generate `acl.rules` (expr syntax) per plan; include explicit `reject` fallback where required.
5. Expose TLS/ACME/ECH, obfs (salamander/gecko), `listen` port unions, client `udphop`, masquerade, and (future) realm fields in node templates; mark realm as advanced/experimental in UI since no inspected panel supports it yet.
6. Pin core version per node and record config hash; do not modify core source (MIT allows reuse with attribution if needed, but unmodified binary is simpler).

## 9. Open questions

- Whether `trafficStats` `/traffic` counters reset semantics (`clear=true` returns and clears, `extras/trafficlogger/http.go:125-135`) fit billing accuracy; need design of durable accounting in Phase 5.
- Whether `realm` is considered stable for production in the pinned core version (check release notes/commits in Phase 5 if needed).
- `CongestionConfig.Type` at core level accepts only `bbr` (default) or `reno` (`core/internal/congestion/utils.go:16-27`); Brutal is configured via `BandwidthConfig` (need to confirm selection logic in `core/server` during Phase 3/5).
