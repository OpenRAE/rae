package provider

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestNewInjectClaimBindsAuthoritativeRevision(t *testing.T) {
	var candidate operationRecord
	if err := json.Unmarshal([]byte(`{"state":"running"}`), &candidate.data.Status); err != nil {
		t.Fatal(err)
	}
	candidate.data.Inject = new(binding.InjectOccurrenceV1)
	if err := json.Unmarshal([]byte(`{"store_revision":"41"}`), candidate.data.Inject); err != nil {
		t.Fatal(err)
	}
	if err := ValidateNewClaim(candidate, ClaimState{Snapshot: SnapshotState{Revision: 42}}, ClaimOptions{}); !errors.Is(err, ErrStaleBaseSnapshot) {
		t.Fatalf("admission returned %v, want stale snapshot refusal", err)
	}
}
