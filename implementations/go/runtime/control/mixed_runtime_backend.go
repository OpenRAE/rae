package control

import (
	"encoding/json"
	"reflect"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

type mixedRuntimeBackend struct {
	binding     binding.MixedBackendExecutionBindingV1
	document    map[string]any
	services    map[string]MixedBackendService
	provider    backend.MixedBridge
	coordinator backend.MixedTimeCoordinator
	readers     map[string]backend.MixedStageReader
	time        backend.TimeRuntime
	evidence    result.EvidenceResolver
}

func admitMixedRuntimeBackends(installed *mixedRuntimeInstallation, inputs map[string]MixedBackendInstallation) (map[string]*mixedRuntimeBackend, error) {
	if len(inputs) > 2048 {
		return nil, invalidTarget()
	}
	// The coverage join applies only to an installed backend set.
	// Without installations, edges and handoffs stay unbound and refuse dispatch.
	if len(inputs) == 0 {
		return map[string]*mixedRuntimeBackend{}, nil
	}
	validator, err := contractOwner()
	if err != nil {
		return nil, err
	}
	out := make(map[string]*mixedRuntimeBackend, len(inputs))
	declarations := make([]binding.MixedBackendExecutionBindingV1, 0, len(inputs))
	for id, input := range inputs {
		native, admitErr := admitMixedRuntimeBackend(validator, id, input)
		if admitErr != nil {
			return nil, admitErr
		}
		out[id] = native
		declarations = append(declarations, native.binding)
	}
	if err = admission.CheckMixedBackendBindings(validator, installed.profile, declarations, installed.context); err != nil {
		return nil, invalidTarget()
	}
	return out, nil
}

// admitMixedRuntimeBackend checks one installed backend against its portable
// binding and binds each pinned service to exactly one distinct implementation.
func admitMixedRuntimeBackend(validator *admission.Validator, id string, input MixedBackendInstallation) (*mixedRuntimeBackend, error) {
	document, err := transportObject(input.Binding)
	if err != nil || document["binding_id"] != id || !componentPresent(input.Time) || !componentPresent(input.Evidence) {
		return nil, invalidTarget()
	}
	raw, err := json.Marshal(input.Binding)
	if err != nil || validator.CheckPortable("mixed-backend-execution-binding-v1", raw, snapshotLimits()) != nil {
		return nil, invalidTarget()
	}
	native := &mixedRuntimeBackend{document: document, services: map[string]MixedBackendService{}, readers: map[string]backend.MixedStageReader{}, time: input.Time, evidence: input.Evidence}
	if err = encodeTo(input.Binding, &native.binding); err != nil {
		return nil, err
	}
	pins := mixedServicePins(document)
	if len(input.Services) != len(pins) {
		return nil, invalidTarget()
	}
	implementations := []any{}
	for _, pin := range pins {
		reference, _ := pin.identity["service_ref"].(string)
		service, found := input.Services[reference]
		if !found || !pin.matches(reference, service.Identity) {
			return nil, invalidTarget()
		}
		implementation, err := native.bindService(pin.role, reference, service)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(implementations, func(prior any) bool { return sameMixedImplementation(prior, implementation) }) {
			return nil, invalidTarget()
		}
		implementations = append(implementations, implementation)
		service.DeclaredContracts = slices.Clone(service.DeclaredContracts)
		native.services[reference] = service
	}
	return native, nil
}

// matches reports whether the service identity is the pinned reference,
// version and digest.
func (pin mixedRuntimeServicePin) matches(reference string, identity MixedServiceIdentity) bool {
	return identity.Reference == reference && identity.Version == pin.identity["version"] && identity.Digest == pin.identity["digest"]
}

// mixedServicePins lists the service identities that the binding subject pins
// with the role each one fills.
func mixedServicePins(document map[string]any) []mixedRuntimeServicePin {
	subject, _ := document["subject"].(map[string]any)
	timeBinding, _ := subject["time"].(map[string]any)
	coordinator, _ := timeBinding["coordinator"].(map[string]any)
	pins := []mixedRuntimeServicePin{{coordinator, "coordinator"}}
	if subject["kind"] != edgeKind {
		transfer, _ := subject["transfer"].(map[string]any)
		owner, _ := subject["owner_reader"].(map[string]any)
		return append(pins, mixedRuntimeServicePin{transfer, keyBridge}, mixedRuntimeServicePin{owner, roleReader})
	}
	bridge, _ := subject[keyBridge].(map[string]any)
	delivery, _ := subject["delivery_reader"].(map[string]any)
	pins = append(pins, mixedRuntimeServicePin{bridge, keyBridge}, mixedRuntimeServicePin{delivery, roleReader})
	if reader, ok := subject["observation_reader"].(map[string]any); ok {
		pins = append(pins, mixedRuntimeServicePin{reader, roleReader})
	}
	return pins
}

// bindService binds the one implementation that the role permits. A service
// that also supplies another role is refused.
func (native *mixedRuntimeBackend) bindService(role, reference string, service MixedBackendService) (any, error) {
	var implementation any
	switch role {
	case keyBridge:
		if componentPresent(service.Coordinator) || componentPresent(service.Reader) {
			return nil, invalidTarget()
		}
		implementation = service.Bridge
		native.provider = service.Bridge
	case "coordinator":
		if componentPresent(service.Bridge) || componentPresent(service.Reader) {
			return nil, invalidTarget()
		}
		implementation = service.Coordinator
		native.coordinator = service.Coordinator
	case roleReader:
		if componentPresent(service.Bridge) || componentPresent(service.Coordinator) {
			return nil, invalidTarget()
		}
		implementation = service.Reader
		native.readers[reference] = service.Reader
	}
	if backend.RequireMixedService(implementation, role, service.DeclaredContracts) != nil {
		return nil, invalidTarget()
	}
	return implementation, nil
}

type mixedRuntimeServicePin struct {
	identity map[string]any
	role     string
}

func sameMixedImplementation(left, right any) bool {
	if left == nil || right == nil || reflect.TypeOf(left) != reflect.TypeOf(right) {
		return false
	}
	l, r := reflect.ValueOf(left), reflect.ValueOf(right)
	// Reference kinds compare by identity. Other kinds compare by value.
	if kind := l.Kind(); kind == reflect.Map {
		return l.UnsafePointer() == r.UnsafePointer()
	} else if kind == reflect.Pointer || kind == reflect.Chan || kind == reflect.Func || kind == reflect.Slice {
		return l.Pointer() == r.Pointer()
	}
	return l.Type().Comparable() && l.Interface() == r.Interface()
}
