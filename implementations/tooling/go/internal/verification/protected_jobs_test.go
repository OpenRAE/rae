package verification

import (
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

type protectedStep struct {
	Name string         `yaml:"name"`
	Uses string         `yaml:"uses"`
	With map[string]any `yaml:"with"`
	Run  string         `yaml:"run"`
}

func workflowSteps(t *testing.T, workflow, job string) []protectedStep {
	t.Helper()
	data, err := os.ReadFile("../../../../../.github/workflows/" + workflow) // #nosec G304 -- A fixed workflow of this checkout.
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Jobs map[string]struct {
			Steps []protectedStep `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	steps := document.Jobs[job].Steps
	if len(steps) == 0 {
		t.Fatalf("%s has no job %s", workflow, job)
	}
	return steps
}

// protectedRevision returns the reviewed revision of one protected job.
func protectedRevision(t *testing.T, steps []protectedStep) string {
	t.Helper()
	first := steps[0]
	revision, _ := first.With["ref"].(string)
	if first.Name != "Checkout the reviewed toolchain bootstrap" || len(revision) != 40 || !objectID(revision) || first.With["persist-credentials"] != false {
		t.Fatalf("first step is not an immutable, credential-free checkout: %+v", first)
	}
	if !strings.Contains(steps[1].Run, "implementations/tooling/install-go.sh public-ubuntu-24.04-x86_64") {
		t.Errorf("the second step does not install the locked Go toolchain: %q", steps[1].Name)
	}
	for _, step := range steps {
		if strings.Contains(step.Uses, "setup-python") || strings.Contains(step.Uses, "setup-uv") || strings.Contains(step.Run, "uv run") || strings.Contains(step.Run, "python") {
			t.Errorf("step %q needs a Python environment", step.Name+step.Uses)
		}
	}
	return revision
}

// TestProtectedJobsInstallGoFromOneReviewedRevision requires each job that
// checks a candidate with protected tools to use the same reviewed revision,
// and to install Go without a Python environment.
func TestProtectedJobsInstallGoFromOneReviewedRevision(t *testing.T) {
	jobs := map[string]string{
		"go-regression": "canonical-verification.yml",
		"sdl-candidate": "canonical-verification.yml",
		"native-graph":  "canonical-verification.yml",
		"analyze-go":    "codeql.yml",
	}
	revisions := map[string]bool{}
	for job, workflow := range jobs {
		t.Run(job, func(t *testing.T) {
			revisions[protectedRevision(t, workflowSteps(t, workflow, job))] = true
		})
	}
	if len(revisions) != 1 {
		t.Errorf("protected revisions = %v", revisions)
	}
}
