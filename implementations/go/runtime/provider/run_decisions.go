package provider

import (
	"slices"
	"strings"
	"unicode"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
)

const (
	runScopeVersion      = "runtime-run-decision/v1"
	runGuaranteesVersion = "runtime-run-guarantees/v1"
	runProgramVersion    = "runtime-run-program/v1"
	runPhaseVersion      = "runtime-run-phase/v1"
)

type runScopeWire struct {
	SchemaVersion string `json:"schema_version"`
	RunScope      string `json:"run_scope"`
	StoreDigest   string `json:"store_digest"`
	Status        string `json:"status"`
}

type runGuaranteesWire struct {
	SchemaVersion      string   `json:"schema_version"`
	RunScope           string   `json:"run_scope"`
	RequiredGuarantees []string `json:"required_guarantees"`
}

type runProgramWire struct {
	SchemaVersion        string              `json:"schema_version"`
	RunScope             string              `json:"run_scope"`
	ExecutionID          string              `json:"execution_id"`
	PlanDigest           string              `json:"plan_digest"`
	ActorID              string              `json:"actor_id"`
	AuthorizationScope   []string            `json:"authorization_scope"`
	GatedParticipants    map[string][]string `json:"gated_participants,omitzero"`
	AugmentationPreviews map[string]string   `json:"augmentation_previews,omitzero"`
}

type runPhaseWire struct {
	SchemaVersion string   `json:"schema_version"`
	RunScope      string   `json:"run_scope"`
	ExecutionID   string   `json:"execution_id"`
	Phase         *int     `json:"phase"`
	State         string   `json:"state"`
	OperationIDs  []string `json:"operation_ids"`
}

//nolint:ireturn // Runtime decisions use the provider-owned sealed interface.
func decodeRunDecision(schema string, data []byte) (RuntimeDecision, error) {
	switch schema {
	case runScopeVersion:
		var wire runScopeWire
		if decodeDecisionFields(data, &wire) != nil || !validRunScope(wire.RunScope) || !validDigest(wire.StoreDigest) ||
			wire.Status != "opened" && wire.Status != "retired" {
			return nil, invalidRecord()
		}
		return sealRunDecision(wire, schema, wire.RunScope, wire.Status)
	case runGuaranteesVersion:
		var wire runGuaranteesWire
		if decodeDecisionFields(data, &wire) != nil || !validRunScope(wire.RunScope) || !validGuarantees(wire.RequiredGuarantees) {
			return nil, invalidRecord()
		}
		return sealRunDecision(wire, schema, wire.RunScope)
	case runProgramVersion:
		var wire runProgramWire
		if decodeDecisionFields(data, &wire) != nil || !validRunScope(wire.RunScope) || !validText(wire.ExecutionID, 256) ||
			!validDigest(wire.PlanDigest) || !validText(wire.ActorID, 256) || !validScopes(wire.AuthorizationScope) ||
			!validRunParticipantGates(wire.GatedParticipants) || !validRunAugmentationPreviews(wire.AugmentationPreviews) {
			return nil, invalidRecord()
		}
		return sealRunDecision(wire, schema, wire.RunScope, wire.ExecutionID)
	case runPhaseVersion:
		return decodeRunPhase(data)
	default:
		return nil, invalidRecord()
	}
}

func validRunAugmentationPreviews(previews map[string]string) bool {
	for phase, preview := range previews {
		if !slices.Contains([]string{"provisioning", "evaluation", orchestrationDomain}, phase) || !validDigest(preview) {
			return false
		}
	}
	return len(previews) == 0 || previews["provisioning"] != ""
}

func validRunParticipantGates(gates map[string][]string) bool {
	for participant, assertions := range gates {
		if !address.Valid(participant) || len(assertions) == 0 ||
			slices.ContainsFunc(assertions, func(assertion string) bool { return !address.Valid(assertion) }) {
			return false
		}
	}
	return true
}

//nolint:ireturn // Runtime decisions use the provider-owned sealed interface.
func decodeRunPhase(data []byte) (RuntimeDecision, error) {
	var wire runPhaseWire
	if decodeDecisionFields(data, &wire) != nil || !validRunScope(wire.RunScope) || !validText(wire.ExecutionID, 256) ||
		wire.Phase == nil || *wire.Phase < 0 || *wire.Phase > 64 || len(wire.OperationIDs) > 64 ||
		slices.ContainsFunc(wire.OperationIDs, func(id string) bool { return !validText(id, 256) }) {
		return nil, invalidRecord()
	}
	cut := "terminal"
	switch wire.State {
	case "started":
		cut = "start"
	case stateSucceeded, stateFailed, stateCancelled, stateIndeterminate:
	default:
		return nil, invalidRecord()
	}
	if wire.OperationIDs == nil {
		wire.OperationIDs = []string{}
	}
	return sealRunDecision(wire, runPhaseVersion, wire.RunScope, wire.ExecutionID, *wire.Phase, cut)
}

func validRunScope(scope string) bool {
	value, found := strings.CutPrefix(scope, "run:")
	return found && validText(value, 251) && strings.IndexFunc(value, unicode.IsSpace) == -1
}

func validGuarantees(guarantees []string) bool {
	if guarantees == nil || len(guarantees) > 5 {
		return false
	}
	seen := make(map[string]bool, len(guarantees))
	for _, guarantee := range guarantees {
		if seen[guarantee] || !slices.Contains([]string{
			"cancellation", "effect-observation", "cessation-evidence", "partial-effects", "external-fencing",
		}, guarantee) {
			return false
		}
		seen[guarantee] = true
	}
	return true
}

//nolint:ireturn // Runtime decisions use the provider-owned sealed interface.
func sealRunDecision(wire any, schema string, coordinates ...any) (RuntimeDecision, error) {
	encoded, err := canonical(wire)
	if err != nil {
		return nil, err
	}
	id, err := canonical(append([]any{schema}, coordinates...))
	if err != nil {
		return nil, err
	}
	return runtimeDecision{id: digest.SHA256(id), schema: schema, wire: encoded}, nil
}
