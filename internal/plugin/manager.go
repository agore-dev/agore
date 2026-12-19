package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/agore-dev/agore/internal/version"
)

// Manager ties together the managed store, GitHub client and dispatch
// resolution.
type Manager struct {
	Store  *Store
	Client *GitHubClient
	GOOS   string
	GOARCH string
	Getenv func(string) string
}

// NewManager builds a Manager. A nil client is created from standard
// environment variables (GITHUB_TOKEN, then GH_TOKEN).
func NewManager(dataDir string, client *GitHubClient, getenv func(string) string) *Manager {
	if getenv == nil {
		getenv = os.Getenv
	}
	if client == nil {
		client = NewGitHubClient("", TokenFromEnv(getenv))
	}
	return &Manager{
		Store:  NewStore(dataDir),
		Client: client,
		GOOS:   runtime.GOOS,
		GOARCH: runtime.GOARCH,
		Getenv: getenv,
	}
}

// TokenFromEnv returns GITHUB_TOKEN, falling back to GH_TOKEN.
func TokenFromEnv(getenv func(string) string) string {
	if getenv == nil {
		getenv = os.Getenv
	}
	if token := strings.TrimSpace(getenv("GITHUB_TOKEN")); token != "" {
		return token
	}
	return strings.TrimSpace(getenv("GH_TOKEN"))
}

func (m *Manager) goos() string {
	if m.GOOS == "" {
		return runtime.GOOS
	}
	return m.GOOS
}

func (m *Manager) goarch() string {
	if m.GOARCH == "" {
		return runtime.GOARCH
	}
	return m.GOARCH
}

func (m *Manager) getenv() func(string) string {
	if m.Getenv == nil {
		return os.Getenv
	}
	return m.Getenv
}

// Resolved is a plugin binary selected for execution.
type Resolved struct {
	Name    string
	Path    string
	Version string
	Source  string // "linked", "managed" or "path"
}

// ResolveCommand implements the deterministic resolution priority:
//  1. linked local development plugin
//  2. managed version satisfying an agore.yaml constraint; when none matches,
//     fall back to agore-<name> on PATH if it satisfies the constraint
//  3. highest managed installed version
//  4. agore-<name> on PATH
func (m *Manager) ResolveCommand(name string, configSpec *Spec) (Resolved, error) {
	if err := ValidatePluginName(name); err != nil {
		return Resolved{}, err
	}
	links, err := m.Store.LoadLinks()
	if err != nil {
		return Resolved{}, err
	}
	if path, ok := links[name]; ok {
		if err := ValidateLinkedBinary(path); err != nil {
			return Resolved{}, fmt.Errorf("linked plugin %s is invalid: %w; run `agore plugin unlink %s`", name, err, name)
		}
		return Resolved{Name: name, Path: path, Source: "linked"}, nil
	}
	versions, err := m.Store.InstalledVersions(name)
	if err != nil {
		return Resolved{}, err
	}
	if configSpec != nil {
		for _, iv := range versions {
			if configSpec.Constraint.Matches(iv.Version) {
				return Resolved{Name: name, Path: iv.Binary, Version: iv.Version.String(), Source: "managed"}, nil
			}
		}
		// No managed version satisfies the declaration. Fall back to a
		// Homebrew/mise/manual binary on PATH when it satisfies the constraint.
		if path, ok := FindInPath(name, m.getenv()); ok {
			if configSpec.Constraint.Kind == version.ConstraintLatest {
				return Resolved{Name: name, Path: path, Source: "path"}, nil
			}
			probed := ProbeVersion(context.Background(), path)
			if v, parseErr := version.ParseVersion(probed); parseErr == nil && configSpec.Constraint.Matches(v) {
				return Resolved{Name: name, Path: path, Version: v.String(), Source: "path"}, nil
			}
		}
		return Resolved{}, fmt.Errorf("plugin %s is declared in agore.yaml as %s but no matching version is installed; run `agore plugin sync` or `agore plugin install %s`", name, configSpec.String(), configSpec.String())
	}
	if len(versions) > 0 {
		iv := versions[0]
		return Resolved{Name: name, Path: iv.Binary, Version: iv.Version.String(), Source: "managed"}, nil
	}
	if path, ok := FindInPath(name, m.getenv()); ok {
		return Resolved{Name: name, Path: path, Source: "path"}, nil
	}
	return Resolved{}, fmt.Errorf("plugin %s not found; install it with `agore plugin install %s` or link a local binary with `agore plugin link <path>`", name, name)
}

// InstallResult describes a completed plugin installation.
type InstallResult struct {
	Name             string
	Version          string
	Path             string
	Tag              string
	AlreadyInstalled bool
}

// Install resolves spec and installs the matching release with mandatory
// SHA-256 verification. When the exact version is already present locally it
// is reused without a network request.
func (m *Manager) Install(ctx context.Context, spec Spec, force bool) (InstallResult, error) {
	if !force {
		if exact, ok := spec.Constraint.ExactVersion(); ok {
			target := m.Store.ManagedBinary(spec.Name, exact.String())
			if isRegularFile(target) {
				_ = m.Store.SetCurrentHighest(spec.Name)
				return InstallResult{
					Name:             spec.Name,
					Version:          exact.String(),
					Path:             target,
					AlreadyInstalled: true,
				}, nil
			}
		}
	}
	rel, err := m.Client.ResolveRelease(ctx, spec.Owner, spec.Repo, spec.Constraint)
	if err != nil {
		return InstallResult{}, fmt.Errorf("resolve %s: %w", spec.String(), err)
	}
	return m.installRelease(ctx, spec, rel, force)
}

func (m *Manager) installRelease(ctx context.Context, spec Spec, rel Release, force bool) (InstallResult, error) {
	ver := rel.Version.String()
	target := m.Store.ManagedBinary(spec.Name, ver)
	if !force && isRegularFile(target) {
		_ = m.Store.SetCurrentHighest(spec.Name)
		return InstallResult{
			Name:             spec.Name,
			Version:          ver,
			Path:             target,
			Tag:              rel.TagName,
			AlreadyInstalled: true,
		}, nil
	}

	checksumsAsset, err := FindChecksumsAsset(rel.Assets)
	if err != nil {
		return InstallResult{}, fmt.Errorf("%s %s: %w", spec.Name, ver, err)
	}
	checksumsData, err := m.Client.GetBytes(ctx, checksumsAsset.DownloadURL(), 10<<20)
	if err != nil {
		return InstallResult{}, fmt.Errorf("download checksums for %s %s: %w", spec.Name, ver, err)
	}
	sums, err := ParseChecksums(checksumsData)
	if err != nil {
		return InstallResult{}, fmt.Errorf("parse checksums for %s %s: %w", spec.Name, ver, err)
	}
	archiveAsset, err := MatchReleaseAsset(rel.Assets, m.goos(), m.goarch())
	if err != nil {
		return InstallResult{}, fmt.Errorf("%s %s: %w", spec.Name, ver, err)
	}
	expected, ok := sums[archiveAsset.Name]
	if !ok {
		return InstallResult{}, fmt.Errorf("checksums.txt for %s %s has no entry for %s; refusing to install", spec.Name, ver, archiveAsset.Name)
	}

	tmpDir, err := m.downloadTempDir()
	if err != nil {
		return InstallResult{}, err
	}
	tmpFile, err := os.CreateTemp(tmpDir, "agore-download-*.archive")
	if err != nil {
		return InstallResult{}, fmt.Errorf("create download file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	hasher := sha256.New()
	if _, err := m.Client.Download(ctx, archiveAsset.DownloadURL(), io.MultiWriter(tmpFile, hasher)); err != nil {
		_ = tmpFile.Close()
		return InstallResult{}, fmt.Errorf("download %s: %w", archiveAsset.Name, err)
	}
	if err := tmpFile.Close(); err != nil {
		return InstallResult{}, fmt.Errorf("close download %s: %w", archiveAsset.Name, err)
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actual, expected) {
		return InstallResult{}, fmt.Errorf("SHA-256 mismatch for %s: expected %s, got %s; refusing to install", archiveAsset.Name, expected, actual)
	}

	kind := ArchiveKind(archiveAsset.Name)
	candidates := []string{
		spec.Binary,
		spec.Binary + ".exe",
		"agore-" + spec.Name,
		"agore-" + spec.Name + ".exe",
	}
	if err := ExtractBinary(tmpPath, kind, candidates, target); err != nil {
		return InstallResult{}, fmt.Errorf("extract %s: %w", archiveAsset.Name, err)
	}
	if err := m.Store.WriteMetadata(spec.Name, ver, Metadata{
		Name:        spec.Name,
		Owner:       spec.Owner,
		Repo:        spec.Repo,
		Binary:      spec.Binary,
		Version:     ver,
		InstalledAt: time.Now().UTC(),
	}); err != nil {
		return InstallResult{}, err
	}
	if err := m.Store.SetCurrentHighest(spec.Name); err != nil {
		return InstallResult{}, err
	}
	return InstallResult{
		Name:             spec.Name,
		Version:          ver,
		Path:             target,
		Tag:              rel.TagName,
		AlreadyInstalled: false,
	}, nil
}

func (m *Manager) downloadTempDir() (string, error) {
	if cacheDir, err := CacheDir(m.getenv()); err == nil {
		dir := filepath.Join(cacheDir, "downloads")
		if err := os.MkdirAll(dir, 0o755); err == nil {
			return dir, nil
		}
	}
	return os.TempDir(), nil
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Mode().IsRegular()
}

// UpdateResult describes an update attempt.
type UpdateResult struct {
	Name    string
	From    string
	To      string
	Path    string
	Changed bool
}

// Update resolves the newest release matching spec.Constraint and installs it
// if it is not already present.
func (m *Manager) Update(ctx context.Context, spec Spec) (UpdateResult, error) {
	versions, err := m.Store.InstalledVersions(spec.Name)
	if err != nil {
		return UpdateResult{}, err
	}
	var installed []version.Version
	for _, iv := range versions {
		installed = append(installed, iv.Version)
	}
	from := ""
	if best, ok := version.MaxSatisfying(installed, spec.Constraint); ok {
		from = best.String()
	}
	rel, err := m.Client.ResolveRelease(ctx, spec.Owner, spec.Repo, spec.Constraint)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("resolve %s: %w", spec.String(), err)
	}
	targetVer := rel.Version.String()
	targetPath := m.Store.ManagedBinary(spec.Name, targetVer)
	if isRegularFile(targetPath) {
		if err := m.Store.SetCurrentHighest(spec.Name); err != nil {
			return UpdateResult{}, err
		}
		return UpdateResult{Name: spec.Name, From: from, To: targetVer, Path: targetPath, Changed: false}, nil
	}
	res, err := m.installRelease(ctx, spec, rel, false)
	if err != nil {
		return UpdateResult{}, err
	}
	if from == "" {
		// Report the version that was replaced when upgrading across constraints.
		if len(versions) > 0 {
			from = versions[0].Version.String()
		}
	}
	return UpdateResult{Name: spec.Name, From: from, To: res.Version, Path: res.Path, Changed: !res.AlreadyInstalled}, nil
}

// RemoveResult describes removed artifacts for a plugin.
type RemoveResult struct {
	Name      string
	Versions  []string
	Removed   bool
	WasLinked bool
	LinkPath  string
}

// Remove deletes all managed versions and any linked registration for name.
// It returns Removed=false without error when the plugin was not installed.
func (m *Manager) Remove(name string) (RemoveResult, error) {
	if err := ValidatePluginName(name); err != nil {
		return RemoveResult{}, err
	}
	result := RemoveResult{Name: name}
	versions, err := m.Store.InstalledVersions(name)
	if err != nil {
		return RemoveResult{}, err
	}
	for _, iv := range versions {
		result.Versions = append(result.Versions, iv.Version.String())
	}
	links, err := m.Store.LoadLinks()
	if err != nil {
		return RemoveResult{}, err
	}
	if path, ok := links[name]; ok {
		result.WasLinked = true
		result.LinkPath = path
		delete(links, name)
		if err := m.Store.SaveLinks(links); err != nil {
			return RemoveResult{}, err
		}
	}
	dir := m.Store.PluginDir(name)
	if _, err := os.Lstat(dir); err == nil {
		if err := os.RemoveAll(dir); err != nil {
			return RemoveResult{}, fmt.Errorf("remove plugin directory %s: %w", dir, err)
		}
		result.Removed = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return RemoveResult{}, fmt.Errorf("inspect plugin directory %s: %w", dir, err)
	}
	if len(result.Versions) > 0 {
		result.Removed = true
	}
	return result, nil
}

// LinkResult describes a linked local plugin.
type LinkResult struct {
	Name string
	Path string
}

// Link registers a local development binary by its derived plugin name.
func (m *Manager) Link(binaryPath string) (LinkResult, error) {
	abs, err := filepath.Abs(binaryPath)
	if err != nil {
		return LinkResult{}, fmt.Errorf("resolve binary path: %w", err)
	}
	if err := ValidateLinkedBinary(abs); err != nil {
		return LinkResult{}, err
	}
	name, err := DerivePluginName(abs)
	if err != nil {
		return LinkResult{}, err
	}
	links, err := m.Store.LoadLinks()
	if err != nil {
		return LinkResult{}, err
	}
	links[name] = abs
	if err := m.Store.SaveLinks(links); err != nil {
		return LinkResult{}, err
	}
	return LinkResult{Name: name, Path: abs}, nil
}

// Unlink removes a linked plugin registration and returns its previous path.
func (m *Manager) Unlink(name string) (string, error) {
	if err := ValidatePluginName(name); err != nil {
		return "", err
	}
	links, err := m.Store.LoadLinks()
	if err != nil {
		return "", err
	}
	path, ok := links[name]
	if !ok {
		return "", fmt.Errorf("plugin %s is not linked", name)
	}
	delete(links, name)
	if err := m.Store.SaveLinks(links); err != nil {
		return "", err
	}
	return path, nil
}

var versionOutputPattern = regexp.MustCompile(`v?[0-9]+\.[0-9]+(?:\.[0-9]+)?(?:-[0-9A-Za-z.-]+)?`)

// ProbeVersion asks a plugin binary for its version via --version. Failures
// return "unknown".
func ProbeVersion(ctx context.Context, path string) string {
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, path, "--version")
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) == 0 {
		return "unknown"
	}
	match := versionOutputPattern.FindString(string(out))
	if match == "" {
		return "unknown"
	}
	if v, err := version.ParseVersion(match); err == nil {
		return v.String()
	}
	return strings.TrimPrefix(match, "v")
}

// DiscoveredPlugin is one plugin visible to the CLI.
type DiscoveredPlugin struct {
	Name    string
	Version string
	Source  string
	Path    string
}

// DiscoverPlugins returns all plugins visible through links, managed installs
// and PATH, using resolution priority to de-duplicate names.
func (m *Manager) DiscoverPlugins(ctx context.Context) ([]DiscoveredPlugin, error) {
	byName := map[string]DiscoveredPlugin{}
	links, err := m.Store.LoadLinks()
	if err != nil {
		return nil, err
	}
	for name, path := range links {
		versionStr := "unknown"
		if ValidateLinkedBinary(path) == nil {
			versionStr = ProbeVersion(ctx, path)
		}
		byName[name] = DiscoveredPlugin{Name: name, Version: versionStr, Source: "linked", Path: path}
	}
	managed, err := m.Store.ListManaged()
	if err != nil {
		return nil, err
	}
	for _, mp := range managed {
		if _, exists := byName[mp.Name]; exists {
			continue
		}
		iv := mp.Versions[0]
		byName[mp.Name] = DiscoveredPlugin{Name: mp.Name, Version: iv.Version.String(), Source: "managed", Path: iv.Binary}
	}
	for name, path := range ScanPath(m.getenv()) {
		if _, exists := byName[name]; exists {
			continue
		}
		byName[name] = DiscoveredPlugin{Name: name, Version: ProbeVersion(ctx, path), Source: "path", Path: path}
	}
	out := make([]DiscoveredPlugin, 0, len(byName))
	for _, p := range byName {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
