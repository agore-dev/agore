package plugin

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// FindInPath looks for agore-<name> (plus .exe on Windows) in PATH.
func FindInPath(name string, getenv func(string) string) (string, bool) {
	if getenv == nil {
		getenv = os.Getenv
	}
	base := "agore-" + name
	if runtime.GOOS == "windows" {
		base += ".exe"
	}
	for _, dir := range filepath.SplitList(getenv("PATH")) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, base)
		if isExecutableFile(candidate) {
			return candidate, true
		}
	}
	return "", false
}

// FindInPathForPath is FindInPath against an explicit PATH value.
func FindInPathForPath(name, pathEnv string) (string, bool) {
	return FindInPath(name, func(key string) string {
		if key == "PATH" {
			return pathEnv
		}
		return ""
	})
}

// ScanPath finds all agore-* executables on PATH. The first occurrence of a
// name wins, matching PATH resolution order.
func ScanPath(getenv func(string) string) map[string]string {
	if getenv == nil {
		getenv = os.Getenv
	}
	found := map[string]string{}
	for _, dir := range filepath.SplitList(getenv("PATH")) {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasPrefix(name, "agore-") {
				continue
			}
			trimmed := strings.TrimSuffix(name, ".exe")
			pluginName := strings.TrimPrefix(trimmed, "agore-")
			if ValidatePluginName(pluginName) != nil {
				continue
			}
			if _, exists := found[pluginName]; exists {
				continue
			}
			full := filepath.Join(dir, name)
			if isExecutableFile(full) {
				found[pluginName] = full
			}
		}
	}
	return found
}

// SortedPathNames returns the plugin names discovered on PATH in sorted order.
func SortedPathNames(found map[string]string) []string {
	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}

// DerivePluginName extracts the plugin command name from a binary path.
// agore-hello, agore-hello.exe and hello all map to hello.
func DerivePluginName(binaryPath string) (string, error) {
	base := filepath.Base(binaryPath)
	base = strings.TrimSuffix(base, ".exe")
	if strings.HasPrefix(base, "agore-") {
		base = strings.TrimPrefix(base, "agore-")
	} else if lower := strings.ToLower(base); strings.HasPrefix(lower, "agore-") {
		base = base[len("agore-"):]
	}
	if err := ValidatePluginName(base); err != nil {
		return "", fmt.Errorf("cannot derive plugin name from %q: %w", binaryPath, err)
	}
	return base, nil
}

// ValidateLinkedBinary checks that path exists and is executable.
func ValidateLinkedBinary(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("binary %s is not accessible: %w", path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("binary %s is a directory", path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("binary %s is not a regular file", path)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("binary %s is not executable (chmod +x)", path)
	}
	return nil
}
