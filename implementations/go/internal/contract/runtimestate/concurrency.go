package runtimestate

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
)

const (
	jointActionsRoot = "runtime.snapshot.joint-action-records"
	timeContextsRoot = "runtime.snapshot.time-management-contexts"
)

// isInt reports whether a JSON value is an integer in the reference sense:
// an integer number or a Boolean.
func isInt(value any) bool {
	if _, ok := value.(bool); ok {
		return true
	}
	number, ok := value.(json.Number)
	return ok && pyrepr.IsInteger(number)
}

// concurrencyFindings checks each joint action record and each
// time-management context against behavior history and shared state.
func concurrencyFindings(s snapshot) []Finding {
	events, states := behaviorEventRefs(s), sharedStateRefs(s)
	findings := []Finding{}
	for _, key := range s.JointActions.keys {
		if key == "" {
			findings = append(findings, Finding{jointActionsRoot, "Joint action record keys must be nonempty."})
			continue
		}
		findings = append(findings, jointActionFindings(jointActionsRoot+"."+key, key, s.JointActions.values[key], events, states, s.TimeContexts)...)
	}
	for _, key := range s.TimeContexts.keys {
		if key == "" {
			findings = append(findings, Finding{timeContextsRoot, "Time-management context keys must be nonempty."})
			continue
		}
		findings = append(findings, timeContextFindings(timeContextsRoot+"."+key, key, s.TimeContexts.values[key], events)...)
	}
	return findings
}

// behaviorEventRefs returns the event and action-instance IDs of the
// behavior history.
func behaviorEventRefs(s snapshot) map[string]bool {
	events := map[string]bool{}
	for _, participant := range s.BehaviorHistory.keys {
		for _, event := range s.BehaviorHistory.values[participant] {
			for _, field := range []string{"event_id", "action_instance_id"} {
				if text, ok := nonEmptyText(event[field]); ok {
					events[text] = true
				}
			}
		}
	}
	return events
}

// sharedStateRefs returns the nonempty shared-state record and history keys.
func sharedStateRefs(s snapshot) map[string]bool {
	states := map[string]bool{}
	for _, keys := range [][]string{s.SharedRecords.keys, s.SharedHistory.keys} {
		for _, key := range keys {
			if key != "" {
				states[key] = true
			}
		}
	}
	return states
}

func jointActionFindings(locator, key string, record map[string]any, events, states map[string]bool, contexts object[map[string]any]) []Finding {
	findings := []Finding{}
	if !nonEmpty(record["joint_action_set_id"]) {
		findings = append(findings, Finding{locator, "The joint action record needs a joint action set ID."})
	} else if record["joint_action_set_id"] != key {
		findings = append(findings, Finding{locator, "The joint action record key does not match its joint action set ID."})
	}
	members, memberFindings := jointMembers(locator, record["member_event_refs"], events)
	findings = append(findings, memberFindings...)
	accessRefs, accessFindings := jointAccesses(locator, record["access_sets"], states)
	findings = append(findings, accessFindings...)
	if len(members) > 0 && !exactSet(accessRefs, members) {
		findings = append(findings, Finding{locator, "Joint action access sets must cover each member event once."})
	}
	order := valueOr(record, "realized_order", []any{})
	orderList, isList := order.([]any)
	if !isList {
		findings = append(findings, Finding{locator, "The joint action realized order must be a list."})
	} else if len(members) > 0 && len(orderList) > 0 && !exactSet(orderList, members) {
		findings = append(findings, Finding{locator, "The joint action realized order must be a permutation of its member events."})
	}
	findings = append(findings, jointConflictFindings(locator, record, order)...)
	return append(findings, jointTimeFindings(locator, record, contexts)...)
}

// jointMembers returns the valid member event references and their findings.
func jointMembers(locator string, value any, events map[string]bool) (map[string]bool, []Finding) {
	refs, ok := value.([]any)
	if !ok || len(refs) == 0 {
		return nil, []Finding{{locator, "Joint action member event references must be a nonempty list."}}
	}
	members := map[string]bool{}
	valid := 0
	for _, ref := range refs {
		if text, ok := nonEmptyText(ref); ok {
			members[text] = true
			valid++
		}
	}
	if valid != len(refs) {
		return members, []Finding{{locator, "Joint action member event references must be nonempty strings."}}
	}
	if len(members) != valid {
		return members, []Finding{{locator, "Joint action member event references must be unique."}}
	}
	findings := []Finding{}
	for _, ref := range sortedSet(members) {
		if !events[ref] {
			findings = append(findings, Finding{locator, "A joint action member event reference does not resolve to behavior history."})
		}
	}
	return members, findings
}

func jointAccesses(locator string, value any, states map[string]bool) ([]any, []Finding) {
	accesses, ok := value.([]any)
	if !ok || len(accesses) == 0 {
		return nil, []Finding{{locator, "Joint action access sets must be a nonempty list."}}
	}
	refs := []any{}
	findings := []Finding{}
	for index, item := range accesses {
		accessLocator := locator + ".access_sets[" + strconv.Itoa(index) + "]"
		access, isMapping := item.(map[string]any)
		if !isMapping {
			findings = append(findings, Finding{accessLocator, "A joint action access set must be a mapping."})
			continue
		}
		if nonEmpty(access["member_event_ref"]) {
			refs = append(refs, access["member_event_ref"])
		} else {
			findings = append(findings, Finding{accessLocator, "A joint action access set needs a member event reference."})
		}
		findings = append(findings, accessStateFindings(accessLocator, access, states)...)
	}
	return refs, findings
}

// accessStateFindings requires each shared-state read and write reference of
// an access set to resolve.
func accessStateFindings(locator string, access map[string]any, states map[string]bool) []Finding {
	findings := []Finding{}
	for _, field := range []string{"shared_state_read_refs", "shared_state_write_refs"} {
		values, ok := valueOr(access, field, []any{}).([]any)
		if !ok {
			findings = append(findings, Finding{locator, "A joint action state reference field must be a list."})
			continue
		}
		for _, ref := range values {
			text, named := nonEmptyText(ref)
			if !named {
				findings = append(findings, Finding{locator, "Joint action state references must be nonempty strings."})
			} else if !states[text] {
				findings = append(findings, Finding{locator, "A joint action state reference does not resolve."})
			}
		}
	}
	return findings
}

// exactSet reports whether values has the expected length and set.
func exactSet(values []any, expected map[string]bool) bool {
	if len(values) != len(expected) {
		return false
	}
	seen := map[string]bool{}
	for _, value := range values {
		text, ok := value.(string)
		if !ok || !expected[text] {
			return false
		}
		seen[text] = true
	}
	return len(seen) == len(expected)
}

func sortedSet(values map[string]bool) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	slices.Sort(result)
	return result
}

func jointConflictFindings(locator string, record map[string]any, order any) []Finding {
	unsupported, exact := record["unsupported_disclosure"] == true, record["exact_concurrency_claim"] == true
	policy, class := record["conflict_policy"], record["conflict_class"]
	actual := accessConflict(record["access_sets"])
	findings := ruleFindings(locator, rule{unsupported && exact, "An unsupported concurrency disclosure cannot carry an exact claim."})
	if policy == "unsupported" {
		return append(findings, ruleFindings(locator, rule{!unsupported || exact, "An unsupported conflict policy needs an unsupported disclosure and no exact claim."})...)
	}
	ordered := nonEmptyList(order)
	rollback := pyrepr.Truthy(valueOr(record, "rollback_event_refs", []any{}))
	return append(findings, ruleFindings(locator,
		rule{!unsupported && class != actual, "The joint action conflict class must match the access-set conflicts."},
		rule{class == termNone && actual != termNone, "The joint action conflict class cannot be none when access sets conflict."},
		rule{record["isolation_guarantee"] == "serializable" && !ordered, "Serializable isolation needs a realized order."},
		rule{policy == "serialize" && !ordered, "A serialize conflict policy needs a realized order."},
		rule{policy == "retry" && (!isInt(record["retry_limit"]) || !rollback), "A retry conflict policy needs a retry limit and rollback events."},
		rule{policy == termNone && actual != termNone, "A none conflict policy is valid only without access-set conflicts."},
		rule{record["atomicity_scope"] == "multi_object" && actual != termNone && !ordered && !rollback, "Conflicting multi-object joint actions need a realized order or rollback events."},
	)...)
}

func nonEmptyList(value any) bool {
	list, ok := value.([]any)
	return ok && len(list) > 0
}

// accessConflict classifies the conflicts between pairs of access sets with
// the contract admission classifier. Each member's sets are built once from
// its nonempty string references; an item that is not a mapping is skipped.
func accessConflict(value any) string {
	list, _ := value.([]any)
	accesses := make([]admission.JointAccess, 0, len(list))
	for _, item := range list {
		if access, ok := item.(map[string]any); ok {
			accesses = append(accesses, admission.JointAccess{Reads: stringSet(access["shared_state_read_refs"]), Writes: writeRefs(access)})
		}
	}
	return admission.JointActionConflict(accesses)
}

func writeRefs(access map[string]any) map[string]bool {
	refs := stringSet(access["shared_state_write_refs"])
	for ref := range stringSet(access["exclusive_resource_refs"]) {
		refs["resource:"+ref] = true
	}
	return refs
}

func stringSet(value any) map[string]bool {
	result := map[string]bool{}
	list, _ := value.([]any)
	for _, item := range list {
		if text, ok := nonEmptyText(item); ok {
			result[text] = true
		}
	}
	return result
}

func jointTimeFindings(locator string, record map[string]any, contexts object[map[string]any]) []Finding {
	exact := record["exact_concurrency_claim"] == true
	ref, named := nonEmptyText(record["time_management_context_ref"])
	if !named {
		if exact {
			return []Finding{{locator, "An exact concurrency claim needs a time-management context reference."}}
		}
		return nil
	}
	context, known := contexts.values[ref]
	if !known {
		return []Finding{{locator, "The time-management context reference does not resolve."}}
	}
	if exact && context != nil && context["claim_strength"] != termExact {
		return []Finding{{locator, "An exact concurrency claim needs an exact time-management context."}}
	}
	return nil
}

func timeContextFindings(locator, key string, context map[string]any, events map[string]bool) []Finding {
	findings := []Finding{}
	if !nonEmpty(context["context_id"]) {
		findings = append(findings, Finding{locator, "The time-management context needs a context ID."})
	} else if context["context_id"] != key {
		findings = append(findings, Finding{locator, "The time-management context key does not match its context ID."})
	}
	mode, strength, basis := context["mode"], context["claim_strength"], context["basis"]
	_, clock := context["clock_ref"].(string)
	unsupported := context["unsupported_disclosure"] == true
	findings = append(findings, ruleFindings(locator,
		rule{unsupported && strength == termExact, "An unsupported time-management disclosure cannot carry an exact claim."},
		rule{basis == "wall_clock_only" && strength != "display", "A wall-clock-only basis supports display claims only."},
		rule{(strength == "bounded" || strength == termExact) && !clock, "Bounded or exact time-management claims need a clock reference."},
		rule{mode == "backend_serialized" && (context["backend_serialized"] != true || basis != "serialized_backend_order" || !clock), "Backend-serialized mode needs a serialized backend order basis and a clock reference."},
		rule{mode == "lookahead" && !isInt(context["lookahead"]), "Lookahead mode needs a lookahead."},
		rule{mode == "pacing" && !isInt(context["advance_by"]), "Pacing mode needs an advance step."},
	)...)
	if mode == "rollback" {
		findings = append(findings, rollbackFindings(locator, valueOr(context, "rollback_event_refs", []any{}), events)...)
	}
	return append(findings, ruleFindings(locator,
		rule{(mode == "devs" || mode == "fmi") && (!clock || basis == "wall_clock_only"), "DEVS and FMI modes need a non-wall-clock basis and a clock reference."},
		rule{mode == "unsupported" && !unsupported, "Unsupported time-management mode needs an unsupported disclosure."},
	)...)
}

func rollbackFindings(locator string, value any, events map[string]bool) []Finding {
	refs, ok := value.([]any)
	if !ok || len(refs) == 0 {
		return []Finding{{locator, "Rollback mode needs rollback event references."}}
	}
	findings := []Finding{}
	for _, ref := range refs {
		if text, ok := nonEmptyText(ref); ok && !events[text] {
			findings = append(findings, Finding{locator, "A rollback event reference does not resolve."})
		}
	}
	return findings
}
