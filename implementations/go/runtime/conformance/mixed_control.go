package conformance

import (
	"context"
	"fmt"
	"slices"
	"strings"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

type mixedControlMeasurement struct {
	events     []map[string]any
	failures   []string
	unrealized bool
	dispatches int
	cleanup    bool
}

func (m *mixedControlMeasurement) check(condition bool, failure string) {
	if !condition {
		m.failures = append(m.failures, failure)
	}
}
func (r *Runner) driveMixedControl(ctx context.Context, _ MixedHarness, c mixedCaseDef, _ MixedRequest, configuration MixedControlConfiguration, result portable.Case) (output portable.Case, err error) {
	output = result
	if configuration.Model == nil || configuration.Runtime.MixedControl == nil || configuration.Runtime.Store == nil || configuration.Identity == nil || configuration.Actor == nil || configuration.Intent == nil {
		return result, invalid()
	}
	options := configuration.Runtime
	if options.Participants.OutcomeModel == nil {
		options.Participants.OutcomeModel = configuration.Model
	}
	owner, err := openProbe(ctx, configuration.Target, options, nil)
	if err != nil {
		return result, err
	}

	measured := mixedControlMeasurement{cleanup: true}
	defer func() {
		recordProbeClosure(&output, measured.cleanup)
		if err != nil {
			appendFailure(&output, "conformance.mixed-case-failed", c.id)
		}
	}()
	defer finishProbe(ctx, owner.plane, &err, &measured.cleanup)
	if err = driveReusableControl(ctx, owner, c, configuration, &measured); err != nil {
		return output, err
	}
	return r.mixedControlResult(c, configuration, measured, output)
}

func controlHistory(snapshot map[string]any, participant string) []map[string]any {
	rows, _ := mapValue(snapshot, "participant_control_history")[participant].([]any)
	return objectRows(rows)
}
func retainedControl(ctx context.Context, owner *probeOwner, configuration MixedControlConfiguration, intent admission.Fragment, key string) (string, map[string]any, error) {
	receipt, err := owner.plane.RecordParticipantControl(ctx, configuration.Identity, configuration.Participant, intent, configuration.Action.Evidence, key)
	if err != nil {
		return "", nil, err
	}
	_, state, err := operationState(ctx, owner.plane, configuration.Identity, receipt)
	if err != nil {
		return "", nil, err
	}
	snapshot, err := owner.plane.Snapshot(ctx, configuration.Identity)
	if err != nil {
		return "", nil, err
	}
	history := controlHistory(snapshotDocument(snapshot.Snapshot), configuration.Participant)
	if len(history) == 0 {
		return state, nil, nil
	}
	return state, mapValue(history[len(history)-1], "occurrence"), nil
}
func driveReusableControl(ctx context.Context, owner *probeOwner, c mixedCaseDef, configuration MixedControlConfiguration, m *mixedControlMeasurement) error {
	if err := owner.initialize(ctx, configuration.Identity, configuration.Participant, configuration.Episode); err != nil {
		return err
	}
	if err := driveReusableCycles(ctx, owner, c, configuration, m); err != nil {
		return err
	}
	before, err := owner.capture(ctx, configuration.Identity)
	if err != nil {
		return err
	}
	m.events = controlHistory(before.doc, configuration.Participant)
	admits := owner.counts.snapshot()["participant_runtime.admit_action"]
	behavior := participantBehaviorCount(before.doc, configuration.Participant)
	if err = applyReusableCondition(ctx, c, configuration, m); err != nil {
		return err
	}
	if m.unrealized {
		return nil
	}
	input := configuration.Action
	input.Key = nonce()
	receipt, err := owner.action(ctx, configuration.Actor, input)
	if err != nil {
		return err
	}
	_, state, err := operationState(ctx, owner.plane, configuration.Actor, receipt)
	if err != nil {
		return err
	}
	status, err := owner.plane.Operation(ctx, configuration.Actor, valueOfOperation(receipt))
	if err != nil {
		return err
	}
	after, err := owner.capture(ctx, configuration.Identity)
	if err != nil {
		return err
	}
	m.dispatches = owner.counts.snapshot()["participant_runtime.admit_action"] - admits
	m.check(m.dispatches == 1, "action-not-dispatched-once")
	m.check(len(controlHistory(after.doc, configuration.Participant)) == len(m.events), "action-changed-control-history")
	delta := participantBehaviorCount(after.doc, configuration.Participant) - behavior
	judgeReusableAction(c, m, state, delta, document(status))
	return nil
}
func retryReusableControl(ctx context.Context, owner *probeOwner, configuration MixedControlConfiguration, last admission.Fragment, key string, cycles int64, m *mixedControlMeasurement) error {
	before, err := owner.capture(ctx, configuration.Identity)
	if err != nil {
		return err
	}
	if _, _, err = retainedControl(ctx, owner, configuration, last, key); err != nil {
		return err
	}
	after, err := owner.capture(ctx, configuration.Identity)
	if err != nil {
		return err
	}
	m.check(equalValue(controlHistory(before.doc, configuration.Participant), controlHistory(after.doc, configuration.Participant)), "exact-control-retry-appended-fact")
	staleKey := nonce()
	zero := int64(0)
	intent, err := configuration.Intent(configuration.TakeTransition, 0, &zero, cycles+1, staleKey)
	if err != nil {
		return err
	}
	state, occurrence, err := retainedControl(ctx, owner, configuration, intent, staleKey)
	if err != nil {
		return err
	}
	m.check(state != stateSucceeded, "stale-control-admitted")
	m.check(occurrence["disposition"] == "rejected" && stringNumber(mapValue(occurrence, "attempted")["expected_state_revision"]) == 0 && stringNumber(mapValue(occurrence, originObserved)["state_revision"]) == cycles, "stale-control-coordinate")
	return nil
}
func (r *Runner) mixedControlResult(c mixedCaseDef, configuration MixedControlConfiguration, m mixedControlMeasurement, result portable.Case) (portable.Case, error) {
	result.Passed = len(m.failures) == 0 && !m.unrealized
	result.Outcome = portable.OutcomePassed
	if len(m.failures) > 0 {
		appendFailure(&result, "conformance.mixed-case-failed", c.id)
	} else if m.unrealized {
		result = mixedUnsupported(result, "conformance.mixed-condition-unrealized")
	}
	manifestDigest, err := r.checker.ManifestDigest(configuration.Target.Manifest)
	if err != nil {
		return result, err
	}
	identity := mapValue(manifestDocument(configuration.Target), "identity")
	component := portable.MixedComponentCoordinate{ComponentID: targetName(configuration.Target), TargetName: targetName(configuration.Target), BackendName: stringValue(identity, "name"), BackendVersion: stringValue(identity, keyVersion), ManifestDigest: manifestDigest}
	binding := &portable.MixedBackendCaseBinding{Subject: c.subject, Condition: c.condition, ObligationRef: optionalString(configuration.TakeTransition + "/" + configuration.ReturnTransition), ExpectedState: optionalString(c.expectedState), Components: []portable.MixedComponentCoordinate{component}}
	for index, event := range m.events {
		digest, hashErr := commitment(event)
		if hashErr != nil {
			return result, hashErr
		}
		binding.Evidence = append(binding.Evidence, portable.MixedEvidenceRecord{Position: index, Kind: "control-occurrence", ProducerRef: "runtime:participant-control", Digest: digest, Status: optionalString(stringValue(mapValue(event, "occurrence"), "disposition"))})
	}
	for _, behavior := range mapValue(configuration.Model.Document(), "behavior_specifications") {
		spec, ok := behavior.(map[string]any)
		if !ok {
			continue
		}
		policy := mapValue(spec, "mixed_control_policy")
		if policy != nil {
			binding.ControlPolicies = append(binding.ControlPolicies, stringValue(policy, "address")+"@"+stringValue(policy, "policy_revision"))
		}
	}
	slices.Sort(binding.ControlPolicies)
	binding.ControlPolicies = slices.Compact(binding.ControlPolicies)
	result.MixedBinding = binding
	result.Configuration, err = commitment(map[string]any{keyRuntime: runtimeImplementation, keyVersion: r.version, "manifest_digest": manifestDigest, "participant_runtime": fmt.Sprintf("%T", configuration.Target.Components.Participant), "behavior_specifications": configuration.Model.Document()["behavior_specifications"], "transitions": []string{configuration.TakeTransition, configuration.ReturnTransition}})
	if err != nil {
		return result, err
	}
	result.TargetBinding = "backend-target:" + targetName(configuration.Target)
	result.RealizationOwner = "installed-service"
	result.EvidenceOrigin = originExecuted
	result.Expected = []string{"participant-runtime.admit_action=1"}
	result.Accounted = []string{fmt.Sprintf("participant-runtime.admit_action=%d", m.dispatches)}
	result.CleanupVerified = new(m.cleanup)
	result.Limitations = append([]string{"Reusable control ran on one target; the joint mixed-runtime path is a separate unsupported case."}, result.Limitations...)
	return result, nil
}

func driveReusableCycles(ctx context.Context, owner *probeOwner, c mixedCaseDef, configuration MixedControlConfiguration, m *mixedControlMeasurement) error {
	cycles := 2
	if c.id == mixedControlRepeatedCycles {
		cycles = 4
	}
	var last admission.Fragment
	lastKey := ""
	for revision := range int64(cycles) {
		transition := configuration.TakeTransition
		if revision%2 == 1 {
			transition = configuration.ReturnTransition
		}
		key := nonce()
		intent, err := configuration.Intent(transition, revision, new(revision), revision+1, key)
		if err != nil {
			return err
		}
		state, occurrence, err := retainedControl(ctx, owner, configuration, intent, key)
		if err != nil {
			return err
		}
		m.check(state == stateSucceeded, "control-cycle-state")
		m.check(occurrence["disposition"] == "accepted" && stringNumber(occurrence["resulting_state_revision"]) == revision+1, "control-revision-not-one")
		last, lastKey = intent, key
	}
	if c.id == mixedControlRepeatedCycles {
		if err := retryReusableControl(ctx, owner, configuration, last, lastKey, int64(cycles), m); err != nil {
			return err
		}
	}
	return nil
}

func applyReusableCondition(ctx context.Context, c mixedCaseDef, configuration MixedControlConfiguration, m *mixedControlMeasurement) error {
	if c.condition != conditionNominal {
		if configuration.ApplyCondition == nil {
			m.unrealized = true
			return nil
		}
		realized, conditionErr := configuration.ApplyCondition(ctx, c.condition)
		if conditionErr != nil {
			return conditionErr
		}
		if !realized {
			m.unrealized = true
			return nil
		}
	}
	return nil
}

func judgeReusableAction(c mixedCaseDef, m *mixedControlMeasurement, state string, delta int, status map[string]any) {
	if c.condition == "dispatch-refused" {
		m.check(state == stateFailed, "dispatch-refusal-state")
		backendCause := false
		for _, d := range objectRows(listValue(status, "diagnostics")) {
			if code := stringValue(d, "code"); code != "" && !strings.HasPrefix(code, "runtime.control-plane.") {
				backendCause = true
			}
		}
		m.check(backendCause, "backend-refusal-cause-missing")
		m.check(delta == 0, "refused-action-published-behavior")
	} else {
		m.check(state == stateSucceeded, "action-after-control-failed")
		m.check(delta >= 1, "action-behavior-missing")
	}
}
