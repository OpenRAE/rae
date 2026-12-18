package parity

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/httpapi"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type httpExecutionParticipant struct {
	backend.ControlledAutonomousParticipantRuntime

	state binding.ParticipantExecutionServiceStateV1
}

func (p *httpExecutionParticipant) ExecutionState(context.Context, string, binding.RuntimeSnapshotV1) (binding.ParticipantExecutionServiceStateV1, error) {
	return p.state, nil
}

func TestHTTPExecutionStateRetainsExactlyOneAudit(t *testing.T) {
	const scope = "participant.execution-policy.operator"
	ctx := t.Context()
	target, state := httpExecutionTarget(t, scope)
	ledger := store.NewMemory()
	plane, err := control.New(target, control.Options{Store: ledger, Clock: participantFixtureClock, Authority: participantFixtureAuthority{}, EnforceFinalSinkFlowControl: new(false)})
	if err != nil {
		t.Fatal(err)
	}
	cut, err := ledger.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	services, err := json.Marshal(map[string]binding.ParticipantExecutionServiceStateV1{scope: state})
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(services, &cut.Snapshot.ParticipantExecutionServices); err != nil {
		t.Fatal(err)
	}
	cut, err = ledger.SaveSnapshot(ctx, cut.Snapshot, cut.Revision)
	if err != nil {
		t.Fatal(err)
	}
	security := httpapi.DefaultSecurity()
	security.BearerTokens = map[string]httpapi.Principal{"reader": {Identity: "operator", TargetName: "stub", Roles: []httpapi.Role{httpapi.Operator}}}
	handler, err := httpapi.New(plane, httpapi.Options{Security: &security})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := handler.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	request := httptest.NewRequestWithContext(ctx, "GET", "/participant-executions/"+scope, nil)
	request.Header.Set("Authorization", "Bearer reader")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	events, err := ledger.ReadAudit(ctx)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range events {
		if event.Action == "get_participant_execution_state" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("retained %d execution-state read events, want 1", count)
	}
}

//nolint:ireturn // Boundary fixture uses the sealed native target.
func httpExecutionTarget(t *testing.T, scope string) (control.Target, binding.ParticipantExecutionServiceStateV1) {
	t.Helper()
	manifest, err := participantFixtureManifest()
	if err != nil {
		t.Fatal(err)
	}
	provisioner, err := stub.NewProvisioner()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator, err := stub.NewOrchestrator()
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err := stub.NewEvaluator()
	if err != nil {
		t.Fatal(err)
	}
	component := &httpExecutionParticipant{}
	raw, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-execution-service-state-v1/valid/running-ready.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &component.state); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal([]byte(`"`+scope+`"`), &component.state.ExecutionScopeRef); err != nil {
		t.Fatal(err)
	}
	target, err := control.NewTarget(manifest, control.Components{Provisioner: provisioner, Orchestrator: orchestrator, Evaluator: evaluator, Participant: component})
	if err != nil {
		t.Fatal(err)
	}

	return target, component.state
}
