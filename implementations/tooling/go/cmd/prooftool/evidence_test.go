package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProofBuildSourceIdentities(t *testing.T) {
	t.Parallel()

	const modulePath = "github.com/OpenRAE/rae/implementations/go"
	const lockedVersion = "v0.0.0-20261214060204-8fb99e09c780"
	const revision = "8fb99e09c7808d9da8e2246e36f1be74acb3c03d"
	const otherVersion = "v0.0.0-20261107025834-0123456789ab"
	record := buildInputRecord{Revision: strings.Repeat("a", 40), Modules: []buildModule{
		{Path: modulePath, Version: lockedVersion},
		{Path: "example.com/fixture", Version: "v1.0.0"},
	}}
	for _, spec := range []struct {
		module listedModule
		want   [3]string
	}{
		{listedModule{Main: true}, [3]string{"OpenRAE/rae", record.Revision, "implementations/tooling/go"}},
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
		if !slices.ContainsFunc(pins, func(pin materialPin) bool {
			return pin.Path == name && pin.Repository == "OpenRAE/rae" &&
				pin.Revision == revision && digestPattern.MatchString(pin.SHA256)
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
	if err := verifyGitInputs(t.Context(), root, revision, []materialPin{pin}); err != nil {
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
	if err := verifyGitInputs(t.Context(), root, revision, []materialPin{pin}); err == nil {
		t.Fatal("post-build bytes were attributed to the committed revision")
	}
}

func TestProofProductIdentityMatchesSelectedModule(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join(proofTestCheckout, toolingModule, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	productPath := "github.com/" + proofRepository + "/" + productModule
	selected := ""
	for line := range strings.SplitSeq(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == productPath {
			selected = fields[1]
		}
	}
	if selected == "" || selected != productVersion {
		t.Fatalf("proof source version %q differs from selected module %q", productVersion, selected)
	}
	if len(productRevision) != 40 || !strings.HasSuffix(selected, "-"+productRevision[:12]) {
		t.Fatal("proof product revision differs from the selected pseudo-version")
	}
}
