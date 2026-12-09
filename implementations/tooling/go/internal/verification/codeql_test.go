package verification

import (
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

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
	if bootstrap != 0 || install <= bootstrap || candidate <= install || verify <= candidate || init <= verify {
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
}
