package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type planResultProvisioner struct {
	backend.Provisioner

	alter func(*runtimecontract.ApplyResult) error
}

func (provisioner planResultProvisioner) Apply(ctx context.Context, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	outcome, err := provisioner.Provisioner.Apply(ctx, plan, snapshot)
	if err == nil && outcome.Success {
		err = provisioner.alter(&outcome)
	}
	return outcome, err
}

func TestRuntimePlanRejectsUnownedSnapshotChanges(t *testing.T) {
	for _, fixture := range []struct {
		name  string
		alter func(*runtimecontract.ApplyResult) error
	}{
		{"runtime metadata", func(out *runtimecontract.ApplyResult) error {
			return setField(&out.Snapshot.Metadata, map[string]string{"owner": "backend"})
		}},
		{"unplanned resource", addUnplannedResultEntry},
		{"changed exact realization concern", replaceResultNodeKind},
		{"successful result without the planned resource", func(out *runtimecontract.ApplyResult) error {
			entries, _ := out.Snapshot.Entries.Value()
			delete(entries, "provision.node.server")
			return setField(&out.Snapshot.Entries, entries)
		}},
		{"undisclosed resource transition", func(out *runtimecontract.ApplyResult) error {
			out.ChangedAddresses = nil
			return nil
		}},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			owner, store, plan := plannerRuntime(t)
			owner.target.components.Provisioner = planResultProvisioner{owner.target.components.Provisioner, fixture.alter}
			registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
			if err != nil {
				t.Fatal(err)
			}
			command, err := PlanCommand(registered, Provisioning, false)
			if err != nil {
				t.Fatal(err)
			}
			before := store.snapshot.Revision
			receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command})
			id, _ := receipt.OperationId.Value()
			if err != nil || store.records[id] == nil {
				t.Fatalf("provisioning did not settle: %v", err)
			}
			status, _ := store.records[id].Status().State.Value()
			if status != "indeterminate" || before != store.snapshot.Revision {
				t.Fatalf("invalid result ended in %q at revision %d", status, store.snapshot.Revision)
			}
		})
	}
}

func TestRuntimePlanResultChecksInventoryLifecycle(t *testing.T) {
	const address = "evaluation.assertion.result"
	for _, row := range []struct {
		name, action                     string
		before, after, reported, allowed bool
	}{
		{"create an absent resource", "create", false, true, true, true},
		{"create an existing resource", "create", true, true, true, false},
		{"update an existing resource", "update", true, true, true, true},
		{"update an absent resource", "update", false, true, true, false},
		{"delete an existing resource", actionDelete, true, false, true, true},
		{"delete an absent resource", actionDelete, false, false, true, false},
		{"undefined transition", "unknown", true, true, true, false},
		{"unchanged without a resource", actionUnchanged, false, false, false, false},
		{"unchanged with a reported effect", actionUnchanged, true, true, true, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			entry := map[string]any{"address": address, "domain": evaluationDomain, "resource_type": "assertion"}
			var before, after map[string]any
			if row.before {
				before = entry
			}
			if row.after {
				after = entry
			}
			authority := planResultAuthority{domain: evaluationDomain, success: true,
				operations: map[string]any{address: map[string]any{"action": row.action, "resource_type": "assertion"}},
				reported:   map[string]bool{address: row.reported}}
			if allowed := authority.admitsEntry(address, before, after); allowed != row.allowed {
				t.Fatalf("inventory transition allowed = %t, want %t", allowed, row.allowed)
			}
		})
	}
}

func TestRuntimePlanResultCannotPublishEvidenceForAnotherPhase(t *testing.T) {
	const address = "orchestration.workflow.flow"
	evidence := map[string]any{address: map[string]any{"status": "running"}}
	for _, row := range []struct {
		name, domain, field, action string
		reported, allowed           bool
	}{
		{"planned workflow evidence", orchestrationDomain, "orchestration_results", "create", true, true},
		{"workflow evidence from evaluation", evaluationDomain, "orchestration_results", "create", true, false},
		{"evaluation evidence from orchestration", orchestrationDomain, "evaluation_results", "create", true, false},
		{"workflow evidence outside plan", orchestrationDomain, "orchestration_results", "", false, false},
		{"workflow evidence omitted from changes", orchestrationDomain, "orchestration_results", "update", false, false},
		{"provisioning readback from evaluation", evaluationDomain, "realization_observations", "update", true, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			authority := planResultAuthority{domain: row.domain,
				operations: map[string]any{address: map[string]any{"action": row.action}}, reported: map[string]bool{address: row.reported}}
			if allowed := authority.admitsField(row.field, nil, evidence); allowed != row.allowed {
				t.Fatalf("evidence publication allowed = %t, want %t", allowed, row.allowed)
			}
		})
	}
}

func replaceResultNodeKind(out *runtimecontract.ApplyResult) error {
	const address = "provision.node.server"
	entries, _ := out.Snapshot.Entries.Value()
	entry, err := transportObject(entries[address])
	if err != nil {
		return err
	}
	payload, _ := entry["payload"].(map[string]any)
	payload["node_kind"] = "container"
	var raw json.RawMessage
	if err := encodeTo(entry, &raw); err != nil {
		return err
	}
	entries[address] = raw
	return setField(&out.Snapshot.Entries, entries)
}

func TestRuntimeProvisioningPublishesOnlyBoundValueFreeCredentials(t *testing.T) {
	const planned = "synthetic-fixture-original"
	for _, fixture := range []struct {
		name, returned, state string
	}{
		{"matching", planned, stateSucceeded},
		{"changed", "synthetic-fixture-changed", stateIndeterminate},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			verifyRuntimeCredentialPublication(t, planned, fixture.returned, fixture.state)
		})
	}
}

func verifyRuntimeCredentialPublication(t *testing.T, planned, returned, want string) {
	t.Helper()
	const address = "provision.account.fixture"
	owner, store := emptyOwner(t)
	var plan binding.ProvisioningPlanV1
	if err := setField(&plan.Operations, []any{map[string]any{
		"action": "create", "address": address, "resource_type": "account-placement", "payload": syntheticAccountFixture(planned),
	}}); err != nil {
		t.Fatal(err)
	}
	commitment, err := owner.requestCommitment(provisioningDomain, plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	effect := effectRequest{kind: provisioningDomain, plan: plan, commitment: commitment,
		apply: func(_ context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			entry := map[string]any{"address": address, "domain": provisioningDomain, "resource_type": "account-placement",
				"status": "ready", "payload": syntheticAccountFixture(returned)}
			setErr := setField(&snapshot.Entries, map[string]any{address: entry})
			findings := []diagnostic.Diagnostic{{Code: "runtime.fixture-credential", Domain: provisioningDomain,
				Address: address, Message: returned, Severity: "warning"}}
			return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot, ChangedAddresses: []string{address}, Diagnostics: findings}, setErr
		}}
	receipt, _, err := owner.submitEffect(t.Context(), startupIdentity("operator"), effect)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	state, _ := store.records[id].Status().State.Value()
	snapshot, err := json.Marshal(store.snapshot.Snapshot)
	if err != nil || string(state) != want || bytes.Contains(snapshot, []byte("synthetic-fixture-")) ||
		(bytes.Contains(snapshot, []byte(`"value_present":true`))) != (want == stateSucceeded) {
		t.Fatalf("credential-bearing result settled as %q at revision %d", state, store.snapshot.Revision)
	}
	if state == stateSucceeded {
		checkCredentialFinding(t, store.records[id], address)
	}
}

func checkCredentialFinding(t *testing.T, record provider.OperationRecord, address string) {
	t.Helper()
	if bytes.Contains(record.JSON(), []byte("synthetic-fixture-")) {
		t.Fatal("an account diagnostic disclosed the fixture value")
	}
	findings, _ := record.Status().Diagnostics.Value()
	if len(findings) != 1 {
		t.Fatalf("retained %d account diagnostics", len(findings))
	}
	message, _ := findings[0].Message.Value()
	location, _ := findings[0].Address.Value()
	if message != "Backend reported an account credential diagnostic." || location != "/"+address {
		t.Fatalf("credential diagnostic reported %q at %q", message, location)
	}
}

func syntheticAccountFixture(value string) map[string]any {
	return map[string]any{"name": "fixture", "spec": map[string]any{"credential_bindings": []any{
		map[string]any{"credential_id": "fixture-login", "purpose": "primary-authentication", "auth_method": "password",
			"material": map[string]any{"classification": "secret_fixture", "value": value}},
	}}}
}

func TestRuntimeConcurrentRetrySharesOneClaim(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	owner.target.components.Provisioner = planResultProvisioner{owner.target.components.Provisioner, func(_ *runtimecontract.ApplyResult) error {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return nil
	}}
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, Provisioning, false)
	if err != nil {
		t.Fatal(err)
	}
	actor := startupIdentity("operator")
	request := Request{Command: command, IdempotencyKey: "concurrent-provisioning"}
	type outcome struct {
		receipt binding.OperationReceiptV1
		err     error
	}
	done := make(chan outcome, 1)
	go func() {
		receipt, err := owner.Submit(t.Context(), actor, request)
		done <- outcome{receipt, err}
	}()
	select {
	case <-entered:
	case result := <-done:
		t.Fatalf("initial submission ended before dispatch: %v", result.err)
	case <-t.Context().Done():
		t.Fatal("initial submission did not dispatch")
	}
	replay, replayErr := owner.Submit(t.Context(), actor, request)
	checkActiveOperationIsolation(t, owner, actor, request, replay)
	stopErr := owner.StopAdmission(t.Context(), actor)
	close(release)
	initial := <-done
	if replayErr != nil || initial.err != nil || stopErr != nil || !sameCarrier(replay, initial.receipt) ||
		calls.Load() != 1 || store.snapshot.Revision != 13 {
		t.Fatalf("initial error %v, replay error %v, stop error %v, backend calls %d, revision %d",
			initial.err, replayErr, stopErr, calls.Load(), store.snapshot.Revision)
	}
	checkActiveClaimSettlesAfterStop(t, owner, actor, initial.receipt)
}

func checkActiveClaimSettlesAfterStop(t *testing.T, owner *runtimeOwner, actor Identity, receipt binding.OperationReceiptV1) {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), actor, id)
	state, _ := status.State.Value()
	if err != nil || state != stateSucceeded {
		t.Fatalf("admission stop interrupted the accepted effect: %q, %v", state, err)
	}
}

func checkActiveOperationIsolation(t *testing.T, owner *runtimeOwner, actor Identity, request Request, receipt binding.OperationReceiptV1) {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), actor, id)
	state, _ := status.State.Value()
	if err != nil || state != stateRunning {
		t.Errorf("read during backend mutation did not return its running receipt: %v", err)
	}
	request.IdempotencyKey = "unrelated-provisioning"
	if _, err := owner.Submit(t.Context(), actor, request); !errors.Is(err, provider.ErrAdmissionStopped) {
		t.Errorf("a second mutation was admitted during the first: %v", err)
	}
}

func TestRuntimeRejectsUnboundMaterializationReport(t *testing.T) {
	owner, store, plan := plannerRuntime(t)
	owner.target.components.Provisioner = planResultProvisioner{owner.target.components.Provisioner, func(outcome *runtimecontract.ApplyResult) error {
		report, err := runtimecontract.NewMaterializationSubmission([]byte("name: unrelated-materialization\n"))
		if err == nil {
			outcome.MaterializationAttestation = &report
		}
		return err
	}}
	registered, err := owner.RegisterPlannerProducedPlan(t.Context(), plan)
	if err != nil {
		t.Fatal(err)
	}
	command, err := PlanCommand(registered, Provisioning, false)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command})
	id, _ := receipt.OperationId.Value()
	if err != nil || store.records[id] == nil {
		t.Fatalf("provisioning did not settle: %v", err)
	}
	state, _ := store.records[id].Status().State.Value()
	attestations, _ := store.snapshot.Snapshot.MaterializationAttestations.Value()
	entries, _ := store.snapshot.Snapshot.Entries.Value()
	if state != "failed" || len(attestations) != 0 || entries["provision.node.server"] == nil {
		t.Fatalf("unbound materialization settled in %q, with %d archive references and %d residual entries", state, len(attestations), len(entries))
	}
}

func addUnplannedResultEntry(out *runtimecontract.ApplyResult) error {
	const foreign = "provision.node.foreign"
	entries, _ := out.Snapshot.Entries.Value()
	entry, err := transportObject(entries["provision.node.server"])
	if err != nil {
		return err
	}
	entry["address"] = foreign
	raw, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	entries[foreign] = raw
	out.ChangedAddresses = append(slices.Clone(out.ChangedAddresses), foreign)
	return setField(&out.Snapshot.Entries, entries)
}

func TestRuntimePlanRequiresTheOriginalResourceForUnchangedCompletion(t *testing.T) {
	const address = "provision.node.server"
	var plan binding.ProvisioningPlanV1
	if err := setField(&plan.Operations, []any{map[string]any{
		"address": address, "action": actionUnchanged, "resource_type": "node", "payload": map[string]string{"name": "server"},
	}}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name, resource string
		want           bool
	}{
		{"expected resource", "server", true},
		{"different resource identity", "renamed", false},
		{"absent resource", "", false},
	} {
		t.Run(row.name, func(t *testing.T) {
			entries := map[string]any{}
			if row.resource != "" {
				entries[address] = map[string]any{"address": address, "domain": provisioningDomain, "resource_type": "node",
					"status": "applied", "payload": map[string]string{"name": row.resource}}
			}
			var snapshot binding.RuntimeSnapshotV1
			if err := setField(&snapshot.Entries, entries); err != nil {
				t.Fatal(err)
			}
			result := runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}
			if allowed := planResultMatches(plan, snapshot, result); allowed != row.want {
				t.Fatalf("unchanged operation admission = %t, want %t", allowed, row.want)
			}
		})
	}
}

func TestRuntimePlanResultFieldsRequireTheirDomainAndReportedOperation(t *testing.T) {
	for _, row := range []struct {
		field  string
		domain string
	}{
		{"orchestration_results", orchestrationDomain},
		{"orchestration_history", orchestrationDomain},
		{"evaluation_results", evaluationDomain},
		{"evaluation_history", evaluationDomain},
		{"proposition_truth_results", evaluationDomain},
	} {
		t.Run(row.field, func(t *testing.T) {
			const target, other = "selected", "other"
			before := map[string]any{target: "pending", other: "retained"}
			after := map[string]any{target: "complete", other: "retained"}
			authorized := planResultAuthority{domain: row.domain, operations: map[string]any{target: map[string]any{"action": "update"}},
				reported: map[string]bool{target: true}}
			if !authorized.admitsField(row.field, before, after) {
				t.Fatal("result for the reported operation was refused")
			}
			foreign := authorized
			foreign.domain = provisioningDomain
			if foreign.admitsField(row.field, before, after) {
				t.Fatal("a provisioning plan changed another result domain")
			}
			unreported := authorized
			unreported.reported = nil
			if unreported.admitsField(row.field, before, after) {
				t.Fatal("an unreported result change was admitted")
			}
			after[other] = "unexpected change"
			if authorized.admitsField(row.field, before, after) {
				t.Fatal("the plan changed a result outside its operations")
			}
		})
	}
}
