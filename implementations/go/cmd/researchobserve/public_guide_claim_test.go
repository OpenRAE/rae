package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

type publicGuideClaim struct {
	RelationID         string   `json:"relation_id"`
	QuantifierScope    string   `json:"quantifier_scope"`
	EvidenceScope      string   `json:"evidence_scope"`
	EvidenceBoundary   string   `json:"evidence_boundary"`
	AssuranceStatus    string   `json:"assurance_status"`
	ProjectionRef      string   `json:"observation_projection_ref"`
	ProjectionRevision string   `json:"observation_projection_revision"`
	EvidenceRefs       []string `json:"evidence_refs"`
	Limitations        []string `json:"limitations"`
	ExplicitNonClaims  []string `json:"explicit_non_claims"`
}

func publicGuideClaimDocument(t *testing.T) []byte {
	t.Helper()
	guide := claimObserverFixture(t, "docs/public/participant-control.md")
	pattern := regexp.MustCompile("(?s)<!-- participant-control-claim:start -->\\s*```json\\s*(.*?)\\s*```\\s*<!-- participant-control-claim:end -->")
	matches := pattern.FindAllSubmatch(guide, -1)
	if len(matches) != 1 {
		t.Fatalf("the guide has %d marked claims, want one", len(matches))
	}
	return matches[0][1]
}

func TestPublicParticipantControlClaimIsBounded(t *testing.T) {
	document := publicGuideClaimDocument(t)
	checkClaimObservation(t, "check-claim-binding", document, "")

	var claim publicGuideClaim
	if err := json.Unmarshal(document, &claim); err != nil {
		t.Fatal(err)
	}
	scope := []string{claim.RelationID, claim.QuantifierScope, claim.EvidenceScope, claim.AssuranceStatus, claim.ProjectionRef, claim.ProjectionRevision}
	want := []string{"bounded-probe-success", "finite-cases", "finite", "tested", "participant-policy-probe-projection", "rev1"}
	if diff := cmp.Diff(want, scope); diff != "" {
		t.Errorf("claim scope (-want +got):\n%s", diff)
	}
	for _, name := range []string{
		"denial", "withholding", "redaction", "governed declassification", "transformation",
		"participant-directed inject delivery", "unsupported-capability",
	} {
		if !strings.Contains(claim.EvidenceBoundary, name) {
			t.Errorf("the evidence boundary does not name %q", name)
		}
	}
	if len(claim.EvidenceRefs) == 0 || len(claim.Limitations) == 0 {
		t.Error("the claim has no evidence reference or no limitation")
	}
	nonclaims := strings.Join(claim.ExplicitNonClaims, "\n")
	for _, relation := range []string{"noninterference", "bisimulation"} {
		if !strings.Contains(nonclaims, relation) {
			t.Errorf("the claim does not exclude %s", relation)
		}
	}
}
