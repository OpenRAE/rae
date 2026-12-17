package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/contract/concept"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func TestBundleProfileAdmissionAndInventory(t *testing.T) {
	root, err := os.OpenRoot("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	files, err := generateBundle(context.Background(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := decodeObject(files["manifest.json"], 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	if manifest["profile_digest"] != "sha256:b011de29f5592f9f17f0e489dd9d34f569513e72170148138d16356cc1adbe7e" || manifest["catalog_digest"] != "sha256:0968aee4778afb3cd904eb4942e20b549d173321653c4bc356c13af5841bd7c5" {
		t.Fatalf("reference authority identity differs: %v %v", manifest["profile_digest"], manifest["catalog_digest"])
	}
	for _, name := range []string{"abstract.aut", "concrete.aut", "abstract.json", "concrete.json", "manifest.json", "hidden-denial.aut", "weak-choice.left.aut"} {
		if len(files[name]) == 0 {
			t.Fatal("missing artifact", name)
		}
	}
	if err = boundedBundle(files, 2<<20, 8<<20); err != nil {
		t.Fatal(err)
	}
	bad := map[string][]byte{"x": bytes.Repeat([]byte("x"), 2<<20+1)}
	if boundedBundle(bad, 2<<20, 8<<20) == nil {
		t.Fatal("accepted byte overflow")
	}
	fixture := t.TempDir()
	profile := profilePath(false)
	raw, err := root.ReadFile(profile)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(fixture, filepath.Dir(profile)), 0700); err != nil {
		t.Fatal(err)
	}
	// #nosec G703 -- profile is the fixed published fixture path beneath a private temporary directory.
	if err = os.WriteFile(filepath.Join(fixture, profile), bytes.Replace(raw, []byte(`"rev2"`), []byte(`null`), 1), 0600); err != nil {
		t.Fatal(err)
	}
	repo, err := os.OpenRoot(fixture)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	if _, err = readProfile(repo, false); err == nil {
		t.Fatal("accepted invalid profile")
	}
}

func TestCatalogModelMatchesPython(t *testing.T) {
	schemas, err := validation.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../../../contracts/concept-authority/history/behavioral-relations-v1-rev8.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := catalogModel(schemas, raw)
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile("testdata/catalog-rev8.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := decodeObject(fixture, 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Fatal(diff)
	}
}

func TestPackagedCatalogMatchesCheckout(t *testing.T) {
	schemas, err := validation.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	a, err := concept.Load(schemas)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../../../contracts/concept-authority/history/behavioral-relations-v1-rev8.json")
	if err != nil {
		t.Fatal(err)
	}
	want, err := decodeObject(raw, 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range a.Documents() {
		if d.Path != "concept-authority/history/behavioral-relations-v1-rev8.json" {
			continue
		}
		found = true
		got, err := decodeObject(d.JSON, 2<<20)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Fatal(diff)
		}
	}
	if !found {
		t.Fatal("catalog missing")
	}
}
