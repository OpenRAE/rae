package conformance

import (
	"context"
	"maps"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type mixedBridgeCounter struct {
	inner  backend.MixedBridge
	counts *callCounts
	label  string
}

func (c *mixedBridgeCounter) OperationCapabilities(ctx context.Context) (binding.BackendOperationCapabilitiesV1, error) {
	c.counts.add(c.label + ".operation_capabilities")
	return c.inner.OperationCapabilities(ctx)
}
func (c *mixedBridgeCounter) CheckOperation(ctx context.Context, r binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	c.counts.add(c.label + ".check_operation")
	return c.inner.CheckOperation(ctx, r)
}
func (c *mixedBridgeCounter) StartOperation(ctx context.Context, r binding.BackendOperationRequestV1) (binding.BackendOperationResponseV1, error) {
	c.counts.add(c.label + ".start_operation")
	return c.inner.StartOperation(ctx, r)
}
func (c *mixedBridgeCounter) ObserveOperation(ctx context.Context, r binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	c.counts.add(c.label + ".observe_operation")
	return c.inner.ObserveOperation(ctx, r)
}
func (c *mixedBridgeCounter) CancelOperation(ctx context.Context, r binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	c.counts.add(c.label + ".cancel_operation")
	return c.inner.CancelOperation(ctx, r)
}
func (c *mixedBridgeCounter) ReconcileOperation(ctx context.Context, r binding.BackendOperationControlV1) (binding.BackendOperationResponseV1, error) {
	c.counts.add(c.label + ".reconcile_operation")
	return c.inner.ReconcileOperation(ctx, r)
}
func (c *mixedBridgeCounter) ExecutionBinding(ctx context.Context) (binding.MixedBackendExecutionBindingV1, error) {
	c.counts.add(c.label + ".execution_binding")
	return c.inner.ExecutionBinding(ctx)
}
func (c *mixedBridgeCounter) StageReports(ctx context.Context, r binding.BackendOperationControlV1) ([]binding.MixedBackendStageReportV1, error) {
	c.counts.add(c.label + ".stage_reports")
	return c.inner.StageReports(ctx, r)
}

type mixedCoordinatorCounter struct {
	inner  backend.MixedTimeCoordinator
	counts *callCounts
	after  func()
}

func (c *mixedCoordinatorCounter) Grant(ctx context.Context, r binding.BackendOperationRequestV1, state binding.TimeRuntimeStateV1) (binding.MixedBackendStageReportV1, error) {
	c.counts.add(callCoordinatorGrant)
	report, err := c.inner.Grant(ctx, r, state)
	if err == nil && c.after != nil {
		c.after()
	}
	return report, err
}

type mixedReaderCounter struct {
	inner  backend.MixedStageReader
	counts *callCounts
	label  string
}

func (c *mixedReaderCounter) ReadStage(ctx context.Context, r binding.BackendOperationControlV1) (binding.MixedBackendStageReportV1, error) {
	c.counts.add(c.label + ".read_stage")
	return c.inner.ReadStage(ctx, r)
}
func mixedRolePins(declaration binding.MixedBackendExecutionBindingV1) [][2]string {
	subject := mapValue(document(declaration), "subject")
	time := mapValue(subject, "time")
	pins := [][2]string{{"coordinator", stringValue(mapValue(time, "coordinator"), "service_ref")}}
	for _, role := range []string{"bridge", keyDeliveryReader, keyObservationReader, "transfer", keyOwnerReader} {
		if pin := mapValue(subject, role); pin != nil {
			label := role
			switch role {
			case keyDeliveryReader:
				label = "delivery-reader"
			case keyObservationReader:
				label = "observation-reader"
			case keyOwnerReader:
				label = "owner-reader"
			}
			pins = append(pins, [2]string{label, stringValue(pin, "service_ref")})
		}
	}
	return pins
}
func (r *Runner) instrumentMixed(configuration MixedConfiguration, counts, componentCounts *callCounts, after func()) (control.MixedRuntimeInstallation, error) {
	input := configuration.Installation
	if _, err := control.NewMixedRuntimeBinding(input); err != nil {
		return input, err
	}
	input.Components = maps.Clone(input.Components)
	input.Backends = maps.Clone(input.Backends)
	if len(configuration.Components) != len(input.Components) {
		return input, invalid()
	}
	for id, prior := range input.Components {
		rebuilt, err := r.instrumentMixedComponent(configuration, id, prior, componentCounts)
		if err != nil {
			return input, err
		}
		input.Components[id] = rebuilt
	}
	for id, installation := range input.Backends {
		wrapped, err := instrumentMixedServices(installation, counts, after)
		if err != nil {
			return input, err
		}
		installation = wrapped
		input.Backends[id] = installation
	}
	return input, nil
}
func instrumentComponents(components control.Components, counts *callCounts) control.Components {
	components.Provisioner = instrumentProvisioner(components.Provisioner, counts)
	components.Orchestrator = instrumentOrchestrator(components.Orchestrator, counts)
	components.Evaluator = instrumentEvaluator(components.Evaluator, counts)
	components.Participant = instrumentParticipant(components.Participant, counts)
	components.Operations = instrumentOperations(components.Operations, counts)
	return components
}

//nolint:ireturn // Rebuilding preserves the owner-admitted target interface.
func (r *Runner) instrumentMixedComponent(configuration MixedConfiguration, id string, prior control.Target, componentCounts *callCounts) (control.Target, error) {
	raw, present := configuration.Components[id]
	if !present || prior == nil {
		return nil, invalid()
	}
	expected, err := r.checker.ManifestDigest(prior.Manifest())
	if err != nil {
		return nil, err
	}
	actual, err := r.checker.ManifestDigest(raw.Manifest)
	if err != nil || expected != actual {
		return nil, invalid()
	}
	raw.Components = instrumentComponents(raw.Components, componentCounts)
	rebuilt, err := admitProbeTarget(raw, raw.Components)
	if err != nil {
		return nil, err
	}
	return rebuilt, nil
}

func instrumentMixedServices(installation control.MixedBackendInstallation, counts *callCounts, after func()) (control.MixedBackendInstallation, error) {
	labels := map[string]string{}
	for _, pin := range mixedRolePins(installation.Binding) {
		labels[pin[1]] = pin[0]
	}
	installation.Services = maps.Clone(installation.Services)
	for ref, service := range installation.Services {
		label := labels[ref]
		if label == "" {
			return installation, invalid()
		}
		if service.Bridge != nil {
			service.Bridge = &mixedBridgeCounter{service.Bridge, counts, label}
		}
		if service.Coordinator != nil {
			service.Coordinator = &mixedCoordinatorCounter{service.Coordinator, counts, after}
		}
		if service.Reader != nil {
			service.Reader = &mixedReaderCounter{service.Reader, counts, label}
		}
		installation.Services[ref] = service
	}
	return installation, nil
}
