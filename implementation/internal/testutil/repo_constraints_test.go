package testutil_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func m0RepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate repository root")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("go.mod not found at repository root %s: %v", root, err)
	}
	return root
}

func m0Walk(t *testing.T, root string, fn func(path, rel string)) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch d.Name() {
			case ".git", "dist", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		fn(path, rel)
		return nil
	})
	if err != nil {
		t.Fatalf("walk repository: %v", err)
	}
}

func TestM0RequiredLayout(t *testing.T) {
	root := m0RepoRoot(t)
	required := []string{
		"go.mod", ".gitignore", ".editorconfig", "Makefile",
		"cmd/h2mp/main.go", "cmd/h2mp-server/main.go", "cmd/h2mp-helper/main.go",
		"internal/cli/cli.go", "internal/version/version.go",
		"internal/config/config.go", "internal/logging/logging.go",
		"internal/release/manifest.go", "internal/domain/domain.go",
		"internal/store/doc.go", "internal/testutil/testutil.go",
		"migrations/README.md", "web/README.md", "deploy/README.md",
		"docs/architecture-baseline.md", "docs/development.md",
		"docs/provenance-and-dependencies.md", "docs/threat-model.md",
		"scripts/build.ps1", "scripts/build.sh",
		"scripts/ci.ps1", "scripts/ci.sh",
		"scripts/static-check.ps1", "scripts/static-check.sh",
		"scripts/manifest-verify.ps1", "scripts/manifest-verify.sh",
		"scripts/acceptance-m0.ps1", "scripts/acceptance-m0.sh", "scripts/m3-linux-tests.ps1",
		"scripts/m4-linux-tests.ps1",
		"ci/README.md", "ci/m0-ci.yml.example",
	}
	for _, rel := range required {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("required M0 file missing: %s (%v)", rel, err)
		}
		if info.IsDir() || info.Size() == 0 {
			t.Fatalf("required M0 file is empty or directory: %s", rel)
		}
	}
	for _, dir := range []string{"cmd", "migrations", "web", "deploy"} {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			switch dir {
			case "cmd":
				if name != "h2mp" && name != "h2mp-server" && name != "h2mp-helper" && name != "h2mp-agent" && name != "h2mp-authd" && name != "h2mp-wizard" {
					t.Fatalf("unexpected cmd entry: %s", name)
				}
			case "migrations":
				if name != "README.md" {
					t.Fatalf("root migrations placeholder must contain only README.md, found %s", name)
				}
			case "web":
				// M9 embeds the Vue 3 SPA toolchain under web/.
				switch name {
				case "README.md", "package.json", "package-lock.json", "tsconfig.json", "vite.config.ts", "vitest.config.ts", "eslint.config.js", "playwright.config.ts", "index.html", "src", "tests", "public", "node_modules", "go.mod", "test-results", "playwright-report":
				default:
					t.Fatalf("%s contains unexpected entry %s", dir, name)
				}
			case "deploy":
				if name != "README.md" {
					t.Fatalf("%s must contain only README.md, found %s", dir, name)
				}
			}
		}
	}
}

func TestM1RequiredLayout(t *testing.T) {
	root := m0RepoRoot(t)
	required := []string{
		"internal/domain/errors.go", "internal/domain/ids.go", "internal/domain/validation.go",
		"internal/domain/identity.go", "internal/domain/operations.go",
		"internal/domain/accounting.go", "internal/domain/audit.go",
		"internal/crypto/masterkey.go", "internal/crypto/envelope.go",
		"internal/store/store.go", "internal/store/errors.go",
		"internal/store/migrations/migrations.go", "internal/store/migrations/runner.go",
		"internal/store/migrations/sqlite/0001_identity_audit.sql",
		"internal/store/migrations/sqlite/0002_servers_instances_ops.sql",
		"internal/store/migrations/sqlite/0003_users_accounting.sql",
		"internal/store/migrations/sqlite/0004_certs_backups_monitoring.sql",
		"internal/store/migrations/postgres/0001_identity_audit.sql",
		"internal/store/migrations/postgres/0002_servers_instances_ops.sql",
		"internal/store/migrations/postgres/0003_users_accounting.sql",
		"internal/store/migrations/postgres/0004_certs_backups_monitoring.sql",
		"internal/store/sqlite/sqlite.go", "internal/store/sqlite/repositories.go", "internal/store/sqlite/usage.go",
		"internal/store/postgres/postgres.go", "internal/store/postgres/repositories.go", "internal/store/postgres/usage.go",
		"internal/store/storetest/contract.go",
		"docs/persistence.md",
		"internal/store/migrations/sqlite/0005_m2_identity_audit.sql",
		"internal/store/migrations/postgres/0005_m2_identity_audit.sql",
		"internal/crypto/password.go", "internal/crypto/token.go", "internal/crypto/totp.go",
		"internal/app/service.go", "internal/app/auth.go", "internal/app/rbac.go",
		"internal/app/admins.go", "internal/app/roles.go", "internal/app/apikeys.go",
		"internal/app/audit_query.go", "internal/app/idempotency.go", "internal/app/cursor.go",
		"internal/api/handler.go", "internal/api/routes.go", "internal/api/problem.go",
		"internal/api/handlers_auth.go", "internal/api/handlers_admins.go", "internal/api/handlers_roles.go",
		"internal/api/handlers_keys.go", "internal/api/handlers_audit.go", "internal/api/handlers_system.go",
		"internal/server/server.go", "internal/server/cli.go",
		"cmd/h2mp-server/main.go",
		"docs/identity-api.md",
		"internal/helper/protocol.go", "internal/helper/server.go", "internal/helper/client.go",
		"internal/helper/files_linux.go", "internal/helper/firewall.go", "internal/helper/firewall_linux.go",
		"internal/helper/systemd_linux.go", "internal/helper/install.go",
		"internal/helper/units/h2mp-helper.service", "internal/helper/units/h2mp-server.service",
		"internal/helper/units/h2mp-instance@.service",
		"internal/helper/root_linux_test.go",
		"docs/helper-protocol.md",
		"internal/domain/agent.go", "internal/agentproto/protocol.go", "internal/ops/registry.go",
		"internal/ops/engine.go", "internal/agentgw/server.go", "internal/agentgw/handler.go",
		"internal/agent/config.go", "internal/agent/runtime.go", "internal/agent/journal.go",
		"internal/agent/audit.go", "internal/agent/cache.go", "internal/agent/helper.go",
		"internal/agent/client.go", "internal/agent/state.go",
		"cmd/h2mp-agent/main.go", "internal/helper/units/h2mp-agent.service",
		"docs/agent-operations.md",
		"internal/core/pin.go", "internal/core/config.go", "internal/core/cert.go",
		"internal/core/document.go", "internal/core/stats.go",
		"internal/app/instances.go", "internal/api/handlers_instances.go",
		"internal/domain/core.go", "internal/store/storetest/contract_m5.go",
		"scripts/build-core.ps1", "scripts/build-core.sh", "scripts/m5-linux-tests.ps1",
		"docs/core-integration.md", "internal/helper/m5_integration_linux_test.go",
		"cmd/h2mp-authd/main.go", "internal/authd/types.go", "internal/authd/keys.go",
		"internal/authd/snapshot.go", "internal/authd/ratelimit.go", "internal/authd/config.go",
		"internal/authd/pki.go", "internal/authd/daemon.go", "internal/authd/cpclient.go",
		"internal/authd/auditqueue.go", "internal/authd/peercred_linux.go",
		"internal/authd/peercred_other.go", "internal/authd/strictjson.go",
		"internal/domain/authd.go", "internal/app/authd.go", "internal/app/instances_m6.go",
		"internal/api/handlers_users.go", "internal/server/authd_internal.go",
		"internal/server/peercred_linux.go", "internal/server/peercred_other.go",
		"internal/store/sqlite/authd.go", "internal/store/postgres/authd.go",
		"internal/store/storetest/contract_m6.go",
		"internal/helper/units/h2mp-authd.service", "internal/helper/m6_integration_linux_test.go",
		"scripts/m6-linux-tests.ps1", "docs/authd.md",
	}
	for _, rel := range required {
		info, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatalf("required M1 file missing: %s (%v)", rel, err)
		}
		if info.IsDir() || info.Size() == 0 {
			t.Fatalf("required M1 file is empty or directory: %s", rel)
		}
	}
}

// allowedModules is the M1 dependency allowlist (direct + indirect).
var allowedModules = map[string]bool{
	"github.com/jackc/pgx/v5":          true,
	"modernc.org/sqlite":               true,
	"github.com/dustin/go-humanize":    true,
	"github.com/google/uuid":           true,
	"github.com/jackc/pgpassfile":      true,
	"github.com/jackc/pgservicefile":   true,
	"github.com/jackc/puddle/v2":       true,
	"github.com/mattn/go-isatty":       true,
	"github.com/ncruces/go-strftime":   true,
	"github.com/remyoudompheng/bigfft": true,
	"golang.org/x/crypto":              true,
	"golang.org/x/sync":                true,
	"golang.org/x/sys":                 true,
	"golang.org/x/text":                true,
	"modernc.org/libc":                 true,
	"modernc.org/mathutil":             true,
	"modernc.org/memory":               true,
	"gopkg.in/yaml.v3":                 true,
	"rsc.io/qr":                        true,
}

// allowedThirdPartyImports maps approved dependency imports to the package
// subtree where they are allowed. Only persistence adapters may use them.
var allowedThirdPartyImports = map[string][]string{
	"modernc.org/sqlite":             {"internal/store/sqlite/"},
	"github.com/jackc/pgx/v5/stdlib": {"internal/store/postgres/"},
	"golang.org/x/crypto/argon2":     {"internal/crypto/"},
	"golang.org/x/crypto/acme":       {"internal/acme/"},
	"golang.org/x/sys/unix":          {"internal/helper/", "internal/agentgw/", "internal/authd/", "internal/server/", "internal/agent/"},
	"gopkg.in/yaml.v3":               {"internal/cli/", "internal/clientconfig/"},
	"rsc.io/qr":                      {"internal/clientconfig/"},
}

// m2RestrictedImports limits network/signal/syscall packages to the M2 HTTP
// and server packages. An empty allowlist means forbidden everywhere.
var m2RestrictedImports = map[string][]string{
	"os/exec":   {"internal/helper/", "cmd/h2mp-wizard/"},
	"C":         nil,
	"net":       {"internal/api/", "internal/server/", "internal/helper/", "internal/agentgw/", "internal/agentremote/", "internal/agent/", "internal/core/", "internal/authd/", "internal/cli/", "internal/app/", "internal/clientconfig/", "internal/acme/", "internal/notify/", "cmd/h2mp-wizard/"},
	"net/http":  {"internal/api/", "internal/server/", "internal/agentgw/", "internal/agentremote/", "internal/agent/", "internal/core/", "internal/authd/", "internal/helper/", "internal/cli/", "internal/web/", "internal/acme/", "internal/install/", "internal/notify/", "cmd/h2mp-wizard/"},
	"net/netip": {"internal/api/", "internal/server/", "internal/helper/", "internal/domain/", "internal/network/"},
	"net/url":   {"internal/crypto/", "internal/api/", "internal/server/", "internal/store/postgres/", "internal/store/sqlite/", "internal/core/", "internal/authd/", "internal/agentremote/", "internal/agent/", "internal/cli/", "internal/clientconfig/", "internal/acme/", "internal/notify/", "cmd/h2mp-wizard/"},
	"net/rpc":   nil,
	"net/smtp":  nil,
	"os/signal": {"internal/server/", "cmd/h2mp-server/", "cmd/h2mp-helper/", "cmd/h2mp-agent/", "cmd/h2mp-authd/"},
	"syscall":   {"internal/server/", "cmd/h2mp-server/", "cmd/h2mp-helper/", "cmd/h2mp-agent/", "cmd/h2mp-authd/", "internal/helper/", "internal/monitor/"},
}

func importAllowedInM2(importPath, rel string) bool {
	allowed, restricted := m2RestrictedImports[importPath]
	if !restricted {
		return true
	}
	for _, prefix := range allowed {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	return false
}

func TestM0StaticConstraints(t *testing.T) {
	root := m0RepoRoot(t)

	modBytes, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	lines := strings.Split(string(modBytes), "\n")
	moduleSeen, goSeen := false, false
	inRequire := false
	requireCount := 0
	requiredModules := map[string]bool{}
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "module ") {
			if moduleSeen || line != "module h2mp.local/h2mp" {
				t.Fatalf("unexpected module directive: %q", line)
			}
			moduleSeen = true
			continue
		}
		if strings.HasPrefix(line, "go ") {
			if goSeen || line != "go 1.26.0" {
				t.Fatalf("unexpected go directive: %q", line)
			}
			goSeen = true
			continue
		}
		if strings.HasPrefix(line, "require (") {
			inRequire = true
			continue
		}
		if inRequire && line == ")" {
			inRequire = false
			continue
		}
		if strings.HasPrefix(line, "replace") || strings.HasPrefix(line, "exclude") || strings.HasPrefix(line, "retract") {
			t.Fatalf("forbidden go.mod directive: %q", line)
		}
		if strings.HasPrefix(line, "require ") {
			fields := strings.Fields(line)
			if len(fields) != 3 {
				t.Fatalf("unexpected require line: %q", line)
			}
			module := fields[1]
			if !allowedModules[module] {
				t.Fatalf("unapproved module in go.mod: %s", module)
			}
			requiredModules[module] = true
			requireCount++
			continue
		}
		if inRequire {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				t.Fatalf("unexpected require block line: %q", line)
			}
			module := fields[0]
			if !allowedModules[module] {
				t.Fatalf("unapproved module in go.mod: %s", module)
			}
			requiredModules[module] = true
			requireCount++
			continue
		}
		t.Fatalf("unexpected go.mod line: %q", line)
	}
	if !moduleSeen || !goSeen || requireCount == 0 {
		t.Fatalf("go.mod missing expected directives (module=%v go=%v requires=%d)", moduleSeen, goSeen, requireCount)
	}
	// Both runtime drivers must be present; no unapproved modules are allowed.
	if !requiredModules["modernc.org/sqlite"] || !requiredModules["github.com/jackc/pgx/v5"] {
		t.Fatalf("expected DB driver requirements missing: %#v", requiredModules)
	}

	fset := token.NewFileSet()
	m0Walk(t, root, func(path, rel string) {
		if !strings.HasSuffix(rel, ".go") {
			return
		}
		file, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Fatalf("parse imports %s: %v", rel, parseErr)
		}
		for _, imp := range file.Imports {
			importPath, unquoteErr := strconv.Unquote(imp.Path.Value)
			if unquoteErr != nil {
				t.Fatalf("unquote import in %s: %v", rel, unquoteErr)
			}
			if !importAllowedInM2(importPath, rel) {
				t.Fatalf("forbidden import %q in %s", importPath, rel)
			}
			isInternal := importPath == "h2mp.local/h2mp" || strings.HasPrefix(importPath, "h2mp.local/h2mp/")
			if importPath == "database/sql" && !strings.HasPrefix(rel, "internal/store/") {
				t.Fatalf("database/sql import outside internal/store: %s", rel)
			}
			if isInternal {
				continue
			}
			first := importPath
			if slash := strings.IndexByte(importPath, '/'); slash >= 0 {
				first = importPath[:slash]
			}
			if strings.Contains(first, ".") {
				allowedSubtrees, ok := allowedThirdPartyImports[importPath]
				if !ok {
					t.Fatalf("unapproved third-party import %q in %s", importPath, rel)
				}
				allowedHere := false
				for _, subtree := range allowedSubtrees {
					if strings.HasPrefix(rel, subtree) {
						allowedHere = true
						break
					}
				}
				if !allowedHere {
					t.Fatalf("third-party import %q not allowed in %s (only %v)", importPath, rel, allowedSubtrees)
				}
			}
		}
		if rel == "internal/testutil/repo_constraints_test.go" || strings.HasSuffix(rel, "_test.go") {
			return
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			t.Fatalf("read %s: %v", rel, readErr)
		}
		text := string(content)
		for _, token := range []string{"syscall.Exec", "sh -c", "powershell -c", "cmd.exe /c"} {
			if strings.Contains(text, token) {
				t.Fatalf("forbidden shell/exec pattern %q in product source %s", token, rel)
			}
		}
	})
}

func TestM0SecretScan(t *testing.T) {
	root := m0RepoRoot(t)
	patterns := []struct {
		name string
		re   *regexp.Regexp
	}{
		{"private-key-block", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
		{"aws-access-key", regexp.MustCompile(`AKIA[0-9A-Z]{16}`)},
		{"github-token", regexp.MustCompile(`ghp_[A-Za-z0-9]{30,}`)},
		{"openai-style-key", regexp.MustCompile(`sk-[A-Za-z0-9]{20,}`)},
		{"google-api-key", regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`)},
		{"slack-token", regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`)},
	}
	textExt := map[string]bool{
		".go": true, ".md": true, ".mod": true, ".sum": true, ".ps1": true,
		".sh": true, ".yml": true, ".yaml": true, ".json": true, ".txt": true,
		".sql": true,
	}
	m0Walk(t, root, func(path, rel string) {
		base := filepath.Base(rel)
		ext := filepath.Ext(base)
		if !textExt[ext] && base != "Makefile" && base != ".gitignore" && base != ".editorconfig" {
			return
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		for _, pattern := range patterns {
			if pattern.re.Match(content) {
				t.Fatalf("secret pattern %q matched in %s", pattern.name, rel)
			}
		}
	})
}

func TestM0Provenance(t *testing.T) {
	root := m0RepoRoot(t)
	forbidden := []string{
		"freelink_pass", "Hy2Best2024@", "88888888", "paramiko",
		"slowudp", "Ptechgithub", "hysteria-install",
	}
	m0Walk(t, root, func(path, rel string) {
		if !strings.HasSuffix(rel, ".go") || rel == "internal/testutil/repo_constraints_test.go" {
			return
		}
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		text := string(content)
		for _, token := range forbidden {
			if strings.Contains(text, token) {
				t.Fatalf("forbidden legacy/provenance token %q found in %s", token, rel)
			}
		}
	})
}
