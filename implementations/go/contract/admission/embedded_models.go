package admission

import "strings"

const (
	fieldDispatchID = "dispatch_id"
	fieldStateRef   = "state_ref"

	fieldDiagnostics  = "diagnostics"
	fieldDefinitions  = "definitions"
	fieldStatus       = "status"
	fieldDecidedAt    = "decided_at"
	fieldSourceDigest = "source_digest"

	statusNonconformant        = "nonconformant"
	statusPassed               = "passed"
	domainRealization          = "realization"
	kindField                  = "field"
	kindEvidenceRecord         = "evidence-record"
	basisIndependentlyVerified = "independently-verified"

	modelDifficultyVariant   = "DifficultyVariantModel"
	modelTrialCleanupReceipt = "TrialCleanupReceiptModel"

	maxProfileDepth    = 16
	maxProfileBindings = 256
)

// embeddedModel applies the local rules of a published definition wherever a
// document embeds it. The root checks of the same model do not reach an
// embedded value.
func (e *Validator) embeddedModel(name string, v any) error {
	switch name {
	case "RuntimeSnapshotEnvelopeModel":
		return e.snapshotLocalModels(v)
	case "SnapshotEntryModel":
		return snapshotEntryProfiles(v)
	case "ParticipantInformationStateRecordModel":
		return informationLocal(v)
	case "ParticipantHistoryViewBehaviorEventModel":
		return behaviorLifecycle(v)
	case "WorkflowHistoryEventModel":
		return workflowHistoryEvent(v)
	case "WorkflowStepAttemptProvenanceModel":
		return require(stringAt(v, "outcome") != outcomeSucceeded || len(array(at(v, fieldEvidenceRefs))) > 0 && len(array(at(v, "assertion_truth_refs"))) > 0)
	case "OperationStatusModel":
		return operationStatus(v)
	case modelTrialCleanupReceipt:
		return cleanupReceiptLocal(v)
	case "CleanStateRequirementModel":
		return cleanStateRequirement(v)
	case "CleanupObligationModel":
		return cleanupObligation(v)
	case "TypedRealizationDescriptionModel":
		return description(v, "")
	case "ObservationDemandDocument":
		return observationDemandRules(v)
	case "PreparedNodeCollectionAuthority":
		return preparedNodeCollection(v)
	case "AdmittedTrialEntryModel", "MaterializationPlanModel":
		return safeStateTargets(v)
	}
	return nil
}

func observationDemandRules(v any) error {
	return require(len(rowSet(at(v, "rules"), "rule_id")) == len(array(at(v, "rules"))))
}

func safeStateTargets(v any) error {
	return require(len(rowSet(at(v, "safe_states"), "target_ref")) == len(array(at(v, "safe_states"))))
}

// workflowHistoryEvent requires the invocation and the attempt of a dispatch,
// and the backend dispatch of a step report.
func workflowHistoryEvent(v any) error {
	dispatched := at(v, fieldDispatchID) != nil
	if dispatched && (at(v, "invocation_id") == nil || at(v, "attempt") == nil) {
		return invalid()
	}
	return require(stringAt(v, "event_type") != "step_reported" || dispatched && stringAt(v, "origin") == "backend")
}

// operationStatus requires unique changed addresses and one terminal
// diagnostic. The published schema fixes the content of that diagnostic.
func operationStatus(v any) error {
	if !fieldsUnique(v, "changed_addresses") {
		return invalid()
	}
	terminal := "runtime.control-plane.operation-" + stringAt(v, "state")
	count := 0
	for _, row := range array(at(v, "diagnostics")) {
		if stringAt(row, "code") == terminal {
			count++
		}
	}
	return require(count <= 1)
}

// historyViewScope keeps each nested record of a history view inside its one
// participant and episode.
func historyViewScope(v any) error {
	for _, field := range []string{"episode_history", "behavior_history"} {
		if !recordScope(at(v, field), text(at(v, fieldParticipantAddress)), text(at(v, fieldEpisodeID))) {
			return invalid()
		}
	}
	return nil
}

func recordScope(node any, participant, episode string) bool {
	for _, row := range array(node) {
		if !recordScope(row, participant, episode) {
			return false
		}
	}
	for key, member := range object(node) {
		if scope, named := member.(string); named && (key == fieldParticipantAddress && scope != participant || key == fieldEpisodeID && scope != episode) {
			return false
		}
		if !recordScope(member, participant, episode) {
			return false
		}
	}
	return true
}

// preparedNodeCollection requires the canonical closed membership profile of
// a prepared portable node collection.
func preparedNodeCollection(v any) error {
	document := at(v, "constraint_document")
	root := at(document, "root")
	posture := text(defaultMember(at(root, "closure"), "posture", termUndefined))
	if stringAt(document, "semantic_profile") != "raes/portable-node-membership/v1" || stringAt(root, termKind) != kindRecursiveRecord ||
		posture != termClosed && posture != termUndefined || stringAt(document, "default_closure", "posture") != termClosed ||
		len(array(at(document, "scopes"))) > 0 || at(root, termFields, "") == nil {
		return invalid()
	}
	for _, collection := range object(at(root, termFields)) {
		if stringAt(collection, termKind) != termKeyedCollection || stringAt(collection, "collection_kind") != "portable-node" ||
			!equal(at(collection, "identity_fields"), []any{fieldAddress}) {
			return invalid()
		}
	}
	return nil
}

// snapshotEntryProfiles binds each nested domain profile of an entry to its
// provisioning resource.
func snapshotEntryProfiles(v any) error {
	bindings := array(at(v, "profile_bindings"))
	if len(bindings) == 0 {
		return nil
	}
	owner := stringAt(v, fieldAddress)
	count := 0
	return require(stringAt(v, fieldDomain) == termProvisioning && strings.HasPrefix(owner, "provision.") && profilesOwnedBy(bindings, "#/resources/"+owner, 1, &count))
}

func profilesOwnedBy(bindings []any, owner string, depth int, count *int) bool {
	*count += len(bindings)
	if depth > maxProfileDepth || *count > maxProfileBindings || len(rowSet(any(bindings), termBindingID)) != len(bindings) {
		return false
	}
	for _, binding := range bindings {
		if stringAt(binding, "owner", "canonical_address") != owner {
			return false
		}
		if children := array(at(binding, "children")); len(children) > 0 && !profilesOwnedBy(children, owner, depth+1, count) {
			return false
		}
	}
	return true
}

// snapshotKeys binds each snapshot map key to the identity of its value.
func snapshotKeys(v any) error {
	for field, identity := range map[string]string{
		"entries":                            fieldAddress,
		"participant_execution_services":     "execution_scope_ref",
		"participant_resource_budget_states": fieldStateRef,
		"participant_resource_pool_states":   "pool_state_ref",
		"participant_resource_budget_events": "event_id",
	} {
		if !keyed(at(v, field), identity) {
			return invalid()
		}
	}
	for key, state := range object(at(v, "participant_autonomous_execution_states")) {
		if key != stringAt(state, "policy_address")+".state."+stringAt(state, fieldParticipantAddress) {
			return invalid()
		}
	}
	for participant, records := range object(at(v, "information_state_history")) {
		for _, record := range array(records) {
			if stringAt(record, fieldParticipantAddress) != participant {
				return invalid()
			}
		}
	}
	observations := at(v, "realization_observations")
	return require(len(rowTupleSet(observations, fieldAddress, "field_path", fieldDomain, "requirement_kind")) == len(array(observations)))
}

// executionServiceBudgets joins an execution service to its budget states. The
// one concurrency budget is the authority for the capacity of the service.
func executionServiceBudgets(service, states any) error {
	var concurrency []any
	for _, reference := range stringsOf(at(service, "resource_budget_state_refs")) {
		state := at(states, reference)
		if state == nil {
			return invalid()
		}
		if stringAt(state, "resource_kind") == termConcurrentActions {
			concurrency = append(concurrency, state)
		}
	}
	if len(concurrency) == 0 {
		return nil
	}
	budget := concurrency[0]
	return require(len(concurrency) == 1 && numericEqual(at(service, "capacity"), at(budget, "limit")) &&
		numericEqual(at(service, "reserved"), at(budget, "reserved")) && numericEqual(at(service, "in_flight"), at(budget, "current_use")))
}
