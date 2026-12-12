package control

import (
	"context"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const reusableControlSemantics = "mixed-control-policy-occurrence/rev1"

type mixedControlInstallation struct {
	model      processor.RuntimeModel
	resolver   CutResolver
	legacy     []admission.Fragment
	controlled bool
}

func (*mixedControlInstallation) mixedControlBinding() {
	// Seal installed mixed-control bindings to this package.
}

// NewMixedControlBinding binds a native compiled model to its live-cut owner.
//
//nolint:ireturn // The approved runtime API exposes this interface.
func NewMixedControlBinding(model processor.RuntimeModel, resolver CutResolver, legacy []admission.Fragment) (MixedControlBinding, error) {
	owned, err := processor.AdmitRuntimeModel(model)
	if err != nil || !componentPresent(resolver) || len(legacy) > 256 {
		return nil, invalidCommand()
	}
	for _, declaration := range legacy {
		if admission.CheckFragment(declaration, admission.ParticipantControlDeclaration) != nil {
			return nil, invalidCommand()
		}
	}
	if err := admission.CheckFragmentBudget(legacy, snapshotLimits().MaxBytes); err != nil {
		return nil, invalidCommand()
	}
	_, controlled := modelControlRequirements(owned)
	return &mixedControlInstallation{owned, resolver, slices.Clone(legacy), controlled}, nil
}

type injectDeliveryInstallation struct {
	model       processor.RuntimeModel
	resolver    InjectDeliveryResolver
	declaration *binding.TimeModelV1
}

func (*injectDeliveryInstallation) injectDeliveryBinding() {
	// Seal installed inject-delivery bindings to this package.
}

// NewInjectDeliveryBinding retains a compiled delivery context and its owner.
//
//nolint:ireturn // The approved runtime API exposes this interface.
func NewInjectDeliveryBinding(model processor.RuntimeModel, resolver InjectDeliveryResolver) (InjectDeliveryBinding, error) {
	owned, err := processor.AdmitRuntimeModel(model)
	if err != nil || !componentPresent(resolver) {
		return nil, invalidCommand()
	}
	installation := &injectDeliveryInstallation{model: owned, resolver: resolver}
	for _, resource := range owned.View().ParticipantResources {
		if resource.Kind == participantInjectDeliveryKind {
			return sealDeliveryTime(installation)
		}
	}
	return installation, nil
}

//nolint:ireturn // The approved runtime API exposes this interface.
func sealDeliveryTime(installation *injectDeliveryInstallation) (InjectDeliveryBinding, error) {
	declaration, err := compiledTimeDeclaration(installation.model)
	if err != nil {
		return nil, err
	}
	installation.declaration = declaration
	return installation, nil
}

func compiledTimeDeclaration(model processor.RuntimeModel) (*binding.TimeModelV1, error) {
	scenario, ok := model.View().Original.(sdl.InstantiatedScenario)
	if !ok {
		return nil, invalidCommand()
	}
	compiled, err := processor.CompileInstantiated(scenario)
	if err != nil {
		return nil, err
	}
	return processor.TimeModelContract(compiled)
}

func modelControlRequirements(model processor.RuntimeModel) (reusable, controlled bool) {
	document := model.Document()
	specifications, _ := document["behavior_specifications"].(map[string]any)
	for _, item := range specifications {
		row, _ := item.(map[string]any)
		reusable = reusable || row["mixed_control_semantics"] == reusableControlSemantics
	}
	deliveries, _ := document["participant_inject_deliveries"].(map[string]any)
	for _, item := range deliveries {
		row, _ := item.(map[string]any)
		control, _ := row[controlPhase].(map[string]any)
		controlled = controlled || control != nil
		reusable = reusable || control["semantics"] == reusableControlSemantics
	}
	return reusable, controlled
}

func admitParticipantBindings(options Options) (*mixedControlInstallation, *injectDeliveryInstallation, error) {
	mixed, mixedOwned := options.MixedControl.(*mixedControlInstallation)
	delivery, deliveryOwned := options.InjectDelivery.(*injectDeliveryInstallation)
	if options.MixedControl != nil && (!mixedOwned || mixed == nil) ||
		options.InjectDelivery != nil && (!deliveryOwned || delivery == nil) {
		return nil, nil, invalidCommand()
	}
	if delivery != nil && !componentPresent(options.CrossingPolicy) {
		return nil, nil, invalidCommand()
	}
	if mixed != nil && mixed.controlled {
		owner, ok := mixed.resolver.(DeliveryCutResolver)
		if !ok || !componentPresent(owner) || delivery == nil || delivery.model != mixed.model {
			return nil, nil, invalidCommand()
		}
	}
	return mixed, delivery, nil
}

//nolint:ireturn // The approved runtime API exposes this interface.
func (p *runtimeOwner) MixedControlPlanningAdmission(ctx context.Context) (planning.MixedControlAdmission, error) {
	return valueFree(p.mixedControlPlanningAdmission(ctx))
}

//nolint:ireturn // The approved runtime API exposes this interface.
func (p *runtimeOwner) mixedControlPlanningAdmission(ctx context.Context) (planning.MixedControlAdmission, error) {
	if ctx == nil || ctx.Value(extensionContextKey{}) != nil {
		return nil, invalidCommand()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := p.readyForRequest(ctx); err != nil {
		return nil, err
	}
	if p.mixed == nil {
		return nil, fault.New(fault.Conflict, "runtime-mixed-control-planning-unavailable", nil)
	}
	return planning.NewMixedControlAdmission(p.mixed.model)
}

func (p *runtimeOwner) verifyPlanningControl(plan planning.ExecutionPlan) error {
	control := plan.Context().MixedControlAdmission
	reusable, controlled := modelControlRequirements(plan.Model())
	if control == nil && !reusable && !controlled {
		return nil
	}
	if control == nil || p.mixed == nil || control.Model() != p.mixed.model ||
		controlled && (p.delivery == nil || p.delivery.model != p.mixed.model) {
		return fault.New(fault.Conflict, "runtime-plan-control-binding-mismatch", nil)
	}
	expected, err := commitmentOf(p.mixed.model.Document())
	if err != nil {
		return err
	}
	actual, err := commitmentOf(plan.Model().Document())
	if err != nil || actual != expected {
		return fault.New(fault.Conflict, "runtime-plan-control-binding-mismatch", nil)
	}
	return nil
}
