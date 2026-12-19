package plugin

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

	"github.com/agore-dev/agore/internal/version"
)

type testRelease struct {
	Tag        string
	Prerelease bool
	Assets     map[string][]byte
}

type fakeGitHub struct {
	server   *httptest.Server
	releases map[string][]testRelease // "owner/repo" -> releases
	mu       sync.Mutex
	files    map[string][]byte
}

func newFakeGitHub(t *testing.T, releases map[string][]testRelease) *fakeGitHub {
	t.Helper()
	f := &fakeGitHub{releases: releases, files: map[string][]byte{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			rest := strings.TrimPrefix(r.URL.Path, "/repos/")
			if strings.HasSuffix(rest, "/releases/latest") {
				key := strings.TrimSuffix(rest, "/releases/latest")
				f.serveLatest(w, r, key)
				return
			}
			if strings.HasSuffix(rest, "/releases") {
				key := strings.TrimSuffix(rest, "/releases")
				f.serveList(w, r, key)
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/download/") {
			id := strings.TrimPrefix(r.URL.Path, "/download/")
			f.mu.Lock()
			data, ok := f.files[id]
			f.mu.Unlock()
			if ok {
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = w.Write(data)
				return
			}
			http.NotFound(w, r)
			return
		}
		http.NotFound(w, r)
	})
	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeGitHub) toRelease(key string, rel testRelease) Release {
	out := Release{TagName: rel.Tag, Prerelease: rel.Prerelease}
	names := make([]string, 0, len(rel.Assets))
	for name := range rel.Assets {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		id := key + "@" + rel.Tag + "/" + name
		f.mu.Lock()
		f.files[id] = rel.Assets[name]
		f.mu.Unlock()
		out.Assets = append(out.Assets, Asset{
			Name:               name,
			BrowserDownloadURL: f.server.URL + "/download/" + id,
		})
	}
	return out
}

func (f *fakeGitHub) serveList(w http.ResponseWriter, _ *http.Request, key string) {
	rels, ok := f.releases[key]
	if !ok {
		http.NotFound(w, nil)
		return
	}
	out := make([]Release, 0, len(rels))
	for _, rel := range rels {
		out = append(out, f.toRelease(key, rel))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

func (f *fakeGitHub) serveLatest(w http.ResponseWriter, _ *http.Request, key string) {
	rels, ok := f.releases[key]
	if !ok {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	var best *testRelease
	var bestV version.Version
	for i := range rels {
		rel := &rels[i]
		if rel.Prerelease {
			continue
		}
		v, err := version.ParseReleaseTag(rel.Tag)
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
	_ = json.NewEncoder(w).Encode(f.toRelease(key, *best))
}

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
		hdr := &tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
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

func checksumsFor(assets map[string][]byte) []byte {
	names := make([]string, 0, len(assets))
	for name := range assets {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		sum := sha256.Sum256(assets[name])
		fmt.Fprintf(&b, "%s  %s\n", hex.EncodeToString(sum[:]), name)
	}
	return []byte(b.String())
}

func fakeBinary(script string) []byte {
	return []byte("#!/bin/sh\n" + script + "\n")
}

func TestMatchReleaseAsset(t *testing.T) {
	assets := []Asset{
		{Name: "checksums.txt"},
		{Name: "agore-skill_0.4.2_linux_amd64.tar.gz"},
		{Name: "agore-skill_0.4.2_Linux_x86_64.tar.gz"},
		{Name: "agore-skill_0.4.2_Darwin_x86_64.tar.gz"},
		{Name: "agore-skill_0.4.2_Darwin_arm64.tar.gz"},
		{Name: "agore-skill_0.4.2_Windows_x86_64.zip"},
		{Name: "agore-skill_0.4.2_Windows_x86_64.tar.gz"},
		{Name: "agore-skill_0.4.2_windows_amd64.zip"},
		{Name: "agore-skill_0.4.2_linux_arm64.tar.gz"},
		{Name: "agore-skill_0.4.2_linux_aarch64.tar.gz"},
	}
	cases := []struct {
		goos, goarch string
		want         string
	}{
		{"linux", "amd64", "agore-skill_0.4.2_linux_amd64.tar.gz"},
		{"darwin", "amd64", "agore-skill_0.4.2_Darwin_x86_64.tar.gz"},
		{"darwin", "arm64", "agore-skill_0.4.2_Darwin_arm64.tar.gz"},
		{"windows", "amd64", "agore-skill_0.4.2_Windows_x86_64.zip"},
		{"linux", "arm64", "agore-skill_0.4.2_linux_arm64.tar.gz"},
	}
	for _, tc := range cases {
		got, err := MatchReleaseAsset(assets, tc.goos, tc.goarch)
		if err != nil {
			t.Fatalf("MatchReleaseAsset(%s/%s): %v", tc.goos, tc.goarch, err)
		}
		if got.Name != tc.want {
			t.Errorf("MatchReleaseAsset(%s/%s) = %q, want %q", tc.goos, tc.goarch, got.Name, tc.want)
		}
	}
	// GoReleaser default naming from agore-eval.
	evalAssets := []Asset{{Name: "agore-eval_Linux_x86_64.tar.gz"}, {Name: "checksums.txt"}}
	got, err := MatchReleaseAsset(evalAssets, "linux", "amd64")
	if err != nil || got.Name != "agore-eval_Linux_x86_64.tar.gz" {
		t.Fatalf("eval asset match = %q, err %v", got.Name, err)
	}
	if _, err := MatchReleaseAsset([]Asset{{Name: "checksums.txt"}}, "linux", "amd64"); err == nil {
		t.Error("expected no matching asset error")
	}
	if _, err := MatchReleaseAsset(assets, "plan9", "amd64"); err == nil {
		t.Error("expected unsupported OS error")
	}
}

func TestFindChecksumsAsset(t *testing.T) {
	a, err := FindChecksumsAsset([]Asset{{Name: "foo.tar.gz"}, {Name: "checksums.txt"}})
	if err != nil || a.Name != "checksums.txt" {
		t.Fatalf("FindChecksumsAsset = %q, %v", a.Name, err)
	}
	if _, err := FindChecksumsAsset([]Asset{{Name: "foo.tar.gz"}}); err == nil {
		t.Error("expected missing checksums error")
	}
}

func TestParseChecksums(t *testing.T) {
	sum := strings.Repeat("a", 64)
	data := []byte(sum + "  agore-skill_0.4.2_linux_amd64.tar.gz\n" +
		strings.Repeat("B", 64) + " *agore-skill_0.4.2_darwin_arm64.tar.gz\n\n")
	sums, err := ParseChecksums(data)
	if err != nil {
		t.Fatal(err)
	}
	if sums["agore-skill_0.4.2_linux_amd64.tar.gz"] != sum {
		t.Errorf("missing linux sum: %v", sums)
	}
	if sums["agore-skill_0.4.2_darwin_arm64.tar.gz"] != strings.Repeat("b", 64) {
		t.Errorf("star checksum not parsed: %v", sums)
	}
	for _, bad := range []string{"", "# only comment\n", "nothex  file\n", "abc  file\n"} {
		if _, err := ParseChecksums([]byte(bad)); err == nil {
			t.Errorf("ParseChecksums(%q) succeeded, want error", bad)
		}
	}
}

func TestResolveReleaseConstraintsAndAuth(t *testing.T) {
	var gotAuth string
	mux := http.NewServeMux()
	rels := []Release{
		{TagName: "v0.4.0"},
		{TagName: "v0.4.1"},
		{TagName: "v0.5.0-rc.1", Prerelease: true},
		{TagName: "v1.0.0"},
		{TagName: "1.1.0"},
		{TagName: "v2.0.0", Draft: true},
	}
	mux.HandleFunc("/repos/acme/agore-foo/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(rels[4])
	})
	mux.HandleFunc("/repos/acme/agore-foo/releases", func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(rels)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := NewGitHubClient(srv.URL, "test-token")

	cases := []struct {
		constraint string
		want       string
	}{
		{"latest", "1.1.0"},
		{"1", "1.1.0"},
		{"0.4", "0.4.1"},
		{"0.4.2", ""},
	}
	for _, tc := range cases {
		c, err := version.ParseConstraint(tc.constraint)
		if err != nil {
			t.Fatal(err)
		}
		rel, err := client.ResolveRelease(context.Background(), "acme", "agore-foo", c)
		if tc.want == "" {
			if err == nil {
				t.Errorf("constraint %s resolved to %s, want error", tc.constraint, rel.Version)
			}
			continue
		}
		if err != nil {
			t.Fatalf("constraint %s: %v", tc.constraint, err)
		}
		if rel.Version.String() != tc.want || rel.TagName != "v"+tc.want && rel.TagName != tc.want {
			t.Errorf("constraint %s -> version %s tag %q, want %s", tc.constraint, rel.Version, rel.TagName, tc.want)
		}
	}
	if gotAuth != "Bearer test-token" {
		t.Errorf("Authorization = %q, want Bearer test-token", gotAuth)
	}
}

func TestResolveReleaseLatestFallsBackToList(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/acme/agore-foo/releases", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]Release{{TagName: "v0.7.0"}})
	})
	// /releases/latest intentionally returns 404 from the default mux.
	srv := httptest.NewServer(mux)
	defer srv.Close()
	client := NewGitHubClient(srv.URL, "")
	rel, err := client.ResolveRelease(context.Background(), "acme", "agore-foo", version.Constraint{Kind: version.ConstraintLatest})
	if err != nil {
		t.Fatalf("ResolveRelease: %v", err)
	}
	if rel.Version.String() != "0.7.0" {
		t.Errorf("version = %s, want 0.7.0", rel.Version)
	}
}

func newTestManager(t *testing.T, baseURL, goos, goarch string) (*Manager, *Store, string) {
	t.Helper()
	dataDir := t.TempDir()
	t.Setenv("XDG_DATA_HOME", dataDir)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	store := NewStore(dataDir)
	mgr := NewManager(dataDir, NewGitHubClient(baseURL, ""), nil)
	mgr.GOOS = goos
	mgr.GOARCH = goarch
	return mgr, store, dataDir
}

func TestInstallTarGzWithChecksumAndConstraint(t *testing.T) {
	binary := fakeBinary(`echo "skill {{version}}"`)
	archiveName := "agore-skill_0.4.2_linux_amd64.tar.gz"
	assets := map[string][]byte{
		archiveName: makeTarGz(t, map[string][]byte{"agore-skill": binary}),
	}
	assets["checksums.txt"] = checksumsFor(map[string][]byte{archiveName: assets[archiveName]})
	gh := newFakeGitHub(t, map[string][]testRelease{
		"agore-dev/agore-skill": {
			{Tag: "v0.4.1", Assets: map[string][]byte{"checksums.txt": []byte("bad")}},
			{Tag: "v0.4.2", Assets: assets},
			{Tag: "v0.5.0", Prerelease: true, Assets: assets},
		},
	})
	mgr, store, _ := newTestManager(t, gh.server.URL, "linux", "amd64")

	sp, err := ParseSpec("skill@v0.4")
	if err != nil {
		t.Fatal(err)
	}
	res, err := mgr.Install(context.Background(), sp, false)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if res.Version != "0.4.2" || res.AlreadyInstalled {
		t.Errorf("result = %+v", res)
	}
	target := store.ManagedBinary("skill", "0.4.2")
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("installed binary missing: %v", err)
	}
	if string(data) != string(binary) {
		t.Errorf("binary content mismatch: %q", data)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Errorf("installed binary is not executable: %v", info.Mode())
	}
	cur, ok := store.CurrentVersion("skill")
	if !ok || cur != "0.4.2" {
		t.Errorf("current = %q, %v; want 0.4.2", cur, ok)
	}
	md, err := store.ReadMetadata("skill", "0.4.2")
	if err != nil {
		t.Fatalf("metadata: %v", err)
	}
	if md.Owner != "agore-dev" || md.Repo != "agore-skill" {
		t.Errorf("metadata = %+v", md)
	}

	// Exact version already installed must not touch the network.
	mgr.Client = NewGitHubClient("http://127.0.0.1:1", "")
	exact, _ := ParseSpec("skill@v0.4.2")
	res2, err := mgr.Install(context.Background(), exact, false)
	if err != nil {
		t.Fatalf("second exact install: %v", err)
	}
	if !res2.AlreadyInstalled || res2.Version != "0.4.2" {
		t.Errorf("second install result = %+v", res2)
	}
}

func TestInstallGoReleaserNaming(t *testing.T) {
	archiveName := "agore-eval_Linux_x86_64.tar.gz"
	assets := map[string][]byte{
		archiveName: makeTarGz(t, map[string][]byte{"agore-eval": fakeBinary(`echo eval`)}),
	}
	assets["checksums.txt"] = checksumsFor(map[string][]byte{archiveName: assets[archiveName]})
	gh := newFakeGitHub(t, map[string][]testRelease{
		"agore-dev/agore-eval": {{Tag: "v0.2.0", Assets: assets}},
	})
	mgr, store, _ := newTestManager(t, gh.server.URL, "linux", "amd64")
	sp, _ := ParseSpec("eval@0.2")
	res, err := mgr.Install(context.Background(), sp, false)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if res.Version != "0.2.0" {
		t.Errorf("version = %s", res.Version)
	}
	if _, err := os.Stat(store.ManagedBinary("eval", "0.2.0")); err != nil {
		t.Errorf("binary missing: %v", err)
	}
}

func TestInstallZipForWindows(t *testing.T) {
	archiveName := "agore-eval_Windows_x86_64.zip"
	assets := map[string][]byte{
		archiveName: makeZip(t, map[string][]byte{"agore-eval.exe": []byte("MZfake")}),
	}
	assets["checksums.txt"] = checksumsFor(map[string][]byte{archiveName: assets[archiveName]})
	gh := newFakeGitHub(t, map[string][]testRelease{
		"agore-dev/agore-eval": {{Tag: "v0.2.0", Assets: assets}},
	})
	mgr, store, _ := newTestManager(t, gh.server.URL, "windows", "amd64")
	sp, _ := ParseSpec("eval@0.2.0")
	if _, err := mgr.Install(context.Background(), sp, false); err != nil {
		t.Fatalf("Install zip: %v", err)
	}
	target := store.ManagedBinary("eval", "0.2.0")
	if runtime.GOOS == "windows" && !strings.HasSuffix(target, "agore-eval.exe") {
		t.Errorf("target = %s, want .exe suffix", target)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "MZfake" {
		t.Errorf("zip binary = %q, err %v", data, err)
	}
}

func TestInstallChecksumMismatchFailsClosed(t *testing.T) {
	archiveName := "agore-skill_0.4.2_linux_amd64.tar.gz"
	archive := makeTarGz(t, map[string][]byte{"agore-skill": fakeBinary(`echo tampered`)})
	assets := map[string][]byte{
		archiveName:     archive,
		"checksums.txt": []byte(strings.Repeat("0", 64) + "  " + archiveName + "\n"),
	}
	gh := newFakeGitHub(t, map[string][]testRelease{
		"agore-dev/agore-skill": {{Tag: "v0.4.2", Assets: assets}},
	})
	mgr, store, _ := newTestManager(t, gh.server.URL, "linux", "amd64")
	sp, _ := ParseSpec("skill@0.4.2")
	_, err := mgr.Install(context.Background(), sp, false)
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("Install error = %v, want SHA-256 mismatch", err)
	}
	if _, statErr := os.Stat(store.ManagedBinary("skill", "0.4.2")); !os.IsNotExist(statErr) {
		t.Errorf("binary should not exist after checksum failure (stat err %v)", statErr)
	}
}

func TestInstallMissingChecksumsFailsClosed(t *testing.T) {
	archiveName := "agore-skill_0.4.2_linux_amd64.tar.gz"
	assets := map[string][]byte{
		archiveName: makeTarGz(t, map[string][]byte{"agore-skill": fakeBinary(`echo ok`)}),
	}
	gh := newFakeGitHub(t, map[string][]testRelease{
		"agore-dev/agore-skill": {{Tag: "v0.4.2", Assets: assets}},
	})
	mgr, store, _ := newTestManager(t, gh.server.URL, "linux", "amd64")
	sp, _ := ParseSpec("skill@0.4.2")
	_, err := mgr.Install(context.Background(), sp, false)
	if err == nil || !strings.Contains(err.Error(), "checksums.txt") {
		t.Fatalf("Install error = %v, want checksums.txt error", err)
	}
	if _, statErr := os.Stat(store.ManagedBinary("skill", "0.4.2")); !os.IsNotExist(statErr) {
		t.Errorf("binary should not exist when checksums missing")
	}
}

func TestInstallChecksumsMissingEntryFailsClosed(t *testing.T) {
	archiveName := "agore-skill_0.4.2_linux_amd64.tar.gz"
	archive := makeTarGz(t, map[string][]byte{"agore-skill": fakeBinary(`echo ok`)})
	assets := map[string][]byte{
		archiveName:     archive,
		"checksums.txt": []byte(strings.Repeat("a", 64) + "  other.tar.gz\n"),
	}
	gh := newFakeGitHub(t, map[string][]testRelease{
		"agore-dev/agore-skill": {{Tag: "v0.4.2", Assets: assets}},
	})
	mgr, _, _ := newTestManager(t, gh.server.URL, "linux", "amd64")
	sp, _ := ParseSpec("skill@0.4.2")
	_, err := mgr.Install(context.Background(), sp, false)
	if err == nil || !strings.Contains(err.Error(), "no entry") {
		t.Fatalf("Install error = %v, want missing entry error", err)
	}
}

func TestExtractRejectsPathTraversal(t *testing.T) {
	dir := t.TempDir()
	tarPath := filepath.Join(dir, "evil.tar.gz")
	evil := makeTarGz(t, map[string][]byte{
		"../evil":     []byte("evil"),
		"agore-hello": []byte("hello"),
	})
	if err := os.WriteFile(tarPath, evil, 0o644); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "out", "agore-hello")
	if err := ExtractBinary(tarPath, "tar.gz", []string{"agore-hello"}, target); err == nil {
		t.Fatal("tar extraction succeeded on traversal entry, want error")
	}
	if _, err := os.Stat(filepath.Join(dir, "evil")); !os.IsNotExist(err) {
		t.Error("traversal file was created")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Error("target should not exist after failed extraction")
	}

	zipPath := filepath.Join(dir, "evil.zip")
	evilZip := makeZip(t, map[string][]byte{
		"/abs/evil":   []byte("evil"),
		"agore-hello": []byte("hello"),
	})
	if err := os.WriteFile(zipPath, evilZip, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ExtractBinary(zipPath, "zip", []string{"agore-hello"}, target); err == nil {
		t.Fatal("zip extraction succeeded on absolute entry, want error")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Error("target should not exist after failed zip extraction")
	}
}
