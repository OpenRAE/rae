package evidence

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

type recordedRepeatabilityCase struct {
	ID                 string        `json:"case_id"`
	Claim              recordedClaim `json:"claim"`
	SubjectRef         string        `json:"subject_ref"`
	Baseline           Repetition    `json:"baseline"`
	Repetition         Repetition    `json:"repetition"`
	ProjectionRef      string        `json:"observation_projection_ref"`
	ProjectionRevision string        `json:"observation_projection_revision"`
	CriterionID        string        `json:"criterion_id"`
	CriterionVersion   string        `json:"criterion_version"`
	Variation          struct {
		ID        string   `json:"policy_id"`
		Version   string   `json:"policy_version"`
		HeldFixed []string `json:"held_fixed_dimensions"`
		Permitted []string `json:"permitted_variation_refs"`
	} `json:"variation_policy"`
	Capabilities []string        `json:"required_capability_refs"`
	Authority    recordedBinding `json:"verification_authority"`
}

type recordedProjection struct {
	RunRef       string   `json:"run_ref"`
	Outcome      string   `json:"outcome"`
	Digest       *string  `json:"projected_digest"`
	EvidenceRefs []string `json:"evidence_refs"`
}

func (p recordedProjection) projection() Projection {
	return Projection{p.RunRef, p.Outcome, deref(p.Digest), p.EvidenceRefs}
}

type recordedRepeatabilityEvidence struct {
	CaseDigest         string             `json:"case_digest"`
	BaselineArtifact   string             `json:"baseline_artifact_ref"`
	Baseline           recordedProjection `json:"baseline_projection"`
	RepetitionArtifact string             `json:"repetition_artifact_ref"`
	Repetition         recordedProjection `json:"repetition_projection"`
	Variation          Disposition        `json:"variation_disposition"`
	Unmatched          []string           `json:"unmatched_dimension_refs"`
	Reset              Disposition        `json:"reset_disposition"`
	ResetRefs          []string           `json:"reset_evidence_refs"`
	Cleanup            Disposition        `json:"cleanup_disposition"`
	CleanupRefs        []string           `json:"cleanup_evidence_refs"`
	Residual           []string           `json:"residual_state"`
	Binding            recordedBinding    `json:"verification_binding"`
	Identities         []recordedIdentity `json:"verification_identities"`
}

func repeatabilityVector(t *testing.T, checker *conformance.Checker, v comparisonVector) recordedResult {
	t.Helper()
	var recorded recordedRepeatabilityCase
	decodeVector(t, v.Case, &recorded)
	var evidence recordedRepeatabilityEvidence
	decodeVector(t, v.Evidence, &evidence)
	result := CompareRepeatability(checker, recorded.repeatabilityCase(), evidence.evidence(v.Authentic), v.Capabilities)
	got := pairs(result.EvidenceRefs, diagnosticPairs(result.Diagnostics))
	got.Outcome, got.CaseDigest = string(result.Outcome), result.CaseDigest
	return got
}

func (recorded recordedRepeatabilityCase) repeatabilityCase() RepeatabilityCase {
	return RepeatabilityCase{
		ID: recorded.ID, Claim: recorded.Claim.claim(), SubjectRef: recorded.SubjectRef, Baseline: recorded.Baseline, Repetition: recorded.Repetition,
		ProjectionRef: recorded.ProjectionRef, ProjectionRevision: recorded.ProjectionRevision, CriterionID: recorded.CriterionID, CriterionVersion: recorded.CriterionVersion,
		Variation:            VariationPolicy{recorded.Variation.ID, recorded.Variation.Version, recorded.Variation.HeldFixed, recorded.Variation.Permitted},
		RequiredCapabilities: recorded.Capabilities, Authority: recorded.Authority.binding(),
	}
}

func (evidence recordedRepeatabilityEvidence) evidence(sealed bool) RepeatabilityEvidence {
	return RepeatabilityEvidence{
		sealed: sealed, caseDigest: evidence.CaseDigest, baselineArtifact: evidence.BaselineArtifact, repetitionArt: evidence.RepetitionArtifact,
		baseline: evidence.Baseline.projection(), repetition: evidence.Repetition.projection(), variation: evidence.Variation, reset: evidence.Reset,
		cleanup: evidence.Cleanup, unmatched: evidence.Unmatched, resetRefs: evidence.ResetRefs, cleanupRefs: evidence.CleanupRefs, residual: evidence.Residual,
		binding: evidence.Binding.binding(), identities: identities(evidence.Identities),
	}
}

func diagnosticPairs(items []diagnostic.Diagnostic) [][2]string {
	result := [][2]string{}
	for _, item := range items {
		result = append(result, [2]string{item.Code, item.Address})
	}
	return result
}
