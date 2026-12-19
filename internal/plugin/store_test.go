package plugin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreVersionsAndCurrent(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(dataDir)
	for _, ver := range []string{"0.4.1", "0.4.2", "0.5.0"} {
		bin := store.ManagedBinary("skill", ver)
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bin, []byte(ver), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	versions, err := store.InstalledVersions("skill")
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 3 || versions[0].Version.String() != "0.5.0" || versions[1].Version.String() != "0.4.2" || versions[2].Version.String() != "0.4.1" {
		t.Fatalf("unexpected versions: %+v", versions)
	}
	if err := store.SetCurrent("skill", "0.4.2"); err != nil {
		t.Fatal(err)
	}
	cur, ok := store.CurrentVersion("skill")
	if !ok || cur != "0.4.2" {
		t.Fatalf("current = %q, %v; want 0.4.2", cur, ok)
	}
	if err := store.SetCurrentHighest("skill"); err != nil {
		t.Fatal(err)
	}
	cur, ok = store.CurrentVersion("skill")
	if !ok || cur != "0.5.0" {
		t.Fatalf("current = %q, %v; want 0.5.0", cur, ok)
	}
	managed, err := store.ListManaged()
	if err != nil {
		t.Fatal(err)
	}
	if len(managed) != 1 || managed[0].Name != "skill" || managed[0].Current != "0.5.0" {
		t.Fatalf("managed = %+v", managed)
	}
}

func TestStoreLinksRoundTrip(t *testing.T) {
	store := NewStore(t.TempDir())
	links, err := store.LoadLinks()
	if err != nil || len(links) != 0 {
		t.Fatalf("initial links = %v, err %v", links, err)
	}
	links["hello"] = "/tmp/agore-hello"
	if err := store.SaveLinks(links); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.LoadLinks()
	if err != nil {
		t.Fatal(err)
	}
	if loaded["hello"] != "/tmp/agore-hello" {
		t.Fatalf("loaded = %v", loaded)
	}
}

func TestStoreMetadataRoundTrip(t *testing.T) {
	store := NewStore(t.TempDir())
	bin := store.ManagedBinary("foo", "1.2.3")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	md := Metadata{Name: "foo", Owner: "owner", Repo: "agore-foo", Binary: "agore-foo", Version: "1.2.3"}
	if err := store.WriteMetadata("foo", "1.2.3", md); err != nil {
		t.Fatal(err)
	}
	got, err := store.LatestMetadata("foo")
	if err != nil {
		t.Fatal(err)
	}
	if got.Owner != "owner" || got.Repo != "agore-foo" || got.Version != "1.2.3" {
		t.Fatalf("metadata = %+v", got)
	}
}

func envMap(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestDataDirAndCacheDirForOS(t *testing.T) {
	cases := []struct {
		name      string
		goos      string
		env       map[string]string
		wantData  string
		wantCache string
	}{
		{
			name:      "unix with XDG variables",
			goos:      "linux",
			env:       map[string]string{"XDG_DATA_HOME": "/xdg/data", "XDG_CACHE_HOME": "/xdg/cache"},
			wantData:  filepath.Join("/xdg/data", "agore"),
			wantCache: filepath.Join("/xdg/cache", "agore"),
		},
		{
			name:      "windows with LOCALAPPDATA",
			goos:      "windows",
			env:       map[string]string{"LOCALAPPDATA": `C:\Users\tester\AppData\Local`, "XDG_DATA_HOME": "/ignored", "XDG_CACHE_HOME": "/ignored"},
			wantData:  `C:\Users\tester\AppData\Local\agore`,
			wantCache: `C:\Users\tester\AppData\Local\agore\Cache`,
		},
		{
			name:      "windows with trailing separator in LOCALAPPDATA",
			goos:      "windows",
			env:       map[string]string{"LOCALAPPDATA": `C:\Users\tester\AppData\Local\`},
			wantData:  `C:\Users\tester\AppData\Local\agore`,
			wantCache: `C:\Users\tester\AppData\Local\agore\Cache`,
		},
		{
			name:      "windows falls back to USERPROFILE",
			goos:      "windows",
			env:       map[string]string{"USERPROFILE": `D:\Profiles\tester`},
			wantData:  `D:\Profiles\tester\AppData\Local\agore`,
			wantCache: `D:\Profiles\tester\AppData\Local\agore\Cache`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := dataDirForOS(tc.goos, envMap(tc.env))
			if err != nil {
				t.Fatalf("dataDirForOS: %v", err)
			}
			if data != tc.wantData {
				t.Errorf("dataDirForOS = %q, want %q", data, tc.wantData)
			}
			cache, err := cacheDirForOS(tc.goos, envMap(tc.env))
			if err != nil {
				t.Fatalf("cacheDirForOS: %v", err)
			}
			if cache != tc.wantCache {
				t.Errorf("cacheDirForOS = %q, want %q", cache, tc.wantCache)
			}
		})
	}
}

func TestDataDirAndCacheDirUnixHomeFallback(t *testing.T) {
	t.Setenv("HOME", "/home/tester")
	env := envMap(map[string]string{"HOME": "/home/tester"})
	data, err := dataDirForOS("linux", env)
	if err != nil {
		t.Fatalf("dataDirForOS: %v", err)
	}
	if want := filepath.Join("/home/tester", ".local", "share", "agore"); data != want {
		t.Errorf("dataDirForOS = %q, want %q", data, want)
	}
	cache, err := cacheDirForOS("linux", env)
	if err != nil {
		t.Fatalf("cacheDirForOS: %v", err)
	}
	if want := filepath.Join("/home/tester", ".cache", "agore"); cache != want {
		t.Errorf("cacheDirForOS = %q, want %q", cache, want)
	}
}
