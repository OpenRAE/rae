package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const (
	deliveryToolAction     = "participant.action-contract.probe"
	deliveryToolAffordance = "participant.behavior-specification.red-briefing.tool-affordance.probe"
	deliveryToolBoundary   = "participant.observation-boundary.red-view"
	deliveryToolTarget     = "provision.node.web"
)

// deliveryToolSDL adds one probe tool affordance to the directed delivery scenario.
func deliveryToolSDL() []string {
	return []string{
		"content:\n  briefing:", `action_contracts:
  probe:
    semantic_version: 1.0.0
    lifecycle_state: active
    behavioral_granularity: atomic
    procedure_basis: One bounded observation of the declared node.
    realization_profile: backend-declared
    fidelity_claim: Records the declared observation with an exact action binding.
    preconditions:
      - {precondition_id: present, precondition_class: target, description: Declared node is present., support_refs: [nodes.web]}
    effects:
      - {effect_id: observe, effect_class: intended_effect, description: Observe node., target_refs: [nodes.web]}
    observation_expectations: [terminal node observation]
    failure_classes: [backend_error, unknown]
content:
  briefing:`,
		"    observation_boundaries: [red-view]\nbehavior_specifications:",
		"    observation_boundaries: [red-view]\n    actions: [probe]\n    authority_anchors: [entities.red-team]\n    operating_scope: [nodes.web]\nbehavior_specifications:",
		"    observation_boundary_refs: [red-view]\n    participant_inject_deliveries:",
		"    observation_boundary_refs: [red-view]\n    action_contract_refs: [probe]\n    tool_affordances:\n      probe: {action_contract_refs: [probe], observation_boundary_refs: [red-view]}\n    participant_inject_deliveries:",
		"    observable_refs: [content.briefing]\n", `    observable_refs: [content.briefing, behavior_specifications.red-briefing.tool_affordances.probe]
    evidence_refs: [content.briefing]
`,
		"        disclosure_rule: disclosures.briefing.v1\n", `        disclosure_rule: disclosures.briefing.v1
      - information_ref: behavior_specifications.red-briefing.tool_affordances.probe
        boundary_class: observable_resource
        disposition: observable
        visibility_basis: Declared tool availability.
`,
	}
}

type deliveryToolScript func(context.Context, backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error)

// deliveryToolRuntime runs a scripted delivery invocation over the stub participant runtime.
type deliveryToolRuntime struct {
	backend.ParticipantRuntime

	script deliveryToolScript
	calls  int
	port   backend.DeliveryToolActionPort
	err    error
}

func (r *deliveryToolRuntime) InvokeDelivery(ctx context.Context, _ binding.ParticipantDeliveryInvocationContextV1,
	tools backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
	r.calls++
	r.port = tools
	if r.script != nil {
		outcome, err := r.script(ctx, tools)
		r.err = err
		return outcome, err
	}
	return deliveryOutcome("succeeded"), nil
}

func deliveryOutcome(status string) binding.ParticipantDeliveryInvocationOutcomeV1 {
	var outcome binding.ParticipantDeliveryInvocationOutcomeV1
	_ = encodeTo(map[string]any{"status": status}, &outcome)
	return outcome
}

// deliveryCutFixture grants the live tool authority unless it is revoked.
type deliveryCutFixture struct {
	*directedDeliveryFixture

	revoked  bool
	cuts     int
	admitted runtimecontract.ParticipantActionRequest
}

func (d *deliveryCutFixture) ResolveInvocationCut(_ context.Context, _ binding.ParticipantDeliveryInvocationContextV1,
	request runtimecontract.ParticipantActionRequest, snapshot binding.RuntimeSnapshotV1) (LiveCut, error) {
	d.cuts++
	d.admitted = request
	crossings, _ := snapshot.ParticipantCrossingHistory.Value()
	authority := []string{"entities.red-team", "entities.blue-team"}
	if d.revoked {
		authority = nil
	}
	order := int64(0)
	for _, row := range crossings[directedParticipant] {
		var event struct {
			Occurrence struct {
				Order int64 `json:"effective_order"`
			} `json:"occurrence"`
		}
		if encodeTo(row, &event) == nil {
			order = max(order, event.Occurrence.Order)
		}
	}
	return LiveCut{RequestRef: request.Input().ActionInstanceID, EffectiveOrder: order + 1,
		ActiveAuthorityBasisRefs: authority, AuthorizedScopeRefs: []string{deliveryToolTarget}}, nil
}

// deliveryToolPolicy permits the delivery egress and the tool ingress crossings.
type deliveryToolPolicy struct {
	directedCrossingFixture

	authority     []string
	subjects      []admission.Fragment
	denyAdmission bool
	transform     *deliveryToolTransform
}

func (f *deliveryToolPolicy) Resolve(ctx context.Context, intent CrossingIntent, state binding.RuntimeSnapshotV1) (CrossingResolution, error) {
	answer, err := f.directedCrossingFixture.Resolve(ctx, intent, state)
	f.subjects = append(f.subjects, intent.Subject)
	if intent.Direction == ingressDirection {
		f.authority = intent.AuthorityBasisRefs
		answer.Gates.ActionAdmission, answer.Gates.Visibility = "permit", "not-applicable"
		if f.denyAdmission {
			answer.Gates.ActionAdmission = "deny"
		}
		if f.transform != nil && err == nil {
			err = f.transform.resolve(intent, &answer)
			f.subjects = append(f.subjects, f.transform.result)
		}
	}
	return answer, err
}

func (f *deliveryToolPolicy) ValidationContext(ctx context.Context, state binding.RuntimeSnapshotV1, participant string) (CrossingValidation, error) {
	result, err := f.directedCrossingFixture.ValidationContext(ctx, state, participant)
	result.KnownAuthorityBasisRefs = append(result.KnownAuthorityBasisRefs, f.authority...)
	result.KnownSubjects = append(result.KnownSubjects, f.subjects...)
	return result, err
}

type deliveryToolRig struct {
	owner    *runtimeOwner
	store    *startupStore
	actor    Identity
	runtime  *deliveryToolRuntime
	resolver *deliveryCutFixture
	request  binding.ParticipantDeliveryInvocationRequestV1
	delivery string
	evidence admission.Fragment
	model    processor.RuntimeModel
}

func newDeliveryToolRig(t *testing.T, script deliveryToolScript) *deliveryToolRig {
	t.Helper()
	return newDeliveryToolRigFor(t, deliveryToolSDL(), script)
}

// deliveryTemporalSDL binds the probe to a shared-time deadline. The values
// come from Python delivery_invocation_fixtures.temporal_payload
// (generator: scratchpad gen/temporal_tool.py).
func deliveryTemporalSDL() []string {
	replacements := deliveryToolSDL()
	replacements[1] = strings.Replace(replacements[1], "    failure_classes: [backend_error, unknown]\n", `    failure_classes: [backend_error, unknown]
    temporal_contracts:
      - temporal_id: finish
        temporal_kind: deadline
        time_domain: scenario_time
        clock_authority: exercise-clock
        event_points: [end, deadline]
        description: Bounded action deadline.
        duration_ref: finish-by-five
        reset_boundary: fresh-segment
        replay_boundary: fresh-evidence
        ordering_basis: shared-superdense-time
        backend_disclosure_refs: [timing]
        shared_time_binding: {profile: participant-shared-time/v1, clock_ref: exercise-clock, constraint_ref: finish-by-five, event_point: end, evidence_mode: event}
    backend_timing_disclosures:
      - disclosure_id: timing
        disclosure_kind: synchronization
        support_mode: exact
        description: Admission requires exact bound-event evidence from the selected backend.
        affected_temporal_ids: [finish]
`, 1)
	return append(replacements, "temporal_constraints:\n", `temporal_constraints:
  finish-by-five:
    constraint_kind: deadline
    clock_ref: exercise-clock
    subject_refs: [action_contracts.probe]
    end: {tick: 5}
    description: The selected action event must occur no later than tick five.
`)
}

func newDeliveryToolRigFor(t *testing.T, sdl []string, script deliveryToolScript) *deliveryToolRig {
	t.Helper()
	source := directedDeliverySource(t, sdl...)
	manifest, selection := deliveryImplementation(t)
	owner, store, plan := plannerRuntimeConfigured(t, source, func(planned *binding.BackendManifestV2, components *Components, _ *planning.Options) {
		configureDirectedDeliveryPlanner(t, planned, components)
		withParticipantRuntime(t, planned)
		supportDeliveryTools(t, planned, nil)
		claimDeliveryToolsOn(t, planned, compiledDeliverySource(t, source), textOf(selection["manifest_ref"]))
		component, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
		if err != nil {
			t.Fatal(err)
		}
		components.Participant = &deliveryToolRuntime{ParticipantRuntime: component}
	})
	// As in Python, the delivery tool driver is installed before the plan
	// is admitted. The rig installs the scheduled delivery again below.
	driver, err := NewInjectDeliveryBinding(plan.Model(), &deliveryCutFixture{directedDeliveryFixture: &directedDeliveryFixture{}})
	if err != nil {
		t.Fatal(err)
	}
	owner.delivery, _ = driver.(*injectDeliveryInstallation)
	actor := crossingIdentity{startupIdentity("operator"), []ParticipantAudienceBinding{{directedParticipant, directedAudience}}}
	world := submitDirectedWorldFixture(t, owner, store, plan, actor)
	application, spec, directed := installScheduledDeliveryFixture(t, owner, store, plan, actor, world)
	widenDeliveryPolicy(t, owner, spec)
	receipt, err := owner.DeliverParticipantInject(t.Context(), actor, application)
	if err != nil {
		t.Fatal(err)
	}
	rig := &deliveryToolRig{owner: owner, store: store, actor: actor, resolver: &deliveryCutFixture{directedDeliveryFixture: directed}, model: plan.Model()}
	rig.delivery, _ = receipt.OperationId.Value()
	rig.runtime = &deliveryToolRuntime{ParticipantRuntime: owner.target.components.Participant, script: script}
	owner.target.components.Participant = rig.runtime
	owner.delivery.resolver = rig.resolver
	if crossing, ok := owner.crossing.(*directedCrossingFixture); ok {
		owner.crossing = &deliveryToolPolicy{directedCrossingFixture: *crossing, subjects: []admission.Fragment{crossing.subject}}
	}
	claimDeliveryTools(t, owner, plan.Model(), textOf(selection["manifest_ref"]))
	if err = encodeTo(map[string]any{"request_key": "invoke-delivery-1", "delivery_operation_id": rig.delivery,
		"implementation_manifest": manifest, "implementation_selection": selection}, &rig.request); err != nil {
		t.Fatal(err)
	}
	required := make([]any, 0, len(spec.Requirements))
	for _, ref := range spec.Requirements {
		required = append(required, ref)
	}
	rig.evidence, err = admission.AdmitFragment(owner.validator, admission.ParticipantCrossingEvidence, map[string]any{
		"audience_scope_ref": directedAudience, "authorization_scope": "scope:briefing", "required_evidence_refs": required,
		"provenance_refs": []any{"provenance:crossing-review"}, "evidence_refs": []any{"evidence:crossing-review"},
		"object_marking_refs": []any{"marking:briefing"}, "loss_and_limitations": []any{"limitation:bounded-disclosure"},
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return rig
}

// widenDeliveryPolicy keeps the crossing policy valid for several tool crossings.
func widenDeliveryPolicy(t *testing.T, owner *runtimeOwner, spec injectDeliverySpec) {
	t.Helper()
	crossing, ok := owner.crossing.(*directedCrossingFixture)
	if !ok {
		t.Fatal("delivery fixture lost its crossing policy")
	}
	policy, err := admission.AdmitFragment(owner.validator, admission.CrossingPolicy, map[string]any{
		"policy_id": spec.Policy, "policy_revision": spec.PolicyRevision, "policy_digest": "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"policy_decision_ref": "decision:briefing", "decision_cut_ref": "cut:briefing", "effective_order": json.Number("5"),
		"valid_from_order": json.Number("4"), "valid_until_order": json.Number("200"),
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	crossing.policy = policy
}

func deliveryImplementation(t *testing.T) (map[string]any, map[string]any) {
	t.Helper()
	raw, err := os.ReadFile("../../contract/runtime/testdata/participant-binding.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest  map[string]any `json:"manifest"`
		Selection map[string]any `json:"selection"`
	}
	if decodeErr := json.Unmarshal(raw, &fixture); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	fixture.Selection["participant_address"] = directedParticipant
	return fixture.Manifest, fixture.Selection
}

// claimDeliveryTools claims v2 delivery tool actions with one exact probe offer.
func claimDeliveryTools(t *testing.T, owner *runtimeOwner, model processor.RuntimeModel, implementation string) {
	t.Helper()
	claimDeliveryToolsOn(t, &owner.target.manifest, model, implementation, "participant_ingress_admission")
}

// compiledDeliverySource compiles the rig scenario as the planner does.
//
//nolint:ireturn // The compiler returns the sealed runtime model.
func compiledDeliverySource(t *testing.T, source string) processor.RuntimeModel {
	t.Helper()
	scenario, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	return compiled.Model()
}

// claimDeliveryToolsOn claims the v2 delivery tools and the probe offer in a manifest.
func claimDeliveryToolsOn(t *testing.T, manifest *binding.BackendManifestV2, model processor.RuntimeModel, implementation string, extra ...string) {
	t.Helper()
	_, temporal, err := processor.ParticipantInvocationTools(model, "participant.behavior-specification.red-briefing", implementation, new(int64(4)), 2)
	if err != nil {
		t.Fatal(err)
	}
	var bindings []map[string]any
	if err = json.Unmarshal(temporal, &bindings); err != nil {
		t.Fatal(err)
	}
	digests := []any{}
	for _, row := range bindings {
		digests = append(digests, row["contract_digest"])
	}
	supportDeliveryTools(t, manifest, func(document map[string]any) {
		document["invocation_tool_actions"] = map[string]any{"semantic_versions": []any{deliveryToolSemantics},
			"max_tool_actions_per_invocation": 4, "max_concurrent_tool_actions_per_invocation": 2}
		document["execution_bindings"] = []any{map[string]any{"binding_id": "binding.delivery.probe", "action_contract_address": deliveryToolAction,
			"target_addresses": []any{deliveryToolTarget}, "participant_implementation_ref": implementation, "constraint_refs": []any{"constraint.probe"},
			"evidence_refs": []any{"evidence.probe"}, "max_action_attempts": 4, "max_in_flight": 2, "timeout_seconds": 30, "max_retries": 0,
			"temporal_contract_digests": digests}}
	}, extra...)
}

// withParticipantRuntime gives the planning manifest the full stub
// composition and keeps the configured observation offers.
func withParticipantRuntime(t *testing.T, manifest *binding.BackendManifestV2) {
	t.Helper()
	source, err := stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true, WithParticipantRuntime: true, WithTime: true,
		WithObservation: true, WithRealizationEnvelope: true})
	if err != nil {
		t.Fatal(err)
	}
	configured, _ := manifest.Capabilities.Value()
	capabilities, _ := source.Capabilities.Value()
	capabilities.Observation = configured.Observation
	if err = setField(&source.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	*manifest = source
}

// supportDeliveryTools claims exact tool affordances and tool profiles, then applies the change.
func supportDeliveryTools(t *testing.T, manifest *binding.BackendManifestV2, change func(map[string]any), extra ...string) {
	t.Helper()
	capabilities, _ := manifest.Capabilities.Value()
	participant, _ := capabilities.ParticipantRuntime.Value()
	document, err := transportObject(participant)
	if err != nil {
		t.Fatal(err)
	}
	features := append([]string{"tool_affordances", "scoped_tool_affordances"}, extra...)
	behavior, _ := document["supported_behavior_features"].([]any)
	rows, _ := document["feature_support"].([]any)
	kept := []any{}
	for _, raw := range rows {
		if row := asObject(raw); !slices.Contains(features, textOf(row["feature"])) {
			kept = append(kept, raw)
		}
	}
	for _, feature := range features {
		if !slices.Contains(behavior, any(feature)) {
			behavior = append(behavior, feature)
		}
		kept = append(kept, map[string]any{"feature": feature, "support_level": "exact", "evidence_refs": []any{"evidence.probe"}, "limitation_refs": []any{}})
	}
	document["supported_behavior_features"], document["feature_support"] = behavior, kept
	document["tool_profiles"] = map[string]any{"semantic_versions": []any{"participant-tool-profile/v1"}, "max_bindings_per_profile": 4, "max_participants_per_binding": 4}
	if change != nil {
		change(document)
	}
	if err = setField(&capabilities.ParticipantRuntime, document); err != nil {
		t.Fatal(err)
	}
	if err = setField(&manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
}

func deliveryToolRequest(port backend.DeliveryToolActionPort) runtimecontract.ToolActionRequest {
	identity := port.Identity()
	return runtimecontract.ToolActionRequest{ToolCallID: "call-1", InvocationActionInstanceID: identity.InvocationActionInstanceID,
		ParticipantAddress: identity.ParticipantAddress, EpisodeID: identity.EpisodeID, ParticipantImplementationRef: identity.ParticipantImplementationRef,
		ToolAffordanceAddress: deliveryToolAffordance, ActionContractAddress: deliveryToolAction, ObservationBoundaryAddress: deliveryToolBoundary,
		TargetAddresses: []string{deliveryToolTarget}, ExecutionScopeRef: identity.ExecutionScopeRef, ExecutionGeneration: identity.ExecutionGeneration}
}

//
//nolint:ireturn // Outcomes are sealed admission fragments.
func deliveryToolOutcome(t *testing.T, owner *runtimeOwner, port backend.DeliveryToolActionPort, receipt runtimecontract.ToolActionReceipt) admission.Fragment {
	t.Helper()
	identity := port.Identity()
	input := receipt.Binding.Input()
	point := identity.ObservationPoint
	if len(input.TemporalContexts) > 0 {
		point = textOf(asObject(input.TemporalContexts[0].Document())["observation_point"])
	}
	outcome, err := admission.AdmitFragment(owner.validator, admission.ParticipantActionResult, map[string]any{"status": stateSucceeded,
		"participant_address": identity.ParticipantAddress, "episode_id": identity.EpisodeID, "action_instance_id": receipt.ActionInstanceID,
		"action_contract_address": input.ActionContractAddress, "observation_point": point}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

func (rig *deliveryToolRig) state(t *testing.T, receipt binding.OperationReceiptV1) string {
	t.Helper()
	id, _ := receipt.OperationId.Value()
	status, err := rig.owner.Operation(t.Context(), rig.actor, id)
	if err != nil {
		t.Fatal(err)
	}
	state, _ := status.State.Value()
	return string(state)
}

func (rig *deliveryToolRig) behavior(t *testing.T) []map[string]any {
	t.Helper()
	histories, _ := rig.store.snapshot.Snapshot.ParticipantBehaviorHistory.Value()
	var events []map[string]any
	if err := encodeTo(histories[directedParticipant], &events); err != nil {
		t.Fatal(err)
	}
	return events
}

// Python: test_public_delivery_invocation_without_autonomous_policy.
func TestRuntimeInvokesADeliveryWithoutAutonomousPolicy(t *testing.T) {
	rig := newDeliveryToolRig(t, nil)
	receipt, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request)
	if err != nil {
		t.Fatal(err)
	}
	if state := rig.state(t, receipt); state != stateSucceeded || rig.runtime.calls != 1 || !rig.runtime.port.Closed() {
		t.Fatalf("invocation state %q after %d calls", state, rig.runtime.calls)
	}
	replay, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request)
	if err != nil || !sameWire(replay, receipt) || rig.runtime.calls != 1 {
		t.Fatalf("retry was not replayed from the retained claim: %v", err)
	}
}

// Python: test_tool_is_independently_admitted_dispatched_and_recorded.
func TestRuntimeAdmitsDispatchesAndRecordsADeliveryTool(t *testing.T) {
	var granted string
	var rig *deliveryToolRig
	rig = newDeliveryToolRig(t, func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		var err error
		granted, err = admitDispatchAndComplete(ctx, t, rig, port)
		if err != nil {
			return deliveryOutcome("failed"), err
		}
		return deliveryOutcome("succeeded"), nil
	})
	receipt, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request)
	if err != nil {
		t.Fatal(err, rig.runtime.err)
	}
	if state := rig.state(t, receipt); state != stateSucceeded || granted == "" {
		t.Fatalf("invocation state %q with grant %q: %v", state, granted, rig.runtime.err)
	}
	events := rig.behavior(t)
	if len(events) != 3 || events[0]["event_type"] != "action_attempted" || events[1]["event_type"] != "state_transition_recorded" ||
		events[2]["event_type"] != "observation_emitted" {
		t.Fatalf("tool history differs: %v", events)
	}
	context := asObject(events[2]["invocation_tool_context"])
	if context["delivery_operation_ref"] != rig.delivery || context["semantics"] != deliveryToolSemantics || context["invocation_action_contract_address"] != nil ||
		asObject(events[2]["action_result"])["status"] != "succeeded" || events[2]["action_instance_id"] != granted {
		t.Fatalf("tool history context differs: %v", events[2])
	}
	// Python: test_delivery_tool_history_context_does_not_invent_an_outer_action.
	document, err := transportObject(rig.store.snapshot.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if raw, marshalErr := json.Marshal(document); marshalErr != nil || rig.owner.validator.CheckPortable("runtime-snapshot-v1", raw, snapshotLimits()) != nil {
		t.Fatal("the recorded delivery tool history is not a valid snapshot")
	}
	recorded := asObject(requireType[[]any](t, asObject(document["participant_behavior_history"])[directedParticipant])[2])
	asObject(recorded["invocation_tool_context"])["invocation_action_contract_address"] = "fabricated"
	if raw, marshalErr := json.Marshal(document); marshalErr != nil || rig.owner.validator.CheckPortable("runtime-snapshot-v1", raw, snapshotLimits()) == nil {
		t.Fatal("a delivery tool context with an invented outer action was admitted")
	}
}

// admitDispatchAndComplete admits one tool twice, dispatches it twice and
// completes it twice. Only the first dispatch may grant the effect.
func admitDispatchAndComplete(ctx context.Context, t *testing.T, rig *deliveryToolRig, port backend.DeliveryToolActionPort) (string, error) {
	t.Helper()
	request := deliveryToolRequest(port)
	admitted, err := port.AdmitWithEvidence(ctx, request, rig.evidence)
	if err != nil || !admitted.Admitted || admitted.Binding == nil {
		return "", errors.Join(err, errors.New("tool admission refused: "+deref(admitted.Refusal)))
	}
	if again, againErr := port.AdmitWithEvidence(ctx, request, rig.evidence); againErr != nil || !sameDecision(again, admitted) {
		return "", errors.New("admission retry changed")
	}
	grant, err := port.Dispatch(ctx, *admitted.ActionInstanceID)
	if err != nil || !grant.Accepted {
		return "", errors.Join(err, errors.New("dispatch refused: "+deref(grant.Refusal)))
	}
	if repeated, _ := port.Dispatch(ctx, grant.ActionInstanceID); deref(repeated.Refusal) != refuseStateConflict {
		return "", errors.New("a grant was issued twice")
	}
	outcome := deliveryToolOutcome(t, rig.owner, port, grant)
	for range 2 {
		if completed, completeErr := port.Complete(ctx, grant.ActionInstanceID, outcome); completeErr != nil || !completed.Accepted {
			return "", errors.Join(completeErr, errors.New("completion refused: "+deref(completed.Refusal)))
		}
	}
	return grant.ActionInstanceID, nil
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func sameDecision(left, right runtimecontract.ToolActionDecision) bool {
	return left.Admitted == right.Admitted && deref(left.ActionInstanceID) == deref(right.ActionInstanceID) && deref(left.Refusal) == deref(right.Refusal)
}

// Python: test_foreign_tool_bindings_receive_no_grant_or_behavior_history.
func TestRuntimeRefusesForeignDeliveryToolBindings(t *testing.T) {
	for name, change := range map[string]struct {
		apply   func(*runtimecontract.ToolActionRequest)
		refusal string
	}{
		"target": {func(r *runtimecontract.ToolActionRequest) { r.TargetAddresses = []string{"provision.node.foreign"} }, refuseTargetUnbound},
		"boundary": {func(r *runtimecontract.ToolActionRequest) {
			r.ObservationBoundaryAddress = "participant.observation-boundary.foreign"
		}, refuseBoundaryUnbound},
		"episode":    {func(r *runtimecontract.ToolActionRequest) { r.EpisodeID = "foreign" }, refuseMismatch},
		"generation": {func(r *runtimecontract.ToolActionRequest) { r.ExecutionGeneration = 9999 }, refuseMismatch},
		"affordance": {func(r *runtimecontract.ToolActionRequest) {
			r.ToolAffordanceAddress = "participant.behavior-specification.foreign.tool-affordance.probe"
		}, refuseBindingUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			var decision runtimecontract.ToolActionDecision
			var rig *deliveryToolRig
			rig = newDeliveryToolRig(t, func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
				request := deliveryToolRequest(port)
				change.apply(&request)
				var err error
				decision, err = port.AdmitWithEvidence(ctx, request, rig.evidence)
				return deliveryOutcome("succeeded"), err
			})
			before := rig.resolver.cuts
			receipt, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request)
			if err != nil {
				t.Fatal(err)
			}
			if decision.Admitted || deref(decision.Refusal) != change.refusal || rig.resolver.cuts != before || len(rig.behavior(t)) != 0 ||
				rig.state(t, receipt) != stateSucceeded {
				t.Fatalf("foreign binding decision %+v, refusal %q", decision, deref(decision.Refusal))
			}
		})
	}
}

// Python: test_live_authority_revocation_refuses_tool_effect.
func TestRuntimeRevokedDeliveryAuthorityRefusesTheToolEffect(t *testing.T) {
	for _, phase := range []string{"admit", "dispatch"} {
		t.Run(phase, func(t *testing.T) {
			var refusal string
			var rig *deliveryToolRig
			rig = newDeliveryToolRig(t, func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
				var err error
				refusal, err = revokeDuring(ctx, rig, port, phase)
				return deliveryOutcome("succeeded"), err
			})
			receipt, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request)
			if err != nil {
				t.Fatal(err)
			}
			if refusal != refuseAuthorityDenied || rig.state(t, receipt) != stateSucceeded {
				t.Fatalf("revoked %s refusal %q", phase, refusal)
			}
			for _, event := range rig.behavior(t) {
				if asObject(event["invocation_tool_context"])["settlement"] != toolWithheld {
					t.Fatalf("a revoked tool reached an effect: %v", event)
				}
			}
		})
	}
}

// revokeDuring revokes the live authority before the named phase and
// returns the refusal of that phase.
func revokeDuring(ctx context.Context, rig *deliveryToolRig, port backend.DeliveryToolActionPort, phase string) (string, error) {
	rig.resolver.revoked = phase == "admit"
	admitted, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
	if err != nil || phase == "admit" {
		return deref(admitted.Refusal), err
	}
	rig.resolver.revoked = true
	grant, err := port.Dispatch(ctx, *admitted.ActionInstanceID)
	return deref(grant.Refusal), err
}

// Python: test_settled_child_survives_enclosing_invocation_failure.
func TestRuntimeSettledDeliveryToolSurvivesInvocationFailure(t *testing.T) {
	for _, failure := range []string{"error", "failed"} {
		t.Run(failure, func(t *testing.T) { checkRuntimeSettledDeliveryToolSurvivesInvocationFailure(t, failure) })
	}
}

func checkRuntimeSettledDeliveryToolSurvivesInvocationFailure(t *testing.T, failure string) {
	t.Helper()
	var rig *deliveryToolRig
	rig = newDeliveryToolRig(t, func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		if err := completeOneTool(ctx, t, rig, port); err != nil {
			return deliveryOutcome("succeeded"), err
		}
		if failure == "error" {
			return deliveryOutcome("succeeded"), errors.New("enclosing invocation failed")
		}
		return deliveryOutcome("failed"), nil
	})
	receipt, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"error": stateIndeterminate, "failed": stateFailed}[failure]
	events := rig.behavior(t)
	if state := rig.state(t, receipt); state != want || len(events) != 3 || asObject(events[2]["invocation_tool_context"])["settlement"] != toolCompleted {
		t.Fatalf("invocation %q with tool history %v", state, events)
	}
}

// completeOneTool admits, dispatches and completes one tool.
func completeOneTool(ctx context.Context, t *testing.T, rig *deliveryToolRig, port backend.DeliveryToolActionPort) error {
	t.Helper()
	admitted, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
	if err != nil || !admitted.Admitted {
		return errors.Join(err, errors.New("admission refused"))
	}
	grant, err := port.Dispatch(ctx, *admitted.ActionInstanceID)
	if err != nil || !grant.Accepted {
		return errors.Join(err, errors.New("dispatch refused"))
	}
	_, err = port.Complete(ctx, grant.ActionInstanceID, deliveryToolOutcome(t, rig.owner, port, grant))
	return err
}

// Python: test_restart_settles_interrupted_children_without_repeating_effects.
func TestRuntimeRestartSettlesInterruptedDeliveryTools(t *testing.T) {
	var crashed startupStore
	var rig *deliveryToolRig
	rig = newDeliveryToolRig(t, func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		if err := interruptTools(ctx, rig, port); err != nil {
			return deliveryOutcome("succeeded"), err
		}
		crashed = *rig.store
		crashed.records = maps.Clone(rig.store.records)
		crashed.events = slices.Clone(rig.store.events)
		return deliveryOutcome("succeeded"), nil
	})
	if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil || rig.runtime.err != nil {
		t.Fatal(err, rig.runtime.err)
	}
	if err := rig.owner.Close(); err != nil {
		t.Fatal(err)
	}
	*rig.store = crashed
	restarted, err := newRuntimeOwner(t.Context(), rig.owner.target, Options{Profile: profile.P1, Store: restartStore{rig.store}, Lease: &ownerLease{},
		Authority: startupAuthority{}, Clock: testStartupClock, CrossingPolicy: rig.owner.crossing, EnforceFinalSinkFlowControl: new(rig.owner.requireFlow)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restarted.Close() })
	settled := map[string]string{}
	for _, event := range rig.behavior(t) {
		settled[textOf(event["action_instance_id"])] = textOf(asObject(event["invocation_tool_context"])["settlement"])
	}
	states := deliveryToolStates(rig.store)
	if rig.runtime.calls != 1 || len(rig.behavior(t)) != 6 || len(settled) != 2 || states[stateAccepted]+states[stateRunning] != 0 ||
		states[stateIndeterminate] != 2 || states[stateCancelled] != 1 {
		t.Fatalf("restart settled %v with record states %v after %d calls", settled, states, rig.runtime.calls)
	}
}

// interruptTools leaves one dispatched tool and one admitted tool open.
func interruptTools(ctx context.Context, rig *deliveryToolRig, port backend.DeliveryToolActionPort) error {
	first := deliveryToolRequest(port)
	second := first
	second.ToolCallID = "call-2"
	admitted, err := port.AdmitWithEvidence(ctx, first, rig.evidence)
	if err != nil || !admitted.Admitted {
		return errors.Join(err, errors.New("admission refused"))
	}
	if grant, dispatchErr := port.Dispatch(ctx, *admitted.ActionInstanceID); dispatchErr != nil || !grant.Accepted {
		return errors.Join(dispatchErr, errors.New("dispatch refused"))
	}
	if pending, admitErr := port.AdmitWithEvidence(ctx, second, rig.evidence); admitErr != nil || !pending.Admitted {
		return errors.Join(admitErr, errors.New("second admission refused: "+deref(pending.Refusal)))
	}
	return nil
}

// deliveryToolStates counts the states of the tool children and their pass.
func deliveryToolStates(store *startupStore) map[string]int {
	states := map[string]int{}
	for _, record := range store.records {
		state, _ := record.Status().State.Value()
		if deliveryToolChild(record) || record.AdmissionContext().OperationKind == compositionPhaseKind {
			states[string(state)]++
		}
	}
	return states
}

// restartStore admits the next execution generation for a restarted owner.
type restartStore struct{ *startupStore }

func (restartStore) AdmitExecutionGeneration(context.Context) (int64, error) { return 2, nil }

// Python: test_child_shared_time_is_bound_and_assessed_by_runtime.
func TestRuntimeBindsAndAssessesDeliveryToolSharedTime(t *testing.T) {
	for _, mode := range []string{"valid", "missing", "foreign"} {
		t.Run(mode, func(t *testing.T) { checkRuntimeBindsAndAssessesDeliveryToolSharedTime(t, mode) })
	}
}

func checkRuntimeBindsAndAssessesDeliveryToolSharedTime(t *testing.T, mode string) {
	t.Helper()
	var rig *deliveryToolRig
	var failure error
	rig = newDeliveryToolRigFor(t, deliveryTemporalSDL(), func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		failure = completeWithSharedTimeProof(ctx, t, rig, port, mode)
		return deliveryOutcome("succeeded"), nil
	})
	if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil || failure != nil {
		t.Fatal(err, failure)
	}
	document, err := transportObject(rig.store.snapshot.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if raw, marshalErr := json.Marshal(document); marshalErr != nil || rig.owner.validator.CheckPortable("runtime-snapshot-v1", raw, snapshotLimits()) != nil {
		t.Fatal("the recorded temporal history is not valid")
	}
	events := rig.behavior(t)
	want := map[string]string{"valid": "met"}[mode]
	if want == "" {
		want = "indeterminate"
	}
	assessments := asList(events[len(events)-1]["temporal_assessments"])
	if len(assessments) == 0 || asObject(assessments[0])["status"] != want {
		t.Fatalf("terminal temporal assessment is %v, want %s", assessments, want)
	}
}

// completeWithSharedTimeProof admits and dispatches one tool, checks its
// runtime-bound shared-time context and completes it with the proof of the mode.
func completeWithSharedTimeProof(ctx context.Context, t *testing.T, rig *deliveryToolRig, port backend.DeliveryToolActionPort, mode string) error {
	t.Helper()
	decision, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
	if err != nil || !decision.Admitted {
		return errors.Join(err, errors.New("tool admission refused: "+deref(decision.Refusal)))
	}
	grant, err := port.Dispatch(ctx, *decision.ActionInstanceID)
	if err != nil || !grant.Accepted {
		return errors.Join(err, errors.New("dispatch refused: "+deref(grant.Refusal)))
	}
	input := grant.Binding.Input()
	if len(input.TemporalContexts) == 0 {
		return errors.New("the grant carries no temporal context")
	}
	shared := asObject(asObject(input.TemporalContexts[0].Document())["shared_time"])
	identity := port.Identity()
	generation, _ := requireType[json.Number](t, shared["execution_generation"]).Int64()
	if shared["action_instance_id"] != grant.ActionInstanceID || shared["execution_scope_ref"] != identity.ExecutionScopeRef || generation != identity.ExecutionGeneration {
		return errors.New("the shared-time context is not bound to its grant and invocation")
	}
	outcome, err := transportObject(deliveryToolOutcome(t, rig.owner, port, grant).Document())
	if err != nil {
		return err
	}
	if mode != "missing" {
		bound := maps.Clone(shared)
		if mode == "foreign" {
			bound["action_instance_id"] = "foreign"
		}
		outcome["temporal_evidence"] = []any{map[string]any{"context": bound, "observation_boundary_address": input.ObservationBoundaryAddress,
			"event_point": "end", "coordinate": shared["submitted_at"], "evidence_refs": []any{input.ObservationBoundaryEvidenceRefs[0]}}}
	}
	result, err := admission.AdmitFragment(rig.owner.validator, admission.ParticipantActionResult, outcome, snapshotLimits())
	if err != nil {
		return err
	}
	receipt, err := port.Complete(ctx, grant.ActionInstanceID, result)
	if err != nil || receipt.Accepted != (mode != "foreign") {
		return errors.Join(err, errors.New("completion acceptance differs from the reference: "+deref(receipt.Refusal)))
	}
	return nil
}
