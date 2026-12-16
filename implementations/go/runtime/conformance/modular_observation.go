package conformance

import (
	"context"
	"maps"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type controlResolverObserver struct {
	inner    control.ControlResolver
	measured *modularMeasurement
}

func (o *controlResolverObserver) Resolve(ctx context.Context, request map[string]any) (*control.ControlResolution, error) {
	result, err := o.inner.Resolve(ctx, request)
	if err != nil {
		return result, err
	}
	cut, ok := request["crossing"].(control.CrossingCut)
	parent := ""
	if ok && cut.Record != nil {
		parent, _ = cut.Record.Receipt().OperationId.Value()
	}
	var supplied map[string]any
	if result != nil && result.Request != nil {
		supplied, _ = result.Request.Document().(map[string]any)
	}
	o.measured.mu.Lock()
	o.measured.resolutions = append(o.measured.resolutions, modularResolution{parent, supplied})
	o.measured.mu.Unlock()
	return result, nil
}

//nolint:ireturn // Preserve the installed runtime resolver protocol.
func (o *controlResolverObserver) ValidationContext(ctx context.Context, request admission.Fragment) (admission.ControlResolutionContext, error) {
	return o.inner.ValidationContext(ctx, request)
}
func (o *controlResolverObserver) EffectOperation(ctx context.Context, effect admission.Fragment, witness admission.ControlResolutionContext) (*control.EffectOperation, error) {
	return o.inner.EffectOperation(ctx, effect, witness)
}

type controlResolverV2Observer struct {
	*controlResolverObserver

	innerV2 control.ControlResolverV2
}

//nolint:ireturn // Preserve the installed runtime resolver protocol.
func (o *controlResolverV2Observer) Projection(ctx context.Context, request admission.Fragment, slot string, predecessors []admission.Fragment) (admission.Fragment, error) {
	return o.innerV2.Projection(ctx, request, slot, predecessors)
}

type stageObserver struct {
	inner    backend.ParticipantControlProviderV2
	measured *modularMeasurement
}

func (o *stageObserver) ResolveStage(ctx context.Context, input admission.Fragment) ([]admission.Fragment, error) {
	results, err := isolated(ctx, func() ([]admission.Fragment, error) { return o.inner.ResolveStage(ctx, input) })
	malformed := err != nil
	for _, result := range results {
		if admission.CheckFragment(result, admission.ParticipantControlStageResult) != nil {
			malformed = true
		}
	}
	if malformed {
		doc, _ := input.Document().(map[string]any)
		contextDigest := stringValue(doc, "context_digest")
		o.measured.mu.Lock()
		for _, slot := range stringsOf(listValue(doc, "requested_slot_ids")) {
			o.measured.integritySlots[contextDigest+":"+slot] = true
		}
		o.measured.mu.Unlock()
	}
	return results, err
}

//nolint:ireturn // Preserve the installed runtime resolver protocol.
func observedControlInstallation(input control.ControlInstallation, m *modularMeasurement) (control.ParticipantControlBinding, error) {
	if input.Resolver != nil {
		input.Resolver = &controlResolverObserver{input.Resolver, m}
	}
	if input.ResolverV2 != nil {
		input.ResolverV2 = &controlResolverV2Observer{&controlResolverObserver{input.ResolverV2, m}, input.ResolverV2}
	}
	input.ProvidersV2 = maps.Clone(input.ProvidersV2)
	for key, provider := range input.ProvidersV2 {
		input.ProvidersV2[key] = &stageObserver{provider, m}
	}
	return control.NewParticipantControlBinding(input)
}
