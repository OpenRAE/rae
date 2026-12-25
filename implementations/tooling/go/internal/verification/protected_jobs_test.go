package verification

import (
	"io/fs"
	"os"
	"slices"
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

// TestGoInstallerNeverRunsFromACandidate requires each job to install Go before
// it checks out a caller-selected commit. The installer thus always comes from
// a protected or triggering commit, not from the code under test (CWE-349).
func TestGoInstallerNeverRunsFromACandidate(t *testing.T) {
	root := os.DirFS("../../../../..")
	installs := 0
	for _, pattern := range []string{".github/workflows/*.yml", "implementations/tooling/release/*.yml"} {
		names, err := fs.Glob(root, pattern)
		if err != nil || len(names) == 0 {
			t.Fatalf("%s: %v, %v", pattern, names, err)
		}
		for _, name := range names {
			for job, steps := range allWorkflowSteps(t, root, name) {
				install, candidate := installerOrder(steps)
				if install < 0 {
					continue
				}
				installs++
				if candidate >= 0 && candidate < install {
					t.Errorf("%s: job %s installs Go after the candidate checkout", name, job)
				}
			}
		}
	}
	if installs == 0 {
		t.Fatal("no workflow installs Go")
	}
}

func allWorkflowSteps(t *testing.T, root fs.FS, name string) map[string][]protectedStep {
	t.Helper()
	data, err := fs.ReadFile(root, name)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Jobs map[string]struct {
			Steps []protectedStep `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &document); err != nil {
		t.Fatal(name, err)
	}
	jobs := map[string][]protectedStep{}
	for job, definition := range document.Jobs {
		jobs[job] = definition.Steps
	}
	return jobs
}

// installerOrder returns the last installer step and the first checkout of a
// caller-selected commit. A missing step is -1.
func installerOrder(steps []protectedStep) (install, candidate int) {
	candidate = slices.IndexFunc(steps, func(step protectedStep) bool {
		ref, _ := step.With["ref"].(string)
		return strings.HasPrefix(step.Uses, "actions/checkout@") && (strings.Contains(ref, "inputs.") || strings.Contains(ref, "needs."))
	})
	install = -1
	for i, step := range steps {
		if strings.Contains(step.Run, installGoScript) {
			install = i
		}
	}
	return install, candidate
}
