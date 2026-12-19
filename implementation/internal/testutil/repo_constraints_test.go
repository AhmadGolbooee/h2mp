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
		"cmd/h2mp/main.go",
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
		"scripts/acceptance-m0.ps1", "scripts/acceptance-m0.sh",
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

	// M0 must not contain later-milestone source binaries or code outside the placeholder layout.
	for _, dir := range []string{"cmd", "migrations", "web", "deploy"} {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			switch dir {
			case "cmd":
				if name != "h2mp" {
					t.Fatalf("unexpected M0 cmd entry: %s", name)
				}
			case "migrations":
				if name != "README.md" {
					t.Fatalf("M0 migrations must contain only README.md, found %s", name)
				}
			case "web", "deploy":
				if name != "README.md" {
					t.Fatalf("M0 %s must contain only README.md, found %s", dir, name)
				}
			}
		}
	}

	if info, err := os.Stat(filepath.Join(root, "go.sum")); err == nil && info.Size() > 0 {
		t.Fatal("M0 go.sum must be absent/empty (stdlib only)")
	}
}

func TestM0StaticConstraints(t *testing.T) {
	root := m0RepoRoot(t)

	// go.mod must be stdlib-only and pinned as specified.
	modBytes, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	var directives []string
	for _, line := range strings.Split(string(modBytes), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		directives = append(directives, line)
	}
	if len(directives) != 2 || directives[0] != "module h2mp.local/h2mp" || directives[1] != "go 1.26.0" {
		t.Fatalf("unexpected go.mod directives: %#v", directives)
	}
	for _, forbiddenDirective := range []string{"require", "replace", "exclude", "retract"} {
		if strings.HasPrefix(string(modBytes), forbiddenDirective) || strings.Contains(string(modBytes), "\n"+forbiddenDirective+" ") || strings.Contains(string(modBytes), "\n"+forbiddenDirective+"(") {
			t.Fatalf("go.mod contains forbidden directive %q", forbiddenDirective)
		}
	}

	forbiddenImports := map[string]bool{
		"os/exec": true, "os/signal": true, "syscall": true, "C": true,
		"net": true, "net/http": true, "net/rpc": true, "net/smtp": true,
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
			if forbiddenImports[importPath] {
				t.Fatalf("forbidden import %q in %s", importPath, rel)
			}
			first := importPath
			if slash := strings.IndexByte(importPath, '/'); slash >= 0 {
				first = importPath[:slash]
			}
			isInternal := importPath == "h2mp.local/h2mp" || strings.HasPrefix(importPath, "h2mp.local/h2mp/")
			if !isInternal && strings.Contains(first, ".") {
				t.Fatalf("third-party import %q in %s is not allowed in M0", importPath, rel)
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
		for _, token := range []string{`"os/exec"`, "syscall.Exec", "sh -c", "powershell -c", "cmd.exe /c"} {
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
