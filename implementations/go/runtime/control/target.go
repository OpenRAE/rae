package control

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

var contractOwner = sync.OnceValues(admission.New) //nolint:gochecknoglobals // The contract validator is immutable and shared across targets.

type runtimeTarget struct {
	manifest      binding.BackendManifestV2
	name          string
	components    Components
	recovery      backend.RecoveryObserver
	recoveryKinds []string
	observation   ObservationProvider
	owner         atomic.Pointer[runtimeOwner]
}

func (*runtimeTarget) target() {
	// Seal runtime targets to this package.
}

func (t *runtimeTarget) Manifest() binding.BackendManifestV2 {
	raw, err := json.Marshal(t.manifest)
	if err != nil {
		panic("control: invalid sealed target manifest")
	}
	var out binding.BackendManifestV2
	if err := json.Unmarshal(raw, &out); err != nil {
		panic("control: invalid sealed target manifest")
	}
	return out
}

func invalidTarget() error {
	return fault.New(fault.InvalidInput, "runtime-target-contract-mismatch", nil)
}

// NewTarget admits a target with the original component interface.
//
//nolint:ireturn // The approved runtime API exposes this interface.
func NewTarget(manifest binding.BackendManifestV2, components Components) (Target, error) {
	return NewTargetWithOptions(manifest, components, TargetOptions{})
}

// NewTargetWithOptions admits independent recovery and observation providers.
//
//nolint:ireturn // The approved runtime API exposes this interface.
func NewTargetWithOptions(manifest binding.BackendManifestV2, components Components, options TargetOptions) (Target, error) {
	validator, err := contractOwner()
	if err != nil {
		return nil, err
	}
	normalized, err := admission.NormalizeBackendManifest(validator, manifest)
	if err != nil {
		return nil, invalidTarget()
	}
	identity, _ := normalized.Identity.Value()
	name, _ := identity.Name.Value()
	if options.Name != "" {
		name = options.Name
	}
	if !validReference(name) || !validReference("target:"+name) || !componentPresent(components.Provisioner) ||
		!compatibleComposition(normalized, components, options) {
		return nil, invalidTarget()
	}
	kinds, err := recoveryKinds(normalized)
	if err != nil {
		return nil, err
	}
	return &runtimeTarget{
		manifest: normalized, name: name, components: components,
		recovery: options.RecoveryObserver, recoveryKinds: kinds, observation: options.Observation,
	}, nil
}

func validReference(value string) bool {
	return value != "" && len(value) <= 256*utf8.UTFMax && utf8.ValidString(value) && utf8.RuneCountInString(value) <= 256
}

func componentPresent(component any) bool {
	if component == nil {
		return false
	}
	v := reflect.ValueOf(component)
	kind := v.Kind()
	nilable := kind == reflect.Pointer || kind == reflect.Interface || kind == reflect.Map ||
		kind == reflect.Slice || kind == reflect.Func || kind == reflect.Chan
	return !nilable || !v.IsNil()
}

func declared(value binding.Field[json.RawMessage]) bool {
	raw, present := value.Value()
	return present && raw != nil && !bytes.Equal(bytes.TrimSpace(raw), []byte(jsonNull))
}

func compatibleComposition(manifest binding.BackendManifestV2, components Components, extra TargetOptions) bool {
	capabilities, _ := manifest.Capabilities.Value()
	if componentPresent(components.Orchestrator) != declared(capabilities.Orchestrator) ||
		componentPresent(components.Evaluator) != declared(capabilities.Evaluator) ||
		componentPresent(components.Participant) != declared(capabilities.ParticipantRuntime) ||
		componentPresent(components.Time) != declared(capabilities.Time) ||
		componentPresent(extra.RecoveryObserver) != declared(capabilities.RecoveryObservation) {
		return false
	}
	contracts, _ := manifest.SupportedContractVersions.Value()
	if !operationProviderMatches(contracts, declared(capabilities.OperationSupervision), components.Operations) {
		return false
	}
	if slices.Contains(contracts, "backend-realization-preparation-v1") {
		preparer, ok := components.Provisioner.(backend.PreparingProvisioner)
		if !ok || !componentPresent(preparer) {
			return false
		}
	}
	if slices.Contains(contracts, materializationInventoryContract) {
		reporter, ok := components.Provisioner.(backend.InventoryReporter)
		if !ok || !componentPresent(reporter) || !slices.Contains(contracts, materializationAttestationContract) {
			return false
		}
	}
	return true
}

func operationProviderMatches(contracts []string, advertised bool, provider backend.OperationProvider) bool {
	installed := componentPresent(provider)
	if advertised && !installed {
		return false
	}
	if !advertised && !installed {
		return !slices.ContainsFunc(contracts, func(id string) bool { return strings.HasPrefix(id, "backend-operation-") })
	}
	_, err := backend.RequireOperationProvider(provider, contracts)
	return err == nil
}

func recoveryKinds(manifest binding.BackendManifestV2) ([]string, error) {
	capabilities, _ := manifest.Capabilities.Value()
	if !declared(capabilities.RecoveryObservation) {
		return nil, nil
	}
	body, _ := capabilities.RecoveryObservation.Value()
	var capability struct {
		Kinds []string `json:"supported_operation_kinds"`
	}
	if json.Unmarshal(body, &capability) != nil || len(capability.Kinds) == 0 {
		return nil, invalidTarget()
	}
	return capability.Kinds, nil
}
