package conformance

import (
	"encoding/json"
	"io/fs"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/corpus"
)

type informationContext struct {
	sources   []admission.InformationSource
	histories map[string][][]byte
	proofs    map[string]string
}

func (c informationContext) InformationSources() []admission.InformationSource { return c.sources }
func (c informationContext) InformationHistories() map[string][][]byte         { return c.histories }
func (c informationContext) InformationProofDigests() map[string]string        { return c.proofs }
func (c informationContext) InformationDecisionSurfaces() [][]byte             { return nil }

func corpusDocument(t *testing.T, name string) (map[string]any, []byte) {
	t.Helper()
	packaged, err := corpus.Open()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := fs.ReadFile(packaged, name)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	return document, raw
}

func field(document map[string]any, name string) string {
	text, _ := document[name].(string)
	return text
}

// informationRecord returns a strong information-state record and the
// trusted context that resolves its exact cut.
func informationRecord(t *testing.T) ([]byte, informationContext) {
	t.Helper()
	record, raw := corpusDocument(t, "fixtures/participant-runtime/participant-information-state-record-v1/valid/history-consistent-cut.json")
	observation, source := corpusDocument(t, "fixtures/participant-runtime/participant-observation-envelope-v1/valid/rl-observation-only.json")
	cut, err := json.Marshal(record["state_cut"])
	if err != nil {
		t.Fatal(err)
	}
	coordinate := admission.InformationSourceCoordinate{
		ParticipantAddress: field(record, "participant_address"), EpisodeID: field(record, "episode_id"), AudienceScopeRef: field(record, "audience_scope_ref"),
		VisibilityProjectionRef: field(record, "visibility_projection_ref"), ProjectionPolicyRevision: field(record, "projection_policy_revision"),
		RedactionPolicyRef: field(record, "redaction_policy_ref"), RedactionPolicyRevision: field(record, "redaction_policy_revision"), StateCut: cut,
	}
	context := informationContext{
		sources:   []admission.InformationSource{{ContractID: "participant-observation-envelope-v1", Reference: field(observation, "observation_ref"), Document: source, Coordinate: coordinate}},
		histories: map[string][][]byte{field(record, "occurrence_history_ref"): {source}},
		proofs:    map[string]string{field(record, "reconstruction_proof_ref"): field(record, "information_state_digest")},
	}
	return raw, context
}

func codes(t *testing.T, checker *Checker, id string, data []byte, context any) []string {
	t.Helper()
	diagnostics, err := checker.CheckContract(id, data, context)
	if err != nil {
		t.Fatalf("CheckContract() error = %v", err)
	}
	result := []string{}
	for _, item := range diagnostics {
		result = append(result, item.Code)
	}
	return result
}

// A contextual contract applies its contextual rules only with trusted
// context from the caller.
func TestContextualContractNeedsTrustedContext(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	raw, context := informationRecord(t)
	if got := codes(t, checker, contractInformationStateRecord, raw, nil); !slices.Equal(got, []string{CodeSemanticContext}) {
		t.Errorf("without context = %v, want %s", got, CodeSemanticContext)
	}
	if got := codes(t, checker, contractInformationStateRecord, raw, context); len(got) != 0 {
		t.Errorf("with resolving context = %v, want none", got)
	}
	for ref := range context.proofs {
		context.proofs[ref] = "sha256:wrong"
	}
	if got := codes(t, checker, contractInformationStateRecord, raw, context); !slices.Equal(got, []string{CodeSemanticInvalid}) {
		t.Errorf("with a refusing context = %v, want %s", got, CodeSemanticInvalid)
	}
	// A context without the needed interface supports nothing.
	if got := codes(t, checker, contractInformationStateRecord, raw, struct{}{}); !slices.Equal(got, []string{CodeSemanticInvalid}) {
		t.Errorf("with an unusable context = %v, want %s", got, CodeSemanticInvalid)
	}
}

func TestContractRegistry(t *testing.T) {
	ids := SupportedContracts()
	if !slices.IsSorted(ids) || !slices.Contains(ids, contractRuntimeSnapshot) {
		t.Fatalf("SupportedContracts() = %d unsorted or incomplete IDs", len(ids))
	}
	for id, want := range map[string]string{contractRuntimeSnapshot: rootObject, "workflow-history-event-stream-v1": rootArray} {
		if got, ok := ContractRoot(id); !ok || got != want {
			t.Errorf("ContractRoot(%q) = %q, %v; want %q", id, got, ok, want)
		}
	}
	if _, ok := ContractRoot("unregistered-v1"); ok {
		t.Error("ContractRoot() resolved an unregistered contract")
	}
	if got := ValidationStrength("unregistered-v1"); got != "" {
		t.Errorf("ValidationStrength() = %q for an unregistered contract", got)
	}
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	if got := codes(t, checker, "unregistered-v1", []byte("{}"), nil); !slices.Equal(got, []string{CodeContractUnknown}) {
		t.Errorf("unregistered contract = %v", got)
	}
	if got := codes(t, checker, "workflow-history-event-stream-v1", []byte("{}"), nil); !slices.Equal(got, []string{CodeSchemaInvalid}) {
		t.Errorf("object stream = %v", got)
	}
}

// A control-context asset needs the content binding of its trusted context.
// Source: control_context_assets.py, the content-binding precondition.
func TestControlContextAssetNeedsContentBinding(t *testing.T) {
	checker, err := testChecker()
	if err != nil {
		t.Fatal(err)
	}
	_, raw := corpusDocument(t, "fixtures/participant-runtime/participant-control-context-asset-v1/valid/directive.json")
	if got := codes(t, checker, contractControlContextAsset, raw, struct{}{}); !slices.Equal(got, []string{CodeSemanticContext}) {
		t.Errorf("asset without a content binding = %v, want %s", got, CodeSemanticContext)
	}
}

// A resolver fault is a context-resolution diagnostic for the control-context
// contracts and an error for the others. A refusal is a diagnostic.
// Source: control_context_assets.py and validators.py, the exception paths.
func TestContextualResultClassifiesFaults(t *testing.T) {
	resolver := fault.New(fault.Operational, "resolver-failed", nil)
	refusal := fault.New(fault.InvalidInput, "contract-semantic-invalid", nil)
	required := fault.New(fault.InvalidInput, "contract-semantic-context-required", nil)
	cases := []struct {
		id      string
		err     error
		code    string
		wantErr bool
	}{
		{contractControlContextRecord, resolver, CodeContextFailed, false},
		{contractInformationStateRecord, resolver, "", true},
		{contractInformationStateRecord, refusal, CodeSemanticInvalid, false},
		{contractControlContextAsset, required, CodeSemanticContext, false},
		{contractFlowControlRelation, nil, "", false},
	}
	for _, item := range cases {
		diagnostics, err := contextualResult(item.id, item.err)
		if (err != nil) != item.wantErr {
			t.Errorf("contextualResult(%s, %v) error = %v", item.id, item.err, err)
		}
		got := ""
		if len(diagnostics) == 1 {
			got = diagnostics[0].Code
		}
		if got != item.code || len(diagnostics) > 1 {
			t.Errorf("contextualResult(%s, %v) = %v, want %q", item.id, item.err, diagnostics, item.code)
		}
	}
}
