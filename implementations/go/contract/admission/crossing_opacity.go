package admission

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const (
	opacityRuntimeProfile = "participant-opacity-runtime-reference-v1"
	opacityBindingModel   = "ParticipantOpacityRuntimeEnforcementBindingModel"

	// This commitment covers every surface in the Python runtime authority.
	// Sorting the surface set preserves the reference's order-independent check.
	opacityInventoryCommitment = "sha256:7dc1d6d85c4f37d75905bf911efedca89086251cfb4421bc219344d3e190d6cb"
)

func (e *Validator) crossingOpacityHistory(records map[string]any, context CrossingContext) error {
	var supports map[string]any
	for _, record := range records {
		occurrence := at(record, "occurrence")
		binding := at(occurrence, "opacity_enforcement")
		if binding == nil {
			continue
		}
		if supports == nil {
			var err error
			supports, err = e.crossingOpacitySupports(context)
			if err != nil {
				return err
			}
		}
		commitment, err := jsonDigest(binding)
		if err != nil {
			return err
		}
		inventory := supports[commitment]
		if inventory == nil || !equal(at(record, fieldParticipantAddress), at(inventory, "observer_ref")) ||
			!equal(at(occurrence, "audience_scope_ref"), at(inventory, "audience_ref")) ||
			stringAt(occurrence, "disposition") != termDeny {
			return invalid()
		}
	}
	return nil
}

func (e *Validator) crossingOpacitySupports(context CrossingContext) (map[string]any, error) {
	owner, ok := context.(interface{ CrossingOpacitySupports() [][]byte })
	if !ok {
		return nil, contextRequired()
	}
	wire := owner.CrossingOpacitySupports()
	if len(wire) > 64 {
		return nil, invalid()
	}
	limits := ingress.Limits{MaxBytes: 128 << 10, MaxDepth: 32}
	result := make(map[string]any, len(wire))
	for _, row := range wire {
		support, err := ingress.Parse(row, limits, ingress.Object)
		if err != nil || !opacitySupportShape(e).holds(support) || opacitySupport(support) != nil {
			return nil, invalid()
		}
		binding := at(support, "binding")
		if supportErr := e.exactOpacityRuntimeSupport(binding, support); supportErr != nil {
			return nil, supportErr
		}
		raw, err := json.Marshal(binding)
		if err != nil {
			return nil, err
		}
		defaulted, err := e.low.DefaultedObjectFragment(termParticipantCrossingOccurrenceV1, schemaDefinitionsPrefix+opacityBindingModel, raw, limits)
		if err != nil {
			return nil, err
		}
		commitment, err := jsonDigest(defaulted)
		if err != nil {
			return nil, err
		}
		result[commitment] = at(support, "observation_inventory")
	}
	return result, nil
}

func (e *Validator) exactOpacityRuntimeSupport(binding, support any) error {
	profile, err := e.opacityRuntimeProfile(binding)
	if err != nil || e.behavioralClaim(at(binding, "claim"), profile) != nil {
		return invalid()
	}
	parameters := at(profile, "parameters")
	commitment, err := jsonDigest(profile)
	if err != nil || !opacityProfileCoordinates(binding, profile, parameters, commitment) || !opacitySupportCommitments(binding, support) {
		return invalid()
	}
	inventory := defaultedOpacityInventory(at(support, "observation_inventory"))
	rows := array(inventory["surfaces"])
	slices.SortFunc(rows, func(left, right any) int {
		return strings.Compare(stringAt(left, "surface_ref"), stringAt(right, "surface_ref"))
	})
	hash, err := jsonDigest(inventory)
	observer := at(parameters, "observer")
	return require(err == nil && hash == opacityInventoryCommitment &&
		equal(at(inventory, "observer_ref"), at(observer, "participant_ref")) &&
		equal(at(inventory, "audience_ref"), at(observer, "audience_ref")) &&
		equal(at(binding, "claim", "subject"), at(observer, "participant_ref")))
}

func (e *Validator) opacityRuntimeProfile(binding any) (any, error) {
	if stringAt(binding, termProfileID) != opacityRuntimeProfile {
		return nil, invalid()
	}
	for _, document := range e.documents {
		if document.ContractID != "behavioral-relation-profile-v1" || !strings.Contains(document.Path, opacityRuntimeProfile) {
			continue
		}
		profile, err := e.low.Defaulted("behavioral-relation-profile-v1", document.JSON, ingress.Limits{MaxBytes: 256 << 10, MaxDepth: 32})
		if err != nil {
			return nil, err
		}
		if equal(at(profile, "profile_revision"), at(binding, "profile_revision")) {
			return profile, nil
		}
	}
	return nil, invalid()
}

func opacityProfileCoordinates(binding, profile, parameters any, commitment string) bool {
	return matchingFields(binding, profile, fieldTaxonomyID, fieldTaxonomyRevision, fieldRelationID, termProfileID, "profile_revision") &&
		stringAt(binding, "profile_digest") == commitment && matchingFields(binding, at(parameters, "secret"), "predicate_ref", "predicate_revision") &&
		equal(at(binding, "carrier_ref"), at(profile, fieldLeftCarrierRef)) &&
		equal(at(binding, "state_cut_ref"), at(parameters, "horizon", "cut_ref")) &&
		equal(at(binding, "state_cut_revision"), at(parameters, "horizon", "cut_revision")) &&
		matchingFields(binding, at(parameters, "memory"), "memory_ref", "memory_revision") &&
		equal(at(binding, "release_ref"), at(parameters, "release", "schedule_ref")) &&
		equal(at(binding, "release_revision"), at(parameters, "release", "schedule_revision"))
}

func opacitySupportCommitments(binding, support any) bool {
	wanted := map[string]string{
		"carrier_digest":   "sha256:b199942aec4f559daa283552d86ee7a51aa4268bde39c3a7d1b49cdb0fac2063",
		"materializer_ref": "participant-opacity-materializer:runtime-reference-v1", "materializer_revision": "rev1",
		"materializer_digest":  "sha256:7911b5c1a6e84fe6de07a8128faac3cb814e1e3a4adc450075cce9050718face",
		"enforcement_rule_ref": "participant-opacity-enforcement:crossing-containment-v1", "enforcement_rule_revision": "rev1",
		"enforcement_rule_digest": "sha256:503c810ac867d6f13f19ddad668735c39c17de697b58b5b7b311e2f3940da89d",
	}
	for field, value := range wanted {
		if stringAt(binding, field) != value {
			return false
		}
	}
	return stringAt(binding, "claim", "assurance_axis") == "runtime-enforcement" &&
		stringAt(support, "predicate_positive_case_ref") == "possible-point:runtime-reference-protected" &&
		stringAt(support, "predicate_negative_case_ref") == "possible-point:runtime-reference-complement" &&
		stringAt(support, "initial_information_digest") == "sha256:358020f92d19ae594c3553ee599eb6d50f7943b96a26a954894a2baab1b930a7" &&
		stringAt(support, "normalized_observation_digest") == "sha256:c443ed4b070f4ae2a86988bdb8af9307ee26863d3abac340ac79f871de4b7f04"
}
