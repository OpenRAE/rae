package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type caseTask struct {
	name, contract string
	run            func(context.Context) (portable.Case, error)
}

//nolint:ireturn // The type parameter preserves the concrete callback result.
func isolated[T any](ctx context.Context, call func() (T, error)) (value T, err error) {
	if err = canceled(ctx); err != nil {
		return value, err
	}
	defer func() {
		if recover() != nil {
			slog.ErrorContext(ctx, "conformance callback failed")
			err = fault.New(fault.Operational, "conformance-callback-failed", nil)
		}
	}()
	value, err = call()
	if ctx.Err() != nil {
		return value, canceled(ctx)
	}
	if err == nil {
		return value, nil
	}
	if _, known := fault.CategoryOf(err); !known {
		slog.ErrorContext(ctx, "conformance callback failed")
		err = fault.New(fault.Operational, "conformance-callback-failed", nil)
	}
	return value, err
}
func runOrdered(ctx context.Context, tasks []caseTask) ([]portable.Case, error) {
	results := make([]portable.Case, 0, len(tasks))
	for _, task := range tasks {
		if err := canceled(ctx); err != nil {
			return nil, err
		}
		result, err := isolated(ctx, func() (portable.Case, error) { return task.run(ctx) })
		if err != nil {
			if canceled(ctx) != nil {
				return nil, canceled(ctx)
			}
			if _, known := fault.CategoryOf(err); !known {
				slog.ErrorContext(ctx, "conformance probe failed")
			}
			result = makeCase(task.name, task.contract, []diagnostic.Diagnostic{failed("conformance.probe-failed", task.name)})
		}
		results = append(results, result)
	}
	return results, nil
}

type probeOwner struct {
	plane  control.ControlPlane
	store  provider.AtomicStore
	counts *callCounts
}
type probeLedger struct {
	snapshot binding.RuntimeSnapshotV1
	doc      map[string]any
	audit    []provider.AuditEvent
	records  map[string]provider.OperationRecord
}

func openProbe(ctx context.Context, target Target, options control.Options, counts *callCounts) (*probeOwner, error) {
	if err := canceled(ctx); err != nil {
		return nil, err
	}
	if options.InitialSnapshot != nil {
		return nil, invalid()
	}
	if _, err := admitProbeTarget(target, target.Components); err != nil {
		return nil, err
	}
	if counts == nil {
		counts = newCounts()
	}
	components := target.Components
	components.Provisioner = instrumentProvisioner(components.Provisioner, counts)
	components.Orchestrator = instrumentOrchestrator(components.Orchestrator, counts)
	components.Evaluator = instrumentEvaluator(components.Evaluator, counts)
	components.Participant = instrumentParticipant(components.Participant, counts)
	components.Operations = instrumentOperations(components.Operations, counts)
	admitted, err := admitProbeTarget(target, components)
	if err != nil {
		return nil, err
	}
	if options.Store == nil {
		options.Store = store.NewMemory()
	}
	plane, err := control.New(admitted, options) //nolint:contextcheck // The approved constructor has no context parameter.
	if err != nil {
		return nil, err
	}
	return &probeOwner{plane: plane, store: options.Store, counts: counts}, nil
}
func (p *probeOwner) capture(ctx context.Context, identity control.Identity) (probeLedger, error) {
	snapshot, err := p.plane.Snapshot(ctx, identity)
	if err != nil {
		return probeLedger{}, err
	}
	audit, err := p.plane.Audit(ctx, identity)
	if err != nil {
		return probeLedger{}, err
	}
	records, err := p.store.LoadRecords(ctx)
	if err != nil {
		return probeLedger{}, err
	}
	return probeLedger{snapshot: snapshot.Snapshot, doc: snapshotDocument(snapshot.Snapshot), audit: audit, records: records}, nil
}
func (p *probeOwner) initialize(ctx context.Context, identity control.Identity, participant, episode string) error {
	var id *string
	if episode != "" {
		id = &episode
	}
	cmd, err := control.ParticipantCommand(control.ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant, EpisodeID: id}})
	if err != nil {
		return err
	}
	receipt, err := p.plane.Submit(ctx, identity, control.Request{Command: cmd})
	if err != nil {
		return err
	}
	_, state, err := operationState(ctx, p.plane, identity, receipt)
	if err != nil {
		return err
	}
	if state != stateSucceeded {
		return invalid()
	}
	return nil
}
func (p *probeOwner) action(ctx context.Context, identity control.Identity, input ActionInput) (binding.OperationReceiptV1, error) {
	var command control.Command
	var err error
	if input.Evidence != nil {
		command, err = control.GovernedParticipantActionCommand(input.Request, *input.Evidence)
	} else {
		command, err = control.ParticipantCommand(control.ParticipantCommandInput{Action: input.Request})
	}
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	return p.plane.Submit(ctx, identity, control.Request{Command: command, IdempotencyKey: input.Key})
}
func operationState(ctx context.Context, plane control.ControlPlane, identity control.Identity, receipt binding.OperationReceiptV1) (string, string, error) {
	id, _ := receipt.OperationId.Value()
	status, err := plane.Operation(ctx, identity, id)
	if err != nil {
		return id, "", err
	}
	state, _ := status.State.Value()
	return id, string(state), nil
}
func commitment(value any) (string, error) {
	raw, err := admittedBytes(value)
	if err != nil {
		return "", err
	}
	canonical, err := canonjson.JCS(raw)
	if err != nil {
		return "", err
	}
	return digest.SHA256(canonical), nil
}
func equalValue(a, b any) bool {
	left, err := commitment(a)
	if err != nil {
		return false
	}
	right, err := commitment(b)
	return err == nil && left == right
}
func crossingRecords(doc map[string]any) []map[string]any {
	records := mapValue(doc, "participant_crossing_history")
	keys := make([]string, 0, len(records))
	for k := range records {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := []map[string]any{}
	for _, k := range keys {
		rows, _ := records[k].([]any)
		for _, row := range rows {
			if record, ok := row.(map[string]any); ok {
				out = append(out, record)
			}
		}
	}
	return out
}
func rawRecords(records map[string]provider.OperationRecord) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for key, r := range records {
		out[key] = r.JSON()
	}
	return out
}

// finishProbe must be deferred directly after construction. Recovery stays
// inside the runtime lifetime, so a failed callback cannot skip its shutdown.
func finishProbe(ctx context.Context, plane control.ControlPlane, primary *error, cleanup *bool) {
	if recover() != nil {
		slog.ErrorContext(ctx, "conformance callback failed")
		*primary = fault.New(fault.Operational, "conformance-callback-failed", nil)
	}
	if *primary != nil {
		_, safeErr := isolated(context.WithoutCancel(ctx), func() (bool, error) { return false, *primary })
		*primary = safeErr
	}
	closeErr := closeProbe(ctx, plane)
	if cleanup != nil {
		*cleanup = *cleanup && closeErr == nil
	}
	*primary = errors.Join(*primary, closeErr)
}
func closeProbe(ctx context.Context, plane control.ControlPlane) error {
	_, err := isolated(context.WithoutCancel(ctx), func() (bool, error) { return true, plane.Close() })
	return err
}
func recordProbeClosure(result *portable.Case, closed bool) {
	result.CleanupVerified = new(closed)
	if !closed && !slices.Contains(result.ResidualState, cleanupUnverified) {
		result.ResidualState = append(result.ResidualState, cleanupUnverified)
	}
}
