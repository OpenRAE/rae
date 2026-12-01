package authoring

import (
	"math"
	"slices"
	"strings"
)

// Domain tokens name the candidate domain of a reference field: a section
// name, a plain purpose, or eligible:<purpose>[+<purpose>...] for a conjunction.
const (
	eligiblePrefix        = "eligible:"
	authorityAnchorDomain = eligiblePrefix + "authority_anchor"
	operatingScopeDomain  = "derived:operating_scope"
)

// purposeNames are the published purpose names, in purpose order.
var purposeNames = []string{termDeclared, termTargetable, "objective_subject", "action_target", "shared_state", "relationship_endpoint", termParticipantEndpoint, termNodeEndpoint, termIdentityDomainEndpoint, termIdentityForestEndpoint, "identity_authority_endpoint", "identity_facade_endpoint", "deployment_tenant_endpoint", "node_service_endpoint", "runtime_application_endpoint", "database_endpoint", "mail_service_endpoint", "observation_subject", "authority_anchor", "authority_scope"} //nolint:gochecknoglobals // A fixed table in semanticPurpose order.

func (p semanticPurpose) name() string { return purposeNames[p] }

// domainToken returns the candidate-domain token of canonical purposes.
func domainToken(purposes []semanticPurpose) string {
	if len(purposes) == 1 && (purposes[0] == referenceDeclared || purposes[0] == referenceTarget) {
		return purposes[0].name()
	}
	names := make([]string, len(purposes))
	for i, purpose := range purposes {
		names[i] = purpose.name()
	}
	return eligiblePrefix + strings.Join(names, "+")
}

// domainPurposes inverts domainToken. A section token, the operating scope or
// a malformed conjunction has no purposes.
func domainPurposes(domain string) ([]semanticPurpose, bool) {
	if domain == "any" {
		return []semanticPurpose{referenceDeclared}, true
	}
	if domain == termDeclared || domain == termTargetable {
		purpose, _ := purposeNamed(domain)
		return []semanticPurpose{purpose}, true
	}
	names, ok := strings.CutPrefix(domain, eligiblePrefix)
	if !ok {
		return nil, false
	}
	var purposes []semanticPurpose
	for name := range strings.SplitSeq(names, "+") {
		purpose, known := purposeNamed(name)
		if !known || len(purposes) > 0 && purpose <= purposes[len(purposes)-1] {
			return nil, false
		}
		purposes = append(purposes, purpose)
	}
	for _, purpose := range purposes {
		if resolutionDomain(purpose) != resolutionDomain(purposes[0]) {
			return nil, false
		}
	}
	return purposes, true
}

// resolutionDomain is the purpose whose declarations decide bare-name ambiguity.
func resolutionDomain(p semanticPurpose) semanticPurpose {
	switch {
	case p == referenceObjectiveSubject || p == referenceActionTarget || p == referenceSharedState || p == referenceAuthorityScope:
		return referenceTarget
	case p >= referenceParticipant && p <= referenceMail:
		return referenceRelationship
	default:
		return p
	}
}

// relationshipTypeEndpoints are the endpoint purposes of typed relationships.
var relationshipTypeEndpoints = map[string][2]string{ //nolint:gochecknoglobals // A fixed table.
	"domain_controller_for": {termNodeEndpoint, termIdentityDomainEndpoint}, "joins_domain": {termNodeEndpoint, termIdentityDomainEndpoint},
	"forest_trusts": {termIdentityForestEndpoint, termIdentityForestEndpoint}, "directory_federates_to": {"identity_authority_endpoint", "identity_facade_endpoint"},
	"placed_on_carrier": {termNodeEndpoint, termNodeEndpoint}, "uses_shared_service": {"deployment_tenant_endpoint", "node_service_endpoint"},
	participantField: {termParticipantEndpoint, termParticipantEndpoint},
}

// relationshipDetailEndpoints are the endpoint purposes of typed details.
var relationshipDetailEndpoints = map[string][2]string{ //nolint:gochecknoglobals // A fixed table.
	termCarrierPlacement: relationshipTypeEndpoints["placed_on_carrier"], "domain_controller": relationshipTypeEndpoints["domain_controller_for"],
	"domain_join": relationshipTypeEndpoints["joins_domain"], "forest_trust": relationshipTypeEndpoints["forest_trusts"],
	"identity_federation": relationshipTypeEndpoints["directory_federates_to"], participantField: relationshipTypeEndpoints[participantField],
	sharedServiceField: relationshipTypeEndpoints["uses_shared_service"], "database_access": {"runtime_application_endpoint", "database_endpoint"},
	"mail_access": {"", "mail_service_endpoint"},
}

// relationshipDetailTypes are the relationship types that typed details imply.
var relationshipDetailTypes = map[string]string{termCarrierPlacement: "placed_on_carrier", "domain_controller": "domain_controller_for", "domain_join": "joins_domain", "forest_trust": "forest_trusts", "identity_federation": "directory_federates_to", participantField: participantField, sharedServiceField: "uses_shared_service"} //nolint:gochecknoglobals // A fixed table.

// rawEndpointPurposes returns the endpoint purposes of one side of an authored
// relationship, even in a document that does not validate yet.
func rawEndpointPurposes(entry map[string]any, side string) []semanticPurpose {
	position := 0
	if side == targetField {
		position = 1
	}
	var names []string
	if kind, ok := entry[termType].(string); ok {
		names = append(names, relationshipTypeEndpoints[normalizedEnum(kind)][position])
	}
	for field, value := range entry {
		if value == nil || slices.Contains([]string{modelEditorialField, "properties", sourceField, targetField, termType}, field) {
			continue
		}
		names = append(names, relationshipDetailEndpoints[field][position])
	}
	var purposes []semanticPurpose
	for _, name := range names {
		if purpose, known := purposeNamed(name); known && !slices.Contains(purposes, purpose) {
			purposes = append(purposes, purpose)
		}
	}
	slices.Sort(purposes)
	if len(purposes) == 0 {
		return []semanticPurpose{referenceRelationship}
	}
	return purposes
}

// relationshipKind returns the explicit type, or the one type that details imply.
func relationshipKind(entry map[string]any) string {
	kind, _ := entry[termType].(string)
	for _, bound := range relationshipDetailTypes {
		if kind == bound {
			return kind
		}
	}
	implied := map[string]bool{}
	for field, bound := range relationshipDetailTypes {
		if entry[field] != nil {
			implied[bound] = true
		}
	}
	if len(implied) == 1 {
		for bound := range implied {
			return bound
		}
	}
	return kind
}

func normalizedEnum(value string) string {
	if variable(value) {
		return value
	}
	return strings.ReplaceAll(strings.ToLower(value), "-", "_")
}

// purposeNamed returns the purpose of a reference purpose name.
func purposeNamed(name string) (semanticPurpose, bool) {
	index := slices.Index(purposeNames, name)
	if index < 0 || index > math.MaxUint8 {
		return 0, false
	}
	return semanticPurpose(index), true
}
