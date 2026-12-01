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

func TestRetainedCancellationTranscriptBindsItsControl(t *testing.T) {
	record := makeRecord(t, providerTranscriptFixture(t, "cancel-race", []string{"cancel-race-01", "cancel-race-02", "cancel-race-03"}, "cancel-race-01"))
	if reopened, err := provider.DecodeOperationRecord(record.JSON()); err != nil || !provider.RecordsEqual(record, reopened) {
		t.Fatalf("cancellation transcript did not reopen: %v", err)
	}
	for _, row := range []struct {
		name   string
		change func(*provider.InvocationState)
	}{
		{"missing control", func(inv *provider.InvocationState) {
			inv.Controls, inv.Delivered = nil, nil
		}},
		{"duplicate control", func(inv *provider.InvocationState) {
			inv.Controls = append(inv.Controls, inv.Controls[0])
		}},
		{"duplicate delivery", func(inv *provider.InvocationState) {
			inv.Delivered = append(inv.Delivered, inv.Delivered[0])
		}},
		{"automatic cancellation", func(inv *provider.InvocationState) {
			inv.Automatic = slices.Clone(inv.Delivered)
		}},
		{"duplicate response for a control", func(inv *provider.InvocationState) {
			response := inv.Responses[1]
			response.Sequence = inv.Responses[2].Sequence
			inv.Responses[2] = response
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			data := provider.OperationData(record)
			row.change(data.Invocation)
			if _, err := provider.NewOperationRecord(data); err == nil {
				t.Fatal("cancellation transcript admitted unbound control authority")
			}
		})
	}
}

func invocationTranscriptFixture(t *testing.T) provider.OperationRecordData {
	t.Helper()
	return providerTranscriptFixture(t, "accepted", []string{"accepted-01", "accepted-02", "accepted-03", "accepted-04"}, "")
}

func providerTranscriptFixture(t *testing.T, request string, responses []string, control string) provider.OperationRecordData {
	t.Helper()
	data := recordInput(t)
	inv := &provider.InvocationState{Consumed: true, Reserved: true}
	readInvocationTranscriptFixture(t, "backend-operation-request-v1/valid/"+request+".json", &inv.Request)
	for _, name := range responses {
		var response binding.BackendOperationResponseV1
		readInvocationTranscriptFixture(t, "backend-operation-response-v1/valid/"+name+".json", &response)
		inv.Responses = append(inv.Responses, response)
	}
	if control != "" {
		var submitted binding.BackendOperationControlV1
		readInvocationTranscriptFixture(t, "backend-operation-control-v1/valid/"+control+".json", &submitted)
		id, _ := submitted.ControlId.Value()
		inv.Controls = []binding.BackendOperationControlV1{submitted}
		inv.Delivered = []string{id}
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
