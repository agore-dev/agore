// Package version implements build metadata and the semver/constraint rules
// shared by the CLI, the config loader and the plugin manager.
package version

import (
	"fmt"
	"strconv"
	"strings"
)

// Build metadata. These variables are overridden with -ldflags at release time.
var (
	BuildVersion = "dev"
	Commit       = "none"
	Date         = "unknown"
)

// Version is a concrete stable or prerelease semantic version.
type Version struct {
	Major int
	Minor int
	Patch int
	Pre   string
}

// ParseVersion parses a version such as "0.4.2", "v0.4.2" or "1.0.0-rc.1".
// A single optional leading "v" is accepted and stripped.
func ParseVersion(input string) (Version, error) {
	s := strings.TrimSpace(input)
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return Version{}, fmt.Errorf("empty version")
	}
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	pre := ""
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
		if pre == "" {
			return Version{}, fmt.Errorf("invalid version %q", input)
		}
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("invalid version %q: expected <major>.<minor>.<patch>", input)
	}
	nums := make([]int, 3)
	for i, part := range parts {
		if part == "" {
			return Version{}, fmt.Errorf("invalid version %q", input)
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return Version{}, fmt.Errorf("invalid version %q: %q is not numeric", input, part)
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return Version{}, fmt.Errorf("invalid version %q", input)
		}
		nums[i] = n
	}
	return Version{Major: nums[0], Minor: nums[1], Patch: nums[2], Pre: pre}, nil
}

// String returns the canonical version without a leading "v".
func (v Version) String() string {
	base := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		return base + "-" + v.Pre
	}
	return base
}

// IsPrerelease reports whether the version carries a prerelease suffix.
func (v Version) IsPrerelease() bool { return v.Pre != "" }

// Compare orders two versions. It returns -1, 0 or 1.
func (v Version) Compare(other Version) int {
	if c := cmpInt(v.Major, other.Major); c != 0 {
		return c
	}
	if c := cmpInt(v.Minor, other.Minor); c != 0 {
		return c
	}
	if c := cmpInt(v.Patch, other.Patch); c != 0 {
		return c
	}
	if v.Pre == other.Pre {
		return 0
	}
	if v.Pre == "" {
		return 1
	}
	if other.Pre == "" {
		return -1
	}
	return strings.Compare(v.Pre, other.Pre)
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

// ConstraintKind describes how a requested version matches releases.
type ConstraintKind int

const (
	// ConstraintLatest matches the highest stable release.
	ConstraintLatest ConstraintKind = iota
	// ConstraintMajor matches any stable release with the same major version.
	ConstraintMajor
	// ConstraintMinor matches any stable release with the same major.minor.
	ConstraintMinor
	// ConstraintExact matches one exact major.minor.patch release.
	ConstraintExact
)

// Constraint is a progressive version constraint: latest, "1", "0.4" or "0.4.2".
type Constraint struct {
	Kind  ConstraintKind
	Major int
	Minor int
	Patch int
}

// ParseConstraint parses "", "latest", "1", "0.4", "0.4.2" and tolerates a
// leading "v" (for example "v0.4.2").
func ParseConstraint(input string) (Constraint, error) {
	s := strings.TrimSpace(input)
	if s == "" || strings.EqualFold(s, "latest") {
		return Constraint{Kind: ConstraintLatest}, nil
	}
	s = strings.TrimPrefix(s, "v")
	if s == "" {
		return Constraint{}, fmt.Errorf("invalid version constraint %q", input)
	}
	if strings.ContainsAny(s, "-+_ ") {
		return Constraint{}, fmt.Errorf("invalid version constraint %q: expected latest, <major>, <major>.<minor> or <major>.<minor>.<patch>", input)
	}
	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return Constraint{}, fmt.Errorf("invalid version constraint %q: expected latest, <major>, <major>.<minor> or <major>.<minor>.<patch>", input)
	}
	nums := make([]int, len(parts))
	for i, part := range parts {
		if part == "" {
			return Constraint{}, fmt.Errorf("invalid version constraint %q", input)
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return Constraint{}, fmt.Errorf("invalid version constraint %q: %q is not numeric", input, part)
			}
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return Constraint{}, fmt.Errorf("invalid version constraint %q", input)
		}
		nums[i] = n
	}
	switch len(nums) {
	case 1:
		return Constraint{Kind: ConstraintMajor, Major: nums[0]}, nil
	case 2:
		return Constraint{Kind: ConstraintMinor, Major: nums[0], Minor: nums[1]}, nil
	default:
		return Constraint{Kind: ConstraintExact, Major: nums[0], Minor: nums[1], Patch: nums[2]}, nil
	}
}

// String returns the canonical constraint without a leading "v". The latest
// constraint is rendered as "latest" for display.
func (c Constraint) String() string {
	switch c.Kind {
	case ConstraintMajor:
		return strconv.Itoa(c.Major)
	case ConstraintMinor:
		return fmt.Sprintf("%d.%d", c.Major, c.Minor)
	case ConstraintExact:
		return fmt.Sprintf("%d.%d.%d", c.Major, c.Minor, c.Patch)
	default:
		return "latest"
	}
}

// Suffix returns the constraint as it appears after "@" in a plugin spec.
// Latest has no suffix because a bare plugin name already means latest.
func (c Constraint) Suffix() string {
	if c.Kind == ConstraintLatest {
		return ""
	}
	return c.String()
}

// ExactVersion returns the concrete version when c is exact.
func (c Constraint) ExactVersion() (Version, bool) {
	if c.Kind != ConstraintExact {
		return Version{}, false
	}
	return Version{Major: c.Major, Minor: c.Minor, Patch: c.Patch}, true
}

// Matches reports whether a concrete stable release satisfies the constraint.
// Prerelease versions never satisfy latest/major/minor/exact constraints.
func (c Constraint) Matches(v Version) bool {
	if v.IsPrerelease() {
		return false
	}
	switch c.Kind {
	case ConstraintMajor:
		return v.Major == c.Major
	case ConstraintMinor:
		return v.Major == c.Major && v.Minor == c.Minor
	case ConstraintExact:
		return v.Major == c.Major && v.Minor == c.Minor && v.Patch == c.Patch
	default:
		return true
	}
}

// MaxSatisfying returns the highest version satisfying c.
func MaxSatisfying(versions []Version, c Constraint) (Version, bool) {
	var best Version
	found := false
	for _, v := range versions {
		if !c.Matches(v) {
			continue
		}
		if !found || v.Compare(best) > 0 {
			best = v
			found = true
		}
	}
	return best, found
}

// ParseReleaseTag extracts a semantic version from a git release tag. Both
// "v1.2.3" and "1.2.3" are accepted; tags containing "/" (for example
// "skill/v1.2.3") are rejected because they belong to another namespace.
func ParseReleaseTag(tag string) (Version, error) {
	s := strings.TrimSpace(tag)
	if s == "" || strings.Contains(s, "/") {
		return Version{}, fmt.Errorf("unsupported release tag %q", tag)
	}
	return ParseVersion(s)
}

// TagCandidates returns the git tag names to try for a concrete version,
// preferring the "v" prefix and falling back to the bare version.
func TagCandidates(v Version) []string {
	s := v.String()
	return []string{"v" + s, s}
}
