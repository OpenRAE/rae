package admission

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/concept"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const (
	modelProjectionFrame  = "SemanticProjectionFrameModel"
	modelEvidenceBoundary = "SemanticProjectionEvidenceBoundaryModel"
	modelPredicateProfile = "SemanticProjectionPredicateProfileModel"

	fieldPredicateProfile = "predicate_profile"
	fieldPreservation     = "preservation"
	fieldEvaluationCut    = "evaluation_cut_ref"
	fieldSubjectScope     = "subject_scope"
	fieldArtifactDigest   = "artifact_digest"
	fieldFrameDigest      = "frame_digest"
	fieldPredicateDigest  = "predicate_profile_digest"
	fieldSubjectKind      = "subject_kind"
	fieldConceptID        = "concept_id"
	fieldReasonCodes      = "reason_codes"
	fieldClassification   = "classification"
	fieldTransformations  = "transformations"
	fieldPosture          = "posture"
	fieldThreshold        = "threshold"
	postureApplicable     = "applicable"

	classificationGap       = "gap"
	classificationAmbiguous = "ambiguous"
)

func projectionDefinition(name string) [2]string { return def(projectionContract, name) }

func transformationDefinition() [2]string {
	return def("sdl-candidate-synthesis-record-v1", "ArtifactTransformationReportModel")
}

// projectionFragment applies a published projection definition and the local
// rules of its model to the defaulted view.
func projectionFragment(name string, rule func(any) error) fragmentCheck {
	return func(e *Validator, data []byte, limits ingress.Limits) error {
		location := projectionDefinition(name)
		if err := e.checkModelFragment(location[0], location[1], data, limits); err != nil {
			return err
		}
		view, err := e.low.DefaultedObjectFragment(location[0], location[1], data, limits)
		if err != nil {
			return err
		}
		return rule(view)
	}
}

// GovernedPredicateProfile returns one member of the closed registry of
// semantic projection predicate profiles.
//
//nolint:ireturn // The declared consumer API returns an opaque handle from its native owner.
func GovernedPredicateProfile(predicate string, allowApproximate, allowLossy bool) (Fragment, error) {
	producer, known := projectionProducers()[predicate]
	if !known {
		return nil, fragmentInvalid()
	}
	profile := map[string]any{
		fieldPredicateID: predicate, termProfileID: projectionProfileID(predicate, allowApproximate, allowLossy), "profile_version": "1",
		fieldProducerContract: producer, "adapter_id": predicate + "-owner-adapter", "adapter_version": "1",
		"allow_approximate_bindings": allowApproximate, "allow_lossy_bindings": allowLossy,
	}
	for axis, value := range projectionAxes(predicate) {
		profile[axis+"_axis"] = value
	}
	adapter, err := projectionAdapterDigest(profile)
	if err != nil {
		return nil, err
	}
	profile["adapter_digest"] = adapter
	if profile[termProfileDigest], err = jsonDigest(profile); err != nil {
		return nil, err
	}
	return packagedFragment(SemanticPredicateProfile, profile)
}

func packagedFragment(profile FragmentProfile, document any) (Fragment, error) { //nolint:ireturn // The planned interface keeps each admitted fragment opaque and sealed.
	owner, err := packagedAdmission()
	if err != nil {
		return nil, err
	}
	return AdmitFragment(owner, profile, document, relationLimits())
}

// DeclaredConfigurationCoordinate binds the configuration axis to the complete
// exact subject scope.
func DeclaredConfigurationCoordinate(subjects []concept.Subject) (map[string]any, error) {
	ordered := slices.SortedFunc(slices.Values(subjects), compareSubjects)
	rows := make([]any, 0, len(ordered))
	for _, subject := range ordered {
		rows = append(rows, subjectDocument(subject))
	}
	return projectionCoordinate("native-subject-configuration-scope/v1", "native-subject-artifact", map[string]any{"subjects": rows})
}

// ObservedStateCoordinate binds the state axis to every exact proposition
// result at one evaluation cut.
func ObservedStateCoordinate(results []validation.Value, evaluationCut string) (map[string]any, error) {
	documents := make([]map[string]any, 0, len(results))
	for _, result := range results {
		document, err := defaultedValue(result, termPropositionTruthResultV1)
		if err != nil {
			return nil, err
		}
		documents = append(documents, document)
	}
	return stateCoordinate(documents, evaluationCut)
}

func stateCoordinate(results []map[string]any, cut string) (map[string]any, error) {
	type keyed struct {
		digest   string
		document map[string]any
	}
	rows := make([]keyed, 0, len(results))
	for _, result := range results {
		digest, err := jsonDigest(result)
		if err != nil {
			return nil, err
		}
		rows = append(rows, keyed{digest, result})
	}
	slices.SortStableFunc(rows, func(x, y keyed) int { return cmp.Compare(x.digest, y.digest) })
	ordered := make([]any, 0, len(rows))
	for _, row := range rows {
		ordered = append(ordered, row.document)
	}
	return projectionCoordinate("observed-proposition-truth-result-set/v1", cut, map[string]any{fieldEvaluationCut: cut, "results": ordered})
}

func projectionCoordinate(profile, cut string, basis map[string]any) (map[string]any, error) {
	basis["coordinate_profile"] = profile
	digest, err := jsonDigest(basis)
	if err != nil {
		return nil, err
	}
	return map[string]any{fieldPosture: postureApplicable, "coordinate_id": profile, "coordinate_version": "1", "coordinate_digest": digest, "cut_ref": cut}, nil
}

// TransformationCoordinate binds one view transformation to its complete owner
// report.
func TransformationCoordinate(report Fragment) (map[string]any, error) {
	document, err := defaultedFragment(report, ArtifactTransformationReport, transformationDefinition())
	if err != nil {
		return nil, err
	}
	return transformationCoordinate(document)
}

func transformationCoordinate(report map[string]any) (map[string]any, error) {
	digest, err := jsonDigest(report)
	if err != nil {
		return nil, err
	}
	coordinate := map[string]any{
		"transformation_id": report["operation_profile"], "transformation_version": report["schema_version"], "transformation_digest": digest,
		"preservation_profile": at(report, fieldPreservation, "profile"), "preservation_outcome": at(report, fieldPreservation, messageOutcome),
	}
	for _, field := range []string{fieldStatus, "artifact_kind", "source_profile", "target_profile", "canonicalization_profile", fieldSourceDigest, "target_digest", fieldPolicyDigest, "derivation_digest"} {
		coordinate[field] = report[field]
	}
	return coordinate, nil
}

func subjectDocument(subject concept.Subject) map[string]any {
	return map[string]any{
		fieldSubjectKind: subject.SubjectKind, "owning_contract_id": subject.OwningContractID, "lifecycle_phase": subject.LifecyclePhase,
		"canonical_ref": subject.CanonicalRef, fieldArtifactDigest: subject.ArtifactDigest,
	}
}

func documentSubject(v any) concept.Subject {
	return concept.Subject{
		SubjectKind: stringAt(v, "subject_kind"), OwningContractID: stringAt(v, "owning_contract_id"), LifecyclePhase: stringAt(v, "lifecycle_phase"),
		CanonicalRef: stringAt(v, "canonical_ref"), ArtifactDigest: stringAt(v, fieldArtifactDigest),
	}
}

func compareSubjects(x, y concept.Subject) int {
	return cmp.Or(
		cmp.Compare(x.SubjectKind, y.SubjectKind), cmp.Compare(x.OwningContractID, y.OwningContractID), cmp.Compare(x.LifecyclePhase, y.LifecyclePhase),
		cmp.Compare(x.CanonicalRef, y.CanonicalRef), cmp.Compare(x.ArtifactDigest, y.ArtifactDigest))
}

// SemanticProjectionRequest holds the exact inputs of one offline projection.
// Evidence is necessary only for observed and verified facts.
type SemanticProjectionRequest struct {
	Frame    Fragment
	Bindings validation.Value
	Subjects []concept.Subject
	Snapshot concept.SchemeSnapshot
	Facts    []SemanticFact
	Evidence EvidenceAuthority
}

type projectionInput struct {
	request  SemanticProjectionRequest
	frame    map[string]any
	bindings map[string]any
	boundary Fragment
	facts    []SemanticFact
}

// ProjectSemanticConcepts projects governed native results onto one exact
// external-scheme frame. It reports each concept of the pinned snapshot as a
// witness, a gap, unknown, ambiguous or excluded. A participant perspective is
// refused, because its exposure-policy service owns that view. Each refused
// input is an InvalidInput fault.
func ProjectSemanticConcepts(request SemanticProjectionRequest) (validation.Value, error) {
	owner, err := packagedAdmission()
	if err != nil {
		return validation.Value{}, err
	}
	input, err := readProjection(request)
	if err != nil {
		return validation.Value{}, err
	}
	if err = input.check(); err != nil {
		return validation.Value{}, err
	}
	admission, err := owner.authority.AdmitBindings(request.Subjects, request.Bindings, []concept.SchemeSnapshot{request.Snapshot})
	if err != nil {
		return validation.Value{}, err
	}
	outcomes := map[string]string{}
	for _, result := range admission.Results {
		outcomes[result.BindingID] = result.Outcome
	}
	rows := []any{}
	for _, id := range snapshotConcepts(request.Snapshot) {
		row, rowErr := input.concept(id, outcomes)
		if rowErr != nil {
			return validation.Value{}, rowErr
		}
		rows = append(rows, row)
	}
	report, err := input.report(rows)
	if err != nil {
		return validation.Value{}, err
	}
	data, err := json.Marshal(report)
	if err != nil {
		return validation.Value{}, invalid()
	}
	return owner.Validate(projectionContract, data, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, nil)
}

func readProjection(request SemanticProjectionRequest) (projectionInput, error) {
	input := projectionInput{request: request}
	var err error
	if input.frame, err = defaultedFragment(request.Frame, SemanticProjectionFrame, projectionDefinition(modelProjectionFrame)); err != nil {
		return input, err
	}
	if stringAt(input.frame, "perspective", "perspective_kind") == termParticipant {
		return input, invalid()
	}
	if input.bindings, err = defaultedValue(request.Bindings, "external-concept-bindings-v1"); err != nil {
		return input, err
	}
	if boundary := input.frame["evidence_boundary"]; at(boundary, fieldEvaluationCut) != nil {
		if input.boundary, err = packagedFragment(SemanticEvidenceBoundary, boundary); err != nil {
			return input, err
		}
	}
	for _, fact := range request.Facts {
		if fact.predicate == input.predicate() && fact.producer == stringAt(input.frame, fieldPredicateProfile, fieldProducerContract) {
			input.facts = append(input.facts, fact)
		}
	}
	return input, nil
}

func (p projectionInput) predicate() string {
	return stringAt(p.frame, fieldPredicateProfile, fieldPredicateID)
}

func snapshotConcepts(snapshot concept.SchemeSnapshot) []string {
	ids := map[string]bool{}
	for _, term := range snapshot.Concepts {
		ids[term.ConceptID] = true
	}
	return slices.Sorted(maps.Keys(ids))
}

// check joins each coordinate of the frame to the supplied artifact.
func (p projectionInput) check() error {
	if err := p.checkCoordinates(); err != nil {
		return err
	}
	if err := p.checkSubjects(); err != nil {
		return err
	}
	for _, fact := range p.request.Facts {
		if !slices.Contains(p.request.Subjects, fact.subject) {
			return invalid()
		}
		if err := fact.readapted(p); err != nil {
			return err
		}
	}
	return p.checkContext()
}

func (p projectionInput) checkCoordinates() error {
	digest, err := jsonDigest(p.bindings)
	if err != nil {
		return err
	}
	binding := p.frame["binding"]
	if stringAt(binding, "binding_set_digest") != digest || !matchingFields(binding, p.bindings, "schema_version", "binding_set_id", "binding_set_version") {
		return invalid()
	}
	scheme, snapshot := p.frame["scheme"], p.request.Snapshot
	if stringAt(scheme, "scheme_id") != snapshot.SchemeID || stringAt(scheme, "authority") != snapshot.Authority || stringAt(scheme, "revision") != snapshot.Revision || !strings.EqualFold(stringAt(scheme, fieldSourceDigest), snapshot.SourceDigest) {
		return invalid()
	}
	return require(subset(stringsOf(at(scheme, "included_concept_ids")), stringSet(snapshotConcepts(snapshot))))
}

func stringSet(values []string) map[string]bool {
	result := map[string]bool{}
	for _, value := range values {
		result[value] = true
	}
	return result
}

func (p projectionInput) checkSubjects() error {
	scope := p.frame[fieldSubjectScope]
	digests := map[string]bool{}
	for _, subject := range p.request.Subjects {
		if !matchingFields(subjectDocument(subject), scope, "subject_kind", "owning_contract_id", "lifecycle_phase") {
			return invalid()
		}
		digests[subject.ArtifactDigest] = true
	}
	if len(p.request.Subjects) == 0 || !slices.Equal(slices.Sorted(maps.Keys(digests)), stringsOf(at(scope, "artifact_digests"))) {
		return invalid()
	}
	return require(p.predicate() != assuranceDeclared || equal(at(p.frame, fieldPredicateProfile, fieldProducerContract), at(scope, "owning_contract_id")))
}

// checkContext joins the applicable axis of the predicate to its owners.
func (p projectionInput) checkContext() error {
	switch p.predicate() {
	case assuranceDeclared:
		expected, err := DeclaredConfigurationCoordinate(p.request.Subjects)
		if err != nil {
			return err
		}
		return require(equal(p.frame[termConfiguration], expected))
	case basisObserved:
		return p.checkState()
	case statusVerified:
		return p.checkTransformations()
	}
	return nil
}

func (p projectionInput) checkState() error {
	if p.boundary == nil {
		return invalid()
	}
	results := make([]map[string]any, 0, len(p.facts))
	for _, fact := range p.facts {
		results = append(results, fact.owner)
	}
	expected, err := stateCoordinate(results, stringAt(p.frame, "evidence_boundary", fieldEvaluationCut))
	if err != nil {
		return err
	}
	return require(equal(p.frame[termState], expected))
}

func (p projectionInput) checkTransformations() error {
	expected := make([]any, 0, len(p.facts))
	for _, fact := range p.facts {
		coordinate, err := transformationCoordinate(fact.owner)
		if err != nil {
			return err
		}
		expected = append(expected, coordinate)
	}
	slices.SortStableFunc(expected, func(x, y any) int {
		return cmp.Or(cmp.Compare(stringAt(x, "transformation_id"), stringAt(y, "transformation_id")), cmp.Compare(stringAt(x, "transformation_version"), stringAt(y, "transformation_version")), cmp.Compare(stringAt(x, "transformation_digest"), stringAt(y, "transformation_digest")))
	})
	return require(equal(p.frame[fieldTransformations], expected))
}

func (p projectionInput) report(rows []any) (map[string]any, error) {
	digest, err := jsonDigest(p.frame)
	if err != nil {
		return nil, err
	}
	profile := p.frame[fieldPredicateProfile]
	summary := map[string]any{
		fieldPredicateID: at(profile, fieldPredicateID), "predicate_profile_digest": at(profile, termProfileDigest), fieldFrameDigest: digest,
		"included_denominator": projectionCount(len(array(at(p.frame, "scheme", "included_concept_ids")))),
	}
	for _, class := range projectionClasses() {
		count := 0
		for _, row := range rows {
			if stringAt(row, fieldClassification) == class {
				count++
			}
		}
		summary[class+"_count"] = projectionCount(count)
	}
	if summary["qualified_fraction"], err = projectionQualifiedFraction(summary, digest); err != nil {
		return nil, err
	}
	return map[string]any{"frame": p.frame, "frame_digest": digest, "rows": rows, termSummary: summary}, nil
}

func projectionCount(n int) json.Number { return json.Number(strconv.Itoa(n)) }

func projectionClasses() []string {
	return []string{classificationWitness, classificationGap, statusUnknown, classificationAmbiguous, classificationExcluded}
}
