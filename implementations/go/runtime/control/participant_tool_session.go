package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const toolSemantics = "participant-invocation-tool-actions/v1"

// errToolAttach marks a participant runtime that cannot host tool actions.
var errToolAttach = errors.New("invocation tool-action attachment did not complete")

// invocationToolBinding is one compiled tool affordance action of a policy.
type invocationToolBinding struct {
	Affordance   string            `json:"tool_affordance_address"`
	Action       string            `json:"action_contract_address"`
	Boundaries   []string          `json:"observation_boundary_addresses"`
	Participants []string          `json:"participant_addresses"`
	Targets      []string          `json:"target_addresses"`
	SharedTime   bool              `json:"shared_time_bound"`
	Evidence     []json.RawMessage `json:"observation_boundary_evidence_refs"`
	Interaction  *executionBinding `json:"interaction"`
}

// evidenceFor returns the evidence refs that the binding pairs with boundary.
func (b *invocationToolBinding) evidenceFor(boundary string) []string {
	for _, raw := range b.Evidence {
		var pair []json.RawMessage
		var address string
		var refs []string
		if json.Unmarshal(raw, &pair) != nil || len(pair) != 2 || json.Unmarshal(pair[0], &address) != nil || address != boundary {
			continue
		}
		if json.Unmarshal(pair[1], &refs) == nil {
			return refs
		}
	}
	return nil
}

// toolConfiguration returns the claimed tool-action composition of one pass,
// or nil when the backend does not claim it.
func (p *runtimeOwner) toolConfiguration() (*toolConfiguration, error) {
	configuration, err := claimedToolActions(p.target.manifest)
	if configuration != nil {
		configuration.crossing, configuration.registry = componentPresent(p.crossing), newToolRegistry()
	}
	return configuration, err
}

// requireToolHosting refuses a tool-action claim from a participant runtime
// that cannot attach ports.
func requireToolHosting(manifest binding.BackendManifestV2, component backend.AutonomousParticipantRuntime) error {
	claimed, err := claimedToolActions(manifest)
	if err != nil {
		return err
	}
	if hosting, ok := component.(backend.InvocationToolParticipantRuntime); claimed != nil && (!ok || !componentPresent(hosting)) {
		return invalidCommand()
	}
	return nil
}

// claimedToolActions decodes the backend's tool-action claim, or returns nil.
func claimedToolActions(manifest binding.BackendManifestV2) (*toolConfiguration, error) {
	capabilities, _ := manifest.Capabilities.Value()
	raw, _ := capabilities.ParticipantRuntime.Value()
	if !declared(capabilities.ParticipantRuntime) {
		return nil, nil //nolint:nilnil // A manifest without a participant runtime claims no tool actions.
	}
	var runtime struct {
		Claim *struct {
			Versions   []string `json:"semantic_versions"`
			Max        *int64   `json:"max_tool_actions_per_invocation"`
			Concurrent int64    `json:"max_concurrent_tool_actions_per_invocation"`
		} `json:"invocation_tool_actions"`
		Offers []executionOffer `json:"execution_bindings"`
	}
	if err := json.Unmarshal(raw, &runtime); err != nil {
		return nil, invalidCommand()
	}
	if runtime.Claim == nil || !slices.Contains(runtime.Claim.Versions, toolSemantics) {
		return nil, nil //nolint:nilnil // A manifest without the tool semantics claims no tool actions.
	}
	return &toolConfiguration{maxActions: runtime.Claim.Max, maxConcurrent: runtime.Claim.Concurrent, offers: runtime.Offers}, nil
}

// toolEffectsFenced reports unknown hosted effects in this pass.
func (r *schedulingRun) toolEffectsFenced() bool {
	for _, port := range r.sessions {
		if port.hasUnresolvedEffects() {
			return true
		}
	}
	return false
}

// openToolSession opens the port of one serial outer invocation. It refuses
// a new outer dispatch once hosted effects are unknown. A refusal or an
// attachment failure fails the pass before any dispatch.
func (p *runtimeOwner) openToolSession(ctx context.Context, dispatch scheduledDispatch, episode string, run *schedulingRun) (*toolPort, bool, error) {
	participant := dispatch.due.participant
	if run.toolEffectsFenced() {
		run.fail(schedulingDiagnostic("runtime.participant-invocation-tool-effects-fenced", participant))
		return nil, false, nil
	}
	port, err := p.attachToolSession(ctx, dispatch, episode, run)
	if err != nil {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		run.fail(schedulingDiagnostic("runtime.participant-invocation-tool-attach-failed", participant))
		return nil, false, nil
	}
	return port, true, nil
}

// openConcurrentToolSessions attaches one port per peer before the batch
// call. A fence or a failed attachment restores the state before the batch.
func (p *runtimeOwner) openConcurrentToolSessions(ctx context.Context, batch *concurrentBatch, run *schedulingRun) ([]*toolPort, bool, error) {
	ports := make([]*toolPort, len(batch.peers))
	code := ""
	var err error
	if run.toolEffectsFenced() {
		code = "runtime.participant-invocation-tool-effects-fenced"
	}
	for i := 0; code == "" && i < len(batch.peers); i++ {
		peer := batch.peers[i]
		episode, _ := peer.state[keyEpisodeID].(string)
		if ports[i], err = p.attachToolSession(ctx, peer.dispatch, episode, run); err != nil {
			code = "runtime.participant-invocation-tool-attach-failed"
		}
	}
	if code == "" {
		return ports, true, nil
	}
	closeToolPorts(ctx, ports)
	run.snapshot = batch.before
	run.fail(schedulingDiagnostic(code, batch.policy.Address))
	return nil, false, ctx.Err()
}

func closeToolPorts(ctx context.Context, ports []*toolPort) {
	for _, port := range ports {
		if port != nil {
			port.close(context.WithoutCancel(ctx))
		}
	}
}

// attachToolSession opens and attaches the port of one outer invocation,
// or returns nil when the participant hosts no tool action.
func (p *runtimeOwner) attachToolSession(ctx context.Context, dispatch scheduledDispatch, episode string, run *schedulingRun) (*toolPort, error) {
	participant := dispatch.due.participant
	if run.tools == nil || !slices.ContainsFunc(dispatch.due.policy.Tools, func(b invocationToolBinding) bool { return slices.Contains(b.Participants, participant) }) {
		return nil, nil //nolint:nilnil // A dispatch without hosted tools opens no port.
	}
	histories, _ := run.snapshot.ParticipantBehaviorHistory.Value()
	port := &toolPort{
		owner: p, outer: dispatch.input, episode: episode, policy: dispatch.due.policy, configuration: run.tools, stateKey: dispatch.due.key,
		priorHistory: len(histories[participant]), entries: map[string]*toolEntry{}, byAction: map[string]*toolEntry{},
	}
	for _, context := range dispatch.input.TemporalContexts {
		if asObject(context.Document())["shared_time"] == nil {
			port.toolContexts = append(port.toolContexts, context)
		}
	}
	// The pass owns cleanup before backend code runs. The port stays inactive until dispatch.
	run.sessions = append(run.sessions, port)
	component, ok := p.target.components.Participant.(backend.InvocationToolParticipantRuntime)
	err := errToolAttach
	if ok && componentPresent(component) {
		_, err = boundedCall(ctx, p, execution.Effect, p.supervision.Execution, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, component.AttachInvocationToolActions(ctx, port)
		})
	}
	if err != nil {
		port.close(context.WithoutCancel(ctx))
		return nil, err
	}
	return port, nil
}

// settleToolSessions closes every port of the pass and commits each settled
// tool action into portable history.
func (p *runtimeOwner) settleToolSessions(ctx context.Context, run *schedulingRun) error {
	sessions := run.sessions
	run.sessions = nil
	for _, port := range sessions {
		records := port.close(context.WithoutCancel(ctx))
		if len(records) > 0 {
			if err := commitToolSession(run, port, records); err != nil {
				return err
			}
		}
		if port.failures() > 0 {
			run.fail(schedulingDiagnostic("runtime.participant-invocation-tool-ledger-failed", port.outer.ParticipantAddress))
		}
	}
	return nil
}

func commitToolSession(run *schedulingRun, port *toolPort, records []*toolEntry) error {
	participant := port.outer.ParticipantAddress
	if staleToolSession(run.snapshot, port) {
		run.fail(schedulingDiagnostic("runtime.participant-invocation-tool-settlement-stale", participant))
		return nil
	}
	if err := insertToolHistory(&run.snapshot, port, records); err != nil {
		return err
	}
	run.changed = append(run.changed, participant)
	if !slices.ContainsFunc(records, func(entry *toolEntry) bool { return entry.settlement == toolIndeterminate }) {
		return nil
	}
	if err := failSchedulerState(&run.snapshot, port.stateKey); err != nil {
		return err
	}
	run.fail(schedulingDiagnostic("runtime.participant-invocation-tool-action-indeterminate", participant))
	run.changed = append(run.changed, port.stateKey)
	return nil
}

// staleToolSession reports a changed episode or execution generation.
func staleToolSession(snapshot binding.RuntimeSnapshotV1, port *toolPort) bool {
	episodes, _ := snapshot.ParticipantEpisodeResults.Value()
	episode, _ := episodes[port.outer.ParticipantAddress].EpisodeId.Value()
	services, _ := snapshot.ParticipantExecutionServices.Value()
	service, found := services[*port.outer.ExecutionScopeRef]
	if !found || episode != port.episode {
		return true
	}
	generation, e1 := resourceFieldNumber(service.Generation)
	observed, e2 := resourceFieldNumber(service.ObservedGeneration)
	want := *port.outer.ExecutionGeneration
	return e1 != nil || e2 != nil || generation != want || observed != want
}

func failSchedulerState(snapshot *binding.RuntimeSnapshotV1, key string) error {
	states := ensuredRows(&snapshot.ParticipantAutonomousExecutionStates)
	state, found := states[key]
	if !found {
		return schedulingUnavailable()
	}
	document, err := transportObject(state)
	if err != nil {
		return err
	}
	document[keyLifecycleState] = stateFailed
	if err = encodeTo(document, &state); err != nil {
		return err
	}
	states[key] = state
	return setField(&snapshot.ParticipantAutonomousExecutionStates, states)
}

// insertToolHistory puts the tool events before the outer action_attempted
// event that follows the history the outer call saw.
func insertToolHistory(snapshot *binding.RuntimeSnapshotV1, port *toolPort, records []*toolEntry) error {
	participant := port.outer.ParticipantAddress
	histories := ensuredRows(&snapshot.ParticipantBehaviorHistory)
	events, err := withToolEvents(histories[participant], port, records)
	if err != nil {
		return err
	}
	histories[participant] = events
	return setField(&snapshot.ParticipantBehaviorHistory, histories)
}

func withToolEvents[E any](current []E, port *toolPort, records []*toolEntry) ([]E, error) {
	position := len(current)
	for i := min(port.priorHistory, len(current)); i < len(current); i++ {
		document, err := transportObject(current[i])
		if err != nil {
			return nil, err
		}
		if document[keyActionInstanceID] == port.outer.ActionInstanceID && document[keyEventType] == eventActionAttempted {
			position = i
			break
		}
	}
	inserted := []E{}
	for _, entry := range records {
		for _, document := range toolEvents(port, entry) {
			var event E
			if err := encodeTo(document, &event); err != nil {
				return nil, err
			}
			inserted = append(inserted, event)
		}
	}
	return slices.Concat(current[:position], inserted, current[position:]), nil
}

// toolEvents builds the ordered three-event history of one settled tool action.
func toolEvents(port *toolPort, entry *toolEntry) []map[string]any {
	request := entry.request
	result := compactToolResult(entry.result.Document())
	status, _ := result[keyStatus].(string)
	digested := digest.SHA256([]byte(entry.id + "\x00" + entry.settlement + "\x00" + status))
	common := func(event map[string]any) map[string]any {
		event[keyParticipantAddress], event[keyEpisodeID], event[keyActionInstanceID] = request.ParticipantAddress, request.EpisodeID, entry.id
		event[keyActionContractAddress], event["phase_realization"] = request.ActionContractAddress, "runtime_mediated"
		event["invocation_tool_context"] = map[string]any{
			"semantics": toolSemantics, "invocation_action_instance_id": port.outer.ActionInstanceID, "invocation_action_contract_address": port.outer.ActionContractAddress,
			"tool_affordance_address": request.ToolAffordanceAddress, "tool_call_id": request.ToolCallID, "admission_ordinal": entry.ordinal, "settlement": entry.settlement,
			keyExecutionScopeRef: request.ExecutionScopeRef, keyExecutionGeneration: request.ExecutionGeneration,
		}
		if len(port.toolContexts) > 0 {
			contexts := make([]any, len(port.toolContexts))
			for i, context := range port.toolContexts {
				contexts[i] = context.Document()
			}
			event["temporal_contexts"] = contexts
		}
		return event
	}
	observation := observationTerminal
	if entry.settlement == toolIndeterminate {
		observation = "orphaned_action"
	}
	selection := asObject(port.outer.ImplementationSelection.Document())
	identity := asObject(selection["implementation_identity"])
	emitted := common(map[string]any{
		keyEventType: "observation_emitted", keyTimestamp: entry.settledAt, keyObservationBoundaryAddress: request.ObservationBoundaryAddress,
		"observation_status": observation, keyLifecyclePhase: "observation_emission", keyPostStateDigest: digested, "action_result": result,
	})
	if refs := asList(result[keyEvidenceRefs]); len(refs) > 0 {
		emitted["details"] = map[string]any{keyEvidenceRefs: refs}
	}
	return []map[string]any{
		common(map[string]any{
			keyEventType: eventActionAttempted, keyTimestamp: entry.admittedAt, keyLifecyclePhase: "selection_or_admission", "admission_disposition": "admitted",
			"actor_provenance": fmt.Sprintf("participant-implementation:%v@%v", identity["name"], identity["version"]),
		}),
		common(map[string]any{
			keyEventType: "state_transition_recorded", keyTimestamp: entry.settledAt, keyLifecyclePhase: "state_update_commit",
			"state_transition_kind": "participant_tool_action_settled", keyPostStateDigest: digested,
		}),
		emitted,
	}
}

// compactToolResult drops empty and null members, as the portable event
// payload omits default values.
func compactToolResult(document any) map[string]any {
	result := map[string]any{}
	for key, value := range asObject(document) {
		switch typed := value.(type) {
		case nil:
			continue
		case []any:
			if len(typed) == 0 {
				continue
			}
		}
		result[key] = value
	}
	return result
}

// toolParent returns the running pass claim that parents the hosted tool
// actions of an open dispatch. The parent is a composition-phase operation.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func toolParent(ledger schedulingLedger, index int) provider.OperationRecord {
	records := ledger.dispatches()
	if index < 0 || index >= len(records) {
		return nil
	}
	return ledger.passClaim()
}
