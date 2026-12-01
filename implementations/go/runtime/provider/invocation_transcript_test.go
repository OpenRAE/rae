package provider_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestRetainedInvocationTranscriptRequiresOrderedAdmittedResponses(t *testing.T) {
	record := makeRecord(t, invocationTranscriptFixture(t))
	for _, row := range []struct {
		name   string
		change func(*provider.OperationRecordData) error
	}{
		{"duplicate sequence", func(data *provider.OperationRecordData) error {
			inv := data.Invocation
			inv.Responses = slices.Insert(inv.Responses, 2, inv.Responses[1])
			return nil
		}},
		{"acknowledgement before dispatch consumed", func(data *provider.OperationRecordData) error {
			data.Invocation.Consumed = false
			data.Invocation.Responses = data.Invocation.Responses[:2]
			return data.Status.State.UnmarshalJSON([]byte(`"accepted"`))
		}},
		{"progress without start acknowledgement", func(data *provider.OperationRecordData) error {
			inv := data.Invocation
			inv.Responses = slices.Delete(inv.Responses, 1, 2)
			return nil
		}},
		{"late progress", func(data *provider.OperationRecordData) error {
			late := data.Invocation.Responses[2]
			if err := late.Sequence.UnmarshalJSON([]byte("5")); err != nil {
				return err
			}
			data.Invocation.Responses = append(data.Invocation.Responses, late)
			return nil
		}},
		{"outcome for a different request", func(data *provider.OperationRecordData) error {
			return data.Invocation.Responses[3].RequestDigest.UnmarshalJSON([]byte(`"` + commitment + `"`))
		}},
		{"effect release without evidence commitment", func(data *provider.OperationRecordData) error {
			data.Invocation.Reserved = false
			return nil
		}},
		{"delivery without a retained control", func(data *provider.OperationRecordData) error {
			data.Invocation.Delivered = []string{"unknown-control"}
			return nil
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			input := provider.OperationData(record)
			if err := row.change(&input); err != nil {
				t.Fatal(err)
			}
			if _, err := provider.NewOperationRecord(input); err == nil {
				t.Fatal("invalid provider transcript was retained")
			}
		})
	}
}

func invocationTranscriptFixture(t *testing.T) provider.OperationRecordData {
	t.Helper()
	data := recordInput(t)
	inv := &provider.InvocationState{Consumed: true, Reserved: true}
	readInvocationTranscriptFixture(t, "backend-operation-request-v1/valid/accepted.json", &inv.Request)
	for _, name := range []string{"accepted-01", "accepted-02", "accepted-03", "accepted-04"} {
		var response binding.BackendOperationResponseV1
		readInvocationTranscriptFixture(t, "backend-operation-response-v1/valid/"+name+".json", &response)
		inv.Responses = append(inv.Responses, response)
	}
	bound, _ := inv.Request.Binding.Value()
	admission, _ := bound.Context.Value()
	raw, err := json.Marshal(admission)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := bound.OperationId.Value()
	identifier, err := json.Marshal(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []struct {
		raw    []byte
		decode func([]byte) error
	}{
		{raw, data.Receipt.Context.UnmarshalJSON}, {raw, data.Status.Context.UnmarshalJSON},
		{identifier, data.Receipt.OperationId.UnmarshalJSON}, {identifier, data.Status.OperationId.UnmarshalJSON},
	} {
		if err := field.decode(field.raw); err != nil {
			t.Fatal(err)
		}
	}
	data.Invocation = inv
	return data
}

func readInvocationTranscriptFixture(t *testing.T, name string, into any) {
	t.Helper()
	raw, err := os.ReadFile("../../../../contracts/fixtures/control-plane/" + name) // #nosec G304 -- Tests select fixed fixture paths.
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}
