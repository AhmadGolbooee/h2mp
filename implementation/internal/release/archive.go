package release

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxArchiveEntries = 512
	maxArchiveBytes   = 256 << 20
	maxArchiveFile    = 64 << 20
)

// VerifyBundleArchive safely extracts a deterministic release tar.gz into a
// temporary 0700 directory, verifies its signed manifest against the explicit
// trusted public key and returns the verified bundle. The caller must invoke
// cleanup once finished with the extracted directory.
func VerifyBundleArchive(archivePath, publicKeyPath string) (VerifiedBundle, string, func(), error) {
	var zero VerifiedBundle
	info, err := os.Lstat(archivePath)
	if err != nil {
		return zero, "", nil, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return zero, "", nil, errors.New("bundle archive must be a regular non-symlink file")
	}
	if info.Size() <= 0 || info.Size() > maxArchiveBytes {
		return zero, "", nil, errors.New("bundle archive size is invalid")
	}
	root, err := os.MkdirTemp("", "h2mp-verify-bundle-*")
	if err != nil {
		return zero, "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(root) }
	f, err := os.Open(archivePath)
	if err != nil {
		cleanup()
		return zero, "", nil, err
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		_ = f.Close()
		cleanup()
		return zero, "", nil, errors.New("bundle archive is not valid gzip")
	}
	tr := tar.NewReader(gz)
	entries := 0
	var total int64
	seen := map[string]bool{}
	topDirs := map[string]bool{}
	rootHasManifest := false
	for {
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			_ = gz.Close()
			_ = f.Close()
			cleanup()
			return zero, "", nil, errors.New("bundle archive is corrupt")
		}
		entries++
		if entries > maxArchiveEntries {
			_ = gz.Close()
			_ = f.Close()
			cleanup()
			return zero, "", nil, errors.New("bundle archive has too many entries")
		}
		name := strings.TrimSuffix(hdr.Name, "/")
		if name == "" || name == "." || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\:\x00") {
			_ = gz.Close()
			_ = f.Close()
			cleanup()
			return zero, "", nil, errors.New("bundle archive contains an unsafe path")
		}
		clean := filepath.ToSlash(filepath.Clean(filepath.FromSlash(name)))
		if clean != name || clean == ".." || strings.HasPrefix(clean, "../") {
			_ = gz.Close()
			_ = f.Close()
			cleanup()
			return zero, "", nil, errors.New("bundle archive contains path traversal")
		}
		if seen[clean] {
			_ = gz.Close()
			_ = f.Close()
			cleanup()
			return zero, "", nil, errors.New("bundle archive contains duplicate path")
		}
		seen[clean] = true
		parts := strings.Split(clean, "/")
		topDirs[parts[0]] = true
		if len(parts) == 1 && clean == "manifest.json" {
			rootHasManifest = true
		}
		target := filepath.Join(root, filepath.FromSlash(clean))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o700); err != nil {
				_ = gz.Close()
				_ = f.Close()
				cleanup()
				return zero, "", nil, err
			}
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || hdr.Size > maxArchiveFile {
				_ = gz.Close()
				_ = f.Close()
				cleanup()
				return zero, "", nil, errors.New("bundle archive file is too large")
			}
			total += hdr.Size
			if total > maxArchiveBytes {
				_ = gz.Close()
				_ = f.Close()
				cleanup()
				return zero, "", nil, errors.New("bundle archive is too large")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				_ = gz.Close()
				_ = f.Close()
				cleanup()
				return zero, "", nil, err
			}
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				_ = gz.Close()
				_ = f.Close()
				cleanup()
				return zero, "", nil, err
			}
			written, copyErr := io.Copy(out, io.LimitReader(tr, hdr.Size+1))
			closeErr := out.Close()
			if copyErr != nil || closeErr != nil || written != hdr.Size {
				_ = gz.Close()
				_ = f.Close()
				cleanup()
				return zero, "", nil, errors.New("bundle archive file extraction failed")
			}
			mode := hdr.FileInfo().Mode().Perm()
			if mode&0o022 != 0 || mode&os.ModeSetuid != 0 || mode&os.ModeSetgid != 0 {
				_ = gz.Close()
				_ = f.Close()
				cleanup()
				return zero, "", nil, errors.New("bundle archive contains unsafe file mode")
			}
			if err := os.Chmod(target, mode); err != nil {
				_ = gz.Close()
				_ = f.Close()
				cleanup()
				return zero, "", nil, err
			}
		default:
			_ = gz.Close()
			_ = f.Close()
			cleanup()
			return zero, "", nil, errors.New("bundle archive contains a link or unsupported entry")
		}
	}
	_ = gz.Close()
	_ = f.Close()
	bundleDir := root
	if !rootHasManifest {
		if len(topDirs) != 1 {
			cleanup()
			return zero, "", nil, errors.New("bundle archive must contain one top-level directory")
		}
		for name := range topDirs {
			bundleDir = filepath.Join(root, name)
		}
	}
	verified, err := VerifyBundleDirectory(bundleDir, publicKeyPath)
	if err != nil {
		cleanup()
		return zero, "", nil, err
	}
	return verified, bundleDir, cleanup, nil
}
