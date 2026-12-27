package app

import (
	"context"
	"fmt"
	"net"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/domain"
)

// DiagnosticCheck is one actionable connectivity/configuration result.
type DiagnosticCheck struct {
	ID     string `json:"id"`
	Status string `json:"status"` // pass | warn | fail | unverified
	Title  string `json:"title"`
	Detail string `json:"detail"`
	Action string `json:"action,omitempty"`
}

// InstanceDiagnosticsView is the redacted, state-verified diagnostics view.
type InstanceDiagnosticsView struct {
	InstanceID                string            `json:"instance_id"`
	InstanceName              string            `json:"instance_name"`
	InstanceStatus            string            `json:"instance_status"`
	AuthMode                  string            `json:"auth_mode"`
	ConfigGeneration          int64             `json:"config_generation"`
	ListenAddress             string            `json:"listen_address"`
	ListenPort                int               `json:"listen_port"`
	LocalUDPListenerBound     bool              `json:"local_udp_listener_bound"`
	Hostname                  string            `json:"hostname"`
	DNSAddresses              []string          `json:"dns_addresses"`
	DNSError                  string            `json:"dns_error,omitempty"`
	CertificateFingerprint    string            `json:"certificate_fingerprint,omitempty"`
	CertificateTrusted        bool              `json:"certificate_trusted"`
	CertificateNotAfter       *time.Time        `json:"certificate_not_after,omitempty"`
	CertificateSource         string            `json:"certificate_source,omitempty"`
	LinkedProfiles            []string          `json:"linked_profiles"`
	DefaultProfileLinked      bool              `json:"default_profile_linked"`
	LocalFirewallAvailable    bool              `json:"local_firewall_available"`
	LocalFirewallRules        int               `json:"local_firewall_rules"`
	LocalFirewallActualKnown  bool              `json:"local_firewall_actual_known"`
	LocalFirewallTablePresent bool              `json:"local_firewall_table_present"`
	LocalFirewallError        string            `json:"local_firewall_error,omitempty"`
	ProviderFirewallVerified  bool              `json:"provider_firewall_verified"`
	ECHPublicName             string            `json:"ech_public_name,omitempty"`
	ECHConfigList             string            `json:"ech_config_list,omitempty"`
	ECHCertificateCovered     bool              `json:"ech_certificate_covered"`
	ECHDNSResolved            bool              `json:"ech_dns_resolved"`
	HoppingProfileID          string            `json:"hopping_profile_id,omitempty"`
	HoppingPortSet            string            `json:"hopping_port_set,omitempty"`
	HoppingStatus             string            `json:"hopping_status,omitempty"`
	Checks                    []DiagnosticCheck `json:"checks"`
}

// InstanceDiagnostics composes live state checks for one instance. It never
// claims external UDP reachability from a local listener: provider/network
// firewalls are reported as unverified by design.
func (s *Service) InstanceDiagnostics(ctx context.Context, principal *Principal, id domain.ID) (InstanceDiagnosticsView, error) {
	var out InstanceDiagnosticsView
	if err := s.Authorize(ctx, principal, "instance:read"); err != nil {
		return out, err
	}
	scope, err := domain.NewTenantScope(principal.TenantID)
	if err != nil {
		return out, err
	}
	instance, err := s.store.Instances().Get(ctx, scope, id)
	if err != nil {
		return out, err
	}
	s.reconcileInstanceAuthMode(ctx, scope, &instance)
	out.InstanceID = string(instance.ID)
	out.InstanceName = instance.Name
	out.InstanceStatus = string(instance.Status)
	out.AuthMode = string(instance.AuthMode)
	out.Checks = []DiagnosticCheck{}
	out.DNSAddresses = []string{}
	out.LinkedProfiles = []string{}

	var doc core.ConfigDocument
	if instance.ActiveConfigID != nil {
		if cfg, cfgErr := s.store.Configurations().Get(ctx, scope, *instance.ActiveConfigID); cfgErr == nil {
			out.ConfigGeneration = cfg.Generation
			if d, decErr := s.decryptConfigDocument(ctx, scope, cfg); decErr == nil {
				doc = d
			}
		}
	}

	// Listener/config checks (local only).
	if instance.ActiveConfigID == nil || doc.ConfigSHA256 == "" {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "config", Status: "fail", Title: "Active configuration", Detail: "Instance has no applied configuration revision.", Action: "Open the instance Config editor, save a revision and click Apply."})
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "config", Status: "pass", Title: "Active configuration", Detail: fmt.Sprintf("Generation %d is active and observed.", out.ConfigGeneration)})
	}
	host, portRaw, splitErr := net.SplitHostPort(strings.TrimSpace(doc.Input.Listen))
	if splitErr == nil {
		out.ListenAddress = doc.Input.Listen
		if p, convErr := net.LookupPort("udp", portRaw); convErr == nil {
			out.ListenPort = p
		} else {
			fmt.Sscanf(portRaw, "%d", &out.ListenPort)
		}
		_ = host
	}
	if out.ListenPort > 0 {
		pc, bindErr := net.ListenPacket("udp", fmt.Sprintf(":%d", out.ListenPort))
		if bindErr != nil {
			// Address busy: a local UDP listener is bound on this port.
			out.LocalUDPListenerBound = true
		} else {
			_ = pc.Close()
			out.LocalUDPListenerBound = false
		}
	}
	if out.LocalUDPListenerBound && instance.Status == domain.InstanceRunning {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "listener", Status: "pass", Title: "Local UDP listener", Detail: fmt.Sprintf("Hysteria is running and a local UDP socket is bound on port %d.", out.ListenPort)})
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "listener", Status: "fail", Title: "Local UDP listener", Detail: fmt.Sprintf("No running local UDP listener detected for port %d (instance status %s).", out.ListenPort, instance.Status), Action: "Apply the active configuration / Start the instance."})
	}

	// Authentication consistency + integration check.
	actualAuth := strings.ToLower(strings.TrimSpace(doc.Input.Auth.Type))
	if actualAuth == "" {
		actualAuth = string(instance.AuthMode)
	}
	if actualAuth == "http" {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "auth", Status: "pass", Title: "Authentication mode", Detail: "Platform-managed HTTP callback authentication is active (h2mp-authd); panel users/subscriptions authenticate through the control plane."})
	} else if actualAuth == "password" || actualAuth == "userpass" {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "auth", Status: "warn", Title: "Authentication mode", Detail: fmt.Sprintf("Static %s authentication is configured on the Core. Panel-managed user/subscription credentials are not checked by the Core in this mode; use HTTP callback auth for multi-user subscriptions.", actualAuth), Action: "For panel-managed users and subscriptions choose HTTP auth callback (platform managed)."})
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "auth", Status: "fail", Title: "Authentication mode", Detail: fmt.Sprintf("Instance uses unsupported %s authentication.", actualAuth), Action: "Choose HTTP auth callback (platform managed) or static password."})
	}
	if string(instance.AuthMode) != string(authModeFor(actualAuth)) {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "auth_metadata", Status: "warn", Title: "Auth metadata consistency", Detail: "Persisted auth mode differed from the active configuration and was reconciled."})
	}

	// Server-side transport capabilities shared with subscription variants.
	if doc.Input.Obfs != nil && doc.Input.Obfs.Type != "" {
		detail := fmt.Sprintf("%s obfuscation is enabled; every generated subscription variant matches the server obfuscation type and configured password.", doc.Input.Obfs.Type)
		if doc.Input.Obfs.Type == "gecko" {
			detail = fmt.Sprintf("Gecko obfuscation is enabled (packet size %d-%d bytes); every generated subscription variant uses Gecko with matching bounds.", doc.Input.Obfs.MinPacketSize, doc.Input.Obfs.MaxPacketSize)
		}
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "obfs", Status: "pass", Title: "QUIC obfuscation", Detail: detail})
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "obfs", Status: "warn", Title: "QUIC obfuscation", Detail: "No QUIC obfuscation is configured; ISP/DPI networks that block or throttle QUIC/HTTP3 may prevent connections.", Action: "Optionally enable Salamander or Gecko in the instance Config editor, save a revision and Apply."})
	}
	if doc.Input.TLS.ECH != nil && doc.Input.TLS.ECH.Enabled {
		out.ECHPublicName = doc.Input.TLS.ECH.PublicName
		detail := "ECH is enabled with server-side key material."
		if list, listErr := core.ECHConfigListBase64(doc.Input.TLS.ECH.KeyPEM); listErr == nil {
			out.ECHConfigList = list
			detail = fmt.Sprintf("ECH is enabled (public name %s); ECHConfigList is derived from the server key and distributed to compatible subscription formats.", doc.Input.TLS.ECH.PublicName)
		} else {
			out.Checks = append(out.Checks, DiagnosticCheck{ID: "ech", Status: "fail", Title: "Encrypted Client Hello", Detail: "ECH is enabled but the server ECH key material is invalid."})
		}
		if out.ECHPublicName != "" {
			publicName := strings.ToLower(strings.TrimSpace(out.ECHPublicName))
			covered := false
			for _, san := range doc.Certificate.SANs {
				s := strings.ToLower(strings.TrimSpace(san))
				if s == publicName || (strings.HasPrefix(s, "*.") && strings.HasSuffix(publicName, s[1:])) {
					covered = true
					break
				}
			}
			out.ECHCertificateCovered = covered
			if !covered {
				out.Checks = append(out.Checks, DiagnosticCheck{ID: "ech_certificate", Status: "fail", Title: "ECH public name certificate", Detail: fmt.Sprintf("Server certificate SANs do not cover ECH public name %s; real ECH handshakes require certificate authentication for the outer public name.", publicName), Action: "Use the configuration/apex domain as ECH public name or issue a trusted certificate covering it, then save/apply a new revision."})
			}
			if net.ParseIP(publicName) == nil {
				lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
				addrs, lookupErr := net.DefaultResolver.LookupHost(lookupCtx, publicName)
				cancel()
				if lookupErr == nil && len(addrs) > 0 {
					out.ECHDNSResolved = true
				} else {
					out.Checks = append(out.Checks, DiagnosticCheck{ID: "ech_dns", Status: "fail", Title: "ECH public name DNS", Detail: fmt.Sprintf("ECH public name %s does not resolve; clients need the outer public name to resolve to this endpoint.", publicName), Action: "Use the configuration/apex domain as ECH public name or create DNS A/AAAA records for the public name."})
				}
			}
		}
		if out.ECHConfigList != "" {
			out.Checks = append(out.Checks, DiagnosticCheck{ID: "ech", Status: "pass", Title: "Encrypted Client Hello", Detail: detail})
		}
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "ech", Status: "warn", Title: "Encrypted Client Hello", Detail: "ECH is not configured; subscription variants omit ECH rather than guessing a config."})
	}
	out.Checks = append(out.Checks, DiagnosticCheck{
		ID: "quic_handshake_shaping", Status: "pass", Title: "QUIC handshake shaping / fragmentation",
		Detail: "Hysteria2 runs over QUIC/UDP. Gecko is the only protocol-native handshake fragmentation/padding option (experimental, matched server/client). Xray finalmask.tcp.fragment and sing-box tls.fragment/record_fragment are TCP/TLS-only and inert for Hysteria2; Starifly/Exclave GUI fragmentation is external TLS-over-TCP-only tooling and is not embeddable.",
	})
	if doc.Input.Congestion != nil || doc.Input.Bandwidth != nil || doc.Input.IgnoreClientBandwidth {
		parts := []string{}
		if doc.Input.Congestion != nil {
			if doc.Input.Congestion.Type == "bbr" {
				parts = append(parts, fmt.Sprintf("congestion=%s/%s", doc.Input.Congestion.Type, doc.Input.Congestion.BBRProfile))
			} else {
				parts = append(parts, fmt.Sprintf("congestion=%s", doc.Input.Congestion.Type))
			}
		}
		if doc.Input.Bandwidth != nil {
			parts = append(parts, fmt.Sprintf("server bandwidth up=%d Mbps down=%d Mbps disableLossCompensation=%t", doc.Input.Bandwidth.UpMbps, doc.Input.Bandwidth.DownMbps, doc.Input.Bandwidth.DisableLossCompensation))
		}
		if doc.Input.IgnoreClientBandwidth {
			parts = append(parts, "ignoreClientBandwidth=true (Brutal client variants omitted)")
		}
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "congestion", Status: "pass", Title: "Congestion and bandwidth policy", Detail: strings.Join(parts, "; ") + "."})
	}

	// Active port-hopping dependency check (server profile + firewall + client distribution).
	if hop, hopErr := s.store.Hopping().GetActiveForInstance(ctx, scope, instance.ID); hopErr == nil && hop.DeletedAt == nil {
		out.HoppingProfileID = string(hop.ID)
		out.HoppingPortSet = hop.PortSet
		out.HoppingStatus = hop.Status
		status := "pass"
		detail := fmt.Sprintf("Port Hopping profile %s is enabled (%s, UDP %s, interval %s).", hop.Name, hop.Status, hop.PortSet, hoppingIntervalLabel(hop))
		action := ""
		if hop.Status != "active" {
			status = "warn"
			detail += " Apply the profile to create/verify the helper redirect rules; subscriptions include the port set only after apply succeeds."
			action = "Open Port hopping and click Apply (or reconcile firewall), then test multiple ports from a client."
		}
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "hopping", Status: status, Title: "Port Hopping", Detail: detail, Action: action})
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "hopping", Status: "warn", Title: "Port Hopping", Detail: "No active Port Hopping profile is linked to this Interface; hopping variants are omitted from subscriptions with an explicit exclusion."})
	}

	// DNS check for the first concrete hostname SAN.
	for _, san := range doc.Input.TLS.SANs {
		candidate := strings.ToLower(strings.TrimSpace(san))
		if candidate == "" || net.ParseIP(candidate) != nil || strings.HasPrefix(candidate, "*.") {
			continue
		}
		out.Hostname = candidate
		break
	}
	if out.Hostname != "" {
		lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		addrs, lookupErr := net.DefaultResolver.LookupHost(lookupCtx, out.Hostname)
		cancel()
		if lookupErr != nil || len(addrs) == 0 {
			out.DNSError = "hostname did not resolve"
			if lookupErr != nil {
				out.DNSError = safeDiagnosticError(lookupErr)
			}
			out.Checks = append(out.Checks, DiagnosticCheck{ID: "dns", Status: "fail", Title: "DNS resolution", Detail: fmt.Sprintf("%s did not resolve (%s).", out.Hostname, out.DNSError), Action: "Create/verify the DNS A/AAAA record for this hostname at your DNS provider."})
		} else {
			out.DNSAddresses = append(out.DNSAddresses, addrs...)
			out.Checks = append(out.Checks, DiagnosticCheck{ID: "dns", Status: "pass", Title: "DNS resolution", Detail: fmt.Sprintf("%s resolves to %s.", out.Hostname, strings.Join(addrs, ", "))})
		}
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "dns", Status: "warn", Title: "DNS resolution", Detail: "No hostname SAN configured on the instance; set a DNS SAN to verify DNS."})
	}

	// TLS certificate check and trust source.
	out.CertificateFingerprint = doc.Certificate.FingerprintSHA256
	if !doc.Certificate.NotAfter.IsZero() {
		na := doc.Certificate.NotAfter
		out.CertificateNotAfter = &na
	}
	if doc.Certificate.FingerprintSHA256 != "" {
		if cert, certErr := s.store.Certificates().GetByFingerprint(ctx, scope, doc.Certificate.FingerprintSHA256); certErr == nil {
			out.CertificateSource = string(cert.Origin)
			if cert.Origin != domain.CertificateOriginSelfSigned && cert.Issuer != cert.Subject {
				out.CertificateTrusted = true
			}
		}
	}
	if out.CertificateTrusted {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "tls", Status: "pass", Title: "TLS certificate", Detail: fmt.Sprintf("Trusted certificate in use (source: %s); subscription clients verify TLS without pinning.", out.CertificateSource)})
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "tls", Status: "warn", Title: "TLS certificate", Detail: "Instance uses a self-signed certificate. URI, Xray, Mihomo and native sing-box subscriptions are pinned automatically with correct format-specific pin types; legacy minimal Clash/sing-box formats omit pins and require a trusted certificate.", Action: "Issue/import a trusted certificate covering the instance hostname, or save a new config revision to auto-select an existing trusted certificate, then Apply."})
	}

	// Access profile linkage.
	profiles, profErr := s.store.AccessProfiles().List(ctx, scope, 500)
	if profErr == nil {
		for _, p := range profiles {
			links, linkErr := s.store.ProfileInstances().ListInstanceLinks(ctx, scope, p.ID)
			if linkErr != nil {
				continue
			}
			for _, link := range links {
				if link.InstanceID == instance.ID {
					out.LinkedProfiles = append(out.LinkedProfiles, p.Name)
					if p.IsDefault {
						out.DefaultProfileLinked = true
					}
					break
				}
			}
		}
	}
	if len(out.LinkedProfiles) > 0 {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "profiles", Status: "pass", Title: "Access profiles", Detail: fmt.Sprintf("Linked to access profile(s): %s.", strings.Join(out.LinkedProfiles, ", "))})
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "profiles", Status: "fail", Title: "Access profiles", Detail: "No access profile is linked to this instance; subscriptions cannot render.", Action: "Open Access profiles, edit the profile and link this instance."})
	}

	// Local H2MP-managed firewall state (inet h2mp only) when permitted.
	if principal != nil && principal.HasPermission("firewall:read") {
		if plan, planErr := s.PlanFirewall(ctx, principal); planErr == nil {
			out.LocalFirewallAvailable = true
			out.LocalFirewallRules = plan.DesiredRules
			out.LocalFirewallActualKnown = plan.ActualKnown
			out.LocalFirewallTablePresent = plan.Observed.TablePresent
			localStatus := "pass"
			detail := fmt.Sprintf("H2MP-managed inet h2mp table: %d desired rule(s), observed=%v, table_present=%v. Only inet h2mp is managed; host/provider firewalls outside it are not inspected.", plan.DesiredRules, plan.ActualKnown, plan.Observed.TablePresent)
			if !plan.ActualKnown {
				localStatus = "warn"
			}
			out.Checks = append(out.Checks, DiagnosticCheck{ID: "local_firewall", Status: localStatus, Title: "Local H2MP firewall", Detail: detail, Action: "Open Infrastructure -> Firewall to manage H2MP-owned local rules; unrelated tables are never modified."})
		} else {
			out.LocalFirewallError = safeDiagnosticError(planErr)
			out.Checks = append(out.Checks, DiagnosticCheck{ID: "local_firewall", Status: "warn", Title: "Local H2MP firewall", Detail: "Local firewall state unavailable: " + out.LocalFirewallError})
		}
	} else {
		out.LocalFirewallError = "firewall:read permission required"
	}

	// Provider/network firewall cannot be probed from inside the host.
	out.ProviderFirewallVerified = false
	out.Checks = append(out.Checks, DiagnosticCheck{ID: "provider_firewall", Status: "unverified", Title: "Provider/network firewall", Detail: fmt.Sprintf("External UDP reachability to port %d cannot be verified from the server; a created local rule or listener does not prove the provider firewall allows inbound UDP. H2MP has no supported VPS/network provider firewall API integration and reports provider rules BLOCKED/NOT VERIFIED.", out.ListenPort), Action: fmt.Sprintf("In your VPS provider firewall/security group allow inbound UDP %d, then test from an external client or UDP port checker. Review Infrastructure -> Firewall for the per-port local/provider reconciliation report.", out.ListenPort)})

	// Instance running state summary.
	if instance.Status == domain.InstanceRunning {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "service", Status: "pass", Title: "Instance service", Detail: "Instance status is running."})
	} else {
		out.Checks = append(out.Checks, DiagnosticCheck{ID: "service", Status: "fail", Title: "Instance service", Detail: fmt.Sprintf("Instance status is %s.", instance.Status), Action: "Apply an active configuration revision and Start the instance."})
	}
	return out, nil
}

func safeDiagnosticError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	for _, word := range []string{"token", "secret", "password", "key"} {
		if strings.Contains(strings.ToLower(msg), word) {
			return "diagnostic failed"
		}
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}
