package verification

import (
	"errors"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"go.yaml.in/yaml/v3"
)

type authorityJob struct {
	Permissions map[string]string `yaml:"permissions"`
	Environment any               `yaml:"environment"`
	Steps       []struct {
		If   string         `yaml:"if"`
		Uses string         `yaml:"uses"`
		With map[string]any `yaml:"with"`
	} `yaml:"steps"`
}

type authorityWorkflow struct {
	On          map[string]any          `yaml:"on"`
	Permissions map[string]string       `yaml:"permissions"`
	Jobs        map[string]authorityJob `yaml:"jobs"`
}

func readAuthorityWorkflow(t *testing.T, name string) (authorityWorkflow, string) {
	t.Helper()
	data, err := os.ReadFile("../../../../../.github/workflows/" + name) // #nosec G304 -- A fixed workflow of this checkout.
	if err != nil {
		t.Fatal(err)
	}
	var workflow authorityWorkflow
	if err = yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	return workflow, string(data)
}

func TestScorecardHoldsOnlyItsPublicationRights(t *testing.T) {
	workflow, source := readAuthorityWorkflow(t, "scorecard.yml")
	if workflow.Permissions == nil || len(workflow.Permissions) != 0 {
		t.Errorf("workflow permissions = %v, want none", workflow.Permissions)
	}
	events := []string{}
	for event := range workflow.On {
		events = append(events, event)
	}
	slices.Sort(events)
	if diff := cmp.Diff([]string{"branch_protection_rule", "push", "schedule"}, events); diff != "" {
		t.Errorf("events (-want +got):\n%s", diff)
	}
	push, _ := workflow.On["push"].(map[string]any)
	if diff := cmp.Diff([]any{"main"}, push["branches"]); diff != "" {
		t.Errorf("push branches (-want +got):\n%s", diff)
	}
	analysis := workflow.Jobs["analysis"]
	want := map[string]string{"contents": "read", "security-events": "write", "id-token": "write"}
	if diff := cmp.Diff(want, analysis.Permissions); diff != "" || len(workflow.Jobs) != 1 {
		t.Errorf("%d jobs, permissions (-want +got):\n%s", len(workflow.Jobs), diff)
	}
	if strings.Contains(source, "SCORECARD_TOKEN") {
		t.Error("the workflow names a stored credential")
	}
	checkScorecardSteps(t, analysis)
}

func checkScorecardSteps(t *testing.T, analysis authorityJob) {
	t.Helper()
	inputs := map[string]map[string]any{
		"ossf/scorecard-action":             {"results_file": "results.sarif", "results_format": "sarif", "publish_results": "true"},
		"step-security/harden-runner":       {"egress-policy": "audit"},
		"github/codeql-action/upload-sarif": {"sarif_file": "results.sarif"},
	}
	pinned := regexp.MustCompile(`^[^@]+@[0-9a-f]{40}$`)
	for _, step := range analysis.Steps {
		action, _, _ := strings.Cut(step.Uses, "@")
		if !pinned.MatchString(step.Uses) {
			t.Errorf("action %q has no immutable pin", step.Uses)
		}
		if expected, reviewed := inputs[action]; reviewed {
			if diff := cmp.Diff(expected, step.With); diff != "" {
				t.Errorf("%s inputs (-want +got):\n%s", action, diff)
			}
			delete(inputs, action)
		}
	}
	if len(inputs) != 0 {
		t.Errorf("missing steps: %v", inputs)
	}
}

// The documentation workflow builds the site. It has no right to publish it.
func TestDocumentationWorkflowCannotPublish(t *testing.T) {
	workflow, _ := readAuthorityWorkflow(t, "docs.yml")
	readOnly := map[string]string{"contents": "read"}
	if diff := cmp.Diff(readOnly, workflow.Permissions); diff != "" {
		t.Errorf("workflow permissions (-want +got):\n%s", diff)
	}
	for name, job := range workflow.Jobs {
		if job.Environment != nil || (job.Permissions != nil && !cmp.Equal(readOnly, job.Permissions)) {
			t.Errorf("job %s can publish: %v %v", name, job.Environment, job.Permissions)
		}
		for _, step := range job.Steps {
			if strings.HasPrefix(step.Uses, "actions/upload-pages-artifact@") || strings.HasPrefix(step.Uses, "actions/deploy-pages@") {
				t.Errorf("job %s uses %s", name, step.Uses)
			}
		}
	}
}

// Exit code 183 cancels a Read the Docs build before it can publish.
func TestReadTheDocsCancelsUnpublishedVersions(t *testing.T) {
	data, err := os.ReadFile("../../../../../.readthedocs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Build struct {
			Jobs struct {
				PostCheckout []string `yaml:"post_checkout"`
			} `yaml:"jobs"`
		} `yaml:"build"`
	}
	if err = yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "bash", "-ec", strings.Join(config.Build.Jobs.PostCheckout, "\n")) // #nosec G204 G702 -- Execute the repository-owned step without credentials.
	cmd.Env = append(commandEnvironment(), "READTHEDOCS_VERSION_TYPE=external", "READTHEDOCS_VERSION=2082")
	err = cmd.Run()
	if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || exit.ExitCode() != 183 {
		t.Errorf("the build continues: %v", err)
	}
}
