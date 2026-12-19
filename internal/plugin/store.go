package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/agore-dev/agore/internal/version"
)

// DataDir returns the agore data directory for the current operating system.
// On Unix it honours XDG_DATA_HOME and falls back to ~/.local/share/agore
// (standard XDG layout). On Windows it uses %LOCALAPPDATA%\agore, matching
// agore-dev/setup-agore.
func DataDir(getenv func(string) string) (string, error) {
	return dataDirForOS(runtime.GOOS, getenv)
}

// CacheDir returns the agore cache directory for the current operating system.
// On Unix it uses XDG_CACHE_HOME or ~/.cache/agore; on Windows it uses
// %LOCALAPPDATA%\agore\Cache.
func CacheDir(getenv func(string) string) (string, error) {
	return cacheDirForOS(runtime.GOOS, getenv)
}

func dataDirForOS(goos string, getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if goos == "windows" {
		base, err := windowsLocalAppData(getenv)
		if err != nil {
			return "", fmt.Errorf("cannot determine data directory: %w", err)
		}
		return joinWindows(base, "agore"), nil
	}
	if xdg := strings.TrimSpace(getenv("XDG_DATA_HOME")); xdg != "" {
		return filepath.Join(xdg, "agore"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		if h := strings.TrimSpace(getenv("HOME")); h != "" {
			home = h
		} else {
			return "", fmt.Errorf("cannot determine data directory: %w", err)
		}
	}
	return filepath.Join(home, ".local", "share", "agore"), nil
}

func cacheDirForOS(goos string, getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if goos == "windows" {
		base, err := windowsLocalAppData(getenv)
		if err != nil {
			return "", fmt.Errorf("cannot determine cache directory: %w", err)
		}
		return joinWindows(base, "agore", "Cache"), nil
	}
	if xdg := strings.TrimSpace(getenv("XDG_CACHE_HOME")); xdg != "" {
		return filepath.Join(xdg, "agore"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		if h := strings.TrimSpace(getenv("HOME")); h != "" {
			home = h
		} else {
			return "", fmt.Errorf("cannot determine cache directory: %w", err)
		}
	}
	return filepath.Join(home, ".cache", "agore"), nil
}

func windowsLocalAppData(getenv func(string) string) (string, error) {
	if base := strings.TrimSpace(getenv("LOCALAPPDATA")); base != "" {
		return base, nil
	}
	if profile := strings.TrimSpace(getenv("USERPROFILE")); profile != "" {
		return joinWindows(profile, "AppData", "Local"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		if h := strings.TrimSpace(getenv("HOME")); h != "" {
			home = h
		} else {
			return "", fmt.Errorf("LOCALAPPDATA and USERPROFILE are not set: %w", err)
		}
	}
	return joinWindows(home, "AppData", "Local"), nil
}

// joinWindows joins path components with the Windows separator regardless of
// the host operating system, so path resolution is testable everywhere.
func joinWindows(parts ...string) string {
	cleaned := make([]string, 0, len(parts))
	for i := range parts {
		part := parts[i]
		if i == 0 {
			part = strings.TrimRight(part, `\/`)
		} else {
			part = strings.Trim(part, `\/`)
		}
		if part != "" {
			cleaned = append(cleaned, part)
		}
	}
	return strings.Join(cleaned, `\`)
}

// Store manages the versioned managed plugin directory and the local link
// registry under the agore data directory.
type Store struct {
	DataDir string
	Root    string
}

// NewStore constructs a Store rooted at dataDir/plugins.
func NewStore(dataDir string) *Store {
	return &Store{DataDir: dataDir, Root: filepath.Join(dataDir, "plugins")}
}

// NewStoreFromEnv resolves the data directory from the standard environment.
func NewStoreFromEnv(getenv func(string) string) (*Store, error) {
	dir, err := DataDir(getenv)
	if err != nil {
		return nil, err
	}
	return NewStore(dir), nil
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func managedBinaryName(name string) string {
	return "agore-" + name + exeSuffix()
}

// PluginDir returns the directory that holds all versions of a plugin.
func (s *Store) PluginDir(name string) string {
	return filepath.Join(s.Root, name)
}

// VersionDir returns the directory for one installed version.
func (s *Store) VersionDir(name, ver string) string {
	return filepath.Join(s.Root, name, ver)
}

// ManagedBinary returns the path of the managed binary for a plugin version.
func (s *Store) ManagedBinary(name, ver string) string {
	return filepath.Join(s.Root, name, ver, managedBinaryName(name))
}

// InstalledVersion describes one installed managed version.
type InstalledVersion struct {
	Version version.Version
	Dir     string
	Binary  string
}

// InstalledVersions lists the managed versions of name, newest first.
func (s *Store) InstalledVersions(name string) ([]InstalledVersion, error) {
	dir := s.PluginDir(name)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read plugin directory %s: %w", dir, err)
	}
	var out []InstalledVersion
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		// entry.IsDir() does not follow symlinks, so "current" is skipped.
		v, err := version.ParseVersion(entry.Name())
		if err != nil {
			continue
		}
		binary := filepath.Join(dir, entry.Name(), managedBinaryName(name))
		info, err := os.Stat(binary)
		if err != nil || info.IsDir() {
			continue
		}
		out = append(out, InstalledVersion{
			Version: v,
			Dir:     filepath.Join(dir, entry.Name()),
			Binary:  binary,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Version.Compare(out[j].Version) > 0
	})
	return out, nil
}

// ManagedPlugin is a plugin with at least one managed installation.
type ManagedPlugin struct {
	Name     string
	Versions []InstalledVersion
	Current  string
}

// ListManaged returns all managed plugins sorted by name.
func (s *Store) ListManaged() ([]ManagedPlugin, error) {
	entries, err := os.ReadDir(s.Root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read plugin root %s: %w", s.Root, err)
	}
	var out []ManagedPlugin
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if err := ValidatePluginName(name); err != nil {
			continue
		}
		versions, err := s.InstalledVersions(name)
		if err != nil {
			return nil, err
		}
		if len(versions) == 0 {
			continue
		}
		current, _ := s.CurrentVersion(name)
		out = append(out, ManagedPlugin{Name: name, Versions: versions, Current: current})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// SetCurrent points <plugin>/current at the given version using a symlink,
// falling back to a small metadata file on platforms that disallow symlinks.
func (s *Store) SetCurrent(name, ver string) error {
	dir := s.PluginDir(name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create plugin directory %s: %w", dir, err)
	}
	current := filepath.Join(dir, "current")
	if _, err := os.Lstat(current); err == nil {
		if err := os.RemoveAll(current); err != nil {
			return fmt.Errorf("replace current link %s: %w", current, err)
		}
	}
	if err := os.Symlink(ver, current); err == nil {
		return nil
	}
	// Fallback for filesystems/platforms without symlink support.
	if err := os.WriteFile(filepath.Join(dir, "current.txt"), []byte(ver+"\n"), 0o644); err != nil {
		return fmt.Errorf("write current metadata for %s: %w", name, err)
	}
	return nil
}

// SetCurrentHighest points current at the highest installed version.
func (s *Store) SetCurrentHighest(name string) error {
	versions, err := s.InstalledVersions(name)
	if err != nil || len(versions) == 0 {
		return err
	}
	return s.SetCurrent(name, versions[0].Version.String())
}

// CurrentVersion returns the version recorded in the current symlink/file.
func (s *Store) CurrentVersion(name string) (string, bool) {
	dir := s.PluginDir(name)
	current := filepath.Join(dir, "current")
	if info, err := os.Lstat(current); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			if target, err := os.Readlink(current); err == nil {
				ver := filepath.Base(strings.TrimSpace(target))
				if _, err := version.ParseVersion(ver); err == nil {
					return ver, true
				}
			}
		} else if !info.IsDir() {
			if data, err := os.ReadFile(current); err == nil {
				ver := strings.TrimSpace(string(data))
				if _, err := version.ParseVersion(ver); err == nil {
					return ver, true
				}
			}
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "current.txt")); err == nil {
		ver := strings.TrimSpace(string(data))
		if _, err := version.ParseVersion(ver); err == nil {
			return ver, true
		}
	}
	return "", false
}

// Metadata is stored next to each installed version so updates can recover the
// source repository of third-party plugins.
type Metadata struct {
	Name        string    `json:"name"`
	Owner       string    `json:"owner"`
	Repo        string    `json:"repo"`
	Binary      string    `json:"binary"`
	Version     string    `json:"version"`
	InstalledAt time.Time `json:"installed_at"`
}

// WriteMetadata persists metadata for an installed version.
func (s *Store) WriteMetadata(name, ver string, md Metadata) error {
	dir := s.VersionDir(name, ver)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create version directory %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(md, "", "  ")
	if err != nil {
		return fmt.Errorf("encode plugin metadata: %w", err)
	}
	data = append(data, '\n')
	path := filepath.Join(dir, "metadata.json")
	if err := writeFileAtomic(path, data, 0o644); err != nil {
		return fmt.Errorf("write plugin metadata %s: %w", path, err)
	}
	return nil
}

// ReadMetadata reads metadata for one installed version.
func (s *Store) ReadMetadata(name, ver string) (Metadata, error) {
	path := filepath.Join(s.VersionDir(name, ver), "metadata.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return Metadata{}, err
	}
	var md Metadata
	if err := json.Unmarshal(data, &md); err != nil {
		return Metadata{}, fmt.Errorf("parse plugin metadata %s: %w", path, err)
	}
	return md, nil
}

// LatestMetadata finds metadata from the newest installed version that has it.
func (s *Store) LatestMetadata(name string) (Metadata, error) {
	versions, err := s.InstalledVersions(name)
	if err != nil {
		return Metadata{}, err
	}
	for _, iv := range versions {
		if md, err := s.ReadMetadata(name, iv.Version.String()); err == nil {
			return md, nil
		}
	}
	return Metadata{}, fmt.Errorf("no plugin metadata found for %s", name)
}

func (s *Store) linksPath() string {
	return filepath.Join(s.DataDir, "links.json")
}

// LoadLinks reads the linked-plugin registry (name -> absolute binary path).
func (s *Store) LoadLinks() (map[string]string, error) {
	path := s.linksPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("read links %s: %w", path, err)
	}
	links := map[string]string{}
	if err := json.Unmarshal(data, &links); err != nil {
		return nil, fmt.Errorf("parse links %s: %w", path, err)
	}
	return links, nil
}

// SaveLinks atomically writes the linked-plugin registry.
func (s *Store) SaveLinks(links map[string]string) error {
	if err := os.MkdirAll(s.DataDir, 0o755); err != nil {
		return fmt.Errorf("create data directory %s: %w", s.DataDir, err)
	}
	data, err := json.MarshalIndent(links, "", "  ")
	if err != nil {
		return fmt.Errorf("encode links: %w", err)
	}
	data = append(data, '\n')
	if err := writeFileAtomic(s.linksPath(), data, 0o644); err != nil {
		return fmt.Errorf("write links %s: %w", s.linksPath(), err)
	}
	return nil
}

func writeFileAtomic(path string, data []byte, mode fs.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".agore-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
