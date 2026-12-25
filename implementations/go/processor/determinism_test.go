package processor_test

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// Go changes the map iteration order in each pass, so a second pass detects
// an order that reaches the compiled output.
func TestPipelineOutputIsIdenticalInEachPass(t *testing.T) {
	compile := func(t *testing.T, name string) []byte {
		t.Helper()
		scenario, err := sdl.ParseFile(os.DirFS("../../.."), "examples/scenarios/"+name, sdl.DefaultParseOptions())
		if err != nil {
			t.Fatal(err)
		}
		concrete, err := sdl.Instantiate(scenario, nil)
		if err != nil {
			t.Fatal(err)
		}
		result, err := processor.CompileInstantiated(concrete)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(struct{ Model, Document any }{result.Model().View(), result.Document()})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for _, name := range []string{
		"hospital-ransomware-surgery-day.sdl.yaml",
		"satcom-release-poisoning.sdl.yaml",
		"port-authority-surge-response.sdl.yaml",
		"participant-tools/twice-imported.sdl.yaml",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if first, second := compile(t, name), compile(t, name); !bytes.Equal(first, second) {
				t.Fatal("a second pass changed the compiled output")
			}
		})
	}
}
