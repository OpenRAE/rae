package control

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
)

func TestAdapterOwnerFactsComeFromTheAdmittedRuntime(t *testing.T) {
	owner, _ := emptyOwner(t)
	info, err := OwnerInfo(owner)
	if err != nil {
		t.Fatal(err)
	}
	if info.RunScope != owner.scope || info.TargetName != "stub" || info.TargetRef != "target:stub" || info.Profile != profile.P1 || info.Supervision != owner.supervision {
		t.Fatalf("owner facts = %+v, want the admitted target, profile and supervision", info)
	}
	if _, err := OwnerInfo(nil); err == nil {
		t.Fatal("nil runtime obtained owner facts")
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OwnerInfo(owner); err == nil {
		t.Fatal("closed runtime obtained usable owner facts")
	}
}

func TestPlanDocumentAdmissionKeepsPlannerAndOwnerAuthority(t *testing.T) {
	owner, _, plan := plannerRuntime(t)
	raw, err := json.Marshal(plan.Provisioning())
	if err != nil {
		t.Fatal(err)
	}
	if command, checkErr := PlanDocumentCommand(t.Context(), owner, Provisioning, raw); checkErr == nil || command != nil {
		t.Fatal("a serialized plan obtained authority before registration")
	}
	if _, checkErr := owner.RegisterPlannerProducedPlan(t.Context(), plan); checkErr != nil {
		t.Fatal(checkErr)
	}
	command, err := PlanDocumentCommand(t.Context(), owner, Provisioning, raw)
	if err != nil || command == nil {
		t.Fatalf("registered phase was refused: %v", err)
	}
	other, _ := emptyOwner(t)
	if command, checkErr := PlanDocumentCommand(t.Context(), other, Provisioning, raw); checkErr == nil || command != nil {
		t.Fatal("registered phase crossed its runtime owner boundary")
	}
	var document map[string]any
	if checkErr := json.Unmarshal(raw, &document); checkErr != nil {
		t.Fatal(checkErr)
	}
	operations, ok := document["operations"].([]any)
	if !ok || len(operations) == 0 {
		t.Fatal("the fixture needs a nonempty plan")
	}
	operation, ok := operations[0].(map[string]any)
	if !ok {
		t.Fatal("the fixture needs an operation object")
	}
	operation["address"] = "provisioning.compute.other"
	changed, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	if command, err := PlanDocumentCommand(t.Context(), owner, Provisioning, changed); err == nil || command != nil {
		t.Fatal("changed phase content borrowed another plan's authority")
	}
}

func TestEmptyPlanDocumentUsesNormalRuntimeSubmission(t *testing.T) {
	owner, ledger, _ := plannerRuntimeSource(t, "name: empty\nnodes: {}\n")
	command, err := PlanDocumentCommand(t.Context(), owner, Provisioning, []byte(`{"operations":[],"diagnostics":[],"realization_authority":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Command: command, IdempotencyKey: "empty-http-plan"}
	before := ledger.snapshot.Revision
	receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), request)
	if err != nil || len(ledger.records) != 1 || ledger.snapshot.Revision != before+1 {
		t.Fatalf("empty plan produced %d records at revision %d: %v", len(ledger.records), ledger.snapshot.Revision, err)
	}
	replayed, err := owner.Submit(t.Context(), startupIdentity("operator"), request)
	if err != nil || !sameCarrier(receipt, replayed) || len(ledger.records) != 1 {
		t.Fatalf("empty plan replay changed the retained claim: %v", err)
	}
	_, invalid := PlanDocumentCommand(t.Context(), owner, PlanPhase("invalid"), []byte(`{}`))
	if invalid == nil {
		t.Fatal("unknown phase obtained a command")
	}
	if _, err := PlanDocumentCommand(t.Context(), owner, Provisioning, []byte(`{"operations":[],"observation_demands":[{}]}`)); err == nil {
		t.Fatal("an observation demand bypassed admission")
	}
	if category, _ := fault.CategoryOf(invalid); category != fault.InvalidInput {
		t.Fatalf("invalid phase category = %q, want invalid input", category)
	}
}

func TestPlanDocumentRejectsUnregisteredInventoryRefresh(t *testing.T) {
	owner, _, collector, plan := inventoryRefreshRuntime(t)
	if err := setField(&plan.Operations, []any{}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanDocumentCommand(t.Context(), owner, Provisioning, raw)
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || command != nil || collector.calls != 0 {
		t.Fatalf("unregistered refresh: command=%T calls=%d error=%v", command, collector.calls, err)
	}
}

func TestPlanDocumentPreservesRegisteredInventoryRefresh(t *testing.T) {
	owner, _, plan := plannerRuntime(t)
	if _, err := owner.RegisterPlannerProducedPlan(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	phase := plan.Provisioning()
	if err := setField(&phase.InventoryRefresh, true); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(phase)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanDocumentCommand(t.Context(), owner, Provisioning, raw)
	if err != nil {
		t.Fatal(err)
	}
	bound, ok := command.(planCommand)
	if !ok || !bound.refresh || bound.plan == nil {
		t.Fatalf("refresh command=%+v", command)
	}
}

func TestPlanDocumentRejectsEffectCapableEmptyPhases(t *testing.T) {
	owner, _, plan := plannerRuntime(t)
	_, ledger, collector, materialization := inventoryRefreshRuntime(t)
	if collector.calls != 0 || len(ledger.records) != 0 {
		t.Fatal("fixture must start without effects")
	}
	source, _ := materialization.MaterializationSource.Value()
	for _, phase := range []PlanPhase{Provisioning, Orchestration, Evaluation} {
		for _, modifier := range []string{"materialization_source", "augmentation_scope_required"} {
			t.Run(string(phase)+"/"+modifier, func(t *testing.T) {
				assertEffectCapableEmptyPhaseRefused(t, owner, plan, phase, modifier, source)
			})
		}
	}
}

func assertEffectCapableEmptyPhaseRefused(t *testing.T, owner *runtimeOwner, plan planning.ExecutionPlan, phase PlanPhase, modifier string, source json.RawMessage) {
	t.Helper()
	raw, err := json.Marshal(phaseDocument(plan, phase))
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err = json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	document["operations"], document["observation_demands"] = []any{}, []any{}
	document[modifier] = true
	if modifier == "materialization_source" {
		document[modifier] = source
	}
	raw, err = json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanDocumentCommand(t.Context(), owner, phase, raw)
	if category, _ := fault.CategoryOf(err); category != fault.Authorization || command != nil {
		t.Fatalf("effect-capable empty phase: command=%T error=%v", command, err)
	}
}

func TestAdministrativeParticipantReadsUseReadRolesWithoutControllerAuthority(t *testing.T) {
	owner, _ := emptyOwner(t)
	const participant, episode = "participants.blue.rl", "administrative-read"
	initializeParticipantProjectionEpisode(t, owner, policyTestIdentity{startupIdentity("operator"), participant, "controller"}, participant, episode)
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"operator", "backend", "auditor"} {
		actor := admissionBoundaryIdentity{startupIdentity: startupIdentity("operator"), scopes: []string{"role:" + role}}
		view, _, err := service.ReadStatus(t.Context(), actor, participant, ParticipantViewScope{})
		if err != nil || view == nil {
			t.Fatalf("administrative %s read was refused: %v", role, err)
		}
	}
}

func TestEmptyPlanDocumentRefusesAForeignRun(t *testing.T) {
	owner, ledger := emptyOwner(t)
	command, err := PlanDocumentCommand(t.Context(), owner, Provisioning, []byte(`{"operations":[],"realization_authority":[],"run_id":"foreign"}`))
	if err != nil {
		t.Fatal(err)
	}
	before := ledger.snapshot.Revision
	_, err = owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command, IdempotencyKey: "foreign-run"})
	if category, _ := fault.CategoryOf(err); category != fault.Conflict || len(ledger.records) != 0 || ledger.snapshot.Revision != before {
		t.Fatalf("foreign run: records=%d revision=%d error=%v", len(ledger.records), ledger.snapshot.Revision, err)
	}
}
