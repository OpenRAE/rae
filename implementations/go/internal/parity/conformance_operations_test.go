package parity

import (
	"encoding/json"
	"testing"
)

// The processor runner refuses unknown, incomplete and malformed arguments
// with the usage status, and accepts each supported option.
func TestConformanceProcessorArguments(t *testing.T) {
	refused := [][]string{
		{"conformance"},
		{"conformance", "backend"},
		{"other", "processor"},
		{"conformance", "processor", "--feature"},
		{"conformance", "processor", "--format", "yaml"},
		{"conformance", "processor", "--manifest", "absent.json"},
		{"conformance", "processor", "--unknown", "x"},
	}
	for _, args := range refused {
		if _, _, _, valid := conformanceProcessorArguments(Case{Args: args}); valid {
			t.Errorf("processor arguments %v were accepted", args)
		}
	}
	request, text, manifest, valid := conformanceProcessorArguments(Case{Args: []string{"conformance", "processor", "--feature", "compilation", "--format", "text"}})
	if !valid || !text || manifest || len(request.Features) != 1 {
		t.Errorf("processor arguments: valid %v, text %v, manifest %v, features %v", valid, text, manifest, request.Features)
	}
	result, err := conformanceProcessorRunner()(t.Context(), Case{Args: []string{"conformance", "backend"}})
	if err != nil || !exitStatus(t, result, 2) {
		t.Errorf("processor runner: result %s, error %v", result, err)
	}
}

// The backend runner refuses unknown, incomplete, malformed and unsafe
// arguments with the usage status, and accepts each supported option.
func TestConformanceBackendArguments(t *testing.T) {
	refused := [][]string{
		{"conformance", "processor"},
		{"conformance", "backend", "--profile"},
		{"conformance", "backend", "--format", "yaml", "--fixtures-root", "f", "--profiles-root", "p"},
		{"conformance", "backend", "--unknown", "x"},
		{"conformance", "backend", "--fixtures-root", "../f", "--profiles-root", "p"},
	}
	for _, args := range refused {
		if _, _, _, valid := conformanceBackendArguments(Case{Args: args}); valid {
			t.Errorf("backend arguments %v were accepted", args)
		}
	}
	selection, roots, text, valid := conformanceBackendArguments(Case{Args: []string{"conformance", "backend", "--profile", "minimal", "--fixtures-root", "f", "--profiles-root", "p", "--format", "text"}})
	if !valid || !text || selection.Profile != "minimal" || roots != [2]string{"f", "p"} {
		t.Errorf("backend arguments: valid %v, text %v, profile %q, roots %v", valid, text, selection.Profile, roots)
	}
	result, err := conformanceBackendRunner()(t.Context(), Case{Args: []string{"conformance", "processor"}})
	if err != nil || !exitStatus(t, result, 2) {
		t.Errorf("backend runner: result %s, error %v", result, err)
	}
}

func exitStatus(t *testing.T, result json.RawMessage, want int) bool {
	t.Helper()
	var envelope struct {
		ExitCode int `json:"exit_code"`
	}
	if err := json.Unmarshal(result, &envelope); err != nil {
		t.Fatal(err)
	}
	return envelope.ExitCode == want
}

// A case setup creates its directories; a malformed setup is an error.
func TestCaseTreeCreatesSetupDirectories(t *testing.T) {
	tree, err := caseTree(Case{Files: map[string][]byte{"setup.json": []byte(`{"directories": ["fixtures/x"]}`), "a.json": []byte("{}")}})
	if err != nil || tree["fixtures/x"] == nil || tree["a.json"] == nil || tree["setup.json"] != nil {
		t.Errorf("caseTree() = %v, %v", tree, err)
	}
	if _, err := caseTree(Case{Files: map[string][]byte{"setup.json": []byte("{")}}); err == nil {
		t.Error("caseTree() accepted a malformed setup")
	}
}
