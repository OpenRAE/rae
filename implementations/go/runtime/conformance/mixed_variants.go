package conformance

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func (r *Runner) mixedBindingVariant(ctx context.Context, harness MixedHarness, c mixedCaseDef, request MixedRequest, m *mixedMeasurement) error {
	instrumented, err := r.instrumentMixed(m.configuration, m.counts, m.componentCounts, nil)
	if err != nil {
		return err
	}
	if _, err = control.NewMixedRuntimeBinding(instrumented); err != nil {
		return err
	}
	id, installation, present := mixedProbedInstallation(m.configuration, c.subject)
	if !present {
		return invalid()
	}
	instrumented, err = mixedVariantInstallation(instrumented, id, installation, c.bindingVariant)
	if err != nil {
		return err
	}
	if len(instrumented.Backends) > 0 {
		if err = checkMixedVariantOwners(instrumented, m); err != nil {
			return err
		}
	} else if err = r.checkUnboundMixed(ctx, harness, request, instrumented, m); err != nil {
		return err
	}

	m.expect(map[string]int{callCoordinatorGrant: 0, callBridgeStart: 0}, m.calls)
	return nil
}
func (r *Runner) mixedBaseline(ctx context.Context, harness MixedHarness, request MixedRequest, m *mixedMeasurement) (healthy bool, err error) {
	request.CollectionID = nonce()
	fresh, err := harness.Composition(ctx, request)
	if err != nil {
		return false, err
	}
	if fresh == nil {
		m.unrealized = true
		return false, nil
	}
	owner, err := r.openMixed(ctx, *fresh, newCounts(), newCounts(), nil)
	if err != nil {
		return false, err
	}
	defer finishProbe(ctx, owner.plane, &err, &m.cleanup)
	read, runErr := func() (mixedOperationRead, error) {
		if err := prepareMixed(ctx, owner, *fresh, true); err != nil {
			return mixedOperationRead{}, err
		}
		input := fresh.Action
		input.Key = nonce()
		receipt, callErr := owner.action(ctx, fresh.Identity, input)
		return mixedRead(ctx, owner, fresh.Identity, receipt, callErr)
	}()

	if runErr != nil {
		return false, runErr
	}
	healthy = read.state == stateSucceeded
	m.check(healthy, "unmodified-baseline-did-not-execute")
	if healthy {
		m.limitations = append(m.limitations, "The unmodified configuration executed before the variant was refused.")
	}
	return healthy, nil
}

func mixedVariantInstallation(instrumented control.MixedRuntimeInstallation, id string, installation control.MixedBackendInstallation, variant string) (control.MixedRuntimeInstallation, error) {
	instrumented.Backends = maps.Clone(instrumented.Backends)
	delete(instrumented.Backends, id)
	if variant != "unbound" {
		doc := document(installation.Binding)
		subject := mapValue(doc, "subject")
		time := mapValue(subject, "time")
		switch variant {
		case "missing-mapping":
			time["mapping_ref"] = "time.mappings.x-conformance-absent"
		case "reversed-mapping":
			time["source_clock_address"], time["destination_clock_address"] = time["destination_clock_address"], time["source_clock_address"]
		case "undeclared-loss":
			mapValue(subject, "mapping_loss")["limitation_ref"] = "limitation:x-conformance-undeclared"
		default:
			return instrumented, invalid()
		}
		raw, encodeErr := admittedBytes(doc)
		if encodeErr != nil {
			return instrumented, encodeErr
		}
		if err := json.Unmarshal(raw, &installation.Binding); err != nil {
			return instrumented, err
		}
		instrumented.Backends[id] = installation
	}
	return instrumented, nil
}

func checkMixedVariantOwners(instrumented control.MixedRuntimeInstallation, m *mixedMeasurement) (err error) {
	validator, ownerErr := liveAdmission()
	if ownerErr != nil {
		return ownerErr
	}
	declarations := []binding.MixedBackendExecutionBindingV1{}
	for _, bound := range instrumented.Backends {
		declarations = append(declarations, bound.Binding)
	}
	ownerErr = admission.CheckMixedBackendBindings(validator, instrumented.Profile, declarations, instrumented.Context)
	m.check(ownerErr != nil && refusal(ownerErr), "binding-owner-admitted-variant")
	_, installErr := control.NewMixedRuntimeBinding(instrumented)
	m.check(installErr != nil && refusal(installErr), "runtime-admitted-binding-variant")
	return nil
}

func (r *Runner) checkUnboundMixed(ctx context.Context, harness MixedHarness, request MixedRequest, instrumented control.MixedRuntimeInstallation, m *mixedMeasurement) (err error) {
	healthy, baselineErr := r.mixedBaseline(ctx, harness, request, m)
	if baselineErr != nil {
		return baselineErr
	}
	if !healthy {
		return nil
	}
	configuration := m.configuration
	configuration.Installation = instrumented
	owner, openErr := r.openMixed(ctx, configuration, m.counts, m.componentCounts, nil)
	if openErr != nil {
		return openErr
	}
	defer finishProbe(ctx, owner.plane, &err, &m.cleanup)
	return checkUnboundMixedExecution(ctx, owner, configuration, m)
}

func checkUnboundMixedExecution(ctx context.Context, owner *probeOwner, configuration MixedConfiguration, m *mixedMeasurement) error {
	if err := prepareMixed(ctx, owner, configuration, true); err != nil {
		return err
	}
	before, err := owner.capture(ctx, configuration.Identity)
	if err != nil {
		return err
	}
	m.counts.clear()
	m.componentCounts.clear()
	action := configuration.Action
	action.Key = nonce()
	receipt, callErr := owner.action(ctx, configuration.Identity, action)
	m.read, err = mixedRead(ctx, owner, configuration.Identity, receipt, callErr)
	if err != nil {
		return err
	}
	m.check(m.read.refusal == fault.Conflict, "unbound-refusal-not-conflict")
	after, err := owner.capture(ctx, configuration.Identity)
	if err != nil {
		return err
	}
	run := mixedRunID(configuration.Installation)
	prior := mixedHistory(before.doc, run)
	history := mixedHistory(after.doc, run)
	if len(history) < len(prior) {
		return invalid()
	}
	for _, kind := range mixedKinds(history[len(prior):], m.read.id) {
		m.check(!slices.Contains([]string{"attempt", stageExecution, stageDelivery, "observation"}, kind), "unbound-edge-attempted")
	}
	m.check(m.componentCounts.snapshot()["participant_runtime.admit_action"] == 0, "unbound-component-bypass")
	m.calls = m.counts.snapshot()
	return nil
}
