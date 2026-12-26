package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

func TestProofBuildSourceIdentities(t *testing.T) {
	t.Parallel()

	const modulePath = "github.com/OpenRAE/rae/implementations/go"
	const lockedVersion = "v0.0.0-20261216210907-98e50ccc89f9"
	const revision = "98e50ccc89f9aa38a9c9d2dbbc26adaa8e1f8429"
	const otherVersion = "v0.0.0-20261107025834-0123456789ab"
	raw, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	module, err := modfile.Parse("go.mod", raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(module.Require, func(req *modfile.Require) bool {
		return req.Mod.Path == modulePath && req.Mod.Version == lockedVersion
	}) {
		t.Fatal("proof source identity fixture does not match the product dependency")
	}
	record := buildInputRecord{Revision: strings.Repeat("a", 40), Modules: []buildModule{
		{Path: modulePath, Version: lockedVersion},
		{Path: "example.com/fixture", Version: "v1.0.0"},
	}}
	for _, spec := range []struct {
		module listedModule
		want   [3]string
	}{
		{listedModule{Main: true, Path: "github.com/OpenRAE/rae/implementations/tooling/go"}, [3]string{"OpenRAE/sdl", record.Revision, "implementations/tooling/go"}},
		{listedModule{Main: true, Path: "foreign/module"}, [3]string{}},
		{listedModule{Path: modulePath, Version: lockedVersion}, [3]string{"OpenRAE/rae", revision, "implementations/go"}},
		{listedModule{Path: "example.com/fixture", Version: "v1.0.0"}, [3]string{"example.com/fixture", "v1.0.0", ""}},
		{listedModule{Path: modulePath, Version: otherVersion}, [3]string{}},
	} {
		repository, version, prefix := moduleSourceIdentity(spec.module, record)
		if got := [3]string{repository, version, prefix}; got != spec.want {
			t.Errorf("source identity for %+v = %q; want %q", spec.module, got, spec.want)
		}
	}
	record.Modules[0].Version = otherVersion
	if repository, _, _ := moduleSourceIdentity(listedModule{Path: modulePath, Version: otherVersion}, record); repository != "" {
		t.Fatal("the locked but unidentified product release was admitted")
	}
}

func TestProofMaterialIncludesBoundToolSources(t *testing.T) {
	t.Parallel()

	repo, err := os.OpenRoot(proofTestCheckout)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	manifest, err := proofJSON(repo, manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	revision := strings.Repeat("a", 40)
	pins, err := proofMaterial(repo, manifest, revision)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range legacyProofSources() {
		origin, digest, retired := governance.RetiredSource(name)
		if !slices.ContainsFunc(pins, func(pin materialPin) bool {
			return pin.Path == name && pin.Repository == "OpenRAE/sdl" && digestPattern.MatchString(pin.SHA256) &&
				(retired && pin.Revision == origin && pin.SHA256 == digest || !retired && pin.Revision == revision)
		}) {
			t.Errorf("missing bound tool source %q", name)
		}
	}
}

func TestProofHandoffRejectsAShortenedSourceList(t *testing.T) {
	t.Parallel()

	const complete = `{"version":1,"build_sources":[{"path":"one.go"},{"path":"two.go"}]}`
	const shortened = `{"version":1,"build_sources":[{"path":"one.go"}]}`
	file := filepath.Join(t.TempDir(), "inputs.json")
	if err := os.WriteFile(file, []byte(shortened), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := validateBuildHandoff(t.Context(), "", nil, nil, file, bytesDigest([]byte(complete)))
	if err == nil || !strings.Contains(err.Error(), "differs from the approved digest") {
		t.Fatalf("shortened build source inventory was not refused at ingress: %v", err)
	}
}

func TestProofInputsRejectBytesChangedAfterCommit(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	const source = "input.go"
	name := filepath.Join(root, source)
	git := func(args ...string) {
		t.Helper()
		if output, err := proofGit(t.Context(), root, 4096, args...); err != nil {
			t.Fatalf("git %v: %s: %v", args, output, err)
		}
	}
	git("init", "--quiet")
	if err := os.WriteFile(name, []byte("package original\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", source)
	git("-c", "user.name=Proof fixture", "-c", "user.email=proof@example.invalid", "commit", "--quiet", "-m", "Record proof input")
	revision, err := proofRevision(t.Context(), root)
	if err != nil {
		t.Fatal(err)
	}
	pin := materialPin{Repository: proofRepository, Revision: revision, Path: source, SHA256: bytesDigest([]byte("package original\n"))}
	if err := verifyGitInputs(t.Context(), root, []materialPin{pin}); err != nil {
		t.Fatal(err)
	}
	modified := []byte("package changed\n")
	if err := os.WriteFile(name, modified, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := proofRevision(t.Context(), root); err == nil {
		t.Fatal("dirty checkout was admitted")
	}
	git("update-index", "--assume-unchanged", source)
	pin.SHA256 = bytesDigest(modified)
	if err := verifyGitInputs(t.Context(), root, []materialPin{pin}); err == nil {
		t.Fatal("post-build bytes were attributed to the committed revision")
	}
}
