package cli

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/agore-dev/agore/internal/config"
	"github.com/agore-dev/agore/internal/plugin"
	"github.com/agore-dev/agore/internal/version"
)

// ---- fake GitHub Releases server ----

type cliRelease struct {
	tag        string
	prerelease bool
	assets     map[string][]byte
}

type cliGitHub struct {
	server   *httptest.Server
	mu       sync.Mutex
	releases map[string][]cliRelease
	files    map[string][]byte
}

func newCLIGitHub(t *testing.T, releases map[string][]cliRelease) *cliGitHub {
	t.Helper()
	f := &cliGitHub{releases: releases, files: map[string][]byte{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			rest := strings.TrimPrefix(r.URL.Path, "/repos/")
			if strings.HasSuffix(rest, "/releases/latest") {
				f.serveLatestLocked(w, r, strings.TrimSuffix(rest, "/releases/latest"))
				return
			}
			if strings.HasSuffix(rest, "/releases") {
				f.serveListLocked(w, r, strings.TrimSuffix(rest, "/releases"))
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/download/") {
			id := strings.TrimPrefix(r.URL.Path, "/download/")
			if data, ok := f.files[id]; ok {
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = w.Write(data)
				return
			}
		}
		http.NotFound(w, r)
	})
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

func (f *cliGitHub) SetReleases(key string, rels []cliRelease) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases[key] = rels
}

func (f *cliGitHub) toReleaseLocked(key string, rel cliRelease) plugin.Release {
	out := plugin.Release{TagName: rel.tag, Prerelease: rel.prerelease}
	names := make([]string, 0, len(rel.assets))
	for name := range rel.assets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		id := key + "@" + rel.tag + "/" + name
		f.files[id] = rel.assets[name]
		out.Assets = append(out.Assets, plugin.Asset{Name: name, BrowserDownloadURL: f.server.URL + "/download/" + id})
	}
	return out
}

func (f *cliGitHub) serveListLocked(w http.ResponseWriter, _ *http.Request, key string) {
	rels, ok := f.releases[key]
	if !ok {
		http.NotFound(w, nil)
		return
	}
	out := make([]plugin.Release, 0, len(rels))
	for _, rel := range rels {
		out = append(out, f.toReleaseLocked(key, rel))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (f *cliGitHub) serveLatestLocked(w http.ResponseWriter, _ *http.Request, key string) {
	rels, ok := f.releases[key]
	if !ok {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	var best *cliRelease
	var bestV version.Version
	for i := range rels {
		rel := &rels[i]
		if rel.prerelease {
			continue
		}
		v, err := version.ParseReleaseTag(rel.tag)
		if err != nil || v.IsPrerelease() {
			continue
		}
		if best == nil || v.Compare(bestV) > 0 {
			best = rel
			bestV = v
		}
	}
	if best == nil {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(f.toReleaseLocked(key, *best))
}

// ---- archive helpers ----

func makeTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data := files[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func makeZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		hdr := &zip.FileHeader{Name: name, Method: zip.Deflate}
		hdr.SetMode(0o755)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(files[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func checksumsFor(files map[string][]byte) []byte {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		sum := sha256.Sum256(files[name])
		fmt.Fprintf(&b, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	return []byte(b.String())
}

func goosToken(style string) string {
	if style == "goreleaser" {
		switch runtime.GOOS {
		case "darwin":
			return "Darwin"
		case "windows":
			return "Windows"
		default:
			return "Linux"
		}
	}
	return runtime.GOOS
}

func goarchToken(style string) string {
	if style == "goreleaser" && runtime.GOARCH == "amd64" {
		return "x86_64"
	}
	return runtime.GOARCH
}

func makeRelease(t *testing.T, binary, style, tag, script string) cliRelease {
	t.Helper()
	ver := strings.TrimPrefix(tag, "v")
	content := []byte("#!/bin/sh\n" + script + "\n")
	binName := binary
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	var archive []byte
	var archiveName string
	if runtime.GOOS == "windows" {
		archiveName = fmt.Sprintf("%s_%s_%s_%s.zip", binary, ver, goosToken(style), goarchToken(style))
		archive = makeZip(t, map[string][]byte{binName: content})
	} else {
		archiveName = fmt.Sprintf("%s_%s_%s_%s.tar.gz", binary, ver, goosToken(style), goarchToken(style))
		archive = makeTarGz(t, map[string][]byte{binName: content})
	}
	return cliRelease{
		tag: tag,
		assets: map[string][]byte{
			archiveName:     archive,
			"checksums.txt": checksumsFor(map[string][]byte{archiveName: archive}),
		},
	}
}

// ---- test harness ----

func writeExecutable(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func newCLI(t *testing.T, workDir string, gh *cliGitHub) (*App, *bytes.Buffer, *bytes.Buffer, string) {
	t.Helper()
	dataHome := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataHome)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("SHELL", "")
	if workDir == "" {
		workDir = t.TempDir()
	}
	var out, errBuf bytes.Buffer
	app := &App{
		In:      strings.NewReader(""),
		Out:     &out,
		Err:     &errBuf,
		WorkDir: workDir,
		Getenv:  os.Getenv,
		Runner:  plugin.ChildRunner{},
	}
	if gh != nil {
		app.GitHubBaseURL = gh.server.URL
	}
	return app, &out, &errBuf, dataHome
}

func writeConfig(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, config.DefaultFileName)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// ---- dispatch tests ----

func TestDispatchFakePluginArgsStdoutAndExitCode(t *testing.T) {
	workDir := t.TempDir()
	pathDir := t.TempDir()
	writeExecutable(t, filepath.Join(pathDir, "agore-hello"), `
printf 'ARGS:'
for a in "$@"; do printf ' [%s]' "$a"; done
printf '\n'
echo "STDOUT_OK"
if [ "$1" = "--fail" ]; then exit 7; fi
`)
	app, out, errBuf, _ := newCLI(t, workDir, nil)
	t.Setenv("PATH", pathDir+":/usr/bin:/bin")

	code := app.Run(context.Background(), []string{"hello", "--help", "--strict", "-o", "out.txt"})
	if code != 0 {
		t.Fatalf("exit code = %d, stderr = %s", code, errBuf.String())
	}
	got := out.String()
	if !strings.Contains(got, "ARGS: [--help] [--strict] [-o] [out.txt]") || !strings.Contains(got, "STDOUT_OK") {
		t.Errorf("plugin output = %q", got)
	}
	if strings.Contains(got, "Usage:") {
		t.Errorf("root Cobra consumed --help instead of forwarding: %q", got)
	}

	out.Reset()
	code = app.Run(context.Background(), []string{"hello", "--fail"})
	if code != 7 {
		t.Errorf("exit code = %d, want 7", code)
	}
	if !strings.Contains(out.String(), "STDOUT_OK") {
		t.Errorf("output before failure = %q", out.String())
	}
}

func TestDispatchLinkedAndUnlink(t *testing.T) {
	workDir := t.TempDir()
	binDir := t.TempDir()
	linkPath := filepath.Join(binDir, "agore-hello")
	writeExecutable(t, linkPath, `echo "linked:$*"`)
	app, out, errBuf, _ := newCLI(t, workDir, nil)

	if code := app.Run(context.Background(), []string{"plugin", "link", linkPath}); code != 0 {
		t.Fatalf("link failed: code %d, err %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "linked hello -> "+linkPath) {
		t.Errorf("link output = %q", out.String())
	}
	out.Reset()
	if code := app.Run(context.Background(), []string{"hello", "one", "two"}); code != 0 {
		t.Fatalf("linked dispatch failed: %s", errBuf.String())
	}
	if strings.TrimSpace(out.String()) != "linked:one two" {
		t.Errorf("linked output = %q", out.String())
	}
	out.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "unlink", "hello"}); code != 0 {
		t.Fatalf("unlink failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "unlinked hello") {
		t.Errorf("unlink output = %q", out.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := app.Run(context.Background(), []string{"hello"}); code != 1 {
		t.Errorf("dispatch after unlink code = %d, want 1", code)
	}
	if !strings.Contains(errBuf.String(), "agore plugin install hello") {
		t.Errorf("not-found stderr = %q", errBuf.String())
	}
}

func TestDispatchManagedConfigConstraintAndPriority(t *testing.T) {
	workDir := t.TempDir()
	app, out, errBuf, dataHome := newCLI(t, workDir, nil)
	pluginsRoot := filepath.Join(dataHome, "agore", "plugins")
	writeExecutable(t, filepath.Join(pluginsRoot, "skill", "0.4.1", "agore-skill"), `echo "managed-0.4.1"`)
	writeExecutable(t, filepath.Join(pluginsRoot, "skill", "0.5.0", "agore-skill"), `echo "managed-0.5.0"`)

	cfgPath := writeConfig(t, workDir, "version: 1\nplugins:\n  - skill@0.4\n")
	if code := app.Run(context.Background(), []string{"skill"}); code != 0 {
		t.Fatalf("dispatch skill@0.4 failed: %s", errBuf.String())
	}
	if strings.TrimSpace(out.String()) != "managed-0.4.1" {
		t.Errorf("skill@0.4 output = %q", out.String())
	}

	// Missing matching installed version -> actionable error.
	writeConfig(t, workDir, "version: 1\nplugins:\n  - skill@0.4.2\n")
	out.Reset()
	errBuf.Reset()
	if code := app.Run(context.Background(), []string{"skill"}); code != 1 {
		t.Errorf("missing constraint code = %d, want 1", code)
	}
	for _, needle := range []string{"agore plugin sync", "agore plugin install skill@0.4.2"} {
		if !strings.Contains(errBuf.String(), needle) {
			t.Errorf("missing constraint error %q lacks %q", errBuf.String(), needle)
		}
	}

	// No config -> highest managed version.
	if err := os.Remove(cfgPath); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := app.Run(context.Background(), []string{"skill"}); code != 0 {
		t.Fatalf("dispatch latest managed failed: %s", errBuf.String())
	}
	if strings.TrimSpace(out.String()) != "managed-0.5.0" {
		t.Errorf("latest managed output = %q", out.String())
	}

	// Linked binary overrides managed and config constraint.
	linkBin := filepath.Join(t.TempDir(), "agore-skill")
	writeExecutable(t, linkBin, `echo "linked-dev"`)
	writeConfig(t, workDir, "version: 1\nplugins:\n  - skill@0.4\n")
	if code := app.Run(context.Background(), []string{"plugin", "link", linkBin}); code != 0 {
		t.Fatalf("link failed: %s", errBuf.String())
	}
	out.Reset()
	if code := app.Run(context.Background(), []string{"skill"}); code != 0 {
		t.Fatalf("dispatch linked failed: %s", errBuf.String())
	}
	if strings.TrimSpace(out.String()) != "linked-dev" {
		t.Errorf("linked priority output = %q", out.String())
	}
}

func TestLeadingConfigFlagDispatch(t *testing.T) {
	workDir := t.TempDir()
	otherDir := t.TempDir()
	app, out, errBuf, dataHome := newCLI(t, workDir, nil)
	writeExecutable(t, filepath.Join(dataHome, "agore", "plugins", "skill", "0.4.1", "agore-skill"), `echo "from-config"`)
	cfgPath := writeConfig(t, otherDir, "version: 1\nplugins:\n  - skill@0.4\n")
	// Run from workDir (which has no config) with --config pointing elsewhere.
	if code := app.Run(context.Background(), []string{"--config", cfgPath, "skill"}); code != 0 {
		t.Fatalf("dispatch with --config failed: %s", errBuf.String())
	}
	if strings.TrimSpace(out.String()) != "from-config" {
		t.Errorf("output = %q", out.String())
	}
	out.Reset()
	if code := app.Run(context.Background(), []string{"--config", cfgPath, "plugin", "list"}); code != 0 {
		t.Fatalf("plugin list --config failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "skill@0.4") || !strings.Contains(out.String(), cfgPath) {
		t.Errorf("list output = %q", out.String())
	}
}

// ---- plugin management tests ----

func TestPluginAddPinPreservesSectionsAndComments(t *testing.T) {
	workDir := t.TempDir()
	gh := newCLIGitHub(t, map[string][]cliRelease{
		"agore-dev/agore-skill": {
			makeRelease(t, "agore-skill", "skill", "v0.4.1", `echo old`),
			makeRelease(t, "agore-skill", "skill", "v0.4.2", `echo new`),
		},
	})
	app, out, errBuf, _ := newCLI(t, workDir, gh)
	original := `# top comment
version: 1
project:
  name: demo
workspace:
  base: main
# skill config comment
skill:
  paths:
    - .
    - skills/*
  lint:
    strict: true
eval:
  suite: smoke
`
	cfgPath := writeConfig(t, workDir, original)

	if code := app.Run(context.Background(), []string{"plugin", "add", "skill@v0.4", "--pin"}); code != 0 {
		t.Fatalf("plugin add failed: code %d, stderr %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "installed skill 0.4.2") || !strings.Contains(out.String(), "added skill@0.4.2 to "+cfgPath) {
		t.Errorf("add output = %q", out.String())
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, needle := range []string{
		"# top comment",
		"# skill config comment",
		"skill:",
		"strict: true",
		"eval:",
		"suite: smoke",
		"project:",
		"- skill@0.4.2",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("agore.yaml lost %q:\n%s", needle, text)
		}
	}
	if strings.Contains(text, "v0.4.2") {
		t.Errorf("agore.yaml should store canonical version without v:\n%s", text)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Plugins) != 1 || cfg.Plugins[0] != "skill@0.4.2" {
		t.Errorf("plugins = %v, want [skill@0.4.2]", cfg.Plugins)
	}

	// Adding without --pin resolves latest and canonicalizes the spec.
	out.Reset()
	errBuf.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "add", "skill"}); code != 0 {
		t.Fatalf("plugin add skill failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "already installed skill 0.4.2") {
		t.Errorf("add again output = %q", out.String())
	}
	cfg, err = config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Plugins) != 1 || cfg.Plugins[0] != "skill" {
		t.Errorf("plugins after unpinned add = %v, want [skill]", cfg.Plugins)
	}
	data, _ = os.ReadFile(cfgPath)
	if !strings.Contains(string(data), "skill:\n  paths:") || !strings.Contains(string(data), "eval:\n  suite: smoke") {
		t.Errorf("unknown sections lost on second add:\n%s", data)
	}
}

func TestPluginInstallMultipleListAndRemove(t *testing.T) {
	workDir := t.TempDir()
	gh := newCLIGitHub(t, map[string][]cliRelease{
		"agore-dev/agore-skill": {
			makeRelease(t, "agore-skill", "skill", "v0.4.2", `echo skill`),
		},
		"agore-dev/agore-eval": {
			makeRelease(t, "agore-eval", "goreleaser", "v0.2.0", `echo eval`),
		},
	})
	app, out, errBuf, dataHome := newCLI(t, workDir, gh)
	if code := app.Run(context.Background(), []string{"plugin", "install", "skill", "eval@v0.2.0"}); code != 0 {
		t.Fatalf("install multiple failed: %s", errBuf.String())
	}
	got := out.String()
	if !strings.Contains(got, "installed skill 0.4.2") || !strings.Contains(got, "installed eval 0.2.0") {
		t.Errorf("install output = %q", got)
	}
	// Exact already installed is a local no-op.
	out.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "install", "skill@0.4.2"}); code != 0 {
		t.Fatalf("reinstall failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "already installed skill 0.4.2") {
		t.Errorf("reinstall output = %q", out.String())
	}
	// Installed binaries are executable and current symlink points at the version.
	bin := filepath.Join(dataHome, "agore", "plugins", "skill", "0.4.2", "agore-skill")
	if info, err := os.Stat(bin); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("installed skill binary = %v, err %v", info, err)
	}
	out.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "list"}); code != 0 {
		t.Fatalf("list failed: %s", errBuf.String())
	}
	listOut := out.String()
	for _, needle := range []string{
		"Installed plugins:",
		"skill 0.4.2 (current: 0.4.2)",
		"eval 0.2.0 (current: 0.2.0)",
		"Linked plugins:",
		"PATH plugins:",
		"Config: (none)",
	} {
		if !strings.Contains(listOut, needle) {
			t.Errorf("list output missing %q:\n%s", needle, listOut)
		}
	}
	// Dispatch the managed eval plugin from any directory.
	out.Reset()
	if code := app.Run(context.Background(), []string{"eval", "--help"}); code != 0 {
		t.Fatalf("dispatch eval failed: %s", errBuf.String())
	}
	if strings.TrimSpace(out.String()) != "eval" {
		t.Errorf("eval dispatch output = %q", out.String())
	}

	// Remove eval: directory deleted.
	out.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "remove", "eval"}); code != 0 {
		t.Fatalf("remove eval failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "removed eval 0.2.0") {
		t.Errorf("remove output = %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(dataHome, "agore", "plugins", "eval")); !os.IsNotExist(err) {
		t.Errorf("eval plugin dir still exists: %v", err)
	}
	errBuf.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "remove", "eval"}); code != 1 {
		t.Errorf("removing missing plugin code = %d, want 1", code)
	}
	if !strings.Contains(errBuf.String(), "not installed") {
		t.Errorf("remove missing error = %q", errBuf.String())
	}
}

func TestPluginSyncUpdateRemoveWithConfig(t *testing.T) {
	workDir := t.TempDir()
	gh := newCLIGitHub(t, map[string][]cliRelease{
		"agore-dev/agore-skill": {
			makeRelease(t, "agore-skill", "skill", "v0.4.1", `echo "skill-0.4.1"`),
		},
	})
	app, out, errBuf, dataHome := newCLI(t, workDir, gh)
	cfgPath := writeConfig(t, workDir, `version: 1
skill:
  paths:
    - .
eval:
  suite: smoke
plugins:
  - skill@0.4
`)
	if code := app.Run(context.Background(), []string{"plugin", "sync"}); code != 0 {
		t.Fatalf("sync failed: code %d, stderr %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "installed skill 0.4.1") {
		t.Errorf("sync output = %q", out.String())
	}

	// Publish 0.4.2 and 0.5.0; update must honor the 0.4 constraint.
	gh.SetReleases("agore-dev/agore-skill", []cliRelease{
		makeRelease(t, "agore-skill", "skill", "v0.4.1", `echo "skill-0.4.1"`),
		makeRelease(t, "agore-skill", "skill", "v0.4.2", `echo "skill-0.4.2"`),
		makeRelease(t, "agore-skill", "skill", "v0.5.0", `echo "skill-0.5.0"`),
	})
	out.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "update", "skill"}); code != 0 {
		t.Fatalf("update failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "updated skill 0.4.1 -> 0.4.2") {
		t.Errorf("update output = %q", out.String())
	}
	pluginsDir := filepath.Join(dataHome, "agore", "plugins", "skill")
	if _, err := os.Stat(filepath.Join(pluginsDir, "0.4.2", "agore-skill")); err != nil {
		t.Errorf("0.4.2 binary missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pluginsDir, "0.5.0")); !os.IsNotExist(err) {
		t.Errorf("0.5.0 should not be installed for constraint 0.4")
	}
	// Dispatch now runs the updated 0.4.2 binary.
	out.Reset()
	if code := app.Run(context.Background(), []string{"skill"}); code != 0 {
		t.Fatalf("dispatch updated skill failed: %s", errBuf.String())
	}
	if strings.TrimSpace(out.String()) != "skill-0.4.2" {
		t.Errorf("updated dispatch output = %q", out.String())
	}
	// Update again is up to date.
	out.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "update"}); code != 0 {
		t.Fatalf("update all failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "up to date skill 0.4.2") {
		t.Errorf("update-all output = %q", out.String())
	}

	// Remove via name also updates agore.yaml while preserving other sections.
	out.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "remove", "skill"}); code != 0 {
		t.Fatalf("remove skill failed: %s", errBuf.String())
	}
	if _, err := os.Stat(pluginsDir); !os.IsNotExist(err) {
		t.Errorf("skill dir still exists")
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Plugins) != 0 {
		t.Errorf("plugins after remove = %v, want empty", cfg.Plugins)
	}
	data, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(data), "suite: smoke") || !strings.Contains(string(data), "paths:") {
		t.Errorf("remove wiped preserved sections:\n%s", data)
	}
}

func TestPluginRemoveFromConfig(t *testing.T) {
	workDir := t.TempDir()
	gh := newCLIGitHub(t, map[string][]cliRelease{
		"agore-dev/agore-skill": {{tag: "v0.4.2", assets: makeRelease(t, "agore-skill", "skill", "v0.4.2", `echo skill`).assets}},
		"agore-dev/agore-eval":  {{tag: "v0.2.0", assets: makeRelease(t, "agore-eval", "goreleaser", "v0.2.0", `echo eval`).assets}},
	})
	app, out, errBuf, dataHome := newCLI(t, workDir, gh)
	cfgPath := writeConfig(t, workDir, "version: 1\nplugins:\n  - skill\n  - eval\nskills:\n  keep: true\n")
	if code := app.Run(context.Background(), []string{"plugin", "sync"}); code != 0 {
		t.Fatalf("sync failed: %s", errBuf.String())
	}
	out.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "remove", "--from-config"}); code != 0 {
		t.Fatalf("remove --from-config failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "removed eval") || !strings.Contains(out.String(), "removed skill") {
		t.Errorf("remove --from-config output = %q", out.String())
	}
	for _, name := range []string{"skill", "eval"} {
		if _, err := os.Stat(filepath.Join(dataHome, "agore", "plugins", name)); !os.IsNotExist(err) {
			t.Errorf("%s dir still exists", name)
		}
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Plugins) != 0 {
		t.Errorf("plugins = %v, want empty", cfg.Plugins)
	}
	data, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(data), "skills:") || !strings.Contains(string(data), "keep: true") {
		t.Errorf("unknown section lost:\n%s", data)
	}
}

func TestPluginLinkUnlinkAndVersionDiscovery(t *testing.T) {
	workDir := t.TempDir()
	app, out, errBuf, _ := newCLI(t, workDir, nil)
	linkPath := filepath.Join(t.TempDir(), "agore-hello")
	writeExecutable(t, linkPath, `
if [ "$1" = "--version" ]; then echo "agore-hello v1.2.3"; else echo "hello"; fi
`)
	if code := app.Run(context.Background(), []string{"plugin", "link", linkPath}); code != 0 {
		t.Fatalf("link failed: %s", errBuf.String())
	}
	out.Reset()
	if code := app.Run(context.Background(), []string{"version"}); code != 0 {
		t.Fatalf("version failed: %s", errBuf.String())
	}
	verOut := out.String()
	for _, needle := range []string{"agore dev", "plugins:", "hello 1.2.3 (linked)"} {
		if !strings.Contains(verOut, needle) {
			t.Errorf("version output missing %q:\n%s", needle, verOut)
		}
	}
	out.Reset()
	if code := app.Run(context.Background(), []string{"plugin", "list"}); code != 0 {
		t.Fatalf("list failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "hello -> "+linkPath) {
		t.Errorf("list output missing linked plugin:\n%s", out.String())
	}
}

func TestDoctor(t *testing.T) {
	workDir := t.TempDir()
	app, out, errBuf, _ := newCLI(t, workDir, nil)
	writeConfig(t, workDir, "version: 1\nplugins:\n  - eval\n")
	t.Setenv("GITHUB_TOKEN", "super-secret-token-value")
	if code := app.Run(context.Background(), []string{"doctor"}); code != 0 {
		t.Fatalf("doctor failed: code %d, out %s, err %s", code, out.String(), errBuf.String())
	}
	doctorOut := out.String()
	for _, needle := range []string{"[ok] config:", "[ok] plugin-directory:", "[ok] plugins:", "[ok] github-token: GITHUB_TOKEN is set"} {
		if !strings.Contains(doctorOut, needle) {
			t.Errorf("doctor output missing %q:\n%s", needle, doctorOut)
		}
	}
	if strings.Contains(doctorOut+errBuf.String(), "super-secret-token-value") {
		t.Errorf("doctor leaked the token value")
	}

	// GH_TOKEN fallback.
	out.Reset()
	errBuf.Reset()
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "another-secret")
	if code := app.Run(context.Background(), []string{"doctor"}); code != 0 {
		t.Fatalf("doctor with GH_TOKEN failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "GH_TOKEN is set") || strings.Contains(out.String(), "another-secret") {
		t.Errorf("GH_TOKEN doctor output = %q", out.String())
	}

	// Invalid config version fails.
	writeConfig(t, workDir, "version: 2\n")
	out.Reset()
	errBuf.Reset()
	if code := app.Run(context.Background(), []string{"doctor"}); code != 1 {
		t.Errorf("doctor invalid config code = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "[fail] config:") {
		t.Errorf("doctor invalid config output = %q", out.String())
	}

	// Explicit missing config fails.
	out.Reset()
	errBuf.Reset()
	if code := app.Run(context.Background(), []string{"--config", "missing.yaml", "doctor"}); code != 1 {
		t.Errorf("doctor missing explicit config code = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "[fail] config:") {
		t.Errorf("doctor missing config output = %q", out.String())
	}
}

func TestCompletionScriptsAndPluginForwarding(t *testing.T) {
	workDir := t.TempDir()
	app, out, errBuf, _ := newCLI(t, workDir, nil)
	cases := map[string]string{
		"bash":       "__agore_debug",
		"zsh":        "#compdef agore",
		"fish":       "complete -c agore",
		"powershell": "Register-ArgumentCompleter",
	}
	for shell, needle := range cases {
		out.Reset()
		errBuf.Reset()
		if code := app.Run(context.Background(), []string{"completion", shell}); code != 0 {
			t.Fatalf("completion %s failed: %s", shell, errBuf.String())
		}
		if !strings.Contains(out.String(), needle) {
			t.Errorf("completion %s output missing %q", shell, needle)
		}
	}
	out.Reset()
	errBuf.Reset()
	if code := app.Run(context.Background(), []string{"completion", "tcsh"}); code != 1 {
		t.Errorf("unsupported shell code = %d, want 1", code)
	}

	// Forward __complete / __completeNoDesc to a plugin binary.
	pathDir := t.TempDir()
	writeExecutable(t, filepath.Join(pathDir, "agore-hello"), `
printf 'PLUGIN-ARGS:'
for a in "$@"; do printf ' [%s]' "$a"; done
printf '\n'
`)
	t.Setenv("PATH", pathDir+":/usr/bin:/bin")
	out.Reset()
	errBuf.Reset()
	if code := app.Run(context.Background(), []string{"__complete", "hello", "--f"}); code != 0 {
		t.Fatalf("__complete forwarding failed: code %d, stderr %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "PLUGIN-ARGS: [__complete] [--f]") {
		t.Errorf("__complete output = %q", out.String())
	}
	out.Reset()
	if code := app.Run(context.Background(), []string{"__completeNoDesc", "hello", "sub", ""}); code != 0 {
		t.Fatalf("__completeNoDesc forwarding failed: %s", errBuf.String())
	}
	if !strings.Contains(out.String(), "PLUGIN-ARGS: [__completeNoDesc] [sub] []") {
		t.Errorf("__completeNoDesc output = %q", out.String())
	}
}
