package admission

import (
	"encoding/json"
	"strings"
	"unicode"
)

const (
	fieldBaselineVariantID = "baseline_variant_id"
	fieldThresholdRules    = "threshold_rules"
	fieldEvaluatorRef      = "evaluator_ref"
	fieldCarrierRef        = "carrier_ref"
	fieldActionID          = "action_id"
	fieldAffectedRefs      = "affected_refs"
	termScaffold           = "scaffold"
	termFollowUpTrial      = "follow-up-trial"
)

// difficultyModel checks the local rules of the adaptive-difficulty
// declarations and records (SCE-003).
func (e *Validator) difficultyModel(name string, v any) (bool, error) {
	switch name {
	case "DifficultyDimensionModel":
		return true, require(fieldsUnique(v, "ordered_variant_ids"))
	case modelDifficultyVariant:
		carriers := difficultyCarriers(v, "selection_policy_refs", "scaffold_refs", "action_refs")
		return true, require(len(carriers) > 0 && unique(carriers))
	case "DifficultyActionModel":
		return true, difficultyAction(v)
	case "DifficultyThresholdRuleModel":
		_, numeric := number(at(v, "threshold"))
		operator := stringAt(v, "operator")
		return true, require(numeric || operator == "eq" || operator == "ne")
	case "DifficultySourceDefinitionReferenceModel":
		return true, require(at(v, fieldRefVersion) != nil && at(v, "ref_digest") != nil && at(v, "ref_path") == nil)
	case modelDifficultyObservation:
		return true, difficultyEvidence(at(v, "evidence_ref"))
	case modelDifficultyPolicy:
		return true, e.difficultyPolicy(v)
	case modelDifficultyDecision:
		return true, e.difficultyDecision(v)
	case "DifficultyInterventionRecordModel":
		return true, difficultyIntervention(v)
	case "DifficultyPolicyRegistryModel":
		return true, difficultyPolicyRegistry(v)
	}
	return false, nil
}

func difficultyCarriers(v any, fields ...string) []string {
	var carriers []string
	for _, field := range fields {
		carriers = append(carriers, stringsOf(at(v, field))...)
	}
	return carriers
}

func difficultyEvidence(reference any) error {
	kinds := map[string]bool{termEvidence: true, kindEvidenceRecord: true, "derived-measure": true, "result": true}
	return require(kinds[stringAt(reference, fieldRefKind)] && at(reference, "ref_path") == nil &&
		(at(reference, fieldRefVersion) != nil || at(reference, "ref_digest") != nil))
}

func difficultyAction(v any) error {
	kind := stringAt(v, "action_kind")
	expected := kind
	if kind == termFollowUpTrial {
		expected = "scenario-variant"
	}
	seen := map[string]bool{}
	for _, reference := range array(at(v, fieldAffectedRefs)) {
		id := stringAt(reference, fieldRefID)
		if stringAt(reference, fieldRefKind) != expected || seen[id] {
			return invalid()
		}
		seen[id] = true
	}
	if kind == termFollowUpTrial {
		return require(at(v, fieldCarrierRef) == nil && at(v, "target_variant_id") != nil)
	}
	return require(at(v, fieldCarrierRef) != nil)
}

func (e *Validator) difficultyPolicy(v any) error {
	sources, rules, actions := at(v, "observation_sources"), at(v, fieldThresholdRules), at(v, termActions)
	if !embeddedKeys(sources, termSourceID) || !embeddedKeys(rules, "rule_id") || !embeddedKeys(actions, fieldActionID) {
		return invalid()
	}
	priorities := map[string]bool{}
	for _, rule := range object(rules) {
		priority, ok := number(at(rule, "priority"))
		if !ok || priorities[priority.RatString()] || at(sources, stringAt(rule, "observation_source_id")) == nil || at(actions, stringAt(rule, fieldActionID)) == nil {
			return invalid()
		}
		priorities[priority.RatString()] = true
	}
	unbounded := countEqual(at(v, "bounds", "maximum_interventions"), 0)
	declared := []bool{at(v, fieldEvaluatorRef) != nil, len(object(sources)) > 0, len(object(rules)) > 0, len(object(actions)) > 0, !unbounded}
	for _, present := range declared {
		if present == (stringAt(v, "condition") == conditionFixed) {
			return invalid()
		}
	}
	if err := difficultyTreatment(v); err != nil {
		return err
	}
	return e.difficultyDigest(v, modelDifficultyPolicy, fieldPolicyDigest)
}

// difficultyTreatment checks the evaluator and the scaffold of an adaptive
// policy.
func difficultyTreatment(v any) error {
	if stringAt(v, "condition") == conditionFixed {
		return nil
	}
	evaluator := at(v, fieldEvaluatorRef)
	id := stringAt(evaluator, fieldRefID)
	if stringAt(evaluator, fieldRefKind) != termProfile || at(evaluator, fieldRefVersion) == nil || at(evaluator, "ref_digest") == nil ||
		at(evaluator, "ref_path") != nil || !portableName(id) || id == "current" || id == "default" || id == "latest" {
		return invalid()
	}
	if stringAt(v, "condition") != termScaffolded {
		return nil
	}
	for _, action := range object(at(v, termActions)) {
		if stringAt(action, "action_kind") == termScaffold {
			return nil
		}
	}
	return invalid()
}

// embeddedKeys reports whether each map key equals the embedded identity.
func embeddedKeys(values any, field string) bool {
	for key, value := range object(values) {
		if stringAt(value, field) != key {
			return false
		}
	}
	return true
}

// difficultyDigest compares a self digest with the complete declaration. The
// published defaults take part in the digest, so omission does not change it.
func (e *Validator) difficultyDigest(v any, model, field string) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return invalid()
	}
	document, err := e.low.DefaultedObjectFragment(termExperimentRunV1, schemaDefinitionsPrefix+model, raw, difficultyLimits())
	if err != nil {
		return invalid()
	}
	delete(document, field)
	digest, err := jsonDigest(document)
	if err != nil {
		return invalid()
	}
	return require(stringAt(v, field) == digest)
}

func (e *Validator) difficultyDecision(v any) error {
	observations := array(at(v, "observation_refs"))
	if len(rowSet(observations, termSourceID)) != len(observations) {
		return invalid()
	}
	cut := at(v, fieldStateCut)
	for _, observation := range observations {
		observed := at(observation, fieldObservedCut)
		if !matchingFields(observation, v, termRunID) || !sameDifficultyOrder(observed, cut) || numericGreater(at(observed, fieldCoordinate), at(cut, fieldCoordinate)) {
			return invalid()
		}
	}
	trigger, action, affected := at(v, "trigger_rule_id") != nil, at(v, "selected_action_id") != nil, len(array(at(v, fieldAffectedRefs))) > 0
	if stringAt(v, "disposition") == termSelected {
		if !trigger || !action || !affected || len(observations) == 0 {
			return invalid()
		}
	} else if trigger || action || affected {
		return invalid()
	}
	return e.difficultyDigest(v, modelDifficultyDecision, fieldHistoryHead)
}

func difficultyIntervention(v any) error {
	evidence, followUp := array(at(v, "evidence_refs")), at(v, "follow_up_run_ref")
	for _, reference := range evidence {
		if err := difficultyEvidence(reference); err != nil {
			return err
		}
	}
	disposition := stringAt(v, "disposition")
	effect := disposition != dispositionDenied && disposition != statusUnsupported
	if effect && len(array(at(v, "occurrence_refs"))) == 0 && len(evidence) == 0 && followUp == nil {
		return invalid()
	}
	return require(followUp == nil || stringAt(followUp, fieldRefKind) == kindRun)
}

func difficultyPolicyRegistry(v any) error {
	dimensions, variants, policies := at(v, "dimensions"), at(v, "variants"), at(v, "policies")
	if !embeddedKeys(dimensions, "dimension_id") || !embeddedKeys(variants, "variant_id") || !embeddedKeys(policies, fieldPolicyID) ||
		stringAt(policies, stringAt(v, "default_policy_id"), "condition") != conditionFixed {
		return invalid()
	}
	declared := keySet(variants)
	for _, dimension := range object(dimensions) {
		if !subset(stringsOf(at(dimension, "ordered_variant_ids")), declared) {
			return invalid()
		}
	}
	for _, variant := range object(variants) {
		for _, carrier := range difficultyCarriers(variant, "scaffold_refs", "action_refs") {
			if strings.Contains(carrier, "://") || strings.ContainsFunc(carrier, unicode.IsSpace) {
				return invalid()
			}
		}
	}
	for _, policy := range object(policies) {
		if err := difficultyRegistryPolicy(policy, variants); err != nil {
			return err
		}
	}
	return nil
}

// difficultyRegistryPolicy resolves each in-run action through a carrier that
// the baseline variant declares.
func difficultyRegistryPolicy(policy, variants any) error {
	baseline := at(variants, stringAt(policy, fieldBaselineVariantID))
	if baseline == nil {
		return invalid()
	}
	for _, action := range object(at(policy, termActions)) {
		if target := at(action, "target_variant_id"); target != nil && at(variants, text(target)) == nil {
			return invalid()
		}
		carriers := "action_refs"
		switch stringAt(action, "action_kind") {
		case termFollowUpTrial:
			continue
		case termScaffold:
			carriers = "scaffold_refs"
		}
		if !set(at(baseline, carriers))[stringAt(action, fieldCarrierRef)] {
			return invalid()
		}
	}
	return nil
}
