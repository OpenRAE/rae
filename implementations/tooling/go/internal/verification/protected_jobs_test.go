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
				installs += checkCandidateOrder(t, name+": job "+job, steps)
			}
		}
	}
	if installs == 0 {
		t.Fatal("no workflow installs Go")
	}
}

// checkCandidateOrder checks one job and returns 1 if the job installs Go.
func checkCandidateOrder(t *testing.T, job string, steps []protectedStep) int {
	t.Helper()
	install, candidate := installerOrder(steps)
	if install < 0 {
		return 0
	}
	if candidate >= 0 && candidate < install {
		t.Errorf("%s installs Go after the candidate checkout", job)
	}
	if script := candidateScript(steps, candidate); script != "" {
		t.Errorf("%s runs a candidate shell script in step %q", job, script)
	}
	return 1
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

// candidateScript names a step that runs a shell script of the candidate.
func candidateScript(steps []protectedStep, candidate int) string {
	if candidate < 0 {
		return ""
	}
	for _, step := range steps[candidate:] {
		if strings.Contains(step.Run, "bash implementations/") {
			return step.Name
		}
	}
	return ""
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

// The fast feedback lane runs changed native tests, and those tests start the release sandbox.
func TestFastFeedbackInstallsTheSandboxBeforeItRunsTests(t *testing.T) {
	const profile = "apparmor_parser --replace /usr/share/apparmor/extra-profiles/bwrap-userns-restrict"
	sandbox, lane := -1, -1
	for i, step := range readGatedWorkflow(t, "../../../../../.github/workflows/ci.yml").Jobs["fast-feedback"].Steps {
		if strings.Contains(step.Run, "bubblewrap") && strings.Contains(step.Run, profile) &&
			strings.Contains(step.Run, "/usr/bin/bwrap --unshare-all --unshare-user --disable-userns") {
			sandbox = i
		}
		if strings.Contains(step.Run, "verify-fast-feedback") {
			lane = i
		}
	}
	if sandbox < 0 || lane <= sandbox {
		t.Errorf("sandbox step = %d, lane step = %d; want the sandbox before the lane", sandbox, lane)
	}
}
