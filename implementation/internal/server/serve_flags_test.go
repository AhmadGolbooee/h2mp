package server

import (
	"flag"
	"testing"
)

// serveFlagSet mirrors the flags consumed by applyServeFlagEnvironment.
func serveFlagSet() (*flag.FlagSet, *string, *string, *string, *string, *string, *string, *string) {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	defaults := DefaultConfig()
	listen := fs.String("listen", defaults.ListenAddr, "")
	tlsCert := fs.String("tls-cert", "", "")
	tlsKey := fs.String("tls-key", "", "")
	httpRedirect := fs.String("http-redirect", "", "")
	trustedProxy := fs.String("trusted-proxy", "", "")
	agentListen := fs.String("agent-listen", "", "")
	agentCADir := fs.String("agent-ca-dir", "", "")
	return fs, listen, tlsCert, tlsKey, httpRedirect, trustedProxy, agentListen, agentCADir
}

func TestServeFlagEnvironmentAppliesWhenFlagsAbsent(t *testing.T) {
	t.Setenv("H2MP_SERVE_LISTEN", "0.0.0.0:443")
	t.Setenv("H2MP_SERVE_TLS_CERT", "/etc/h2mp/panel-tls/panel.crt")
	t.Setenv("H2MP_SERVE_TLS_KEY", "/etc/h2mp/panel-tls/panel.key")
	t.Setenv("H2MP_SERVE_HTTP_REDIRECT", "0.0.0.0:80")
	t.Setenv("H2MP_SERVE_AGENT_LISTEN", "0.0.0.0:8443")
	t.Setenv("H2MP_SERVE_AGENT_CA_DIR", "/var/lib/h2mp/agent-ca")
	t.Setenv("H2MP_UNRELATED_SECRET", "ignored")

	fs, listen, tlsCert, tlsKey, httpRedirect, _, agentListen, agentCADir := serveFlagSet()
	if err := fs.Parse(nil); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.ListenAddr = *listen
	cfg.TLSCertFile = *tlsCert
	cfg.TLSKeyFile = *tlsKey
	cfg.HTTPRedirectAddr = *httpRedirect
	cfg.AgentListenAddr = *agentListen
	cfg.AgentCADir = *agentCADir
	if applied := applyServeFlagEnvironment(fs, &cfg); applied != 6 {
		t.Fatalf("applied=%d want 6", applied)
	}
	if cfg.ListenAddr != "0.0.0.0:443" || cfg.TLSCertFile != "/etc/h2mp/panel-tls/panel.crt" ||
		cfg.TLSKeyFile != "/etc/h2mp/panel-tls/panel.key" || cfg.HTTPRedirectAddr != "0.0.0.0:80" ||
		cfg.AgentListenAddr != "0.0.0.0:8443" || cfg.AgentCADir != "/var/lib/h2mp/agent-ca" {
		t.Fatalf("environment not applied: %+v", cfg)
	}
}

func TestServeFlagEnvironmentExplicitFlagWinsEvenAtDefaultValue(t *testing.T) {
	t.Setenv("H2MP_SERVE_LISTEN", "0.0.0.0:443")
	t.Setenv("H2MP_SERVE_TLS_CERT", "/etc/h2mp/panel-tls/panel.crt")

	fs, listen, tlsCert, tlsKey, httpRedirect, _, agentListen, agentCADir := serveFlagSet()
	// Explicitly passing the default value must still count as an explicit
	// argv flag (detected via fs.Visit), so the environment cannot override it.
	if err := fs.Parse([]string{"--listen", "127.0.0.1:8080"}); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.ListenAddr = *listen
	cfg.TLSCertFile = *tlsCert
	cfg.TLSKeyFile = *tlsKey
	cfg.HTTPRedirectAddr = *httpRedirect
	cfg.AgentListenAddr = *agentListen
	cfg.AgentCADir = *agentCADir
	if applied := applyServeFlagEnvironment(fs, &cfg); applied != 1 {
		t.Fatalf("applied=%d want 1 (only tls-cert)", applied)
	}
	if cfg.ListenAddr != "127.0.0.1:8080" {
		t.Fatalf("explicit --listen was overridden by env: %q", cfg.ListenAddr)
	}
	if cfg.TLSCertFile != "/etc/h2mp/panel-tls/panel.crt" {
		t.Fatalf("non-flag env not applied: %q", cfg.TLSCertFile)
	}
}
