package provider_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const commitment = "sha256:eff763cf90d618b6436c05aaf5ba3f0efa332cd9700313d19405be1e29e49afc"

const receipt = `{
  "accepted": true,
  "context": {"actor_id":"operator", "authorization_scope":["role:operator"], "operation_kind":"provisioning", "parent_operation_id":null, "request_commitment":"` + commitment + `", "run_scope":"run:default", "target_scope":"target:stub"},
  "diagnostics":[], "domain":"provisioning", "operation_id":"f4a89026-2e45-429a-9655-1e178c8c76b4", "schema_version":"runtime-operation/v1", "submitted_at":"2026-01-01T00:00:00Z"
}`

const status = `{
  "context": {"actor_id":"operator", "authorization_scope":["role:operator"], "operation_kind":"provisioning", "parent_operation_id":null, "request_commitment":"` + commitment + `", "run_scope":"run:default", "target_scope":"target:stub"},
  "changed_addresses":[], "diagnostics":[], "domain":"provisioning", "operation_id":"f4a89026-2e45-429a-9655-1e178c8c76b4", "schema_version":"runtime-operation/v1", "state":"running", "submitted_at":"2026-01-01T00:00:00Z", "updated_at":"2026-01-01T00:00:00Z"
}`

func recordInput(t *testing.T) provider.OperationRecordData {
	t.Helper()
	input := provider.OperationRecordData{RequestFingerprint: commitment, IdempotencyKey: "replay-1"}
	decode(t, receipt, &input.Receipt)
	decode(t, status, &input.Status)
	return input
}

func decode(t *testing.T, raw string, target any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), target); err != nil {
		t.Fatal(err)
	}
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func makeRecord(t *testing.T, input provider.OperationRecordData) provider.OperationRecord {
	t.Helper()
	r, err := provider.NewOperationRecord(input)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRecordIsSealedAndBound(t *testing.T) {
	input := recordInput(t)
	input.DecisionHistoryHeads = map[string]*string{"history": new("one")}
	record := makeRecord(t, input)
	*input.DecisionHistoryHeads["history"] = "changed"
	detached := provider.OperationData(record)
	*detached.DecisionHistoryHeads["history"] = "changed again"
	if got := *record.DecisionHistoryHeads()["history"]; got != "one" {
		t.Fatalf("stored history head = %q", got)
	}
	wire := record.JSON()
	restored, err := provider.DecodeOperationRecord(wire)
	if err != nil || !provider.RecordsEqual(record, restored) {
		t.Fatalf("restore = %v, %v", restored, err)
	}
	unknown := append([]byte(`{"unexpected":true,`), wire[1:]...)
	if _, err = provider.DecodeOperationRecord(unknown); err == nil {
		t.Fatal("unknown field accepted")
	}
	input.Status = binding.OperationStatusV1{}
	decode(t, strings.Replace(status, "operator", "another", 1), &input.Status)
	if _, err = provider.NewOperationRecord(input); err == nil {
		t.Fatal("status for another actor accepted")
	}
}

func TestOperationRecordRestoreRejectsAmbiguousOrInvalidLedgerRows(t *testing.T) {
	record := makeRecord(t, recordInput(t))
	wire := string(record.JSON())
	for _, row := range []struct {
		name string
		wire string
	}{
		{"nonobject", "[]"},
		{"trailing record", wire + wire},
		{"duplicate claim key", `{"idempotency_key":"another-key",` + wire[1:]},
		{"invalid fingerprint", strings.Replace(wire, `"request_fingerprint":"`+commitment+`"`, `"request_fingerprint":"invalid"`, 1)},
	} {
		t.Run(row.name, func(t *testing.T) {
			restored, err := provider.DecodeOperationRecord([]byte(row.wire))
			if err == nil || restored != nil {
				t.Fatal("invalid ledger bytes restored a provider record")
			}
		})
	}
}

func TestOperationRecordEnforcesClosedLifecycleTransitions(t *testing.T) {
	states := []string{"accepted", "running", "succeeded", "failed", "cancelled", "indeterminate"}
	allowed := map[[2]string]bool{
		{"accepted", "running"}: true, {"accepted", "cancelled"}: true, {"accepted", "indeterminate"}: true,
		{"running", "succeeded"}: true, {"running", "failed"}: true, {"running", "cancelled"}: true, {"running", "indeterminate"}: true,
	}
	for _, from := range states {
		before := recordAtLifecycle(t, from, "2026-01-01T00:00:00Z")
		for _, to := range states {
			const updated = "2026-01-01T00:00:01Z"
			after := recordAtLifecycle(t, to, updated)
			id, _ := after.Receipt().OperationId.Value()
			event := provider.AuditEvent{Timestamp: updated, Identity: "operator", Target: "target:stub", OperationID: id, Action: "provisioning_terminal", Allowed: true}
			err := provider.ValidateInvocationTransition(before, after, event)
			if (err == nil) != allowed[[2]string{from, to}] {
				t.Errorf("transition %s to %s returned %v", from, to, err)
			}
		}
	}
}

// Governed action ingress is a participant crossing (reference
// prepare_participant_crossing). Its authorization advances its crossing head.
func TestParticipantActionAuthorizationAdvancesOnlyItsCrossingHistory(t *testing.T) {
	const crossing = "participant_crossing_history:participant.behavior.agent"
	const episode = "participant_episode_history:participant.behavior.agent"
	const evaluation = "participant_control_evaluation_history:participant.behavior.agent"
	const foreign = "participant_control_evaluation_history:participant.behavior.other"
	authorization := func(kind string) (provider.OperationRecord, provider.OperationRecord, provider.AuditEvent) {
		input := recordInput(t)
		participant := strings.NewReplacer(`"operation_kind":"provisioning"`, `"operation_kind":"`+kind+`"`,
			`"domain":"provisioning"`, `"domain":"participant"`)
		decode(t, participant.Replace(receipt), &input.Receipt)
		decode(t, participant.Replace(status), &input.Status)
		input.DecisionHistoryHeads = map[string]*string{crossing: new("old-crossing"), episode: new("episode-open"), evaluation: nil, foreign: nil}
		claim := makeRecord(t, input)
		input.ResultHistoryHeads = claim.DecisionHistoryHeads()
		input.ResultHistoryHeads[crossing] = new("authorized-crossing")
		id, _ := claim.Receipt().OperationId.Value()
		stamp, _ := claim.Status().UpdatedAt.Value()
		return claim, makeRecord(t, input), provider.AuditEvent{Timestamp: stamp, Action: "authorize_participant_action", Identity: "operator",
			Target: "target:stub", OperationID: id, Reason: "authorized", Allowed: true}
	}
	if claim, authorized, event := authorization("participant-action"); !errors.Is(provider.ValidateInvocationTransition(claim, authorized, event), provider.ErrConflict) {
		t.Fatal("a participant-action claim advanced a crossing head")
	}
	claim, authorized, event := authorization("participant-crossing")
	if err := provider.ValidateInvocationTransition(claim, authorized, event); err != nil {
		t.Fatal(err)
	}
	withEvaluation := provider.OperationData(authorized)
	withEvaluation.ResultHistoryHeads[evaluation] = new("evaluation-admitted")
	if err := provider.ValidateInvocationTransition(claim, makeRecord(t, withEvaluation), event); err != nil {
		t.Fatal(err)
	}
	if err := provider.ValidateInvocationTransition(authorized, authorized, event); !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("repeated authorization: %v", err)
	}
	for _, test := range []struct {
		name   string
		change func(*provider.OperationRecordData, *provider.AuditEvent)
	}{
		{"wrong action", func(_ *provider.OperationRecordData, event *provider.AuditEvent) {
			event.Action = "operation_invocation"
		}},
		{"denied audit", func(_ *provider.OperationRecordData, event *provider.AuditEvent) { event.Allowed = false }},
		{"wrong actor", func(_ *provider.OperationRecordData, event *provider.AuditEvent) { event.Identity = "other" }},
		{"wrong timestamp", func(_ *provider.OperationRecordData, event *provider.AuditEvent) {
			event.Timestamp = "2026-01-01T00:00:01Z"
		}},
		{"unchanged head", func(data *provider.OperationRecordData, _ *provider.AuditEvent) {
			data.ResultHistoryHeads[crossing] = new("old-crossing")
		}},
		{"cleared head", func(data *provider.OperationRecordData, _ *provider.AuditEvent) {
			data.ResultHistoryHeads[crossing] = nil
		}},
		{"unrelated head", func(data *provider.OperationRecordData, _ *provider.AuditEvent) {
			data.ResultHistoryHeads[episode] = new("other-episode")
		}},
		{"foreign evaluation", func(data *provider.OperationRecordData, _ *provider.AuditEvent) {
			data.ResultHistoryHeads[foreign] = new("evaluation-admitted")
		}},
		{"rewritten decision head", func(data *provider.OperationRecordData, _ *provider.AuditEvent) {
			data.DecisionHistoryHeads[crossing] = new("different-predecessor")
		}},
		{"substituted participant", func(data *provider.OperationRecordData, _ *provider.AuditEvent) {
			delete(data.ResultHistoryHeads, crossing)
			data.ResultHistoryHeads["participant_crossing_history:participant.behavior.other"] = new("authorized-crossing")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, audit := provider.OperationData(authorized), event
			test.change(&result, &audit)
			if err := provider.ValidateInvocationTransition(claim, makeRecord(t, result), audit); !errors.Is(err, provider.ErrConflict) {
				t.Fatalf("authorization with %s: %v", test.name, err)
			}
		})
	}
}

//nolint:ireturn // The lifecycle fixture seals the same public carrier used by the runtime.
func recordAtLifecycle(t *testing.T, state, updated string) provider.OperationRecord {
	t.Helper()
	input := recordInput(t)
	var document map[string]any
	decode(t, status, &document)
	document["state"], document["updated_at"] = state, updated
	messages := map[string]string{"failed": "Operation completed with a known failure.",
		"cancelled":     "Operation was cancelled without an unclassified backend effect.",
		"indeterminate": "Operation outcome could not be established; explicit resolution is required."}
	if message := messages[state]; message != "" {
		document["diagnostics"] = []any{map[string]string{"code": "runtime.control-plane.operation-" + state,
			"severity": "error", "address": "/state", "domain": "runtime", "message": message}}
	}
	raw, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	decode(t, string(raw), &input.Status)
	return makeRecord(t, input)
}

func TestRecordClaimReplayUsesOriginalAuthorityAndHeads(t *testing.T) {
	input := recordInput(t)
	input.DecisionHistoryHeads = map[string]*string{"history": new("before")}
	input.ResultHistoryHeads = map[string]*string{"history": new("after")}
	stored := makeRecord(t, input)
	input.DecisionHistoryHeads["history"] = new("after")
	if err := provider.ValidateIdempotencyReplay(stored, makeRecord(t, input), ""); err != nil {
		t.Fatal(err)
	}
	input.DecisionHistoryHeads["history"] = new("different")
	if err := provider.ValidateIdempotencyReplay(stored, makeRecord(t, input), ""); !errors.Is(err, provider.ErrIdempotencyConflict) {
		t.Fatalf("changed head = %v", err)
	}
	if err := provider.ValidateNewClaim(stored, provider.ClaimState{}, provider.ClaimOptions{NewClaimBlocked: provider.BlockStaleBaseSnapshot}); !errors.Is(err, provider.ErrStaleBaseSnapshot) {
		t.Fatalf("stale snapshot = %v", err)
	}
	for _, invalid := range []string{" ", "key\t", "α", strings.Repeat("x", 257)} {
		if _, err := provider.IdempotencyClaimIdentity(stored.AdmissionContext(), invalid); err == nil {
			t.Fatalf("invalid key %q accepted", invalid)
		}
	}
}

func TestLegacyRecordReplayRequiresItsArchivedFingerprint(t *testing.T) {
	input := recordInput(t)
	current := makeRecord(t, input)
	oldFingerprint := digest.SHA256([]byte("original request before normalization"))
	wire := bytes.Replace(current.JSON(), []byte(`"request_fingerprint":"`+commitment+`"`),
		[]byte(`"request_fingerprint":"`+oldFingerprint+`"`), 1)
	wire = bytes.Replace(wire, []byte(`"legacy_request_commitment":false`), []byte(`"legacy_request_commitment":true`), 1)
	archived, err := provider.DecodeOperationRecord(wire)
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.ValidateIdempotencyReplay(archived, current, oldFingerprint); err != nil {
		t.Fatalf("the archived request could not replay: %v", err)
	}
	for _, changed := range []string{"", commitment} {
		if err := provider.ValidateIdempotencyReplay(archived, current, changed); !errors.Is(err, provider.ErrIdempotencyConflict) {
			t.Fatalf("replay admitted an unverified legacy fingerprint: %v", err)
		}
	}
}

func TestRecordSequenceBindsDeliveryCoordinates(t *testing.T) {
	input := provider.SequenceDecision{
		Reference: execution.RuntimeSequenceReference{
			SchemaVersion: "raes-runtime-sequence/v1", EngineID: commitment, Kind: "run", ExecutionID: "execution:a",
			ScopeID: "run:default", RequestDigest: commitment, WorkerID: "worker:one", StateQueue: "queue-state",
			ActivityBudget: time.Minute, PollInterval: time.Second,
		},
		ActorID: "operator", AuthorizationScope: []string{"role:operator"},
	}
	stored, err := provider.NewSequenceDecision(input)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip, err := provider.DecodeRuntimeDecision(stored.JSON())
	if err != nil || provider.ValidateIdenticalDecision(stored, roundTrip) != nil {
		t.Fatalf("sequence round trip = %v, %v", roundTrip, err)
	}
	input.Reference.WorkerID = "worker:two"
	changed, err := provider.NewSequenceDecision(input)
	if err != nil || changed.ID() != stored.ID() || !errors.Is(provider.ValidateIdenticalDecision(stored, changed), provider.ErrConflict) {
		t.Fatalf("worker change = %v, %v", changed, err)
	}
	corrupt := bytes.Replace(stored.JSON(), []byte(`"activity_budget_ms":60000`), []byte(`"activity_budget_ms":9223372036854775807`), 1)
	if _, err = provider.DecodeRuntimeDecision(corrupt); err == nil {
		t.Fatal("overflowing activity budget accepted")
	}
}

func TestRuntimeStoreDigestBindsLedgerCoordinates(t *testing.T) {
	for _, test := range []struct {
		kind   string
		coords []any
		wire   string
	}{
		{"in-memory-ledger", []any{uint64(2)}, `["in-memory-ledger",[2]]`},
		{"local-ledger", []any{"fixture:local"}, `["local-ledger",["fixture:local"]]`},
		{"postgresql-ledger", []any{"ledger.example", int64(5432), "runtime", "runs"},
			`["postgresql-ledger",["ledger.example",5432,"runtime","runs"]]`},
		{"postgresql-ledger", []any{"ledger.example", json.Number("5432"), "runtime", "runs", "isolated"},
			`["postgresql-ledger",["ledger.example",5432,"runtime","runs","isolated"]]`},
	} {
		got, err := provider.RuntimeStoreDigest(provider.LedgerIdentity{Kind: test.kind, Coordinates: test.coords})
		if err != nil || got != digest.SHA256([]byte(test.wire)) {
			t.Errorf("unexpected %s identity: %v", test.kind, err)
		}
	}
	for _, identity := range []provider.LedgerIdentity{
		{Kind: "in-memory-ledger", Coordinates: []any{-1}},
		{Kind: "in-memory-ledger", Coordinates: []any{json.Number("1.5")}},
		{Kind: "in-memory-ledger", Coordinates: []any{"2"}},
		{Kind: "local-ledger", Coordinates: []any{""}},
		{Kind: "postgresql-ledger", Coordinates: []any{"ledger.example", 5432, "runtime", "runs", ""}},
		{Kind: "unrecognized", Coordinates: []any{0}},
	} {
		if _, err := provider.RuntimeStoreDigest(identity); err == nil {
			t.Errorf("invalid %s coordinates were accepted", identity.Kind)
		}
	}
}

func TestRecordRunPhaseSeparatesStartFromTheImmutableTerminalCut(t *testing.T) {
	const base = `{"schema_version":"runtime-run-phase/v1","run_scope":"run:default","execution_id":"one","phase":0,`
	start, err := provider.DecodeRuntimeDecision([]byte(base + `"state":"started"}`))
	if err != nil || start.Sequence() != nil || start.ID() != digest.SHA256([]byte(`["runtime-run-phase/v1","run:default","one",0,"start"]`)) {
		t.Fatalf("run phase start = %v, %v", start, err)
	}
	finish, err := provider.DecodeRuntimeDecision([]byte(base + `"state":"succeeded","operation_ids":["op"]}`))
	if err != nil || finish.ID() == start.ID() {
		t.Fatalf("run phase terminal = %v, %v", finish, err)
	}
	changed, err := provider.DecodeRuntimeDecision([]byte(base + `"state":"failed","operation_ids":["op"]}`))
	if err != nil || changed.ID() != finish.ID() || !errors.Is(provider.ValidateIdenticalDecision(finish, changed), provider.ErrConflict) {
		t.Fatalf("terminal rewrite = %v, %v", changed, err)
	}
	_, err = provider.DecodeRuntimeDecision([]byte(base + `"state":"started","unexpected":true}`))
	if err == nil {
		t.Fatal("unknown phase field was accepted")
	}
}

func TestRetainedRunDecisionsRejectInvalidAuthority(t *testing.T) {
	const program = `{"schema_version":"runtime-run-program/v1","run_scope":"run:default","execution_id":"one","actor_id":"operator","authorization_scope":["role:operator"],"plan_digest":"` + commitment + `",`
	const guarantees = `{"schema_version":"runtime-run-guarantees/v1","run_scope":"run:default","required_guarantees":`
	for _, row := range []struct{ name, wire string }{
		{"unknown scope transition", `{"schema_version":"runtime-run-decision/v1","run_scope":"run:default","store_digest":"` + commitment + `","status":"reopened"}`},
		{"repeated guarantee", guarantees + `["cancellation","cancellation"]}`},
		{"unrecognized guarantee", guarantees + `["unknown"]}`},
		{"omitted guarantee set", guarantees + `null}`},
		{"unaddressable participant", program + `"gated_participants":{"not an address":["assertion.ready"]}}`},
		{"unaddressable assertion", program + `"gated_participants":{"participant.agent":["not an address"]}}`},
		{"unknown preview phase", program + `"augmentation_previews":{"unrecognized":"` + commitment + `"}}`},
		{"later preview without provisioning", program + `"augmentation_previews":{"evaluation":"` + commitment + `"}}`},
		{"unrecognized phase state", `{"schema_version":"runtime-run-phase/v1","run_scope":"run:default","execution_id":"one","phase":0,"state":"restarted"}`},
	} {
		t.Run(row.name, func(t *testing.T) {
			if decision, err := provider.DecodeRuntimeDecision([]byte(row.wire)); err == nil || decision != nil {
				t.Fatal("an invalid run decision restored authority")
			}
		})
	}
}
