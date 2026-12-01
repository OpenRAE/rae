package evidence

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

type recordedNecessityCase struct {
	ID                 string        `json:"case_id"`
	Claim              recordedClaim `json:"claim"`
	CandidateRef       string        `json:"candidate_ref"`
	OutcomeProposition string        `json:"outcome_proposition_address"`
	OutcomeAssertion   string        `json:"outcome_assertion_address"`
	Baseline           World         `json:"baseline_world"`
	Counterfactual     World         `json:"counterfactual_world"`
	Intervention       string        `json:"intervention_kind"`
	InterventionRef    string        `json:"intervention_ref"`
	InterventionVer    string        `json:"intervention_version"`
	InterventionDigest string        `json:"intervention_digest"`
	CriterionID        string        `json:"criterion_id"`
	CriterionVersion   string        `json:"criterion_version"`
	Matching           struct {
		ID        string   `json:"policy_id"`
		Version   string   `json:"policy_version"`
		HeldFixed []string `json:"held_fixed_dimensions"`
		Permitted []string `json:"permitted_difference_refs"`
	} `json:"matching_policy"`
	Capabilities []string        `json:"required_capability_refs"`
	Authority    recordedBinding `json:"verification_authority"`
	InputDigest  string          `json:"input_digest"`
}

type recordedNecessityEvidence struct {
	CaseDigest          string             `json:"case_digest"`
	BaselineWorld       string             `json:"baseline_world_id"`
	BaselineRun         string             `json:"baseline_run_ref"`
	BaselineTruth       recordedTruth      `json:"baseline_truth"`
	CounterfactualWorld string             `json:"counterfactual_world_id"`
	CounterfactualRun   string             `json:"counterfactual_run_ref"`
	CounterfactualTruth recordedTruth      `json:"counterfactual_truth"`
	Intervention        Disposition        `json:"intervention_disposition"`
	InterventionRefs    []string           `json:"intervention_evidence_refs"`
	Matching            Disposition        `json:"matching_disposition"`
	Unmatched           []string           `json:"unmatched_dimension_refs"`
	Cleanup             Disposition        `json:"cleanup_disposition"`
	CleanupRefs         []string           `json:"cleanup_evidence_refs"`
	Residual            []string           `json:"residual_state"`
	Binding             recordedBinding    `json:"verification_binding"`
	Identities          []recordedIdentity `json:"verification_identities"`
}

func necessityVector(t *testing.T, checker *conformance.Checker, v comparisonVector) recordedResult {
	t.Helper()
	var recorded recordedNecessityCase
	decodeVector(t, v.Case, &recorded)
	var evidence recordedNecessityEvidence
	decodeVector(t, v.Evidence, &evidence)
	result := CompareNecessity(checker, recorded.necessityCase(), evidence.evidence(v.Authentic), v.Capabilities)
	got := pairs(result.EvidenceRefs, diagnosticPairs(result.Diagnostics))
	got.Outcome, got.CaseDigest = string(result.Outcome), result.CaseDigest
	return got
}

func (recorded recordedNecessityCase) necessityCase() NecessityCase {
	return NecessityCase{
		ID: recorded.ID, Claim: recorded.Claim.claim(), CandidateRef: recorded.CandidateRef, OutcomeProposition: recorded.OutcomeProposition,
		OutcomeAssertion: recorded.OutcomeAssertion, Baseline: recorded.Baseline, Counterfactual: recorded.Counterfactual,
		Intervention: InterventionKind(recorded.Intervention), InterventionRef: recorded.InterventionRef, InterventionVersion: recorded.InterventionVer,
		InterventionDigest: recorded.InterventionDigest, CriterionID: recorded.CriterionID, CriterionVersion: recorded.CriterionVersion,
		Matching:             MatchingPolicy{recorded.Matching.ID, recorded.Matching.Version, recorded.Matching.HeldFixed, recorded.Matching.Permitted},
		RequiredCapabilities: recorded.Capabilities, Authority: recorded.Authority.binding(), InputDigest: recorded.InputDigest,
	}
}

func (evidence recordedNecessityEvidence) evidence(sealed bool) NecessityEvidence {
	return NecessityEvidence{
		sealed: sealed, caseDigest: evidence.CaseDigest, baselineWorld: evidence.BaselineWorld, baselineRun: evidence.BaselineRun,
		counterfactualWorld: evidence.CounterfactualWorld, counterfactualRun: evidence.CounterfactualRun,
		baselineTruth: evidence.BaselineTruth.truth(), counterfactualTruth: evidence.CounterfactualTruth.truth(),
		intervention: evidence.Intervention, matching: evidence.Matching, cleanup: evidence.Cleanup,
		interventionRefs: evidence.InterventionRefs, cleanupRefs: evidence.CleanupRefs, unmatched: evidence.Unmatched, residual: evidence.Residual,
		binding: evidence.Binding.binding(), identities: identities(evidence.Identities),
	}
}
