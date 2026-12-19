package plugin

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"strings"
)

// ParseChecksums parses a GoReleaser-style checksums.txt file into a map of
// filename -> lowercase hex SHA-256.
func ParseChecksums(data []byte) (map[string]string, error) {
	sums := map[string]string{}
	lines := strings.Split(string(data), "\n")
	for lineNo, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil, fmt.Errorf("invalid checksums line %d: %q", lineNo+1, line)
		}
		sum := strings.ToLower(fields[0])
		if len(sum) != sha256.Size*2 {
			return nil, fmt.Errorf("invalid SHA-256 on checksums line %d", lineNo+1)
		}
		if _, err := hex.DecodeString(sum); err != nil {
			return nil, fmt.Errorf("invalid SHA-256 on checksums line %d: %w", lineNo+1, err)
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = strings.TrimPrefix(name, "./")
		if name == "" {
			continue
		}
		sums[name] = sum
	}
	if len(sums) == 0 {
		return nil, fmt.Errorf("checksums file contains no entries")
	}
	return sums, nil
}

// VerifyFileSHA256 checks that path hashes to expectedHex.
func VerifyFileSHA256(path, expectedHex string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	actual := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(actual, strings.TrimSpace(expectedHex)) {
		return fmt.Errorf("SHA-256 mismatch: expected %s, got %s", strings.ToLower(strings.TrimSpace(expectedHex)), actual)
	}
	return nil
}
