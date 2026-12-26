package governance

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

type workflowFile struct {
	Jobs map[string]workflowJob `yaml:"jobs"`
}
type workflowJob struct {
	Env   map[string]string `yaml:"env"`
	Steps []workflowStep    `yaml:"steps"`
}
type workflowStep struct {
	Name string            `yaml:"name"`
	Uses string            `yaml:"uses"`
	Run  string            `yaml:"run"`
	With map[string]any    `yaml:"with"`
	Env  map[string]string `yaml:"env"`
}

func workflow(t *testing.T, name string) workflowFile {
	t.Helper()
	data, err := os.ReadFile("../../../../.github/workflows/" + name) // #nosec G304 -- Callers select fixed repository workflow fixtures.
	if err != nil {
		t.Fatal(err)
	}
	var w workflowFile
	if err := yaml.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	return w
}

// guardScript joins the guard steps of one job. It requires one credential-free
// checkout of the base revision before them.
func guardScript(t *testing.T, name, job, validate string) string {
	t.Helper()
	var script strings.Builder
	checkouts, found := 0, 0
	for _, step := range workflow(t, name).Jobs[job].Steps {
		if strings.HasPrefix(step.Uses, "actions/checkout@") {
			checkouts++
			ref, _ := step.With["ref"].(string)
			if !strings.Contains(ref, "github.event.pull_request.base.sha") || strings.Contains(ref, "head") || step.With["persist-credentials"] != false {
				t.Fatal("the guard does not select the credential-free base checkout")
			}
		}
		if slices.Contains([]string{"Select the reviewed guard source", "Build the reviewed guard", validate}, step.Name) {
			found++
			script.WriteString("(\n" + strings.TrimSpace(step.Run) + "\n)\n")
		}
	}
	if checkouts != 1 || found != 3 {
		t.Fatalf("guard checkouts = %d and steps = %d, want one base checkout and three steps", checkouts, found)
	}
	return script.String()
}

func TestBaseRevisionGuard(t *testing.T) {
	for _, guard := range []struct{ tool, workflow, job, validate string }{
		{"pr-body", "pr-body-policy.yml", "body-guard", "Validate pull request body"},
		{"pr-title", "pr-title-lint.yml", "title-guard", "Validate PR title"},
	} {
		script := guardScript(t, guard.workflow, guard.job, guard.validate)
		// A base without the guard uses the reviewed revision. Without it, the check fails.
		for name, baseGuard := range map[string]bool{"trusted base": true, "unavailable reviewed revision": false} {
			t.Run(guard.tool+"/"+name, func(t *testing.T) { exerciseBaseGuard(t, guard.tool, script, baseGuard) })
		}
	}
}

func exerciseBaseGuard(t *testing.T, tool, script string, baseGuard bool) {
	t.Helper()
	root := t.TempDir()
	runner := t.TempDir()
	marker := filepath.Join(runner, "head-executed")
	write := func(name, data string) { testWrite(t, root, name, []byte(data)) }
	git := func(args ...string) string { return strings.TrimSpace(string(testGit(t, root, args...))) }

	git("init", "-q")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.invalid")
	git("config", "commit.gpgsign", "false")
	write("README.md", "base\n")
	const module = "implementations/tooling/go/"
	if baseGuard {
		write(module+"go.mod", "module guardfixture\n\ngo 1.27.3\n")
		write(module+"cmd/policycheck/main.go", "package main\nimport (\"flag\"; \"fmt\"; \"os\")\nfunc main(){tool:=flag.String(\"tool\",\"\",\"\"); event:=flag.String(\"event-path\",\"\",\"\");flag.String(\"commit-messages-file\",\"\",\"\");flag.Parse();if *tool!=\""+tool+"\"||*event==\"\"||flag.NArg()!=0{os.Exit(2)};fmt.Println(\"trusted-base\")}\n")
	}
	git("add", ".")
	git("commit", "-qm", "base")
	base := git("rev-parse", "HEAD")
	write(module+"go.mod", "module guardfixture\n\ngo 1.27.3\n")
	write(module+"cmd/policycheck/main.go", "package main\nimport \"os\"\nfunc main(){_ = os.WriteFile(os.Getenv(\"HEAD_EXECUTION_MARKER\"),[]byte(\"executed\"),0600)}\n")
	git("add", ".")
	git("commit", "-qm", "candidate")
	// actions/checkout's admitted ref above determines which Git tree executes.
	// Run the exact production validation step against that selected tree.
	git("checkout", "-q", "--detach", base)
	event := filepath.Join(runner, "event.json")
	if err := os.WriteFile(event, []byte(`{"pull_request":{"number":1,"body":"untrusted event"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-eu", "-o", "pipefail", "-c", script) // #nosec G204 -- Execute the inspected production workflow step against isolated base/head fixture repositories.
	cmd.Dir = root
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = []string{"PATH=" + filepath.Join(testGoRoot(t), "bin") + string(os.PathListSeparator) + os.Getenv("PATH"), "GOCACHE=" + filepath.Join(cache, "go-build"), "GOTOOLCHAIN=local", "GOPROXY=off", "RUNNER_TEMP=" + runner, "CGO_ENABLED=0", "EVENT_PATH=" + event, "GITHUB_REPOSITORY=OpenRAE/rae", "HEAD_EXECUTION_MARKER=" + marker}
	output, err := cmd.CombinedOutput()
	status := 0
	if err != nil {
		exited := &exec.ExitError{}
		if errors.As(err, &exited) {
			status = exited.ExitCode()
		} else {
			t.Fatal(err)
		}
	}
	if (status == 0) != baseGuard {
		t.Fatalf("base guard exit = %d (%s), want success=%t", status, output, baseGuard)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("candidate sentinel state = %v, want it never executed", err)
	}
	if baseGuard && !strings.Contains(string(output), "trusted-base") {
		t.Fatalf("guard output = %s, want the base executable's result", output)
	}
}

func TestHostedGates(t *testing.T) {
	w := workflow(t, "canonical-verification.yml")
	for _, name := range []string{"go", "go-architecture"} {
		if _, ok := w.Jobs[name]; !ok {
			t.Errorf("canonical graph lacks job %q", name)
		}
	}
}

func testGoRoot(t *testing.T) string {
	t.Helper()
	data, err := exec.CommandContext(t.Context(), "go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(data))
}
