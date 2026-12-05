package conformance

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

// The reference recorded each time claim; see testdata/reference_time.py.
type timeVector struct {
	Manifest     json.RawMessage `json:"manifest"`
	Declaration  json.RawMessage `json:"declaration"`
	RuntimeState json.RawMessage `json:"runtime_state"`
	Provenance   json.RawMessage `json:"provenance"`
	RunID        *string         `json:"run_id"`
	Diagnostics  [][2]string     `json:"diagnostics"`
}

func TestTimeModelMatchesRecordedVectors(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("testdata/time-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var vectors []timeVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for index, v := range vectors {
		t.Run(strconv.Itoa(index), func(t *testing.T) {
			got := [][2]string{}
			for _, item := range checker.CheckTimeModel(v.manifest(t), admitted(t, checker, "time-model-v1", v.Declaration), v.evidence(t, checker)) {
				got = append(got, [2]string{item.Code, item.Address})
			}
			want := v.Diagnostics
			if want == nil {
				want = [][2]string{}
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("CheckTimeModel() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func (v timeVector) manifest(t *testing.T) binding.BackendManifestV2 {
	t.Helper()
	var manifest binding.BackendManifestV2
	if err := json.Unmarshal(v.Manifest, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest
}

// evidence admits the recorded runtime state and provenance when present.
func (v timeVector) evidence(t *testing.T, checker *Checker) TimeEvidence {
	t.Helper()
	evidence := TimeEvidence{RunID: v.RunID}
	if string(v.RuntimeState) != "null" {
		state := admitted(t, checker, "time-runtime-state-v1", v.RuntimeState)
		evidence.RuntimeState = &state
	}
	if string(v.Provenance) != "null" {
		provenance := admitted(t, checker, "realized-time-model-v1", v.Provenance)
		evidence.Provenance = &provenance
	}
	return evidence
}

func admitted(t *testing.T, checker *Checker, id string, data []byte) validation.Value {
	t.Helper()
	value, err := checker.admission.Validate(id, data, payloadLimits(), nil)
	if err != nil {
		t.Fatalf("Validate(%s) error = %v", id, err)
	}
	return value
}
