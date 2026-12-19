package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestDiscoverUpward(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, DefaultFileName)
	if err := os.WriteFile(cfgPath, []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := Discover(nested)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if got != cfgPath {
		t.Errorf("Discover = %q, want %q", got, cfgPath)
	}
}

func TestDiscoverNotFound(t *testing.T) {
	root := t.TempDir()
	if _, err := Discover(root); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Discover = %v, want ErrNotFound", err)
	}
}

func TestLoadIgnoresUnknownTopLevelKeys(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, DefaultFileName)
	content := `version: 1
project:
  name: demo
  repository: github.com/acme/demo
workspace:
  base: main
plugins:
  - skill@0.4
  - eval
skill:
  paths:
    - .
eval:
  suite: smoke
future:
  stack: true
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Version != 1 || cfg.Project.Name != "demo" || cfg.Workspace.Base != "main" {
		t.Errorf("unexpected config: %+v", cfg)
	}
	want := []string{"skill@0.4", "eval"}
	if !reflect.DeepEqual(cfg.Plugins, want) {
		t.Errorf("plugins = %v, want %v", cfg.Plugins, want)
	}
}

func TestLoadRejectsUnsupportedVersion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, DefaultFileName)
	if err := os.WriteFile(path, []byte("version: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("Load succeeded for version 2, want error")
	}
}

func TestSavePluginsPreservesUnknownSectionsAndComments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, DefaultFileName)
	original := `# Unified config shared by the Agore tools.
version: 1
project:
  name: demo
  repository: github.com/acme/demo
workspace:
  base: main
# Keep this comment about skills.
skill:
  paths:
    - .
    - skills/*
  lint:
    strict: true
# Evaluation settings owned by agore-eval.
eval:
  suite: smoke
  thresholds:
    score: 0.9
plugins:
  - skill@0.3
`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SavePlugins(path, []string{"skill@0.4", "eval@0.2"}); err != nil {
		t.Fatalf("SavePlugins: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, needle := range []string{
		"# Unified config shared by the Agore tools.",
		"# Keep this comment about skills.",
		"# Evaluation settings owned by agore-eval.",
		"skill:",
		"paths:",
		"strict: true",
		"eval:",
		"suite: smoke",
		"score: 0.9",
		"project:",
		"workspace:",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("saved config lost %q:\n%s", needle, text)
		}
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	want := []string{"skill@0.4", "eval@0.2"}
	if !reflect.DeepEqual(cfg.Plugins, want) {
		t.Errorf("plugins = %v, want %v", cfg.Plugins, want)
	}
	// The skill and eval sections must still parse as YAML with their values.
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		t.Fatalf("saved file is not valid YAML: %v", err)
	}
	skill, ok := raw["skill"].(map[string]any)
	if !ok || skill["paths"] == nil {
		t.Errorf("skill section was not preserved: %#v", raw["skill"])
	}
	eval, ok := raw["eval"].(map[string]any)
	if !ok || eval["suite"] != "smoke" {
		t.Errorf("eval section was not preserved: %#v", raw["eval"])
	}
	if _, ok := raw["future"]; ok {
		t.Errorf("unexpected future key")
	}
}

func TestSavePluginsCreatesNewFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", DefaultFileName)
	if err := SavePlugins(path, []string{"skill"}); err != nil {
		t.Fatalf("SavePlugins: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Version != 1 || !reflect.DeepEqual(cfg.Plugins, []string{"skill"}) {
		t.Errorf("unexpected created config: %+v", cfg)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "version: 1") {
		t.Errorf("created config missing version: 1:\n%s", data)
	}
}

func TestSavePluginsEmptyList(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, DefaultFileName)
	if err := SavePlugins(path, []string{"skill"}); err != nil {
		t.Fatal(err)
	}
	if err := SavePlugins(path, nil); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Plugins) != 0 {
		t.Errorf("plugins = %v, want empty", cfg.Plugins)
	}
}
