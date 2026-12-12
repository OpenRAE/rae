package control

import (
	"context"
	"errors"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

// toolLifecycleRig runs one delivery invocation. The check runs inside the
// invocation with its tool port and returns the first failure.
func toolLifecycleRig(t *testing.T, check func(ctx context.Context, rig *deliveryToolRig, port backend.DeliveryToolActionPort) error) {
	t.Helper()
	var rig *deliveryToolRig
	var failure error
	rig = newDeliveryToolRig(t, func(ctx context.Context, port backend.DeliveryToolActionPort) (binding.ParticipantDeliveryInvocationOutcomeV1, error) {
		failure = check(ctx, rig, port)
		return deliveryOutcome("succeeded"), nil
	})
	if _, err := rig.owner.InvokeParticipantDelivery(t.Context(), rig.actor, rig.request); err != nil {
		t.Fatal(err)
	}
	if failure != nil {
		t.Fatal(failure)
	}
}

// admitToolAction admits the reference tool request and returns its action.
func admitToolAction(ctx context.Context, rig *deliveryToolRig, port backend.DeliveryToolActionPort) (string, error) {
	admitted, err := port.AdmitWithEvidence(ctx, deliveryToolRequest(port), rig.evidence)
	if err != nil || !admitted.Admitted {
		return "", errors.New("the tool was not admitted")
	}
	return *admitted.ActionInstanceID, nil
}

// dispatchToolAction dispatches an admitted action.
func dispatchToolAction(ctx context.Context, port backend.DeliveryToolActionPort, action string) (runtimecontract.ToolActionReceipt, error) {
	grant, err := port.Dispatch(ctx, action)
	if err != nil || !grant.Accepted {
		return grant, errors.New("the tool was not dispatched")
	}
	return grant, nil
}

func TestDeliveryToolCancelWithholdsOnlyAnAdmittedAction(t *testing.T) {
	toolLifecycleRig(t, func(ctx context.Context, rig *deliveryToolRig, port backend.DeliveryToolActionPort) error {
		if receipt, err := port.Cancel(ctx, "unknown-action"); err != nil || refusalOf(receipt.Refusal) != refuseActionUnknown {
			return errors.New("an unknown action was cancelled")
		}
		action, err := admitToolAction(ctx, rig, port)
		if err != nil {
			return err
		}
		for range 2 {
			cancelled, cancelErr := port.Cancel(ctx, action)
			if cancelErr != nil || !cancelled.Accepted || deref(cancelled.Settlement) != toolWithheld {
				return errors.New("an admitted action was not withheld")
			}
		}
		return withheldToolRefusals(ctx, port, action)
	})
}

// withheldToolRefusals requires a withheld action to refuse each later step.
func withheldToolRefusals(ctx context.Context, port backend.DeliveryToolActionPort, action string) error {
	if dispatched, _ := port.Dispatch(ctx, action); refusalOf(dispatched.Refusal) != refuseStateConflict {
		return errors.New("a withheld action was dispatched")
	}
	if completed, _ := port.Complete(ctx, action, nil); refusalOf(completed.Refusal) != refuseOutcomeConflict {
		return errors.New("a withheld action was completed")
	}
	if unknown, _ := port.ReportUnknown(ctx, action, "timeout"); refusalOf(unknown.Refusal) != refuseStateConflict {
		return errors.New("a withheld action reported an unknown effect")
	}
	return nil
}

func TestDeliveryToolUnknownEffectNeedsADispatchedActionAndOneFailureClass(t *testing.T) {
	toolLifecycleRig(t, func(ctx context.Context, rig *deliveryToolRig, port backend.DeliveryToolActionPort) error {
		if receipt, _ := port.ReportUnknown(ctx, "unknown-action", "timeout"); refusalOf(receipt.Refusal) != refuseActionUnknown {
			return errors.New("an unknown action reported an effect")
		}
		action, err := admitToolAction(ctx, rig, port)
		if err != nil {
			return err
		}
		if receipt, _ := port.ReportUnknown(ctx, action, "not-a-class"); refusalOf(receipt.Refusal) != refuseOutcomeInvalid {
			return errors.New("an invalid failure class was accepted")
		}
		if receipt, _ := port.ReportUnknown(ctx, action, "timeout"); refusalOf(receipt.Refusal) != refuseStateConflict {
			return errors.New("an undispatched action reported an unknown effect")
		}
		if _, err = dispatchToolAction(ctx, port, action); err != nil {
			return err
		}
		if cancelled, _ := port.Cancel(ctx, action); refusalOf(cancelled.Refusal) != refuseStateConflict {
			return errors.New("a dispatched action was withheld")
		}
		return indeterminateToolRefusals(ctx, rig, port, action)
	})
}

// indeterminateToolRefusals reports an unknown effect once and requires the
// indeterminate action to keep its failure class and block new actions.
func indeterminateToolRefusals(ctx context.Context, rig *deliveryToolRig, port backend.DeliveryToolActionPort, action string) error {
	for range 2 {
		unknown, err := port.ReportUnknown(ctx, action, "timeout")
		if err != nil || !unknown.Accepted || deref(unknown.Settlement) != toolIndeterminate {
			return errors.New("a dispatched action did not become indeterminate")
		}
	}
	if other, _ := port.ReportUnknown(ctx, action, "interrupted"); refusalOf(other.Refusal) != refuseStateConflict {
		return errors.New("a second failure class was accepted")
	}
	if completed, _ := port.Complete(ctx, action, nil); refusalOf(completed.Refusal) != refuseOutcomeConflict {
		return errors.New("an indeterminate action was completed")
	}
	second := deliveryToolRequest(port)
	second.ToolCallID = "call-2"
	if decision, _ := port.AdmitWithEvidence(ctx, second, rig.evidence); decision.Admitted || deref(decision.Refusal) != refuseUnresolved {
		return errors.New("a new action was admitted beside an unresolved effect")
	}
	return nil
}

func TestDeliveryToolCompletionRefusesAnInvalidOrChangedOutcome(t *testing.T) {
	toolLifecycleRig(t, func(ctx context.Context, rig *deliveryToolRig, port backend.DeliveryToolActionPort) error {
		if receipt, _ := port.Complete(ctx, "unknown-action", nil); refusalOf(receipt.Refusal) != refuseActionUnknown {
			return errors.New("an unknown action was completed")
		}
		action, err := admitToolAction(ctx, rig, port)
		if err != nil {
			return err
		}
		if err = changedToolRequestRefusals(ctx, rig, port); err != nil {
			return err
		}
		if receipt, _ := port.Complete(ctx, action, nil); refusalOf(receipt.Refusal) != refuseStateConflict {
			return errors.New("an undispatched action was completed")
		}
		return completeDispatchedTool(ctx, t, rig, port, action)
	})
}

// completeDispatchedTool dispatches an action and requires one valid outcome
// that a later outcome cannot replace.
func completeDispatchedTool(ctx context.Context, t *testing.T, rig *deliveryToolRig, port backend.DeliveryToolActionPort, action string) error {
	t.Helper()
	grant, err := dispatchToolAction(ctx, port, action)
	if err != nil {
		return err
	}
	if receipt, _ := port.Complete(ctx, action, nil); refusalOf(receipt.Refusal) != refuseOutcomeInvalid {
		return errors.New("a missing outcome was accepted")
	}
	if receipt, _ := port.Complete(ctx, action, deliveryToolOutcome(t, rig.owner, port, grant)); !receipt.Accepted {
		return errors.New("a valid outcome was refused")
	}
	if receipt, _ := port.Complete(ctx, action, nil); refusalOf(receipt.Refusal) != refuseOutcomeConflict {
		return errors.New("a changed outcome replaced a settled outcome")
	}
	return nil
}

// changedToolRequestRefusals requires a reused tool call to keep its request
// and its evidence.
func changedToolRequestRefusals(ctx context.Context, rig *deliveryToolRig, port backend.DeliveryToolActionPort) error {
	request := deliveryToolRequest(port)
	changed := request
	changed.TargetAddresses = append(changed.TargetAddresses, "nodes.other")
	if decision, _ := port.AdmitWithEvidence(ctx, changed, rig.evidence); deref(decision.Refusal) != refuseRequestConflict {
		return errors.New("a changed request reused a tool call")
	}
	if decision, _ := port.Admit(ctx, request); deref(decision.Refusal) != refuseRequestConflict {
		return errors.New("a request without its evidence reused a tool call")
	}
	return nil
}
