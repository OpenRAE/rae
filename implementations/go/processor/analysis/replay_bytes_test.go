package analysis

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestReplayBytesAdmitsStoredEvidenceAndRejectsTampering(t *testing.T) {
	raw := testGzip(t, readTestFile(t, "testdata/exploit-path.json.gz"))
	var corpus struct {
		Cases []analysisReference `json:"cases"`
	}
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	request := firstReplayReference(t, corpus.Cases)
	result, err := AnalyzeContext(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	evidence := testJSON(t, result.Document)
	if _, err = ReplayBytesContext(t.Context(), request, evidence); err != nil {
		t.Fatal(err)
	}
	tampered := testObject(t, evidence)
	tampered["outcome"] = "invented"
	if _, err = ReplayBytesContext(t.Context(), request, testJSON(t, tampered)); err == nil {
		t.Fatal("tampered evidence admitted")
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = ReplayBytesContext(cancelled, request, evidence); err == nil {
		t.Fatal("canceled replay admitted")
	}
	unknown := request
	unknown.Kind = "unknown"
	if _, err = ReplayBytesContext(t.Context(), unknown, evidence); err == nil {
		t.Fatal("unknown kind admitted")
	}
	malformed := []byte(`{"profile":1,"profile":2}`)
	if _, err = ReplayBytesContext(t.Context(), request, malformed); err == nil {
		t.Fatal("duplicate evidence member admitted")
	} else if category, ok := fault.CategoryOf(err); !ok || category != fault.EvidenceIntegrity {
		t.Fatalf("malformed evidence: %v", err)
	}
}

func firstReplayReference(t *testing.T, rows []analysisReference) Request {
	t.Helper()
	var request Request
	found := false
	for _, row := range rows {
		if row.ErrorType == "" {
			var err error
			request, err = row.request()
			if err != nil {
				t.Fatal(err)
			}
			found = true
			break
		}
	}
	if !found {
		t.Fatal("no independent valid reference")
	}
	return request
}
