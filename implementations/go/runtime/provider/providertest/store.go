// Package providertest checks implementations of the runtime provider contract.
package providertest

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	target         = "target:stub"
	run            = "run:default"
	actor          = "operator"
	bindingDigest  = "sha256:eff763cf90d618b6436c05aaf5ba3f0efa332cd9700313d19405be1e29e49afc"
	timestamp      = "2026-01-01T00:00:00Z"
	operation      = "f4a89026-2e45-429a-9655-1e178c8c76b4"
	otherOperation = "4a2d4d47-1314-4a05-87c9-1c255738a534"
)

// TestStore runs the contract on fresh stores with their required owner leases.
func TestStore(t *testing.T, open func(t *testing.T) provider.AtomicStore) {
	cases := []struct {
		name string
		test func(*testing.T, provider.AtomicStore)
	}{
		{"scope, capabilities, and revision", testSnapshot},
		{"workflow history retirement", testWorkflowHistoryRetirement},
		{"atomic claim and retry", testClaims},
		{"terminal and audit cut", testTerminal},
		{"generation and admission stop", testGenerationStop},
		{"credential projection", testCredentials},
		{"durable decision replay", testDecisions},
		{"audit refusal", testAuditRefusal},
		{"mixed claim exclusion", testMixedClaimExclusion},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := open(t)
			t.Cleanup(func() {
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			})
			if err := store.AdmitRuntime(t.Context(), target, run); err != nil {
				t.Fatal(err)
			}
			c.test(t, store)
		})
	}
}

func testSnapshot(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	capabilities := store.Capabilities().Values()
	declared := map[profile.Capability]bool{}
	for _, capability := range capabilities {
		declared[capability] = true
	}
	for _, required := range []profile.Capability{profile.StoreAtomicClaims, profile.StoreAtomicTerminal, profile.StoreRevisionCAS, profile.StoreAudit, profile.StoreScopeBound} {
		if !declared[required] {
			t.Errorf("capabilities = %v, want %s", capabilities, required)
		}
	}
	if declared[profile.StoreDurable] == declared[profile.StoreEphemeral] || declared[profile.StoreOwnerLease] != declared[profile.StoreDurable] {
		t.Errorf("inconsistent provider capabilities %v", capabilities)
	}
	if _, err := provider.RuntimeStoreDigest(store.Identity()); err != nil {
		t.Fatal(err)
	}
	if err := store.AdmitRuntime(t.Context(), target, "run:other"); err == nil {
		t.Fatal("second scope was admitted")
	}
	state, err := store.LoadSnapshotState(t.Context())
	if err != nil || state.Revision != 0 {
		t.Fatalf("initial revision = %d, %v, want 0, nil", state.Revision, err)
	}
	var candidate binding.RuntimeSnapshotV1
	decode(t, `{"metadata":{"counter":1}}`, &candidate)
	saved, err := store.SaveSnapshot(t.Context(), candidate, state.Revision)
	if err != nil || saved.Revision != 1 {
		t.Fatalf("saved revision = %d, %v, want 1, nil", saved.Revision, err)
	}
	values, _ := candidate.Metadata.Value()
	values["counter"] = []byte("9")
	values, _ = saved.Snapshot.Metadata.Value()
	values["counter"] = []byte("8")
	got, err := store.LoadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	values, _ = got.Metadata.Value()
	if string(values["counter"]) != "1" {
		t.Fatalf("retained counter = %s, want 1", values["counter"])
	}
	if _, err := store.SaveSnapshot(t.Context(), candidate, state.Revision); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("stale revision = %v, want conflict", err)
	}
}

func testWorkflowHistoryRetirement(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	const first = "orchestration.workflow.first"
	const second = "orchestration.workflow.second"
	const event = `[{"event_type":"workflow_started","timestamp":"` + timestamp + `","origin":"runtime","invocation_id":"initial"}]`
	var initial binding.RuntimeSnapshotV1
	decode(t, `{"entries":{
		"`+first+`":{"address":"`+first+`","domain":"orchestration","resource_type":"workflow","payload":{},"status":"loaded"},
		"`+second+`":{"address":"`+second+`","domain":"orchestration","resource_type":"workflow","payload":{},"status":"loaded"}},
		"orchestration_history":{"`+first+`":`+event+`,"`+second+`":`+event+`}}`, &initial)
	state, err := store.SaveSnapshot(t.Context(), initial, 0)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := state.Snapshot
	entries, _ := snapshot.Entries.Value()
	history, _ := snapshot.OrchestrationHistory.Value()
	delete(entries, first)
	delete(history, first)
	retired, err := store.SaveSnapshot(t.Context(), snapshot, state.Revision)
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	history, _ = got.OrchestrationHistory.Value()
	if _, exists := history[first]; exists || len(history[second]) != 1 {
		t.Fatal("workflow deletion changed the wrong history streams")
	}
	if _, err := store.SaveSnapshot(t.Context(), initial, retired.Revision); err != nil {
		t.Fatalf("retired history blocked reuse of the workflow address: %v", err)
	}
}

func testClaims(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	ctx := t.Context()
	candidate := record(t, operation, "running", run, "x", bindingDigest)
	other := record(t, otherOperation, "running", run, "x", bindingDigest)
	results := make(chan error, 2)
	ids := make(chan string, 2)
	for _, input := range []provider.OperationRecord{candidate, other} {
		go func() {
			out, err := store.ClaimRecord(ctx, input, provider.ClaimOptions{})
			if err != nil {
				results <- err
				return
			}
			id, _ := out.Receipt().OperationId.Value()
			ids <- id
			results <- nil
		}()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if first, second := <-ids, <-ids; first != second {
		t.Fatalf("claim IDs = %s, %s, want one incumbent", first, second)
	}
	rows, err := store.LoadRecords(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("record count = %d, %v, want 1, nil", len(rows), err)
	}
	conflict := record(t, otherOperation, "running", run, "x", strings.Replace(bindingDigest, "eff7", "aff7", 1))
	if _, err := store.ClaimRecord(ctx, conflict, provider.ClaimOptions{}); !errors.Is(err, provider.ErrIdempotencyConflict) {
		t.Fatalf("claim with changed fingerprint = %v, want idempotency conflict", err)
	}
	foreign := record(t, otherOperation, "running", "run:other", "x", bindingDigest)
	if _, err := store.ClaimRecord(ctx, foreign, provider.ClaimOptions{}); err == nil {
		t.Fatal("foreign run was admitted")
	}
}

func testTerminal(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	ctx := t.Context()
	before := record(t, operation, "running", run, "terminal", bindingDigest)
	after := record(t, operation, "succeeded", run, "terminal", bindingDigest)
	if _, err := store.ClaimRecord(ctx, before, provider.ClaimOptions{}); err != nil {
		t.Fatal(err)
	}
	state, err := store.LoadSnapshotState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	commit := provider.TerminalCommit{Snapshot: credentialSnapshot(t), Record: after, Mode: provider.SnapshotBearing, ExpectedRevision: state.Revision + 1}
	if _, commitErr := store.CommitTerminalOperation(ctx, commit); !errors.Is(commitErr, provider.ErrConflict) {
		t.Fatalf("stale commit = %v, want conflict", commitErr)
	}
	rows, err := store.LoadRecords(ctx)
	if err != nil || !provider.RecordsEqual(rows[operation], before) {
		t.Fatalf("stale commit left record %v, want original", err)
	}
	audit, err := store.ReadAudit(ctx)
	if err != nil || len(audit) != 0 {
		t.Fatalf("stale commit audit = %v, %v, want empty", audit, err)
	}
	commit.ExpectedRevision = state.Revision
	for range 2 {
		saved, commitErr := store.CommitTerminalOperation(ctx, commit)
		if commitErr != nil || saved.Revision != state.Revision+1 {
			t.Fatalf("terminal commit revision = %d, %v, want 1, nil", saved.Revision, commitErr)
		}
	}
	audit, err = store.ReadAudit(ctx)
	if err != nil || len(audit) != 1 {
		t.Fatalf("terminal audit = %v, %v, want one event", audit, err)
	}
	if audit[0].Identity != actor || audit[0].OperationID != operation {
		t.Fatal("terminal audit is not actor-bound")
	}
}

func testGenerationStop(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	ctx := t.Context()
	for want := int64(1); want <= 2; want++ {
		got, err := store.AdmitExecutionGeneration(ctx)
		if err != nil || got != want {
			t.Fatalf("generation = %d, %v, want %d, nil", got, err, want)
		}
	}
	r := record(t, operation, "running", run, "x", bindingDigest)
	if _, err := store.ClaimRecord(ctx, r, provider.ClaimOptions{}); err != nil {
		t.Fatal(err)
	}
	event := provider.AuditEvent{Action: "stop", Target: target, Timestamp: timestamp, Identity: actor}
	for range 2 {
		if err := store.StopEffectAdmission(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	if stopped, err := store.EffectAdmissionStopped(ctx); err != nil || !stopped {
		t.Fatalf("stopped = %t, %v, want true, nil", stopped, err)
	}
	if _, err := store.ClaimRecord(ctx, r, provider.ClaimOptions{NewClaimBlocked: provider.BlockStaleBaseSnapshot}); err != nil {
		t.Fatalf("exact replay after stop = %v", err)
	}
	fresh := record(t, otherOperation, "running", run, "fresh", bindingDigest)
	if _, err := store.ClaimRecord(ctx, fresh, provider.ClaimOptions{}); !errors.Is(err, provider.ErrAdmissionStopped) {
		t.Fatalf("new claim after stop = %v, want admission stopped", err)
	}
	audit, err := store.ReadAudit(ctx)
	if err != nil || len(audit) != 1 {
		t.Fatalf("stop audit = %v, %v, want one event", audit, err)
	}
}

//nolint:ireturn // The suite uses sealed provider records.
func record(t *testing.T, id, state, scope, key, fingerprint string) provider.OperationRecord {
	t.Helper()
	context := `{"actor_id":"operator","authorization_scope":["role:operator"],"operation_kind":"provisioning","parent_operation_id":null,"request_commitment":"` + bindingDigest + `","run_scope":"` + scope + `","target_scope":"` + target + `"}`
	shared := `"context":` + context + `,"diagnostics":[],"domain":"provisioning","operation_id":"` + id + `","schema_version":"runtime-operation/v1","submitted_at":"` + timestamp + `"`
	input := provider.OperationRecordData{IdempotencyKey: key, RequestFingerprint: fingerprint}
	decode(t, `{"accepted":true,`+shared+`}`, &input.Receipt)
	decode(t, `{"changed_addresses":[],`+shared+`,"state":"`+state+`","updated_at":"`+timestamp+`"}`, &input.Status)
	sealed, err := provider.NewOperationRecord(input)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

func decode(t *testing.T, raw string, value any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), value); err != nil {
		t.Fatal(err)
	}
}

func testCredentials(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	candidate := credentialSnapshot(t)
	const address = "provision.account.fixture"
	const secret = "synthetic-store-value"
	if _, err := store.SaveSnapshot(t.Context(), candidate, 0); err != nil {
		t.Fatal(err)
	}
	got, err := store.LoadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := got.Entries.Value()
	wantMarker := []byte(`"value_present":true`)
	if bytes.Contains(rows[address], []byte(secret)) || !bytes.Contains(rows[address], wantMarker) {
		t.Fatal("snapshot retained material instead of a presence marker")
	}
}

func credentialSnapshot(t *testing.T) binding.RuntimeSnapshotV1 {
	t.Helper()
	var candidate binding.RuntimeSnapshotV1
	const address = "provision.account.fixture"
	const secret = "synthetic-store-value"
	decode(t, `{"entries":{"`+address+`":{"address":"`+address+`","domain":"provisioning","resource_type":"account-placement","payload":{"spec":{"credential_bindings":[{"credential_id":"login","purpose":"primary-authentication","auth_method":"password","material":{"classification":"secret_fixture","value":"`+secret+`"}}]}}}}}`, &candidate)
	return candidate
}

func testDecisions(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	const body = `{"schema_version":"runtime-sequence-binding/v1","actor_id":"operator","authorization_scope":["role:operator"],"reference":{"schema_version":"raes-runtime-sequence/v1","engine_id":"` + bindingDigest + `","kind":"run","execution_id":"execution:a","scope_id":"run:default","request_digest":"` + bindingDigest + `","worker_id":"worker:one","state_queue":"queue-state","activity_budget_ms":60000,"poll_interval_ms":1000}}`
	decision, err := provider.DecodeRuntimeDecision([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for _, want := range []bool{true, false} {
		inserted, claimErr := store.ClaimRuntimeDecision(ctx, decision)
		if claimErr != nil || inserted != want {
			t.Fatalf("decision inserted = %t, %v, want %t, nil", inserted, claimErr, want)
		}
	}
	for from, to := range map[string]string{"worker:one": "worker:two", `"request_digest":"sha256:eff7`: `"request_digest":"sha256:aff7`, "60000": "61000"} {
		changed, decodeErr := provider.DecodeRuntimeDecision([]byte(strings.Replace(body, from, to, 1)))
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		if inserted, claimErr := store.ClaimRuntimeDecision(ctx, changed); inserted || !errors.Is(claimErr, provider.ErrConflict) {
			t.Fatalf("changed decision inserted = %t, %v, want false, conflict", inserted, claimErr)
		}
	}
	stored, err := store.LoadRuntimeDecisions(ctx)
	if err != nil || len(stored) != 1 || provider.ValidateIdenticalDecision(stored[0], decision) != nil {
		t.Fatalf("decision count = %d, %v, want one unchanged decision", len(stored), err)
	}
}

func testAuditRefusal(t *testing.T, store provider.AtomicStore) {
	t.Helper()
	ctx := t.Context()
	for _, details := range []map[string]any{
		{"secret": "synthetic-private-value"}, {"count": -1}, {"count": map[string]any{"nested": true}},
	} {
		err := store.AppendAudit(ctx, provider.AuditEvent{Action: "invoke", Timestamp: timestamp, Target: target, Identity: actor, Details: details})
		if err == nil {
			t.Fatal("audit admitted a detail outside its action's bounded domain")
		}
	}
	audit, err := store.ReadAudit(ctx)
	if err != nil || len(audit) != 0 {
		t.Fatalf("invalid events left %d records, %v, want 0, nil", len(audit), err)
	}
}
