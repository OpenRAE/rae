package evidence

import (
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

func (r RepeatabilityRecords) validate() error {
	return firstError(
		recordHeader(r.Variation.ID, r.Variation.Version, r.Variation.EvidenceRefs), requireText(r.Variation.PolicyID), requireText(r.Variation.PolicyVersion),
		requireUnique(r.Variation.PairRunRefs), requireUnique(r.Variation.ObservedVariations),
		recordHeader(r.Reset.ID, r.Reset.Version, r.Reset.EvidenceRefs), requireUnique(r.Reset.PairRunRefs),
		recordHeader(r.Cleanup.ID, r.Cleanup.Version, r.Cleanup.EvidenceRefs), requireText(r.Cleanup.SubjectRef), requireUnique(r.Cleanup.ResidualState),
	)
}

func (r RepeatabilityRecords) digests() ([]RecordIdentity, error) {
	payloads := []map[string]any{
		{fieldRecordKind: "VariationVerificationRecord", fieldRecordID: r.Variation.ID, fieldRecordVersion: r.Variation.Version, fieldPairRunRefs: list(r.Variation.PairRunRefs), fieldPolicyID: r.Variation.PolicyID, fieldPolicyVersion: r.Variation.PolicyVersion, "observed_variation_refs": list(r.Variation.ObservedVariations), fieldEvidenceRecordRefs: list(r.Variation.EvidenceRefs)},
		{fieldRecordKind: "ResetVerificationRecord", fieldRecordID: r.Reset.ID, fieldRecordVersion: r.Reset.Version, fieldPairRunRefs: list(r.Reset.PairRunRefs), fieldEvidenceRecordRefs: list(r.Reset.EvidenceRefs)},
		{fieldRecordKind: "CleanupVerificationRecord", fieldRecordID: r.Cleanup.ID, fieldRecordVersion: r.Cleanup.Version, fieldSubjectRef: r.Cleanup.SubjectRef, "residual_state": list(r.Cleanup.ResidualState), fieldEvidenceRecordRefs: list(r.Cleanup.EvidenceRefs)},
	}
	headers := [][2]string{{r.Variation.ID, r.Variation.Version}, {r.Reset.ID, r.Reset.Version}, {r.Cleanup.ID, r.Cleanup.Version}}
	identities := make([]RecordIdentity, 0, len(payloads))
	for index, payload := range payloads {
		value, err := jcsDigest(payload)
		if err != nil {
			return nil, err
		}
		identities = append(identities, RecordIdentity{RecordID: headers[index][0], RecordVersion: headers[index][1], RecordDigest: value})
	}
	return identities, nil
}

// AssembleRepeatability invokes the admitted validator and assembles
// evidence after every join passes. A failed join, a validator that the case
// does not admit or invalid validator output is an InvalidInput fault.
func AssembleRepeatability(checker *conformance.Checker, c RepeatabilityCase, baseline, repetition RepetitionRun, records []validation.Value, verification RepeatabilityRecords, validator RepeatabilityValidator) (RepeatabilityEvidence, error) {
	verification = verification.clone()
	if err := firstError(c.Validate(), verification.validate()); err != nil {
		return RepeatabilityEvidence{}, err
	}
	if baseline.RepetitionID != c.Baseline.ID || repetition.RepetitionID != c.Repetition.ID {
		return RepeatabilityEvidence{}, invalid()
	}
	baseRun, err := checkRun(checker, baseline.Run, side{c.Baseline.RunRef, c.Baseline.RunDigest, c.Baseline.SubjectRef, c.Baseline.SubjectDigest})
	if err != nil {
		return RepeatabilityEvidence{}, err
	}
	repeatRun, err := checkRun(checker, repetition.Run, side{c.Repetition.RunRef, c.Repetition.RunDigest, c.Repetition.SubjectRef, c.Repetition.SubjectDigest})
	if err != nil {
		return RepeatabilityEvidence{}, err
	}
	binding := validator.Binding()
	if binding != c.Authority {
		return RepeatabilityEvidence{}, invalid()
	}
	index, err := evidenceIndex(records)
	if err != nil {
		return RepeatabilityEvidence{}, err
	}
	evidence := RepeatabilityEvidence{sealed: true, baselineArtifact: c.Baseline.ArtifactRef, repetitionArt: c.Repetition.ArtifactRef, binding: binding}
	projector := projector{validator: validator, c: c, records: records, index: index}
	if evidence.baseline, err = projector.project("baseline", baseline.Run.Run, c.Baseline.RunRef, baseRun); err != nil {
		return RepeatabilityEvidence{}, err
	}
	if evidence.repetition, err = projector.project("repetition", repetition.Run.Run, c.Repetition.RunRef, repeatRun); err != nil {
		return RepeatabilityEvidence{}, err
	}
	if err = repeatabilityJoins(c, verification, index, baseRun, repeatRun); err != nil {
		return RepeatabilityEvidence{}, err
	}
	if err = evidence.verify(validator, c, verification, records); err != nil {
		return RepeatabilityEvidence{}, err
	}
	if evidence.caseDigest, err = c.Digest(); err != nil {
		return RepeatabilityEvidence{}, err
	}
	return evidence, nil
}

// repeatabilityJoins binds the verification records to the admitted pair,
// policy and subject, and resolves their evidence through the pair.
func repeatabilityJoins(c RepeatabilityCase, verification RepeatabilityRecords, index map[string]recordView, baseRun, repeatRun runView) error {
	pair := []string{c.Baseline.RunRef, c.Repetition.RunRef}
	if verification.Variation.PolicyID != c.Variation.ID || verification.Variation.PolicyVersion != c.Variation.Version || !sameSet(verification.Variation.PairRunRefs, pair) ||
		!sameSet(verification.Reset.PairRunRefs, pair) || verification.Cleanup.SubjectRef != c.SubjectRef {
		return invalid()
	}
	return firstError(resolve(verification.Variation.EvidenceRefs, index, baseRun, repeatRun), resolve(verification.Reset.EvidenceRefs, index, baseRun, repeatRun),
		resolve(verification.Cleanup.EvidenceRefs, index, baseRun, repeatRun))
}

// verify invokes the validator for each verification record and records the
// dispositions, the record identities and the unpermitted variations.
func (e *RepeatabilityEvidence) verify(validator RepeatabilityValidator, c RepeatabilityCase, verification RepeatabilityRecords, records []validation.Value) error {
	var err error
	clone := verification.clone()
	if e.variation, err = validator.VerifyVariation(c, clone.Variation, records); err != nil {
		return invalid()
	}
	if e.reset, err = validator.VerifyReset(c, clone.Reset, records); err != nil {
		return invalid()
	}
	e.cleanup, err = validator.VerifyCleanup(c, clone.Cleanup, records)
	if err != nil || !e.variation.valid() || !e.reset.valid() || !e.cleanup.valid() {
		return invalid()
	}
	if len(uniqueRefs([]string{verification.Variation.ID, verification.Reset.ID, verification.Cleanup.ID})) != 3 {
		return invalid()
	}
	if e.identities, err = verification.digests(); err != nil {
		return err
	}
	bind(e.identities, e.binding)
	e.unmatched = []string{}
	for _, observed := range verification.Variation.ObservedVariations {
		if !slices.Contains(c.Variation.Permitted, observed) {
			e.unmatched = append(e.unmatched, observed)
		}
	}
	slices.Sort(e.unmatched)
	e.resetRefs, e.cleanupRefs, e.residual = verification.Reset.EvidenceRefs, verification.Cleanup.EvidenceRefs, verification.Cleanup.ResidualState
	return nil
}

// projector derives the projection of each run of one assembly.
type projector struct {
	validator RepeatabilityValidator
	c         RepeatabilityCase
	records   []validation.Value
	index     map[string]recordView
}

// project derives one run's projection, requires it to identify the run and
// resolves its evidence through that run.
func (p projector) project(role string, run validation.Value, runRef string, view runView) (Projection, error) {
	projection, err := p.validator.ProjectOutcome(role, p.c, run, p.records)
	if err != nil || projection.validate() != nil || projection.RunRef != runRef {
		return Projection{}, invalid()
	}
	projection.EvidenceRefs = slices.Clone(projection.EvidenceRefs)
	return projection, resolve(projection.EvidenceRefs, p.index, view)
}

// clone returns records that share no slice with the caller.
func (r RepeatabilityRecords) clone() RepeatabilityRecords {
	r.Variation.PairRunRefs = slices.Clone(r.Variation.PairRunRefs)
	r.Variation.ObservedVariations = slices.Clone(r.Variation.ObservedVariations)
	r.Variation.EvidenceRefs = slices.Clone(r.Variation.EvidenceRefs)
	r.Reset.PairRunRefs = slices.Clone(r.Reset.PairRunRefs)
	r.Reset.EvidenceRefs = slices.Clone(r.Reset.EvidenceRefs)
	r.Cleanup.ResidualState = slices.Clone(r.Cleanup.ResidualState)
	r.Cleanup.EvidenceRefs = slices.Clone(r.Cleanup.EvidenceRefs)
	return r
}

func sameSet(values, expected []string) bool {
	for _, value := range values {
		if !slices.Contains(expected, value) {
			return false
		}
	}
	for _, value := range expected {
		if !slices.Contains(values, value) {
			return false
		}
	}
	return true
}

// CompareRepeatability evaluates one admitted finite baseline-to-repetition
// comparison. A failed admission rule makes the outcome unsupported.
func CompareRepeatability(checker *conformance.Checker, c RepeatabilityCase, e RepeatabilityEvidence, capabilities []string) RepeatabilityResult {
	const address = "/conformance/repeatability-comparison"
	result := RepeatabilityResult{
		CaseID: c.ID, SubjectRef: c.SubjectRef, Claim: c.Claim, BaselineArtifact: c.Baseline.ArtifactRef, RepetitionArtifact: c.Repetition.ArtifactRef,
		BaselineRun: c.Baseline.RunRef, RepetitionRun: c.Repetition.RunRef, Identities: slices.Clone(e.identities),
		EvidenceRefs: uniqueRefs(e.baseline.EvidenceRefs, e.repetition.EvidenceRefs, e.resetRefs, e.cleanupRefs),
	}
	result.CaseDigest, _ = c.Digest()
	if code, message := repeatabilityAdmission(checker, c, e, result.CaseDigest, capabilities); code != "" {
		result.Outcome, result.Diagnostics = RepeatabilityUnsupported, []diagnostic.Diagnostic{newDiagnostic(code, address, message)}
		return result
	}
	result.Outcome, result.Diagnostics = repeatabilityDisposition(address, e)
	return result
}

func repeatabilityAdmission(checker *conformance.Checker, c RepeatabilityCase, e RepeatabilityEvidence, caseDigest string, capabilities []string) (string, string) {
	if !e.sealed {
		return "conformance.repeatability-evidence-unauthenticated", "The comparison evidence was not produced by the trusted repeatability assembler."
	}
	if e.caseDigest != caseDigest {
		return "conformance.repeatability-case-evidence-mismatch", "The assembled evidence does not belong to the admitted comparison case."
	}
	terms := claimTerms{technique: "repeatability", relations: []string{RepeatabilityRelation}, left: c.Baseline.ArtifactRef, right: c.Repetition.ArtifactRef,
		projection: &[2]string{c.ProjectionRef, c.ProjectionRevision}, criterion: [2]string{c.CriterionID, c.CriterionVersion}, supported: [2]string{"canonical-projection-equality", "1.0.0"}}
	if code, message := claimProblem(checker, c.Claim, terms); code != "" {
		return code, message
	}
	if missingCapability(c.RequiredCapabilities, capabilities) {
		return "conformance.repeatability-capability-unsupported", "The comparator does not have every capability required by the admitted case."
	}
	if e.baselineArtifact != c.Baseline.ArtifactRef || e.repetitionArt != c.Repetition.ArtifactRef || e.baseline.RunRef != c.Baseline.RunRef || e.repetition.RunRef != c.Repetition.RunRef {
		return "conformance.repeatability-pair-evidence-mismatch", "The evidence does not project exactly the admitted baseline and repetition."
	}
	if !bindingMatches(c.Authority, e.binding, e.identities) {
		return "conformance.repeatability-verification-authority-mismatch", "The verification identities do not match the authority admitted by the case."
	}
	return "", ""
}

func repeatabilityDisposition(address string, e RepeatabilityEvidence) (RepeatabilityOutcome, []diagnostic.Diagnostic) {
	one := func(outcome RepeatabilityOutcome, code, message string) (RepeatabilityOutcome, []diagnostic.Diagnostic) {
		return outcome, []diagnostic.Diagnostic{newDiagnostic(code, address, message)}
	}
	outcomes := []string{e.baseline.Outcome, e.repetition.Outcome}
	if slices.Contains(outcomes, ProjectionUnsupported) {
		return one(RepeatabilityUnsupported, "conformance.repeatability-outcome-unsupported", "At least one projected outcome is unsupported by the admitted apparatus.")
	}
	if slices.Contains(outcomes, ProjectionIndeterminate) {
		return one(RepeatabilityInconclusive, "conformance.repeatability-outcome-inconclusive", "At least one projected outcome is indeterminate.")
	}
	if slices.Contains([]Disposition{e.variation, e.reset, e.cleanup}, Unsupported) {
		return one(RepeatabilityUnsupported, "conformance.repeatability-verification-unsupported", "At least one required verification fact is unsupported by the admitted validator.")
	}
	gates := []diagnostic.Diagnostic{}
	if e.variation != Verified || len(e.unmatched) > 0 {
		gates = append(gates, newDiagnostic("conformance.repeatability-variation-unverified", address, "The pair does not satisfy the declared variation policy."))
	}
	if e.reset != Verified || len(e.resetRefs) == 0 {
		gates = append(gates, newDiagnostic("conformance.repeatability-reset-unverified", address, "Reset and isolation between runs were not independently verified."))
	}
	if e.cleanup != Verified || len(e.cleanupRefs) == 0 {
		gates = append(gates, newDiagnostic("conformance.repeatability-cleanup-unverified", address, "Reset and cleanup were not independently verified."))
	}
	if len(e.residual) > 0 {
		gates = append(gates, newDiagnostic("conformance.repeatability-residual-state", address, "The comparison left residual owned state."))
	}
	if len(gates) > 0 {
		return RepeatabilityInconclusive, gates
	}
	if e.baseline.ProjectedDigest != e.repetition.ProjectedDigest {
		return RepeatabilityDivergent, nil
	}
	return RepeatabilityConsistent, nil
}
