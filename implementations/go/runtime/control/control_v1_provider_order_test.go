package control

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestRuntimeControlV1ProviderResultOrderPreservesEligibleComposition(t *testing.T) {
	owner, _ := emptyOwner(t)
	document := v1AdvisoryCompositionFixture(t)
	request := controlWitnessObject(t, document["request"])
	bound, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlRequest, request, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	rows := v1AdvisoryProviderResults(t, owner, document)
	for _, name := range []string{"original provider order", "reversed provider order"} {
		t.Run(name, func(t *testing.T) {
			installation := ControlInstallation{Providers: map[string]backend.ParticipantControlProvider{
				"influence": rows["influence"], "monitor": rows["monitor"],
			}}
			results, err := owner.evaluateControlProvidersV1(t.Context(), installation, bound, request)
			if err != nil {
				t.Fatal(err)
			}
			document["results"] = results
			composition, err := admission.DeriveControlComposition(marshalControlWitness(document), snapshotLimits())
			if err != nil {
				t.Fatal(err)
			}
			checkV1AdvisoryComposition(t, composition)
		})
		slices.Reverse(rows["influence"])
	}
}

func v1AdvisoryCompositionFixture(t *testing.T) map[string]any {
	t.Helper()
	var raw json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/conflict.json", &raw)
	document, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	selection := controlChild(controlChild(document, "request"), "selection")
	slot := controlIndexedRows(selection["slots"], keySlotID)["monitor-slot"]
	slot[keySlotID], slot[keyKind], slot["role"], slot["dependencies"] = "advice", "advisory", "advisory", []any{}
	result := controlIndexedRows(document["results"], keySlotID)["monitor-slot"]
	result[keySlotID], result[keyResultID] = "advice", "result-advice"
	result[keyPayload] = map[string]any{keyKind: "advisory", "assessment": "negative", "score": json.Number("0.75"),
		"sample": witnessReference("evidence", "monitor-sample", controlWitnessDigest)}
	return document
}

type orderedV1ProviderResults []admission.Fragment

func (rows orderedV1ProviderResults) Resolve(context.Context, admission.Fragment) ([]admission.Fragment, error) {
	return slices.Clone(rows), nil
}

func v1AdvisoryProviderResults(t *testing.T, owner *runtimeOwner, document map[string]any) map[string]orderedV1ProviderResults {
	t.Helper()
	resolved := map[string]orderedV1ProviderResults{}
	for _, result := range controlList(document["results"]) {
		row := controlWitnessObject(t, result)
		value, err := admission.AdmitFragment(owner.validator, admission.ParticipantControlResult, row, snapshotLimits())
		if err != nil {
			t.Fatal(err)
		}
		instance := controlText(row, keyInstanceID)
		resolved[instance] = append(resolved[instance], value)
	}
	return resolved
}

func checkV1AdvisoryComposition(t *testing.T, composition json.RawMessage) {
	t.Helper()
	result, err := transportObject(composition)
	if err != nil {
		t.Fatal(err)
	}
	want := []any{"result-fact", "result-rule", "result-advice"}
	if result[keyDisposition] != controlEligible || !slices.Equal(controlList(result["contributing_result_ids"]), want) {
		t.Fatalf("v1 composition disposition = %v, contributors = %v", result[keyDisposition], result["contributing_result_ids"])
	}
}
