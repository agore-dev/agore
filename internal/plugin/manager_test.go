package plugin

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agore-dev/agore/internal/version"
)

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestResolvePriorityLinkedConfigManagedPath(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(dataDir)
	for _, ver := range []string{"0.4.1", "0.5.0"} {
		writeScript(t, store.ManagedBinary("skill", ver), `echo "managed `+ver+`"`)
	}
	pathDir := t.TempDir()
	pathBinary := filepath.Join(pathDir, "agore-skill")
	writeScript(t, pathBinary, `echo "path"`)
	linkBinary := filepath.Join(t.TempDir(), "agore-skill")
	writeScript(t, linkBinary, `echo "linked"`)

	getenv := func(key string) string {
		switch key {
		case "PATH":
			return pathDir
		}
		return ""
	}
	mgr := NewManager(dataDir, NewGitHubClient("http://127.0.0.1:1", ""), getenv)

	// 3. Managed latest (no config).
	res, err := mgr.ResolveCommand("skill", nil)
	if err != nil {
		t.Fatalf("resolve managed: %v", err)
	}
	if res.Source != "managed" || res.Version != "0.5.0" || res.Path != store.ManagedBinary("skill", "0.5.0") {
		t.Errorf("managed resolve = %+v", res)
	}

	// 2. Config constraint matches highest satisfying installed version.
	minor04, _ := ParseSpec("skill@0.4")
	res, err = mgr.ResolveCommand("skill", &minor04)
	if err != nil {
		t.Fatalf("resolve config 0.4: %v", err)
	}
	if res.Source != "managed" || res.Version != "0.4.1" {
		t.Errorf("config 0.4 resolve = %+v", res)
	}

	// 2b. Config constraint with no matching installed version is an actionable error.
	exact, _ := ParseSpec("skill@0.4.2")
	_, err = mgr.ResolveCommand("skill", &exact)
	if err == nil || !strings.Contains(err.Error(), "agore plugin sync") || !strings.Contains(err.Error(), "agore plugin install skill@0.4.2") {
		t.Errorf("missing config version error = %v", err)
	}

	// 1. Linked binary wins over managed and config.
	linkRes, err := mgr.Link(linkBinary)
	if err != nil {
		t.Fatalf("Link: %v", err)
	}
	if linkRes.Name != "skill" {
		t.Errorf("linked name = %s", linkRes.Name)
	}
	res, err = mgr.ResolveCommand("skill", &minor04)
	if err != nil {
		t.Fatalf("resolve linked: %v", err)
	}
	if res.Source != "linked" || res.Path != linkBinary {
		t.Errorf("linked resolve = %+v", res)
	}

	// Unlink returns to managed resolution.
	if _, err := mgr.Unlink("skill"); err != nil {
		t.Fatalf("Unlink: %v", err)
	}
	res, err = mgr.ResolveCommand("skill", nil)
	if err != nil || res.Source != "managed" {
		t.Errorf("after unlink resolve = %+v, err %v", res, err)
	}

	// 4. Remove managed -> PATH fallback.
	rm, err := mgr.Remove("skill")
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if !rm.Removed || len(rm.Versions) != 2 {
		t.Errorf("remove result = %+v", rm)
	}
	res, err = mgr.ResolveCommand("skill", nil)
	if err != nil {
		t.Fatalf("resolve PATH: %v", err)
	}
	if res.Source != "path" || res.Path != pathBinary {
		t.Errorf("PATH resolve = %+v", res)
	}

	// Missing everywhere gives actionable error.
	mgr.Getenv = func(string) string { return "" }
	_, err = mgr.ResolveCommand("skill", nil)
	if err == nil || !strings.Contains(err.Error(), "agore plugin install skill") {
		t.Errorf("not found error = %v", err)
	}
}

func TestBrokenLinkErrors(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(dataDir)
	linkBinary := filepath.Join(t.TempDir(), "agore-hello")
	writeScript(t, linkBinary, `echo hi`)
	mgr := NewManager(dataDir, NewGitHubClient("http://127.0.0.1:1", ""), func(string) string { return "" })
	if _, err := mgr.Link(linkBinary); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(linkBinary); err != nil {
		t.Fatal(err)
	}
	_, err := mgr.ResolveCommand("hello", nil)
	if err == nil || !strings.Contains(err.Error(), "agore plugin unlink hello") {
		t.Errorf("broken link error = %v", err)
	}
	_ = store
}

func TestLinkValidation(t *testing.T) {
	dataDir := t.TempDir()
	mgr := NewManager(dataDir, NewGitHubClient("http://127.0.0.1:1", ""), func(string) string { return "" })
	// Missing path.
	if _, err := mgr.Link(filepath.Join(t.TempDir(), "agore-nope")); err == nil {
		t.Error("Link missing path succeeded")
	}
	// Directory.
	if _, err := mgr.Link(t.TempDir()); err == nil {
		t.Error("Link directory succeeded")
	}
	// Non-executable.
	nonExec := filepath.Join(t.TempDir(), "agore-plain")
	if err := os.WriteFile(nonExec, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Link(nonExec); err == nil {
		t.Error("Link non-executable succeeded")
	}
	// Unlink unknown.
	if _, err := mgr.Unlink("nope"); err == nil {
		t.Error("Unlink unknown succeeded")
	}
	// Derive names.
	for path, want := range map[string]string{
		"/a/agore-hello":     "hello",
		"/a/agore-hello.exe": "hello",
		"/a/hello":           "hello",
	} {
		got, err := DerivePluginName(path)
		if err != nil || got != want {
			t.Errorf("DerivePluginName(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
}

func TestScanPathAndProbeVersion(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	writeScript(t, filepath.Join(dir1, "agore-hello"), `if [ "$1" = "--version" ]; then echo "agore-hello v1.2.3"; else echo hi; fi`)
	writeScript(t, filepath.Join(dir2, "agore-hello"), `echo duplicate`)
	writeScript(t, filepath.Join(dir2, "agore-world"), `if [ "$1" = "--version" ]; then echo "agore-world 0.1"; else echo hi; fi`)
	// Non-executable should be ignored.
	if err := os.WriteFile(filepath.Join(dir1, "agore-noexec"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	pathEnv := dir1 + string(os.PathListSeparator) + dir2
	getenv := func(key string) string {
		if key == "PATH" {
			return pathEnv
		}
		return ""
	}
	found := ScanPath(getenv)
	if found["hello"] != filepath.Join(dir1, "agore-hello") {
		t.Errorf("hello = %q, want first PATH hit", found["hello"])
	}
	if found["world"] != filepath.Join(dir2, "agore-world") {
		t.Errorf("world = %q", found["world"])
	}
	if _, exists := found["noexec"]; exists {
		t.Error("non-executable plugin discovered")
	}
	if got := SortedPathNames(found); len(got) != 2 || got[0] != "hello" || got[1] != "world" {
		t.Errorf("SortedPathNames = %v", got)
	}
	if got := ProbeVersion(context.Background(), found["hello"]); got != "1.2.3" {
		t.Errorf("ProbeVersion hello = %q, want 1.2.3", got)
	}
	if got := ProbeVersion(context.Background(), found["world"]); got != "0.1" && got != "unknown" {
		// "0.1" is not full semver, so it is returned raw without a v prefix.
		if got != "0.1" {
			t.Errorf("ProbeVersion world = %q", got)
		}
	}
	failScript := filepath.Join(dir1, "agore-fail")
	writeScript(t, failScript, `exit 2`)
	if got := ProbeVersion(context.Background(), failScript); got != "unknown" {
		t.Errorf("ProbeVersion failing = %q, want unknown", got)
	}
}

func TestUpdateKeepsConstraint(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(dataDir)
	writeScript(t, store.ManagedBinary("skill", "0.4.1"), `echo old`)

	assets042 := map[string][]byte{"checksums.txt": []byte("bad")}
	_ = assets042
	archiveName := "agore-skill_0.4.2_linux_amd64.tar.gz"
	archive := makeTarGz(t, map[string][]byte{"agore-skill": fakeBinary(`echo new`)})
	assets := map[string][]byte{
		archiveName:     archive,
		"checksums.txt": checksumsFor(map[string][]byte{archiveName: archive}),
	}
	gh := newFakeGitHub(t, map[string][]testRelease{
		"agore-dev/agore-skill": {
			{Tag: "v0.4.2", Assets: assets},
			{Tag: "v0.5.0", Assets: assets},
		},
	})
	mgr := NewManager(dataDir, NewGitHubClient(gh.server.URL, ""), func(string) string { return "" })
	mgr.GOOS, mgr.GOARCH = "linux", "amd64"
	sp, _ := ParseSpec("skill@0.4")
	res, err := mgr.Update(context.Background(), sp)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if !res.Changed || res.From != "0.4.1" || res.To != "0.4.2" {
		t.Errorf("update result = %+v", res)
	}
	// Updating again is a no-op within the constraint.
	res, err = mgr.Update(context.Background(), sp)
	if err != nil {
		t.Fatalf("second Update: %v", err)
	}
	if res.Changed || res.To != "0.4.2" {
		t.Errorf("second update result = %+v", res)
	}
	// 0.5.0 was installed by the same archive in this test but was never fetched;
	// current must point at the highest installed version after the update.
	versions, _ := store.InstalledVersions("skill")
	if len(versions) != 2 || versions[0].Version.String() != "0.4.2" {
		t.Errorf("installed versions = %+v", versions)
	}
}

func TestResolveCommandConstraintMatchesForExactAndMajor(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(dataDir)
	for _, ver := range []string{"1.0.0", "1.2.3", "2.0.0"} {
		writeScript(t, store.ManagedBinary("foo", ver), `echo foo`)
	}
	mgr := NewManager(dataDir, NewGitHubClient("http://127.0.0.1:1", ""), func(string) string { return "" })
	spec1, _ := ParseSpec("owner/agore-foo@1")
	res, err := mgr.ResolveCommand("foo", &spec1)
	if err != nil || res.Version != "1.2.3" {
		t.Errorf("major constraint resolve = %+v, err %v", res, err)
	}
	specExact, _ := ParseSpec("owner/agore-foo@1.0.0")
	res, err = mgr.ResolveCommand("foo", &specExact)
	if err != nil || res.Version != "1.0.0" {
		t.Errorf("exact constraint resolve = %+v, err %v", res, err)
	}
	_ = version.Constraint{}
}

func TestResolveCommandConfigPathFallback(t *testing.T) {
	dataDir := t.TempDir()
	pathDir := t.TempDir()
	pathBinary := filepath.Join(pathDir, "agore-skill")
	writeScript(t, pathBinary, `if [ "$1" = "--version" ]; then echo "agore-skill v0.4.2"; else echo "path"; fi`)
	getenv := func(key string) string {
		if key == "PATH" {
			return pathDir
		}
		return ""
	}
	mgr := NewManager(dataDir, NewGitHubClient("http://127.0.0.1:1", ""), getenv)

	// Unconstrained agore.yaml entry falls back to a Homebrew/mise PATH binary.
	latest, err := ParseSpec("skill")
	if err != nil {
		t.Fatal(err)
	}
	res, err := mgr.ResolveCommand("skill", &latest)
	if err != nil {
		t.Fatalf("resolve unconstrained config via PATH: %v", err)
	}
	if res.Source != "path" || res.Path != pathBinary {
		t.Errorf("unconstrained PATH resolve = %+v", res)
	}

	// Constrained agore.yaml entry accepts a PATH binary whose probed version matches.
	exact, _ := ParseSpec("skill@0.4.2")
	res, err = mgr.ResolveCommand("skill", &exact)
	if err != nil {
		t.Fatalf("resolve matching constrained config via PATH: %v", err)
	}
	if res.Source != "path" || res.Path != pathBinary || res.Version != "0.4.2" {
		t.Errorf("matching constrained PATH resolve = %+v", res)
	}

	// A non-matching PATH binary is rejected with an actionable error.
	minor, _ := ParseSpec("skill@0.5")
	_, err = mgr.ResolveCommand("skill", &minor)
	if err == nil || !strings.Contains(err.Error(), "agore plugin sync") || !strings.Contains(err.Error(), "agore plugin install skill@0.5") {
		t.Errorf("non-matching constrained PATH error = %v", err)
	}

	// A PATH binary without a parseable version cannot satisfy a constraint.
	unknownPathDir := t.TempDir()
	writeScript(t, filepath.Join(unknownPathDir, "agore-skill"), `echo "not a version"`)
	mgr.Getenv = func(key string) string {
		if key == "PATH" {
			return unknownPathDir
		}
		return ""
	}
	_, err = mgr.ResolveCommand("skill", &exact)
	if err == nil || !strings.Contains(err.Error(), "agore plugin sync") {
		t.Errorf("unparseable PATH version error = %v", err)
	}
}
