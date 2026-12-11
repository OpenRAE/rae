package governance

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSpecificationSelectedSourceIdentityIsNotAClaimOfFreshness(t *testing.T) {
	t.Parallel()
	base := strings.Repeat("a", 40)
	for _, spec := range []struct {
		name, profile, sourceBase string
		missing                   bool
		findings                  int
	}{
		{"recorded", "python-reference-source/v2", base, false, 0},
		{"unknown-profile", "other", base, false, 1},
		{"wrong-base-join", "python-reference-source/v2", strings.Repeat("b", 40), false, 1},
		{"missing", "", "", true, 2},
	} {
		t.Run(spec.name, func(t *testing.T) {
			snapshot := newMapping()
			snapshot.set("raes_revision", base)
			if !spec.missing {
				state := newMapping()
				state.set("profile", spec.profile)
				state.set("base_revision", spec.sourceBase)
				state.set("implementation_digest", strings.Repeat("c", 64))
				state.set("checkout_state", "modified")
				snapshot.set("source_state", state)
			}
			bundle := &specificationBundle{snapshot: snapshot, snapshotPath: "snapshot.json"}
			bundle.validateSourceIdentity()
			if len(bundle.findings) != spec.findings {
				raw, _ := json.Marshal(bundle.findings)
				t.Fatalf("got %s; want %d source findings", raw, spec.findings)
			}
			for _, row := range bundle.findings {
				if row.RuleID != "research-evidence-source-state" || row.Path == nil || *row.Path != "snapshot.json" {
					t.Fatalf("source finding has the wrong identity: %+v", row)
				}
			}
		})
	}
}
