package provider_test

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestOperationRecordBindsProtectedObservationValuesToMetadata(t *testing.T) {
	input := recordInput(t)
	metadata := provider.ObservationMetadata{SelectorKey: "node.status", IntegrityRef: "evidence:status"}
	input.Observation = &provider.ObservationResult{Collected: []provider.ObservationMetadata{metadata}, Retained: []provider.ObservationMetadata{metadata}}
	input.RetainedObservations = []provider.RetainedObservation{{Metadata: metadata, Values: []json.RawMessage{json.RawMessage(`"masked"`)}}}
	record := makeRecord(t, input)
	reopened, err := provider.DecodeOperationRecord(record.JSON())
	if err != nil {
		t.Fatal(err)
	}
	if detached := provider.OperationData(reopened); len(detached.RetainedObservations) != 1 ||
		string(detached.RetainedObservations[0].Values[0]) != `"masked"` || detached.Observation.Retained[0] != metadata {
		t.Fatal("the retained values did not survive record readback")
	}
	for _, row := range []struct {
		name   string
		change func(*provider.OperationRecordData)
	}{
		{"unlinked integrity reference", func(data *provider.OperationRecordData) {
			data.RetainedObservations[0].Metadata.IntegrityRef = "evidence:foreign"
		}},
		{"unlinked protected values", func(data *provider.OperationRecordData) { data.Observation.Retained = nil }},
		{"unidentified observation", func(data *provider.OperationRecordData) {
			data.Observation.Collected[0].SelectorKey = ""
		}},
		{"unauthorized export projection", func(data *provider.OperationRecordData) {
			data.Observation.Exported = data.Observation.Retained
		}},
		{"negative operational count", func(data *provider.OperationRecordData) { data.Observation.OperationalCount = -1 }},
	} {
		t.Run(row.name, func(t *testing.T) {
			data := provider.OperationData(reopened)
			row.change(&data)
			if _, err := provider.NewOperationRecord(data); err == nil {
				t.Fatal("record retained invalid observation metadata")
			}
		})
	}
}
