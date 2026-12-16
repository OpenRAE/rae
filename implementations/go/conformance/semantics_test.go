package conformance

import (
	"encoding/json"
	"os"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// testChecker shares one checker: construction compiles the published schemas.
var testChecker = sync.OnceValues(func() (*Checker, error) { return NewChecker("12.0.0") }) //nolint:gochecknoglobals // Immutable test owner shared across tests.

type semanticVector struct {
	Contract    string          `json:"contract"`
	Name        string          `json:"name"`
	Payload     json.RawMessage `json:"payload"`
	Diagnostics [][2]string     `json:"diagnostics"`
}

// The reference recorded each vector from a schema-valid document; see
// testdata/reference_semantics.py and the runtime-state vector recorder.
func TestSemanticPhaseMatchesRecordedVectors(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	vectors := append(semanticVectors(t, "conformance/testdata/semantic-vectors.json.gz"), semanticVectors(t, "internal/contract/runtimestate/testdata/vectors.json.gz")...)
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			got := [][2]string{}
			for _, item := range checker.semanticDiagnostics(v.Contract, v.Payload) {
				got = append(got, [2]string{item.Code, item.Address})
			}
			if diff := cmp.Diff(v.Diagnostics, got); diff != "" {
				t.Errorf("semanticDiagnostics(%s) mismatch (-want +got):\n%s", v.Contract, diff)
			}
		})
	}
}

// semanticVectors reads recorded vectors relative to the Go module directory.
// A vector without a contract is a runtime snapshot.
func semanticVectors(t *testing.T, file string) []semanticVector {
	t.Helper()
	raw := gunzipFile(t, os.DirFS(".."), file)
	var vectors []semanticVector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}
	for index := range vectors {
		if vectors[index].Contract == "" {
			vectors[index].Contract = contractRuntimeSnapshot
		}
		if vectors[index].Diagnostics == nil {
			vectors[index].Diagnostics = [][2]string{}
		}
	}
	return vectors
}
