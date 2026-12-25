package admission

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/concept"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type recordedSubject struct {
	SubjectKind      string `json:"subject_kind"`
	OwningContractID string `json:"owning_contract_id"`
	LifecyclePhase   string `json:"lifecycle_phase"`
	CanonicalRef     string `json:"canonical_ref"`
	ArtifactDigest   string `json:"artifact_digest"`
}

type recordedSnapshot struct {
	SchemeID      string `json:"scheme_id"`
	Authority     string `json:"authority"`
	Revision      string `json:"revision"`
	SourceLocator string `json:"source_locator"`
	SourceDigest  string `json:"source_digest"`
	Concepts      []struct {
		ConceptID           string   `json:"concept_id"`
		Status              string   `json:"status"`
		SuccessorConceptIDs []string `json:"successor_concept_ids"`
	} `json:"concepts"`
}

type projectionCase struct {
	Frame         json.RawMessage   `json:"frame"`
	AdaptBoundary json.RawMessage   `json:"adapt_boundary"`
	Document      json.RawMessage   `json:"document"`
	Subjects      []recordedSubject `json:"subjects"`
	Snapshot      int               `json:"snapshot"`
	Evidence      map[string]int    `json:"evidence"`
	Resolver      bool              `json:"resolver"`
	Facts         []struct {
		Subject int `json:"subject"`
		Owner   int `json:"owner"`
	} `json:"facts"`
	Result  string   `json:"result"`
	Reason  string   `json:"reason"`
	Digest  string   `json:"digest"`
	Classes []string `json:"classes"`
}

type projectionReference struct {
	Documents []json.RawMessage `json:"documents"`
	Cases     []projectionCase  `json:"cases"`
}

func readProjectionReference(t *testing.T) projectionReference {
	t.Helper()
	file, err := os.Open("testdata/semantic-projection.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := file.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	stream, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var reference projectionReference
	if err := json.NewDecoder(io.LimitReader(stream, 32<<20)).Decode(&reference); err != nil {
		t.Fatal(err)
	}
	return reference
}

func projectionValue(t *testing.T, contract string, raw json.RawMessage) validation.Value {
	t.Helper()
	admitted, err := boundTestOwner(t).Validate(contract, raw, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, nil)
	if err != nil {
		t.Fatalf("%s: %v", contract, err)
	}
	return admitted
}

func (r *projectionReference) request(t *testing.T, c projectionCase) (SemanticProjectionRequest, error) {
	t.Helper()
	var snapshot recordedSnapshot
	if err := json.Unmarshal(r.Documents[c.Snapshot], &snapshot); err != nil {
		t.Fatal(err)
	}
	request := SemanticProjectionRequest{
		Frame:    descriptionTestFragment(t, SemanticProjectionFrame, c.Frame),
		Bindings: projectionValue(t, "external-concept-bindings-v1", c.Document),
		Snapshot: concept.SchemeSnapshot{SchemeID: snapshot.SchemeID, Authority: snapshot.Authority, Revision: snapshot.Revision, SourceLocator: snapshot.SourceLocator, SourceDigest: snapshot.SourceDigest},
	}
	for _, term := range snapshot.Concepts {
		request.Snapshot.Concepts = append(request.Snapshot.Concepts, concept.SnapshotTerm(term))
	}
	for _, subject := range c.Subjects {
		request.Subjects = append(request.Subjects, concept.Subject(subject))
	}
	authority := func(reference string, _ Fragment) (validation.Value, error) {
		if index, found := c.Evidence[reference]; found {
			return projectionValue(t, termExperimentEvidenceRecordV1, r.Documents[index]), nil
		}
		return validation.Value{}, nil
	}
	if c.Resolver {
		request.Evidence = authority
	}
	return request, r.adapt(t, c, &request, authority)
}

func (r *projectionReference) adapt(t *testing.T, c projectionCase, request *SemanticProjectionRequest, authority EvidenceAuthority) error {
	t.Helper()
	profile := at(request.Frame.Document(), fieldPredicateProfile)
	governed, err := GovernedPredicateProfile(stringAt(profile, fieldPredicateID), boolean(at(profile, "allow_approximate_bindings")), boolean(at(profile, "allow_lossy_bindings")))
	if err != nil {
		t.Fatal(err)
	}
	boundary := descriptionTestFragment(t, SemanticEvidenceBoundary, c.AdaptBoundary)
	for _, input := range c.Facts {
		var fact SemanticFact
		subject := request.Subjects[input.Subject]
		switch stringAt(profile, fieldPredicateID) {
		case assuranceDeclared:
			fact, err = AdaptDeclaredFact(subject)
		case predicateAdmitted:
			fact, err = AdaptAdmittedFact(subject, projectionValue(t, disclosureContract, r.Documents[input.Owner]))
		case basisObserved:
			fact, err = AdaptObservedFact(subject, projectionValue(t, termPropositionTruthResultV1, r.Documents[input.Owner]), boundary, authority)
		case statusVerified:
			fact, err = AdaptVerifiedFact(subject, descriptionTestFragment(t, ArtifactTransformationReport, r.Documents[input.Owner]), boundary, governed, authority)
		}
		if err != nil {
			return err
		}
		request.Facts = append(request.Facts, fact)
	}
	return nil
}

func TestSemanticProjectionMatchesIndependentPython(t *testing.T) {
	t.Parallel()
	reference := readProjectionReference(t)
	if len(reference.Cases) != 1394 {
		t.Fatal("projection inventory changed", len(reference.Cases))
	}
	for index, c := range reference.Cases {
		request, err := reference.request(t, c)
		var report validation.Value
		if err == nil {
			report, err = ProjectSemanticConcepts(request)
		}
		c.check(t, index, report, err)
	}
}

func (c *projectionCase) check(t *testing.T, index int, report validation.Value, err error) {
	t.Helper()
	if c.Result == "refused" {
		if category, ok := fault.CategoryOf(err); !ok || category != fault.InvalidInput {
			t.Errorf("case %d: error = %v; want a refusal: %s", index, err, c.Reason)
		}
		return
	}
	if err != nil {
		t.Errorf("case %d: %v; want classes %v", index, err, c.Classes)
		return
	}
	view, err := defaultedValue(report, projectionContract)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := jsonDigest(view)
	if err != nil {
		t.Fatal(err)
	}
	if digest != c.Digest {
		t.Errorf("case %d: the report differs; want classes %v: %s", index, c.Classes, report.JSON())
	}
}

func TestSemanticProjectionIsolatesItsEvidenceAuthority(t *testing.T) {
	t.Parallel()
	reference := readProjectionReference(t)
	for _, c := range reference.Cases {
		request, err := reference.request(t, c)
		if err != nil || c.Result == "refused" || len(request.Facts) == 0 || len(c.Evidence) == 0 {
			continue
		}
		unowned := request
		unowned.Facts = append(slices.Clone(request.Facts), SemanticFact{subject: request.Subjects[0]})
		if _, err := ProjectSemanticConcepts(request); err != nil {
			t.Fatalf("the unchanged request is refused: %v", err)
		}
		if _, err := ProjectSemanticConcepts(unowned); err == nil || err.Error() != "invalid-input: contract-semantic-mismatch" {
			t.Errorf("a fact without an owner adapter: error = %v", err)
		}
		for name, authority := range map[string]EvidenceAuthority{
			"error": func(string, Fragment) (validation.Value, error) {
				return validation.Value{}, errors.New("secret detail")
			},
			"panic": func(string, Fragment) (validation.Value, error) { panic("secret detail") },
		} {
			request.Evidence = authority
			_, err := ProjectSemanticConcepts(request)
			if category, ok := fault.CategoryOf(err); !ok || category != fault.Operational || err.Error() != "operational: semantic-projection-evidence-failed" {
				t.Errorf("%s: error = %v; want a value-free Operational fault", name, err)
			}
		}
		return
	}
	t.Fatal("no case has evidence")
}

func TestGovernedPredicateProfilesAreClosed(t *testing.T) {
	t.Parallel()
	if _, err := GovernedPredicateProfile("trusted", false, false); err == nil {
		t.Error("an unknown predicate has a governed profile")
	}
	profile, err := GovernedPredicateProfile(statusVerified, true, false)
	if err != nil {
		t.Fatal(err)
	}
	for field, value := range map[string]any{fieldProducerContract: disclosureContract, "allow_lossy_bindings": true, "state_axis": postureApplicable, "adapter_digest": at(profile.Document(), termProfileDigest)} {
		document := object(profile.Document())
		document[field] = value
		if document[termProfileDigest], err = selfDigest(document, termProfileDigest); err != nil {
			t.Fatal(err)
		}
		if _, err := packagedFragment(SemanticPredicateProfile, document); err == nil {
			t.Errorf("a substituted %s was accepted", field)
		}
	}
}
