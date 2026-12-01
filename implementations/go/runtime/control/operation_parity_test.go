package control

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

const referenceTrace = "52367a6622b19f08825e915fad80c542ad4f4c34dbcebad9f5007994b3e39208.json"

type referenceOperator struct{ startupIdentity }

func (referenceOperator) AuthorizationScopes() []string {
	return []string{"role:operator", "role:auditor", "role:backend"}
}

type referenceResponse struct {
	Body    json.RawMessage   `json:"body"`
	Headers map[string]string `json:"headers"`
}

type referenceResponses struct {
	Responses []referenceResponse `json:"responses"`
}

func TestRuntimeWireComparisonKeepsSnapshotFieldPresenceAndExactNumbers(t *testing.T) {
	var missing, explicitNull, changedNumber binding.RuntimeSnapshotV1
	for _, fixture := range []struct {
		body string
		into *binding.RuntimeSnapshotV1
	}{
		{`{"metadata":{"sequence":9223372036854775807}}`, &missing},
		{`{"metadata":{"sequence":9223372036854775807},"time_model_state":null}`, &explicitNull},
		{`{"metadata":{"sequence":9223372036854775806}}`, &changedNumber},
	} {
		if err := json.Unmarshal([]byte(fixture.body), fixture.into); err != nil {
			t.Fatal(err)
		}
	}
	if !sameWire(missing, missing) || sameWire(missing, explicitNull) || sameWire(missing, changedNumber) {
		t.Fatal("snapshot equality lost field presence or an exact integer")
	}
}

func TestRuntimePlanOperationReferenceTraces(t *testing.T) {
	for _, phase := range []PlanPhase{Provisioning, Orchestration, Evaluation} {
		t.Run(string(phase), func(t *testing.T) {
			var expected referenceResponses
			readOperationReference(t, "http-trace/operation-"+string(phase)+"/"+referenceTrace, &expected)
			if len(expected.Responses) != 3 {
				t.Fatal("expected a receipt, a status, and a snapshot in the reference trace")
			}
			checkPlanOperationReference(t, phase, expected.Responses)
		})
	}
}

func checkPlanOperationReference(t *testing.T, phase PlanPhase, expected []referenceResponse) {
	t.Helper()
	owner, store, plan := plannerRuntimeConfigured(t, "name: empty\nnodes: {}\n",
		func(manifest *binding.BackendManifestV2, components *Components, options *planning.Options) {
			var err error
			*manifest, err = stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true})
			if err != nil {
				t.Fatal(err)
			}
			options.RealizationEnvelope = nil
			useReferenceProvisioner(t, components)
		})
	seedReferenceSnapshot(t, owner, store)
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, phase, false)
	if err != nil {
		t.Fatal(err)
	}
	identity := referenceOperator{startupIdentity("operator")}
	receipt, err := owner.Submit(t.Context(), identity, Request{Command: command})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	if id == "" {
		t.Fatal("receipt has no operation ID")
	}
	checkReferenceOperation(t, "receipt", id, receipt, expected[0].Body)
	status, err := owner.Operation(t.Context(), identity, id)
	if err != nil {
		t.Fatal(err)
	}
	checkReferenceOperation(t, "status", id, status, expected[1].Body)
	checkReferenceSnapshot(t, owner, identity, expected[2])
}

func TestRuntimeParticipantEpisodeReferenceTrace(t *testing.T) {
	var expected referenceResponses
	readOperationReference(t, "http-trace/participant-episodes/"+referenceTrace, &expected)
	if len(expected.Responses) != 8 {
		t.Fatal("expected eight responses in the participant episode trace")
	}
	owner, store := emptyOwner(t)
	seedReferenceSnapshot(t, owner, store)
	participantRuntime, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: referenceClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = participantRuntime
	identity := referenceOperator{startupIdentity("operator")}
	const participant = "participant.parity"
	steps := []struct {
		response int
		input    ParticipantCommandInput
	}{
		{0, ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant, EpisodeID: new("parity-episode")}}},
		{4, ParticipantCommandInput{Reset: &runtimecontract.EpisodeResetRequest{ParticipantAddress: participant, Reason: "parity reset"}}},
		{5, ParticipantCommandInput{Terminate: &runtimecontract.EpisodeTerminateRequest{ParticipantAddress: participant, TerminalReason: "completed", Detail: "terminated by operator"}}},
		{6, ParticipantCommandInput{Restart: &runtimecontract.EpisodeRestartRequest{ParticipantAddress: participant, Reason: "restarted by operator"}}},
	}
	for _, step := range steps {
		checkReferenceEpisodeStep(t, owner, identity, step.input, expected.Responses[step.response].Body)
		if step.response == 0 {
			checkReferenceInitialEpisodeReadback(t, owner, identity, expected.Responses[1:3])
		}
	}
	checkReferenceSnapshot(t, owner, identity, expected.Responses[7])
}

func checkReferenceInitialEpisodeReadback(t *testing.T, owner *runtimeOwner, identity Identity, expected []referenceResponse) {
	t.Helper()
	var status struct {
		Participant string         `json:"participant_address"`
		Episode     string         `json:"episode_id"`
		State       map[string]any `json:"episode_state"`
	}
	var history struct {
		Participant string            `json:"participant_address"`
		Episode     string            `json:"episode_id"`
		Episodes    []map[string]any  `json:"episode_history"`
		Behavior    []json.RawMessage `json:"behavior_history"`
	}
	if err := json.Unmarshal(expected[0].Body, &status); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(expected[1].Body, &history); err != nil {
		t.Fatal(err)
	}
	snapshot, err := owner.Snapshot(t.Context(), identity)
	if err != nil {
		t.Fatal(err)
	}
	revision := strconv.FormatInt(snapshot.Revision, 10)
	if revision != expected[0].Headers["x-raes-snapshot-revision"] || revision != expected[1].Headers["x-raes-snapshot-revision"] {
		t.Fatalf("initial episode readback used revision %s", revision)
	}
	status.State[keyParticipantAddress], status.State[keyEpisodeID] = status.Participant, status.Episode
	for _, row := range history.Episodes {
		row[keyParticipantAddress], row[keyEpisodeID] = history.Participant, history.Episode
	}
	results, _ := snapshot.Snapshot.ParticipantEpisodeResults.Value()
	episodes, _ := snapshot.Snapshot.ParticipantEpisodeHistory.Value()
	behavior, _ := snapshot.Snapshot.ParticipantBehaviorHistory.Value()
	if !sameCarrier(results[status.Participant], status.State) ||
		!sameCarrier(episodes[history.Participant], history.Episodes) ||
		len(behavior[history.Participant]) != len(history.Behavior) {
		t.Fatal("the initial episode state or history differed from the reference")
	}
}

func checkReferenceEpisodeStep(t *testing.T, owner *runtimeOwner, identity Identity, input ParticipantCommandInput, expected json.RawMessage) {
	t.Helper()
	command, err := ParticipantCommand(input)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.Submit(t.Context(), identity, Request{Command: command})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	if id == "" {
		t.Fatal("receipt has no operation ID")
	}
	checkReferenceOperation(t, "episode receipt", id, receipt, expected)
}

func referenceClock() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }

func seedReferenceSnapshot(t *testing.T, owner *runtimeOwner, store *startupStore) {
	t.Helper()
	owner.clock = referenceClock
	const initial = "http/GET--snapshot/ed6064341926e6a4d971007f7115c6a6106fc5b39eec5c02398650015776f33c.json"
	var before referenceResponse
	readOperationReference(t, initial, &before)
	if err := json.Unmarshal(before.Body, &store.snapshot.Snapshot); err != nil {
		t.Fatal(err)
	}
	store.snapshot.Revision = 0
}

func checkReferenceSnapshot(t *testing.T, owner *runtimeOwner, identity Identity, expected referenceResponse) {
	t.Helper()
	snapshot, err := owner.Snapshot(t.Context(), identity)
	if err != nil {
		t.Fatal(err)
	}
	if strconv.FormatInt(snapshot.Revision, 10) != expected.Headers["x-raes-snapshot-revision"] ||
		!sameCarrier(snapshot.Snapshot, expected.Body) {
		actual, encodeErr := json.Marshal(snapshot.Snapshot)
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		t.Errorf("snapshot at revision %d differs from the reference\ngot %s\nwant %s", snapshot.Revision, actual, expected.Body)
	}
}

func useReferenceProvisioner(t *testing.T, components *Components) {
	t.Helper()
	raw, err := os.ReadFile("../../../../contracts/realization-envelopes/reference-emulation/in-process-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var envelope binding.RealizationEnvelopeV1
	if decodeErr := json.Unmarshal(raw, &envelope); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	components.Provisioner, err = stub.NewProvisionerWithConfiguration(stub.Configuration{Envelope: &envelope})
	if err != nil {
		t.Fatal(err)
	}
}

func checkReferenceOperation(t *testing.T, name, id string, got any, reference json.RawMessage) {
	t.Helper()
	var expected map[string]json.RawMessage
	if err := json.Unmarshal(reference, &expected); err != nil {
		t.Fatal(err)
	}
	// Each runtime mints its own operation ID. The status must carry the receipt's ID.
	expected["operation_id"] = json.RawMessage(strconv.Quote(id))
	if !sameCarrier(got, expected) {
		actual, err := json.Marshal(got)
		if err != nil {
			t.Fatal(err)
		}
		t.Errorf("%s differs from the reference: %s", name, actual)
	}
}

func readOperationReference(t *testing.T, path string, result any) {
	t.Helper()
	raw, err := os.ReadFile("../../internal/parity/testdata/cases/" + path) // #nosec G304 -- Tests select fixed reference fixtures.
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(document.Result, result); err != nil {
		t.Fatal(err)
	}
}
