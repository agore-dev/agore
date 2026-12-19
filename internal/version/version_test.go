package version

import (
	"reflect"
	"testing"
)

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in   string
		want string
		pre  bool
	}{
		{"0.4.2", "0.4.2", false},
		{"v0.4.2", "0.4.2", false},
		{"1", "", false},
	}
	for _, tc := range cases[:2] {
		v, err := ParseVersion(tc.in)
		if err != nil {
			t.Fatalf("ParseVersion(%q): %v", tc.in, err)
		}
		if v.String() != tc.want {
			t.Errorf("ParseVersion(%q).String() = %q, want %q", tc.in, v.String(), tc.want)
		}
	}
	v, err := ParseVersion("v1.2.3-rc.1+meta")
	if err != nil {
		t.Fatalf("prerelease parse: %v", err)
	}
	if v.String() != "1.2.3-rc.1" || !v.IsPrerelease() {
		t.Errorf("prerelease parsed as %q pre=%v", v.String(), v.IsPrerelease())
	}
	for _, bad := range []string{"", "1", "1.2", "1.2.3.4", "v", "1.x.3", "1..2"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("ParseVersion(%q) succeeded, want error", bad)
		}
	}
}

func TestParseConstraint(t *testing.T) {
	cases := []struct {
		in        string
		kind      ConstraintKind
		canonical string
		suffix    string
	}{
		{"", ConstraintLatest, "latest", ""},
		{"latest", ConstraintLatest, "latest", ""},
		{"1", ConstraintMajor, "1", "1"},
		{"v1", ConstraintMajor, "1", "1"},
		{"0.4", ConstraintMinor, "0.4", "0.4"},
		{"v0.4", ConstraintMinor, "0.4", "0.4"},
		{"0.4.2", ConstraintExact, "0.4.2", "0.4.2"},
		{"v0.4.2", ConstraintExact, "0.4.2", "0.4.2"},
	}
	for _, tc := range cases {
		c, err := ParseConstraint(tc.in)
		if err != nil {
			t.Fatalf("ParseConstraint(%q): %v", tc.in, err)
		}
		if c.Kind != tc.kind || c.String() != tc.canonical || c.Suffix() != tc.suffix {
			t.Errorf("ParseConstraint(%q) = kind %v str %q suffix %q; want kind %v str %q suffix %q",
				tc.in, c.Kind, c.String(), c.Suffix(), tc.kind, tc.canonical, tc.suffix)
		}
	}
	for _, bad := range []string{"v", "1.2.3.4", "abc", "1.x", "v0.4.2-rc.1", "-1"} {
		if _, err := ParseConstraint(bad); err == nil {
			t.Errorf("ParseConstraint(%q) succeeded, want error", bad)
		}
	}
}

func TestConstraintMatchesAndMaxSatisfying(t *testing.T) {
	versions := []Version{
		{Major: 0, Minor: 4, Patch: 1},
		{Major: 0, Minor: 4, Patch: 2},
		{Major: 0, Minor: 5, Patch: 0},
		{Major: 1, Minor: 0, Patch: 0, Pre: "rc.1"},
		{Major: 1, Minor: 0, Patch: 0},
		{Major: 1, Minor: 2, Patch: 3},
		{Major: 2, Minor: 0, Patch: 0},
	}
	cases := []struct {
		constraint string
		want       string
		ok         bool
	}{
		{"latest", "2.0.0", true},
		{"1", "1.2.3", true},
		{"0.4", "0.4.2", true},
		{"0.4.2", "0.4.2", true},
		{"v0.4.2", "0.4.2", true},
		{"0.4.3", "", false},
		{"3", "", false},
	}
	for _, tc := range cases {
		c, err := ParseConstraint(tc.constraint)
		if err != nil {
			t.Fatalf("ParseConstraint(%q): %v", tc.constraint, err)
		}
		got, ok := MaxSatisfying(versions, c)
		if ok != tc.ok || (ok && got.String() != tc.want) {
			t.Errorf("MaxSatisfying(%q) = %q, %v; want %q, %v", tc.constraint, got.String(), ok, tc.want, tc.ok)
		}
	}
	// Prereleases never satisfy constraints.
	exact, _ := ParseConstraint("1.0.0")
	if exact.Matches(Version{Major: 1, Minor: 0, Patch: 0, Pre: "rc.1"}) {
		t.Error("prerelease satisfied exact constraint")
	}
	latest, _ := ParseConstraint("latest")
	if latest.Matches(Version{Major: 1, Minor: 0, Patch: 0, Pre: "rc.1"}) {
		t.Error("prerelease satisfied latest constraint")
	}
}

func TestParseReleaseTagAndTagCandidates(t *testing.T) {
	for _, tag := range []string{"v0.4.2", "0.4.2"} {
		v, err := ParseReleaseTag(tag)
		if err != nil {
			t.Fatalf("ParseReleaseTag(%q): %v", tag, err)
		}
		if v.String() != "0.4.2" {
			t.Errorf("ParseReleaseTag(%q) = %q", tag, v.String())
		}
	}
	for _, bad := range []string{"", "skill/v1.0.0", "nightly"} {
		if _, err := ParseReleaseTag(bad); err == nil {
			t.Errorf("ParseReleaseTag(%q) succeeded, want error", bad)
		}
	}
	got := TagCandidates(Version{Major: 0, Minor: 4, Patch: 2})
	want := []string{"v0.4.2", "0.4.2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("TagCandidates = %v, want %v", got, want)
	}
}
