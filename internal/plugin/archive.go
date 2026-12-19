package plugin

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

// validateArchiveEntryName rejects absolute paths, Windows volumes and any
// ".." traversal segment (zip-slip / tar path traversal).
func validateArchiveEntryName(name string) error {
	if name == "" {
		return fmt.Errorf("archive contains an entry with an empty name")
	}
	normalized := strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return fmt.Errorf("archive entry %q has an absolute path", name)
	}
	if len(normalized) >= 2 && normalized[1] == ':' {
		return fmt.Errorf("archive entry %q contains a drive path", name)
	}
	for _, segment := range strings.Split(normalized, "/") {
		if segment == ".." {
			return fmt.Errorf("archive entry %q escapes the extraction directory", name)
		}
	}
	return nil
}

func candidateMatcher(candidates []string) map[string]bool {
	set := map[string]bool{}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		set[c] = true
		if runtime.GOOS == "windows" {
			set[strings.ToLower(c)] = true
		}
	}
	return set
}

func entryMatches(name string, set map[string]bool) bool {
	base := path.Base(strings.ReplaceAll(name, "\\", "/"))
	if set[base] {
		return true
	}
	if runtime.GOOS == "windows" {
		return set[strings.ToLower(base)]
	}
	return false
}

// ExtractBinary extracts the plugin binary from a .tar.gz or .zip archive and
// atomically places it at targetPath with mode 0755. It validates every entry
// name it visits and fails closed on traversal attempts.
func ExtractBinary(archivePath, kind string, candidates []string, targetPath string) error {
	switch kind {
	case "tar.gz":
		return extractTarGz(archivePath, candidates, targetPath)
	case "zip":
		return extractZip(archivePath, candidates, targetPath)
	default:
		return fmt.Errorf("unsupported archive type %q", kind)
	}
}

func extractTarGz(archivePath string, candidates []string, targetPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open archive %s: %w", archivePath, err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("read gzip archive %s: %w", archivePath, err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	set := candidateMatcher(candidates)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read tar archive %s: %w", archivePath, err)
		}
		if err := validateArchiveEntryName(hdr.Name); err != nil {
			return err
		}
		if !entryMatches(hdr.Name, set) {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return fmt.Errorf("archive entry %q is not a regular file", hdr.Name)
		}
		if err := writeExecutableAtomic(targetPath, tr); err != nil {
			return err
		}
		return nil
	}
	return fmt.Errorf("archive %s does not contain the plugin binary (looked for %s)", archivePath, strings.Join(candidates, ", "))
}

func extractZip(archivePath string, candidates []string, targetPath string) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open zip archive %s: %w", archivePath, err)
	}
	defer func() { _ = zr.Close() }()
	set := candidateMatcher(candidates)
	for _, f := range zr.File {
		if err := validateArchiveEntryName(f.Name); err != nil {
			return err
		}
		if !entryMatches(f.Name, set) {
			continue
		}
		if f.FileInfo().IsDir() || !f.FileInfo().Mode().IsRegular() {
			return fmt.Errorf("archive entry %q is not a regular file", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("open archive entry %q: %w", f.Name, err)
		}
		err = writeExecutableAtomic(targetPath, rc)
		_ = rc.Close()
		if err != nil {
			return err
		}
		return nil
	}
	return fmt.Errorf("archive %s does not contain the plugin binary (looked for %s)", archivePath, strings.Join(candidates, ", "))
}

func writeExecutableAtomic(targetPath string, r io.Reader) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create plugin directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".agore-install-*")
	if err != nil {
		return fmt.Errorf("create temporary file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := io.Copy(tmp, io.LimitReader(r, 1<<30)); err != nil {
		cleanup()
		return fmt.Errorf("extract plugin binary: %w", err)
	}
	if err := tmp.Chmod(0o755); err != nil {
		cleanup()
		return fmt.Errorf("set executable mode: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temporary file: %w", err)
	}
	if runtime.GOOS == "windows" {
		_ = os.Remove(targetPath)
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("install binary to %s: %w", targetPath, err)
	}
	return nil
}
