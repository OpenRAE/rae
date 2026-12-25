package admission

import (
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/concept"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const (
	projectionContract   = "semantic-projection-report-v1"
	disclosureContract   = "validation-basis-disclosure-v1"
	transformationReport = "artifact-transformation-report-v1"
	predicateAdmitted    = "admitted"

	factSatisfied    = "satisfied"
	factNotSatisfied = "not-satisfied"

	fieldPredicateID      = "predicate_id"
	fieldProducerContract = "producer_contract_id"
)

// EvidenceAuthority resolves one evidence reference at the exact evidence
// boundary. The host supplies it; request data never does. A zero Value
// reports a reference that does not resolve.
type EvidenceAuthority func(evidenceRef string, boundary Fragment) (validation.Value, error)

// SemanticFact is one native result that a fixed owner adapter admitted. Only
// the Adapt functions make a fact that ProjectSemanticConcepts accepts.
type SemanticFact struct {
	predicate, producer, outcome string
	subject                      concept.Subject
	owner                        map[string]any
	resultID, resultDigest       string
	evidence                     []string
	boundaryDigest               string
}

// AdaptDeclaredFact adapts one native declaration. The declaration artifact is
// its own evidence.
func AdaptDeclaredFact(subject concept.Subject) (SemanticFact, error) {
	if subject.OwningContractID != termSdlAuthoringInputV1 {
		return SemanticFact{}, invalid()
	}
	return SemanticFact{
		predicate: assuranceDeclared, producer: subject.OwningContractID, outcome: factSatisfied, subject: subject,
		resultID: subject.CanonicalRef, resultDigest: subject.ArtifactDigest, evidence: []string{subject.ArtifactDigest},
	}, nil
}

// AdaptAdmittedFact adapts an admitted validation-basis disclosure whose
// validation gates all passed. It does not widen the disclosure.
func AdaptAdmittedFact(subject concept.Subject, disclosure validation.Value) (SemanticFact, error) {
	document, err := defaultedValue(disclosure, disclosureContract)
	if err != nil {
		return SemanticFact{}, err
	}
	return admittedFact(subject, document)
}

func admittedFact(subject concept.Subject, document map[string]any) (SemanticFact, error) {
	digest, err := jsonDigest(document)
	if err != nil {
		return SemanticFact{}, err
	}
	owner := at(document, "disclosure")
	reference := stringAt(owner, "subject_ref", "ref_id")
	exact := concept.Subject{SubjectKind: stringAt(owner, "subject_kind"), OwningContractID: disclosureContract, LifecyclePhase: subject.LifecyclePhase, CanonicalRef: reference, ArtifactDigest: digest}
	failed := func(gate any) bool { return stringAt(gate, messageOutcome) != statusPassed }
	if subject != exact || slices.ContainsFunc(array(at(owner, "gate_results")), failed) {
		return SemanticFact{}, invalid()
	}
	return SemanticFact{
		predicate: predicateAdmitted, producer: disclosureContract, outcome: factSatisfied, subject: subject, owner: document,
		resultID: stringAt(owner, termProfileID) + ":" + reference, resultDigest: digest, evidence: []string{digest},
	}, nil
}

// AdaptObservedFact adapts an observed proposition result and its resolved
// evidence at one exact evidence boundary.
func AdaptObservedFact(subject concept.Subject, result validation.Value, boundary Fragment, authority EvidenceAuthority) (SemanticFact, error) {
	document, err := defaultedValue(result, termPropositionTruthResultV1)
	if err != nil {
		return SemanticFact{}, err
	}
	return observedFact(subject, document, boundary, authority)
}

func observedFact(subject concept.Subject, result map[string]any, boundary Fragment, authority EvidenceAuthority) (SemanticFact, error) {
	evidence, err := newEvidenceBoundary(boundary, authority)
	if err != nil {
		return SemanticFact{}, err
	}
	digest, err := jsonDigest(result)
	if err != nil {
		return SemanticFact{}, err
	}
	exact := concept.Subject{SubjectKind: "proposition-truth-result", OwningContractID: termPropositionTruthResultV1, LifecyclePhase: subject.LifecyclePhase, CanonicalRef: stringAt(result, "result_id"), ArtifactDigest: digest}
	if subject != exact || !evidence.observes(result) {
		return SemanticFact{}, invalid()
	}
	outcome, known := map[string]string{"true": factSatisfied, termFalse: factNotSatisfied, statusUnknown: statusUnknown, "unsupported": "unsupported"}[stringAt(result, "proposition_outcome")]
	if !known {
		return SemanticFact{}, invalid()
	}
	records, err := evidence.resolve(stringsOf(result["evidence_refs"]), false)
	if err != nil {
		return SemanticFact{}, err
	}
	if probe := result["probe_binding"]; probe != nil && !records.cite(stringAt(probe, fieldArtifactDigest)) {
		return SemanticFact{}, invalid()
	}
	if decided := outcome == factSatisfied || outcome == factNotSatisfied; decided && len(records.digests) == 0 {
		return SemanticFact{}, invalid()
	}
	return SemanticFact{
		predicate: basisObserved, producer: termPropositionTruthResultV1, outcome: outcome, subject: subject, owner: result,
		resultID: exact.CanonicalRef, resultDigest: digest, evidence: records.digests, boundaryDigest: evidence.digest,
	}, nil
}

// AdaptVerifiedFact adapts a successful report of the governed predicate
// verifier. A report without evidence never makes a verified fact.
func AdaptVerifiedFact(subject concept.Subject, report, boundary, profile Fragment, authority EvidenceAuthority) (SemanticFact, error) {
	document, err := defaultedFragment(report, ArtifactTransformationReport, transformationDefinition())
	if err != nil {
		return SemanticFact{}, err
	}
	governed, err := defaultedFragment(profile, SemanticPredicateProfile, projectionDefinition(modelPredicateProfile))
	if err != nil {
		return SemanticFact{}, err
	}
	return verifiedFact(subject, document, stringAt(governed, termProfileDigest), boundary, authority)
}

func verifiedFact(subject concept.Subject, report map[string]any, profileDigest string, boundary Fragment, authority EvidenceAuthority) (SemanticFact, error) {
	references := stringsOf(at(report, fieldPreservation, "evidence_digests"))
	governed := stringAt(report, "operation_profile") == "verify-semantic-predicate/v1" &&
		stringAt(report, fieldPreservation, "profile") == "semantic-predicate-witness/v1" &&
		stringAt(report, fieldPolicyDigest) == profileDigest &&
		stringAt(report, fieldStatus) == outcomeSuccess &&
		stringAt(report, fieldPreservation, messageOutcome) == statusVerified && len(references) > 0
	joined := stringAt(report, fieldSourceDigest) == subject.ArtifactDigest && set(at(report, "affected_identities"))[subject.CanonicalRef]
	if !governed || !joined {
		return SemanticFact{}, invalid()
	}
	digest, err := jsonDigest(report)
	if err != nil {
		return SemanticFact{}, err
	}
	evidence, err := newEvidenceBoundary(boundary, authority)
	if err != nil {
		return SemanticFact{}, err
	}
	records, err := evidence.resolve(references, true)
	if err != nil {
		return SemanticFact{}, err
	}
	return SemanticFact{
		predicate: statusVerified, producer: transformationReport, outcome: factSatisfied, subject: subject, owner: report,
		resultID: stringAt(report, "operation_profile") + ":" + stringAt(report, "derivation_digest"), resultDigest: digest,
		evidence: records.digests, boundaryDigest: evidence.digest,
	}, nil
}

// readapted runs the fixed owner adapter again with the authorities of the
// projection. A fact from another boundary or authority is refused.
func (f SemanticFact) readapted(frame projectionInput) error {
	var again SemanticFact
	var err error
	switch f.predicate {
	case assuranceDeclared:
		again, err = AdaptDeclaredFact(f.subject)
	case predicateAdmitted:
		again, err = admittedFact(f.subject, f.owner)
	case basisObserved:
		again, err = observedFact(f.subject, f.owner, frame.boundary, frame.request.Evidence)
	case statusVerified:
		again, err = verifiedFact(f.subject, f.owner, stringAt(frame.frame, fieldPredicateProfile, termProfileDigest), frame.boundary, frame.request.Evidence)
	default:
		return invalid()
	}
	if err != nil {
		return err
	}
	return require(again.resultDigest == f.resultDigest && again.boundaryDigest == f.boundaryDigest && slices.Equal(again.evidence, f.evidence))
}

// evidenceBoundary joins one exact evidence boundary to its authority.
type evidenceBoundary struct {
	fragment  Fragment
	document  map[string]any
	digest    string
	authority EvidenceAuthority
}

type resolvedEvidence struct {
	digests []string
	records []map[string]any
}

func newEvidenceBoundary(boundary Fragment, authority EvidenceAuthority) (evidenceBoundary, error) {
	document, err := defaultedFragment(boundary, SemanticEvidenceBoundary, projectionDefinition(modelEvidenceBoundary))
	if err != nil {
		return evidenceBoundary{}, err
	}
	if authority == nil {
		return evidenceBoundary{}, invalid()
	}
	digest, err := jsonDigest(document)
	return evidenceBoundary{fragment: boundary, document: document, digest: digest, authority: authority}, err
}

// observes reports whether the result was evaluated on observed state at the
// exact cut, time domain and clock of the boundary.
func (b evidenceBoundary) observes(result map[string]any) bool {
	temporal := result["temporal_context"]
	return stringAt(result, "evaluation_basis") == basisObservedState && temporal != nil &&
		stringAt(temporal, "boundary_ref") == stringAt(b.document, fieldEvaluationCut) &&
		matchingFields(temporal, b.document, "time_domain", "clock_authority")
}

// resolve reads each record once and returns the records in digest order.
func (b evidenceBoundary) resolve(references []string, digestAddressed bool) (resolvedEvidence, error) {
	records := map[string]map[string]any{}
	for _, reference := range references {
		record, digest, err := b.record(reference, digestAddressed)
		if err != nil {
			return resolvedEvidence{}, err
		}
		if records[digest] != nil {
			return resolvedEvidence{}, invalid()
		}
		records[digest] = record
	}
	resolved := resolvedEvidence{digests: slices.Sorted(maps.Keys(records))}
	for _, digest := range resolved.digests {
		resolved.records = append(resolved.records, records[digest])
	}
	return resolved, nil
}

func (b evidenceBoundary) record(reference string, digestAddressed bool) (map[string]any, string, error) {
	value, err := b.ask(reference)
	if err != nil {
		return nil, "", err
	}
	record, err := evidenceRecord(value)
	if err != nil {
		return nil, "", err
	}
	digest, err := jsonDigest(record)
	if err != nil {
		return nil, "", err
	}
	actual := stringAt(record, "evidence_record_id")
	if digestAddressed {
		actual = digest
	}
	if actual != reference || stringAt(record, "capture_window_ref") != stringAt(b.document, fieldEvaluationCut) || stringAt(record, "redaction_state") == "withheld" {
		return nil, "", invalid()
	}
	return record, digest, nil
}

// evidenceRecord returns the serialized view of an admitted evidence record.
func evidenceRecord(value validation.Value) (map[string]any, error) {
	if value.ContractID() != termExperimentEvidenceRecordV1 {
		return nil, invalid()
	}
	owner, err := packagedAdmission()
	if err != nil {
		return nil, err
	}
	data, err := ExperimentProjection(owner, value)
	if err != nil {
		return nil, err
	}
	var record map[string]any
	if decodeExact(data, &record) != nil {
		return nil, invalid()
	}
	return record, nil
}

// ask isolates the host authority. Its error detail and its panics do not
// leave this call.
func (b evidenceBoundary) ask(reference string) (value validation.Value, err error) {
	defer func() {
		if recover() != nil {
			value, err = validation.Value{}, evidenceAuthorityFailed()
		}
	}()
	value, err = b.authority(reference, b.fragment)
	if err != nil {
		return validation.Value{}, evidenceAuthorityFailed()
	}
	return value, nil
}

func evidenceAuthorityFailed() error {
	return fault.New(fault.Operational, "semantic-projection-evidence-failed", nil)
}

// cite reports whether a record names the source digest.
func (r resolvedEvidence) cite(digest string) bool {
	return slices.ContainsFunc(r.records, func(record map[string]any) bool {
		return slices.ContainsFunc(array(record["source_refs"]), func(source any) bool { return stringAt(source, "ref_digest") == digest })
	})
}

// defaultedValue returns the serialized view of an admitted document.
func defaultedValue(input validation.Value, contract string) (map[string]any, error) {
	if input.ContractID() != contract {
		return nil, invalid()
	}
	owner, err := packagedAdmission()
	if err != nil {
		return nil, err
	}
	var document any
	if decodeExact(input.JSON(), &document) != nil {
		return nil, invalid()
	}
	view, err := owner.defaulted(contract, document)
	return object(view), err
}
