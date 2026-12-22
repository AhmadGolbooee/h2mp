// Command release-tool is the build-time helper for deterministic H2MP
// Standalone release bundles. It is never installed or exposed at runtime.
package main

import (
	"archive/tar"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"h2mp.local/h2mp/internal/core"
	"h2mp.local/h2mp/internal/release"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "keygen":
		return runKeygen(args[1:], stdout, stderr)
	case "sign":
		return runSign(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	case "archive":
		return runArchive(args[1:], stdout, stderr)
	case "version", "-h", "--help", "help":
		fmt.Fprintln(stdout, "release-tool keygen|sign|verify|archive")
		return 0
	default:
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "usage: release-tool keygen --out-dir DIR | sign --dir DIR --version V --commit C --build-date RFC3339 --min-version V --key-file KEY | verify --dir DIR --public-key PUB | archive --dir DIR --out FILE --mtime UNIX")
}

func runKeygen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outDir := fs.String("out-dir", "", "output directory for test/ephemeral release keypair")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || strings.TrimSpace(*outDir) == "" {
		usage(stderr)
		return 2
	}
	if err := os.MkdirAll(*outDir, 0o700); err != nil {
		fmt.Fprintf(stderr, "keygen: mkdir: %v\n", err)
		return 1
	}
	pub, priv, err := release.GenerateSigningKey()
	if err != nil {
		fmt.Fprintf(stderr, "keygen: %v\n", err)
		return 1
	}
	keyPath := filepath.Join(*outDir, "release-signing.key")
	if err := release.WriteSigningKeyFile(keyPath, priv); err != nil {
		fmt.Fprintf(stderr, "keygen: %v\n", err)
		return 1
	}
	pubPath := filepath.Join(*outDir, "release-signing.pub")
	if err := release.WritePublicKeyFile(pubPath, pub); err != nil {
		fmt.Fprintf(stderr, "keygen: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "release signing key: %s (mode 0600 on POSIX)\npublic key: %s\n", keyPath, pubPath)
	fmt.Fprintln(stdout, "Store the private key offline with restricted custody; it is never committed or printed.")
	return 0
}

func runSign(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "staged bundle directory")
	version := fs.String("version", "", "release version")
	commit := fs.String("commit", "", "source commit")
	buildDate := fs.String("build-date", "", "RFC3339 build/commit date")
	minVersion := fs.String("min-version", "", "minimum supported previous release version")
	keyFile := fs.String("key-file", "", "Ed25519 signing key (32-byte hex seed, mode 0600)")
	osName := fs.String("os", "linux", "target OS")
	arch := fs.String("arch", "amd64", "target architecture")
	channel := fs.String("channel", "standalone", "release channel")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 {
		usage(stderr)
		return 2
	}
	if strings.TrimSpace(*dir) == "" || strings.TrimSpace(*version) == "" || strings.TrimSpace(*commit) == "" || strings.TrimSpace(*buildDate) == "" || strings.TrimSpace(*keyFile) == "" {
		usage(stderr)
		return 2
	}
	priv, err := release.LoadSigningKeyFile(*keyFile)
	if err != nil {
		fmt.Fprintf(stderr, "sign: signing key: %v\n", err)
		return 1
	}
	artifacts, err := collectArtifacts(*dir)
	if err != nil {
		fmt.Fprintf(stderr, "sign: %v\n", err)
		return 1
	}
	pin := core.Pinned()
	corePath := filepath.Join(*dir, "core", "hysteria-linux-amd64")
	coreHash, coreSize, err := fileHash(corePath)
	if err != nil {
		fmt.Fprintf(stderr, "sign: verify core artifact: %v\n", err)
		return 1
	}
	if coreHash != pin.SHA256 || coreSize != pin.Size {
		fmt.Fprintf(stderr, "sign: core artifact does not match pinned hash/size\n")
		return 1
	}
	m := release.BundleManifest{
		FormatVersion: release.BundleFormatVersion, Version: strings.TrimSpace(*version),
		Commit: strings.TrimSpace(*commit), BuildDate: strings.TrimSpace(*buildDate), Channel: strings.TrimSpace(*channel),
		OS: strings.TrimSpace(*osName), Arch: strings.TrimSpace(*arch), MinVersion: strings.TrimSpace(*minVersion),
		CoreVersion: pin.Version, CoreCommit: pin.Commit, CoreSHA256: pin.SHA256, CoreSize: pin.Size,
		CreatedAt: strings.TrimSpace(*buildDate), Artifacts: artifacts,
	}
	canonical, err := release.BundleCanonical(m)
	if err != nil {
		fmt.Fprintf(stderr, "sign: manifest: %v\n", err)
		return 1
	}
	sig, err := release.SignBundle(priv, m)
	if err != nil {
		fmt.Fprintf(stderr, "sign: sign: %v\n", err)
		return 1
	}
	pub := priv.Public().(ed25519.PublicKey)
	if err := os.WriteFile(filepath.Join(*dir, "manifest.json"), canonical, 0o644); err != nil {
		fmt.Fprintf(stderr, "sign: write manifest: %v\n", err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(*dir, "manifest.sig"), []byte(hex.EncodeToString(sig)+"\n"), 0o644); err != nil {
		fmt.Fprintf(stderr, "sign: write signature: %v\n", err)
		return 1
	}
	if err := release.WritePublicKeyFile(filepath.Join(*dir, "public.key"), pub); err != nil {
		fmt.Fprintf(stderr, "sign: write public key: %v\n", err)
		return 1
	}
	if err := writeChecksums(*dir, canonical, artifacts); err != nil {
		fmt.Fprintf(stderr, "sign: write checksums: %v\n", err)
		return 1
	}
	manifestHash := sha256Hex(canonical)
	fmt.Fprintf(stdout, "signed bundle %s %s (%s/%s) commit=%s manifest_sha256=%s\n", m.Version, m.Channel, m.OS, m.Arch, m.Commit, manifestHash)
	return 0
}

func runVerify(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "bundle directory")
	pub := fs.String("public-key", "", "trusted Ed25519 public key file")
	jsonOut := fs.Bool("json", false, "emit JSON summary")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || strings.TrimSpace(*dir) == "" || strings.TrimSpace(*pub) == "" {
		usage(stderr)
		return 2
	}
	verified, err := release.VerifyBundleDirectory(*dir, *pub)
	if err != nil {
		if *jsonOut {
			raw, _ := json.Marshal(map[string]any{"ok": false, "error": err.Error()})
			fmt.Fprintln(stdout, string(raw))
		} else {
			fmt.Fprintf(stderr, "verify: %v\n", err)
		}
		return 1
	}
	if err := verifyLayout(verified); err != nil {
		fmt.Fprintf(stderr, "verify: %v\n", err)
		return 1
	}
	summary := map[string]any{
		"ok": true, "version": verified.Manifest.Version, "commit": verified.Manifest.Commit,
		"os": verified.Manifest.OS, "arch": verified.Manifest.Arch,
		"manifest_sha256": verified.ManifestHash, "core_sha256": verified.Manifest.CoreSHA256,
		"artifacts": len(verified.Artifacts),
	}
	if *jsonOut {
		raw, _ := json.Marshal(summary)
		fmt.Fprintln(stdout, string(raw))
		return 0
	}
	fmt.Fprintf(stdout, "VERIFIED %s commit=%s %s/%s artifacts=%d manifest_sha256=%s\n",
		verified.Manifest.Version, verified.Manifest.Commit, verified.Manifest.OS, verified.Manifest.Arch,
		len(verified.Artifacts), verified.ManifestHash)
	return 0
}

func verifyLayout(v release.VerifiedBundle) error {
	if v.Manifest.OS != "linux" || v.Manifest.Arch != "amd64" {
		return fmt.Errorf("unsupported bundle platform %s/%s", v.Manifest.OS, v.Manifest.Arch)
	}
	pin := core.Pinned()
	if v.Manifest.CoreVersion != pin.Version || v.Manifest.CoreCommit != pin.Commit || v.Manifest.CoreSHA256 != pin.SHA256 || v.Manifest.CoreSize != pin.Size {
		return fmt.Errorf("bundle Core pin mismatch")
	}
	for _, required := range []string{
		"bin/h2mp", "bin/h2mp-server", "bin/h2mp-agent", "bin/h2mp-helper", "bin/h2mp-authd",
		"core/hysteria-linux-amd64", "units/h2mp-helper.service", "units/h2mp-server.service",
		"units/h2mp-agent.service", "units/h2mp-authd.service", "units/h2mp-instance@.service",
	} {
		if _, ok := v.Artifacts[required]; !ok {
			return fmt.Errorf("bundle missing required artifact %s", required)
		}
	}
	for rel, artifact := range v.Artifacts {
		want := fmt.Sprintf("%04o", expectedMode(rel))
		if artifact.Mode != want {
			return fmt.Errorf("bundle artifact %s mode %s, want %s", rel, artifact.Mode, want)
		}
	}
	return nil
}

func collectArtifacts(dir string) ([]release.BundleArtifact, error) {
	allowedTop := map[string]bool{"LICENSE": true, "RELEASE-NOTES.md": true, "DEPENDENCY-INVENTORY.md": true, "sbom.json": true}
	var out []release.BundleArtifact
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch rel {
			case ".", "bin", "core", "units", "docs":
				return nil
			}
			return filepath.SkipDir
		}
		if rel == "manifest.json" || rel == "manifest.sig" || rel == "public.key" || rel == "SHA256SUMS" {
			return nil
		}
		if !allowedTop[rel] && !strings.HasPrefix(rel, "bin/") && !strings.HasPrefix(rel, "core/") && !strings.HasPrefix(rel, "units/") && !strings.HasPrefix(rel, "docs/") {
			return fmt.Errorf("unexpected bundle file %s", rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("bundle artifact %s is not a regular file", rel)
		}
		sum, size, err := fileHash(path)
		if err != nil {
			return err
		}
		out = append(out, release.BundleArtifact{Path: rel, SHA256: sum, Size: size, Mode: fmt.Sprintf("%04o", expectedMode(rel))})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func fileHash(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func writeChecksums(dir string, canonical []byte, artifacts []release.BundleArtifact) error {
	var b strings.Builder
	for _, a := range artifacts {
		fmt.Fprintf(&b, "%s  %s\n", a.SHA256, a.Path)
	}
	fmt.Fprintf(&b, "%s  manifest.json\n", sha256Hex(canonical))
	return os.WriteFile(filepath.Join(dir, "SHA256SUMS"), []byte(b.String()), 0o644)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func expectedMode(rel string) int64 {
	if strings.HasPrefix(rel, "bin/") || strings.HasPrefix(rel, "core/") {
		return 0o755
	}
	return 0o644
}

func runArchive(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("archive", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "verified bundle directory")
	outPath := fs.String("out", "", "output .tar.gz path")
	mtimeRaw := fs.String("mtime", "0", "deterministic Unix mtime seconds")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || strings.TrimSpace(*dir) == "" || strings.TrimSpace(*outPath) == "" {
		usage(stderr)
		return 2
	}
	mtimeUnix, err := strconv.ParseInt(strings.TrimSpace(*mtimeRaw), 10, 64)
	if err != nil {
		fmt.Fprintln(stderr, "archive: invalid mtime")
		return 2
	}
	mtime := time.Unix(mtimeUnix, 0).UTC()
	absDir, err := filepath.Abs(*dir)
	if err != nil {
		fmt.Fprintln(stderr, "archive:", err)
		return 1
	}
	base := filepath.Base(absDir)
	var files []string
	err = filepath.WalkDir(absDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(absDir, path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("archive: %s is not a regular file", rel)
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		fmt.Fprintln(stderr, "archive:", err)
		return 1
	}
	sort.Strings(files)
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		fmt.Fprintln(stderr, "archive:", err)
		return 1
	}
	tmpPath := *outPath + ".tmp"
	f, err := os.Create(tmpPath)
	if err != nil {
		fmt.Fprintln(stderr, "archive:", err)
		return 1
	}
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(tmpPath)
	}
	gz := gzip.NewWriter(f)
	gz.Header.ModTime = time.Unix(0, 0).UTC()
	gz.Header.OS = 255
	tw := tar.NewWriter(gz)
	writeDir := func(name string) error {
		return tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeDir, Mode: 0o755, ModTime: mtime, Uid: 0, Gid: 0, Format: tar.FormatPAX})
	}
	if err := writeDir(base + "/"); err != nil {
		cleanup()
		return 1
	}
	seenDirs := map[string]bool{base + "/": true}
	for _, rel := range files {
		parts := strings.Split(rel, "/")
		for i := 1; i < len(parts); i++ {
			d := base + "/" + strings.Join(parts[:i], "/") + "/"
			if !seenDirs[d] {
				if err := writeDir(d); err != nil {
					cleanup()
					return 1
				}
				seenDirs[d] = true
			}
		}
		full := filepath.Join(absDir, filepath.FromSlash(rel))
		data, err := os.ReadFile(full)
		if err != nil {
			cleanup()
			fmt.Fprintln(stderr, "archive:", err)
			return 1
		}
		hdr := &tar.Header{
			Name: base + "/" + rel, Typeflag: tar.TypeReg, Mode: expectedMode(rel),
			Size: int64(len(data)), ModTime: mtime, Uid: 0, Gid: 0, Format: tar.FormatPAX,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			cleanup()
			return 1
		}
		if _, err := tw.Write(data); err != nil {
			cleanup()
			return 1
		}
	}
	if err := tw.Close(); err != nil {
		cleanup()
		return 1
	}
	if err := gz.Close(); err != nil {
		cleanup()
		return 1
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return 1
	}
	if err := os.Rename(tmpPath, *outPath); err != nil {
		_ = os.Remove(tmpPath)
		return 1
	}
	sum, size, err := fileHash(*outPath)
	if err != nil {
		fmt.Fprintln(stderr, "archive:", err)
		return 1
	}
	fmt.Fprintf(stdout, "archived %s sha256=%s size=%d\n", *outPath, sum, size)
	return 0
}
