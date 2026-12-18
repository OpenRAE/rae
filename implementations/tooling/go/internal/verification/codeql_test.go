package verification

import (
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestRequiredCodeQLPublisherHasNoStagingGate(t *testing.T) {
	data, err := os.ReadFile("../../../../../.github/workflows/codeql.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]map[string]any `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	job := workflow.Jobs["analyze"]
	if _, exists := job["if"]; exists {
		t.Fatal("required CodeQL producer can be skipped")
	}
	if job["name"] != "Analyze (${{ matrix.language }})" {
		t.Fatal("required CodeQL check names depend on staging state")
	}
}

func TestGoCodeQLSourceBoundary(t *testing.T) {
	data, err := os.ReadFile("../../../../../.github/workflows/codeql.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]struct {
			Permissions map[string]string `yaml:"permissions"`
			Env         map[string]string `yaml:"env"`
			Steps       []struct {
				Name string         `yaml:"name"`
				With map[string]any `yaml:"with"`
				Run  string         `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	job := workflow.Jobs["analyze-go"]
	if job.Permissions["contents"] != "read" || len(job.Permissions) != 1 {
		t.Fatalf("Go CodeQL permissions: %v", job.Permissions)
	}
	if job.Env["CODEQL_EXTRACTOR_GO_BUILD_TRACING"] != "on" {
		t.Fatal("Go build tracing must be enabled before CodeQL initialization")
	}
	names := make([]string, len(job.Steps))
	for i, step := range job.Steps {
		names[i] = step.Name
	}
	bootstrap := slices.Index(names, "Checkout the reviewed toolchain bootstrap")
	install := slices.Index(names, "Install the locked Go toolchain")
	candidate := slices.Index(names, "Checkout the source to analyze")
	verify := slices.Index(names, "Verify the source revision")
	init := slices.Index(names, "Initialize Go CodeQL")
	build := slices.Index(names, "Build both Go modules")
	analyze := slices.Index(names, "Analyze Go")
	confirm := slices.Index(names, "Confirm extraction from both modules")
	order := []int{bootstrap, install, candidate, verify, init, build, analyze, confirm}
	if bootstrap != 0 || !slices.IsSorted(order) {
		t.Fatalf("source boundary order: %v", names)
	}
	ref, _ := job.Steps[bootstrap].With["ref"].(string)
	if len(ref) != 40 || !objectID(ref) || job.Steps[bootstrap].With["persist-credentials"] != false {
		t.Fatalf("toolchain source is not an immutable, credential-free checkout")
	}
	source := job.Steps[candidate].With
	if source["ref"] != "$"+"{{ github.sha }}" || source["clean"] != true || source["persist-credentials"] != false {
		t.Fatalf("wrong source checkout: %v", source)
	}
	if !strings.Contains(job.Steps[verify].Run, "git rev-parse HEAD") || !strings.Contains(job.Steps[verify].Run, "git status --porcelain") {
		t.Fatal("event source is not verified before extraction")
	}
	checkGoCodeQLExtraction(t, job.Steps[build].Run, job.Steps[init].With["db-location"], job.Steps[confirm].Run)
}

func checkGoCodeQLExtraction(t *testing.T, build string, database any, confirm string) {
	t.Helper()
	if !strings.Contains(build, `cd "${root}" && go build -mod=readonly ./...`) {
		t.Fatal("CodeQL must see build as the first Go argument in each module")
	}
	databases := "/codeql-go-databases"
	if database != "$"+"{{ runner.temp }}"+databases ||
		!strings.Contains(confirm, "${RUNNER_TEMP}"+databases+"/go/src.zip") {
		t.Fatal("extraction must be confirmed from the database initialized by this job")
	}
}
