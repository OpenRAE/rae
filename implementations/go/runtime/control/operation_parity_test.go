package control

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

const referenceTrace = "52367a6622b19f08825e915fad80c542ad4f4c34dbcebad9f5007994b3e39208.json"

var referenceOperationID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type referenceOperator struct{ startupIdentity }

func (referenceOperator) AuthorizationScopes() []string {
	return []string{"role:operator", "role:auditor", "role:backend"}
}

type referenceResponse struct {
	Body       json.RawMessage   `json:"body"`
	Headers    map[string]string `json:"headers"`
	StatusCode int               `json:"status_code"`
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
	var recordedID string
	if err := json.Unmarshal(expected["operation_id"], &recordedID); err != nil ||
		!referenceOperationID.MatchString(recordedID) || !referenceOperationID.MatchString(id) {
		t.Fatalf("%s operation IDs must both be UUIDv4, got %q and recorded %q", name, id, recordedID)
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
