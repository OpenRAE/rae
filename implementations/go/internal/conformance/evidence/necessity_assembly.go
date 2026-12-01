package evidence

import (
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

func recordHeader(id, version string, refs []string) error {
	return firstError(requireText(id), requireText(version), requireEntries(refs))
}

func (r InterventionRecord) validate() error {
	return firstError(recordHeader(r.ID, r.Version, r.EvidenceRefs), requireText(r.WorldID), requireText(r.RunRef), requireText(r.InterventionRef), requireText(r.InterventionVer))
}

func (r MatchingRecord) validate() error {
	return firstError(recordHeader(r.ID, r.Version, r.EvidenceRefs), requireText(r.BaselineWorld), requireText(r.BaselineRun), requireText(r.CounterfactualWorld),
		requireText(r.CounterfactualRun), requireText(r.PolicyID), requireText(r.PolicyVersion), requireUnique(r.ObservedDifferences))
}

func (r CleanupRecord) validate() error {
	return firstError(recordHeader(r.ID, r.Version, r.EvidenceRefs), requireText(r.WorldID), requireText(r.RunRef), requireText(r.SubjectRef), requireUnique(r.ResidualState))
}

func (r NecessityRecords) digests() ([]RecordIdentity, error) {
	payloads := []map[string]any{
		{fieldRecordKind: "InterventionVerificationRecord", fieldRecordID: r.Intervention.ID, fieldRecordVersion: r.Intervention.Version, fieldWorldID: r.Intervention.WorldID, fieldRunRef: r.Intervention.RunRef, "intervention_ref": r.Intervention.InterventionRef, "intervention_version": r.Intervention.InterventionVer, fieldEvidenceRecordRefs: list(r.Intervention.EvidenceRefs)},
		{fieldRecordKind: "MatchingVerificationRecord", fieldRecordID: r.Matching.ID, fieldRecordVersion: r.Matching.Version, "baseline_world_id": r.Matching.BaselineWorld, "baseline_run_ref": r.Matching.BaselineRun, "counterfactual_world_id": r.Matching.CounterfactualWorld, "counterfactual_run_ref": r.Matching.CounterfactualRun, fieldPolicyID: r.Matching.PolicyID, fieldPolicyVersion: r.Matching.PolicyVersion, "observed_difference_refs": list(r.Matching.ObservedDifferences), fieldEvidenceRecordRefs: list(r.Matching.EvidenceRefs)},
		{fieldRecordKind: "CleanupVerificationRecord", fieldRecordID: r.Cleanup.ID, fieldRecordVersion: r.Cleanup.Version, fieldWorldID: r.Cleanup.WorldID, fieldRunRef: r.Cleanup.RunRef, fieldSubjectRef: r.Cleanup.SubjectRef, "residual_state": list(r.Cleanup.ResidualState), fieldEvidenceRecordRefs: list(r.Cleanup.EvidenceRefs)},
	}
	headers := [][2]string{{r.Intervention.ID, r.Intervention.Version}, {r.Matching.ID, r.Matching.Version}, {r.Cleanup.ID, r.Cleanup.Version}}
	identities := make([]RecordIdentity, 0, len(payloads))
	for index, payload := range payloads {
		value, err := sortedDigest(payload)
		if err != nil {
			return nil, err
		}
		identities = append(identities, RecordIdentity{RecordID: headers[index][0], RecordVersion: headers[index][1], RecordDigest: value})
	}
	return identities, nil
}

// NecessityRuns are the baseline and counterfactual task and run inputs.
type NecessityRuns struct{ Baseline, Counterfactual Run }

// AssembleNecessity invokes the admitted validator and assembles evidence
// after every join passes. A failed join, a validator that the case does not
// admit or invalid validator output is an InvalidInput fault.
func AssembleNecessity(checker *conformance.Checker, c NecessityCase, runs NecessityRuns, records []validation.Value, verification NecessityRecords, validator NecessityValidator) (NecessityEvidence, error) {
	verification = verification.clone()
	if err := firstError(c.Validate(), verification.Intervention.validate(), verification.Matching.validate(), verification.Cleanup.validate()); err != nil {
		return NecessityEvidence{}, err
	}
	baseline, err := checkRun(checker, runs.Baseline, side{c.Baseline.RunRef, c.Baseline.RunDigest, c.Baseline.SubjectRef, c.Baseline.SubjectDigest})
	if err != nil {
		return NecessityEvidence{}, err
	}
	counterfactual, err := checkRun(checker, runs.Counterfactual, side{c.Counterfactual.RunRef, c.Counterfactual.RunDigest, c.Counterfactual.SubjectRef, c.Counterfactual.SubjectDigest})
	if err != nil {
		return NecessityEvidence{}, err
	}
	binding := validator.Binding()
	if binding != c.Authority {
		return NecessityEvidence{}, invalid()
	}
	index, err := evidenceIndex(records)
	if err != nil {
		return NecessityEvidence{}, err
	}
	evidence := NecessityEvidence{
		sealed: true, baselineWorld: c.Baseline.ID, baselineRun: c.Baseline.RunRef, counterfactualWorld: c.Counterfactual.ID, counterfactualRun: c.Counterfactual.RunRef, binding: binding,
	}
	if err = evidence.deriveTruths(validator, c, runs, records); err != nil {
		return NecessityEvidence{}, err
	}
	if err = firstError(resolve(evidence.baselineTruth.EvidenceRefs, index, baseline), resolve(evidence.counterfactualTruth.EvidenceRefs, index, counterfactual), necessityJoins(c, verification),
		resolve(verification.Intervention.EvidenceRefs, index, counterfactual), resolve(verification.Matching.EvidenceRefs, index, counterfactual),
		resolve(verification.Cleanup.EvidenceRefs, index, counterfactual)); err != nil {
		return NecessityEvidence{}, err
	}
	if err = evidence.verify(validator, c, verification, records); err != nil {
		return NecessityEvidence{}, err
	}
	if evidence.caseDigest, err = c.Digest(); err != nil {
		return NecessityEvidence{}, err
	}
	return evidence, nil
}

// deriveTruths invokes the validator for the baseline and counterfactual
// proposition truth.
func (e *NecessityEvidence) deriveTruths(validator NecessityValidator, c NecessityCase, runs NecessityRuns, records []validation.Value) error {
	var err error
	if e.baselineTruth, err = validator.DeriveTruth("baseline", c, runs.Baseline.Run, records); err != nil {
		return invalid()
	}
	e.baselineTruth.EvidenceRefs = slices.Clone(e.baselineTruth.EvidenceRefs)
	e.counterfactualTruth, err = validator.DeriveTruth("counterfactual", c, runs.Counterfactual.Run, records)
	if err != nil || !e.baselineTruth.valid() || !e.counterfactualTruth.valid() {
		return invalid()
	}
	e.counterfactualTruth.EvidenceRefs = slices.Clone(e.counterfactualTruth.EvidenceRefs)
	return nil
}

// verify invokes the validator for each verification record and records the
// dispositions, the record identities and the unmatched dimensions.
func (e *NecessityEvidence) verify(validator NecessityValidator, c NecessityCase, verification NecessityRecords, records []validation.Value) error {
	var err error
	clone := verification.clone()
	e.intervention, err = validator.VerifyIntervention(c, clone.Intervention, records)
	if err != nil || !e.intervention.valid() {
		return invalid()
	}
	e.matching, err = validator.VerifyMatching(c, clone.Matching, records)
	if err != nil || !e.matching.valid() {
		return invalid()
	}
	e.cleanup, err = validator.VerifyCleanup(c, clone.Cleanup, records)
	if err != nil || !e.cleanup.valid() {
		return invalid()
	}
	if len(uniqueRefs([]string{verification.Intervention.ID, verification.Matching.ID, verification.Cleanup.ID})) != 3 {
		return invalid()
	}
	if e.identities, err = verification.digests(); err != nil {
		return err
	}
	bind(e.identities, e.binding)
	e.interventionRefs, e.cleanupRefs = verification.Intervention.EvidenceRefs, verification.Cleanup.EvidenceRefs
	e.unmatched, e.residual = symmetricDifference(verification.Matching.ObservedDifferences, c.Matching.Permitted), verification.Cleanup.ResidualState
	return nil
}

// clone returns records that share no slice with the caller.
func (r NecessityRecords) clone() NecessityRecords {
	r.Intervention.EvidenceRefs = slices.Clone(r.Intervention.EvidenceRefs)
	r.Matching.ObservedDifferences = slices.Clone(r.Matching.ObservedDifferences)
	r.Matching.EvidenceRefs = slices.Clone(r.Matching.EvidenceRefs)
	r.Cleanup.ResidualState = slices.Clone(r.Cleanup.ResidualState)
	r.Cleanup.EvidenceRefs = slices.Clone(r.Cleanup.EvidenceRefs)
	return r
}

// necessityJoins binds each verification record to the admitted worlds,
// intervention, policy and subject.
func necessityJoins(c NecessityCase, r NecessityRecords) error {
	joins := [][2]string{
		{r.Intervention.WorldID, c.Counterfactual.ID}, {r.Intervention.RunRef, c.Counterfactual.RunRef},
		{r.Intervention.InterventionRef, c.InterventionRef}, {r.Intervention.InterventionVer, c.InterventionVersion},
		{r.Matching.BaselineWorld, c.Baseline.ID}, {r.Matching.BaselineRun, c.Baseline.RunRef},
		{r.Matching.CounterfactualWorld, c.Counterfactual.ID}, {r.Matching.CounterfactualRun, c.Counterfactual.RunRef},
		{r.Matching.PolicyID, c.Matching.ID}, {r.Matching.PolicyVersion, c.Matching.Version},
		{r.Cleanup.WorldID, c.Counterfactual.ID}, {r.Cleanup.RunRef, c.Counterfactual.RunRef}, {r.Cleanup.SubjectRef, c.Counterfactual.SubjectRef},
	}
	for _, join := range joins {
		if join[0] != join[1] {
			return invalid()
		}
	}
	return nil
}

// symmetricDifference returns the sorted values in exactly one of the lists.
func symmetricDifference(left, right []string) []string {
	result := []string{}
	for _, value := range left {
		if !slices.Contains(right, value) && !slices.Contains(result, value) {
			result = append(result, value)
		}
	}
	for _, value := range right {
		if !slices.Contains(left, value) && !slices.Contains(result, value) {
			result = append(result, value)
		}
	}
	slices.Sort(result)
	return result
}
