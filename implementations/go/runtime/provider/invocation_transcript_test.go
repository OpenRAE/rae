package provider_test

import (
	"encoding/json"
	"errors"
	"fmt"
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
		{"admission after start acknowledgement", func(data *provider.OperationRecordData) error {
			inv := data.Invocation
			late := inv.Responses[0]
			late.Sequence = inv.Responses[2].Sequence
			inv.Responses[2] = late
			return nil
		}},
		{"second start acknowledgement", func(data *provider.OperationRecordData) error {
			inv := data.Invocation
			repeated := inv.Responses[1]
			repeated.Sequence = inv.Responses[2].Sequence
			inv.Responses[2] = repeated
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

func TestRetainedInvocationReservesAnOutcomeAtTheOrdinaryResponseLimit(t *testing.T) {
	const limit = 768
	data := invocationTranscriptFixture(t)
	transcript := data.Invocation.Responses
	responses := slices.Clone(transcript[:3])
	outcome := transcript[3]
	for seq := len(responses) + 1; seq <= limit; seq++ {
		progress := transcript[2]
		if err := setRecordFixtureField(&progress.Sequence, seq); err != nil {
			t.Fatal(err)
		}
		responses = append(responses, progress)
	}
	if err := setRecordFixtureField(&outcome.Sequence, limit+2); err != nil {
		t.Fatal(err)
	}
	data.Invocation.Responses = append(slices.Clone(responses), outcome)
	if _, err := provider.NewOperationRecord(data); err != nil {
		t.Fatalf("outcome was refused after %d ordinary responses: %v", limit, err)
	}
	extra := transcript[2]
	if err := setRecordFixtureField(&extra.Sequence, limit+1); err != nil {
		t.Fatal(err)
	}
	data.Invocation.Responses = append(slices.Clone(responses), extra, outcome)
	if _, err := provider.NewOperationRecord(data); err == nil {
		t.Fatal("an extra progress response exceeded the ordinary transcript limit")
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
		{"response before control delivery", func(inv *provider.InvocationState) {
			inv.Delivered = nil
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

func TestRetainedInvocationControlCountsRespectManualBounds(t *testing.T) {
	for _, row := range []struct {
		action string
		limit  int
	}{{"observe", 64}, {"cancel", 32}, {"reconcile", 32}} {
		t.Run(row.action, func(t *testing.T) {
			data := providerTranscriptFixture(t, "cancel-race", []string{"cancel-race-01"}, "cancel-race-01")
			prototype := data.Invocation.Controls[0]
			if err := setRecordFixtureField(&prototype.Action, row.action); err != nil {
				t.Fatal(err)
			}
			controls := manualControlFixtures(t, prototype, row.limit+1)
			data.Invocation.Controls, data.Invocation.Delivered = controls[:row.limit], nil
			if _, err := provider.NewOperationRecord(data); err != nil {
				t.Fatalf("manual %s limit was refused: %v", row.action, err)
			}
			data.Invocation.Controls = controls
			if _, err := provider.NewOperationRecord(data); err == nil {
				t.Fatalf("more than %d manual %s controls were admitted", row.limit, row.action)
			}
			automatic, _ := controls[row.limit].ControlId.Value()
			data.Invocation.Automatic = []string{automatic}
			if _, err := provider.NewOperationRecord(data); (err != nil) != (row.action == "cancel") {
				t.Fatalf("automatic %s had the wrong admission: %v", row.action, err)
			}
		})
	}
}

func manualControlFixtures(t *testing.T, prototype binding.BackendOperationControlV1, count int) []binding.BackendOperationControlV1 {
	t.Helper()
	controls := make([]binding.BackendOperationControlV1, count)
	for index := range controls {
		controls[index] = prototype
		if err := setRecordFixtureField(&controls[index].ControlId, fmt.Sprintf("control:manual-%03d", index)); err != nil {
			t.Fatal(err)
		}
	}
	return controls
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

func TestRetainedSupervisionRequiresTheSameControlAndAuditedActor(t *testing.T) {
	fixture := providerTranscriptFixture(t, "cancel-race", []string{"cancel-race-01", "cancel-race-02"}, "cancel-race-01")
	observed := makeRecord(t, fixture)
	actor, _ := fixture.Invocation.Controls[0].ActorId.Value()
	fixture.Invocation.Responses = fixture.Invocation.Responses[:1]
	delivered := makeRecord(t, fixture)
	fixture.Invocation.Delivered = nil
	claimed := makeRecord(t, fixture)
	fixture.Invocation.Controls = nil
	baseline := makeRecord(t, fixture)

	id, _ := observed.Receipt().OperationId.Value()
	stamp, _ := observed.Status().UpdatedAt.Value()
	audit := provider.AuditEvent{Action: "operation_supervision", OperationID: id, Target: observed.AdmissionContext().TargetScope,
		Identity: actor, Timestamp: stamp, Allowed: true}
	for _, row := range []struct {
		name          string
		before, after provider.OperationRecord
		valid         bool
	}{
		{"claim one control", baseline, claimed, true},
		{"claim and deliver one control", baseline, delivered, true},
		{"admit the bound response", delivered, observed, true},
		{"incomplete delivery audit", claimed, delivered, false},
		{"response before acknowledged delivery", claimed, observed, false},
		{"response reused as new evidence", observed, observed, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			err := provider.ValidateInvocationTransition(row.before, row.after, audit)
			if row.valid && err != nil || !row.valid && !errors.Is(err, provider.ErrConflict) {
				t.Fatalf("audit admitted=%t, want %t: %v", err == nil, row.valid, err)
			}
		})
	}
	audit.Identity = "foreign-supervisor"
	if err := provider.ValidateInvocationTransition(delivered, observed, audit); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("foreign supervisor adopted the response: %v", err)
	}
}
