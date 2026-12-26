package verification

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/OpenRAE/rae/implementations/tooling/go/arch"
)

const compilerGate = "go build ./..."

type inventoryStep struct {
	Name string         `yaml:"name"`
	If   string         `yaml:"if"`
	Soft any            `yaml:"continue-on-error"`
	Run  string         `yaml:"run"`
	With map[string]any `yaml:"with"`
}

type inventoryRow struct {
	Name   string `yaml:"name"`
	Path   string `yaml:"path"`
	Shards int    `yaml:"shards"`
	Module string `yaml:"module"`
	Group  string `yaml:"group"`
}

type inventoryJob struct {
	Env      map[string]string `yaml:"env"`
	If       string            `yaml:"if"`
	Soft     any               `yaml:"continue-on-error"`
	Needs    yaml.Node         `yaml:"needs"`
	Strategy struct {
		Matrix struct {
			Group   []string       `yaml:"group"`
			Include []inventoryRow `yaml:"include"`
		} `yaml:"matrix"`
	} `yaml:"strategy"`
	Steps []inventoryStep `yaml:"steps"`
}

type inventory struct {
	modules []string
	jobs    map[string]*inventoryJob
	sonar   map[string]string
}

func readInventory(t *testing.T) inventory {
	t.Helper()
	model, err := arch.Load(os.DirFS("../../../../.."), modelPath)
	if err != nil {
		t.Fatal(err)
	}
	result := inventory{sonar: map[string]string{}}
	for _, module := range model.Modules {
		result.modules = append(result.modules, module.Dir)
	}
	data, err := os.ReadFile("../../../../../.github/workflows/canonical-verification.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs map[string]*inventoryJob `yaml:"jobs"`
	}
	if unmarshalErr := yaml.Unmarshal(data, &workflow); unmarshalErr != nil {
		t.Fatal(unmarshalErr)
	}
	result.jobs = workflow.Jobs
	data, err = os.ReadFile("../../../../../sonar-project.properties")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(data)) {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			result.sonar[key] = value
		}
	}
	return result
}

func (j *inventoryJob) step(name string) *inventoryStep {
	for i := range j.Steps {
		if j.Steps[i].Name == name {
			return &j.Steps[i]
		}
	}
	return &inventoryStep{If: "absent"}
}

// inventoryProblems requires each modeled module in each required consumer.
func inventoryProblems(v inventory) []string {
	problems := []string{}
	report := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	want := slices.Sorted(slices.Values(v.modules))
	gate := []string{}
	if err := v.jobs["gate"].Needs.Decode(&gate); err != nil {
		report("the gate needs are invalid")
	}
	for _, name := range []string{"go", "go-test", "go-architecture"} {
		job := v.jobs[name]
		if !slices.Contains(gate, name) || job.If != "" || job.Soft != nil {
			report("job %s is not always required", name)
		}
		if job.Env["GOTOOLCHAIN"] != "local" || job.Env["GOFLAGS"] != "-mod=readonly" || job.Env["GOWORK"] != "off" {
			report("job %s changes the toolchain environment", name)
		}
	}
	for job, name := range map[string]string{"go": "Check dependencies, lint, and analyzers", "go-test": "Run the package group", "go-architecture": "Check the Go code against the architecture model"} {
		if step := v.jobs[job].step(name); step.If != "" || step.Soft != nil {
			report("step %q is not always required", name)
		}
	}
	if !slices.Contains(strings.Split(v.jobs["go"].step("Check dependencies, lint, and analyzers").Run, "\n"), compilerGate) {
		report("the module gate lost the compiler command")
	}
	if fuzz := v.jobs["go-architecture"].step("Fuzz each product fuzz target for a bounded time"); fuzz.If != "" || fuzz.Soft != nil {
		report("the product fuzz targets are not always required")
	}
	problems = append(problems, matrixProblems(v, want)...)
	return append(problems, sonarProblems(v, want)...)
}

func matrixProblems(v inventory, want []string) []string {
	problems := []string{}
	rows, tests := v.jobs["go"].Strategy.Matrix.Include, v.jobs["go-test"].Strategy.Matrix
	paths, groups, shards := []string{}, []string{}, map[string]int{}
	for _, row := range tests.Include {
		groups = append(groups, row.Group)
		shards[row.Module+"\x00"+row.Path]++
	}
	for _, row := range rows {
		paths = append(paths, row.Path)
		key := row.Name + "\x00" + row.Path
		if row.Shards < 1 || shards[key] != row.Shards {
			problems = append(problems, fmt.Sprintf("module %s has %d test groups, want %d", row.Name, shards[key], row.Shards))
		}
		delete(shards, key)
	}
	slices.Sort(paths)
	if !slices.Equal(paths, want) {
		problems = append(problems, fmt.Sprintf("the module matrix has %v, want %v", paths, want))
	}
	if len(shards) != 0 {
		problems = append(problems, fmt.Sprintf("test groups name unknown modules: %v", slices.Collect(maps.Keys(shards))))
	}
	slices.Sort(groups)
	if !slices.Equal(groups, slices.Sorted(slices.Values(tests.Group))) {
		problems = append(problems, "the test group axis differs from its packages")
	}
	return problems
}

func sonarProblems(v inventory, want []string) []string {
	problems := []string{}
	reports, downloads := []string{}, []string{}
	for _, module := range want {
		reports = append(reports, module+"/cover.out")
	}
	for key, values := range map[string][]string{"sonar.sources": want, "sonar.tests": want, "sonar.go.coverage.reportPaths": reports} {
		if !slices.Equal(slices.Sorted(strings.SplitSeq(v.sonar[key], ",")), slices.Sorted(slices.Values(values))) {
			problems = append(problems, key+" does not name each module")
		}
	}
	for _, step := range v.jobs["sonar"].Steps {
		if path, _ := step.With["path"].(string); path != "" {
			downloads = append(downloads, strings.TrimSuffix(path, "/"))
		}
	}
	slices.Sort(downloads)
	if !slices.Equal(downloads, want) {
		problems = append(problems, "the coverage downloads do not name each module")
	}
	return problems
}

func TestGoModulesReachEveryRequiredConsumer(t *testing.T) {
	if problems := inventoryProblems(readInventory(t)); len(problems) != 0 {
		t.Fatal(strings.Join(problems, "\n"))
	}
	lint, group := "Check dependencies, lint, and analyzers", "Run the package group"
	for name, change := range map[string]func(*inventory){
		"undeclared consumer": func(v *inventory) { v.modules = append(v.modules, "implementations/next/go") },
		"lost module":         func(v *inventory) { m := &v.jobs["go"].Strategy.Matrix; m.Include = m.Include[1:] },
		"duplicate module": func(v *inventory) {
			m := &v.jobs["go"].Strategy.Matrix
			m.Include = append(m.Include, m.Include[0])
		},
		"group count":         func(v *inventory) { v.jobs["go"].Strategy.Matrix.Include[0].Shards++ },
		"foreign group":       func(v *inventory) { v.jobs["go-test"].Strategy.Matrix.Include[0].Path = "implementations/tooling/go" },
		"lost group":          func(v *inventory) { m := &v.jobs["go-test"].Strategy.Matrix; m.Group = m.Group[1:] },
		"skipped job":         func(v *inventory) { v.jobs["go"].If = "false" },
		"soft job":            func(v *inventory) { v.jobs["go-test"].Soft = true },
		"toolchain":           func(v *inventory) { v.jobs["go"].Env["GOTOOLCHAIN"] = "auto" },
		"workspace":           func(v *inventory) { delete(v.jobs["go-test"].Env, "GOWORK") },
		"unrequired job":      func(v *inventory) { v.jobs["gate"].Needs = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"} },
		"conditional lint":    func(v *inventory) { v.jobs["go"].step(lint).If = "matrix.name != 'tooling'" },
		"soft lint":           func(v *inventory) { v.jobs["go"].step(lint).Soft = true },
		"conditional tests":   func(v *inventory) { v.jobs["go-test"].step(group).If = "matrix.module == 'product'" },
		"lost compiler":       func(v *inventory) { v.jobs["go"].step(lint).Run = "go mod verify\n" },
		"lost fuzz":           func(v *inventory) { v.jobs["go-architecture"].Steps = v.jobs["go-architecture"].Steps[:4] },
		"lost sources":        func(v *inventory) { v.sonar["sonar.sources"] = v.modules[0] },
		"lost tests":          func(v *inventory) { v.sonar["sonar.tests"] = v.modules[0] },
		"lost report":         func(v *inventory) { v.sonar["sonar.go.coverage.reportPaths"] = v.modules[0] + "/cover.out" },
		"lost coverage input": func(v *inventory) { v.jobs["sonar"].Steps = v.jobs["sonar"].Steps[2:] },
	} {
		t.Run(name, func(t *testing.T) {
			changed := readInventory(t)
			change(&changed)
			if len(inventoryProblems(changed)) == 0 {
				t.Fatal("an incomplete module consumer was admitted")
			}
		})
	}
}

// TestCompilerGateRefusesAnImportCycle covers a cycle in the code itself. The
// architecture checker refuses a declared package cycle (ADR-126).
func TestCompilerGateRefusesAnImportCycle(t *testing.T) {
	module, err := os.ReadFile("../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	directive := regexp.MustCompile(`(?m)^go \d+\.\d+(\.\d+)?$`).Find(module)
	if directive == nil {
		t.Fatal("the tooling module has no Go directive")
	}
	root := t.TempDir()
	write(t, root, "go.mod", "module example.com/cycle\n\n"+string(directive)+"\n")
	for name, other := range map[string]string{"a": "b", "b": "a"} {
		write(t, root, filepath.Join(name, "code.go"), "package "+name+"\nimport _ \"example.com/cycle/"+other+"\"\n")
	}
	arguments := strings.Fields(compilerGate)
	cmd := exec.CommandContext(t.Context(), arguments[0], arguments[1:]...) // #nosec G204 -- The fixed compiler command runs on a private fixture.
	cmd.Dir, cmd.Env = root, append(commandEnvironment(), "GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly", "GOWORK=off")
	if output, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(output), "import cycle not allowed") {
		t.Fatalf("the compiler gate = %v, %s", err, output)
	}
}
