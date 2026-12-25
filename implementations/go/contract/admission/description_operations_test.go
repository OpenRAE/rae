package admission

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

type recordedFinding struct {
	Code    string `json:"code"`
	Address string `json:"address"`
	Message string `json:"message"`
}

func (f *recordedFinding) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &[]any{&f.Code, &f.Address, &f.Message})
}

type recordedRelation struct {
	Status      string            `json:"status"`
	Diagnostics []recordedFinding `json:"diagnostics"`
}

type recordedArtifact struct {
	Kind    string `json:"ref_kind"`
	ID      string `json:"ref_id"`
	Version string `json:"ref_version"`
	Digest  string `json:"ref_digest"`
}

type recordedPromotion struct {
	Constraints    string           `json:"constraints"`
	FactIDs        []string         `json:"fact_ids"`
	SourceRef      recordedArtifact `json:"source_ref"`
	TargetRef      recordedArtifact `json:"target_ref"`
	Transformation json.RawMessage  `json:"transformation"`
}

type descriptionReference struct {
	Authored []json.RawMessage `json:"authored"`
	Compose  []struct {
		Left              json.RawMessage   `json:"left"`
		Right             json.RawMessage   `json:"right"`
		Limits            map[string]int    `json:"limits"`
		Status            string            `json:"status"`
		Digest            string            `json:"digest"`
		Diagnostics       []recordedFinding `json:"diagnostics"`
		Refines           string            `json:"refines"`
		RefineDiagnostics []recordedFinding `json:"refine_diagnostics"`
	} `json:"compose"`
	Assess []struct {
		recordedRelation

		Authored    int             `json:"authored"`
		Description json.RawMessage `json:"description"`
	} `json:"assess"`
	Promote []struct {
		Authored    int             `json:"authored"`
		Description json.RawMessage `json:"description"`
		FactIDs     []string        `json:"fact_ids"`
		Decision    struct {
			Actor         string `json:"actor"`
			DecisionID    string `json:"decision_id"`
			DecidedAt     string `json:"decided_at"`
			TargetID      string `json:"target_id"`
			TargetVersion string `json:"target_version"`
		} `json:"decision"`
		Result *recordedPromotion `json:"result"`
	} `json:"promote"`
	Project []struct {
		Description json.RawMessage `json:"description"`
		Selector    json.RawMessage `json:"selector"`
		Basis       string          `json:"basis"`
		Exhaustive  bool            `json:"exhaustive"`
		Result      string          `json:"result"`
	} `json:"project"`
	Evidence []struct {
		Description json.RawMessage `json:"description"`
		Basis       string          `json:"basis"`
		EvidenceRef string          `json:"evidence_ref"`
		Admitted    bool            `json:"admitted"`
	} `json:"evidence"`
}

// readDescriptionReference reads verdicts that the Python reference recorded.
func readDescriptionReference(t *testing.T) descriptionReference {
	t.Helper()
	file, err := os.Open("testdata/description-operations.json.gz")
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
	var reference descriptionReference
	if err := json.NewDecoder(io.LimitReader(stream, 16<<20)).Decode(&reference); err != nil {
		t.Fatal(err)
	}
	return reference
}

func descriptionTestFragment(t *testing.T, profile FragmentProfile, raw json.RawMessage) Fragment { //nolint:ireturn // Each use needs the sealed fragment.
	t.Helper()
	admitted, err := AdmitFragment(boundTestOwner(t), profile, decodeRuleObject(t, string(raw)), ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 256})
	if err != nil {
		t.Fatalf("%s: %v: %s", profile, err, raw)
	}
	return admitted
}

func fragmentDigest(t *testing.T, f Fragment) string {
	t.Helper()
	if f == nil {
		return ""
	}
	digest, err := jsonDigest(f.Document())
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

func builtFindings(rows []diagnostic.Diagnostic) []recordedFinding {
	result := make([]recordedFinding, 0, len(rows))
	for _, row := range rows {
		result = append(result, recordedFinding{row.Code, row.Address, row.Message})
	}
	return result
}

func checkRelation(t *testing.T, got Fragment, status string, findings []recordedFinding) {
	t.Helper()
	if CheckFragment(got, RealizationConstraintEvaluation) != nil {
		t.Fatal("the relation result is not an owner fragment")
	}
	document := got.Document()
	actual := []recordedFinding{}
	for _, row := range array(at(document, "diagnostics")) {
		actual = append(actual, recordedFinding{stringAt(row, "code"), stringAt(row, "address"), stringAt(row, "message")})
	}
	if stringAt(document, "status") != status {
		t.Fatalf("status = %q %v; want %q %v", stringAt(document, "status"), actual, status, findings)
	}
	if difference := cmp.Diff(findings, actual); difference != "" {
		t.Fatal(difference)
	}
}

func recordedLimits(changes map[string]int) ConstraintLimits {
	limits := DefaultConstraintLimits()
	for name, target := range map[string]*int{"max_operations": &limits.MaxOperations, "max_nodes": &limits.MaxNodes, "max_depth": &limits.MaxDepth,
		"max_members": &limits.MaxMembers, "max_scalar_bytes": &limits.MaxScalarBytes, "max_total_scalar_bytes": &limits.MaxTotalScalarBytes} {
		if value, changed := changes[name]; changed {
			*target = value
		}
	}
	return limits
}

func TestConstraintCompositionMatchesIndependentPython(t *testing.T) {
	t.Parallel()
	reference := readDescriptionReference(t)
	if len(reference.Compose) != 605 {
		t.Fatal("composition inventory changed", len(reference.Compose))
	}
	for index, c := range reference.Compose {
		left, right := descriptionTestFragment(t, RealizationConstraint, c.Left), descriptionTestFragment(t, RealizationConstraint, c.Right)
		limits := recordedLimits(c.Limits)
		built, err := ComposeRealizationConstraints(left, right, limits)
		if err != nil {
			t.Fatalf("case %d: %v", index, err)
		}
		if built.Status != c.Status || fragmentDigest(t, built.Document) != c.Digest || !cmp.Equal(builtFindings(built.Diagnostics), c.Diagnostics) {
			t.Errorf("case %d: %s with %s = %s %v; want %s %v", index, c.Left, c.Right, built.Status, built.Diagnostics, c.Status, c.Diagnostics)
		}
		refined, err := RealizationConstraintRefines(left, right, limits)
		if err != nil {
			t.Fatalf("case %d: %v", index, err)
		}
		checkRelation(t, refined, c.Refines, c.RefineDiagnostics)
	}
}

func TestDescriptionAssessmentMatchesIndependentPython(t *testing.T) {
	t.Parallel()
	reference := readDescriptionReference(t)
	if len(reference.Assess) != 616 {
		t.Fatal("assessment inventory changed", len(reference.Assess))
	}
	for index, c := range reference.Assess {
		got, err := AssessRealizationDescription(descriptionTestFragment(t, RealizationDescription, c.Description), descriptionTestFragment(t, RealizationConstraint, reference.Authored[c.Authored]))
		if err != nil {
			t.Fatalf("case %d: %v", index, err)
		}
		checkRelation(t, got, c.Status, c.Diagnostics)
	}
}

func TestDescriptionPromotionMatchesIndependentPython(t *testing.T) {
	t.Parallel()
	reference := readDescriptionReference(t)
	if len(reference.Promote) != 174 {
		t.Fatal("promotion inventory changed", len(reference.Promote))
	}
	for index, c := range reference.Promote {
		description, authored := descriptionTestFragment(t, RealizationDescription, c.Description), descriptionTestFragment(t, RealizationConstraint, reference.Authored[c.Authored])
		before := fragmentDigest(t, authored)
		got, err := PromoteDescription(description, authored, c.FactIDs, DescriptionPromotionDecision(c.Decision))
		if c.Result == nil {
			if category, ok := fault.CategoryOf(err); !ok || category != fault.InvalidInput {
				t.Fatalf("case %d: error = %v; want an InvalidInput fault", index, err)
			}
			continue
		}
		if err != nil || got.Decision != DescriptionPromotionDecision(c.Decision) || fragmentDigest(t, authored) != before {
			t.Fatalf("case %d: the promotion failed or changed its input: %v", index, err)
		}
		c.Result.check(t, got)
	}
}

func (r *recordedPromotion) check(t *testing.T, got DescriptionPromotion) {
	t.Helper()
	if fragmentDigest(t, got.Constraints) != r.Constraints {
		t.Fatal("promoted constraints differ")
	}
	for name, pair := range map[string][2]any{
		"fact ids": {got.FactIDs, r.FactIDs}, "source": {recordedArtifact(got.Source), r.SourceRef}, "target": {recordedArtifact(got.Target), r.TargetRef},
		"transformation": {got.Transformation.Document(), exactDocument(t, r.Transformation)},
	} {
		if difference := cmp.Diff(pair[1], pair[0]); difference != "" {
			t.Fatalf("%s: %s", name, difference)
		}
	}
}

func TestDescriptionProjectionMatchesIndependentPython(t *testing.T) {
	t.Parallel()
	reference := readDescriptionReference(t)
	if len(reference.Project) != 454 {
		t.Fatal("projection inventory changed", len(reference.Project))
	}
	for index, c := range reference.Project {
		got, err := ProjectDescription(descriptionTestFragment(t, RealizationDescription, c.Description), descriptionTestFragment(t, ObservationSelector, c.Selector), c.Basis, c.Exhaustive)
		result := "refused"
		switch {
		case err == nil:
			result = fragmentDigest(t, got)
		case errors.Is(err, ErrDescriptionCoverage):
			result = "unsatisfied"
		}
		if result != c.Result {
			t.Errorf("case %d: result = %s (%v); want %s", index, result, err, c.Result)
		}
	}
}

func TestDescriptionEvidenceMatchesIndependentPython(t *testing.T) {
	t.Parallel()
	reference := readDescriptionReference(t)
	if len(reference.Evidence) != 170 {
		t.Fatal("evidence inventory changed", len(reference.Evidence))
	}
	for index, c := range reference.Evidence {
		err := CheckDescriptionEvidence(descriptionTestFragment(t, RealizationDescription, c.Description), c.Basis, c.EvidenceRef)
		if (err == nil) != c.Admitted {
			t.Errorf("case %d: error = %v; want admitted=%v", index, err, c.Admitted)
		}
	}
}

func TestDescriptionOperationsRefuseForeignInput(t *testing.T) {
	t.Parallel()
	reference := readDescriptionReference(t)
	authored := descriptionTestFragment(t, RealizationConstraint, reference.Authored[0])
	description := descriptionTestFragment(t, RealizationDescription, reference.Assess[0].Description)
	limits := DefaultConstraintLimits()
	_, composed := ComposeRealizationConstraints(authored, description, limits)
	_, unbounded := ComposeRealizationConstraints(authored, authored, ConstraintLimits{})
	_, refined := RealizationConstraintRefines(description, authored, limits)
	_, assessed := AssessRealizationDescription(authored, description)
	_, promoted := PromoteDescription(authored, description, []string{"f0"}, DescriptionPromotionDecision{})
	_, projected := ProjectDescription(description, authored, "backend-selected", false)
	_, bindings := DescriptionProfileBindings(authored)
	if slices.Contains([]bool{composed == nil, unbounded == nil, refined == nil, assessed == nil, promoted == nil, projected == nil, bindings == nil, CheckDescriptionEvidence(authored, "observed", "e1") == nil}, true) {
		t.Fatal("an operation admitted a fragment of another profile")
	}
}

func TestDescriptionParsingUsesTheStrictIngress(t *testing.T) {
	t.Parallel()
	raw := readDescriptionReference(t).Assess[0].Description
	parsed, err := ParseRealizationDescription(raw)
	if err != nil || CheckFragment(parsed, RealizationDescription) != nil {
		t.Fatal("a valid description was refused:", err)
	}
	for _, source := range []string{`{"description_id":"operator-private-sentinel","description_id":"duplicate"}`, `[]`, `{}`} {
		if _, err := ParseRealizationDescription([]byte(source)); err == nil || strings.Contains(err.Error(), "sentinel") {
			t.Errorf("ParseRealizationDescription(%s) error = %v; want a value-free refusal", source, err)
		}
	}
}
