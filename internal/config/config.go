// Package config discovers, loads and updates the unified agore.yaml file.
//
// agore.yaml is shared by the whole Agore ecosystem: agore-skill owns "skill:",
// agore-eval owns "eval:" and future tools may add more sections. The CLI only
// owns version, project, workspace and plugins, ignores unknown top-level keys
// when loading, and preserves them (including comments) when updating plugins.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// DefaultFileName is the canonical configuration file name.
const DefaultFileName = "agore.yaml"

// ErrNotFound is returned when discovery cannot find an agore.yaml.
var ErrNotFound = errors.New("agore.yaml not found")

// Config is the subset of agore.yaml owned by the unified agore CLI.
type Config struct {
	Version   int             `yaml:"version"`
	Project   ProjectConfig   `yaml:"project"`
	Workspace WorkspaceConfig `yaml:"workspace"`
	Plugins   []string        `yaml:"plugins"`
}

// ProjectConfig describes the project metadata section.
type ProjectConfig struct {
	Name       string `yaml:"name"`
	Repository string `yaml:"repository"`
}

// WorkspaceConfig describes the workspace section.
type WorkspaceConfig struct {
	Base string `yaml:"base"`
}

// Default returns a minimal valid configuration.
func Default() Config {
	return Config{
		Version:   1,
		Workspace: WorkspaceConfig{Base: "main"},
	}
}

// Exists reports whether path exists and is a regular file.
func Exists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// Discover walks upward from start looking for agore.yaml. It returns the
// absolute path of the nearest file, or ErrNotFound.
func Discover(start string) (string, error) {
	if start == "" {
		var err error
		start, err = os.Getwd()
		if err != nil {
			return "", fmt.Errorf("resolve working directory: %w", err)
		}
	}
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", start, err)
	}
	if info, err := os.Stat(dir); err == nil && !info.IsDir() {
		dir = filepath.Dir(dir)
	}
	for {
		candidate := filepath.Join(dir, DefaultFileName)
		if Exists(candidate) {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ErrNotFound
		}
		dir = parent
	}
}

// Load reads and validates an agore.yaml file. Unknown top-level keys are
// ignored.
func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}
	if cfg.Version == 0 {
		cfg.Version = 1
	}
	if err := Validate(cfg); err != nil {
		return Config{}, fmt.Errorf("invalid config %s: %w", path, err)
	}
	if cfg.Plugins == nil {
		cfg.Plugins = []string{}
	}
	return cfg, nil
}

// Validate checks the CLI-owned configuration fields.
func Validate(cfg Config) error {
	if cfg.Version != 1 {
		return fmt.Errorf("unsupported config version %d (expected 1)", cfg.Version)
	}
	return nil
}

// SavePlugins updates only the top-level "plugins:" list in path, preserving
// every other section, key, comment and formatting style. If the file does not
// exist it is created with version: 1 and the plugins list.
func SavePlugins(path string, specs []string) error {
	if specs == nil {
		specs = []string{}
	}
	var doc yaml.Node
	data, err := os.ReadFile(path)
	mode := fs.FileMode(0o644)
	switch {
	case err == nil:
		if info, statErr := os.Stat(path); statErr == nil {
			mode = info.Mode().Perm()
		}
		if len(bytes.TrimSpace(data)) > 0 {
			if err := yaml.Unmarshal(data, &doc); err != nil {
				return fmt.Errorf("parse config %s: %w", path, err)
			}
		}
	case errors.Is(err, fs.ErrNotExist):
		// handled below by creating a fresh document
	default:
		return fmt.Errorf("read config %s: %w", path, err)
	}

	root := documentMapping(&doc)

	// Find or create the top-level plugins key.
	var pluginsKey, pluginsValue *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		k := root.Content[i]
		if k.Kind == yaml.ScalarNode && k.Value == "plugins" {
			pluginsKey = k
			pluginsValue = root.Content[i+1]
			break
		}
	}

	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	if len(specs) == 0 {
		seq.Style = yaml.FlowStyle
	}
	for _, spec := range specs {
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: spec})
	}
	if pluginsValue != nil {
		seq.HeadComment = pluginsValue.HeadComment
		seq.LineComment = pluginsValue.LineComment
		seq.FootComment = pluginsValue.FootComment
	}
	if pluginsKey != nil {
		// Replace the value node in place, keeping the key, its position and comments.
		for i := 0; i+1 < len(root.Content); i += 2 {
			if root.Content[i] == pluginsKey {
				root.Content[i+1] = seq
				break
			}
		}
	} else {
		key := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "plugins"}
		root.Content = append(root.Content, key, seq)
	}

	var buffer bytes.Buffer
	encoder := yaml.NewEncoder(&buffer)
	encoder.SetIndent(2)
	if err := encoder.Encode(&doc); err != nil {
		return fmt.Errorf("marshal config %s: %w", path, err)
	}
	if err := encoder.Close(); err != nil {
		return fmt.Errorf("marshal config %s: %w", path, err)
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".agore.yaml-*")
	if err != nil {
		return fmt.Errorf("write config %s: %w", path, err)
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(buffer.Bytes()); err != nil {
		cleanup()
		return fmt.Errorf("write config %s: %w", path, err)
	}
	if err := tmp.Chmod(mode); err != nil {
		cleanup()
		return fmt.Errorf("write config %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("write config %s: %w", path, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("write config %s: %w", path, err)
	}
	return nil
}

func documentMapping(doc *yaml.Node) *yaml.Node {
	if doc.Kind == 0 {
		root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		doc.Kind = yaml.DocumentNode
		doc.Content = []*yaml.Node{root}
		root.Content = append(root.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "version"},
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "1"},
		)
		return root
	}
	if doc.Kind == yaml.DocumentNode {
		if len(doc.Content) == 0 {
			root := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			doc.Content = []*yaml.Node{root}
			return root
		}
		root := doc.Content[0]
		if root.Kind != yaml.MappingNode {
			// Replace a scalar/null document with a mapping while keeping the file valid.
			replacement := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			doc.Content[0] = replacement
			return replacement
		}
		return root
	}
	if doc.Kind == yaml.MappingNode {
		root := doc
		doc.Kind = yaml.DocumentNode
		doc.Content = []*yaml.Node{root}
		return root
	}
	replacement := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	doc.Kind = yaml.DocumentNode
	doc.Content = []*yaml.Node{replacement}
	return replacement
}
