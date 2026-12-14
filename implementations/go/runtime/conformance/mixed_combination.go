package conformance

import (
	"context"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func valueOfOperation(receipt binding.OperationReceiptV1) string {
	id, _ := receipt.OperationId.Value()
	return id
}
func (r *Runner) mixedCombination(ctx context.Context, harness MixedHarness, c mixedCaseDef, request MixedRequest, result portable.Case) (portable.Case, error) {
	request.Subject = mixedEdgeSubject
	composition, err := harness.Composition(ctx, request)
	if err != nil {
		return result, err
	}
	if composition == nil {
		return mixedUnsupported(result, "conformance.mixed-configuration-unavailable"), nil
	}
	target := composition.Target
	options := composition.Runtime
	installed, err := control.NewMixedRuntimeBinding(composition.Installation)
	if err != nil {
		if refusal(err) {
			return mixedUnsupported(result, "conformance.mixed-combination-unsupported"), nil
		}
		return result, err
	}
	options.MixedRuntime = installed
	options.RunScope = "run:" + mixedRunID(composition.Installation)
	if c.id == "combination-reusable-control-with-mixed-runtime" {
		request.Subject = mixedControlSubject
		request.CollectionID = nonce()
		controlConfiguration, controlErr := harness.Control(ctx, request)
		if controlErr != nil {
			return result, controlErr
		}
		if controlConfiguration == nil {
			return mixedUnsupported(result, "conformance.mixed-configuration-unavailable"), nil
		}
		target, options = mixedCombinedControlOptions(*controlConfiguration, options)
	} else if options.Distributed == nil {
		return mixedUnsupported(result, "conformance.mixed-combination-unsupported"), nil
	}
	owner, err := openProbe(ctx, target, options, nil)
	if err != nil {
		if refusal(err) {
			return mixedUnsupported(result, "conformance.mixed-combination-unsupported"), nil
		}
		return result, err
	}
	return closeMixedCombination(ctx, owner, c, result), nil
}

func closeMixedCombination(ctx context.Context, owner *probeOwner, c mixedCaseDef, result portable.Case) portable.Case {
	result = mixedUnsupported(result, "conformance.mixed-combination-unsupported")
	closeErr := closeProbe(ctx, owner.plane)
	recordProbeClosure(&result, closeErr == nil)
	if closeErr != nil {
		appendFailure(&result, "conformance.mixed-case-failed", c.id)
	}
	return result
}

func mixedCombinedControlOptions(configuration MixedControlConfiguration, options control.Options) (Target, control.Options) {
	options.MixedControl = configuration.Runtime.MixedControl
	options.Participants = configuration.Runtime.Participants
	if options.Participants.OutcomeModel == nil {
		options.Participants.OutcomeModel = configuration.Model
	}
	return configuration.Target, options
}
