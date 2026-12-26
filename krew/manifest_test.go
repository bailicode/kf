package krew_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type krewManifest struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Spec struct {
		Version          string `yaml:"version"`
		Homepage         string `yaml:"homepage"`
		ShortDescription string `yaml:"shortDescription"`
		Description      string `yaml:"description"`
		Platforms        []struct {
			Selector struct {
				MatchLabels map[string]string `yaml:"matchLabels"`
			} `yaml:"selector"`
			URI    string `yaml:"uri"`
			SHA256 string `yaml:"sha256"`
			Bin    string `yaml:"bin"`
			Files  []struct {
				From string `yaml:"from"`
				To   string `yaml:"to"`
			} `yaml:"files"`
		} `yaml:"platforms"`
	} `yaml:"spec"`
}

func TestKrewManifestStructure(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile("kf.yaml")
	if err != nil {
		t.Fatalf("read krew/kf.yaml: %v", err)
	}
	var m krewManifest
	if err := yaml.Unmarshal(raw, &m); err != nil {
		t.Fatalf("parse krew/kf.yaml: %v", err)
	}

	if m.APIVersion != "krew.googlecontainertools.github.com/v1alpha2" {
		t.Fatalf("unexpected apiVersion: %q", m.APIVersion)
	}
	if m.Kind != "Plugin" {
		t.Fatalf("unexpected kind: %q", m.Kind)
	}
	if m.Metadata.Name != "kf" {
		t.Fatalf("unexpected metadata.name: %q", m.Metadata.Name)
	}
	if strings.TrimSpace(m.Spec.ShortDescription) == "" || strings.TrimSpace(m.Spec.Description) == "" {
		t.Fatalf("shortDescription and description must be non-empty")
	}

	wantPlatforms := map[string]bool{
		"linux/amd64":   false,
		"linux/arm64":   false,
		"darwin/amd64":  false,
		"darwin/arm64":  false,
		"windows/amd64": false,
	}

	for i, p := range m.Spec.Platforms {
		osName := p.Selector.MatchLabels["os"]
		arch := p.Selector.MatchLabels["arch"]
		key := osName + "/" + arch
		if osName == "" || arch == "" {
			t.Fatalf("platform[%d] missing os/arch selector", i)
		}
		if p.URI == "" || p.Bin == "" || p.SHA256 == "" || len(p.Files) == 0 {
			t.Fatalf("platform[%d] (%s) missing required uri/bin/sha256/files", i, key)
		}
		if p.Files[0].From == "" || p.Files[0].To == "" {
			t.Fatalf("platform[%d] (%s) has empty file mapping", i, key)
		}
		if !strings.Contains(p.URI, osName+"_"+arch) {
			t.Fatalf("platform[%d] URI %q does not match os/arch %s", i, p.URI, key)
		}
		if _, tracked := wantPlatforms[key]; tracked {
			wantPlatforms[key] = true
		}
	}

	for key, found := range wantPlatforms {
		if !found {
			t.Fatalf("missing required platform entry: %s", key)
		}
	}
}

func TestReleaseAndCIYAMLValid(t *testing.T) {
	t.Parallel()

	files := []string{
		filepath.Join("..", ".goreleaser.yaml"),
		filepath.Join("..", ".github", "workflows", "ci.yml"),
		filepath.Join("..", ".github", "workflows", "release.yml"),
	}
	for _, f := range files {
		t.Run(f, func(t *testing.T) {
			t.Parallel()
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatalf("read %s: %v", f, err)
			}
			var doc map[string]any
			if err := yaml.Unmarshal(raw, &doc); err != nil {
				t.Fatalf("invalid YAML in %s: %v", f, err)
			}
			if len(doc) == 0 {
				t.Fatalf("YAML file %s parsed as empty document", f)
			}
		})
	}
}
