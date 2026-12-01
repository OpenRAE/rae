package runtimestate

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const behaviorStage = "runtime.snapshot.participant-behavior-history"

type vector struct {
	Contract    string          `json:"contract"`
	Name        string          `json:"name"`
	Payload     json.RawMessage `json:"payload"`
	Diagnostics [][2]string     `json:"diagnostics"`
}

// The reference recorded each vector from a schema-valid document; see
// testdata/reference_vectors.py.
func TestRecordedVectors(t *testing.T) {
	raw := gunzipFile(t, os.DirFS("testdata"), "vectors.json.gz")
	var vectors []vector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			got := checkVector(t, v)
			want := [][2]string{}
			for _, item := range v.Diagnostics {
				// The processor owns the participant behavior stage; the
				// conformance semantic test covers it. The shared-state rule
				// owns behavior shared-state references.
				if !strings.HasPrefix(item[1], behaviorStage) || strings.HasSuffix(item[1], ".shared_state_refs") {
					want = append(want, item)
				}
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("diagnostics mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func checkVector(t *testing.T, v vector) [][2]string {
	t.Helper()
	got := [][2]string{}
	switch v.Contract {
	case "runtime-snapshot-v1":
		got = snapshotPairs(t, v.Payload)
	case "evaluation-result-envelope-v1":
		if CheckEvaluationResult(v.Payload) != nil {
			got = append(got, [2]string{"conformance.semantic-invalid", v.Contract})
		}
	case "workflow-result-envelope-v1":
		if CheckWorkflowResult(v.Payload) != nil {
			got = append(got, [2]string{"conformance.semantic-invalid", v.Contract})
		}
	case "participant-episode-state-envelope-v1":
		if CheckEpisodeState(v.Payload) != nil {
			got = append(got, [2]string{"conformance.semantic-invalid", v.Contract})
		}
	default:
		t.Fatalf("no check for %s", v.Contract)
	}
	return got
}

// snapshotPairs composes the rule families in the reference order, without
// the participant behavior stage that the processor owns.
func snapshotPairs(t *testing.T, data []byte) [][2]string {
	t.Helper()
	s, err := ParseSnapshot(data)
	if err != nil {
		t.Fatal(err)
	}
	wrap := func(findings []Finding) [][2]string {
		pairs := [][2]string{}
		for _, finding := range findings {
			pairs = append(pairs, [2]string{"conformance.semantic-invalid", finding.Address})
		}
		return pairs
	}
	if findings := s.AutonomousStateFindings(); len(findings) > 0 {
		return wrap(findings)
	}
	if findings := s.AutonomousRuntimeFindings(); len(findings) > 0 {
		return wrap(findings)
	}
	pairs := [][2]string{}
	for _, item := range append(s.WorkflowDiagnostics(), s.EvaluationDiagnostics()...) {
		pairs = append(pairs, [2]string{item.Code, item.Address})
	}
	for _, findings := range [][]Finding{s.EpisodeFindings(), s.ClosureFindings(), s.SharedStateFindings(), s.ConcurrencyFindings(), s.InformationFindings(nil)} {
		pairs = append(pairs, wrap(findings)...)
	}
	return pairs
}
