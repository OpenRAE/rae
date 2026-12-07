package module

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

func TestModuleVerificationRefusesIncoherentArtifactBytes(t *testing.T) {
	fixture := readModuleReference(t)
	registry := referenceRegistry(t, fixture)
	original := fixture.Artifact.artifact()
	for _, test := range []struct {
		name   string
		change func(Artifact) Artifact
	}{
		{"missing config", func(a Artifact) Artifact { a.Config = nil; return a }},
		{"changed config", func(a Artifact) Artifact { a.Config = append(bytes.Clone(a.Config), ' '); return a }},
		{"changed layer", func(a Artifact) Artifact { a.Bundle = append(bytes.Clone(a.Bundle), 0); return a }},
		{"missing manifest", func(a Artifact) Artifact { a.Manifest = nil; return a }},
		{"invalid config reference", func(a Artifact) Artifact {
			a.Manifest = bytes.Replace(a.Manifest, []byte(digest.SHA256(a.Config)), []byte("not-a-digest"), 1)
			return a
		}},
		{"wrong layer type", func(a Artifact) Artifact {
			a.Manifest = bytes.Replace(a.Manifest, []byte(bundleMediaType), []byte("application/octet-stream"), 1)
			return a
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if bundle, err := registry.Verify(t.Context(), "registry.example", test.change(original)); err == nil || bundle != nil {
				t.Fatalf("incoherent artifact yielded a bundle or no error: %v", err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if bundle, err := registry.Verify(ctx, "registry.example", original); err == nil || bundle != nil {
		t.Fatalf("canceled verification yielded a bundle or no error: %v", err)
	}
	if bundle, err := registry.Verify(t.Context(), "registry.example", original); err != nil || bundle == nil {
		t.Fatalf("verified input was refused after other failures: %v", err)
	}
}

func TestModuleDescriptorRejectsAmbiguousNames(t *testing.T) {
	fixture := readModuleReference(t)
	registry := referenceRegistry(t, fixture)
	for _, test := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"duplicate parameters", func(d map[string]any) { d["parameters"] = []string{"example", "example"} }},
		{"duplicate exports", func(d map[string]any) { d["exports"] = map[string][]string{"nodes": {"host", "host"}} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			artifact := rebindConfig(t, fixture.Artifact.artifact(), func(c map[string]any) { test.change(object(c["module"])) })
			if config, err := registry.decodeModuleConfig(artifact.Config); err == nil || config.root != "" {
				t.Fatalf("ambiguous descriptor minted a configuration: %v", err)
			}
		})
	}
	var configuration map[string]any
	if err := json.Unmarshal(fixture.Artifact.Config, &configuration); err != nil {
		t.Fatal(err)
	}
	configuration["signatures"] = []any{nil}
	raw, err := json.Marshal(configuration["signatures"])
	if err != nil {
		t.Fatal(err)
	}
	if signatures, err := decodeSignatureCandidates(raw); err == nil || signatures != nil {
		t.Fatal("null signature acquired candidate authority")
	}
}
