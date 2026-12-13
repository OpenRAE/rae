package admission

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

// CheckMixedBackendBindings checks installation joins without granting live
// invocation authority. Each effect still needs current provider admission.
func CheckMixedBackendBindings(owner *Validator, profile validation.Value, bindings []binding.MixedBackendExecutionBindingV1, context MixedCompositionContext) error {
	return checkMixedBackendBindings(owner, profile, bindings, context)
}

// mixedBindingValue reads one binding carrier within the remaining byte
// bound and returns its defaulted value and its encoded size.
func (e *Validator) mixedBindingValue(carrier binding.MixedBackendExecutionBindingV1, remaining int) (any, int, error) {
	if err := CheckTransport(carrier, ingress.Limits{MaxBytes: remaining, MaxDepth: 64}); err != nil {
		return nil, 0, err
	}
	raw, err := json.Marshal(carrier)
	if err != nil || len(raw) > remaining {
		return nil, 0, invalid()
	}
	value, err := e.contextDocument(termMixedBackendExecutionBindingV1, raw)
	if err != nil {
		return nil, 0, err
	}
	value, err = e.defaulted(termMixedBackendExecutionBindingV1, value)
	if err != nil {
		return nil, 0, err
	}
	return value, len(raw), nil
}

func checkMixedBackendBindings(owner *Validator, profile validation.Value, bindings []binding.MixedBackendExecutionBindingV1, context MixedCompositionContext) (err error) {
	defer func() {
		if recover() != nil {
			err = invalid()
		}
	}()
	if owner == nil || context == nil || len(bindings) > 2048 {
		return invalid()
	}
	document, err := owner.flowAdmittedDocument(termMixedParticipantCompositionProfileV1, profile)
	if err != nil {
		return err
	}
	resolution, err := owner.mixedResolution(context)
	if err != nil {
		return err
	}
	if err = resolution.visit(document); err != nil {
		return err
	}
	remaining := 8 << 20
	edges, handoffs, ids := map[string]any{}, map[string]any{}, map[string]bool{}
	for _, carrier := range bindings {
		value, size, err := owner.mixedBindingValue(carrier, remaining)
		if err != nil {
			return err
		}
		remaining -= size
		id := stringAt(value, termBindingID)
		if ids[id] {
			return invalid()
		}
		ids[id] = true
		if err = mixedInstalledBinding(value, document, edges, handoffs); err != nil {
			return err
		}
	}
	return resolution.backendBindings(document, edges, handoffs)
}
