package admission

import (
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/contract/sdlrules"
)

// ObservabilityPlane is one of the five observability and evidence planes of
// ADR-066. The role of a carrier decides its plane. Text such as "log" or
// "telemetry" never does.
type ObservabilityPlane string

// The closed observability and evidence planes.
const (
	PlaneScenarioNative       ObservabilityPlane = "scenario_native_observability"
	PlaneAuthoredRequirement  ObservabilityPlane = "authored_evidence_requirement"
	PlaneProcessorOperational ObservabilityPlane = "processor_backend_operational_observability"
	PlaneCapturedEvidence     ObservabilityPlane = "captured_evidence"
	PlaneDerivedAnalysis      ObservabilityPlane = "derived_analysis"
)

func contractPlanes() map[string]ObservabilityPlane {
	return map[string]ObservabilityPlane{
		termParticipantControlSelectionV1:  PlaneProcessorOperational,
		termParticipantControlEvaluationV1: PlaneProcessorOperational,
		"participant-control-selection-v2": PlaneProcessorOperational,
		termParticipantControlEvaluationV2: PlaneProcessorOperational,
		"experiment-capture-spec-v1":       PlaneAuthoredRequirement,
		termExperimentEvidenceRecordV1:     PlaneCapturedEvidence,
		termExperimentDerivedMeasureV1:     PlaneDerivedAnalysis,
		termBackendManifestV2:              PlaneProcessorOperational,
		contractProcessor:                  PlaneProcessorOperational,
		termExperimentApparatusContextV1:   PlaneProcessorOperational,
	}
}

func observabilityFamilies() []string {
	return []string{"network_sensors", "network_detection_engines", "security_monitoring_managers", "forwarding_agents", "service_listeners", "platform_applications", "datastore_services"}
}

// ContractPlane returns the one primary plane of a registered contract. An
// unregistered carrier is refused, because its plane is never inferred.
func ContractPlane(contractID string) (ObservabilityPlane, error) {
	return registeredPlane(contractPlanes()[contractID])
}

// SDLSectionPlane returns the primary plane of a registered SDL section.
func SDLSectionPlane(section string) (ObservabilityPlane, error) {
	return registeredPlane(map[string]ObservabilityPlane{termEvidenceRequirements: PlaneAuthoredRequirement}[section])
}

// RuntimeFamilyPlane returns the plane of an SDL runtime family that is a
// scenario-native observability surface. Each other family is refused.
func RuntimeFamilyPlane(collection string) (ObservabilityPlane, error) {
	if !slices.Contains(observabilityFamilies(), collection) {
		return "", invalid()
	}
	return PlaneScenarioNative, nil
}

func registeredPlane(plane ObservabilityPlane) (ObservabilityPlane, error) {
	if plane == "" {
		return "", invalid()
	}
	return plane, nil
}

// SinglePrimaryPlane returns the one plane that all claims of an artifact
// share. No plane or more than one plane is refused.
func SinglePrimaryPlane(planes ...ObservabilityPlane) (ObservabilityPlane, error) {
	if len(planes) == 0 || slices.ContainsFunc(planes, func(plane ObservabilityPlane) bool { return plane != planes[0] }) {
		return "", invalid()
	}
	return registeredPlane(planes[0])
}

// ScenarioObservabilityRefs returns the sorted qualified addresses of the
// scenario-native observability systems in a normalized scenario document. It
// reads the registered runtime families and does not resolve references.
func ScenarioObservabilityRefs(scenario any) []string {
	refs := map[string]bool{}
	for name, node := range object(at(scenario, termNodes)) {
		for _, family := range sdlrules.RuntimeFamilies() {
			if slices.Contains(observabilityFamilies(), family.Collection) {
				inventoryRefs(refs, "nodes."+name+".runtime", at(node, termRuntime), family)
			}
		}
	}
	return slices.Sorted(maps.Keys(refs))
}

func inventoryRefs(refs map[string]bool, base string, owner any, family sdlrules.RuntimeCollection) {
	for _, item := range array(at(owner, family.Collection)) {
		id := stringAt(item, family.Identity)
		if id == "" {
			continue
		}
		address := base + "." + family.Collection + "." + id
		refs[address] = true
		for _, child := range family.Children {
			inventoryRefs(refs, address, item, child)
		}
	}
}
