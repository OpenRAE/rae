package release

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func fixtureGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "/usr/bin/git", args...) // #nosec G204 -- Fixed Git executable and fixture arguments; no shell.
	cmd.Dir = root
	cmd.Env = append(releaseEnvironment(false), "GIT_AUTHOR_NAME=Release test", "GIT_AUTHOR_EMAIL=release-test@example.invalid", "GIT_COMMITTER_NAME=Release test", "GIT_COMMITTER_EMAIL=release-test@example.invalid")
	data, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fixture git %v: %v", args, err)
	}
	return strings.TrimSpace(string(data))
}

type builtFixture struct {
	Index     releaseIndex
	Inventory buildInventory
}

// releaseServer is a small MCP server for the release smoke test.
const releaseServer = `package main
import("bufio";"encoding/json";"fmt";"os";"github.com/OpenRAE/rae/implementations/go/internal/base/release")
func main(){s:=bufio.NewScanner(os.Stdin);for s.Scan(){var q struct{ID int;Method string};if json.Unmarshal(s.Bytes(),&q)!=nil{os.Exit(1)};var result any;switch q.Method{case "initialize":result=map[string]any{"serverInfo":map[string]string{"version":"1"}};case "tools/list":result=map[string]any{"tools":[]any{map[string]string{"name":"sdl_overview"}}};case "tools/call":result=map[string]any{"content":[]any{map[string]string{"type":"text","text":"{\"processor\":{\"identity\":{\"version\":\""+release.Version()+"\"}}}"}}};default:continue};b,e:=json.Marshal(map[string]any{"jsonrpc":"2.0","id":q.ID,"result":result});if e!=nil{os.Exit(1)};fmt.Println(string(b))}}
`

func sourceBuildFixture(t *testing.T, tamper bool) (builtFixture, error) {
	t.Helper()
	goRoot, rootErr := exec.CommandContext(t.Context(), "go", "env", "GOROOT").Output()
	if rootErr != nil {
		t.Fatal(rootErr)
	}
	t.Setenv("PATH", filepath.Join(strings.TrimSpace(string(goRoot)), "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	checkout, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	workspace := t.TempDir()
	f := nativeFixture(t)
	f.identity.Repository = "OpenRAE/sdl"
	f.identity.WorkflowRef = "OpenRAE/sdl/.github/workflows/go-release.yml@refs/heads/go-cutover"
	f.profile.Repository = "OpenRAE/sdl"
	f.profile.Producers = []producer{{Issuer: "https://token.actions.githubusercontent.com", Repository: "OpenRAE/sdl", WorkflowRef: f.identity.WorkflowRef}}
	writeFixture(t, filepath.Join(root, "implementations/go/go.mod"), []byte("module github.com/OpenRAE/rae/implementations/go\ngo 1.27.5\n"))
	writeFixture(t, filepath.Join(root, "implementations/go/go.sum"), nil)
	releaseSource, err := os.ReadFile(filepath.Join(checkout, "implementations/go/internal/base/release/release.go")) // #nosec G304 -- Fixed version-owner file in the test checkout.
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(root, "implementations/go/internal/base/release/release.go"), releaseSource)
	main := releaseServer
	if tamper {
		target, marshalErr := json.Marshal(filepath.Join(workspace, "dist", "rae-0.1.0-source.tar.gz"))
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		main = strings.Replace(main, `case "tools/call":`, `case "tools/call":_ = os.WriteFile(`+string(target)+`,[]byte("changed after smoke"),0600);`, 1)
	}
	writeFixture(t, filepath.Join(root, "implementations/go/cmd/raes-mcp/main.go"), []byte(main))
	for _, name := range []string{"contracts/fixture", "specs/fixture", "LICENSE", "THIRD_PARTY_NOTICES.md"} {
		writeFixture(t, filepath.Join(root, name), []byte("fixture\n"))
	}
	fixtureGit(t, root, "init", "-q")
	fixtureGit(t, root, "add", ".")
	fixtureGit(t, root, "commit", "-q", "-m", "test: seed native release fixture")
	f.identity.SourceSHA = fixtureGit(t, root, "rev-parse", "HEAD")
	// An uncommitted edit must not change the bytes a source SHA builds.
	writeFixture(t, filepath.Join(root, "implementations/go/cmd/raes-mcp/main.go"), []byte("invalid mutable checkout"))
	for key, value := range map[string]string{"GITHUB_REPOSITORY": f.identity.Repository, "GITHUB_WORKFLOW_REF": f.identity.WorkflowRef, "GITHUB_WORKFLOW_SHA": f.identity.WorkflowSHA, "GITHUB_RUN_ID": f.identity.RunID, "GITHUB_RUN_ATTEMPT": f.identity.RunAttempt} {
		t.Setenv(key, value)
	}
	opts := options{command: buildOperation, repo: checkout, candidate: root, sourceSHA: f.identity.SourceSHA, tag: f.identity.Tag, dist: filepath.Join(workspace, "dist"), evidence: filepath.Join(workspace, "evidence")}
	if _, operationErr := operate(t.Context(), opts); operationErr != nil {
		return builtFixture{}, operationErr
	}
	return checkBuiltFixture(t, opts, f, checkout)
}

func checkBuiltFixture(t *testing.T, opts options, f *releaseFixture, checkout string) (builtFixture, error) {
	t.Helper()
	evidence, err := openDirectory(opts.evidence)
	if err != nil {
		return builtFixture{}, err
	}
	defer func() { _ = evidence.Close() }()
	built := builtFixture{}
	for name, destination := range map[string]any{indexFilename: &built.Index, inventoryFilename: &built.Inventory} {
		data, documentErr := readDocument(evidence, name, "oversized", "unparsable")
		if documentErr != nil {
			return builtFixture{}, documentErr
		}
		if checkErr := json.Unmarshal(data, destination); checkErr != nil {
			return builtFixture{}, checkErr
		}
	}
	attestations := map[string]producer{}
	for _, record := range built.Index.Subjects {
		attestations[record.File.SHA256] = f.profile.Producers[0]
	}
	for _, record := range built.Index.Evidence {
		attestations[record.SHA256] = f.profile.Producers[0]
	}
	indexAsset, err := fileIdentity(evidence, indexFilename)
	if err != nil {
		return builtFixture{}, err
	}
	attestations[indexAsset.SHA256] = f.profile.Producers[0]
	trusted, err := openDirectory(checkout)
	if err != nil {
		return builtFixture{}, err
	}
	defer func() { _ = trusted.Close() }()
	policy, err := policyIdentity(trusted, checkout)
	if err != nil {
		return builtFixture{}, err
	}
	_, err = verifyAdmission(t.Context(), opts, built.Index, f.identity, f.profile, policy, attestations)
	return built, err
}

func TestNativeBuildPackagesTheExactSourceAndExtractedExecutable(t *testing.T) {
	result, err := sourceBuildFixture(t, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Index.Subjects) != 2 || result.Index.Subjects[1].Executable == nil {
		t.Errorf("build subjects=%v", result.Index.Subjects)
	}
	if got := result.Inventory.BuildInputs["go_version"]; got != "1.27.5" {
		t.Errorf("toolchain=%v; want 1.27.5", got)
	}
	toolchain, ok := result.Inventory.BuildInputs["go_toolchain"].(map[string]any)
	if !ok || toolchain["artifact_id"] != "go" || toolchain["version"] != "1.27.5" {
		t.Errorf("toolchain selection=%v; want the reviewed Go artifact", toolchain)
	}
}

func TestNativeBuildDeniesCandidateAccessToHostOutputs(t *testing.T) {
	_, err := sourceBuildFixture(t, true)
	if err != nil {
		t.Fatalf("isolated candidate could alter host outputs: %v", err)
	}
}

func TestNativeBuildRefusesStaleOutputWithoutReplacingIt(t *testing.T) {
	dir := t.TempDir()
	dist := filepath.Join(dir, "dist")
	writeFixture(t, filepath.Join(dist, "original"), []byte("keep"))
	f := nativeFixture(t)
	err := buildRelease(t.Context(), options{dist: dist, evidence: filepath.Join(dir, "evidence")}, f.identity, f.profile, f.policy)
	if got := failureCode(err); got != "release-output-unavailable" {
		t.Errorf("code=%q", got)
	}
	data, err := os.ReadFile(filepath.Join(dist, "original")) // #nosec G304 -- Fixed fixture under t.TempDir.
	if err != nil || string(data) != "keep" {
		t.Errorf("original bytes=%q, %v", data, err)
	}
}

func TestNativeBuildRefusesReplacementBeforeStartingGo(t *testing.T) {
	root := t.TempDir()
	f := nativeFixture(t)
	module := filepath.Join(root, f.profile.ModuleDir)
	writeFixture(t, filepath.Join(module, "go.mod"), []byte("module "+f.profile.ModulePath+"\ngo 1.27.5\nreplace example.org/dep => /outside\n"))
	writeFixture(t, filepath.Join(module, "go.sum"), nil)
	tools := t.TempDir()
	marker := filepath.Join(tools, "started")
	goFile := filepath.Join(tools, "go")
	writeFixture(t, goFile, []byte("#!/bin/sh\nprintf started > '"+marker+"'\n"))
	if checkErr := os.Chmod(goFile, 0o700); checkErr != nil {
		t.Fatal(checkErr)
	} // #nosec G302 -- This private test client must be executable.
	t.Setenv("PATH", tools+":/usr/bin:/bin")
	b := artifactBuild{profile: f.profile, sourceRoot: root, workspace: t.TempDir()}
	err := b.compile(t.Context())
	if got := failureCode(err); got != "runtime-dependency-unlocked" {
		t.Errorf("code=%q; want runtime-dependency-unlocked", got)
	}
	if _, checkErr := os.Lstat(marker); !os.IsNotExist(checkErr) {
		t.Error("Go started before the replacement was refused")
	}
}
