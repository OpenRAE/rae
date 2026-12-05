package evidence

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
)

// The reference recorded the input fields of each case and whether it
// admitted the case; see testdata/reference_evidence.py. An untyped case, or
// one whose fields do not fit the Go types, is one that Go callers cannot
// build, and the reference must also refuse it.
func TestCaseValidationMatchesRecordedVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/case-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []struct {
		Kind     string          `json:"kind"`
		Case     json.RawMessage `json:"case"`
		Typed    bool            `json:"typed"`
		Accepted bool            `json:"accepted"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for index, v := range vectors {
		t.Run(v.Kind+"/"+strconv.Itoa(index), func(t *testing.T) {
			validate, typed := caseValidation(v.Kind, v.Case)
			if !typed || !v.Typed {
				if v.Accepted {
					t.Fatal("the reference admitted a case that Go types cannot hold")
				}
				return
			}
			if err := validate(); (err == nil) != v.Accepted {
				t.Errorf("Validate() error = %v, reference accepted = %v", err, v.Accepted)
			}
		})
	}
}

// caseValidation decodes a recorded case and returns its Validate method. It
// reports false when the fields do not fit the Go types.
func caseValidation(kind string, raw json.RawMessage) (func() error, bool) {
	switch kind {
	case "necessity":
		var recorded recordedNecessityCase
		if json.Unmarshal(raw, &recorded) != nil {
			return nil, false
		}
		return recorded.necessityCase().Validate, true
	case "repeatability":
		var recorded recordedRepeatabilityCase
		if json.Unmarshal(raw, &recorded) != nil {
			return nil, false
		}
		return recorded.repeatabilityCase().Validate, true
	default:
		var recorded recordedProbeCase
		if json.Unmarshal(raw, &recorded) != nil {
			return nil, false
		}
		return recorded.probeCase().Validate, true
	}
}
