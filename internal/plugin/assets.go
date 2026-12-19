package plugin

import (
	"fmt"
	"strings"
)

var osAliases = map[string][]string{
	"linux":   {"linux"},
	"darwin":  {"darwin", "macos", "osx"},
	"windows": {"windows"},
}

var archAliases = map[string][]string{
	"amd64": {"amd64", "x86_64", "x64"},
	"arm64": {"arm64", "aarch64"},
	"386":   {"386", "i386", "i686"},
	"arm":   {"armv7", "armhf"},
}

// ArchiveKind returns "tar.gz", "zip" or "" for a release asset name.
func ArchiveKind(name string) string {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".tar.gz"), strings.HasSuffix(lower, ".tgz"):
		return "tar.gz"
	case strings.HasSuffix(lower, ".zip"):
		return "zip"
	default:
		return ""
	}
}

func matchesAlias(lowerName string, aliases []string) bool {
	for _, alias := range aliases {
		start := 0
		for {
			idx := strings.Index(lowerName[start:], alias)
			if idx < 0 {
				break
			}
			abs := start + idx
			beforeOK := abs == 0 || !isASCIIAlnum(lowerName[abs-1])
			after := abs + len(alias)
			afterOK := after == len(lowerName) || !isASCIIAlnum(lowerName[after])
			if beforeOK && afterOK {
				return true
			}
			start = abs + 1
		}
	}
	return false
}

func isASCIIAlnum(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// MatchReleaseAsset finds the archive asset for goos/goarch. It matches OS
// aliases (linux/Linux, darwin/Darwin/macOS, windows/Windows) and architecture
// aliases (amd64/x86_64, arm64/aarch64), preferring .tar.gz on Unix and .zip on
// Windows.
func MatchReleaseAsset(assets []Asset, goos, goarch string) (Asset, error) {
	osList, ok := osAliases[goos]
	if !ok {
		return Asset{}, fmt.Errorf("unsupported OS %q for release assets", goos)
	}
	archList, ok := archAliases[goarch]
	if !ok {
		return Asset{}, fmt.Errorf("unsupported architecture %q for release assets", goarch)
	}
	bestScore := -1
	var best Asset
	for _, asset := range assets {
		kind := ArchiveKind(asset.Name)
		if kind == "" {
			continue
		}
		lower := strings.ToLower(asset.Name)
		if !matchesAlias(lower, osList) || !matchesAlias(lower, archList) {
			continue
		}
		score := 0
		if goos == "windows" {
			if kind == "zip" {
				score += 2
			}
		} else if kind == "tar.gz" {
			score += 2
		}
		if score > bestScore {
			bestScore = score
			best = asset
		}
	}
	if bestScore < 0 {
		names := make([]string, 0, len(assets))
		for _, asset := range assets {
			names = append(names, asset.Name)
		}
		return Asset{}, fmt.Errorf("no matching release asset for %s/%s (available: %s)", goos, goarch, strings.Join(names, ", "))
	}
	return best, nil
}

// FindChecksumsAsset locates the mandatory checksums.txt asset.
func FindChecksumsAsset(assets []Asset) (Asset, error) {
	for _, asset := range assets {
		if strings.EqualFold(asset.Name, "checksums.txt") {
			return asset, nil
		}
	}
	return Asset{}, fmt.Errorf("release has no checksums.txt asset; refusing to install without checksum verification")
}
