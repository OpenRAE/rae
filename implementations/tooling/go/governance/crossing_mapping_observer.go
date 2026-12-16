package governance

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const crossingMappingTool = "participant-crossing-runtime-mapping"

type crossingMappingEvent struct {
	Ordinal  uint64 `json:"Ordinal"`
	Call     uint64 `json:"Call"`
	Phase    string `json:"Phase"`
	Cut      string `json:"Cut"`
	Revision int64  `json:"Revision"`
	Decision string `json:"Decision"`
}
type crossingMappingSnapshot struct {
	Snapshot map[string]any `json:"Snapshot"`
	Revision int64          `json:"Revision"`
}
type crossingMappingObservation struct {
	Binding         map[string]any            `json:"Binding"`
	InputClass      string                    `json:"InputClass"`
	Cut             string                    `json:"Cut"`
	EntryPoint      string                    `json:"EntryPoint"`
	BeforePolicyCut string                    `json:"BeforePolicyCut"`
	Timed           bool                      `json:"Timed"`
	FinalSink       bool                      `json:"FinalSink"`
	Before          crossingMappingSnapshot   `json:"Before"`
	After           crossingMappingSnapshot   `json:"After"`
	RecordsBefore   map[string]map[string]any `json:"RecordsBefore"`
	RecordsAfter    map[string]map[string]any `json:"RecordsAfter"`
	AuditBefore     []map[string]any          `json:"AuditBefore"`
	AuditAfter      []map[string]any          `json:"AuditAfter"`
	Commits         []struct {
		Kind             string                    `json:"Kind"`
		Before           crossingMappingSnapshot   `json:"Before"`
		After            crossingMappingSnapshot   `json:"After"`
		ExpectedRevision int64                     `json:"ExpectedRevision"`
		ExpectedSnapshot map[string]any            `json:"ExpectedSnapshot"`
		Record           map[string]any            `json:"Record"`
		Audit            map[string]any            `json:"Audit"`
		RecordsBefore    map[string]map[string]any `json:"RecordsBefore"`
		RecordsAfter     map[string]map[string]any `json:"RecordsAfter"`
		AuditBefore      []map[string]any          `json:"AuditBefore"`
		AuditAfter       []map[string]any          `json:"AuditAfter"`
	} `json:"Commits"`
	Intents []struct {
		Participant string   `json:"Participant"`
		Episode     string   `json:"Episode"`
		Audience    string   `json:"Audience"`
		Controller  string   `json:"Controller"`
		Direction   string   `json:"Direction"`
		Interaction string   `json:"Interaction"`
		Subject     any      `json:"Subject"`
		Authority   []string `json:"Authority"`
	} `json:"Intents"`
	Validation struct {
		Subjects  []any    `json:"Subjects"`
		Policies  []any    `json:"Policies"`
		Evidence  []string `json:"Evidence"`
		Authority []string `json:"Authority"`
	} `json:"Validation"`
	Result       json.RawMessage        `json:"Result"`
	Receipt      map[string]any         `json:"Receipt"`
	ErrorType    string                 `json:"ErrorType"`
	BackendCalls int                    `json:"BackendCalls"`
	Events       []crossingMappingEvent `json:"Events"`
	Complete     bool                   `json:"Complete"`
}

func crossingMappingDecode(raw []byte, target any) error {
	if _, err := ingress.Parse(raw, ingress.Limits{MaxBytes: 64 << 20, MaxDepth: 128}, ingress.Object); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
func crossingMappingCases() []string {
	out := []string{}
	for _, item := range crossingInputs {
		for _, cut := range []string{"p0", "p1"} {
			out = append(out, "ingress/"+item+"/"+cut)
		}
	}
	for _, mode := range []string{crossingTextSameCut, crossingTextLaterCut, "changed-input"} {
		for _, part := range []string{crossingTextInitial, crossingTextRetry} {
			out = append(out, "replay/"+mode+"/"+part)
		}
	}
	out = append(out, "ingress/backend-failure", "egress/permit", "egress/deny", "v2/valid", "v2/missing-identity", "v2/wrong-participant", "v2/stale-epoch", "provider/parent", "provider/owner")
	slices.Sort(out)
	return out
}
func crossingMappingFixtures(repo *repository) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	for _, row := range []struct{ name, path string }{
		{"implementation", "implementations/go/contract/runtime/testdata/participant-binding.json"},
		{crossingTextDecision, "implementations/go/contract/admission/testdata/participant-decision-runtime-reference.json"},
		{"flow", "implementations/go/contract/admission/testdata/flow-resolution.json"},
		{"control", "contracts/fixtures/participant-runtime/participant-control-evaluation-v2/valid/dependency-chain.json"},
	} {
		raw, err := crossingRead(repo, row.path, 2<<20)
		if err != nil {
			return nil, err
		}
		out[row.name] = raw
	}
	for _, row := range []struct{ name, path, id string }{
		{crossingTextScenario, "implementations/go/processor/testdata/compiled-participant-reference-2.json", "participant_behavior_runtime_carries_act607_authority_scope_metadata"},
		{"control_scenario", "implementations/go/processor/testdata/compiled-participant-reference-7.json", "a_rev1_binding_joins_the_source_controller_and_compiles_to_a_typed_control_child"},
	} {
		raw, err := crossingRead(repo, row.path, 16<<20)
		if err != nil {
			return nil, err
		}
		selected, err := crossingSelectFixture(raw, row.id)
		if err != nil {
			return nil, err
		}
		out[row.name] = selected
	}
	return out, nil
}
func observeCrossingMapping(ctx context.Context, repo *repository, request ResearchRequest) (map[string]crossingMappingObservation, map[string][]string, error) {
	observer, err := openResearchObserver(request.ObserverPath, request.ObserverSHA256)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = observer.file.Close() }()
	fixtures, err := crossingMappingFixtures(repo)
	if err != nil {
		return nil, nil, err
	}
	result, refusal, err := observer.request(ctx, "observe-crossing-cases", fixtures)
	if err != nil {
		return nil, nil, err
	}
	if refusal != nil || result.size() != 2 {
		return nil, nil, crossingInvalid("crossing observer refused the fixed case inventory")
	}
	raw, err := publicationJSON(result)
	if err != nil {
		return nil, nil, err
	}
	var collected struct {
		Cases         map[string]crossingMappingObservation `json:"cases"`
		SourceDigests map[string]string                     `json:"source_digests"`
	}
	if err = crossingMappingDecode(raw, &collected); err != nil {
		return nil, nil, err
	}
	if !slices.Equal(slices.Sorted(maps.Keys(collected.Cases)), crossingMappingCases()) {
		return nil, nil, crossingInvalid("crossing observer returned an incomplete case inventory")
	}
	if err = crossingObserverSources(ctx, repo, collected.SourceDigests); err != nil {
		return nil, nil, err
	}
	// The independently pinned runtime owner checks the collected wire bytes;
	// classifications and safety findings supplied by a candidate are not inputs.
	checked, refusal, err := observer.request(ctx, "validate-crossing-integrity", map[string]any{crossingTextCases: collected.Cases})
	if err != nil {
		return nil, nil, err
	}
	if refusal != nil || checked.size() != 1 {
		return nil, nil, crossingInvalid("crossing integrity owner refused evidence")
	}
	raw, err = publicationJSON(checked)
	if err != nil {
		return nil, nil, err
	}
	var safety struct {
		Cases map[string][]string `json:"cases"`
	}
	if err = crossingMappingDecode(raw, &safety); err != nil {
		return nil, nil, err
	}
	if !slices.Equal(slices.Sorted(maps.Keys(safety.Cases)), crossingMappingCases()) {
		return nil, nil, crossingInvalid("crossing integrity owner returned an incomplete case inventory")
	}
	return collected.Cases, safety.Cases, nil
}

func crossingSelectFixture(raw []byte, id string) (json.RawMessage, error) {
	var selected json.RawMessage
	if _, err := ingress.Parse(raw, ingress.Limits{MaxBytes: 16 << 20, MaxDepth: 64}, ingress.Array); err != nil {
		return nil, err
	}
	var fixtures []struct {
		Name   string          `json:"name"`
		Source json.RawMessage `json:"source"`
	}
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		return nil, err
	}
	count := 0
	for _, fixture := range fixtures {
		if fixture.Name == id {
			selected = bytes.Clone(fixture.Source)
			count++
		}
	}
	if count != 1 {
		return nil, crossingInvalid("crossing synthetic source inventory is incomplete")
	}
	return selected, nil
}

func crossingObserverSources(ctx context.Context, repo *repository, sourceDigests map[string]string) error {
	expectedSources := map[string]string{}
	currentSources, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return err
	}
	for name, pin := range currentSources {
		if strings.HasPrefix(name, "implementations/go/internal/runtime/cmd/crossingobserve/") && strings.HasSuffix(name, ".go") {
			expectedSources[name] = pin
		}
	}
	if len(expectedSources) == 0 || !maps.Equal(expectedSources, sourceDigests) {
		return crossingInvalid("crossing observer executing source identity drift")
	}
	return nil
}
