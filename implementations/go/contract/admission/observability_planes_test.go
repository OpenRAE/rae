package admission

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/internal/contract/sdlrules"
)

type planeReference struct {
	Nodes     any               `json:"nodes"`
	Refs      []string          `json:"refs"`
	Families  map[string]string `json:"families"`
	Contracts map[string]string `json:"contracts"`
	Ambiguous []string          `json:"ambiguous"`
}

func readPlaneReference(t *testing.T) planeReference {
	t.Helper()
	data, err := os.ReadFile("testdata/observability-planes.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference planeReference
	if err := json.Unmarshal(data, &reference); err != nil {
		t.Fatal(err)
	}
	return reference
}

func TestEachCarrierHasOnePrimaryPlane(t *testing.T) {
	t.Parallel()
	reference := readPlaneReference(t)
	if len(reference.Contracts) != len(contractPlanes()) || len(reference.Families) != len(sdlrules.RuntimeFamilies()) {
		t.Fatal("the plane inventory changed")
	}
	for id, want := range reference.Contracts {
		if got, err := ContractPlane(id); err != nil || string(got) != want {
			t.Errorf("%s: plane = %q, %v; want %q", id, got, err, want)
		}
	}
	for family, want := range reference.Families {
		if got, err := RuntimeFamilyPlane(family); string(got) != want || (err == nil) != (want != "") {
			t.Errorf("%s: plane = %q, %v; want %q", family, got, err, want)
		}
	}
	if got, err := SDLSectionPlane("evidence_requirements"); err != nil || got != PlaneAuthoredRequirement {
		t.Errorf("section plane = %q, %v", got, err)
	}
}

func TestTextNeverDecidesAPlane(t *testing.T) {
	t.Parallel()
	for _, token := range append(readPlaneReference(t).Ambiguous, "", "some-unregistered-contract-v9") {
		for name, classify := range map[string]func(string) (ObservabilityPlane, error){"contract": ContractPlane, "section": SDLSectionPlane, "family": RuntimeFamilyPlane} {
			if plane, err := classify(token); err == nil {
				t.Errorf("%s %q has plane %s", name, token, plane)
			}
		}
	}
}

func TestSinglePrimaryPlaneRefusesZeroOrMultiple(t *testing.T) {
	t.Parallel()
	if got, err := SinglePrimaryPlane(PlaneCapturedEvidence, PlaneCapturedEvidence); err != nil || got != PlaneCapturedEvidence {
		t.Errorf("plane = %q, %v", got, err)
	}
	for _, planes := range [][]ObservabilityPlane{nil, {""}, {PlaneCapturedEvidence, PlaneDerivedAnalysis}} {
		if got, err := SinglePrimaryPlane(planes...); err == nil {
			t.Errorf("%v has plane %s", planes, got)
		}
	}
}

func TestScenarioObservabilityRefsMatchIndependentPython(t *testing.T) {
	t.Parallel()
	reference := readPlaneReference(t)
	if difference := cmp.Diff(reference.Refs, ScenarioObservabilityRefs(map[string]any{termNodes: reference.Nodes})); difference != "" {
		t.Fatal(difference)
	}
}

// The published annotation and the classifier must agree on each carrier.
func TestPublishedPlanesAgreeWithTheClassifier(t *testing.T) {
	t.Parallel()
	schemas := os.DirFS("../../../../contracts/schemas")
	files, err := fs.Glob(schemas, "*/*.json")
	if err != nil {
		t.Fatal(err)
	}
	published := 0
	for _, file := range files {
		data, err := fs.ReadFile(schemas, file)
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Plane string `json:"x-raes-plane"`
		}
		if err := json.Unmarshal(data, &schema); err != nil {
			t.Fatal(err)
		}
		if schema.Plane == "" {
			continue
		}
		published++
		id := strings.TrimSuffix(path.Base(file), ".json")
		if got, err := ContractPlane(id); err != nil || string(got) != schema.Plane {
			t.Errorf("%s publishes %q; the classifier has %q, %v", id, schema.Plane, got, err)
		}
	}
	if published != 7 {
		t.Errorf("published plane annotations = %d; want 7", published)
	}
}
