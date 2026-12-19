package plugin

import (
	"testing"

	"github.com/agore-dev/agore/internal/version"
)

func TestParseSpec(t *testing.T) {
	cases := []struct {
		raw       string
		name      string
		owner     string
		repo      string
		binary    string
		canonical string
		official  bool
	}{
		{"skill", "skill", "agore-dev", "agore-skill", "agore-skill", "skill", true},
		{"skill@latest", "skill", "agore-dev", "agore-skill", "agore-skill", "skill", true},
		{"skill@0.4", "skill", "agore-dev", "agore-skill", "agore-skill", "skill@0.4", true},
		{"skill@v0.4", "skill", "agore-dev", "agore-skill", "agore-skill", "skill@0.4", true},
		{"skill@0.4.2", "skill", "agore-dev", "agore-skill", "agore-skill", "skill@0.4.2", true},
		{"skill@v0.4.2", "skill", "agore-dev", "agore-skill", "agore-skill", "skill@0.4.2", true},
		{"eval@0.2", "eval", "agore-dev", "agore-eval", "agore-eval", "eval@0.2", true},
		{"agore-dev/agore-skill@1", "skill", "agore-dev", "agore-skill", "agore-skill", "skill@1", true},
		{"owner/agore-foo", "foo", "owner", "agore-foo", "agore-foo", "owner/agore-foo", false},
		{"owner/agore-foo@1", "foo", "owner", "agore-foo", "agore-foo", "owner/agore-foo@1", false},
		{"owner/agore-foo@v0.4.2", "foo", "owner", "agore-foo", "agore-foo", "owner/agore-foo@0.4.2", false},
		{"owner/myplugin", "myplugin", "owner", "myplugin", "myplugin", "owner/myplugin", false},
	}
	for _, tc := range cases {
		sp, err := ParseSpec(tc.raw)
		if err != nil {
			t.Fatalf("ParseSpec(%q): %v", tc.raw, err)
		}
		if sp.Name != tc.name || sp.Owner != tc.owner || sp.Repo != tc.repo || sp.Binary != tc.binary || sp.Official != tc.official {
			t.Errorf("ParseSpec(%q) = %+v", tc.raw, sp)
		}
		if sp.String() != tc.canonical {
			t.Errorf("ParseSpec(%q).String() = %q, want %q", tc.raw, sp.String(), tc.canonical)
		}
	}
	for _, bad := range []string{"", "unknown", "@1", "skill@", "skill@v0.4.2-rc.1", "a/b/c", "owner/", "/repo", "owner/agore-", "owner/bad repo", "skill@@1"} {
		if _, err := ParseSpec(bad); err == nil {
			t.Errorf("ParseSpec(%q) succeeded, want error", bad)
		}
	}
}

func TestSpecWithExactVersion(t *testing.T) {
	sp, err := ParseSpec("skill@0.4")
	if err != nil {
		t.Fatal(err)
	}
	pinned := sp.WithExactVersion(version.Version{Major: 0, Minor: 4, Patch: 2})
	if pinned.String() != "skill@0.4.2" {
		t.Errorf("pinned = %q, want skill@0.4.2", pinned.String())
	}
	tp, _ := ParseSpec("owner/agore-foo@1")
	pinnedThird := tp.WithExactVersion(version.Version{Major: 1, Minor: 2, Patch: 3})
	if pinnedThird.String() != "owner/agore-foo@1.2.3" {
		t.Errorf("pinned third = %q", pinnedThird.String())
	}
}

func TestValidatePluginName(t *testing.T) {
	for _, ok := range []string{"skill", "eval", "hello", "my-plugin", "foo_2"} {
		if err := ValidatePluginName(ok); err != nil {
			t.Errorf("ValidatePluginName(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "Bad", "a/b", "-x", "a b"} {
		if err := ValidatePluginName(bad); err == nil {
			t.Errorf("ValidatePluginName(%q) succeeded", bad)
		}
	}
}
