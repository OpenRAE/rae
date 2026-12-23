package verification

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/OpenRAE/rae/implementations/tooling/go/arch"
)

type ownershipWorkflow struct {
	Jobs map[string]struct {
		Needs    yaml.Node `yaml:"needs"`
		Uses     string    `yaml:"uses"`
		Strategy struct {
			Matrix struct {
				Include yaml.Node `yaml:"include"`
			} `yaml:"matrix"`
		} `yaml:"strategy"`
		Steps []struct {
			Uses string         `yaml:"uses"`
			Run  string         `yaml:"run"`
			With map[string]any `yaml:"with"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

type ownershipRecord struct {
	Schema string `json:"schema_version"`
	Checks []struct {
		Workflow   string `json:"workflow"`
		Check      string `json:"check"`
		Owner      string `json:"owner"`
		ReplacedBy string `json:"replaced_by"`
	} `json:"checks"`
	Producers []struct {
		Job      string `json:"job"`
		Artifact string `json:"artifact"`
		Owner    string `json:"owner"`
	} `json:"producers"`
	Groups []struct {
		Group    string `json:"group"`
		Owner    string `json:"owner"`
		Packages string `json:"packages"`
	} `json:"test_groups"`
}

type testGroup struct {
	Module   string `yaml:"module"`
	Group    string `yaml:"group"`
	Packages string `yaml:"packages"`
}

// selects reports whether a Go package pattern contains a package or a narrower pattern.
func selects(pattern, name string) bool {
	prefix, recursive := strings.CutSuffix(pattern, "/...")
	return name == pattern || recursive && (name == prefix || strings.HasPrefix(name, prefix+"/"))
}

// modelOwner derives the owner of one product package from its layer and path.
func modelOwner(pkg arch.Package) string {
	switch {
	case pkg.Layer == "parity":
		return "migration"
	case pkg.Layer == "runtime", selects(productDir+"/runtime/...", pkg.Dir), pkg.Dir == productDir+"/cmd/raes":
		return "runtime"
	}
	return "sdl"
}

// groupProblems compares the reviewed owner of each Go test group with the active matrix and the model.
func groupProblems(model *arch.Model, groups []testGroup, record ownershipRecord) []string {
	problems := []string{}
	report := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	active := map[string][]string{}
	products := map[string]bool{}
	for _, item := range groups {
		active[item.Group] = strings.Fields(item.Packages)
		products[item.Group] = item.Module == "product"
	}
	assigned := []groupAssignment{}
	for _, item := range record.Groups {
		for pattern := range strings.FieldsSeq(item.Packages) {
			assigned = append(assigned, groupAssignment{item.Group, item.Owner, pattern})
			if !slices.ContainsFunc(active[item.Group], func(name string) bool { return selects(name, pattern) }) {
				report("test group %s lost %s", item.Group, pattern)
			}
		}
	}
	for group, patterns := range active {
		for _, pattern := range patterns {
			if !slices.ContainsFunc(assigned, func(a groupAssignment) bool { return a.group == group && selects(pattern, a.pattern) }) {
				report("test group %s has no owner for %s", group, pattern)
			}
		}
	}
	problems = append(problems, packageOwnerProblems(model, products, assigned)...)
	return problems
}

func (w ownershipWorkflow) needs(job string) []string {
	node := w.Jobs[job].Needs
	if node.Kind == yaml.ScalarNode {
		return []string{node.Value}
	}
	names := []string{}
	for _, item := range node.Content {
		names = append(names, item.Value)
	}
	return names
}

// reaches reports whether a required join waits for the job, directly or through its needs.
func (w ownershipWorkflow) reaches(join, job string) bool {
	return join == job || slices.ContainsFunc(w.needs(join), func(name string) bool { return w.reaches(name, job) })
}

// ownershipProblems compares the reviewed owners with the active workflows in both directions.
func ownershipProblems(workflows map[string]ownershipWorkflow, record ownershipRecord) []string {
	problems := []string{}
	report := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	owners := []string{"sdl", "runtime", "migration"}
	recorded := map[string]int{}
	successors := map[string]bool{}
	for _, item := range record.Checks {
		recorded[item.Workflow+"/"+item.Check]++
		successors[item.Check] = item.ReplacedBy == ""
		if !slices.Contains(owners, item.Owner) {
			report("check %s has no owner", item.Check)
		}
	}
	for _, item := range record.Checks {
		if item.ReplacedBy != "" && !successors[item.ReplacedBy] {
			report("check %s has no active successor", item.Check)
		}
		if _, ok := workflows[item.Workflow].Jobs[item.Check]; !ok {
			report("check %s is absent", item.Check)
		}
	}
	produced := map[string]int{}
	for _, item := range record.Producers {
		produced[item.Job+"/"+item.Artifact]++
		if !slices.Contains(owners, item.Owner) {
			report("producer %s has no owner", item.Artifact)
		}
	}
	problems = append(problems, supervisionProblems(workflows["ci"])...)
	active := activeOwnership(workflows, recorded, produced, report)
	for key := range produced {
		if !active[key] {
			report("producer %s is absent", key)
		}
	}
	return problems
}

func readOwnership(t *testing.T) (map[string]ownershipWorkflow, ownershipRecord) {
	t.Helper()
	workflows := map[string]ownershipWorkflow{}
	for _, name := range []string{"canonical-verification", "ci"} {
		data, err := fs.ReadFile(os.DirFS("../../../../../.github/workflows"), name+".yml")
		if err != nil {
			t.Fatal(err)
		}
		var workflow ownershipWorkflow
		if err := yaml.Unmarshal(data, &workflow); err != nil {
			t.Fatal(err)
		}
		workflows[name] = workflow
	}
	data, err := os.ReadFile("../../../release/sdl-checks.json")
	if err != nil {
		t.Fatal(err)
	}
	var record ownershipRecord
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	return workflows, record
}

func TestSDLGateOwnership(t *testing.T) {
	workflows, record := readOwnership(t)
	if record.Schema != "raes-sdl-checks/v1" {
		t.Fatal("unknown ownership record")
	}
	if problems := ownershipProblems(workflows, record); len(problems) != 0 {
		t.Fatal(strings.Join(problems, "\n"))
	}
	for name, change := range map[string]func(map[string]ownershipWorkflow, *ownershipRecord){
		"lost record":     func(_ map[string]ownershipWorkflow, r *ownershipRecord) { r.Checks = r.Checks[1:] },
		"duplicate owner": func(_ map[string]ownershipWorkflow, r *ownershipRecord) { r.Checks = append(r.Checks, r.Checks[0]) },
		"unknown owner":   func(_ map[string]ownershipWorkflow, r *ownershipRecord) { r.Checks[0].Owner = "" },
		"lost successor": func(_ map[string]ownershipWorkflow, r *ownershipRecord) {
			r.Checks[0].ReplacedBy = "absent"
		},
		"lost parity check": func(w map[string]ownershipWorkflow, _ *ownershipRecord) {
			delete(w["canonical-verification"].Jobs, "parity-corpus")
		},
		"lost producer": func(_ map[string]ownershipWorkflow, r *ownershipRecord) { r.Producers = r.Producers[1:] },
		"duplicate producer": func(_ map[string]ownershipWorkflow, r *ownershipRecord) {
			r.Producers = append(r.Producers, r.Producers[0])
		},
		"unrequired check": func(w map[string]ownershipWorkflow, _ *ownershipRecord) {
			job := w["ci"].Jobs["verify"]
			job.Needs = yaml.Node{Kind: yaml.ScalarNode, Value: "canonical"}
			w["ci"].Jobs["verify"] = job
		},
	} {
		t.Run(name, func(t *testing.T) {
			workflows, record := readOwnership(t)
			change(workflows, &record)
			if len(ownershipProblems(workflows, record)) == 0 {
				t.Fatal("incomplete ownership was admitted")
			}
		})
	}
}

func TestSDLTestGroupOwnership(t *testing.T) {
	model, err := arch.Load(os.DirFS("../../../../.."), modelPath)
	if err != nil {
		t.Fatal(err)
	}
	workflows, _ := readOwnership(t)
	matrix := workflows["canonical-verification"].Jobs["go-test"].Strategy.Matrix.Include
	read := func(t *testing.T) ([]testGroup, ownershipRecord) {
		t.Helper()
		var groups []testGroup
		if err := matrix.Decode(&groups); err != nil {
			t.Fatal(err)
		}
		_, record := readOwnership(t)
		return groups, record
	}
	groups, record := read(t)
	if problems := groupProblems(model, groups, record); len(problems) != 0 {
		t.Fatal(strings.Join(problems, "\n"))
	}
	runtime := slices.IndexFunc(groups, func(g testGroup) bool { return g.Group == "runtime" })
	for name, change := range map[string]func([]testGroup, *ownershipRecord) []testGroup{
		"lost runtime group": func(g []testGroup, _ *ownershipRecord) []testGroup { return slices.Delete(g, runtime, runtime+1) },
		"lost runtime package": func(g []testGroup, _ *ownershipRecord) []testGroup {
			g[runtime].Packages = strings.Replace(g[runtime].Packages, "./runtime/store/...", "", 1)
			return g
		},
		"added package without an owner": func(g []testGroup, _ *ownershipRecord) []testGroup {
			g[runtime].Packages += " ./runtime/added/..."
			return g
		},
		"lost owner": func(g []testGroup, r *ownershipRecord) []testGroup {
			r.Groups = r.Groups[1:]
			return g
		},
		"wrong owner": func(g []testGroup, r *ownershipRecord) []testGroup {
			r.Groups[0].Owner = "runtime"
			return g
		},
		"second owner": func(g []testGroup, r *ownershipRecord) []testGroup {
			r.Groups = append(r.Groups, r.Groups[0])
			return g
		},
	} {
		t.Run(name, func(t *testing.T) {
			groups, record := read(t)
			groups = change(groups, &record)
			if len(groupProblems(model, groups, record)) == 0 {
				t.Fatal("incomplete test ownership was admitted")
			}
		})
	}
}

// SDL verification needs the staging result. No workflow obtains an external runtime.
func TestSDLReleaseDoesNotNeedTheRuntime(t *testing.T) {
	workflows, _ := readOwnership(t)
	for name, workflow := range workflows {
		for job := range workflow.Jobs {
			run := workflow.jobCommands(job)
			if strings.Contains(run, "sdl-runtime-integration") || strings.Contains(run, "OpenRAE/runtime") {
				t.Errorf("job %s/%s uses an external runtime", name, job)
			}
		}
	}
	if !strings.Contains(workflows["canonical-verification"].jobCommands("native-graph"), "goverify\" "+laneSDLStaging) {
		t.Fatal("release verification lost the SDL staging build")
	}
}

// jobCommands joins the shell commands of one job.
func (w ownershipWorkflow) jobCommands(job string) string {
	var commands strings.Builder
	for _, step := range w.Jobs[job].Steps {
		commands.WriteString(step.Run + "\n")
	}
	return commands.String()
}

type groupAssignment struct{ group, owner, pattern string }

func packageOwnerProblems(model *arch.Model, products map[string]bool, assigned []groupAssignment) []string {
	problems := []string{}
	for _, pkg := range model.Packages {
		name, product := strings.CutPrefix(pkg.Dir, productDir+"/")
		if !product {
			continue
		}
		owners := []string{}
		for _, a := range assigned {
			if products[a.group] && selects(a.pattern, "./"+name) {
				owners = append(owners, a.owner)
			}
		}
		if want := modelOwner(pkg); !slices.Equal(owners, []string{want}) {
			problems = append(problems, fmt.Sprintf("package %s has test owners %v, want %s", name, owners, want))
		}
	}
	return problems
}

func activeOwnership(workflows map[string]ownershipWorkflow, recorded, produced map[string]int, report func(string, ...any)) map[string]bool {
	active := map[string]bool{}
	for name, workflow := range workflows {
		joins := []string{"gate", "sonar"}
		if name == "ci" {
			// GitHub reports each of these jobs as its own context. Fast feedback is advisory.
			joins = []string{"verify", "sonar", "fuzz", "distribution", "supply-chain", "fast-feedback"}
		}
		workflow.checkOwnership(name, joins, recorded, produced, active, report)
	}
	return active
}

func (w ownershipWorkflow) checkOwnership(name string, joins []string, recorded, produced map[string]int, active map[string]bool, report func(string, ...any)) {
	for job, body := range w.Jobs {
		if recorded[name+"/"+job] != 1 {
			report("check %s has %d ownership records", job, recorded[name+"/"+job])
		}
		if !slices.ContainsFunc(joins, func(join string) bool { return w.reaches(join, job) }) {
			report("check %s is not required", job)
		}
		for _, step := range body.Steps {
			if strings.HasPrefix(step.Uses, "actions/upload-artifact@") {
				artifact, _, _ := strings.Cut(fmt.Sprint(step.With["name"]), "${{")
				key := job + "/" + strings.TrimSuffix(artifact, "-")
				active[key] = true
				if produced[key] != 1 {
					report("producer %s has %d ownership records", key, produced[key])
				}
			}
		}
	}
}

const supervisionJob = "runtime-supervision"

func supervisionCommand(target integrationTarget) string {
	return fmt.Sprintf("go -C %s test %s -run '%s' -count=1 -timeout=%s", productDir, target.pkg, target.tests, target.timeout)
}

func supervisionProblems(workflow ownershipWorkflow) []string {
	lines := []string{}
	for _, step := range workflow.Jobs[supervisionJob].Steps {
		for line := range strings.SplitSeq(step.Run, "\n") {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	problems := []string{}
	for _, target := range integrationTargets() {
		if !slices.Contains(lines, supervisionCommand(target)) {
			problems = append(problems, "supervision lost integration selection: "+target.pkg)
		}
	}
	return problems
}

func TestSDLSupervisionSelections(t *testing.T) {
	for _, target := range integrationTargets() {
		for _, change := range []string{"remove", "narrow", "timeout"} {
			t.Run(target.pkg+"/"+change, func(t *testing.T) {
				checkChangedSupervision(t, target, change)
			})
		}
	}
}

func checkChangedSupervision(t *testing.T, target integrationTarget, change string) {
	t.Helper()
	workflows, record := readOwnership(t)
	workflow := workflows["ci"]
	job := workflow.Jobs[supervisionJob]
	original := supervisionCommand(target)
	replacement := ""
	if change == "narrow" {
		replacement = strings.Replace(original, target.tests, "^TestOneCase$", 1)
	}
	if change == "timeout" {
		replacement = strings.Replace(original, "-timeout="+target.timeout, "-timeout=1s", 1)
	}
	for i := range job.Steps {
		job.Steps[i].Run = strings.ReplaceAll(job.Steps[i].Run, original, replacement)
	}
	workflow.Jobs[supervisionJob] = job
	if len(ownershipProblems(workflows, record)) == 0 {
		t.Fatal("incomplete supervision was admitted")
	}
}

// The SDL candidate result uses no other verification job and no runtime input.
func TestSDLCandidateResultNeedsNoRuntime(t *testing.T) {
	workflows, _ := readOwnership(t)
	job, ok := workflows["canonical-verification"].Jobs["sdl-candidate"]
	if !ok {
		t.Fatal("the SDL candidate has no result")
	}
	var needs []string
	if err := job.Needs.Decode(&needs); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(needs, []string{"trust-ref"}) {
		t.Errorf("the SDL candidate waits for %v", needs)
	}
	var steps strings.Builder
	for _, step := range job.Steps {
		if strings.Contains(step.Uses, "download-artifact") {
			t.Error("the SDL candidate reads the result of another job")
		}
		steps.WriteString(step.Run)
	}
	script, err := os.ReadFile("../../../release/sdl/candidate.sh")
	if err != nil {
		t.Fatal(err)
	}
	steps.Write(script)
	for _, required := range []string{"stage-sdl", "go clean -modcache", "candidate.sh", "/runtime\"", "/internal/parity\"", "mod verify", "call sdl_compile", "call sdl_plan", "test -count=1 -timeout 20m ./..."} {
		if !strings.Contains(steps.String(), required) {
			t.Errorf("the SDL candidate check lost %q", required)
		}
	}
	for _, runtime := range []string{"docker", "postgres", "crossingobserve", "cmd/raes ", "RAES_TEMPORAL"} {
		if strings.Contains(steps.String(), runtime) {
			t.Errorf("the SDL candidate check uses %q", runtime)
		}
	}
}
