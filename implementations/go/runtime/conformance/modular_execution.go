package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type modularReplay struct {
	receipt, ledger string
	epoch           int
}
type modularResolution struct {
	parent  string
	request map[string]any
}
type modularMeasurement struct {
	counts                                                          *callCounts
	evaluations                                                     []map[string]any
	outcomes                                                        map[string]string
	observations                                                    []portable.ModularOwnerObservation
	records                                                         map[string]provider.OperationRecord
	receipts                                                        []binding.OperationReceiptV1
	parentStates, parentIDs                                         []string
	refusals                                                        int
	reopened, duplicateStable, cleanupVerified, replayedAfterReopen bool
	residual, refusalCauses                                         []string
	snapshotDigest, invocationDigest                                string
	history                                                         map[string]any
	audit                                                           []provider.AuditEvent
	replay                                                          map[string]modularReplay
	exactReplays, epoch                                             int
	mu                                                              sync.Mutex
	resolutions                                                     []modularResolution
	integritySlots                                                  map[string]bool
}

func newModularMeasurement() *modularMeasurement {
	return &modularMeasurement{counts: newCounts(), outcomes: map[string]string{}, records: map[string]provider.OperationRecord{}, history: map[string]any{}, replay: map[string]modularReplay{}, integritySlots: map[string]bool{}, duplicateStable: true}
}
func (m *modularMeasurement) recordReplay(key, receipt, before, after string) {
	if key == "" {
		return
	}
	prior, exists := m.replay[key]
	m.replay[key] = modularReplay{receipt, after, m.epoch}
	if !exists {
		return
	}
	stable := prior.receipt == receipt && prior.ledger == before && before == after
	m.duplicateStable = m.duplicateStable && stable
	if stable {
		m.exactReplays++
		if prior.epoch < m.epoch {
			m.replayedAfterReopen = true
		}
	}
}
func (m *modularMeasurement) capture(ctx context.Context, owner *probeOwner, identity control.Identity) error {
	ledger, err := owner.capture(ctx, identity)
	if err != nil {
		return err
	}
	m.records = ledger.records
	m.audit = ledger.audit
	m.snapshotDigest, err = commitment(ledger.doc)
	if err != nil {
		return err
	}
	invocations := []any{}
	keys := make([]string, 0, len(m.records))
	for key := range m.records {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		record := m.records[key]
		data := provider.OperationData(record)
		if data.Invocation != nil {
			invocations = append(invocations, data.Invocation.Request)
		}
	}
	m.invocationDigest, err = commitment(invocations)
	if err != nil {
		return err
	}
	m.evaluations = nil
	history := mapValue(ledger.doc, "participant_control_evaluation_history")
	participants := make([]string, 0, len(history))
	for participant := range history {
		participants = append(participants, participant)
	}
	slices.Sort(participants)
	for _, participant := range participants {
		rows, _ := history[participant].([]any)
		for _, row := range rows {
			if evaluation, ok := row.(map[string]any); ok {
				m.evaluations = append(m.evaluations, evaluation)
			}
		}
	}
	m.history = map[string]any{"crossings": ledger.doc["participant_crossing_history"], "controls": ledger.doc["participant_control_history"], "behavior": ledger.doc["participant_behavior_history"]}
	return nil
}
func (m *modularMeasurement) ledgerDigest() (string, error) {
	return commitment(map[string]any{"records": rawRecords(m.records), "snapshot": m.snapshotDigest})
}

func (r *Runner) executeModular(ctx context.Context, target Target, probe ModularCase, root string) (measured *modularMeasurement, err error) {
	measured = newModularMeasurement()
	defer func() { measured.cleanup(ctx, probe.Cleanup) }()
	if probe.Runtime.Store != nil || probe.Runtime.Lease != nil || probe.Runtime.EnforceFinalSinkFlowControl != nil && !*probe.Runtime.EnforceFinalSinkFlowControl {
		return measured, invalid()
	}
	directory, err := os.MkdirTemp(root, "raes-control-probe-")
	if err != nil {
		return measured, err
	}
	closed := true
	defer func() {
		if closed {
			err = errors.Join(err, os.RemoveAll(directory))
		} else {
			measured.residual = append(measured.residual, "runtime-close-unverified")
		}
	}()
	options, err := modularProbeOptions(probe, measured)
	if err != nil {
		return measured, err
	}
	path := filepath.Join(directory, "ledger")
	if options.InitialSnapshot != nil {
		if closed, err = seedModular(ctx, path, target, options); err != nil {
			return measured, err
		}
		options.InitialSnapshot = nil
	}
	session := &modularSession{path: path, target: target, options: options, measured: measured, closed: true}
	defer func() { err = errors.Join(err, session.close(ctx)); closed = session.closed }()
	if err = session.open(ctx); err != nil {
		return measured, err
	}
	if _, err = isolated(ctx, func() (bool, error) { return true, session.run(ctx, probe) }); err != nil {
		return measured, err
	}
	return measured, nil
}

func openModular(ctx context.Context, path string, target Target, options control.Options, counts *callCounts) (*probeOwner, error) {
	ledger, err := store.NewSQLite(path)
	if err != nil {
		return nil, err
	}
	lease, err := ledger.Acquire(ctx, targetScopePrefix+targetName(target))
	if err != nil {
		return nil, errors.Join(err, ledger.Close())
	}
	options.Store = ledger
	options.Lease = lease
	if options.Profile == "" {
		options.Profile = "P1"
	}
	owner, err := openProbe(ctx, target, options, counts)
	if err != nil {
		return nil, errors.Join(err, ledger.Close(), lease.Close())
	}
	return owner, nil
}
func seedModular(ctx context.Context, path string, target Target, options control.Options) (closed bool, err error) {
	ledger, err := store.NewSQLite(path)
	if err != nil {
		return true, err
	}
	lease, err := ledger.Acquire(ctx, targetScopePrefix+targetName(target))
	if err != nil {
		closeErr := ledger.Close()
		return closeErr == nil, errors.Join(err, closeErr)
	}
	defer func() {
		var closeErr error
		closed, closeErr = closeModularSeed(ledger, lease)
		err = errors.Join(err, closeErr)
	}()
	runtimeOptions := options
	runtimeOptions.Store = ledger
	if err = ledger.AdmitRuntime(ctx, targetScopePrefix+targetName(target), probeRunScope(options)); err != nil {
		return false, err
	}
	return false, seedProbeSnapshot(ctx, runtimeOptions, *options.InitialSnapshot)
}
func closeModularSeed(ledger provider.AtomicStore, lease provider.OwnerLease) (bool, error) {
	err := errors.Join(ledger.Close(), lease.Close())
	return err == nil, err
}
func probeRunScope(options control.Options) string {
	if options.RunScope != "" {
		return options.RunScope
	}
	return "run:default"
}

func modularStepCount(step ModularStep) int {
	count := 0
	for _, present := range []bool{step.Action != nil, step.Selection != nil, step.Control != nil, step.Dispatch != "", step.Projection != nil, step.Inject != nil, step.Provisioning != nil, step.Resolve != nil, step.Reopen, step.Prepare != nil} {
		if present {
			count++
		}
	}
	return count
}
func driveModular(ctx context.Context, owner *probeOwner, probe ModularCase, step ModularStep, m *modularMeasurement) error {
	if modularStepCount(step) != 1 {
		return invalid()
	}
	if err := m.capture(ctx, owner, probe.Identity); err != nil {
		return err
	}
	before, err := m.ledgerDigest()
	if err != nil {
		return err
	}
	calls := m.counts.snapshot()
	output, receipt, parent, err := modularStep(ctx, owner, probe.Identity, step)
	if err != nil {
		category, known := fault.CategoryOf(err)
		if step.ExpectRefusal && (refusal(err) || known && category == fault.NotFound) {
			m.refusals++
			m.receipts = append(m.receipts, binding.OperationReceiptV1{})
			return nil
		}
		return err
	}
	if step.ExpectRefusal {
		return fault.New(fault.EvidenceIntegrity, "conformance-refusal-not-observed", nil)
	}
	if err = m.recordParent(ctx, owner, probe.Identity, receipt, parent); err != nil {
		return err
	}
	if err = m.capture(ctx, owner, probe.Identity); err != nil {
		return err
	}
	after, err := m.ledgerDigest()
	if err != nil {
		return err
	}
	key, err := modularReplayKey(probe.Identity, step)
	if err != nil {
		return err
	}
	return m.recordStepOutput(step, output, key, before, after, calls)
}

func modularStep(ctx context.Context, owner *probeOwner, identity control.Identity, step ModularStep) (output any, receipt *binding.OperationReceiptV1, parent bool, err error) {
	var value binding.OperationReceiptV1
	switch {
	case step.Action != nil:
		value, err = owner.action(ctx, identity, *step.Action)
		parent = true
	case step.Selection != nil:
		service, serviceErr := control.ParticipantServiceFor(owner.plane, step.DecisionResolver)
		if serviceErr != nil {
			return nil, nil, false, serviceErr
		}
		value, err = service.AdmitSelection(ctx, identity, *step.Selection)
		parent = true
	case step.Control != nil:
		c := step.Control
		value, err = owner.plane.RecordParticipantControl(ctx, identity, c.Participant, c.Intent, c.Evidence, c.Key)
		parent = true
	case step.Dispatch != "":
		effects, effectErr := owner.plane.DispatchParticipantControlEffects(ctx, identity, step.Dispatch)
		return effects, nil, false, effectErr
	case step.Projection != nil:
		service, serviceErr := control.ParticipantServiceFor(owner.plane, nil)
		if serviceErr != nil {
			return nil, nil, false, serviceErr
		}
		view, _, viewErr := service.ReadStatus(ctx, identity, step.Projection.Participant, step.Projection.Scope)
		return view, nil, false, viewErr
	case step.Inject != nil:
		value, err = owner.plane.SubmitInject(ctx, identity, *step.Inject)
	case step.Provisioning != nil:
		registered, registerErr := owner.plane.RegisterPlannerProducedPlan(ctx, *step.Provisioning)
		if registerErr != nil {
			return nil, nil, false, registerErr
		}
		command, commandErr := control.PlanCommand(registered, control.Provisioning, false)
		if commandErr != nil {
			return nil, nil, false, commandErr
		}
		value, err = owner.plane.Submit(ctx, identity, control.Request{Command: command})
	case step.Resolve != nil:
		value, err = owner.plane.ResolveIndeterminateOperation(ctx, identity, *step.Resolve)
	default:
		return nil, nil, false, invalid()
	}
	return value, &value, parent, err
}
func modularReplayKey(identity control.Identity, step ModularStep) (string, error) {
	if identity == nil {
		return "", invalid()
	}
	var input any
	switch {
	case step.Action != nil && step.Action.Key != "":
		raw, err := runtimecontract.MarshalParticipantAction(step.Action.Request)
		if err != nil {
			return "", err
		}
		input = map[string]any{"operation": keyAction, "key": step.Action.Key, "request": json.RawMessage(raw), "evidence": crossingEvidenceDocument(step.Action.Evidence)}
	case step.Dispatch != "":
		input = map[string]any{"operation": "dispatch", "participant": step.Dispatch}
	default:
		return "", nil
	}
	return commitment(map[string]any{"actor": identity.ActorRef(), "scope": identity.ScopeRef(), "target": identity.TargetRef(), "input": input})
}
func crossingEvidenceDocument(evidence *control.CrossingEvidence) any {
	if evidence == nil {
		return nil
	}
	return map[string]any{"audience_scope_ref": evidence.AudienceScopeRef, "required_evidence_refs": nonNilStrings(evidence.RequiredEvidenceRefs), "provenance_refs": nonNilStrings(evidence.ProvenanceRefs), keyEvidenceRefs: nonNilStrings(evidence.EvidenceRefs), "object_marking_refs": nonNilStrings(evidence.ObjectMarkingRefs), "authorization_scope": evidence.AuthorizationScope, "loss_and_limitations": nonNilStrings(evidence.LossAndLimitations)}
}
func modularReplayOutput(step ModularStep, output any) (string, error) {
	if step.Dispatch == "" {
		return commitment(output)
	}
	effects, ok := output.([]control.EffectRealization)
	if !ok {
		return "", invalid()
	}
	rows := make([]any, 0, len(effects))
	for _, effect := range effects {
		if effect.Binding == nil {
			return "", invalid()
		}
		rows = append(rows, map[string]any{"effect_id": effect.EffectID, "disposition": effect.Disposition, "receipt_ref": effect.ReceiptRef, "binding": effect.Binding.Document()})
	}
	return commitment(rows)
}

func (m *modularMeasurement) recordParent(ctx context.Context, owner *probeOwner, identity control.Identity, receipt *binding.OperationReceiptV1, parent bool) error {
	if receipt != nil {
		m.receipts = append(m.receipts, *receipt)
	}
	if parent && receipt != nil {
		id, state, stateErr := operationState(ctx, owner.plane, identity, *receipt)
		if stateErr != nil {
			return stateErr
		}
		m.parentStates = append(m.parentStates, state)
		if !slices.Contains(m.parentIDs, id) {
			m.parentIDs = append(m.parentIDs, id)
		}
	}
	return nil
}
func (m *modularMeasurement) recordStepOutput(step ModularStep, output any, key, before, after string, calls map[string]int) error {
	if key != "" {
		hash, hashErr := modularReplayOutput(step, output)
		if hashErr != nil {
			return hashErr
		}
		prior := m.exactReplays
		m.recordReplay(key, hash, before, after)
		if m.exactReplays > prior && !equalValue(calls, m.counts.snapshot()) {
			m.duplicateStable = false
		}
	}
	if effects, ok := output.([]control.EffectRealization); ok {
		for _, effect := range effects {
			if prior, present := m.outcomes[effect.EffectID]; present && prior != effect.Disposition {
				m.duplicateStable = false
			}
			m.outcomes[effect.EffectID] = effect.Disposition
		}
	}
	return nil
}

func modularProbeOptions(probe ModularCase, measured *modularMeasurement) (control.Options, error) {
	var err error
	options := probe.Runtime
	if probe.Installation != nil {
		options.ParticipantControl, err = observedControlInstallation(*probe.Installation, measured)
		if err != nil {
			return options, err
		}
	} else if options.ParticipantControl != nil {
		return options, invalid()
	}
	return options, nil
}
