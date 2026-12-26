# Advanced Parameters Research Report: Hysteria 2 Core, sing-box, Xray and Mihomo

Date: 2026-12-26  
Project: H2MP (`D:\Project\hy`)  
Scope: advanced Hysteria 2 parameters, per-core parameter inventories, cross-core compatibility, fragmentation/TLS tricks (including Starifly), newly discovered parameters, exact syntax/examples, ranges/defaults, and recommendations for H2MP automatic client variants.

No live VPS, production panel, subscriber account or real credential was contacted or used for this report. All examples use placeholders (`node.example.com`, `REDACTED`, `sub.example.com`).

---

## 0. Baseline, evidence and classification

### 0.1 Baseline versions

| Component | Baseline used for this report | Role in this report |
|---|---|---|
| Hysteria 2 Core / app | `v2.14.1` (`apernet/hysteria`, app + core + extras) | Reference server and client semantics; H2MP server runtime |
| sing-box | `v1.14.11` source and local validator, plus current official docs / 1.15 migration notes | Client and inbound Hysteria 2; version gates highlighted |
| Xray-core | `v26.12.22` source and local validator | Client Hysteria 2 transport; `finalmask`, TLS, `sockopt` |
| Mihomo | `v1.19.36` source and docs | Client Hysteria 2 and Mihomo Hysteria 2 inbound listener |
| Starifly NekoBox / NekoBox+ | App source (`starifly/NekoBoxForAndroid` main: `ConfigBuilder.kt`, `DataStore.kt`, `SingBoxOptions.java`) plus community reports for NekoBox+ modes (2026) | Android GUI-level fragmentation behavior; patched/legacy sing-box generator |

Important version caveat: official sing-box documentation currently reflects newer 1.15 behavior in several TLS fields (`fragment` as a string enum, `record_fragment` deprecated, `certificate_sha256` shown), while the pinned and validated H2MP client is **v1.14.11**, whose source uses boolean `tls.fragment` / `tls.record_fragment` and exposes `certificate_public_key_sha256` rather than `certificate_sha256`. The temporary `singbox-schema.json` used earlier was generated from a newer binary and must not be treated as v1.14.11 truth. All sing-box claims below are taken from the pinned v1.14.11 source unless marked “1.15+”.

### 0.2 Evidence labels

- **SRC** — confirmed in pinned core source/config structs.
- **DOC** — confirmed in official documentation.
- **VALIDATOR** — accepted by the actual core validator in earlier H2MP work (`xray run -test`, `sing-box check`, `mihomo -t`).
- **SECONDARY** — community report / fork UI behavior outside the pinned core sources, not fully source-audited in this task (Starifly’s base app generator/defaults are separately `[SRC]`).
- **NOT SUPPORTED** — feature/field does not exist in that core at the stated baseline.
- **UNVERIFIED** — runtime/data-plane or third-party GUI behavior not exercised.

### 0.3 Mandatory vs newly discovered parameters

The original mandatory scope covers the advanced parameter families in Sections 1–8:

1. protocol identity, ALPN and authentication;
2. QUIC transport parameters;
3. congestion control, Brutal, bandwidth and loss compensation;
4. Salamander/Gecko obfuscation;
5. fragmentation/TLS tricks (highest priority);
6. port hopping and Realm/NAT traversal;
7. TLS identity, fingerprint, ECH, pinning, CA/mTLS and verification;
8. socket/dialer/multiplexing/routing/server-side processing and import semantics.

Parameters found during this research that were **not** in that original mandatory list are marked **`[D]`** wherever they appear and are consolidated in Section 9. Parameters in the original families are marked **`[M]`** in the consolidated tables. Basic connection fields already implemented by H2MP (host, port, basic password/auth, basic TLS enabled, basic obfs type/password, simple BBR/Brutal variants) are not re-audited here except where their exact advanced semantics matter.

---

## 1. `[M]` Protocol identity, ALPN and authentication

### 1.1 Hysteria 2 authentication and identity

Hysteria 2 server YAML (`v2.14.1`) uses:

```yaml
listen: :443
auth:
  type: password        # password | userpass | http | command
  password: REDACTED
  # userpass:
  #   user1: pass1
  # http:
  #   url: https://auth.example.com/check
  #   insecure: false
  # command: /usr/local/bin/hysteria-auth
```

Details:

- **Hysteria Core server, `[SRC]`**: `auth.type` is required. Supported selectors: `password`, `userpass`, `http`, `command`. `userpass` is a map used with client auth `username:password`; HTTP auth sends `POST` JSON `{addr, auth, tx}` and expects HTTP 200 with `{ok, id}`; command auth runs the command with `addr`, `auth`, `tx` and treats exit code 0 + stdout ID as success.
- **Hysteria Core client, `[SRC]/[DOC]`**: `server`, `auth`, and TLS configuration are the core connection identity. For `userpass`, `auth` is the literal `username:password` string. For `password`, it is the shared password. For `http`/`command`, the same `auth` payload is sent to the backend.
- **Realm is not a substitute for Hysteria auth, `[DOC]`**: in Realm mode the realm token only authorizes rendezvous registration/introduction; the regular Hysteria auth/TLS handshake still applies.
- **sing-box, `[SRC]/[DOC]`**: outbound `type: "hysteria2"` uses top-level `password` (no `auth.type` selector). sing-box does not provide the official `userpass` alias; put `username:password` into `password`. Inbound uses `users: [{name, password}]`; `users` is required for authentication. `tls` is required (`C.ErrTLSRequired`).
- **Xray, `[SRC]/[DOC]`**: outbound identity is `protocol: "hysteria"`, `settings.version: 2`, `settings.address`, `settings.port`, `streamSettings.method: "hysteria"`, `streamSettings.hysteriaSettings.version: 2`, `streamSettings.hysteriaSettings.auth`, and `streamSettings.security: "tls"`. Xray Hysteria inbound (`protocol: "hysteria"`) supports `settings.users`/`clients` with `auth`; transport `hysteriaSettings` auth is overridden by `users`.
- **Mihomo, `[SRC]/[DOC]`**: client `type: hysteria2`, `password`; inbound listener `users` is a `username: password` map where the username is not used for authentication (only inbound rule matching). There is no `auth.type` selector.

### 1.2 ALPN and SNI requirements

| Core | ALPN behavior | SNI behavior | Compatibility note |
|---|---|---|---|
| Hysteria 2 Core | Hysteria 2 mimics HTTP/3; expected ALPN is `h3` for standard interop. Explicit `tls.sni` on client; server `tls.sniGuard`. | Client defaults SNI to the server hostname if `tls.sni` is omitted. Realm mode defaults to the realm hostname unless overridden. | ALPN mismatch with a server that enforces `h3` fails the handshake. |
| sing-box `[SRC]/[DOC]` | If TLS `alpn` is empty, sing-quic sets `["h3"]` for Hysteria2. Can be overridden explicitly. | Outbound `tls.server_name`; if empty, server address. Inbound `tls.alpn`, `tls.server_name`. | Do not assume generic `tls` defaults are Hysteria2-compatible; explicitly set `alpn: ["h3"]` if the server enforces it. |
| Xray `[SRC]/[DOC]` | TLS `tlsSettings.alpn` is explicit. Xray's generic TLS client default is `["h2","http/1.1"]`; Hysteria2 interop requires `["h3"]` (or the server's exact ALPN). | `tlsSettings.serverName`; if omitted, address is used when it is a domain. | H2MP must emit `["h3"]` for Hysteria2; using Xray's generic TLS ALPN default is wrong for Hysteria 2. |
| Mihomo `[SRC]/[DOC]` | Client `alpn` list; inbound listener defaults `alpn` to `h3` per docs. | Client `sni`; defaults to `server`. Inbound `alpn`, certificate/private-key. | Explicit `alpn: [h3]` is safest when not using the inbound default. |
| Starifly GUI | Uses its embedded sing-box/core behavior. | Per profile. | GUI fragmentation does not alter Hysteria2 ALPN requirements. |

### 1.3 Exact mandatory identity examples

Hysteria 2 client YAML minimum advanced identity:

```yaml
server: node.example.com:443
auth: REDACTED
tls:
  sni: node.example.com
  insecure: false
```

sing-box Hysteria2 outbound minimum:

```json
{
  "type": "hysteria2",
  "tag": "hy2",
  "server": "node.example.com",
  "server_port": 443,
  "password": "REDACTED",
  "tls": {
    "enabled": true,
    "server_name": "node.example.com",
    "alpn": ["h3"],
    "insecure": false
  }
}
```

Xray Hysteria2 outbound minimum:

```json
{
  "tag": "hy2",
  "protocol": "hysteria",
  "settings": {
    "version": 2,
    "address": "node.example.com",
    "port": 443
  },
  "streamSettings": {
    "method": "hysteria",
    "security": "tls",
    "tlsSettings": {
      "serverName": "node.example.com",
      "alpn": ["h3"]
    },
    "hysteriaSettings": {
      "version": 2,
      "auth": "REDACTED"
    }
  }
}
```

Mihomo Hysteria2 minimum:

```yaml
proxies:
  - name: hy2
    type: hysteria2
    server: node.example.com
    port: 443
    password: REDACTED
    sni: node.example.com
    alpn:
      - h3
    skip-cert-verify: false
```

---

## 2. `[M]` QUIC transport parameters

Hysteria 2 transport is UDP/QUIC. These parameters are local QUIC transport tuning, not protocol-level authentication or obfuscation.

### 2.1 Exact fields and defaults

| Parameter purpose | Hysteria 2 Core (`v2.14.1`) | sing-box (`v1.14.11`) | Xray (`v26.12.22`) | Mihomo (`v1.19.36`) |
|---|---|---|---|---|
| Stream receive window | `quic.initStreamReceiveWindow`, `quic.maxStreamReceiveWindow`; defaults both `8388608` (8 MiB); min `16384`, `[SRC]` | `stream_receive_window` (memory bytes, e.g. `"8 MiB"`); when set, sing-quic sets **both** initial and max stream window to that value. Default both 8 MiB, `[SRC]` | `finalmask.quicParams.initStreamReceiveWindow`, `maxStreamReceiveWindow`; defaults 8 MiB; nonzero must be >= 16384, `[SRC]` | `initial-stream-receive-window`, `max-stream-receive-window`; adapter passes values through to QUIC config; docs example uses `8388608` / `8388608`. `[SRC]/[DOC]` |
| Connection receive window | `quic.initConnReceiveWindow`, `quic.maxConnReceiveWindow`; defaults both `20971520` (20 MiB); min `16384`, `[SRC]` | `connection_receive_window`; when set, sets both initial and max connection window. Default 20 MiB, `[SRC]` | `initConnectionReceiveWindow`, `maxConnectionReceiveWindow`; defaults 20 MiB; nonzero >= 16384, `[SRC]` | `initial-connection-receive-window`, `max-connection-receive-window`; pass-through; docs example `20971520`. `[SRC]/[DOC]` |
| Max idle timeout | `quic.maxIdleTimeout`; default `30s`; client/server range `4s–120s`, `[SRC]` | `idle_timeout` duration string; Hysteria2 default `30s` from sing-quic, `[SRC]` | `quicParams.maxIdleTimeout` (seconds); default `30`; range `4–120`, `[SRC]` | Client: no general idle-timeout field in `Hysteria2Option` (only QUIC window fields and `handshake-timeout`); inbound `max-idle-time` seconds. `[SRC]` |
| Keepalive period | Client `quic.keepAlivePeriod`; default `10s`; range `2s–60s`; server has no keepalive field, `[SRC]` | `keep_alive_period`; default `10s` from sing-quic, `[SRC]` | `quicParams.keepAlivePeriod` seconds; nonzero range `2–60`. Default is **0 / disabled** in Xray source (the 10s default is commented out), `[SRC]` | Not exposed in Mihomo Hysteria2 client option struct, `[SRC]` |
| Max incoming streams | Server `quic.maxIncomingStreams`; default `1024`; min `8`; client has no field, `[SRC]` | `max_concurrent_streams`; sets `MaxIncomingStreams` when > 0; sing-quic server base default is `1 << 60`, `[SRC]` | Server-only `quicParams.maxIncomingStreams`; nonzero >= 8; Xray Hysteria server defaults to 1024, `[SRC]` | Not exposed for Hysteria2; `[SRC]` |
| Initial QUIC packet size | Not exposed; QUIC/Chrome defaults, `[SRC]` | `initial_packet_size` integer; only applied when > 0; `[SRC]` | Not exposed in `quicParams`, `[SRC]` | Not exposed; `udp-mtu` is Hysteria UDP datagram payload MTU, not QUIC Initial packet size, `[SRC]` |
| Disable Path MTU Discovery | Client/server `quic.disablePathMTUDiscovery` bool, default false; sing-quic/Hysteria may force-disable on unsupported OS, `[SRC]` | `disable_path_mtu_discovery` bool, default false; sing-quic base forces true outside Windows/Linux/Android/macOS, `[SRC]` | `quicParams.disablePathMTUDiscovery` bool, default false; Xray Hysteria dialer also forces true on other OS (`linux/windows/darwin` allowed), `[SRC]` | Not exposed for Hysteria2; `[SRC]` |
| Disable GSO | No direct user field; `mimic.enabled` forces DisableGSO internally, `[SRC]` | No Hysteria2/QUIC field in v1.14.11, `[SRC]` | `quicParams.disableGSO` bool, default false, `[SRC]` | Not exposed, `[SRC]` |
| Disable Chrome QUIC parrot | Client `quic.disableChromeParrot` bool, default false (parrot on), `[SRC]` | `disable_chrome_parrot` bool, default false (parrot on), `[SRC]` | `quicParams.disableChromeParrot` bool, default false (parrot on for Hysteria client), `[SRC]` | No `disable-chrome-parrot` field in `Hysteria2Option` (`v1.19.36`), `[SRC]` |
| Disable stateless reset | Server `quic.disableStatelessReset` bool, default false, `[SRC]` | No field, `[SRC]` | `quicParams.disableStatelessReset` bool, default false, `[SRC]` | Not exposed for Hysteria2, `[SRC]` |
| UDP relay idle timeout | Server `udpIdleTimeout`; default `60s`; range `2s–600s`, `[SRC]` | Inbound generic `udp_timeout` (seconds integer or duration); default **5m** in sing-box `C.UDPTimeout`, `[SRC]` | `hysteriaSettings.udpIdleTimeout` seconds; default `60`; range `2–600`, `[SRC]/[DOC]` | Inbound uses sing-box-style default timeout internally; no Hysteria2-specific field, `[SRC]` |
| Disable UDP forwarding | Server `disableUDP` bool, default false, `[SRC]` | Outbound `network`: omit `udp` to set `UDPDisabled: true`; no inbound disable-UDP field in `Hysteria2InboundOptions`, `[SRC]` | No equivalent Hysteria2 `disableUDP` field, `[SRC]` | Not exposed for Hysteria2 client; inbound has no disable-UDP field, `[SRC]` |
| Max UDP datagram frame size / application UDP MTU | Fixed by protocol/QUIC; internal fragment limits apply, `[SRC]` | Not separately exposed; QUIC datagram automatic fragmentation used, `[SRC]` | Fixed internally; `MaxDatagramFrameSize` constant in Hysteria transport, `[SRC]` | Client `udp-mtu` (default `1197 = 1200 - 3`), inbound also `udp-mtu`; `[SRC]` |

### 2.2 Ranges, compatibility and defaults that matter

1. **Hysteria Core window ratio**: docs recommend keeping stream:connection receive window ratio at 2:5 (8 MiB : 20 MiB). H2MP should not auto-tune these.
2. **sing-box collision of initial/max fields**: Hysteria2 sing-box has only `stream_receive_window` and `connection_receive_window`; setting one sets both initial and max to the same number. It cannot express asymmetric initial/max values through its Hysteria2 config. This is a real cross-core semantic difference from Hysteria/Xray/Mihomo.
3. **Xray keepalive default differs**: Hysteria client and sing-box default keepalive to 10s; Xray source leaves `KeepAlivePeriod` at 0 and only applies it when set. Cross-core configs that silently omit it will not have identical liveness behavior.
4. **Mihomo window defaults**: the adapter passes zero values to the QUIC config when omitted; the docs example lists 8 MiB/20 MiB but does not prove zero-value defaults. H2MP should emit explicit window values only if parity is required and justified; otherwise keep defaults.
5. **Chrome parrot caveat**: Hysteria and sing-box docs both warn that Chrome parroting is incompatible with Ed25519 server certificates (Chrome does not advertise Ed25519). Use ECDSA/RSA certificates (ACME certificates are unaffected). Disabling parrot changes handshake fingerprints and should not be a default automatic variant.
6. **Chrome parrot overrides**: sing-box docs state that when parrot is enabled, `idle_timeout` is fixed at 30s, `max_concurrent_streams` and `initial_packet_size` are replaced by Chrome values, and receive windows start at Chrome's initial values before growing to configured maximums. Hysteria docs note the same for idle timeout and initial receive windows. Do not expect custom QUIC values to be fully honored while parrot is on.
7. **UDP timeout mismatch**: official Hysteria server default is 60s; sing-box Hysteria2 inbound generic default is 5m; Xray Hysteria transport default is 60s. For parity, explicitly set `udp_timeout: "60s"` if using a sing-box inbound.
8. **Mihomo `udp-mtu`**: default 1197 bytes (`1200 - 3`, matching QUIC max datagram payload minus DatagramFrame overhead). Setting it very low increases fragmentation overhead; setting it above path capacity causes loss; it is not a general DPI bypass knob.

### 2.3 Exact examples

Hysteria client/server QUIC block:

```yaml
quic:
  initStreamReceiveWindow: 8388608
  maxStreamReceiveWindow: 8388608
  initConnReceiveWindow: 20971520
  maxConnReceiveWindow: 20971520
  maxIdleTimeout: 30s
  keepAlivePeriod: 10s       # client only in Hysteria Core
  disablePathMTUDiscovery: false
  disableChromeParrot: false # client only
  # server-only:
  # maxIncomingStreams: 1024
  # disableStatelessReset: false
```

sing-box outbound QUIC fields (flat in the outbound object):

```json
{
  "type": "hysteria2",
  "tag": "hy2",
  "server": "node.example.com",
  "server_port": 443,
  "password": "REDACTED",
  "idle_timeout": "30s",
  "keep_alive_period": "10s",
  "stream_receive_window": "8 MiB",
  "connection_receive_window": "20 MiB",
  "disable_path_mtu_discovery": false,
  "disable_chrome_parrot": false,
  "tls": { "enabled": true, "server_name": "node.example.com", "alpn": ["h3"] }
}
```

Xray `quicParams`:

```json
{
  "finalmask": {
    "quicParams": {
      "congestion": "bbr",
      "bbrProfile": "standard",
      "initStreamReceiveWindow": 8388608,
      "maxStreamReceiveWindow": 8388608,
      "initConnectionReceiveWindow": 20971520,
      "maxConnectionReceiveWindow": 20971520,
      "maxIdleTimeout": 30,
      "keepAlivePeriod": 10,
      "disablePathMTUDiscovery": false,
      "disableChromeParrot": false,
      "disableGSO": false
    }
  }
}
```

Mihomo client QUIC tuning:

```yaml
proxies:
  - name: hy2
    type: hysteria2
    server: node.example.com
    port: 443
    password: REDACTED
    udp-mtu: 1197
    handshake-timeout: 30
    initial-stream-receive-window: 8388608
    max-stream-receive-window: 8388608
    initial-connection-receive-window: 20971520
    max-connection-receive-window: 20971520
    sni: node.example.com
    alpn: [h3]
```

### 2.4 H2MP automatic-variant recommendation for QUIC parameters

**Do not auto-vary** QUIC windows, idle timeout, keepalive, initial packet size, streams, PMTUD, GSO, stateless reset, Chrome parrot, or UDP MTU. Emit only protocol-required values and documented defaults; a single optional “compatibility” variant with `disable_chrome_parrot` cannot be justified without live data-plane evidence, and Ed25519 certs must be rejected/warned separately if parrot is enabled. Keep server/client QUIC defaults aligned with the Hysteria server defaults where the client cannot query them.

---

## 3. `[M]` Congestion control, Brutal, bandwidth and loss compensation

### 3.1 Hysteria 2 Core semantics

Hysteria `v2.14.1` has two transport controllers: **Brutal** for a direction when bandwidth hints negotiate, otherwise local non-Brutal **BBR** or **Reno**.

Server YAML:

```yaml
congestion:
  type: bbr              # bbr (default) | reno
  bbrProfile: standard   # standard (default) | conservative | aggressive
bandwidth:
  up: 1 gbps             # optional server max upload; also acts as client download cap
  down: 1 gbps           # optional server max download; also acts as client upload cap
  disableLossCompensation: false
ignoreClientBandwidth: false
```

Client YAML:

```yaml
congestion:
  type: bbr
  bbrProfile: standard
bandwidth:
  up: 100 mbps
  down: 200 mbps
  disableLossCompensation: false
```

Exact rules from source/docs:

- **Types, `[SRC]`**: `bbr` (default) and `reno`. Invalid type is rejected.
- **BBR profiles, `[SRC]`**: `standard` (default), `conservative`, `aggressive`; case-insensitive normalized to lowercase.
- **Local semantics**: `congestion` is local to each endpoint and is not negotiated. Use it when a direction is not Brutal.
- **Brutal selection**: if server `ignoreClientBandwidth` is true -> both sides ignore client bandwidth hints and use local non-Brutal congestion. Otherwise if client has bandwidth values for a direction -> Brutal is used with `min(client value, server limit if set)`. If client has no bandwidth value for a direction -> that endpoint uses local non-Brutal controller.
- **Server bandwidth limits only cap Brutal** at the time of writing; they do not limit BBR/Reno. Server `up`/`down` direction is opposite the client's `down`/`up`.
- **Minimum server bandwidth**: nonzero `MaxTx` / `MaxRx` must be at least `65536` bytes/s (`[SRC]` server Config). The Hysteria app parser supports integer bytes/s or strings; string units are case-insensitive integer-only: `b`, `bps`, `k`/`kb`/`kbps`, `m`/`mb`/`mbps`, `g`/`gb`/`gbps`, `t`/`tb`/`tbps` (decimal 1000 multipliers, bits converted to bytes via /8). Floats such as `5.4 mbps` and unit-less strings are rejected by the official Hysteria app parser (`[SRC]`).
- **Loss compensation, `[SRC]`**: local to the sending endpoint; when enabled (default), Brutal increases sending rate slightly under loss to maintain target rate. `disableLossCompensation: true` sends at exactly configured rate. It may help or worsen congestion; local endpoint only.
- **Direction caveat**: values are per direction. H2MP’s existing map uses server upload = client download and vice versa.
- **`ignoreClientBandwidth`**: server-only; no client field can force it.

### 3.2 sing-box Hysteria2

Fields:

- Outbound: `up_mbps` / `down_mbps` (integers, Mbps), `bbr_profile` (`standard` default, `conservative`, `aggressive`), `brutal_debug` bool.
- Inbound: `up_mbps` / `down_mbps` (integers; docs say “not limited if empty” and conflict with `ignore_client_bandwidth`), `ignore_client_bandwidth` bool, `bbr_profile`, `brutal_debug`.

Semantics:

- If outbound `up_mbps` and/or `down_mbps` are omitted, sing-quic sends 0 for that direction. With no Brutal rate negotiated, the connection uses BBR profile (`standard` default). To force BBR instead of Brutal, omit both `up_mbps` and `down_mbps`.
- sing-box has **no Reno selector** for Hysteria2. `NOT SUPPORTED (sing-box Hysteria2)`.
- `brutal_debug` logs Brutal debug information; not for production automatic variants.
- The numeric `Mbps` conversion is exactly `125000` bytes/s per Mbps in sing-quic (`MbpsToBps`), i.e. decimal Mbps.
- Inbound docs warn `up_mbps`/`down_mbps` conflict with `ignore_client_bandwidth`; do not emit both.

Example:

```json
{
  "type": "hysteria2",
  "tag": "hy2-brutal",
  "server": "node.example.com",
  "server_port": 443,
  "password": "REDACTED",
  "up_mbps": 100,
  "down_mbps": 200,
  "bbr_profile": "standard",
  "tls": { "enabled": true, "server_name": "node.example.com", "alpn": ["h3"] }
}
```

### 3.3 Xray Hysteria 2

Fields live under `streamSettings.finalmask.quicParams`:

```json
{
  "congestion": "brutal",        // reno | bbr | brutal | force-brutal; Hysteria default is brutal
  "bbrProfile": "standard",      // conservative | standard | aggressive; default standard
  "brutalUp": "100 mbps",
  "brutalDown": "200 mbps",
  "brutalDisableLossCompensation": false,
  "debug": false
}
```

Exact Xray v26.12.22 source behavior:

- `congestion` accepts `""`, `brutal`, `reno`, `bbr`, `force-brutal`; unknown is rejected. Docs say Hysteria defaults to `brutal`; XHTTP H3/MASQUE default to `bbr`. `force-brutal` requires a non-zero `brutalUp` and ignores peer negotiation.
- `bbrProfile` allowed `standard`/`conservative`/`aggressive`; empty becomes `standard`.
- `brutalUp`/`brutalDown` type `Bandwidth` string. Source accepts case-insensitive numeric with unit `""|b|bps|k|kb|kbps|m|mb|mbps|g|gb|gbps|t|tb|tbps`, decimal parsing supports floats, and divides by 8; plain number without unit is interpreted as **bps** (then /8 to bytes/s). Source validates nonzero values `>= 65536` **bytes/s** (`BrutalUp must be at least 65536 bytes per second`). The official Xray docs paragraph says “must not be lower than 65535 bps”; that documentation text is inconsistent with v26.12.22 source, which checks converted bytes/s. H2MP should emit `"100 mbps"` style strings and apply >= 64 KiB/s floor.
- `brutalDisableLossCompensation` bool is Xray’s per-endpoint loss-compensation switch.
- `debug` sets process-wide env `HYSTERIA_BBR_DEBUG` / `HYSTERIA_BRUTAL_DEBUG` in config build; do not enable in auto variants.
- **Reno is available in Xray** (`congestion: "reno"`), unlike sing-box/Mihomo Hysteria2.
- Xray Hysteria 2 server-side bandwidth limits are not configured via a Hysteria server YAML; Xray’s Hysteria transport is a client implementation in this context (and its inbound server feature set does not expose the official Hysteria bandwidth/ignore controls). `NOT SUPPORTED (Xray Hysteria inbound)` for `ignoreClientBandwidth`/`bandwidth.up/down` parity.

### 3.4 Mihomo Hysteria2

Client fields:

- `up` / `down`: strings; Brutal rate control; unit default Mbps if omitted. Parsed by `utils.StringToBps`:
  - plain integer -> Mbps (e.g. `"100"` = 100 Mbps = 12,500,000 B/s);
  - regex `^(\d+)\s*([KMGT]?)([Bb])ps$` (case-sensitive suffix pattern): `Mbps` = megabits/s, `MBps` = megabytes/s; K/M/G/T use 1000 multipliers; bits divide by 8. Invalid or zero returns 0.
  - No decimals; `"5.5 Mbps"` is invalid. H2MP already emits `"N Mbps"` strings.
- `bbr-profile`: `standard` (default), `conservative`, `aggressive`.
- `cwnd`: initial congestion window (source passes `cwnd`; zero -> 32 packets in `SetCongestionController`). It is a packet count, not bytes. Advanced tuning only; not recommended in auto variants.
- `bbr-profile` is applied via `common.SetCongestionController(quicConn, "bbr", cwnd, bbrProfile)`.

Semantics and limitations:

- Omitted/empty `up`/`down` -> 0 BPS; Mihomo’s Hysteria2 library uses BBR fallback when no Brutal rate is active.
- No Reno selector in Mihomo Hysteria2 `NOT SUPPORTED`. No `disable-loss-compensation` field in `Hysteria2Option` `[SRC]`; H2MP cannot express Xray/Hysteria’s per-endpoint loss-compensation flag in Mihomo Hysteria2. `[NOT SUPPORTED]`.
- Inbound listener supports `up`/`down` (Mbps by default via `utils.StringToBps`), `ignore-client-bandwidth`, `bbr-profile`, `cwnd`, `udp-mtu`; `ignore-client-bandwidth` forces traditional BBR per docs.

Example:

```yaml
proxies:
  - name: hy2
    type: hysteria2
    server: node.example.com
    port: 443
    password: REDACTED
    up: "100 Mbps"
    down: "200 Mbps"
    bbr-profile: standard
    sni: node.example.com
    alpn: [h3]
```

### 3.5 Cross-core congestion matrix

| Capability | Hysteria 2 Core | sing-box Hysteria2 | Xray Hysteria2 | Mihomo Hysteria2 |
|---|---|---|---|---|
| BBR | Yes (`congestion.type: bbr`) | Yes (default when Brutal rate absent) | Yes (`finalmask.quicParams.congestion: bbr`) | Yes (default when `up`/`down` absent) |
| BBR profiles | standard / conservative / aggressive | standard / conservative / aggressive | standard / conservative / aggressive | standard / conservative / aggressive |
| Reno | Yes (`type: reno`) | **NOT SUPPORTED** | Yes (`congestion: reno`) | **NOT SUPPORTED** |
| Brutal | Yes (`bandwidth.up/down`, client and server) | Yes (`up_mbps`/`down_mbps`; client and inbound) | Yes (`brutalUp`/`brutalDown`; client) | Yes (`up`/`down`; client and inbound) |
| `force-brutal` | No separate field; Brutal negotiated | No | Yes (client, requires `brutalUp`) | No |
| Loss compensation toggle | `bandwidth.disableLossCompensation` | Not exposed | `brutalDisableLossCompensation` | **NOT SUPPORTED** for Hysteria2 |
| `ignoreClientBandwidth` | Server `ignoreClientBandwidth` | Client cannot force; inbound `ignore_client_bandwidth` | Inbound server parity **NOT SUPPORTED** | Client cannot force; inbound `ignore-client-bandwidth` |
| Server `bandwidth` limits | Server `bandwidth.up/down` | Inbound `up_mbps`/`down_mbps` | Hysteria inbound parity **NOT SUPPORTED** | Inbound `up`/`down` |
| Debug logs | Via env (`HYSTERIA_BBR_DEBUG`/`HYSTERIA_BRUTAL_DEBUG`) not YAML? app has no debug field | `brutal_debug` | `quicParams.debug` | No `brutal-debug` field |

### 3.6 H2MP automatic-variant recommendation

H2MP’s existing curated variants are aligned with the cores:

- Always emit BBR `standard`, `conservative`, `aggressive` for Xray, sing-box and Mihomo.
- Emit Xray Reno fallback (only Xray exposes it).
- Emit Brutal only when an access-profile template supplies both explicit Mbps values **and** the server is not configured with `ignore_client_bandwidth`; never guess rates.
- Emit port-hopping BBR standard only when the instance has an active hopping profile with exact range + interval.
- Do not emit `force-brutal`, `cwnd`, `brutal_debug`, or custom BBR debug in automatic variants.
- Preserve server limits/ignore policy in diagnostics; do not emit a Brutal variant when `ignoreClientBandwidth` is true.
- Note that H2MP cannot express `disableLossCompensation` for Mihomo; if exact parity is required, either omit Mihomo from that advanced variant or label the limitation.

---

## 4. `[M]` Obfuscation: Salamander and Gecko

### 4.1 Protocol behavior

- **Salamander, `[SRC]/[DOC]`**: per-packet XOR with `BLAKE2b-256(PSK || random 8-byte salt)`, salt prepended on wire. Length-preserving plus 8 bytes salt. Password minimum is 4 bytes in Hysteria Core and Xray (`smPSKMinLen = 4`); empty/invalid passwords fail. All packets are scrambled, so the server is no longer valid HTTP/3/standard QUIC when enabled.
- **Gecko, `[SRC]/[DOC]`**: experimental layer built on Salamander. It fragments QUIC **long-header** (handshake) packets into 2–8 chunks (random), pads each chunk with random bytes so the on-wire frame stays within configured `minPacketSize..maxPacketSize`, adds a 5-byte Gecko frame header after Salamander decryption, and reassembles chunks (reassembly TTL 8s, caps 4096 global / 8 per source). Short-header packets pass through Salamander unchanged. Minimum packet size default 512, maximum default 1200, maximum allowed 2048, min must be >0 and <= max; password is required (and underlying Salamander requires >=4 bytes). Gecko is **not** TCP/TLS ClientHello fragmentation; it is QUIC long-header datagram obfuscation.
- Because Gecko fragments and pads datagrams, it adds handshake overhead and may interact with path MTU/channel loss; experimental status should be shown in UI/help.

### 4.2 Exact fields by core

| Core | Salamander syntax | Gecko syntax | Validation/defaults | Notes |
|---|---|---|---|---|
| Hysteria 2 Core server/client `[SRC]/[DOC]` | `obfs: {type: salamander, salamander: {password: REDACTED}}` | `obfs: {type: gecko, gecko: {password: REDACTED, minPacketSize: 512, maxPacketSize: 1200}}` | Password required; Salamander >=4 bytes; Gecko min default 512, max default 1200, `max <= 2048`, `min <= max` | Server and client must use same type/password; Gecko bounds should match for predictable shape (protocol reassembly does not require equal bounds? Docs say password identical; H2MP server stores bounds and emits them to clients) |
| sing-box client/inbound `[SRC]/[DOC]` | `"obfs": {"type":"salamander","password":"REDACTED"}` | `"obfs": {"type":"gecko","password":"REDACTED","min_packet_size":512,"max_packet_size":1200}` | Defaults 512/1200; sing-quic enforces min>0, min<=max, max<=2048 | `obfs.password` required. Empty obfs disables. Field names are snake_case; unlike Hysteria YAML. |
| Xray client `[SRC]` | `finalmask.udp: [{type:"salamander", settings:{password:"REDACTED"}}]` | same mask with non-empty range: `settings: {password:"REDACTED", packetSize:"512-1200"}` | `packetSize` is `Int32Range` string like `"min-max"`; source validates From>0, To<=2048 (and From<=To via normalize); empty/To<=0 means plain Salamander | Weird key name: `packetSize` not `min/max`; no separate `type: gecko`; non-empty `packetSize` activates `GeckoConfig`. Password min 4 bytes enforced by Salamander constructor. |
| Mihomo client/inbound `[SRC]/[DOC]` | `obfs: salamander`, `obfs-password: REDACTED` | `obfs: gecko`, `obfs-password: REDACTED`, `obfs-min-packet-size: 512`, `obfs-max-packet-size: 1200` | Defaults 512/1200; max 2048; password required; unknown obfs rejected | Docs client lists both; inbound docs currently say only salamander, but `v1.19.36` source (`listener/inbound/hysteria2.go` / `sing_hysteria2/server.go`) accepts gecko and passes bounds. Trust source, note docs drift. |
| Starifly GUI | Not applicable as protocol field | Not applicable | N/A | GUI fragmentation is not Salamander/Gecko. |

### 4.3 Exact examples

Hysteria YAML:

```yaml
obfs:
  type: gecko
  gecko:
    password: REDACTED
    minPacketSize: 512
    maxPacketSize: 1200
```

sing-box JSON:

```json
{
  "obfs": {
    "type": "gecko",
    "password": "REDACTED",
    "min_packet_size": 512,
    "max_packet_size": 1200
  }
}
```

Xray finalmask:

```json
{
  "finalmask": {
    "udp": [
      {
        "type": "salamander",
        "settings": {
          "password": "REDACTED",
          "packetSize": "512-1200"
        }
      }
    ]
  }
}
```

Mihomo YAML:

```yaml
obfs: gecko
obfs-password: REDACTED
obfs-min-packet-size: 512
obfs-max-packet-size: 1200
```

### 4.4 Compatibility and H2MP recommendation

- **Required match**: If H2MP server has `obfs.type: salamander` or `gecko`, every automatic client variant must use the same type/password. Never emit a no-obfuscation variant for an obfuscated server.
- **Gecko bounds**: emit server-configured `min/max` to all native clients (Xray `packetSize`, sing-box `min_packet_size/max_packet_size`, Mihomo `obfs-min/max-packet-size`). Legacy URI cannot encode these bounds; the URI defaults to 512/1200 and is only safe when server uses defaults or client GUI allows manual override.
- **URI**: Hysteria official URI supports `obfs=gecko`/`obfs-password`, not Gecko bounds; this is a known legacy-format limitation.
- **No TCP/TLS fragment variant substitution**: Gecko does not replace TLS ClientHello fragmentation and vice versa.
- **Automatic variants**: include Gecko automatically whenever the instance server uses Gecko; no extra “Gecko aggressive/conservative” variants; bounds are server-authoritative.

---

## 5. `[M]` Fragmentation and TLS tricks (highest priority)

### 5.1 Executive finding

**Hysteria 2 runs over UDP/QUIC, not TCP/TLS-over-TCP.** Therefore:

1. **Xray `finalmask.tcp.fragment`** does not apply to Hysteria2/QUIC traffic. Adding it to a Hysteria2 outbound is inert for that outbound.
2. **sing-box `tls.fragment` / `tls.record_fragment`** (v1.14.11) and 1.15 `tls.fragment: "segment"|"disorder"|"record"` are TLS-over-TCP stream options. Official sing-box docs state “Only ECH is supported in QUIC.” They do not fragment Hysteria2/TUIC QUIC handshakes.
3. **Starifly GUI fragmentation** is an application/generator-level feature, not a Hysteria2 TLS field. Source in `starifly/NekoBoxForAndroid` (`ConfigBuilder.kt`/`DataStore.kt`) injects a direct outbound tagged `fragment` with a legacy `fragment: {length, interval}` map and sets `detour: fragment` on TLS-enabled outbounds; defaults are `length: 100-200`, `interval: 10-20`, disabled unless `enableTLSFragment` is on. The fragment handler acts on TLS-over-TCP ClientHello, not Hysteria2 QUIC/UDP. Community reports for NekoBox+ say Starifly/Exclave apply only to TLS-based protocols and are not for Hysteria/TUIC/QUIC; ByeDPI is separately suggested for other protocols.
4. **The only protocol-native handshake fragmentation in Hysteria 2 is Gecko** (QUIC long-header datagrams split into 2–8 padded chunks), and it is experimental, UDP-level, server/client matched. It is not TCP/TLS ClientHello fragmentation.
5. **Hysteria 2 also has internal UDP relay message fragmentation** (`FragUDPMessage`), splitting Hysteria UDP messages larger than max payload into up to 255 fragments. It is internal transport behavior, not user-configurable, and not DPI handshake fragmentation.
6. **H2MP’s current `xray-fragment` and `singbox-full-fragment` aliases set TCP/TLS fragment fields on a Hysteria2 outbound.** At the pinned cores these fields are either ignored or ineffective for QUIC. They must not be advertised as working Hysteria2 DPI bypass. If retained for format/import compatibility, label them clearly as non-effective for Hysteria2 and do not auto-select them.

### 5.2 Xray TCP/TLS fragmentation (`finalmask.tcp`)

Exact structure from v26.12.22 source/docs:

```json
{
  "streamSettings": {
    "finalmask": {
      "tcp": [
        {
          "type": "fragment",
          "settings": {
            "packets": "tlshello",
            "length": "5-40",
            "delay": "1-2",
            "maxSplit": 0
          }
        }
      ]
    }
  }
}
```

Field details:

- `packets`: `"tlshello"` (TLS handshake slicing) or numeric range `"1-3"` (TCP stream slicing applied to the nth write operations of the client); empty string means fragment all writes? Source `case ""` sets `PacketsFrom=0, PacketsTo=0`, and the writer only skips when `PacketsFrom != 0`; docs say empty cuts every write. Numeric range `from=0` is rejected if parsed numeric; `packets: "1-3"` is valid. `"tlshello"` checks first write content type 22 and only splices the first TLS record/write.
- `length` / `lengths`: `Int32Range` (numeric or string `"min-max"`, reversed swapped by parser); byte length per fragment. The last entry's min must be non-zero; `length` alone is equivalent to one entry; intermediate entries may be 0 (can cause idle/invalid behavior; avoid). `length`/`lengths` are required (zero last min causes error).
- `delay` / `delays`: `Int32Range` milliseconds; per-fragment delay. With `tlshello` and delay 0, fragments are sent in one write and may coalesce into one TCP packet up to MSS/MTU; a nonzero delay is what forces separate scheduling/segments in practice.
- `maxSplit`: `Int32Range` maximum number of splits per packet; 0 means unlimited.
- `proxy-protocol`, `filter`, `header-custom`, `sudoku`, `xmc` are other TCP masks; none are TLS ClientHello fragmentation for QUIC.
- **Applicability**: `finalmask.tcp` is only used for TCP transports (RAW/WS/XHTTP TCP/etc.). Hysteria transport is UDP/QUIC; Xray Hysteria dialer calls `FinalMask.DialUDP`. Therefore `xray-fragment` on Hysteria2 is **not effective**.
- **Recommended H2MP behavior for Hysteria2**: remove `finalmask.tcp.fragment` from Hysteria2 fragment output, or keep format URL only with an explicit “TCP/TLS only; inert for Hysteria2” warning. Do not count it as an automatic DPI-bypass variant. For future Xray TCP/TLS protocols, a community-style default `packets: "tlshello"`, `length: "5-40"` (or 100–200), `delay: "1-2"` (or 10–20 ms) is reasonable, but always label it heuristic and test against the actual network.

### 5.3 sing-box TLS fragmentation

#### v1.14.11 (pinned H2MP baseline, `[SRC]`)

```json
{
  "tls": {
    "enabled": true,
    "server_name": "node.example.com",
    "fragment": false,
    "fragment_fallback_delay": "500ms",
    "record_fragment": false
  }
}
```

- `fragment` (bool): wraps the TLS connection with sing-box `tlsfragment.Conn`; splits the first TLS ClientHello into multiple TCP segments at a random cut inside the first SNI label; sends each segment and waits for TCP ACK (or fallback delay) before the next. Only client-side TLS over TCP.
- `fragment_fallback_delay`: only relevant when `fragment` is true and ACK detection falls back; default `500ms`.
- `record_fragment` (bool): re-wraps ClientHello into multiple TLS records; no ACK wait or length/interval controls; can be combined with `fragment` for debugging, but docs recommend disabling `fragment` when record fragmentation works because segment mode degrades performance.
- Both are **unsupported** with `engine: apple` and `engine: windows` (`common/tls/system_client.go` returns error).
- There are **no user-facing fragment length or interval numeric knobs** in sing-box (unlike Xray/Starifly). The split point is randomized in SNI label boundaries, and timing is ACK-driven/fallback delay.
- Route rule option `route-options` action has `tls_fragment` / `tls_record_fragment` / `tls_fragment_fallback_delay` booleans (v1.14.11) for per-rule effect; not useful for Hysteria2/QUIC.

#### 1.15+ (documented migration, not baseline)

- `fragment` changes to string enum `segment` | `disorder` | `record`.
- `record_fragment` and boolean `fragment`/`tls_fragment`/`tls_record_fragment` are deprecated, removal planned 1.17.0.
- `disorder` fragments TLS handshake into multiple TCP segments with out-of-order delivery; source check requires a direct TCP connection (`TLS disorder requires a direct TCP connection`); not applicable to QUIC.
- H2MP must either keep emitting v1.14.11 boolean `record_fragment` for its pinned client, or add version-gated rendering when it moves to 1.15+. Do not emit string enum to a 1.14.11 client.

#### Hysteria2/QUIC conclusion

`tls.fragment` and `tls.record_fragment` **do not apply to Hysteria2** in sing-box: Hysteria2 TLS is inside QUIC; sing-box docs state only ECH is supported in QUIC. H2MP’s `singbox-full-fragment` sets `record_fragment: true` on Hysteria2 outbounds; that field is ineffective for Hysteria2 and should not be marketed as fragmentation protection. If H2MP later uses sing-box for a TCP/TLS protocol (e.g. VLESS/Trojan), then `record_fragment` or `fragment` is appropriate.

### 5.4 Starifly / NekoBox GUI fragmentation

Starifly is an Android NekoBox fork (NekoBoxF / NekoBox by Starifly), not a standard core JSON field.

**Source-confirmed app-generator behavior (`starifly/NekoBoxForAndroid` main, `[SRC]`):**

- `DataStore.kt` defaults:
  - `enableTLSFragment` = `false`;
  - `fragmentLength` = `"100-200"`;
  - `fragmentInterval` = `"10-20"`.
- `ConfigBuilder.kt` defines `TAG_FRAGMENT = "fragment"` and, when `enableTLSFragment` is true, appends:
  - a synthetic `direct` outbound tagged `fragment` whose internal map carries `fragment: {length: DataStore.fragmentLength, interval: DataStore.fragmentInterval}` (`SingBoxOptions.Fragment` has exactly `length` and `interval` string fields; `[SRC]`);
  - for each outbound with `tls.enabled == true` under `needGlobal`, `detour = "fragment"` so the TLS/TCP connection to the proxy server uses the fragment direct outbound as its dialer;
  - for external-plugin profiles that need a local dokodemo-door mapping, a route rule with `network: ["tcp"]`, matching inbound tag, `outbound: "fragment"`.
- This is a **patched/legacy sing-box direct-outbound `fragment` map**, not sing-box v1.14.11’s current `tls.fragment`/`tls.record_fragment` booleans and not Xray `finalmask.tcp.fragment`. The `libcore/go.mod` replaces sing-box with a local fork (`../../sing-box`), so the generated app map depends on that fork’s compatibility; it is not portable to stock upstream sing-box v1.14.11.
- Because the fragment handler operates on TCP/TLS ClientHello (length bytes / interval ms), it does not splice Hysteria2’s QUIC/UDP TLS handshake. Even though the generator attaches `detour` to any `tls.enabled` outbound map, Hysteria2’s transport is UDP/QUIC and community guidance for NekoBox+ explicitly says Starifly/Exclave are for TLS-based protocols and not Hysteria/TUIC/QUIC; live Hysteria2 behavior with this detour was not tested and is not a reason to treat it as QUIC fragmentation.

**Secondary/UI notes (NekoBox+ fork, not in base Starifly source):**

- NekoBox+ (based on Starifly; e.g. `1.4.2-39`) exposes “traffic fragmentation” with four modes: **off, starifly, Exclave, ByeDPI**.
- Community guidance says Starifly and Exclave apply only to TLS-based protocols; for other protocols (including Hysteria2/TUIC/QUIC) use ByeDPI rather than Starifly/Exclave.
- Starifly is described by community users as a relatively rough/random ClientHello fragmentation implementation; Exclave is described as closer to TLS-record/SNI-aware splitting; ByeDPI is a separate local/network DPI-bypass tool rather than TLS ClientHello splitting.
- Starifly GUI settings cannot be encoded into H2MP Xray/sing-box/Mihomo subscriptions; users must toggle them in the GUI. Do not claim they fragment Hysteria2 QUIC traffic.

### 5.5 Hysteria 2 internal UDP fragmentation vs obfuscation vs DPI fragmentation

Distinct mechanisms:

| Mechanism | Layer | Configurable? | Effect | Works for Hysteria2? |
|---|---|---|---|---|
| Hysteria `FragUDPMessage` (`core/internal/frag`) | Hysteria UDP relay message (inside QUIC datagrams) | No | Splits a too-large Hysteria UDP message into up to 255 fragments (`FragID`/`FragCount` uint8); internal fragmentation/reassembly | Yes, internal; unrelated to handshake DPI |
| Gecko | Hysteria obfs over QUIC UDP datagrams | Yes (password, min/max packet sizes; chunks count fixed 2–8 random) | Splits QUIC long-header handshake packets into padded chunks; short headers unchanged | Yes, protocol-native handshake shape obfuscation; experimental |
| Hysteria + Gecko + `obfs` on client/server | Same | Yes | Scrambles all packets and pads/fragments handshake; incompatible with plain HTTP/3 | Yes |
| Xray `finalmask.tcp.fragment` | TCP stream / TLS record | Yes (packets, length(s), delay(s), maxSplit) | Splits TCP writes / TLS ClientHello | **No** for Hysteria2/QUIC |
| sing-box `tls.fragment`/`record_fragment` | TLS over TCP stream | Yes (bool/fallback; 1.15 enum) | Splits TLS ClientHello segments/records | **No** for Hysteria2/QUIC |
| Starifly/Exclave/ByeDPI | Android GUI / local stack | GUI only | TLS ClientHello split or separate DPI bypass | Starifly/Exclave only TLS-based; not Hysteria2; ByeDPI separate |
| sing-box dial `udp_fragment` | IP/UDP fragmentation/detection workaround | Yes bool | Generic UDP fragmentation option, not TLS/QUIC handshake shaping | Not a substitute for Gecko/TLS fragment; avoid for Hysteria2 automatic variants |

### 5.6 Fragmentation recommendations for H2MP

1. **Do not claim TCP/TLS fragment benefits for Hysteria2.** Add explicit UI/help text: Hysteria2 is QUIC/UDP; Xray `finalmask.tcp` and sing-box TLS fragmentation do not apply. The true Hysteria2 handshake-shape options are Gecko and (external/client-side) client network tricks, not Xray/sing-box fragment flags.
2. **Do not auto-select fragment URLs.** Treat `xray-fragment` / `singbox-full-fragment` as deprecated/inert for Hysteria2 unless H2MP later adds TCP/TLS-based protocols. If the user explicitly requires the URLs to remain importable, keep them only as compatibility aliases with correct content type and an inert-but-valid config; never mark them “recommended” or “DPI bypass”.
3. **Prefer Gecko auto variant when server uses Gecko**; do not add an extra “fragment” variant for it. Keep exact server min/max bounds.
4. **Never use fragment knobs to weaken TLS** (no `insecure`, no changing SNI, no plaintext).
5. **Future TCP/TLS protocols**: apply Xray `finalmask.tcp.fragment` and sing-box `tls.record_fragment`/`fragment` only to TCP/TLS transports; version-gate sing-box 1.14 vs 1.15 syntax; avoid both segment and record simultaneously in production defaults; test against real network and expect AEAD/TLS middlebox limitations (e.g. HelloRetryRequest/ECH/TCP reassembly DPI not solved by fragment alone).
6. **Starifly documentation**: state GUI-only, modes, defaults, TLS-only scope, and that Hysteria2 users should use Gecko (server-matched) instead; do not promise Starifly works for Hysteria2.

---

## 6. `[M]` Port hopping and Realm / NAT traversal

### 6.1 Hysteria 2 Core port hopping

Client multi-port address syntax (`[DOC]`):

```yaml
server: node.example.com:1234,5678,9012
# or
server: node.example.com:20000-50000
# or mixed
server: node.example.com:1234,5000-6000,7044,8000-9000
```

Interval:

```yaml
transport:
  type: udp
  udp:
    hopInterval: 30s          # fixed; default 30s; >= 5s
    # OR
    # minHopInterval: 15s     # both required; >= 5s
    # maxHopInterval: 45s     # >= min
```

- Cannot set both `hopInterval` and `minHopInterval`/`maxHopInterval`; if random, both min and max must be set (`[SRC]`).
- Server Linux built-in range: `listen: :20000-50000` uses first port and sets up nftables/iptables redirects for the range; requires `nft` or `iptables`/`ip6tables` and privileges (`root` or `CAP_NET_ADMIN`) `[DOC]`. H2MP helper handles firewall redirect for its managed server deployments.
- `mimic` cannot be used with port hopping `[SRC]/[DOC]`.
- Port hopping does not help if UDP is blocked/throttled as a protocol; it targets per-port UDP blocking/throttling.

### 6.2 Other cores' port hopping syntax

| Core | Syntax | Interval rules/defaults | Server requirement |
|---|---|---|---|
| sing-box `[SRC]` | `"server_ports": ["20000:50000"]` (list of `start:end` strings; `server_port` ignored/conflicts) | `hop_interval` default `30s`; `hop_interval_max` optional; sing-quic requires min >= 5s, both set if max used, min <= max | Firewall/NAT must redirect whole range to server listener; H2MP helper required for its managed range |
| Xray `[SRC]/[DOC]` | `finalmask.udp` mask `type:"udphop"` with `settings:{mode:"intervalremote", interval:"30-30", remoteIPs:["203.0.113.10"], remotePorts:"20000-50000"}`; `settings.port` remains base port | `interval` seconds range; min 5; default 30–30; `intervallocal` supports WireGuard, Hysteria, xhttp-h3; `intervalremote`/`perconnremote` require firewall redirect | Server firewall/NAT must accept all ports and redirect; `remoteIPs` required for remote modes if not inherited |
| Mihomo `[SRC]/[DOC]` | `ports: "20000-50000"` (or `"443,5000-6000"` style port ranges); `port` ignored when `ports` present; `hop-interval: 30` or `"15-30"` (one range; seconds) | `hop-interval` default 30; source clamps start to min 5; if end < start, end=start; writes range string supported | Server range redirect required |
| Hysteria 2 Core `[SRC]/[DOC]` | Port range/list in `server` address | Fixed 30s default min 5s; random min/max both >=5s | Linux built-in range or external firewall redirect |

Xray docs currently show `finalmask.quicParams.udpHop` in a sample, but pinned `v26.12.22` source does **not** have a `udpHop` field in `QuicParamsConfig`; the supported pinned-source path is the separate `finalmask.udp` mask `type:"udphop"`. H2MP already uses the source-validated `udp` mask. Note this docs/source drift.

### 6.3 Realm / NAT traversal

#### Common concept and URI

Realm is peer-to-peer UDP hole punching. Server registers a realm with a rendezvous service; client asks rendezvous to introduce; both STUN-discover public UDP addresses and punch; after punch, normal Hysteria QUIC/TLS/auth runs directly. Rendezvous does not relay traffic.

URI syntax (`[DOC]`):

```text
realm://<token>@<rendezvous-host>[:port]/<realm-name>
```

- `realm://` = HTTPS (default port 443); `realm+http://` = plain HTTP (default 80, dev only).
- Optional query `stun=<host:port>` (repeatable; overrides `realm.stunServers`) and `lport=<1-65535>` (bind local UDP source port).
- Public `realm.hy2.io` exists with a public token documented upstream, but it is best-effort and user realm names can be probed/guessable; prefer self-hosted rendezvous with private token. H2MP must not embed a public/private token in reports or automatic configs unless explicitly configured.

#### Hysteria 2 Core Realm tunables (`v2.14.1`)

Server and client YAML blocks:

```yaml
listen: realm://REDACTED@realm.example.com/your-realm   # server, replaces UDP listen
# or client:
server: realm://REDACTED@realm.example.com/your-realm

realm:
  stunServers:
    - stun.nextcloud.com:3478
    - stun.sip.us:3478
    - global.stun.twilio.com:3478
  stunTimeout: 5s          # docs example; source default when unset is 4s
  punchTimeout: 5s         # docs example; source default when unset is 10s
  heartbeatInterval: 30s   # server; docs example; source default is session TTL/2 or 15s fallback
  insecure: false
  ipMode: dual             # dual (default) | v4 | v6
  portMapping:
    enabled: false
    timeout: 10s           # source default 10s
    lifetime: 10m          # source default 10m
```

Source-confirmed details:

- Built-in STUN list exactly: `stun.nextcloud.com:3478`, `stun.sip.us:3478`, `global.stun.twilio.com:3478`.
- `realm.stunTimeout` source default 4s; `realm.punchTimeout` source default 10s; `portMapping.timeout` 10s; `portMapping.lifetime` 10m. The official docs examples show 5s/5s and 30s heartbeat as example values, not necessarily compile-time defaults (`[SRC]/[DOC]`).
- Server `heartbeatInterval`: if unset/0, uses session TTL/2; fallback 15s if TTL unknown (`[SRC]`). Xray Realm source uses default 15s heartbeat too.
- `ipMode`: `dual` default, `v4`, `v6`; invalid rejected; affects STUN resolution/NAT traversal and peer filtering.
- `insecure`: disables TLS verification of rendezvous HTTPS only; dev only. Do not enable in production.
- `portMapping`: UPnP/NAT-PMP UDP mapping; failures non-fatal (continues with STUN addresses). Requires IPv4 in sing-box; practical requirement in Hysteria too (IPv6 port mapping not meaningful).
- NAT compatibility: public/Full cone works broadly; symmetric random NAT generally fails unless other side is public/full-cone; predictable symmetric relies on multiple STUN servers/port pattern; fall back to public-IP VPS when NAT is restrictive.
- TLS in Realm: client has no DNS name; use self-signed cert + `pinSHA256` (with `insecure: true` or a matching CA/`sniGuard` caveat), real CA cert + `tls.sni`, or cert matching rendezvous hostname. Self-signed certs without pin/CA fail. Official docs mention `hysteria cert` output and `sniGuard: disable` caveat for generated certs.

#### sing-box Realm (`v1.14.11`, `[SRC]/[DOC]`)

Outbound:

```json
{
  "type": "hysteria2",
  "tag": "hy2-realm",
  "password": "REDACTED",
  "realm": {
    "server_url": "https://realm.example.com",
    "token": "REDACTED",
    "realm_id": "my-realm",
    "stun_servers": ["stun.nextcloud.com:3478"],
    "ip_version": 0,
    "port_mapping": {
      "enabled": false,
      "timeout": "10s",
      "lifetime": "10m"
    },
    "http_client": {}
  },
  "tls": { "enabled": true, "server_name": "node.example.com", "alpn": ["h3"] }
}
```

- Conflicts with `server`, `server_port`, `server_ports` (error). TLS SNI defaults to host portion of `realm.server_url`; set `tls.server_name` to match the actual Hysteria server certificate.
- `realm.server_url` required; `realm.realm_id` required (server pattern `^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`, 1–64 chars); `realm.stun_servers` required; `token` optional depending on rendezvous.
- `realm.ip_version`: `0`/`4`/`6`; `port_mapping.timeout` default 10s, `lifetime` 10m; `ip_version: 6` conflicts with port mapping.
- `realm.http_client` uses standard sing-box HTTP Client options; can use detour/proxy etc.
- Inbound Realm: same fields plus `stun_domain_resolver`, plus realm service configuration (`users: [{name, token, max_realms}]`) when running a rendezvous service; source enforces realm name regex, max pending attempts 16, max addresses 8, request body 4 KiB, connect response timeout 10s, session TTL 1m; SSE reconnect backoff 1s–30s. `[SRC]`
- `realm` outbound is mutually exclusive with `server_ports` (source error: `realm and port hopping are mutually exclusive`).

#### Xray Realm (`v26.12.22`, `[SRC]/[DOC]`)

As a UDP mask:

```json
{
  "finalmask": {
    "udp": [
      {
        "type": "realm",
        "settings": {
          "url": "realm://REDACTED@realm.example.com/your-realm",
          "stunServers": ["stun.nextcloud.com:3478"],
          "tlsConfig": {},
          "ipMode": "dual",
          "portMapping": { "enabled": false, "timeout": 10, "lifetime": 600 }
        }
      }
    ]
  }
}
```

- `url` scheme `realm://` (HTTPS) or `realm+http://`; token is userinfo, host default 443/80, path is realm ID; token and ID required. `[SRC]`
- `ipMode`: `dual`/`v4`/`v6`; `portMapping` units are **seconds** (`timeout`/`lifetime`; defaults 10s/600s from realm PortMapper).
- Source defaults: STUN timeout 4s, punch timeout 10s, punch interval 100ms, heartbeat 15s (or TTL/2); Xray does not expose punch/STUN timeout knobs in `finalmask.realm` settings.
- `tlsConfig` is Xray `TLSObject` for rendezvous HTTPS; same pinning/CA rules as Section 7. For Hysteria2 TLS outer connection, use `streamSettings.tlsSettings` as usual.
- Xray `realm` is an outer UDP mask (client and server capable? source has server conn), not a separate outbound protocol.

#### Mihomo Realm (`v1.19.36`, `[SRC]/[DOC]`)

Client `realm-opts`:

```yaml
realm-opts:
  enable: true
  server-url: https://realm.example.com
  token: REDACTED
  realm-id: my-realm
  stun-servers:
    - stun.nextcloud.com:3478
  # TLS options for the rendezvous server-url:
  sni: realm.example.com
  skip-cert-verify: false
  name-cert-verify: realm.example.com
  fingerprint: ""        # full certificate SHA-256 hex if pinning
  certificate: ""        # mTLS cert or CA info per TLS field
  private-key: ""
  alpn: [h3]
```

- `enable` must be manually true; server-url/token/realm-id/stun-servers. Client struct only exposes TLS options (`sni`, `skip-cert-verify`, `name-cert-verify`, `fingerprint`, `certificate`, `private-key`, `alpn`). It does **not** expose `ip-version`, `port-mapping`, STUN timeout, punch timeout or heartbeat tuning in v1.19.36 `[SRC]`. Do not emit unsupported Mihomo fields.
- Inbound listener `realm-opts` additionally has `proxy` (HTTP proxy used to connect to `server-url`); inbound `enable`, server-url/token/realm-id/stun-servers etc. `[SRC]`
- Client `realm` conflicts conceptually with server/port/ports; avoid combining. If enabled, source uses `realm.Options` with no server address/ports passed; do not emit `ports` with realm.

### 6.4 Realm/hopping compatibility matrix

| Feature | Hysteria Core | sing-box | Xray | Mihomo |
|---|---|---|---|---|
| Port list/range syntax | `host:port1,port2-range` in server address | `server_ports: ["start:end"]` | `finalmask.udp` `udphop` mask + base port | `ports: "range/list"` |
| Hop interval min | 5s | 5s (`NewHopConn`) | 5s (`udphop` Build + conn) | 5s (source clamp) |
| Hop default | 30s | 30s | 30–30s | 30s |
| Random hop interval | `minHopInterval`+`maxHopInterval` | `hop_interval`+`hop_interval_max` | `interval` range | `hop-interval: "a-b"` |
| Realm URI | `server`/`listen` URI | `realm.server_url`, `realm_id` | `finalmask.udp` `realm` URL | `realm-opts.server-url/realm-id` |
| Realm STUN/punch tuning | Yes (`stunServers`, `stunTimeout`, `punchTimeout`, `heartbeatInterval`) | STUN list; no STUN/punch timeout knobs (internal defaults); port mapping knobs | STUN list; port mapping knobs; internal timeout defaults | STUN list; no IP version/port mapping/timeout knobs |
| Realm port mapping | `portMapping.{enabled,timeout,lifetime}` | `port_mapping.{enabled,timeout,lifetime}` | `portMapping.{enabled,timeout,lifetime}` seconds | **NOT SUPPORTED** in client option |
| Realm + hopping | Do not combine; Realm uses dynamic UDP path | Explicitly rejected | Avoid combining; use as separate UDP masks only if intentional | **NOT SUPPORTED**/not exposed for client combination |
| Server-side rendezvous service | External `hysteria-realm-server` | sing-box built-in realm service (`users`, TLS, HTTP2) | Client/server realm mask; no separate service config | Inbound/listener realm registration; `hysteria2-realm` listener service exists (`users`, `max-realms`) |

### 6.5 H2MP recommendation

- Port hopping is already implemented only when active H2MP hopping profile exists; keep exact range and interval per core (Xray remotePorts, sing-box `server_ports` with colon, Mihomo `ports` with hyphen, Hysteria URI range).
- Do not invent hop intervals or ranges; minimum is 5s in all four; random interval must be explicit and valid.
- Realm is **not** part of H2MP’s current Hysteria server managed mode (H2MP server listens on a configured UDP address/range). Do not generate automatic Realm client variants until H2MP supports registering its server to a rendezvous and stores token/realm ID securely. If added later, implement end-to-end server/client config, validation, secret handling, and NAT/STUN/port-mapping diagnostics; do not put public rendezvous tokens in generated configs unless explicitly configured.

---

## 7. `[M]` TLS identity, fingerprint, ECH, pinning, CA/mTLS and verification

### 7.1 Cross-core TLS fields

| Feature | Hysteria 2 Core | sing-box v1.14.11 | Xray v26.12.22 | Mihomo v1.19.36 |
|---|---|---|---|---|
| SNI | `tls.sni`; default server hostname | `tls.server_name`; `disable_sni` bool | `tlsSettings.serverName`; empty uses address if domain | `sni` (or `servername` generic); defaults `server` |
| ALPN | expected `h3` | `tls.alpn`; default h3 set by sing-quic if empty | `tlsSettings.alpn`; generic default h2/http1.1; set h3 for Hysteria2 | `alpn: [h3]`; inbound default h3 docs |
| Verify peer | `tls.insecure` bool false; `tls.ca` CA PEM path; `tls.pinSHA256`; `tls.clientCertificate`/`clientKey` mTLS | `tls.insecure` false; `certificate`/`certificate_path` trusted CA; `certificate_public_key_sha256` (base64 SPKI); `client_certificate`/`client_key` mTLS; `handshake_timeout` default 15s | `tlsSettings.useSystemCA` false; `disableSystemRoot` false; `certificates` list; `pinnedPeerCertSha256`; `verifyPeerCertByName`; `enableSessionResumption` false; **`allowInsecure` removed/errors in v26.12.22** | `skip-cert-verify` false; `fingerprint` full cert SHA-256 hex (leaf or CA chain); `name-cert-verify`; `certificate`/`private-key` mTLS |
| TLS versions | not app-exposed (Go TLS defaults; QUIC uses TLS 1.3) | `min_version`/`max_version`: `1.0`–`1.3`; default 1.2–1.3 | `minVersion`/`maxVersion`: `1.0`–`1.3` | Generic TLS fields not all exposed on Hysteria2; no min/max versions in Hysteria2 option |
| Cipher suites | not exposed in Hysteria app YAML | `cipher_suites` list (TLS1.0–1.2 only; TLS1.3 not configurable) | `cipherSuites` colon-separated Go names; TLS1.3 not configurable | Not exposed on Hysteria2 |
| Curves | not exposed | `curve_preferences`: P256/P384/P521/X25519/X25519MLKEM768; default all | `curvePreferences`: CurveP256/CurveP384/CurveP521/X25519/X25519MLKEM768/SecP256r1MLKEM768*/SecP384r1MLKEM1024* (*not uTLS supported) | Not exposed |
| uTLS / TLS fingerprint | Not a YAML option; QUIC handshake parroting via `quic.disableChromeParrot` (default parrot on) | `utls.enabled`, `utls.fingerprint` values: chrome_psk/pq legacy fallback, chrome, firefox, edge, safari, 360, qq, ios, android, random, randomized; empty -> chrome | `tlsSettings.fingerprint`: chrome (default), firefox, safari, ios, android, edge, 360, qq, random, randomized, many uTLS hello names, unsafe = native Go | `client-fingerprint` exists for VMess/VLESS/Trojan/AnyTLS only; **NOT APPLICABLE to Hysteria2**. `fingerprint` in Hysteria2 is certificate pin hex, not browser fingerprint. |
| ECH | Server `ech.keyPath`; client `tls.ech` base64 or PEM file path; server must have ECH enabled or connection fails | Server `tls.ech.enabled/key/key_path`; client `ech.enabled`, `config`, `config_path`, `query_server_name` | Server `tlsSettings.echServerKeys` (base64 ECH keyset); client `echConfigList` (static or DNS query string like `udp://1.1.1.1` / `https://...` / `name+https://...`); `echSockopt` | Server inbound `ech-key` PEM; client `ech-opts.enable`, `config` (base64 ECH config), `query-server-name` |
| TLS engine | Go TLS only | `engine`: `go` default, `apple`, `windows`; system engines don't support fragment/utls/ECH/REALITY/kTLS etc. | uTLS or Go crypto/tls | Go TLS/custom MetaCubeX stack |
| kTLS | No | `kernel_tx`/`kernel_rx` Linux 5.1+ TLS1.3; `rx` can degrade performance | No equivalent | No |
| TLS 1.3 session resumption | No app knob | No explicit field | `enableSessionResumption` false | No |
| SNI guard server | `tls.sniGuard`: `dns-san` default, `strict`, `disable` | No `sniGuard` field; server TLS standard behavior | `rejectUnknownSni` bool false (inbound) | No `sni-guard` field on Hysteria2 inbound |
| mTLS server | `tls.clientCA` client CA path | `tls.client_authentication` no/request/require-any/verify-if-given/require-and-verify; `client_certificate`, `client_certificate_sha256`, `client_certificate_public_key_sha256` | Server `certificates` with `usage` etc; client auth via `tlsSettings` cert config and inbound? Hysteria inbound supports standard TLS server config | Inbound `client-auth-type` (`request`, `require-any`, `verify-if-given`, `require-and-verify`) + `client-auth-cert` |

### 7.2 Pinning semantics — exact and easy to get wrong

| Core | Field | Hash type & encoding | Matching behavior | Notes |
|---|---|---|---|---|
| Hysteria 2 Core client | `tls.pinSHA256` | SHA-256 of DER leaf/end-entity certificate only; hex (normalized; colons removed) | Source callback checks `rawCerts[0]` only; returns error if no match | Set as `VerifyPeerCertificate`; normal CA verification still applies unless `insecure: true` or matching CA. For self-signed cert use `insecure: true` + pin (official Realm guidance) or install a CA; H2MP must never silently enable insecure. |
| sing-box v1.14.11 client | `tls.certificate_public_key_sha256` | base64 SHA-256 of SubjectPublicKeyInfo (SPKI) DER, not whole cert | Also supports multiple pins; sets `InsecureSkipVerify=true` and uses custom verifier | Conflict with `certificate`/`certificate_path`. Official 1.15 docs add whole-cert `certificate_sha256`; pinned v1.14.11 source does not have that field. H2MP derives SPKI from instance cert when possible; if template pin overrides with different cert, cannot convert -> fail closed via CA verification. |
| Xray v26.12.22 client | `tlsSettings.pinnedPeerCertSha256` | hex SHA-256 of whole DER certificate; multiple comma-separated allowed; colon format accepted | If pin matches leaf -> immediate success; if matches CA (root or intermediate) -> validates leaf chain using serverName | `allowInsecure` is a **fatal config error** in v26.12.22 (`PrintRemovedFeatureError`), despite some older docs still showing it. `verifyPeerCertByName` comma list overrides verification name (domain fronting) without changing SNI. |
| Mihomo v1.19.36 client | `fingerprint` | hex SHA-256 of whole DER certificate, 32 bytes (colons stripped); browser names like `chrome` are rejected with guidance to use `client-fingerprint` (not Hysteria2) | Leaf match returns success; non-leaf match verifies chain with that cert as trusted root and requires SNI matching (v1.19.20+); `name-cert-verify` changes DNSName verification only | `skip-cert-verify: false` must remain false. `fingerprint` is not a TLS ClientHello browser fingerprint. |
| Xray server / others | `pinnedPeerCertSha256` / fingerprint | whole cert SHA-256 | same | Do not confuse certificate SHA-256 with public key SHA-256. |

### 7.3 ECH caveats

- Hysteria official client supports `tls.ech` as base64 ECH config list **or** a file path to PEM/config list; server uses `ech.keyPath` (PEM generated via `sing-box generate ech-keypair` or `hysteria` key tooling) and logs the client config list on startup.
- sing-box v1.14.11 `tls.ech` client `config` is a line array in PEM format (or config_path), `query_server_name` overrides DNS query; if empty config, it tries to load from DNS. Server `Key`/`KeyPath`.
- Xray `echConfigList` supports static encoded list or DNS fetch formats: `udp://1.1.1.1`, `https://1.1.1.1/dns-query`, `h2c://...`, and `example.com+https://...`; server `echServerKeys` is base64 keyset from `xray tls ech`; `echSockopt` configures DNS query socket.
- Mihomo client `ech-opts.enable` + `config` (base64) or DNS resolution if empty; `query-server-name`; server inbound `ech-key` PEM (generate via `mihomo generate ech-keypair`).
- ECH works with Hysteria2 QUIC (sing-box explicitly says only ECH among custom TLS support is supported in QUIC); it is not TCP fragmentation. If server does not enable ECH, clients sending ECH may fail closed per implementation; H2MP should only emit ECH when server config provides it.

### 7.4 SNI guard and mTLS server behavior

- Hysteria `tls.sniGuard` default `dns-san`: verify SNI against certificate DNS SAN when present; `strict`: always require match; `disable`: do not check. This affected H2MP UI labels earlier; clients with wrong SNI fail TLS when guard is active.
- Hysteria `tls.clientCA` enables mTLS client cert verification on server. H2MP public subscriptions generally should not require mTLS unless explicitly configured; if enabled, native client configs must include `clientCertificate`/`clientKey` files or PEM, which is client-environment-specific and not portable across all clients. Do not silently drop mTLS.
- Xray `rejectUnknownSni` false; Mihomo inbound `client-auth-type` etc; sing-box `client_authentication`.

### 7.5 H2MP TLS recommendations

1. Keep `insecure: false` everywhere; use CA/pin. For Hysteria official client self-signed pin caveat, never choose `insecure: true` automatically; H2MP native formats are Xray/sing-box/Mihomo where pin + CA verification can work without `insecure` (Xray/Mihomo leaf pin; sing-box SPKI pin). If H2MP later emits Hysteria official client config for self-signed cert, document `insecure`+pin requirement and prefer CA.
2. Map pin material correctly: H2MP instance cert hash (`pin_sha256`) -> Xray whole-cert hex, Mihomo whole-cert hex, sing-box SPKI base64. Do not put whole-cert hash into sing-box `certificate_public_key_sha256`; do not put browser fingerprint name into Mihomo `fingerprint`/Xray `pinnedPeerCertSha256`.
3. Keep ALPN explicit `h3` for Hysteria2; do not use generic Xray TLS `alpn` default.
4. `sniGuard` is server-side Hysteria Core only; H2MP server config uses it; do not emit to clients.
5. ECH is opt-in server capability; do not auto-emit without matching server ECH config; base64/list format differs per core.
6. `allowInsecure` must never be emitted for Xray v26.12.22; validator would reject it. Prefer `pinnedPeerCertSha256`/CA for self-signed.
7. `fingerprint` / uTLS is not a Hysteria2 QUIC TLS bypass control in the same way as TCP TLS; Xray Hysteria uses QUIC Chrome parroting controlled by `quicParams.disableChromeParrot`; Mihomo `client-fingerprint` is not applicable to Hysteria2; Hysteria/sing-box use `disableChromeParrot` for QUIC shape. Do not auto-add uTLS variants for Hysteria2.

---

## 8. `[M]` Socket, dialer, multiplexing, routing, server-side processing and import semantics

### 8.1 Hysteria 2 server-side advanced features (only Hysteria Core has them natively)

```yaml
speedTest: false
disableUDP: false
udpIdleTimeout: 60s

sniff:
  enable: true
  timeout: 2s
  rewriteDomain: false
  tcpPorts: 80,443,8000-9000
  udpPorts: all

acl:
  rules:
    - outbound: reject
      match: geoip("cn") || geosite("netflix")
    - outbound: reject
      match: proto == "udp" && dst.port == 443
    - outbound: direct
  # geoip/geosite paths and geoUpdateInterval (default 168h)
  # or rulesFile: acl.yaml; or legacy file/inline

outbounds:
  - name: direct1
    type: direct
    direct:
      mode: auto          # auto | 64 | 46 | 6 | 4
      bindIPv4: ""
      bindIPv6: ""
      bindDevice: ""
      fastOpen: false
  - name: proxy1
    type: socks5
    socks5: { addr: proxy.example.com:1080, username: REDACTED, password: REDACTED }
  - name: proxy2
    type: http
    http: { url: "http://proxy.example.com:8081", insecure: false }

masquerade:
  type: file | proxy | string
  file: { dir: /www/masq }
  proxy:
    url: https://some.example.com
    rewriteHost: true
    insecure: false
    xForwarded: false
  string:
    content: "hello"
    headers: { content-type: text/plain }
    statusCode: 200      # valid 200-599 except 233 reserved for Hysteria auth
  listenHTTP: :80        # cannot set HTTP without HTTPS
  listenHTTPS: :443
  forceHTTPS: true

trafficStats:
  listen: :9999
  secret: REDACTED        # never put real secret in generated subscriptions/reports
```

- `sniff` supports HTTP Host, TLS SNI, QUIC SNI; TCP timeout default 2s; TCP/UDP port filters; `rewriteDomain`; if ACL uses domain rules, sniff helps when client only sent IP.
- ACL selectors `rules`, `rulesFile`, `file`, `inline` are mutually exclusive; GeoIP/GeoSite can auto-download `.dat`; `geoUpdateInterval` docs default 168h but docs also note actual auto-download happens at startup/external restart.
- Outbounds only matter with ACL; without ACL all traffic uses first outbound; direct/socks5/http supported; HTTP outbound does not support UDP.
- `masquerade` default absent = HTTP 404; file/proxy/string; statusCode 233 is reserved for Hysteria protocol auth and cannot be used for masquerade; HTTP/HTTPS masquerading is optional.
- `trafficStats` HTTP API has secret header; if no secret, anyone reaching listener can inspect/kick users; H2MP should not expose it publicly.
- `speedTest` default false; enables server speed test endpoint used by `hysteria speedtest`.
- `resolver`: `type` udp|tcp|tls|https with `addr`, `timeout` defaults (e.g. 4s UDP/TCP, 10s TLS/HTTPS, SNI/insecure for TLS/HTTPS); omitted uses system resolver.
- `auth` advanced types as Section 1.

### 8.2 Hysteria client-only features

- `fastOpen: true`: low-latency accept but loses remote reachability semantics on failure.
- `lazy: true`: connect only when local mode gets traffic; default connects at startup.
- Modes: `socks5` (listen/username/password/disableUDP), `http` (listen/username/password/realm), `tcpForwarding`, `udpForwarding` (timeout default 60s), `tcpTProxy`, `udpTProxy` (timeout), `tcpRedirect`, `tun` (name/mtu 1500/timeout 5m/address/route ipv4/ipv6/exclude). TUN works Windows/Linux/macOS; TCP stack system; ICMP not forwarded (answered locally).
- `quic.sockopts` (`bindInterface`, `fwmark`, `fdControlUnixSocket`) Linux only; applies only outbound QUIC socket, not DNS resolution sockets. `fdControlUnixSocket` is Android integration (FD control protocol).
- `mimic` (`enabled`, `interface`, `xdpMode` native|skb, `path`, `extraArgs`) Linux-only external tool/kernel module; must match both server/client; incompatible with port hopping; disables GSO; breaking change if enabled on existing server.

### 8.3 sing-box dial/socket fields (`v1.14.11`, `[SRC]/[DOC]`)

Hysteria2 outbound embeds DialerOptions:

```json
{
  "detour": "upstream-tag",
  "bind_interface": "eth0",
  "inet4_bind_address": "192.0.2.10",
  "inet6_bind_address": "2001:db8::10",
  "bind_address_no_port": false,
  "routing_mark": 1234,
  "reuse_addr": false,
  "netns": "netns-name-or-path",
  "connect_timeout": "5s",
  "tcp_fast_open": false,
  "tcp_multi_path": false,
  "disable_tcp_keep_alive": false,
  "tcp_keep_alive": "5m",
  "tcp_keep_alive_interval": "75s",
  "udp_fragment": false,
  "domain_resolver": "dns-direct",
  "network_strategy": "default",
  "network_type": ["wifi"],
  "fallback_network_type": ["cellular"],
  "fallback_delay": "300ms",
  "domain_strategy": "prefer_ipv4"
}
```

Notes:

- `domain_strategy` deprecated/removed in 1.14.0 migration; use `domain_resolver`/route default resolver. v1.14.11 still accepts legacy field but docs mark deprecated; H2MP uses `domain_resolver`.
- `tcp_*` options mostly affect TCP; Hysteria2 transport is UDP but `tcp_fast_open` is commonly emitted by H2MP (harmless/no-op for Hysteria2 server connection). `udp_fragment` is generic UDP fragmentation, not TLS fragment; not useful as Hysteria DPI bypass.
- `detour` hosts upstream outbound; other fields ignored if set.
- `network` field on Hysteria2 outbound: `tcp`/`udp` list, both by default; excluding `udp` sets `UDPDisabled = true`, disabling Hysteria UDP relay. There is no mention of it in inbound options; use `route`/inbound if needed.
- TLS `engine` restrictions as Section 7.

### 8.4 Xray socket/finalmask/multiplex fields (`v26.12.22`)

`sockopt` (outbound/inbound):

```json
{
  "mark": 0,
  "tcpFastOpen": false,
  "tproxy": "off",
  "domainStrategy": "UseIP",
  "dialerProxy": "",
  "acceptProxyProtocol": false,
  "trustedXForwardedFor": [],
  "tcpKeepAliveIdle": 45,
  "tcpKeepAliveInterval": 45,
  "tcpUserTimeout": 10000,
  "tcpcongestion": "",
  "tcpWindowClamp": 0,
  "tcpMaxSeg": 0,
  "tcpMptcp": false,
  "interface": "",
  "V6Only": false,
  "addressPortStrategy": "none",
  "customSockopt": [],
  "happyEyeballs": {
    "tryDelayMs": 250,
    "prioritizeIPv6": false,
    "interleave": 2,
    "maxConcurrentTry": 4
  }
}
```

Source details:

- `tcpFastOpen`: true/false/integer; true -> 256, false -> -1 disable, absent/0 -> don't invoke setsockopt; on Linux kernel `net.ipv4.tcp_fastopen`; Windows TFO implementation noted incorrect.
- TCP keepalive outbound defaults 45s/45s (Chrome-like) unless set; inbound disabled unless either field nonzero; negative disables. TCP congestion Linux only; `tcpMptcp` Linux kernel 5.6+; `interface` supported Linux/iOS/macOS/Windows.
- `domainStrategy` default `AsIs`; H2MP uses `UseIP`; `Force*` fail on resolution failure; risk of DNS loop if built-in DNS depends on proxy.
- `happyEyeballs` defaults interleave 1, tryDelayMs 0, maxConcurrentTry 4, prioritizeIPv6 false; action requires domainStrategy != AsIs; conflicts with `dialerProxy` (does not take effect).
- `addressPortStrategy` values none/SrvPortOnly/SrvAddressOnly/SrvPortAndAddress/TxtPortOnly/TxtAddressOnly/TxtPortAndAddress; uses system DNS, applies before domainStrategy; Freedom outbound doesn't support.
- `customSockopt`: system/network/level/opt/value/type; advanced syscall overrides; not for H2MP automatic configs.
- Hysteria2 `streamSettings` also has `finalmask.udp` masks beyond `salamander`/`udphop`/`realm`, including `noise`, `header-custom`, `sudoku`, `xdns`, `xicmp`, `turn`, `mkcp-legacy`, `filter`; most are experimental or not relevant to Hysteria2 server compatibility. Do not auto-emit.
- `quicParams.debug`, `disableGSO`, `brutalDisableLossCompensation`, window fields as Section 2/3. `quicParams` is used for Hysteria/XHTTP H3/MASQUE; for XHTTP H3, `brutal` is rejected (use `force-brutal`/`bbr`/`reno`); XDNS similarly rejects plain `brutal`.
- **Multiplex**: pinned v26.12.22 `infra/conf/xray.go` ignores legacy top-level `"mux"` (prints deprecation/removal warning? Source summary from prior audit: ignored with warning); native mux lives in `settings.multiplex` for VLESS/VMess only with fields `maxInnerConns`, `xudpMaxInnerConns`, `xudpProxyUDP443` (default `"reject"`), `maxReuseTimes`, `xudpMaxReuseTimes`. **Hysteria outbound has no multiplex field / does not support mux**; Hysteria2 uses native QUIC streams. `NOT SUPPORTED (Xray Hysteria outbound)`.
- Hysteria transport `hysteriaSettings.masquerade` supports file/proxy/string; no `listenHTTP/HTTPS`/`forceHTTPS` parity in Xray.

### 8.5 Mihomo common/socket/mux fields

- Common proxy fields usable on Hysteria2 (`BasicOption`): `tfo`, `mptcp`, `interface-name`, `routing-mark`, `ip-version`, `dialer-proxy`, `udp` (boolean, if applicable), `sni`, `alpn`, `skip-cert-verify`, `fingerprint`, `certificate`, `private-key`. Confirm exact availability per release; Hysteria2 client struct has BasicOption.
- `handshake-timeout` seconds; default 0 means use outer connect timeout only.
- `cwnd` integer; `udp-mtu` 1197 default.
- Hysteria2 inbound extra: `mux-option` (Mihomo/sing-mux style `padding`, `brutal` options; not part of official Hysteria2 wire protocol; official clients ignore), `ech-key`, `client-auth-type`, `client-auth-cert`, `max-idle-time`, `masquerade` URL string, `realm-opts.proxy`; docs currently list only salamander for inbound though source supports Gecko.
- Mihomo has generic `smux` for TCP transports (`enabled`, `protocol` h2mux/smux/yamux, `max-connections`, `min-streams`, `max-streams`, `statistic`, `only-tcp`, `padding`, `brutal-opts`), documented for TCP transports only; **Hysteria2 is UDP/QUIC and uses native streams; smux is not applicable**.
- Mihomo client has no TLS fragment/record-fragment field for Hysteria2. `NOT SUPPORTED`.

### 8.6 Client import formats and H2MP implications

- **Legacy URI** (`hysteria2://`): convenient for share-link clients but cannot carry all advanced fields (Gecko bounds, hop interval, full routing/DNS, client selector/groups, ECH/pins in all clients, etc.). H2MP keeps legacy URI/fragment formats for compatibility.
- **Xray JSON / sing-box JSON / Mihomo YAML full configs**: support exact core-native advanced fields and selectors/groups; H2MP already emits these with existing validation.
- **Fragment aliases**: `xray-fragment`, `singbox-full-fragment` currently produce the same Hysteria2 transport with TCP/TLS fragment metadata that is inert for QUIC. See Section 5.6; do not treat them as equivalent to Gecko/Starifly/DPI bypass.
- **Starifly GUI**: not embeddable in subscription config; user toggles in app. No standard field.

---

## 9. `[D]` Newly discovered parameters and caveats

This section consolidates parameters/facts found during research that were not in the original mandatory family list. Items already used in earlier sections are cross-referenced.

### 9.1 Hysteria 2 Core discoveries

| Parameter / fact | Location | Support / values | Why discovered / H2MP relevance |
|---|---|---|---|
| `speedTest` | server YAML | bool, default false | Built-in speed test server; no equivalent in other cores' Hysteria2 config |
| `trafficStats.{listen,secret}` | server YAML | HTTP stats API; secret recommended | Auth/log protection; never leak secret; H2MP panel is separate |
| `sniff.{enable,timeout,rewriteDomain,tcpPorts,udpPorts}` | server YAML | HTTP/TLS/QUIC SNI sniffing; timeout docs 2s | Works with ACL domain rules; important only when H2MP server uses ACL/sniff |
| `acl.{rules,rulesFile,file,inline,geoip,geosite,geoUpdateInterval}` | server YAML | ACL engine with GeoIP/GeoSite; 168h default update note | Server-side policy, not client config |
| `outbounds` direct/socks5/http + direct `mode`, `bindIPv4/6`, `bindDevice`, `fastOpen` | server YAML | direct modes auto/64/46/6/4; HTTP outbound no UDP | Server egress policy; discovered server-side scope |
| `resolver.{type,tcp,udp,tls,https,addr,timeout,sni,insecure}` | server YAML | UDP/TCP/TLS/HTTPS resolver; TLS/HTTPS insecure dev only | Server DNS policy; not client config |
| `masquerade` extras `listenHTTP`, `listenHTTPS`, `forceHTTPS`, `proxy.xForwarded`, `statusCode` 200–599 except 233 | server YAML | HTTP/HTTPS fallback aside from QUIC masquerade | Only Hysteria Core has this full set; Xray partial; sing-box partial; Mihomo URL only |
| `auth.http`, `auth.command`, `auth.userpass` | server YAML | See Section 1 | More auth backends than client-core selectors |
| `acme` selector with HTTP/TLS/DNS challenge fields | server YAML | Distinct from `tls`; mutually exclusive | H2MP certificate automation could use external ACME; core server supports native |
| `tls.sniGuard` (`dns-san` default/strict/disable), `tls.clientCA` mTLS | server YAML | See Section 7 | H2MP server UI/config; not client-only |
| `ech.keyPath` server, `tls.ech` client | server/client YAML | Base64 list or PEM file path; server key PEM | ECH supported in QUIC; other cores differ in key/config format |
| `mimic.{enabled,interface,xdpMode,path,extraArgs}` | server/client YAML | Linux-only external mimic; must match both sides; incompatible hop; disables GSO | Breaking change; never auto-enable |
| `fastOpen`, `lazy` | client YAML | bool | Client UX/latency; no direct other-core equivalent |
| Client modes `socks5/http`, forwarding, TProxy, Redirect, TUN and `tun` defaults (mtu 1500, timeout 5m, addresses/routes) | client YAML | Platform caveats | Discovered client-mode inventory; not server config |
| `quic.sockopts.{bindInterface,fwmark,fdControlUnixSocket}` | client YAML | Linux only (Android FD socket) | Not exposed by H2MP server; client-side advanced |
| `quic.disableStatelessReset` | server YAML | bool false | Discovered server behavior; not in sing-box/Mihomo, Xray has it |
| `bandwidth.disableLossCompensation` | server/client YAML | bool false | Local per-endpoint; discovered nuance beyond basic bandwidth |
| Hysteria Realm tunables `stunTimeout`, `punchTimeout`, `heartbeatInterval`, `ipMode`, `portMapping` | server/client YAML | Source defaults 4s/10s/heartbeat TTL/2 or 15s; port map 10s/10m; ipMode dual/v4/v6 | Tuning mostly absent in other cores |
| Internal `FragUDPMessage` (max 255 fragments) | Hysteria core source | Not user-configurable | Explains why Hysteria UDP relay fragmentation is not a DPI knob |
| Gecko frame layout: 5-byte header, 2–8 chunks, reassembly TTL 8s, caps 4096/global and 8/source | Hysteria/ Xray/sing-quic source | Internal implementation detail | Helps distinguish Gecko from TCP/TLS fragmentation; packet size bounds only user knobs |
| `listen` port union/range (`:20000-50000`) | server YAML | Linux nftables/iptables redirect, privileges required | Port hopping server behavior; H2MP helper already handles managed range |
| Source/docs default discrepancies (`realm.stunTimeout`/`punchTimeout` examples 5s vs source 4s/10s; `heartbeatInterval` example 30s vs source TTL/2/15s) | source vs docs | Document actual source defaults; docs examples are illustrative | Important for validation/UI defaults |

### 9.2 sing-box discoveries

| Parameter / fact | Values / defaults | Notes |
|---|---|---|
| `bbr_profile`, `brutal_debug`, `disable_chrome_parrot` | standard/conservative/aggressive; bool; bool | Hysteria2 outbound/inbound; `disable_chrome_parrot` client only |
| QUIC fields `idle_timeout`, `keep_alive_period`, `stream_receive_window`, `connection_receive_window`, `max_concurrent_streams`, `initial_packet_size`, `disable_path_mtu_discovery` | durations, memory bytes; window field sets initial+max together | Shared QUIC fields, flat inside Hysteria2 object |
| `server_ports`, `hop_interval`, `hop_interval_max` | list `"start:end"`; durations; min 5s, default 30s | Replaces `server_port` for hopping; conflicts with realm |
| `network` | `tcp`, `udp` list; both default; excluding UDP disables Hysteria UDP relay | Outbound only |
| `realm` full object + inbound `stun_domain_resolver`, realm service `users` (`name`, `token`, `max_realms`) | see Section 6 | Server-side realm service in sing-box is a separate service API; source limits noted |
| TLS `engine`, `disable_sni`, `utls`, `ech`, `curve_preferences`, `min_version/max_version`, `cipher_suites`, `handshake_timeout`, `certificate_public_key_sha256`, `client_certificate`/`client_key`, `kernel_tx/rx`, `spoof`/`spoof_method` | see Section 7; `spoof` requires elevated privileges on Linux/macOS/Windows, methods wrong-sequence/default, wrong-checksum/ack/md5/timestamp | `spoof` is discovered, not needed for H2MP; system engines reject fragment/spoof/etc. |
| `fragment` bool / `record_fragment` bool in 1.14.11; `fragment` enum + `route-options.tls_fragment` in 1.15+ | TCP/TLS only; fallback delay 500ms; no numeric length/interval | Version gate critical; deprecation removal 1.17.0 |
| Dial fields `udp_fragment`, `bind_interface`, `inet4/6_bind_address`, `bind_address_no_port`, `routing_mark`, `reuse_addr`, `netns`, `connect_timeout`, `tcp_fast_open`, `tcp_multi_path`, keepalive fields, `domain_resolver`, network strategy/type/fallback, deprecated `domain_strategy` | see Section 8 | `udp_fragment` is generic UDP UDP fragmentation, not TLS/QUIC handshake; avoid in H2MP auto |
| Hysteria2 inbound `udp_timeout` inherited from ListenOptions | default 5m (`C.UDPTimeout`), integer seconds or duration | Differs from Hysteria Core 60s; set 60s for parity |
| Hysteria2 `masquerade` URL or object file/proxy/string | URL schemes file/http/https; object fields directory/url/rewrite_host/status_code/headers/content | No listenHTTP/HTTPS parity |
| Hysteria2 inbound `ignore_client_bandwidth` | bool; conflicts with up/down | Docs; server side |
| No `reno`, no loss-compensation toggle, no `multiplex` field for Hysteria2 | `NOT SUPPORTED` | `plugin`/mux fields rejected as unknown; Hysteria2 uses native QUIC streams |
| `tls.fragment` on Hysteria2/QUIC is ineffective (only ECH is supported in QUIC) | `NOT SUPPORTED (for QUIC effect)` | Explains H2MP fragment alias issue |

### 9.3 Xray discoveries

| Parameter / fact | Details | Notes |
|---|---|---|
| `finalmask.udp` extra masks | `noise`, `header-custom`, `mkcp-legacy`, `salamander`, `sudoku`, `xdns`, `xicmp`, `realm`, `udphop`, `turn`, `filter` | Many experimental/transport-specific; not Hysteria server parity; never auto-emit |
| `finalmask.tcp` extra masks | `filter`, `header-custom`, `proxy-protocol`, `fragment`, `sudoku`, `xmc` | `filter` inbound source-IP only; `proxy-protocol` v1/v2 default v2; `header-custom`/`sudoku`/`xmc` advanced camouflage |
| `quicParams.debug`, `disableGSO`, `brutalDisableLossCompensation`, `bbrProfile`, four windows, `maxIdleTimeout`, `keepAlivePeriod`, `maxIncomingStreams`, `disableStatelessReset` | see Sections 2/3 | `debug` sets process env variables; not auto |
| `quicParams.force-brutal` | requires `brutalUp`; upstream fixed rate ignores negotiation | Useful for XHTTP H3 but not recommended in Hysteria variants |
| `finalmask.udp` `udphop` vs docs `quicParams.udpHop` | pinned v26.12.22 source has `udp` mask `udphop`; no `quicParams.udpHop` field | Docs drift; use source-verified mask |
| `finalmask.udp` `realm` | URL + STUN + TLS + ipMode + portMapping seconds; source heartbeat 15s/ttl/2, punch 10s/STUN 4s | No configurable STUN/punch timeout in Xray realm |
| `finalmask.udp` `filter` | allowedSourceIPs/blockedSourceIPs with GeoIP/CIDR; inbound source-IP filtering (UDP packet-by-packet) | Not a Hysteria obfs |
| `sockopt.tcpMptcp`, `tcpUserTimeout`, `tcpMaxSeg`, `tcpWindowClamp`, `tcpcongestion`, `addressPortStrategy`, `customSockopt`, `trustedXForwardedFor` | see Section 8 | Mostly TCP/routing low-level; not automatic |
| `tlsSettings.allowInsecure` removed/error in v26.12.22 | `PrintRemovedFeatureError`, prints replacement `pinnedPeerCertSha256(pcs)`/`verifyPeerCertByName(vcn)` | Docs may still show allowInsecure; do not emit |
| `tlsSettings.pinnedPeerCertSha256` leaf or CA; `verifyPeerCertByName` comma names; `echConfigList` DNS query syntax; `echSockopt`; `useSystemCA` | see Section 7 | Distinct from uTLS fingerprint |
| Legacy top-level `"mux"` ignored; native `settings.multiplex` VLESS/VMess only; Hysteria outbound no mux | `maxInnerConns`, `xudpMaxInnerConns`, `xudpProxyUDP443` default reject, `maxReuseTimes`, `xudpMaxReuseTimes` | Do not emit `mux` for Hysteria2 |
| `finalmask.tcp.fragment` `lengths`/`delays` arrays, `maxSplit`; last length min nonzero; `delay` 0 + `tlshello` coalesces into one write | see Section 5.2 | Important for exact generation |

### 9.4 Mihomo discoveries

| Parameter / fact | Details | Notes |
|---|---|---|
| `up`/`down` parser exact behavior | plain integer = Mbps; regex suffix `[KMGT]?[Bb]ps`, no decimals; 1000 multiplier; bits /8; invalid=0 | H2MP emits `"N Mbps"`; avoid decimal/uncommon units |
| `hop-interval` | seconds; default 30, min 5; `"a-b"` one range; invalid end<start becomes start; commas not allowed | Source clamps; docs says default 30 |
| `cwnd` | initial congestion window packets; default 32 in `SetCongestionController` when 0 | Advanced; not auto |
| `udp-mtu` | default 1197 (1200−3); client and inbound | Not QUIC Initial packet size |
| `handshake-timeout` | seconds; default 0 = outer connect timeout only | Client; no direct other core equivalent |
| QUIC windows `initial/max-stream-receive-window`, `initial/max-connection-receive-window` | pass-through; docs example 8MiB/20MiB | Mihomo adapter does not inject Hysteria defaults for zero |
| `realm-opts` client lacks `ip-version`/`port-mapping`/timeouts; inbound has `proxy` | see Section 6 | Client subset only; don't emit unsupported fields |
| Inbound `mux-option` (`padding`, `brutal`) | Mihomo/sing-mux specific; not Hysteria2 wire protocol | Do not treat as Hysteria2 native mux |
| Inbound Gecko support in source while docs list only salamander | source `listener/inbound/hysteria2.go` + `sing_hysteria2/server.go` accept Gecko and bounds | Docs drift; verify before advertising Mihomo server use |
| `fingerprint` = full cert SHA-256 hex, not browser fingerprint; browser names rejected; `client-fingerprint` not for Hysteria2 | see Section 7 | Common misconfiguration risk |
| `name-cert-verify` modifies DNSName verification only | doesn't change SNI | Useful for domain fronting/cert name mismatch |
| No TLS fragment/record-fragment/disorder for Hysteria2; `smux` TCP-only | `NOT SUPPORTED` for Hysteria2 | Do not add Mihomo fragment variant |
| `ignore-client-bandwidth` inbound forces BBR; `up`/`down` + ignore conflict in docs | server side | H2MP server not Mihomo inbound |

### 9.5 Starifly discoveries

- `Starifly` itself is an app/fork name (NekoBox by Starifly / NekoBoxF), not a core JSON field.
- **Source-confirmed base defaults:** `enableTLSFragment=false`, `fragmentLength="100-200"`, `fragmentInterval="10-20"` (`DataStore.kt`).
- **Source-confirmed generation:** `ConfigBuilder.kt` adds a synthetic direct outbound `tag=fragment` with legacy `fragment: {length, interval}` map when enabled; TLS-enabled outbounds get `detour: "fragment"` under global mode; external-plugin mapping adds route rule `network: ["tcp"] -> outbound: fragment`. This is an app-side/patched-sing-box direct-outbound fragment map, not stock sing-box 1.14 `tls.record_fragment`, Xray `finalmask.tcp.fragment`, or a Hysteria2/QUIC fragmenter.
- **Secondary/UI notes:** NekoBox+ exposes modes off/starifly/Exclave/ByeDPI; Starifly/Exclave only TLS-based protocols; ByeDPI separate for other protocols. These NekoBox+ modes are not in the base Starifly repo source and remain secondary.
- The legacy direct-outbound fragment operation targets TLS-over-TCP ClientHello; it does not make Hysteria2 QUIC/TUIC UDP handshake fragmented. Live Hysteria2 behavior with the `detour` generator path was not tested; do not infer a QUIC bypass.
- Cannot be encoded in H2MP Xray/sing-box/Mihomo subscriptions as a standard field.

### 9.6 Cross-cutting discovery

- **Docs/source drift is material**: Xray docs still show `allowInsecure` and `quicParams.udpHop`; sing-box docs now show 1.15 TLS fragment enum/certificate_sha256 while pinned 1.14.11 differs; Mihomo docs say inbound only salamander while source supports gecko; Hysteria docs Realm timeout examples differ from source defaults. Always pin source tag and validate generated configs against the actual binary.
- **No Hysteria2 TCP/TLS fragmentation bypass exists in the tested cores.** For Hysteria2, Gecko is the only protocol-native handshake fragmentation (QUIC long-header, experimental), and it must be matched server/client.

---

## 10. Independent per-core inventories, cross-core matrix and H2MP recommendations

### 10.1 Independent per-core parameter inventories

#### 10.1.1 Hysteria 2 Core / app v2.14.1

**Server:** `listen` (UDP address, port range, or Realm URI), `tls` (`cert`, `key`, `sniGuard`, `clientCA`) or `acme` (HTTP/TLS/DNS challenge), `ech.keyPath`, `obfs` (`plain`, `salamander`, `gecko` with password/min/max), `quic` (four windows, maxIdleTimeout, maxIncomingStreams, disablePathMTUDiscovery, disableStatelessReset), `congestion` (`type`, `bbrProfile`), `bandwidth` (`up`, `down`, `disableLossCompensation`), `ignoreClientBandwidth`, `speedTest`, `disableUDP`, `udpIdleTimeout`, `auth` (`password`, `userpass`, `http`, `command`), `resolver` (udp/tcp/tls/https), `sniff`, `acl`, `outbounds` (direct/socks5/http), `trafficStats`, `masquerade` (file/proxy/string + HTTP/HTTPS), `realm` (STUN/punch/heartbeat/insecure/ipMode/portMapping), `mimic` (Linux external).  
**Client:** `server` (host:port, multi-port/range, URI, Realm URI), `auth`, `realm`, `tls` (`sni`, `insecure`, `pinSHA256`, `ca`, `clientCertificate`, `clientKey`, `ech`), `transport.udp` (`hopInterval` or `minHopInterval`+`maxHopInterval`), `obfs`, `quic` (four windows, idle, keepalive, PMTUD, disableChromeParrot, sockopts bindInterface/fwmark/fdControlUnixSocket), `congestion`, `bandwidth`, `mimic`, `fastOpen`, `lazy`, local modes (`socks5`, `http`, tcp/udp forwarding, TProxy, Redirect, TUN).  
**No native fields:** TLS ClientHello fragment, TLS record fragment, ACME DNS `dns` specifics beyond list, server-side multiplexer config, Hysteria2 inbound in other cores' subsets.

#### 10.1.2 sing-box v1.14.11

**Hysteria2 outbound:** `server`, `server_port`/`server_ports`, `hop_interval`, `hop_interval_max`, `up_mbps`, `down_mbps`, `obfs` (`type`, `password`, `min_packet_size`, `max_packet_size`), `password`, `network`, `tls` (enabled, server_name, insecure, alpn, min/max_version, cipher_suites, curve_preferences, certificate/path, certificate_public_key_sha256, client_certificate/key, handshake_timeout, ech, utls, reality? not for Hysteria2 normally, kernel_tx/rx), `QUIC fields` (idle_timeout, keep_alive_period, stream_receive_window, connection_receive_window, max_concurrent_streams, initial_packet_size, disable_path_mtu_discovery), `bbr_profile`, `brutal_debug`, `disable_chrome_parrot`, `realm`, Dial fields, deprecated `domain_strategy`.
**Hysteria2 inbound:** listen fields incl. `udp_timeout`, `up_mbps`, `down_mbps`, `obfs`, `users`, `ignore_client_bandwidth`, TLS inbound fields (`certificate`/`path`, `key`/`path`, `client_authentication`, `client_certificate*`, ECH, REALITY, etc.), QUIC fields, `masquerade`, `bbr_profile`, `brutal_debug`, `realm` (incl. `stun_domain_resolver`), `http_client`.
**Hysteria2 realm service:** separate service config with `users` (`name`, `token`, `max_realms`), TLS/HTTP2 listen fields, request limits/internal defaults.
**Not supported for Hysteria2:** Reno, loss-compensation toggle, multiplex field (unknown field rejected), `disable_stateless_reset`, `disable_gso`, `udp_fragment` as Hysteria bypass (generic only), `tls.fragment`/`record_fragment` on QUIC (TCP/TLS only).

#### 10.1.3 Xray v26.12.22

**Hysteria outbound:** `protocol:"hysteria"`, `settings.{version,address,port}`, `streamSettings.method:"hysteria"`, `hysteriaSettings.{version,auth,udpIdleTimeout,masquerade}`, `security:"tls"`, `tlsSettings` (serverName, alpn, verifyPeerCertByName, rejectUnknownSni, certificates, useSystemCA, disableSystemRoot, min/maxVersion, cipherSuites, fingerprint, pinnedPeerCertSha256, verifyPeerCertByName, curvePreferences, masterKeyLog, echConfigList, echServerKeys? server, echSockopt, enableSessionResumption), `sockopt` (mark, tcpFastOpen, tproxy, domainStrategy, dialerProxy, acceptProxyProtocol, trustedXForwardedFor, keepalive idle/interval, tcpUserTimeout, tcpcongestion, tcpWindowClamp, tcpMaxSeg, tcpMptcp, interface, V6Only, addressPortStrategy, happyEyeballs, customSockopt), `finalmask.udp` (salamander/gecko via packetSize, udphop, realm, noise, header-custom, sudoku, xdns, xicmp, turn, mkcp-legacy, filter), `finalmask.tcp` (fragment, filter, header-custom, proxy-protocol, sudoku, xmc), `finalmask.quicParams` (congestion, bbrProfile, brutalUp/Down, brutalDisableLossCompensation, debug, 4 windows, maxIdleTimeout, keepAlivePeriod, disablePathMTUDiscovery, disableChromeParrot, disableGSO, maxIncomingStreams, disableStatelessReset).
**Hysteria inbound:** version 2, users/clients auth, transport/finalmask/TLS parity; no Hysteria official `bandwidth`/`ignoreClientBandwidth`/ACL/sniff/trafficStats/masquerade listenHTTP parity.
**Not supported for Hysteria2:** Hysteria mux, `allowInsecure` (removed/error in v26.12.22), `quicParams.udpHop` (docs drift; absent in pinned source), `chrome`/`firefox` browser names as certificate fingerprint, `finalmask.tcp.fragment` effect on QUIC.

#### 10.1.4 Mihomo v1.19.36

**Hysteria2 client:** `server`, `port`, `ports`, `hop-interval`, `up`, `down`, `password`, `obfs` (salamander/gecko), `obfs-password`, `obfs-min-packet-size`, `obfs-max-packet-size`, `sni`, `ech-opts` (enable/config/query-server-name), `skip-cert-verify`, `name-cert-verify`, `fingerprint` (cert SHA-256), `certificate`/`private-key`, `alpn`, `cwnd`, `bbr-profile`, `udp-mtu`, `handshake-timeout`, `realm-opts` (enable/server-url/token/realm-id/stun-servers + TLS subset), QUIC special `initial-stream-receive-window`, `max-stream-receive-window`, `initial-connection-receive-window`, `max-connection-receive-window`; common `tfo`, `mptcp`, `interface-name`, `routing-mark`, `ip-version`, `dialer-proxy`, `udp`.
**Hysteria2 inbound:** listen/port, `users` map, `up`/`down`, `ignore-client-bandwidth`, `obfs` + Gecko bounds (source), `masquerade` URL, `bbr-profile`, `realm-opts` (+proxy, TLS), `alpn`, `certificate`/`private-key`, `client-auth-type`, `client-auth-cert`, `ech-key`, `max-idle-time`, `cwnd`, `udp-mtu`, QUIC windows, `mux-option`.
**Not supported for Hysteria2:** TLS fragment/record_fragment, smux on UDP/QUIC, loss-compensation toggle, Reno, realm client `ip-version`/`port-mapping`/STUN/punch tuning, browser fingerprint via `fingerprint` (use cert hash only; `client-fingerprint` not for Hysteria2), Chrome parrot toggle.

#### 10.1.5 Starifly NekoBox GUI

- Not a core config schema. Base Starifly source: `enableTLSFragment` false; `fragmentLength="100-200"`; `fragmentInterval="10-20"`; generates direct outbound `tag=fragment` with legacy `fragment` map and `detour` for TLS-enabled outbounds / TCP route rule for external-plugin mappings.
- NekoBox+ community UI: modes off / starifly / Exclave / ByeDPI (secondary).
- Starifly / Exclave: TLS-based protocols only per community; ByeDPI separate DPI-bypass mechanism, not TLS ClientHello fragment field.
- No Hysteria2/TUIC/QUIC effect for Starifly/Exclave; cannot be embedded in H2MP native config URLs.

### 10.2 Cross-core comparison matrix

Legend: **Yes** = supported in that core; **No** = not supported/exposed; **Partial** = subset or different semantics; **Inert** = config accepted but no effect for Hysteria2/QUIC.

| Feature / parameter | Hysteria 2 Core v2.14.1 | sing-box v1.14.11 | Xray v26.12.22 | Mihomo v1.19.36 | Starifly GUI |
|---|---|---|---|---|---|
| Hysteria2 server | Yes (reference) | Yes (inbound) | Partial (Hysteria inbound/transport subset) | Partial (inbound listener) | No (client GUI) |
| Hysteria2 client | Yes | Yes | Yes (protocol hysteria + transport hysteria) | Yes | Embedded sing-box |
| ALPN | `h3` expected | default h3 if empty; explicit alpn | explicit; must set h3 | explicit/default h3; client `alpn` | inherited |
| Auth password | Yes | Yes | Yes (`hysteriaSettings.auth`) | Yes | inherited |
| `userpass` | Yes (`username:password`) | collapse into password string | only string auth payload | password string | inherited |
| HTTP/command auth server | Yes | No | No | No | No |
| BBR + profiles | Yes | Yes | Yes | Yes | inherited |
| Reno | Yes | No | Yes | No | No |
| Brutal rates | Yes (`bandwidth.up/down`) | Yes (`up_mbps`/`down_mbps`) | Yes (`brutalUp/Down`) | Yes (`up/down`) | inherited |
| Loss compensation toggle | Yes | No | Yes (`brutalDisableLossCompensation`) | No | No |
| `ignoreClientBandwidth` server | Yes | Yes (inbound) | No | Yes (inbound) | No |
| QUIC windows | Separate init/max, 8MiB/20MiB defaults | Single value sets init=max, 8MiB/20MiB defaults | Separate init/max, 8/20MiB defaults | Separate init/max pass-through | inherited |
| Idle timeout/keepalive | 30s / 10s defaults; 4–120s / 2–60s | 30s / 10s defaults; duration | 30s / default disabled (0); 4–120 / 2–60 | Client idle/keepalive not exposed; inbound max-idle-time | inherited |
| Max incoming streams | Server 1024 default min 8 | `max_concurrent_streams` >0 | Server default 1024 min 8 | Not exposed | inherited |
| Initial packet size | No | `initial_packet_size` | No | No (udp-mtu different) | inherited |
| Disable PMTUD | Yes | Yes | Yes | No | No |
| Disable Chrome parrot | Yes client | Yes (`disable_chrome_parrot`) | Yes (`quicParams.disableChromeParrot`) | No toggle | No |
| Disable GSO | Internal via mimic only | No | Yes (`quicParams.disableGSO`) | No | No |
| Disable stateless reset | Yes server | No | Yes | No | No |
| UDP relay idle timeout | 60s default; 2–600s | Generic `udp_timeout` default 5m | 60s default; 2–600s | Inbound internal default; no field | N/A |
| Disable UDP forwarding | Server `disableUDP` | Outbound `network` exclude udp; inbound no field | No Hysteria2 field | No Hysteria2 field | N/A |
| Salamander | Yes | Yes | Yes (`finalmask.udp` salamander) | Yes client/inbound | inherited |
| Gecko | Yes experimental (min/max 512/1200, <=2048) | Yes (`min_packet_size`/`max_packet_size`) | Yes via non-empty `packetSize` | Yes client/inbound source (docs drift) | No (GUI fragment different) |
| Port hopping | Yes multi-port + fixed/random interval; min 5s default 30s | Yes `server_ports` + hop interval/max; min 5s default 30s | Yes `finalmask.udp` `udphop`; interval min 5s default 30s | Yes `ports` + `hop-interval`; min 5s default 30s | No config field |
| Realm | Yes full server/client tunables + portMapping | Yes full-ish; portMapping; inbound service; no client STUN/punch timeout knobs | Yes UDP mask realm; ipMode/portMapping/TLS; fixed timeout defaults | Yes client/inbound subset; no client ip-version/portMapping | No |
| TLS SNI/ALPN/CA/mTLS | Yes | Yes | Yes | Yes | inherited |
| ECH | Yes (server keyPath/client ech) | Yes (server key/key_path/client ech) | Yes (server echServerKeys/client echConfigList DNS/static) | Yes (server ech-key/client ech-opts) | inherited |
| Cert pinning | `pinSHA256` leaf cert | `certificate_public_key_sha256` SPKI base64 (v1.14.11) | `pinnedPeerCertSha256` whole cert hex leaf/CA | `fingerprint` whole cert hex leaf/CA | inherited |
| Browser TLS fingerprint / uTLS | No YAML; QUIC parrot toggle | Yes (`utls.fingerprint`), not for QUIC? TLS over TCP | Yes (`tlsSettings.fingerprint`), Hysteria QUIC uses ChromeParrot | No for Hysteria2 (`client-fingerprint` not applicable) | No field |
| TLS ClientHello fragment | No | Yes bool/segment/disorder/record for TCP/TLS only; **Inert for Hysteria2** | Yes `finalmask.tcp.fragment` for TCP only; **Inert for Hysteria2** | No (Hysteria2); No TLS fragment field | Starifly/Exclave TLS-only; **not Hysteria2** |
| TLS record fragment | No | Yes `record_fragment` (TCP/TLS only; deprecated 1.15) | Via `tcp.fragment` tlshello (TCP only) | No | Starifly/Exclave UI |
| Hysteria internal UDP fragmentation | Yes internal max 255 | Yes internal packet frag (sing-quic) | Yes internal Hysteria transport | Yes internal sing-quic | No config |
| QUIC Gecko fragmentation | Yes experimental | Yes | Yes | Yes | No |
| `udp_fragment` generic | No | Yes dial field; not TLS/QUIC handshake | No direct equivalent | No direct field | No |
| Server sniff/ACL/outbounds | Yes | No (sing-box routing separate) | No | No | No |
| Masquerade | full file/proxy/string + HTTP/HTTPS listeners | URL/object file/proxy/string | file/proxy/string | URL file/http/https only | No |
| Speed test | Yes toggle + client command | No | No | No | No |
| Traffic stats API | Yes HTTP listen/secret | No native Hysteria stats | No native Hysteria stats | No native Hysteria stats | No |
| `mimic` fake TCP | Yes Linux external | No | No | No | No |
| Client fastOpen/lazy | Yes | Not Hysteria2 Hysteria app fields; dial `tcp_fast_open` only | `tcpFastOpen` sockopt only | `tfo` common only | GUI |
| Multiplexing | Native QUIC streams | Native QUIC streams; `multiplex` rejected for Hysteria2 | No mux for Hysteria; legacy top-level mux ignored | smux TCP-only; inbound mux-option Mihomo-specific | inherited |
| Socket binding controls | Hysteria quicsockopts (Linux) + modes | Dial fields (interface/address/netns/mark/reuse/etc.) | sockopt (mark/interface/tfo/mptcp/happyEyeballs/customSockopt/etc.) | Common tfo/mptcp/interface-name/routing-mark/ip-version/dialer-proxy/udp | N/A |
| Starifly GUI fragmentation | No | N/A | N/A | N/A | Yes (TLS-based only; not Hysteria2) |

### 10.3 H2MP automatic client variant recommendations

#### 10.3.1 Classification matrix (side, maturity, impact, coverage)

`Side`: C = client, S = server, B = both. `Class`: native = protocol/core-native; experimental = core marks/behaves experimental or carries elevated change risk; external = external binary/service/GUI layer.

| Parameter / family | Core(s) | Side | Class | Impact / limitation | Include in H2MP auto variants? |
|---|---|---|---|---|---|
| QUIC windows, idle timeout, keepalive, streams, PMTUD, GSO, stateless reset, MTU | Hysteria Core, sing-box, Xray, Mihomo | B (mostly C; server fields noted in Section 2) | native | Performance/liveness/memory; Chrome parrot overrides several; defaults are sane | No auto variation; emit required/default values only |
| BBR + profiles (`standard`/`conservative`/`aggressive`) | All four cores | C/S (realms local) | native | Throughput/latency behavior on lossy links; local to endpoint | Yes (existing three variants) |
| Reno | Hysteria Core, Xray only | C/S | native | Simpler fallback; not exposed in sing-box/Mihomo Hysteria2 | Xray only (existing) |
| Brutal + bandwidth/loss compensation | All four cores | B (client hints/server caps) | native | Fixed-rate behavior; wrong rates cause congestion; server caps only Brutal; loss compensation local | Conditional explicit template only; never guess |
| `ignoreClientBandwidth` | Hysteria Core, sing-box, Mihomo (server side); Xray inbound parity no | S | native | Forces non-Brutal fairness; suppresses client Brutal | Server policy only; omit Brutal variants when true |
| Salamander | All four cores | B | native | Required match; breaks standard QUIC/HTTP3 | Conditional matching server (existing) |
| Gecko (password + min/max packet) | Hysteria Core, sing-box, Xray, Mihomo | B | experimental | QUIC long-header fragmentation/padding; adds overhead; not TCP/TLS fragment | Conditional matching server; bounds emitted exactly (existing) |
| Port hopping (`hopInterval`/range/mask/ports) | All four cores (client config; server firewall redirect) | C + server redirect | native | Per-port UDP bypass; min 5s default 30s; requires firewall/helper; incompatible with `mimic` | Conditional only when H2MP active hopping profile exists (existing) |
| Realm/NAT traversal | Hysteria Core, sing-box, Xray, Mihomo subset | B | native (newer) + external rendezvous service | UDP hole punching; NAT-type dependent; TLS pin/CA caveats; rendezvous token must be secret | No until H2MP server supports realm end-to-end |
| Hysteria instance-specific tuning (server ACL/sniff/outbounds/resolver/masquerade/trafficStats/speedTest/auth HTTP/command/SNI guard/CA/ECH) | Hysteria Core only (full); others partial/no | S | native | Server policy, security, masquerade, operations; not client transport | Server config only; not client variant dimensions |
| Hysteria client modes/fastOpen/lazy/TUN/forwarding | Hysteria Core only | C | native | Local UX/platform behavior; not Hysteria2 wire negotiation | Not protocol variants; preserve only if Hysteria client output added |
| `mimic` | Hysteria Core only | B | external (Linux binary/kernel module) | Fake TCP; must match both sides; disables GSO; incompatible hop; hosted setup dependency | No |
| Hysteria internal `FragUDPMessage` | Hysteria Core and sing-quic-compatible cores | B | native internal | Automatic fragmentation of large UDP relay messages (max 255); no user knob | No (no config field) |
| sing-box dial/socket fields (`bind_interface`, `routing_mark`, `netns`, `tcp_fast_open`, etc.) | sing-box | C (inbound listen fields S) | native | Host/network binding and routing; platform-dependent | Only existing safe defaults; no auto permutations |
| `udp_fragment` | sing-box | C | native generic | Generic UDP fragmentation; not TLS/QUIC handshake; no evidence for Hysteria2 bypass | No |
| sing-box TLS fragment/record_fragment (`bool` 1.14; enum 1.15) | sing-box | C | native (TCP/TLS only) | TCP segment/record splitting; ACK wait/fallback 500ms; unsupported system TLS engines; **inert on QUIC** | No for Hysteria2; future TCP/TLS protocols only |
| sing-box route action `tls_fragment`/`tls_record_fragment` | sing-box | C | native (TCP/TLS only) | Per-rule TLS fragment; same TCP-only limits | No for Hysteria2 |
| Xray `finalmask.tcp.fragment` | Xray | C | native (TCP only) | TCP/TLS ClientHello or write-range slicing; **inert on Hysteria2 QUIC** | No for Hysteria2; future TCP/TLS protocols only |
| Xray `finalmask.udp` S/Gecko/realm/udphop | Xray | C (realm can S) | native (other masks experimental) | Required for Hysteria2 obfs/hop/realm; other masks not server-compatible | Only salamander/gecko/udphop/realm when configured; no extra masks |
| Xray TLS fields/uTLS/pin/ECH/sockopt | Xray | C/S (TLS server applicable) | native | Pin whole cert; `allowInsecure` removed; uTLS/chrome; ECH static/DNS; sockopt platform-specific | Pin/CA/ECH conditionally; no uTLS/browser variants; no allowInsecure |
| Xray mux (`settings.multiplex`) | Xray (VLESS/VMess only) | C | native (other protocols) | Not available for Hysteria outbound; legacy top-level `mux` ignored | No |
| Mihomo fields (`cwnd`, `udp-mtu`, `handshake-timeout`, QUIC windows, realm-opts, common tfo/mptcp/etc.) | Mihomo | C (inbound partial) | native | Mostly low-level tuning; realm subset lacks IP/port mapping; no client loss compensation/Reno | No advanced permutations; keep supported base/diagnostic values |
| Mihomo TCP-only smux; `client-fingerprint`; browser fingerprint in `fingerprint` | Mihomo | C | native (other protocols) | Not applicable to Hysteria2; `fingerprint` is cert pin only | No |
| Starifly/Exclave/ByeDPI GUI fragmentation | Starifly/NekoBox Android GUI | C | external GUI; base generator source-confirmed; NekoBox+ modes secondary | Source defaults `enable=false`, length `100-200`, interval `10-20`; legacy direct-outbound `fragment` map + detour/TCP route; TLS-over-TCP only; not embeddable; no Hysteria2 QUIC effect for Starifly/Exclave | No (document only; not a subscription field) |

#### 10.3.2 Automatic variant decisions

| Parameter / family | Include automatically? | Conditions / exact generation | Reason |
|---|---|---|---|
| BBR standard / conservative / aggressive | Yes (existing) | Emit all three per enabled server for Xray/sing-box/Mihomo; set local congestion/profile only | Widely supported, safe fallback, no guessed bandwidth |
| Reno fallback | Yes for Xray only | Only Xray `finalmask.quicParams.congestion: "reno"` | sing-box/Mihomo Hysteria2 do not expose Reno |
| Brutal explicit bandwidth | Conditional (existing) | Only when access profile supplies both `bandwidth_up_mbps` and `bandwidth_down_mbps` and server `ignoreClientBandwidth` is false; emit `up`/`down` or `brutalUp/Down` with floor/units validated | Never guess rates; avoid exceeding real capacity; server ignore overrides Brutal |
| `ignoreClientBandwidth` | Server policy only; no auto client variant | Do not emit any Brutal variant when true; keep BBR variants | Server ignores client hints |
| Port hopping | Conditional (existing) | Only when instance has active hopping profile; copy exact range + interval; no invented ranges/intervals; emit BBR standard hopping variant | Firewall/helper must redirect range; min interval 5s |
| Gecko obfuscation | Conditional (existing) | Emit whenever server `obfs.type=gecko`; copy exact min/max bounds; match password; all variants | Required for compatibility; experimental label in UI |
| Salamander | Conditional (existing) | Emit whenever server uses salamander; all variants | Required for compatibility |
| QUIC windows/idle/keepalive/streams/PMTUD/GSO/stateless reset/MTU | No auto variants | Keep core defaults; only emit documented defaults/required values; no tuning | No workload evidence; risk regressions; Chrome parrot overrides many values anyway |
| Chrome parrot disable | No | Keep default parrot on; show cert-type warning for Ed25519; optional manual advanced only if user knows | Changes fingerprint; Ed25519 incompatibility; unverified live |
| ECH | Conditional only if server provides ECH config | Not automatic unless H2MP server/access profile stores ECH material; per-core encoding differs (Hysteria client/full config/base64, sing-box PEM lines, Xray static/DNS, Mihomo base64) | Requires matching server ECH; wrong ECH fails closed |
| TLS pin/CA | Yes (existing) | Map `pin_sha256` to Xray whole-cert hex, Mihomo whole-cert hex, sing-box SPKI base64; never `insecure`; fail closed if conversion impossible | Self-signed deployments need pin; preserve verification |
| TLS uTLS fingerprint | No | Do not add browser variants for Hysteria2; Xray `fingerprint` set only as existing compatibility field or omit; use QUIC parrot default | Not effective/needed for QUIC; misleading |
| Xray `xray-fragment` / sing-box `singbox-full-fragment` | **No for Hysteria2; do not auto-select** | If URLs must exist for compatibility, generate valid config but label/annotate inert for Hysteria2; remove from defaults/QR/recommended list | TCP/TLS fragment fields are ineffective on Hysteria2 UDP/QUIC; current aliases create false expectation |
| sing-box `tls.fragment` / `record_fragment` | Only for future TCP/TLS-based protocols | Version-gate v1.14 bool vs v1.15 enum; `record_fragment` preferred over `fragment` for TCP TLS; never for Hysteria2/TUIC/QUIC | TCP-only mechanics |
| Xray `finalmask.tcp.fragment` | Only for future Xray TCP/TLS-based protocols | Do not place on Hysteria2 outbound; use `tlshello`/`1-3` + length/delay with explicit heuristic labeling | No effect on QUIC |
| Starifly/Exclave/ByeDPI | No (GUI-only) | Document manual toggle; do not claim for Hysteria2; Gecko is H2MP's server-matched QUIC shape option | Not embeddable; TLS-only for Starifly/Exclave |
| `udp_fragment` dial field | No auto variants | Avoid for Hysteria2 | Generic UDP fragment, not handshake DPI bypass |
| `max_concurrent_streams` / QUIC tuning | No | Leave defaults; if future need, add advanced manual profile with tests | No validated need; Chrome parrot interactions |
| Server `mask` features (`mimic`, `speedTest`, `trafficStats`, `acl`, `sniff`, `outbounds`, `resolver`, `masquerade`) | Not client variant dimensions | Keep server config separate; client configs only need compatibility with auth/TLS/obfs/hopping/realm | Client/server separation |
| `realm` client generation | No until server supported | Do not emit without matching realm server registration, token storage, STUN/port mapping validation | H2MP server current mode is static UDP/hopping; token secrecy |
| Mihomo-specific loss compensation/Reno/QUIC tuning | Not applicable | Do not emit unsupported fields; keep Mihomo to supported subset | Config validation fails or fields absent |
| Server/SNI guard, mTLS | Server config only | Maintain `sniGuard` correctly (default dns-san), `clientCA` only when explicitly configured; don't weaken | Security policy |

### 10.4 Ranges/defaults quick reference (selected)

| Item | Values / range | Default |
|---|---|---|
| Hysteria QUIC stream/conn windows | >= 16384 each | 8,388,608 / 20,971,520 bytes |
| Hysteria/others max idle timeout | Hysteria/Xray 4–120s | 30s |
| Hysteria/sing-box keepalive | Hysteria/Xray range 2–60s; Xray 0 disables | Hysteria/sing-box 10s; Xray 0 |
| Hysteria maxIncomingStreams / Xray maxIncomingStreams | >= 8 (Xray nonzero); Hysteria >=8 | 1024 if unset |
| Hysteria UDP idle timeout | 2–600s (Hysteria/Xray) | 60s official/Xray; sing-box inbound 5m |
| Hysteria server bandwidth | nonzero >= 65536 B/s | absent/0 unlimited |
| Xray Brutal rates | nonzero converted >=65536 B/s (source); strings like `"100 mbps"` | 0 |
| Hysteria/Salamander PSK | >= 4 bytes | none |
| Gecko min/max packet | 512..1200 defaults; max <=2048; min<=max | 512 / 1200 |
| Hop interval | min 5s all cores | 30s fixed |
| BBR profiles | standard/conservative/aggressive | standard |
| Ping / STUN / punch Realm | Hysteria source defaults STUN 4s, punch 10s; Xray same; port map 10s/10m; heartbeat TTL/2 or 15s | docs examples may show 5s/5s/30s |
| TLS fragment sing-box | bool 1.14; enum `segment` / `disorder` / `record` 1.15; fallback 500ms | false (off) |
| Xray fragment delays | Int32Range ms; 0 with tlshello coalesces | 0 |
| Mihomo hop interval | >=5s; one range `"a-b"`; default 30s | 30s |
| Mihomo UDP MTU | integer bytes | 1197 |
| Mihomo handshake-timeout | seconds; 0 = outer timeout | 0 |
| Mihomo BPS units | plain integer=Mbps; `[KMGT]?[Bb]ps`, no decimals | empty = 0 -> BBR fallback |

### 10.5 Verification status and remaining gaps

**Confirmed by source/docs in this research:** all field names/aliases/validation/defaults marked `[SRC]`, plus source/docs drift notes. Earlier H2MP work also validated generated Xray/sing-box/Mihomo configs with pinned actual binaries and Hysteria server YAML startup; those validations are not re-run here (user explicitly cancelled additional tests/release work).

**Not verified in this task:**

1. Live end-to-end Hysteria2 data-plane behavior of any core or GUI client.
2. Real network DPI behavior of Gecko, Starifly, Xray/sing-box fragment options, or host/ISP-specific fragment values.
3. Browser/GUI import UX for complete Xray JSON / sing-box JSON / Mihomo YAML in v2rayN, Clash Verge Rev, Hiddify, Karing, NekoBox, etc.
4. Exact fork-side sing-box implementation of Starifly’s legacy direct-outbound `fragment` map and NekoBox+ modes across builds (base app generator/defaults are source-confirmed; fork core implementation and NekoBox+ UI modes were not fully audited; live Hysteria2 behavior not tested).
5. Exact Mihomo zero-value QUIC window defaults in the underlying MetaCubeX QUIC library (adapter passes zero through; docs example only).
6. Live Realm NAT traversal / port mapping / STUN behavior across NAT types.
7. Whether current future sing-box 1.15 stable or Xray releases change any fields after v1.14.11/v26.12.22; re-check pinned tags and validators before release.

### 10.6 Primary references

- Hysteria 2 official docs: Full Client Config, Full Server Config, Port Hopping, Realms, ECH, ACL, Traffic Stats, Mimic, Speed Test — `https://v2.hysteria.network/docs/advanced/`
- Hysteria v2.14.1 source (app/core/extras): config structs/validators, `core/internal/frag/frag.go`, `extras/obfs/{salamander,gecko,gecko_frame}.go`, `extras/realm/*`, `extras/transport/udphop/*`
- sing-box official docs: Hysteria2 outbound/inbound, QUIC fields, HTTP2 fields, TLS, Dial fields, Realm/Service, Migration 1.15 — `https://sing-box.sagernet.org/en/docs/`
- sing-box v1.14.11 source: `option/hysteria2.go`, `option/tls.go`, `option/http.go`, `option/outbound.go`, `option/inbound.go`, `protocol/hysteria2/*`, `common/tls/tlsfragment`, `constant/timeout.go`; sing-quic source `hysteria/*`, `hysteria2/*`, `hysteria2/realm/*`
- Xray official docs: Hysteria outbound/transport, FinalMask, Sockopt, TLS, Hysteria inputs — `https://xtls.github.io/en/config/`
- Xray-core v26.12.22 source: `infra/conf/transport_finalmask.go`, `infra/conf/transport_security.go`, `infra/conf/transport_sockopt.go`, `infra/conf/transport_method.go`, `transport/internet/{finalmask,hysteria,tls}/*`, `proxy/vless/account.proto`
- Mihomo official docs: Hysteria2 proxy/listener, Hysteria2 Realm, TLS — `https://wiki.metacubex.one/en/config/`
- Mihomo v1.19.36 source: `adapter/outbound/hysteria2.go`, `listener/inbound/hysteria2.go`, `listener/config/hysteria2*.go`, `listener/sing_hysteria2/server.go`, `component/ca/{fingerprint,config}.go`, `common/utils/mbps.go`, `transport/tuic/common/congestion.go`, `transport/tuic/congestion_v2/bbr_sender.go`
- Starifly/NekoBox sources: `https://github.com/starifly/NekoBoxForAndroid` main (`app/src/main/java/io/nekohasekai/sagernet/fmt/ConfigBuilder.kt`, `database/DataStore.kt`, `app/src/main/java/moe/matsuri/nb4a/SingBoxOptions.java`; config generation/defaults), 4PDA NekoBox by Starifly / NekoBox+ threads (GUI modes, May–June 2026; secondary), Hiddify TLS trick guidance (community-recommended 100–200 bytes / 10–20 ms as related GUI convention)
- H2MP local reports: `research/client-subscription-capabilities.md`, `research/native-subscription-final-report.md`, `implementation/internal/clientconfig/native.go`, `implementation/internal/domain/subscription.go`

---

## Appendix A — Security and redaction rules used in this report

- No real tokens, passwords, private keys, certificate key material, panel admin credentials, VPS IPs or hostnames of production deployments are included. Placeholders `REDACTED`, `node.example.com`, `realm.example.com`, `*.example.com` are used.
- Do not embed `trafficStats.secret`, realm tokens, ECH private keys, client keys, or auth backend URLs containing credentials into generated subscriptions or logs.
- H2MP generated configs must keep `insecure: false` and fail closed on pin/CA mismatches; never silently enable `insecure` or weaken SNI verification to accommodate fragment/TLS experiments.

## Appendix B — Fragment compatibility matrix (focused)

| Client / core | TLS over TCP fragmentation field | TLS record fragmentation | Works on Hysteria2/QUIC? | GUI-only fragmentation |
|---|---|---|---|---|
| Xray v26.12.22 | `finalmask.tcp` type `fragment` (packets/lengths/delays/maxSplit) | via `packets:"tlshello"` (TLS record splitting) | **No/Inert** (UDP Hysteria transport ignores TCP mask) | No |
| sing-box v1.14.11 | `tls.fragment: true` (SNI-label segments, ACK wait) | `tls.record_fragment: true` | **No/Inert on QUIC** (docs: only ECH supported in QUIC) | No |
| sing-box v1.15+ | `tls.fragment: "segment"` or `"disorder"` | `tls.fragment: "record"` (old fields deprecated) | **No/Inert on QUIC** | No |
| Hysteria 2 Core | No TCP/TLS fragment field | No | Gecko only (QUIC long-header UDP fragmentation) | No |
| Mihomo v1.19.36 | No Hysteria2 TLS fragment field | No | No TLS fragment; Gecko available for QUIC obfuscation | No |
| Starifly NekoBox/NekoBox+ | GUI “traffic fragmentation” starifly/Exclave; base source emits legacy direct outbound `fragment: {length, interval}` and `detour`/TCP route | GUI/legacy direct-outbound map (not Xray/sing-box 1.14 `tls.*`) | **No** for Hysteria2 QUIC/UDP; TLS-over-TCP only | Yes: source defaults `enable=false`, length `100-200`, interval `10-20`; NekoBox+ modes off/starifly/Exclave/ByeDPI secondary |
| Starifly ByeDPI | separate DPI bypass | separate | Not TLS ClientHello fragmentation; not H2MP config field | Yes |

*End of report.*
