package evidence

import (
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

// RepeatabilityRelation is the relation of a repeatability claim.
const RepeatabilityRelation = "canonical-artifact-identity"

// RepeatabilityOutcome is the decision of one repeatability comparison.
type RepeatabilityOutcome string

// The repeatability outcomes.
const (
	RepeatabilityConsistent   RepeatabilityOutcome = "consistent"
	RepeatabilityDivergent    RepeatabilityOutcome = "divergent"
	RepeatabilityInconclusive RepeatabilityOutcome = "inconclusive"
	RepeatabilityUnsupported  RepeatabilityOutcome = "unsupported"
)

// Projection outcomes of one side.
const (
	ProjectionDecided       = "decided"
	ProjectionIndeterminate = "indeterminate"
	ProjectionUnsupported   = "unsupported"
)

// Repetition is the identity of one admitted run and its projected artifact.
type Repetition struct {
	ID            string `json:"repetition_id"`
	RunRef        string `json:"run_ref"`
	RunDigest     string `json:"run_digest"`
	SubjectRef    string `json:"subject_ref"`
	SubjectDigest string `json:"subject_digest"`
	ArtifactRef   string `json:"projected_artifact_ref"`
}

func (r Repetition) validate() error {
	return firstError(requireText(r.ID), requireText(r.RunRef), requireText(r.SubjectRef), requireText(r.ArtifactRef), requireDigest(r.RunDigest), requireDigest(r.SubjectDigest))
}

// VariationPolicy names the held-fixed and the deliberately varied
// dimensions of a pair.
type VariationPolicy struct {
	ID, Version          string
	HeldFixed, Permitted []string
}

// RepeatabilityCase is the trusted input to one binary repeatability
// comparison.
type RepeatabilityCase struct {
	ID                                string
	Claim                             conformance.Claim
	SubjectRef                        string
	Baseline, Repetition              Repetition
	ProjectionRef, ProjectionRevision string
	CriterionID, CriterionVersion     string
	Variation                         VariationPolicy
	RequiredCapabilities              []string
	Authority                         Binding
}

// Validate checks the case fields and the pair: distinct runs and
// artifacts of the one subject, held fixed by digest.
func (c RepeatabilityCase) Validate() error {
	if err := firstError(requireText(c.ID), requireText(c.SubjectRef), requireText(c.ProjectionRef), requireText(c.ProjectionRevision),
		requireText(c.CriterionID), requireText(c.CriterionVersion), c.Baseline.validate(), c.Repetition.validate(), c.Authority.Validate(),
		requireText(c.Variation.ID), requireText(c.Variation.Version), requireEntries(c.Variation.HeldFixed), requireUnique(c.Variation.Permitted),
		requireEntries(c.RequiredCapabilities)); err != nil {
		return err
	}
	if c.Baseline.RunRef == c.Repetition.RunRef || c.Baseline.ArtifactRef == c.Repetition.ArtifactRef {
		return invalid()
	}
	if c.Baseline.SubjectRef != c.SubjectRef || c.Repetition.SubjectRef != c.SubjectRef || c.Baseline.SubjectDigest != c.Repetition.SubjectDigest {
		return invalid()
	}
	return nil
}

// Digest returns the JCS identity of every comparison join input.
func (c RepeatabilityCase) Digest() (string, error) {
	return jcsDigest(map[string]any{
		fieldCaseID: c.ID, fieldClaim: c.Claim, fieldSubjectRef: c.SubjectRef, "baseline": c.Baseline, "repetition": c.Repetition,
		"observation_projection_ref": c.ProjectionRef, "observation_projection_revision": c.ProjectionRevision,
		"criterion_id": c.CriterionID, "criterion_version": c.CriterionVersion,
		"variation_policy":         map[string]any{fieldPolicyID: c.Variation.ID, fieldPolicyVersion: c.Variation.Version, "held_fixed_dimensions": list(c.Variation.HeldFixed), "permitted_variation_refs": list(c.Variation.Permitted)},
		"required_capability_refs": list(c.RequiredCapabilities), "verification_authority": c.Authority.fields(),
	})
}

// Projection is one side's projected outcome. A decided projection carries
// the digest of its projected artifact and its run-bound evidence; an
// undecided projection carries no digest.
type Projection struct {
	RunRef, Outcome, ProjectedDigest string
	EvidenceRefs                     []string
}

func (p Projection) validate() error {
	if blank(p.RunRef) {
		return invalid()
	}
	if p.Outcome == ProjectionDecided {
		if requireDigest(p.ProjectedDigest) != nil || len(p.EvidenceRefs) == 0 {
			return invalid()
		}
		return nil
	}
	if p.Outcome != ProjectionIndeterminate && p.Outcome != ProjectionUnsupported || p.ProjectedDigest != "" {
		return invalid()
	}
	return nil
}

// VariationRecord holds the pair-bound inputs from which the validator
// verifies variation.
type VariationRecord struct {
	ID, Version, PolicyID, PolicyVersion          string
	PairRunRefs, ObservedVariations, EvidenceRefs []string
}

// ResetRecord holds the pair-bound inputs from which the validator verifies
// reset and isolation.
type ResetRecord struct {
	ID, Version               string
	PairRunRefs, EvidenceRefs []string
}

// RepetitionCleanupRecord holds the inputs from which the validator verifies
// cleanup of the subject.
type RepetitionCleanupRecord struct {
	ID, Version, SubjectRef     string
	ResidualState, EvidenceRefs []string
}

// RepeatabilityRecords are the three verification inputs of one comparison.
type RepeatabilityRecords struct {
	Variation VariationRecord
	Reset     ResetRecord
	Cleanup   RepetitionCleanupRecord
}

// RepetitionRun is one admitted run labelled by its repetition ID.
type RepetitionRun struct {
	Run

	RepetitionID string
}

// RepeatabilityValidator is the host-owned adapter that the case's binding
// admits. It derives facts; it never returns a verdict.
type RepeatabilityValidator interface {
	Binding() Binding
	ProjectOutcome(role string, c RepeatabilityCase, run validation.Value, records []validation.Value) (Projection, error)
	VerifyVariation(c RepeatabilityCase, record VariationRecord, records []validation.Value) (Disposition, error)
	VerifyReset(c RepeatabilityCase, record ResetRecord, records []validation.Value) (Disposition, error)
	VerifyCleanup(c RepeatabilityCase, record RepetitionCleanupRecord, records []validation.Value) (Disposition, error)
}

// RepeatabilityEvidence is evidence that only AssembleRepeatability can
// create. The zero value is unauthenticated.
type RepeatabilityEvidence struct {
	sealed                          bool
	caseDigest                      string
	baselineArtifact, repetitionArt string
	baseline, repetition            Projection
	variation, reset, cleanup       Disposition
	unmatched, resetRefs            []string
	cleanupRefs, residual           []string
	binding                         Binding
	identities                      []RecordIdentity
}

// RepeatabilityResult is a finite comparison result whose identities come
// only from the case.
type RepeatabilityResult struct {
	CaseID, CaseDigest, SubjectRef       string
	Claim                                conformance.Claim
	BaselineArtifact, RepetitionArtifact string
	BaselineRun, RepetitionRun           string
	Outcome                              RepeatabilityOutcome
	EvidenceRefs                         []string
	Identities                           []RecordIdentity
	Diagnostics                          []diagnostic.Diagnostic
}

// Consistent reports whether the pair is consistent.
func (r RepeatabilityResult) Consistent() bool { return r.Outcome == RepeatabilityConsistent }
