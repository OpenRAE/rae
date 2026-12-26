package sdl_test

import (
	"io/fs"
	"os"
	"path"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const (
	repositoryRoot     = "../../.."
	authoringContract  = "sdl-authoring-input-v1"
	experimentContract = "experiment-authoring-input-v1"
)

func exampleFiles(t *testing.T, pattern string) []string {
	t.Helper()
	files, err := fs.Glob(os.DirFS(repositoryRoot), pattern)
	if err != nil || len(files) == 0 {
		t.Fatalf("Glob(%s) = %d files, error %v; want the example corpus", pattern, len(files), err)
	}
	return files
}

func schemaValidator(t *testing.T) *validation.Validator {
	t.Helper()
	validator, err := validation.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return validator
}

func checkAuthoringSchema(t *testing.T, scenario sdl.Scenario, project func(sdl.Scenario) ([]byte, error)) {
	t.Helper()
	data, err := project(scenario)
	if err != nil {
		t.Fatal(err)
	}
	limits := ingress.Limits{MaxBytes: 1 << 24, MaxDepth: 512}
	if err = schemaValidator(t).CheckSchema(authoringContract, data, limits); err != nil {
		t.Error(err)
	}
}

func TestExampleScenariosConformToThePublishedSchema(t *testing.T) {
	for _, file := range exampleFiles(t, "examples/scenarios/*.sdl.yaml") {
		t.Run(path.Base(file), func(t *testing.T) {
			scenario, err := sdl.ParseFile(os.DirFS(repositoryRoot), file, sdl.DefaultParseOptions())
			if err != nil {
				t.Fatal(err)
			}
			if name, _ := scenario.Document()["name"].(string); name == "" {
				t.Error("the scenario has no name")
			}
			advisories, err := sdl.Validate(scenario)
			if err != nil || len(advisories) != 0 {
				t.Errorf("Validate() = %v, error %v; want no advisories", advisories, err)
			}
			checkAuthoringSchema(t, scenario, sdl.ModelBytes)
			checkAuthoringSchema(t, scenario, sdl.DocumentBytes)
		})
	}
}

func TestExampleExperimentsConformToThePublishedSchema(t *testing.T) {
	validator, limits := schemaValidator(t), ingress.Limits{MaxBytes: 1 << 24, MaxDepth: 512}
	for _, file := range exampleFiles(t, "examples/experiments/*.exp.yaml") {
		t.Run(path.Base(file), func(t *testing.T) {
			value, err := admission.LoadExperiment(os.DirFS(repositoryRoot), file, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := validator.CheckSchema(experimentContract, value.JSON(), limits); err != nil {
				t.Error(err)
			}
		})
	}
}

func TestAuthoringSchemaRefusesInvalidExamples(t *testing.T) {
	validator, limits := schemaValidator(t), ingress.Limits{MaxBytes: 1 << 16, MaxDepth: 64}
	for document, valid := range map[string]bool{
		`{"name":"negative-control-baseline"}`:             true,
		`{"description":"no name field"}`:                  false,
		`{"name":123}`:                                     false,
		`{"name":"neg-control","not_a_real_section":true}`: false,
	} {
		if err := validator.CheckSchema(authoringContract, []byte(document), limits); (err == nil) != valid {
			t.Errorf("CheckSchema(%s) = %v, want acceptance %t", document, err, valid)
		}
	}
}
