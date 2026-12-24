package release

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pathContext is cancelled when its path exists. It interrupts work at a known point.
type pathContext string

func (pathContext) Deadline() (deadline time.Time, ok bool) { return time.Time{}, false }
func (pathContext) Done() <-chan struct{}                   { return nil }
func (pathContext) Value(any) any                           { return nil }

func (c pathContext) Err() error {
	if _, err := os.Lstat(string(c)); err == nil {
		return context.Canceled
	}
	return nil
}

func TestSDLStageInterruptionPermitsRetry(t *testing.T) {
	f := newSDLFixture(t)
	parent := t.TempDir()
	out := filepath.Join(parent, "stage")
	writeFixture(t, filepath.Join(parent, "foreign"), []byte("keep"))
	// The archive exists, so the output directory is reserved and partly written.
	ctx := pathContext(filepath.Join(out, "sdl-source.tar.gz"))
	if code, message := f.stage(ctx, t, out); code == 0 {
		t.Fatalf("an interrupted stage was admitted: %s", message)
	}
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		t.Fatalf("an interrupted stage left output: %v", err)
	}
	if code, message := f.stage(t.Context(), t, out); code != 0 {
		t.Fatalf("the retry failed: %s", message)
	}
	if code, _ := f.stage(t.Context(), t, out); code == 0 {
		t.Fatal("an existing stage was replaced")
	}
	if data, err := fs.ReadFile(os.DirFS(parent), "foreign"); err != nil || string(data) != "keep" {
		t.Fatalf("foreign bytes = %q, %v", data, err)
	}
}

func TestSDLStageRefusesFlagInjection(t *testing.T) {
	for _, revision := range []string{"--output=foreign", "HEAD", "HEAD --exec=foreign", ""} {
		f := newSDLFixture(t)
		f.sha = revision
		out := filepath.Join(t.TempDir(), "stage")
		if code, _ := f.stage(t.Context(), t, out); code == 0 {
			t.Fatalf("source revision %q was admitted", revision)
		}
		if _, err := os.Lstat(out); !os.IsNotExist(err) {
			t.Fatalf("refusal left output: %v", err)
		}
	}
}

// sdlReleaseFixture prepares an SDL candidate without a release tag.
func sdlReleaseFixture(t *testing.T) (*sdlFixture, *releaseFixture, options) {
	t.Helper()
	checkout, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	goRoot, err := exec.CommandContext(t.Context(), "go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(strings.TrimSpace(string(goRoot)), "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	f, released := newSDLFixture(t), nativeFixture(t)
	copySDLReleasePolicies(t, checkout, f.root)
	version, err := fs.ReadFile(os.DirFS(checkout), "implementations/go/internal/base/release/release.go")
	if err != nil {
		t.Fatal(err)
	}
	addSDLReleasePackages(t, f.root)
	removeSDLRuntimeFiles(f)
	f.files["implementations/go/internal/base/release/release.go"] = version
	f.files["implementations/go/cmd/raes-mcp/main.go"] = []byte(releaseServer)
	f.sha = sdlGitTree(t, f.root, f.files)
	fixtureJSON(t, filepath.Join(f.root, sdlSelectionPath), f.selection)
	released.identity.Repository = "OpenRAE/sdl"
	released.identity.WorkflowRef = "OpenRAE/sdl/.github/workflows/go-release.yml@refs/heads/go-cutover"
	released.identity.SourceSHA = f.sha
	for key, value := range map[string]string{"GITHUB_REPOSITORY": released.identity.Repository, "GITHUB_WORKFLOW_REF": released.identity.WorkflowRef, "GITHUB_WORKFLOW_SHA": released.identity.WorkflowSHA, "GITHUB_RUN_ID": released.identity.RunID, "GITHUB_RUN_ATTEMPT": released.identity.RunAttempt} {
		t.Setenv(key, value)
	}
	root, err := openDirectory(f.root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if released.profile, err = loadProfile(root); err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	return f, released, options{command: "build-sdl", repo: f.root, candidate: f.root, sourceSHA: f.sha, tag: released.identity.Tag, dist: filepath.Join(workspace, "dist"), evidence: filepath.Join(workspace, "evidence")}
}

func TestSDLReleaseBuildsAndVerifiesWithoutTheRuntime(t *testing.T) {
	_, released, opts := sdlReleaseFixture(t)
	if _, err := operate(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	opts.command = "verify-sdl"
	built, err := checkBuiltFixture(t, opts, released, opts.repo)
	if err != nil {
		t.Fatalf("an exact SDL release was refused: %v", err)
	}
	dist, err := openDirectory(opts.dist)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dist.Close() }()
	evidence, err := openDirectory(opts.evidence)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = evidence.Close() }()
	name := built.Index.Subjects[1].File.Filename + ".cdx.json"
	original, err := evidence.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	// The subject digest stays correct. Only the independent rebuild can find this change.
	changed := bytes.Replace(original, []byte(`"components": [`), []byte(`"components":  [`), 1)
	if bytes.Equal(changed, original) {
		t.Fatal("SBOM fixture has no components")
	}
	if err := evidence.WriteFile(name, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := failureCode(verifySDLRelease(t.Context(), opts, built.Index, released.profile, dist, evidence)); got != "admission-sbom-foreign-subject" {
		t.Fatalf("changed SBOM result = %q", got)
	}
}

func copySDLReleasePolicies(t *testing.T, checkout, destination string) {
	t.Helper()
	for _, pattern := range []string{profilePath, "implementations/tooling/*.json", "implementations/tooling/licenses/*.json", "implementations/tooling/profiles/*.json", "implementations/tooling/schemas/*.json", ".github/workflows/*.yml"} {
		names, err := filepath.Glob(filepath.Join(checkout, pattern))
		if err != nil || len(names) == 0 {
			t.Fatalf("release policy %s is absent: %v", pattern, err)
		}
		copySDLPolicyFiles(t, checkout, destination, names)
	}
}

func copySDLPolicyFiles(t *testing.T, checkout, destination string, names []string) {
	t.Helper()
	for _, name := range names {
		relative, err := filepath.Rel(checkout, name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := fs.ReadFile(os.DirFS(checkout), filepath.ToSlash(relative))
		if err != nil {
			t.Fatal(err)
		}
		writeFixture(t, filepath.Join(destination, relative), data)
	}
}

func addSDLReleasePackages(t *testing.T, root string) {
	t.Helper()
	modelPath := filepath.Join(root, "implementations/architecture.json")
	data, err := fs.ReadFile(os.DirFS(root), "implementations/architecture.json")
	if err != nil {
		t.Fatal(err)
	}
	var model map[string]any
	if err = json.Unmarshal(data, &model); err != nil {
		t.Fatal(err)
	}
	packages, ok := model["packages"].([]any)
	if !ok {
		t.Fatal("fixture model has no packages")
	}
	model["packages"] = append(packages, map[string]any{"dir": "implementations/go/cmd/raes-mcp", "layer": "command"}, map[string]any{"dir": "implementations/go/internal/base/release", "layer": "base"})
	fixtureJSON(t, modelPath, model)
}

func removeSDLRuntimeFiles(f *sdlFixture) {
	for name := range f.files {
		for _, excluded := range []string{"runtime/", "internal/parity/", "internal/testdata/", "cmd/raes/"} {
			if strings.HasPrefix(name, "implementations/go/"+excluded) {
				delete(f.files, name)
			}
		}
	}
}

func TestSDLReleaseUsesSeparateCandidateAndProtectedHistory(t *testing.T) {
	f, released, opts := sdlReleaseFixture(t)
	candidate := filepath.Join(f.root, "candidate")
	if err := os.Mkdir(candidate, 0o700); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, candidate, "init", "-q")
	opts.candidate = candidate
	opts.sourceSHA = sdlGitTree(t, candidate, f.files)
	released.identity.SourceSHA = opts.sourceSHA
	protectedSHA := sdlGitTree(t, f.root, map[string][]byte{"protected-policy": []byte("reviewed\n")})
	if protectedSHA == opts.sourceSHA {
		t.Fatal("protected and candidate revisions are equal")
	}
	fixtures, ok := f.selection["fixtures"].([]any)
	if !ok || len(fixtures) == 0 {
		t.Fatal("the selection has no fixtures")
	}
	original, ok := fixtures[0].(map[string]string)
	if !ok {
		t.Fatal("the fixture record has an unexpected type")
	}
	selector := original["source_revision"] + ":" + original["source_path"]
	if _, err := sourceGit(t.Context(), candidate, []string{"show", selector}, nil); err == nil {
		t.Fatal("candidate contains the original fixture blob")
	}
	if _, err := sourceGit(t.Context(), opts.repo, []string{"show", selector}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := operate(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	for _, operation := range []string{"verify-sdl", "verify"} {
		opts.command = operation
		if _, err := checkBuiltFixture(t, opts, released, opts.repo); err != nil {
			t.Fatalf("%s with separate checkouts failed: %v", operation, err)
		}
	}
	// The candidate cannot supply the original fixture authority.
	opts.repo = candidate
	if _, err := sdlSourceInventory(t.Context(), opts, true); err == nil {
		t.Fatal("candidate without protected policy was admitted")
	}
}

func TestSDLProposedReleaseTag(t *testing.T) {
	for _, annotated := range []bool{false, true} {
		for _, matching := range []bool{false, true} {
			t.Run(fmt.Sprintf("annotated=%t/matching=%t", annotated, matching), func(t *testing.T) {
				f := newSDLFixture(t)
				prior := f.sha
				f.files["specs/example"] = []byte("candidate\n")
				f.sha = sdlGitTree(t, f.root, f.files)
				opts := options{candidate: f.root, sourceSHA: f.sha, tag: productModuleDir + "/v0.1.0"}
				revision := prior
				if matching {
					revision = f.sha
				}
				args := []string{"tag", opts.tag, revision}
				if annotated {
					args = append(args, "-a", "-m", "release candidate")
				}
				fixtureGit(t, f.root, args...)
				if err := checkSDLSourceRevision(t.Context(), opts, true); (err == nil) != matching {
					t.Fatalf("tag match=%t: %v", matching, err)
				}
			})
		}
	}
}

func TestSDLProposedTagRefusesGitFailure(t *testing.T) {
	f := newSDLFixture(t)
	writeFixture(t, filepath.Join(f.root, ".git/packed-refs"), []byte("invalid ref database\n"))
	opts := options{candidate: f.root, sourceSHA: f.sha, tag: productModuleDir + "/v0.1.0"}
	if err := checkSDLProposedTag(t.Context(), opts); err == nil {
		t.Fatal("a Git failure was treated as an absent tag")
	}
}

func TestSDLProposedTagRefusesInvalidVersion(t *testing.T) {
	f := newSDLFixture(t)
	for _, tag := range []string{"foreign/v0.1.0", productModuleDir + "/v2.0.0", productModuleDir + "/v0.01.0", productModuleDir + "/v0.1.0-rc.1"} {
		opts := options{candidate: f.root, sourceSHA: f.sha, tag: tag}
		if err := checkSDLSourceRevision(t.Context(), opts, true); err == nil {
			t.Fatalf("invalid release tag was admitted: %s", tag)
		}
	}
}
