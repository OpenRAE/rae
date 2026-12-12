package provider_test

import (
	"encoding/json"
	"maps"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// deliveryRecords is generated from the Python reference by
// participant_delivery_invocation_records.delivery_tool_binding and
// require_delivery_tool_transition. Each named case records its verdict.
type deliveryRecords struct {
	Context     map[string]any  `json:"context"`
	ActionID    string          `json:"action_instance_id"`
	Claim       map[string]any  `json:"claim"`
	Commitment  string          `json:"commitment"`
	Admission   map[string]any  `json:"admission"`
	Bindings    map[string]bool `json:"bindings"`
	Transitions map[string]bool `json:"transitions"`
}

// deadlineProof is one admitted temporal proof from the Python temporal reference.
const deadlineProof = `{"context": {"binding": {"action_contract_address": "participant.action-contract.probe-customer-portal-login", "temporal_id": "finish", "temporal_kind": "deadline", "clock_address": "time.clock.scenario-clock", "constraint_address": "time.constraint.finish-by-five", "event_point": "end", "evidence_mode": "event", "end": {"tick": 5}, "contract_digest": "sha256:5ff61a9f613512a57ad557a115aeefb9b4e8d77dab22e300e853610a295d9a21", "time_domain": "simulation_time", "clock_authority": "scenario-clock", "event_points": ["end", "deadline"], "backend_disclosure_refs": ["timing"], "reset_boundary": "fresh-segment", "replay_boundary": "fresh-evidence"}, "participant_address": "participant.behavior.participant-agent", "episode_id": "participant.behavior.participant-agent-autonomous-0", "action_instance_id": "participant-action-5d324116b3f80a119d2c094e98f15be651369f054f521e1128ef67299815e0ea", "execution_scope_ref": "participant.autonomous-execution.participant-behavior", "execution_generation": 0, "submitted_at": {"tick": 0}, "clock_sequence": 0, "bound_end": {"tick": 5}}, "observation_boundary_address": "participant.observation-boundary.participant-view", "event_point": "end", "coordinate": {"tick": 0}, "evidence_refs": ["content.participant-observation"]}`

func loadDeliveryRecords(t *testing.T) deliveryRecords {
	t.Helper()
	raw, err := os.ReadFile("testdata/delivery-records.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture deliveryRecords
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	return fixture
}

func clone(t *testing.T, value any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var copied map[string]any
	if err = json.Unmarshal(raw, &copied); err != nil {
		t.Fatal(err)
	}
	return copied
}

// setState sets the state and the diagnostic that a terminal state requires.
func setState(t *testing.T, data *provider.OperationRecordData, state string) {
	t.Helper()
	raw, err := json.Marshal(data.Status)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	decode(t, string(raw), &document)
	document["state"] = state
	messages := map[string]string{"failed": "Operation completed with a known failure.",
		"cancelled":     "Operation was cancelled without an unclassified backend effect.",
		"indeterminate": "Operation outcome could not be established; explicit resolution is required."}
	if message := messages[state]; message != "" {
		document["diagnostics"] = []any{map[string]string{"code": "runtime.control-plane.operation-" + state,
			"severity": "error", "address": "/state", "domain": "runtime", "message": message}}
	}
	if raw, err = json.Marshal(document); err != nil {
		t.Fatal(err)
	}
	decode(t, string(raw), &data.Status)
}

func setParticipantResult(t *testing.T, data *provider.OperationRecordData, contract string, payload map[string]any) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"contract_id": contract, "payload": payload})
	if err != nil {
		t.Fatal(err)
	}
	data.ParticipantResult = raw
}

type invocationSpec struct {
	id, key, kind, state string
	payload              map[string]any
}

func deliveryInvocationSpec(fixture deliveryRecords) invocationSpec {
	id, _ := fixture.Context["invocation_id"].(string)
	delivery, _ := fixture.Context["delivery_operation_ref"].(string)
	return invocationSpec{id: id, key: "delivery-invocation:" + delivery, kind: "composition-phase", state: "running", payload: map[string]any{"binding": fixture.Context}}
}

func invocationData(t *testing.T, spec invocationSpec) provider.OperationRecordData {
	t.Helper()
	data := recordInput(t)
	data.IdempotencyKey = spec.key
	setClaimFixtureScope(t, &data, spec.id, spec.kind, nil, commitment)
	setState(t, &data, spec.state)
	setParticipantResult(t, &data, "participant-delivery-invocation/v1", spec.payload)
	return data
}

func TestDeliveryInvocationRecordBindsItsDelivery(t *testing.T) {
	fixture := loadDeliveryRecords(t)
	succeeded := deliveryInvocationSpec(fixture)
	succeeded.state, succeeded.payload = "succeeded", map[string]any{"binding": fixture.Context, "outcome": map[string]any{"schema_version": "participant-delivery-invocation-outcome/v1", "status": "succeeded"}}
	unknown := deliveryInvocationSpec(fixture)
	unknown.state, unknown.payload = "indeterminate", map[string]any{"binding": fixture.Context, "outcome": nil}
	for name, spec := range map[string]invocationSpec{"running": deliveryInvocationSpec(fixture), "succeeded": succeeded, "indeterminate": unknown} {
		if _, err := provider.NewOperationRecord(invocationData(t, spec)); err != nil {
			t.Fatalf("%s delivery invocation refused: %v", name, err)
		}
	}
	inconsistent := map[string]any{}
	raw, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-delivery-invocation-context-v1/invalid/inconsistent.json")
	if err != nil || json.Unmarshal(raw, &inconsistent) != nil {
		t.Fatal("the inconsistent context fixture is unavailable")
	}
	for name, edit := range map[string]func(*invocationSpec){
		"other kind":            func(s *invocationSpec) { s.kind = "participant-action" },
		"other key":             func(s *invocationSpec) { s.key = "delivery-invocation:other" },
		"other operation":       func(s *invocationSpec) { s.id = "participant.delivery-invocation.other" },
		"outcome while running": func(s *invocationSpec) { s.payload["outcome"] = nil },
		"terminal without outcome": func(s *invocationSpec) {
			s.state = "failed"
		},
		"extra member":        func(s *invocationSpec) { s.payload["extra"] = true },
		"missing binding":     func(s *invocationSpec) { delete(s.payload, "binding") },
		"inconsistent":        func(s *invocationSpec) { s.payload["binding"] = inconsistent },
		"unpublished outcome": func(s *invocationSpec) { s.state, s.payload["outcome"] = "failed", map[string]any{"status": "lost"} },
	} {
		t.Run(name, func(t *testing.T) {
			spec := deliveryInvocationSpec(fixture)
			spec.payload = maps.Clone(spec.payload)
			edit(&spec)
			if _, err := provider.NewOperationRecord(invocationData(t, spec)); err == nil {
				t.Fatal("an unbound delivery invocation record was accepted")
			}
		})
	}
}

func TestDeliveryInvocationBindingIsImmutable(t *testing.T) {
	fixture := loadDeliveryRecords(t)
	before := makeRecord(t, invocationData(t, deliveryInvocationSpec(fixture)))
	settled := deliveryInvocationSpec(fixture)
	settled.state, settled.payload = "indeterminate", map[string]any{"binding": fixture.Context, "outcome": nil}
	if err := provider.ValidateOperationTransition(before, makeRecord(t, invocationData(t, settled))); err != nil {
		t.Fatalf("terminal settlement refused: %v", err)
	}
	changed := clone(t, fixture.Context)
	changed["execution_generation"] = 2
	settled.payload = map[string]any{"binding": changed, "outcome": nil}
	if err := provider.ValidateOperationTransition(before, makeRecord(t, invocationData(t, settled))); err == nil {
		t.Fatal("a settlement changed the delivery invocation binding")
	}
	dropped := invocationData(t, settled)
	dropped.ParticipantResult = nil
	if err := provider.ValidateOperationTransition(before, makeRecord(t, dropped)); err == nil {
		t.Fatal("a settlement removed the delivery invocation binding")
	}
}

func deliveryToolData(t *testing.T, fixture deliveryRecords, state string, ordinal any, admission map[string]any) provider.OperationRecordData {
	t.Helper()
	payload := clone(t, fixture.Claim)
	payload["delivery_tool"] = map[string]any{"admission_ordinal": ordinal, "admission": admission}
	parent, _ := fixture.Context["invocation_id"].(string)
	data := toolRecordData(t, toolRecordSpec{id: fixture.ActionID, key: "invocation-tool-action:" + fixture.ActionID, kind: "participant-action",
		state: state, commitment: fixture.Commitment, parent: &parent, payload: payload})
	setState(t, &data, state)
	return data
}

// deliveryToolMutations returns the named admission changes of the Python reference.
func deliveryToolMutations() map[string]func(map[string]any) any {
	return map[string]func(map[string]any) any{
		"valid":               func(map[string]any) any { return 0 },
		"negative-ordinal":    func(map[string]any) any { return -1 },
		"foreign-action":      func(a map[string]any) any { a["action_instance_id"] = "participant-tool-action-foreign"; return 0 },
		"foreign-participant": func(a map[string]any) any { a["participant_address"] = "participant.behavior.blue-agent"; return 0 },
		"foreign-scope": func(a map[string]any) any {
			a["execution_scope_ref"] = "participant.delivery-invocation.foreign"
			return 0
		},
		"foreign-generation": func(a map[string]any) any { a["execution_generation"] = 2; return 0 },
		"bad-boundary":       func(a map[string]any) any { a["observation_boundary_address"] = "boundary"; return 0 },
		"foreign-implementation": func(a map[string]any) any {
			selection, _ := a["implementation_selection"].(map[string]any)
			selection["manifest_ref"] = "contracts/fixtures/other.json"
			return 0
		},
	}
}

func TestDeliveryToolBindingMatchesReference(t *testing.T) {
	fixture := loadDeliveryRecords(t)
	if len(fixture.Bindings) != len(deliveryToolMutations()) {
		t.Fatal("the reference and Go binding cases differ")
	}
	for name, valid := range fixture.Bindings {
		t.Run(name, func(t *testing.T) {
			admission := clone(t, fixture.Admission)
			ordinal := deliveryToolMutations()[name](admission)
			_, err := provider.NewOperationRecord(deliveryToolData(t, fixture, "accepted", ordinal, admission))
			if (err == nil) != valid {
				t.Fatalf("record admission is %v, want %v", err == nil, valid)
			}
		})
	}
	extra := deliveryToolData(t, fixture, "accepted", 0, clone(t, fixture.Admission))
	var envelope map[string]any
	decode(t, string(extra.ParticipantResult), &envelope)
	payload, _ := envelope["payload"].(map[string]any)
	tool, _ := payload["delivery_tool"].(map[string]any)
	tool["grant"] = true
	setParticipantResult(t, &extra, "participant-invocation-tool-action/v1", payload)
	if _, err := provider.NewOperationRecord(extra); err == nil {
		t.Fatal("a delivery tool member outside the binding was retained")
	}
	for name, edit := range map[string]func(map[string]any) any{
		"fractional ordinal": func(map[string]any) any { return 1.5 },
		"boolean ordinal":    func(map[string]any) any { return true },
		"action result":      func(a map[string]any) any { a["action_result"] = map[string]any{"status": "succeeded"}; return 0 },
		"unknown member":     func(a map[string]any) any { a["grant"] = true; return 0 },
		"scope alone":        func(a map[string]any) any { a["execution_generation"] = nil; return 0 },
		"string ordinal":     func(map[string]any) any { return "0" },
		"invalid evidence": func(a map[string]any) any {
			a["temporal_evidence"] = []any{map[string]any{"event_point": "end"}}
			return 0
		},
	} {
		t.Run(name, func(t *testing.T) {
			admission := clone(t, fixture.Admission)
			ordinal := edit(admission)
			if _, err := provider.NewOperationRecord(deliveryToolData(t, fixture, "accepted", ordinal, admission)); err == nil {
				t.Fatal("an invalid delivery admission was accepted")
			}
		})
	}
}

func TestDeliveryToolTransitionMatchesReference(t *testing.T) {
	fixture := loadDeliveryRecords(t)
	before := makeRecord(t, deliveryToolData(t, fixture, "accepted", 0, fixture.Admission))
	audit := provider.AuditEvent{Timestamp: "2026-01-01T00:00:00Z", Action: "participant-action_dispatch", Identity: "operator", Target: "target:stub", OperationID: fixture.ActionID, Allowed: true}
	cases := map[string]func() (int, map[string]any){
		"same":    func() (int, map[string]any) { return 0, fixture.Admission },
		"ordinal": func() (int, map[string]any) { return 1, fixture.Admission },
		"changed": func() (int, map[string]any) {
			changed := clone(t, fixture.Admission)
			changed["observation_boundary_evidence_refs"] = []any{"content.other"}
			return 0, changed
		},
	}
	for name, valid := range fixture.Transitions {
		t.Run(name, func(t *testing.T) {
			ordinal, admission := cases[name]()
			err := provider.ValidateInvocationTransition(before, makeRecord(t, deliveryToolData(t, fixture, "running", ordinal, admission)), audit)
			if (err == nil) != valid {
				t.Fatalf("dispatch transition is %v, want %v: %v", err == nil, valid, err)
			}
		})
	}
	checkDeliveryProofBinding(t, fixture, audit)
}

// checkDeliveryProofBinding binds a Python shared-time proof at dispatch.
// Python require_delivery_tool_transition admits only that change.
func checkDeliveryProofBinding(t *testing.T, fixture deliveryRecords, audit provider.AuditEvent) {
	t.Helper()
	raw, err := os.ReadFile("../../contract/runtime/testdata/participant-action-wire.json")
	if err != nil {
		t.Fatal(err)
	}
	var samples struct {
		Contexted map[string]any `json:"contexted"`
		Proven    map[string]any `json:"proven"`
	}
	if err = json.Unmarshal(raw, &samples); err != nil {
		t.Fatal(err)
	}
	before := makeRecord(t, deliveryToolData(t, fixture, "accepted", 0, samples.Contexted))
	running := makeRecord(t, deliveryToolData(t, fixture, "running", 0, samples.Proven))
	if err := provider.ValidateInvocationTransition(before, running, audit); err != nil {
		t.Fatalf("dispatch did not bind its temporal proof: %v", err)
	}
	if err := provider.ValidateOperationTransition(running, makeRecord(t, deliveryToolData(t, fixture, "indeterminate", 0, samples.Contexted))); err == nil {
		t.Fatal("a settlement removed the dispatched temporal proof")
	}
	var proof map[string]any
	if err := json.Unmarshal([]byte(deadlineProof), &proof); err != nil {
		t.Fatal(err)
	}
	foreign := clone(t, fixture.Admission)
	foreign["temporal_evidence"] = []any{proof}
	if _, err := provider.NewOperationRecord(deliveryToolData(t, fixture, "running", 0, foreign)); err == nil {
		t.Fatal("a proof without its bound shared-time context was retained")
	}
}

//nolint:ireturn // The operation record type is sealed.
func deliveryParent(t *testing.T, fixture deliveryRecords, spec func(*invocationSpec), data func(*provider.OperationRecordData)) provider.OperationRecord {
	t.Helper()
	parent := deliveryInvocationSpec(fixture)
	if spec != nil {
		spec(&parent)
	}
	record := invocationData(t, parent)
	if data != nil {
		data(&record)
	}
	return makeRecord(t, record)
}

func TestDeliveryToolClaimRequiresItsLiveInvocation(t *testing.T) {
	fixture := loadDeliveryRecords(t)
	candidate := makeRecord(t, deliveryToolData(t, fixture, "accepted", 0, fixture.Admission))
	state := func(records ...provider.OperationRecord) provider.ClaimState {
		return provider.ClaimState{Records: records}
	}
	if err := provider.ValidateNewClaim(candidate, state(deliveryParent(t, fixture, nil, nil)), provider.ClaimOptions{}); err != nil {
		t.Fatalf("the live delivery invocation refused its tool claim: %v", err)
	}
	other := clone(t, fixture.Context)
	other["execution_generation"] = 2
	for name, parent := range map[string]provider.OperationRecord{
		"settled": deliveryParent(t, fixture, func(s *invocationSpec) {
			s.state, s.payload = "succeeded", map[string]any{"binding": fixture.Context, "outcome": map[string]any{"schema_version": "participant-delivery-invocation-outcome/v1", "status": "succeeded"}}
		}, nil),
		"other origin": deliveryParent(t, fixture, func(s *invocationSpec) { s.payload = map[string]any{"binding": other} }, nil),
		"other actor": deliveryParent(t, fixture, nil, func(d *provider.OperationRecordData) {
			raw, _ := json.Marshal(map[string]any{"actor_id": "intruder", "authorization_scope": []string{"role:operator"}, "operation_kind": "composition-phase",
				"parent_operation_id": nil, "request_commitment": commitment, "run_scope": "run:default", "target_scope": "target:stub"})
			for _, field := range []func([]byte) error{d.Receipt.Context.UnmarshalJSON, d.Status.Context.UnmarshalJSON} {
				if err := field(raw); err != nil {
					t.Fatal(err)
				}
			}
		}),
	} {
		t.Run(name, func(t *testing.T) {
			if err := provider.ValidateNewClaim(candidate, state(parent), provider.ClaimOptions{}); err == nil {
				t.Fatal("a tool claim outside its live delivery invocation was admitted")
			}
		})
	}
	plain := clone(t, fixture.Claim)
	parent, _ := fixture.Context["invocation_id"].(string)
	unbound := makeRecord(t, toolRecordData(t, toolRecordSpec{id: fixture.ActionID, key: "invocation-tool-action:" + fixture.ActionID, kind: "participant-action",
		state: "accepted", commitment: fixture.Commitment, parent: &parent, payload: plain}))
	if err := provider.ValidateNewClaim(unbound, state(deliveryParent(t, fixture, nil, nil)), provider.ClaimOptions{}); err == nil {
		t.Fatal("a delivery invocation admitted a tool claim without its retained admission")
	}
}
