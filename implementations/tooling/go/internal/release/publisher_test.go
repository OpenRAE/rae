package release

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type storedAsset struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Content []byte `json:"content"`
}
type publisherState struct {
	Mode       string                 `json:"mode"`
	Draft      bool                   `json:"draft"`
	Uploads    int                    `json:"uploads"`
	Files      map[string]storedAsset `json:"files"`
	TagCreated bool                   `json:"tag_created"`
}

// TestMain lets the test executable serve as the maintained client's fixture.
// The parent sets this private state path only for the fake gh child.
func TestMain(m *testing.M) {
	if name := os.Getenv("RAES_NATIVE_GH_FIXTURE"); name != "" {
		os.Exit(fixtureGH(name, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fixtureGH(name string, args []string) int {
	data, err := os.ReadFile(name) // #nosec G304 G703 -- TestMain's fake client reads only the parent test's private fixture path.
	if err != nil {
		return 1
	}
	var state publisherState
	if json.Unmarshal(data, &state) != nil {
		return 1
	}
	endpoint, method, input := "", "GET", ""
	for i, arg := range args {
		if strings.HasPrefix(arg, "repos/") || strings.HasPrefix(arg, "https://uploads.github.com/") {
			endpoint = arg
		}
		if arg == "--method" && i+1 < len(args) {
			method = args[i+1]
		}
		if arg == "--input" && i+1 < len(args) {
			input = args[i+1]
		}
	}
	code := fixtureAPI(&state, endpoint, method, input)
	data, err = json.Marshal(state)
	if err != nil {
		return 1
	}
	if checkErr := os.WriteFile(name, data, 0o600); checkErr != nil {
		return 1
	} // #nosec G703 -- This is the parent test's own private fake-service state.
	return code
}

func fixtureJSONOutput(value any) int {
	if checkErr := json.NewEncoder(os.Stdout).Encode(value); checkErr != nil {
		return 1
	}
	return 0
}

func fixtureAPI(state *publisherState, endpoint, method, input string) int {
	if strings.Contains(endpoint, "/git/") {
		return fixtureGitAPI(state, endpoint, method)
	}
	if strings.Contains(endpoint, "/releases/assets/") {
		return fixtureDownload(state, endpoint)
	}
	if strings.Contains(endpoint, "/assets?name=") {
		return fixtureUpload(state, endpoint, input)
	}
	if strings.HasSuffix(endpoint, "/assets") {
		return fixtureAssetList(state)
	}
	if strings.HasSuffix(endpoint, "/releases/123") {
		return fixtureRelease(state, method)
	}
	return 1
}

func fixtureGitObject(state *publisherState, annotated bool) map[string]string {
	kind, sha := "commit", strings.Repeat("a", 40)
	if state.Mode == "tag-moved" {
		sha = strings.Repeat("d", 40)
	}
	if state.Mode == "annotated" && annotated {
		kind, sha = "tag", strings.Repeat("e", 40)
	}
	return map[string]string{"type": kind, "sha": sha}
}

func fixtureGitAPI(state *publisherState, endpoint, method string) int {
	if strings.Contains(endpoint, "/git/matching-refs/") {
		if !state.TagCreated {
			return fixtureJSONOutput([][]any{{}})
		}
		return fixtureJSONOutput([][]any{{map[string]any{"ref": "refs/tags/implementations/go/v0.1.0", "object": fixtureGitObject(state, true)}}})
	}
	if strings.HasSuffix(endpoint, "/git/refs") && method == "POST" {
		if len(state.Files) != 6 || state.TagCreated {
			return 1
		}
		state.TagCreated = true
		return fixtureJSONOutput(map[string]string{"ref": "refs/tags/implementations/go/v0.1.0"})
	}
	return fixtureJSONOutput(map[string]any{"object": fixtureGitObject(state, strings.Contains(endpoint, "/git/ref/"))})
}

func fixtureAssetList(state *publisherState) int {
	if state.Mode == "listing-error" {
		return 1
	}
	assets := []storedAsset{}
	for _, a := range state.Files {
		assets = append(assets, a)
	}
	return fixtureJSONOutput([][]storedAsset{assets})
}

func fixtureRelease(state *publisherState, method string) int {
	if method == "PATCH" {
		state.Draft = false
	}
	id := 123
	if state.Mode == "release-changed" && state.Uploads > 0 || state.Mode == "response-changed" && method == "PATCH" {
		id = 999
	}
	return fixtureJSONOutput(map[string]any{"id": id, "tag_name": "implementations/go/v0.1.0", "draft": state.Draft, "target_commitish": strings.Repeat("a", 40)})
}

func fixtureDownload(state *publisherState, endpoint string) int {
	for _, a := range state.Files {
		if strings.HasSuffix(endpoint, "/"+strconv.Itoa(a.ID)) {
			if _, checkErr := os.Stdout.Write(a.Content); checkErr != nil {
				return 1
			}
			return 0
		}
	}
	return 1
}

func fixtureUpload(state *publisherState, endpoint, input string) int {
	_, name, ok := strings.Cut(endpoint, "?name=")
	if !ok {
		return 1
	}
	if _, exists := state.Files[name]; exists {
		return 1
	}
	data, err := os.ReadFile(input) // #nosec G304 G703 -- The trusted publisher selects fixed fixture filenames from its test-owned directories.
	if err != nil {
		return 1
	}
	state.Uploads++
	asset := storedAsset{ID: 100 + state.Uploads, Name: name, Content: data}
	state.Files[name] = asset
	if state.Mode == "uncertain-upload" {
		return 1
	}
	return fixtureJSONOutput(asset)
}

func publisherScript(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../../../../implementations/tooling/release/go-publish.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Run string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if checkErr := yaml.Unmarshal(data, &workflow); checkErr != nil {
		t.Fatal(checkErr)
	}
	for _, step := range workflow.Jobs["publish-github"].Steps {
		if step.Run != "" {
			return step.Run
		}
	}
	t.Fatal("publisher script is absent")
	return ""
}

func runPublisher(t *testing.T, f *releaseFixture, assets []asset, state *publisherState, dir string) error {
	t.Helper()
	statePath := filepath.Join(dir, "service.json")
	fixtureJSON(t, statePath, state)
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	gh := filepath.Join(dir, "gh")
	if _, statErr := os.Lstat(gh); os.IsNotExist(statErr) {
		if checkErr := os.Link(binary, gh); checkErr != nil {
			t.Fatal(checkErr)
		}
	}
	handoff, err := json.Marshal(assets)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "/bin/bash", "-c", publisherScript(t)) // #nosec G204 -- Executes the repository publisher script against a private fake client; no candidate script is accepted.
	cmd.Dir = filepath.Dir(f.dist)
	cmd.Env = []string{"GORACE=atexit_sleep_ms=0", "PATH=" + dir + ":/usr/bin:/bin", "RUNNER_TEMP=" + dir, "GITHUB_OUTPUT=" + filepath.Join(dir, "github-output"), "GITHUB_REPOSITORY=OpenRAE/rae", "EXPECTED_SHA=" + f.identity.SourceSHA, "EXPECTED_TAG=" + f.identity.Tag, "EXPECTED_RELEASE_ID=123", "EXPECTED_DRAFT=true", "ADMITTED_ASSETS=" + string(handoff), "RAES_NATIVE_GH_FIXTURE=" + statePath}
	output, runErr := cmd.CombinedOutput()
	if len(output) > 1024*1024 {
		t.Fatal("publisher output exceeded its fixture limit")
	}
	data, err := os.ReadFile(statePath) // #nosec G304 -- Reads the fake service's test-owned state.
	if err != nil {
		t.Fatal(err)
	}
	if checkErr := json.Unmarshal(data, state); checkErr != nil {
		t.Fatal(checkErr)
	}
	return runErr
}

func TestNativePublisherPreservesSameBytesAndRefusesUncertainty(t *testing.T) {
	for _, mode := range []string{"fresh", "annotated", "already-public", "partial", "conflict", "listing-error", "tag-moved", "release-changed", "response-changed", "local-evidence-tamper", "uncertain-upload"} {
		t.Run(mode, func(t *testing.T) { publisherCase(t, mode) })
	}
}

func publisherCase(t *testing.T, mode string) {
	t.Helper()
	f := nativeFixture(t)
	assets, err := f.verify()
	if err != nil {
		t.Fatal(err)
	}
	state := publisherState{Draft: true, Files: map[string]storedAsset{}, TagCreated: mode != "fresh" && mode != "uncertain-upload"}
	if mode == "already-public" || mode == "partial" || mode == "conflict" {
		seedPublisher(t, f, assets, &state, mode)
	} else {
		state.Mode = mode
	}
	if mode == "local-evidence-tamper" {
		writeFixture(t, filepath.Join(f.evidence, "build-inventory.json"), []byte("changed"))
	}
	dir := t.TempDir()
	err = runPublisher(t, f, assets, &state, dir)
	wantSuccess := mode == "fresh" || mode == "annotated" || mode == "already-public" || mode == "partial"
	checkPublisherResult(t, &state, err, wantSuccess)
	if mode == "uncertain-upload" {
		checkPublisherRetry(t, f, assets, &state, dir)
	}
}

func checkPublisherResult(t *testing.T, state *publisherState, err error, wantSuccess bool) {
	t.Helper()
	if !wantSuccess {
		if err == nil {
			t.Fatal("unsafe publication succeeded")
		}
		return
	}
	if err != nil || state.Draft || len(state.Files) != 6 || !state.TagCreated {
		t.Fatalf("publication draft=%t, assets=%d, tag=%t, error=%v", state.Draft, len(state.Files), state.TagCreated, err)
	}
}

func checkPublisherRetry(t *testing.T, f *releaseFixture, assets []asset, state *publisherState, dir string) {
	t.Helper()
	if !state.Draft || len(state.Files) != 1 {
		t.Fatal("uncertain upload did not stop before finalization")
	}
	state.Mode = ""
	if checkErr := runPublisher(t, f, assets, state, dir); checkErr != nil || state.Draft || state.Uploads != 6 {
		t.Errorf("retry rebuilt or replaced assets: uploads=%d, error=%v", state.Uploads, checkErr)
	}
}

func seedPublisher(t *testing.T, f *releaseFixture, assets []asset, state *publisherState, mode string) {
	t.Helper()
	for i, record := range assets {
		dir := f.dist
		if strings.HasSuffix(record.Filename, ".json") {
			dir = f.evidence
		}
		data, err := os.ReadFile(filepath.Join(dir, record.Filename)) // #nosec G304 -- Fixed admitted fixture names in private test directories.
		if err != nil {
			t.Fatal(err)
		} // #nosec G304 -- Fixed admitted fixture names in private test directories.
		if mode == "conflict" {
			data = []byte("different retained bytes")
		}
		state.Files[record.Filename] = storedAsset{ID: i + 1, Name: record.Filename, Content: data}
		if mode != "already-public" {
			break
		}
	}
	if mode == "already-public" {
		state.Draft = false
	}
}
