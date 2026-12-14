package control

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type preparationBackend struct {
	backend.Provisioner

	tamper            bool
	applies           int
	preparedOperation json.RawMessage
}

func (b *preparationBackend) Prepare(_ context.Context, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.RealizationPreparation, error) {
	b.preparedOperation, _ = plan.OperationId.Value()
	rows, _ := plan.Operations.Value()
	operations := make([]runtimecontract.ProvisionOperation, 0, len(rows))
	for _, row := range rows {
		payload, _ := row.Payload.Value()
		owned, err := transportObject(payload)
		if err != nil {
			return runtimecontract.RealizationPreparation{}, err
		}
		operation := runtimecontract.ProvisionOperation{Payload: owned}
		operation.Action, _ = row.Action.Value()
		operation.Address, _ = row.Address.Value()
		operation.ResourceType, _ = row.ResourceType.Value()
		operation.OrderingDependencies, _ = row.OrderingDependencies.Value()
		operation.RefreshDependencies, _ = row.RefreshDependencies.Value()
		operations = append(operations, operation)
	}
	notice := diagnostic.Diagnostic{Code: "test.prepare-advice", Domain: "runtime", Address: "/runtime/prepare", Message: "The backend supplied an advisory.", Severity: "warning"}
	preparation, err := runtimecontract.PrepareForRequest(plan, snapshot, operations, true, []diagnostic.Diagnostic{notice})
	if b.tamper {
		preparation.PredecessorDigest = digest.SHA256([]byte("different predecessor"))
	}
	return preparation, err
}

func (b *preparationBackend) Apply(ctx context.Context, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	b.applies++
	return b.Provisioner.Apply(ctx, plan, snapshot)
}

func TestRuntimePreparedProvisioningBindsPredecessor(t *testing.T) {
	for _, tc := range []struct {
		name    string
		tamper  bool
		state   string
		applies int
	}{
		{"matching", false, "succeeded", 1},
		{"changed", true, "failed", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkPreparedProvisioning(t, tc.tamper, tc.state, tc.applies)
		})
	}
}

func checkPreparedProvisioning(t *testing.T, tamper bool, wantState string, wantApplies int) {
	t.Helper()
	owner, store, plan, component := preparedProvisioningRuntime(t, tamper)
	if !declared(plan.Provisioning().Preparation) {
		t.Fatal("planner did not produce an open-realization preparation")
	}
	command := preparedProvisioningCommand(t, owner, plan)
	receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command, IdempotencyKey: "prepared"})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	status := store.records[id].Status()
	state, _ := status.State.Value()
	if string(state) != wantState || component.applies != wantApplies {
		diagnostics, _ := status.Diagnostics.Value()
		t.Fatalf("state = %q, apply calls = %d, diagnostics = %v", state, component.applies, diagnostics)
	}
	diagnostics, _ := status.Diagnostics.Value()
	advisories := 0
	for _, notice := range diagnostics {
		code, _ := notice.Code.Value()
		if code == "extension.diagnostic" {
			checkProjectedDiagnostic(t, notice, "warning")
			advisories++
		}
	}
	if !tamper && advisories != 1 || tamper && advisories != 0 {
		t.Fatalf("admitted preparation advisory count = %d", advisories)
	}
}

//nolint:ireturn // The planner returns a sealed execution plan.
func preparedProvisioningRuntime(t *testing.T, tamper bool) (*runtimeOwner, *startupStore, planning.ExecutionPlan, *preparationBackend) {
	t.Helper()
	var component *preparationBackend
	owner, store, plan := plannerRuntimeConfigured(t, "name: example\nnodes: {server: {type: compute}}\n",
		func(manifest *binding.BackendManifestV2, components *Components, options *planning.Options) {
			configureTestPreparation(t, manifest, options)
			prepared, err := stub.NewProvisionerWithConfiguration(stub.Configuration{Envelope: options.RealizationEnvelope})
			if err != nil {
				t.Fatal(err)
			}
			component = &preparationBackend{Provisioner: prepared, tamper: tamper}
			components.Provisioner = component
		})
	return owner, store, plan, component
}

func TestRuntimeProviderReceivesOnlyPredecessorBoundPreparation(t *testing.T) {
	for _, row := range []struct {
		name   string
		tamper bool
	}{
		{"matching predecessor", false},
		{"foreign predecessor", true},
	} {
		t.Run(row.name, func(t *testing.T) {
			checkProviderPreparation(t, row.tamper)
		})
	}
}

func checkProviderPreparation(t *testing.T, tamper bool) {
	t.Helper()
	owner, store, plan, preparer := preparedProvisioningRuntime(t, tamper)
	component := installProviderResultBackend(t, owner, store, false)
	component.terminalAbsent = stateFailed
	owner.evidence, owner.generation = providerExecutionEvidence{}, 1
	command := preparedProvisioningCommand(t, owner, plan)
	receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command, IdempotencyKey: "prepared-provider"})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	accepted, _ := receipt.Accepted.Value()
	if accepted == tamper || !sameCarrier(preparer.preparedOperation, id) || preparer.applies != 0 {
		t.Fatal("provider admission changed the prepared operation identity or ran the native provisioner")
	}
	if tamper {
		if len(store.records) != 0 || component.checks != 0 || component.starts != 0 {
			t.Fatal("preparation against a foreign predecessor reached provider admission")
		}
		return
	}
	checkPreparedProviderRecord(t, store.records[id], id, component)
}

//nolint:ireturn // PlanCommand returns a sealed runtime command.
func preparedProvisioningCommand(t *testing.T, owner *runtimeOwner, plan planning.ExecutionPlan) Command {
	t.Helper()
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, Provisioning, false)
	if err != nil {
		t.Fatal(err)
	}
	return command
}

func checkPreparedProviderRecord(t *testing.T, record provider.OperationRecord, id string, component *providerExecutionTestBackend) {
	t.Helper()
	if record == nil || component.starts != 1 {
		t.Fatal("admitted preparation did not produce exactly one provider invocation")
	}
	invocation := provider.OperationData(record).Invocation
	if invocation == nil {
		t.Fatal("prepared operation lost its invocation")
	}
	command, _ := invocation.Request.Command.Value()
	artifact, _ := command.ArtifactId.Value()
	state, _ := record.Status().State.Value()
	if artifact != id || state != stateFailed || invocation.Reserved {
		t.Fatalf("provider invocation did not settle with its prepared identity: %q, %q", artifact, state)
	}
}

func configureTestPreparation(t *testing.T, manifest *binding.BackendManifestV2, options *planning.Options) {
	t.Helper()
	raw, err := os.ReadFile("../../../../contracts/fixtures/realization-envelope/realization-envelope-v1/valid/generic.json")
	if err != nil {
		t.Fatal(err)
	}
	validator, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	raw, err = admission.SealFixture(validator, "realization-envelope-v1", "valid", raw, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	var envelope binding.RealizationEnvelopeV1
	if decodeErr := json.Unmarshal(raw, &envelope); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	id, _ := envelope.Id.Value()
	hash, _ := envelope.Digest.Value()
	configuration, _ := envelope.Configuration.Value()
	configurationHash, _ := configuration.ConfigurationDigest.Value()
	document, err := transportObject(*manifest)
	if err != nil {
		t.Fatal(err)
	}
	versions, ok := document["supported_contract_versions"].([]any)
	if !ok {
		t.Fatal("manifest has no contract version list")
	}
	document["supported_contract_versions"] = append(versions, "backend-realization-preparation-v1")
	declarations, ok := document["realization_support"].([]any)
	if !ok || len(declarations) == 0 {
		t.Fatal("manifest has no realization support declarations")
	}
	support, ok := declarations[0].(map[string]any)
	if !ok {
		t.Fatal("first realization support declaration is invalid")
	}
	support["support_mode"] = "open-realization"
	constraints, _ := support["supported_constraint_kinds"].([]any)
	requirements, _ := support["supported_exact_requirement_kinds"].([]any)
	support["supported_constraint_kinds"] = append(constraints, "runtime-database-services", "runtime-environment")
	support["supported_exact_requirement_kinds"] = append(requirements, "runtime-database-services", "runtime-environment")
	support["observation_capabilities"] = map[string]any{
		"runtime-database-services": map[string]string{"verification_scope": "configuration", "observation_strength": "guest-observed"},
		"runtime-environment":       map[string]string{"verification_scope": "configuration", "observation_strength": "guest-observed"},
	}
	contract, _ := envelope.ContractId.Value()
	version, _ := envelope.SchemaVersion.Value()
	document["realization_envelope"] = map[string]string{"contract_id": contract, "schema_version": version,
		"envelope_id": id, "digest": hash, "configuration_digest": configurationHash}
	if err := encodeTo(document, manifest); err != nil {
		t.Fatal(err)
	}
	options.RealizationEnvelope = &envelope
}

func TestPreparedProvisioningAllowsOnlySelectedEntryChanges(t *testing.T) {
	const stable, recreated, removed = "provision.node.stable", "provision.node.recreated", "provision.node.removed"
	entry := map[string]any{"kind": "node", "payload": map[string]any{"state": "present"}}
	var baseline binding.RuntimeSnapshotV1
	if err := setField(&baseline.Entries, map[string]any{stable: entry, removed: entry}); err != nil {
		t.Fatal(err)
	}
	var plan binding.ProvisioningPlanV1
	if err := setField(&plan.Operations, []any{
		map[string]string{"address": stable, "action": actionUnchanged},
		map[string]string{"address": recreated, "action": "create"},
		map[string]string{"address": removed, "action": actionDelete},
	}); err != nil {
		t.Fatal(err)
	}
	var snapshot binding.RuntimeSnapshotV1
	if err := setField(&snapshot.Entries, map[string]any{stable: entry, recreated: entry}); err != nil {
		t.Fatal(err)
	}
	checkPreparedEntryChanges(t, plan, baseline, snapshot)
}

func checkPreparedEntryChanges(t *testing.T, plan binding.ProvisioningPlanV1, baseline, snapshot binding.RuntimeSnapshotV1) {
	t.Helper()
	for _, row := range []struct {
		name    string
		allowed bool
		change  func(map[string]json.RawMessage, *runtimecontract.ApplyResult)
	}{
		{"selected changes", true, func(map[string]json.RawMessage, *runtimecontract.ApplyResult) {}},
		{"equivalent encoding of a stable entry", true, func(entries map[string]json.RawMessage, _ *runtimecontract.ApplyResult) {
			entries["provision.node.stable"] = json.RawMessage(`{ "payload": { "state": "present" }, "kind": "node" }`)
		}},
		{"removed stable entry", false, func(entries map[string]json.RawMessage, _ *runtimecontract.ApplyResult) {
			delete(entries, "provision.node.stable")
		}},
		{"unselected new entry", false, func(entries map[string]json.RawMessage, _ *runtimecontract.ApplyResult) {
			entries["provision.node.foreign"] = entries["provision.node.stable"]
		}},
		{"retained successful deletion", false, func(entries map[string]json.RawMessage, _ *runtimecontract.ApplyResult) {
			entries["provision.node.removed"] = entries["provision.node.stable"]
		}},
		{"reported an unrelated change", false, func(_ map[string]json.RawMessage, result *runtimecontract.ApplyResult) {
			result.ChangedAddresses = append(result.ChangedAddresses, "provision.node.stable")
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			candidate, err := isolatedSnapshot(snapshot)
			if err != nil {
				t.Fatal(err)
			}
			entries, _ := candidate.Entries.Value()
			result := runtimecontract.ApplyResult{Success: true, Snapshot: candidate, ChangedAddresses: []string{"provision.node.recreated", "provision.node.removed"}}
			row.change(entries, &result)
			if got := preparedEntryChanges(plan, baseline, result); got != row.allowed {
				t.Fatalf("prepared delivery allowance = %t, want %t", got, row.allowed)
			}
		})
	}
}
