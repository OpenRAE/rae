package parity

import (
	"encoding/json"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

// The corpus records the portable contract check through the semantic
// conformance command. This test compares the library check, not the command.
func TestContractCheckMatchesSemanticConformanceCorpus(t *testing.T) {
	checker, err := conformanceChecker()
	if err != nil {
		t.Fatal(err)
	}
	source := os.DirFS("testdata")
	const directory = "cases/cli/semantic-conformance"
	entries, err := fs.ReadDir(source, directory)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, entry := range entries {
		c, err := loadCase(source, directory+"/"+entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		id := portableAdmissionID(c.Args)
		recorded := recordedContractCheck(t, c)
		if id == "sdl-yaml/v1" || len(recorded.Diagnostics) > 0 && strings.HasPrefix(recorded.Diagnostics[0][0], "json.") {
			continue
		}
		t.Run(c.Name, func(t *testing.T) { recorded.compare(t, checker, id, singleInput(t, c)) })
		checked++
	}
	if checked == 0 {
		t.Fatal("no recorded contract checks")
	}
}

// contractCheck is the recorded strength and the diagnostic codes and
// addresses of one semantic conformance case.
type contractCheck struct {
	Strength    string
	Diagnostics [][2]string
}

// compare checks the library contract check and validation strength
// against the recorded command result.
func (recorded contractCheck) compare(t *testing.T, checker *conformance.Checker, id string, data []byte) {
	t.Helper()
	diagnostics, err := checker.CheckContract(id, data, nil)
	if err != nil {
		t.Fatalf("CheckContract(%q) error = %v", id, err)
	}
	got := [][2]string{}
	for _, item := range diagnostics {
		got = append(got, [2]string{item.Code, item.Address})
	}
	if diff := cmp.Diff(recorded.Diagnostics, got); diff != "" {
		t.Errorf("CheckContract(%q) diagnostics mismatch (-want +got):\n%s", id, diff)
	}
	if strength := conformance.ValidationStrength(id); strength != recorded.Strength {
		t.Errorf("ValidationStrength(%q) = %q, want %q", id, strength, recorded.Strength)
	}
}

func recordedContractCheck(t *testing.T, c Case) contractCheck {
	t.Helper()
	var recorded struct {
		Stdout struct {
			Strength    string `json:"validation_strength"`
			Diagnostics []struct {
				Code    string `json:"code"`
				Address string `json:"address"`
			} `json:"diagnostics"`
		} `json:"stdout"`
	}
	if err := json.Unmarshal(c.Result, &recorded); err != nil {
		t.Fatal(err)
	}
	result := contractCheck{Strength: recorded.Stdout.Strength, Diagnostics: [][2]string{}}
	for _, item := range recorded.Stdout.Diagnostics {
		result.Diagnostics = append(result.Diagnostics, [2]string{item.Code, item.Address})
	}
	return result
}

// singleInput returns the one recorded input file of a case.
func singleInput(t *testing.T, c Case) []byte {
	t.Helper()
	if len(c.Files) != 1 {
		t.Fatalf("case has %d inputs, want 1", len(c.Files))
	}
	for _, data := range c.Files {
		return data
	}
	return nil
}
