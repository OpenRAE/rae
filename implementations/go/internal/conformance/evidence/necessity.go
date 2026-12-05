package evidence

import (
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

// NecessityRelation is the relation of a bounded but-for necessity claim.
const NecessityRelation = "bounded-but-for-necessity"

// InterventionKind names how the counterfactual world removes the candidate.
type InterventionKind string

// The intervention kinds.
const (
	InterventionRemove  InterventionKind = "remove"
	InterventionDisable InterventionKind = "disable"
	InterventionReplace InterventionKind = "replace"
	InterventionBlock   InterventionKind = "block"
)

// NecessityOutcome is the decision of one necessity comparison.
type NecessityOutcome string

// The necessity outcomes.
const (
	NecessitySupported    NecessityOutcome = "supported"
	NecessityRefuted      NecessityOutcome = "refuted"
	NecessityInconclusive NecessityOutcome = "inconclusive"
	NecessityUnsupported  NecessityOutcome = "unsupported"
)

// World is the identity of one admitted experiment world and its run.
type World struct {
	ID                 string `json:"world_id"`
	RunRef             string `json:"run_ref"`
	RunDigest          string `json:"run_digest"`
	SubjectRef         string `json:"subject_ref"`
	SubjectDigest      string `json:"subject_digest"`
	FamilyRef          string `json:"family_ref"`
	BaselineLineageRef string `json:"baseline_lineage_ref"`
}

func (w World) validate() error {
	return firstError(requireText(w.ID), requireText(w.RunRef), requireText(w.SubjectRef), requireText(w.FamilyRef),
		requireText(w.BaselineLineageRef), requireDigest(w.RunDigest), requireDigest(w.SubjectDigest))
}

// MatchingPolicy names the held-fixed dimensions and the admitted
// difference of two worlds.
type MatchingPolicy struct {
	ID, Version          string
	HeldFixed, Permitted []string
}

// NecessityCase is the trusted input to one binary but-for comparison.
type NecessityCase struct {
	ID                                   string
	Claim                                conformance.Claim
	CandidateRef                         string
	OutcomeProposition, OutcomeAssertion string
	Baseline, Counterfactual             World
	Intervention                         InterventionKind
	InterventionRef, InterventionVersion string
	InterventionDigest                   string
	CriterionID, CriterionVersion        string
	Matching                             MatchingPolicy
	RequiredCapabilities                 []string
	Authority                            Binding
	InputDigest                          string
}

// Validate checks the case fields and the world join: distinct worlds and
// runs of one family and lineage, with the candidate as the permitted
// difference.
func (c NecessityCase) Validate() error {
	if err := firstError(requireText(c.ID), requireText(c.CandidateRef), requireText(c.OutcomeProposition), requireText(c.OutcomeAssertion),
		requireText(c.InterventionRef), requireText(c.InterventionVersion), requireText(c.CriterionID), requireText(c.CriterionVersion),
		c.Baseline.validate(), c.Counterfactual.validate(), c.Authority.Validate(), requireDigest(c.InterventionDigest), requireDigest(c.InputDigest),
		requireText(c.Matching.ID), requireText(c.Matching.Version), requireEntries(c.Matching.HeldFixed), requireEntries(c.Matching.Permitted),
		requireEntries(c.RequiredCapabilities)); err != nil {
		return err
	}
	if !slices.Contains([]InterventionKind{InterventionRemove, InterventionDisable, InterventionReplace, InterventionBlock}, c.Intervention) {
		return invalid()
	}
	if c.Baseline.ID == c.Counterfactual.ID || c.Baseline.RunRef == c.Counterfactual.RunRef || c.Baseline.FamilyRef != c.Counterfactual.FamilyRef || c.Baseline.BaselineLineageRef != c.Counterfactual.BaselineLineageRef {
		return invalid()
	}
	if !slices.Contains(c.Matching.Permitted, c.CandidateRef) {
		return invalid()
	}
	return nil
}

// Digest returns the identity of every comparison join input.
func (c NecessityCase) Digest() (string, error) {
	return sortedDigest(map[string]any{
		fieldCaseID: c.ID, fieldClaim: c.Claim, "candidate_ref": c.CandidateRef,
		"outcome_proposition_address": c.OutcomeProposition, "outcome_assertion_address": c.OutcomeAssertion,
		"baseline_world": c.Baseline, "counterfactual_world": c.Counterfactual, "intervention_kind": c.Intervention,
		"intervention_ref": c.InterventionRef, "intervention_version": c.InterventionVersion, "intervention_digest": c.InterventionDigest,
		"criterion_id": c.CriterionID, "criterion_version": c.CriterionVersion,
		"matching_policy":          map[string]any{fieldPolicyID: c.Matching.ID, fieldPolicyVersion: c.Matching.Version, "held_fixed_dimensions": list(c.Matching.HeldFixed), "permitted_difference_refs": list(c.Matching.Permitted)},
		"required_capability_refs": list(c.RequiredCapabilities), "verification_authority": c.Authority.fields(), "input_digest": c.InputDigest,
	})
}

// Truth is the proposition truth that the validator derives for one world.
type Truth struct {
	PropositionAddress, AssertionAddress string
	Outcome                              string
	EvidenceRefs                         []string
}

func (t Truth) valid() bool {
	return slices.Contains([]string{"true", "false", "unknown", "unsupported"}, t.Outcome) && t.PropositionAddress != "" && t.AssertionAddress != ""
}

// InterventionRecord holds the run-bound inputs from which the validator
// verifies the intervention.
type InterventionRecord struct {
	ID, Version, WorldID, RunRef     string
	InterventionRef, InterventionVer string
	EvidenceRefs                     []string
}

// MatchingRecord holds the run-bound inputs from which the validator
// verifies the world matching.
type MatchingRecord struct {
	ID, Version                                     string
	BaselineWorld, BaselineRun, CounterfactualWorld string
	CounterfactualRun, PolicyID, PolicyVersion      string
	ObservedDifferences, EvidenceRefs               []string
}

// CleanupRecord holds the run-bound inputs from which the validator
// verifies reset and cleanup.
type CleanupRecord struct {
	ID, Version, WorldID, RunRef, SubjectRef string
	ResidualState, EvidenceRefs              []string
}

// NecessityRecords are the three verification inputs of one comparison.
type NecessityRecords struct {
	Intervention InterventionRecord
	Matching     MatchingRecord
	Cleanup      CleanupRecord
}

// NecessityValidator is the host-owned adapter that the case's binding
// admits. It derives facts; it never returns a verdict.
type NecessityValidator interface {
	Binding() Binding
	DeriveTruth(role string, c NecessityCase, run validation.Value, records []validation.Value) (Truth, error)
	VerifyIntervention(c NecessityCase, record InterventionRecord, records []validation.Value) (Disposition, error)
	VerifyMatching(c NecessityCase, record MatchingRecord, records []validation.Value) (Disposition, error)
	VerifyCleanup(c NecessityCase, record CleanupRecord, records []validation.Value) (Disposition, error)
}

// NecessityEvidence is evidence that only AssembleNecessity can create. The
// zero value is unauthenticated.
type NecessityEvidence struct {
	sealed                                 bool
	caseDigest                             string
	baselineWorld, baselineRun             string
	counterfactualWorld, counterfactualRun string
	baselineTruth, counterfactualTruth     Truth
	intervention, matching, cleanup        Disposition
	interventionRefs, cleanupRefs          []string
	unmatched, residual                    []string
	binding                                Binding
	identities                             []RecordIdentity
}

// NecessityResult is a finite comparison result whose identities come only
// from the case.
type NecessityResult struct {
	CaseID, CaseDigest       string
	Claim                    conformance.Claim
	Baseline, Counterfactual World
	Outcome                  NecessityOutcome
	EvidenceRefs             []string
	Identities               []RecordIdentity
	Diagnostics              []diagnostic.Diagnostic
}

// Supported reports whether the comparison supports necessity.
func (r NecessityResult) Supported() bool { return r.Outcome == NecessitySupported }
