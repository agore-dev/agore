// Package plugin implements plugin specification parsing, the managed plugin
// store, GitHub release resolution, secure installation and command dispatch.
package plugin

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/agore-dev/agore/internal/version"
)

// RegistryEntry describes a known plugin: its command name, GitHub repository
// and the binary name shipped in release archives.
type RegistryEntry struct {
	Name   string
	Owner  string
	Repo   string
	Binary string
}

// Official is the short-name allowlist for first-party Agore plugins.
var Official = map[string]RegistryEntry{
	"skill": {Name: "skill", Owner: "agore-dev", Repo: "agore-skill", Binary: "agore-skill"},
	"eval":  {Name: "eval", Owner: "agore-dev", Repo: "agore-eval", Binary: "agore-eval"},
}

// OfficialNames returns the sorted short names of official plugins.
func OfficialNames() []string {
	names := make([]string, 0, len(Official))
	for name := range Official {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Spec is a parsed plugin specification such as "skill", "skill@0.4",
// "skill@0.4.2", "eval", "skill@v0.4.2" or "owner/agore-foo@1".
type Spec struct {
	Name       string
	Owner      string
	Repo       string
	Binary     string
	Constraint version.Constraint
	Official   bool
}

var (
	namePattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	ownerPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	repoPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// ParseSpec parses a plugin specification.
func ParseSpec(raw string) (Spec, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return Spec{}, fmt.Errorf("empty plugin specification")
	}
	base := s
	constraintStr := ""
	if idx := strings.LastIndex(s, "@"); idx >= 0 {
		base = s[:idx]
		constraintStr = s[idx+1:]
		if base == "" || strings.TrimSpace(constraintStr) == "" {
			return Spec{}, fmt.Errorf("invalid plugin specification %q", raw)
		}
	}
	if strings.Contains(base, "@") {
		return Spec{}, fmt.Errorf("invalid plugin specification %q", raw)
	}
	constraint, err := version.ParseConstraint(constraintStr)
	if err != nil {
		return Spec{}, fmt.Errorf("invalid plugin specification %q: %w", raw, err)
	}

	if strings.Contains(base, "/") {
		parts := strings.Split(base, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return Spec{}, fmt.Errorf("invalid plugin specification %q: expected <owner>/<repo>[@version]", raw)
		}
		owner, repo := parts[0], parts[1]
		if !ownerPattern.MatchString(owner) || !repoPattern.MatchString(repo) {
			return Spec{}, fmt.Errorf("invalid plugin specification %q", raw)
		}
		for _, alias := range Official {
			if strings.EqualFold(owner, alias.Owner) && strings.EqualFold(repo, alias.Repo) {
				return Spec{
					Name:       alias.Name,
					Owner:      alias.Owner,
					Repo:       alias.Repo,
					Binary:     alias.Binary,
					Constraint: constraint,
					Official:   true,
				}, nil
			}
		}
		lowerRepo := strings.ToLower(repo)
		name := strings.TrimPrefix(lowerRepo, "agore-")
		if !namePattern.MatchString(name) {
			return Spec{}, fmt.Errorf("invalid plugin specification %q: repo name must expose a valid plugin name", raw)
		}
		return Spec{
			Name:       name,
			Owner:      owner,
			Repo:       repo,
			Binary:     repo,
			Constraint: constraint,
		}, nil
	}

	entry, ok := Official[strings.ToLower(base)]
	if !ok {
		return Spec{}, fmt.Errorf("unknown plugin %q (official plugins: %s; use <owner>/<repo>[@version] for third-party plugins)", base, strings.Join(OfficialNames(), ", "))
	}
	return Spec{
		Name:       entry.Name,
		Owner:      entry.Owner,
		Repo:       entry.Repo,
		Binary:     entry.Binary,
		Constraint: constraint,
		Official:   true,
	}, nil
}

// String returns the canonical specification without a leading "v" in the
// version. A latest constraint is written as a bare name.
func (s Spec) String() string {
	base := s.Name
	if !s.Official {
		base = s.Owner + "/" + s.Repo
	}
	if suffix := s.Constraint.Suffix(); suffix != "" {
		return base + "@" + suffix
	}
	return base
}

// WithExactVersion returns a copy of the spec pinned to an exact concrete
// version (canonical, without "v").
func (s Spec) WithExactVersion(v version.Version) Spec {
	s.Constraint = version.Constraint{
		Kind:  version.ConstraintExact,
		Major: v.Major,
		Minor: v.Minor,
		Patch: v.Patch,
	}
	return s
}

// ValidatePluginName reports whether name is a valid plugin command name.
func ValidatePluginName(name string) error {
	if !namePattern.MatchString(name) {
		return fmt.Errorf("invalid plugin name %q", name)
	}
	return nil
}
