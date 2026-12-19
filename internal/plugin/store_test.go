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
