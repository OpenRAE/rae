package conformance

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// Validation strengths of a registered contract.
const (
	StrengthSemantic         = "semantic"
	StrengthStructural       = "structural"
	StrengthContextRequired  = "structural-context-required"
	rootObject               = "object"
	rootArray                = "array"
	contractPayloadByteLimit = 8 << 20
	contractPayloadDepth     = 64
)

// contractKind is the registry entry of one supported contract.
type contractKind uint8

const (
	kindModel contractKind = iota + 1
	kindStructural
	kindStream
)

// contractRegistry returns the contracts that the conformance checks support.
// Model contracts claim semantic validation, structural contracts claim only
// local validation, and stream contracts are arrays of events.
func contractRegistry() map[string]contractKind {
	registry := map[string]contractKind{}
	for _, id := range []string{
		contractControlContextAsset, contractControlContextChange, contractControlContextRecord,
		"authoring-adapter-profile-v1", "authoring-adapter-vector-v1", "authoring-adapter-comparison-v1",
		"backend-manifest-v2", "processor-manifest-v2", "participant-implementation-manifest-v1", "participant-implementation-provenance-v1",
		"provisioning-plan-v1", "orchestration-plan-v1", "evaluation-plan-v1", "operation-receipt-v1", "operation-status-v1",
		contractRuntimeSnapshot, "runtime-fact-binding-plane-v1", "workflow-result-envelope-v1", "evaluation-result-envelope-v1",
		"participant-episode-state-envelope-v1", "participant-execution-binding-v1", "participant-execution-control-v1",
		"participant-execution-service-state-v1", "participant-lifecycle-event-v1", "participant-observation-envelope-v1",
		"participant-outcome-report-v2", contractInformationStateRecord, "participant-information-reconstruction-profile-v1",
		"participant-boundary-flow-policy-v1", "participant-owner-flow-policy-v1", "participant-shared-state-record-v1",
		"participant-control-occurrence-v1", "participant-crossing-occurrence-v1", contractMixedComposition,
		contractFlowControlRelation, "experiment-capture-spec-v1", "experiment-evidence-record-v1",
		"experiment-derived-measure-v1", contractExperimentRun, "experiment-binding-descriptors-v1", "participant-configuration-result-v1",
	} {
		registry[id] = kindModel
	}
	for _, id := range []string{
		"workflow-step-dispatch-v1", "workflow-step-response-v1", "assigned-trial-v1", "assigned-trial-control-v1", "trial-outcome-v1",
		"participant-control-teaching-profile-v1", "participant-control-selection-v1", contractControlEvaluationV1,
		"participant-control-selection-v2", contractControlEvaluationV2, "participant-control-occurrence-v2",
		"backend-augmentation-scope-v1", "materialized-scenario-v1", "backend-materialization-attestation-v1",
		"backend-runtime-descendants-v1", "materialization-archive-record-v1", "associated-artifact-manifest-v1",
		"artifact-transformation-report-v1", "sdl-candidate-synthesis-input-v1", "sdl-candidate-synthesis-profile-v1",
		"sdl-candidate-synthesis-record-v1", "behavioral-relation-profile-v1", "behavioral-relations-v1",
		"domain-profile-admission-policy-v1", "domain-profile-binding-v1", "domain-profile-definition-v1",
		"domain-profile-resolution-context-v1", "domain-profile-support-declaration-v1", "external-concept-bindings-v1",
		"semantic-projection-report-v1", "fipa-communicative-acts-source-v1", "experiment-apparatus-context-v1",
		"experiment-authoring-input-v1", "experiment-task-v1", "experiment-study-v1", "realization-envelope-v1",
		"scientific-completeness-assessment-v1", "scientific-completeness-taxonomy-v1", "validation-profile-catalog-v1",
		"validation-basis-disclosure-v1", "participant-opacity-analysis-input-v1", "participant-opacity-analysis-evidence-v1",
		"participant-opacity-model-check-input-v1", "participant-opacity-model-check-evidence-v1",
		"w3c-activitystreams-activity-types-source-v1", "observation-demand-v1",
	} {
		registry[id] = kindStructural
	}
	for _, id := range []string{
		"workflow-history-event-stream-v1", "evaluation-history-event-stream-v1",
		"participant-episode-history-event-stream-v1", "participant-behavior-history-event-stream-v1",
	} {
		registry[id] = kindStream
	}
	return registry
}

// contextRequiredContracts returns the contracts whose full conformance
// needs trusted context that a payload cannot supply.
func contextRequiredContracts() []string {
	return []string{
		contractControlContextAsset, contractControlContextChange, contractControlContextRecord,
		"participant-outcome-report-v2", contractControlEvaluationV1, contractControlEvaluationV2,
		"participant-control-occurrence-v2", "associated-artifact-manifest-v1", "external-concept-bindings-v1",
		"semantic-projection-report-v1", contractInformationStateRecord, contractFlowControlRelation,
		contractMixedComposition,
	}
}

// contextualContracts returns the contracts whose contract check applies
// the contextual rules when the caller supplies trusted context.
func contextualContracts() []string {
	return []string{
		contractControlContextAsset, contractControlContextChange, contractControlContextRecord,
		contractControlEvaluationV1, contractControlEvaluationV2, contractInformationStateRecord,
		contractFlowControlRelation, contractMixedComposition,
	}
}

// SupportedContracts returns the IDs of the registered contracts, sorted.
func SupportedContracts() []string {
	ids := []string{}
	for id := range contractRegistry() {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// ContractRoot returns the JSON root of a registered contract: "object" or
// "array". It reports false for an unregistered contract.
func ContractRoot(id string) (string, bool) {
	kind, ok := contractRegistry()[id]
	if !ok {
		return "", false
	}
	if kind == kindStream {
		return rootArray, true
	}
	return rootObject, true
}

// ValidationStrength returns the strongest validation claim that a contract
// check makes without trusted context, or "" for an unregistered contract.
func ValidationStrength(id string) string {
	kind, ok := contractRegistry()[id]
	if !ok {
		return ""
	}
	if slices.Contains(contextRequiredContracts(), id) {
		return StrengthContextRequired
	}
	if kind == kindStructural {
		return StrengthStructural
	}
	return StrengthSemantic
}

// CheckContract checks one JSON payload of a registered contract. The
// schema gate runs first. A contextual contract then needs trusted context:
// without it the check reports that the context is required; with it the
// contextual rules of contract admission apply. The context must come from
// the trusted caller, never from the payload. A control-context asset also
// needs the content binding of its context.
//
// A refusal is a diagnostic. An operational fault of the trusted context is
// a context-resolution diagnostic for the control-context contracts and an
// error for the other contracts, as in the reference.
func (c *Checker) CheckContract(id string, data []byte, context any) ([]diagnostic.Diagnostic, error) {
	if diagnostics := c.schemaGate(id, data); len(diagnostics) > 0 {
		return diagnostics, nil
	}
	if !slices.Contains(contextualContracts(), id) {
		return nil, nil
	}
	required := []diagnostic.Diagnostic{newDiagnostic(CodeSemanticContext, id, "Trusted context is required for full conformance of this contract.")}
	if context == nil {
		return required, nil
	}
	if _, content := context.(admission.ControlContextContentContext); id == contractControlContextAsset && !content {
		return required, nil
	}
	_, err := c.admission.Validate(id, data, payloadLimits(), context)
	return contextualResult(id, err)
}

// contextualResult classifies the result of contextual admission: a refusal
// is a diagnostic; an operational fault is a diagnostic for the
// control-context contracts and an error for the others.
func contextualResult(id string, err error) ([]diagnostic.Diagnostic, error) {
	if err == nil {
		return nil, nil
	}
	if contextOnly(err) {
		return []diagnostic.Diagnostic{newDiagnostic(CodeSemanticContext, id, "Trusted context is required for full conformance of this contract.")}, nil
	}
	if category, known := fault.CategoryOf(err); known && category == fault.InvalidInput {
		return []diagnostic.Diagnostic{newDiagnostic(CodeSemanticInvalid, id, "The trusted context does not support the payload.")}, nil
	}
	if strings.HasPrefix(id, "participant-control-context-") {
		return []diagnostic.Diagnostic{newDiagnostic(CodeContextFailed, id, "The trusted context could not be resolved.")}, nil
	}
	return nil, err
}

// schemaGate applies the published schema, the local invariants and the
// model rules. A stream checks each event on its own and reports its index.
func (c *Checker) schemaGate(id string, data []byte) []diagnostic.Diagnostic {
	kind, ok := contractRegistry()[id]
	if !ok {
		return []diagnostic.Diagnostic{newDiagnostic(CodeContractUnknown, id, "No conformance check is registered for this contract.")}
	}
	if kind != kindStream {
		if err := c.admission.CheckPortable(id, data, payloadLimits()); err != nil && !contextOnly(err) {
			return []diagnostic.Diagnostic{newDiagnostic(CodeSchemaInvalid, id, "The payload failed contract validation.")}
		}
		return nil
	}
	events, err := arrayItems(data)
	if err != nil {
		return []diagnostic.Diagnostic{newDiagnostic(CodeSchemaInvalid, id, "The history payload must be a list.")}
	}
	diagnostics := []diagnostic.Diagnostic{}
	for index, event := range events {
		single := append(append([]byte{'['}, event...), ']')
		if c.admission.CheckPortable(id, single, payloadLimits()) != nil {
			diagnostics = append(diagnostics, newDiagnostic(CodeSchemaInvalid, id+"["+strconv.Itoa(index)+"]", "The history event is invalid."))
		}
	}
	return diagnostics
}

// contextOnly reports whether a portable refusal only states that trusted
// context is required: the payload passed its local checks.
func contextOnly(err error) bool {
	classified, ok := errors.AsType[*fault.Error](err)
	return ok && classified.Code() == "contract-semantic-context-required"
}

// arrayItems returns the raw items of a bounded JSON array.
func arrayItems(data []byte) ([]json.RawMessage, error) {
	if _, err := ingress.Parse(data, payloadLimits(), ingress.Array); err != nil {
		return nil, err
	}
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func payloadLimits() ingress.Limits {
	return ingress.Limits{MaxBytes: contractPayloadByteLimit, MaxDepth: contractPayloadDepth}
}
