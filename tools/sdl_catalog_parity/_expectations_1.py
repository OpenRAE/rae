"""Reference-edge expectations, part 1 (split from one registry literal)."""

from __future__ import annotations

from tools.sdl_catalog_parity._paths import (
    ARTIFACT_VOLUME_FIELDS,
    DANGLING,
    DANGLING_CYCLIC,
    DANGLING_ROLE,
    MAIL_SERVICE_SCOPE,
    NODE_ROLES,
    NON_PRECONDITION_ROLE,
    SEMANTIC,
    STRUCTURAL_MODEL,
    SWITCH_BACKED,
)

_PARTICIPANT_PHASE = "semantic validation and instantiation"

EXPECTATIONS_PART_1: dict[str, tuple[(str, str, str)]] = {
    "nodes.*.features[]": ("features", SEMANTIC, DANGLING),
    "nodes.*.features.*": (NODE_ROLES, SEMANTIC, DANGLING_ROLE),
    "nodes.*.conditions[]": ("conditions", SEMANTIC, DANGLING),
    "nodes.*.conditions.*": (NODE_ROLES, SEMANTIC, DANGLING_ROLE),
    "conditions.*.proposition": (
        "propositions",
        SEMANTIC,
        "fatal dangling or ambiguous when present",
    ),
    "propositions.*.subjects[]": ("eligible:observation_subject", SEMANTIC, DANGLING),
    "propositions.*.evidence_requirements[]": (
        "evidence_requirements",
        SEMANTIC,
        DANGLING,
    ),
    "assertions.*.proposition": ("propositions", SEMANTIC, DANGLING),
    "nodes.*.injects[]": ("injects", SEMANTIC, DANGLING),
    "nodes.*.injects.*": (NODE_ROLES, SEMANTIC, DANGLING_ROLE),
    "nodes.*.roles.*.entities[]": ("entities", SEMANTIC, DANGLING),
    "infrastructure.*.$key": (
        "nodes",
        SEMANTIC,
        "fatal when no same-named node exists",
    ),
    "infrastructure.*.links[]": ("infrastructure", SEMANTIC, DANGLING),
    "infrastructure.*.properties[].*": (
        "infrastructure",
        SEMANTIC,
        "fatal unless the key names a linked switch-backed entry",
    ),
    "infrastructure.*.acls[].from_net": ("infrastructure", SEMANTIC, SWITCH_BACKED),
    "infrastructure.*.acls[].to_net": ("infrastructure", SEMANTIC, SWITCH_BACKED),
    "infrastructure.*.dependencies[]": ("infrastructure", SEMANTIC, DANGLING),
    "features.*.dependencies[]": ("features", SEMANTIC, DANGLING_CYCLIC),
    "entities.*.events[]": ("events", SEMANTIC, DANGLING),
    "injects.*.from_entity": ("entities", SEMANTIC, DANGLING),
    "injects.*.to_entities[]": ("entities", SEMANTIC, DANGLING),
    "events.*.assertions[]": ("assertions", SEMANTIC, NON_PRECONDITION_ROLE),
    "events.*.injects[]": ("injects", SEMANTIC, DANGLING),
    "scripts.*.events[]": ("events", SEMANTIC, DANGLING),
    "stories.*.scripts[]": ("scripts", SEMANTIC, DANGLING),
    "content.*.target": ("nodes", SEMANTIC, "fatal unless target is a compute node"),
    "content.*.service_materialization.target_service_ref": (
        "derived:node_services",
        SEMANTIC,
        "fatal unless the exact service exists on the content target compute node",
    ),
    "content.*.service_materialization.shared_service_relationship_ref": (
        "relationships",
        SEMANTIC,
        "fatal unless a matching typed shared-service relationship owns cross-tenant mutable state/reset",
    ),
    "content.*.service_materialization.ordering_content_refs[]": (
        "content",
        "semantic validation and planner ordering",
        "fatal dangling, self, or cyclic dependency",
    ),
    "content.*.service_materialization.readback_assertion_refs[]": (
        "assertions",
        SEMANTIC,
        "fatal unless each ref is an observed-state postcondition",
    ),
    "content.*.service_materialization.evidence_requirement_refs[]": (
        "evidence_requirements",
        SEMANTIC,
        "fatal unless each ref exists and every readback proposition requires it",
    ),
    "content.*.service_materialization.observation_boundary_refs[]": (
        "observation_boundaries",
        SEMANTIC,
        "fatal dangling ref",
    ),
    "generated_artifacts.*.consumers[].node": ("nodes", STRUCTURAL_MODEL, DANGLING),
    "generated_artifacts.*.ordering_dependencies[]": (
        ARTIFACT_VOLUME_FIELDS,
        "structural model and planner graph validation",
        DANGLING_CYCLIC,
    ),
    "generated_artifacts.*.refresh_dependencies[]": (
        ARTIFACT_VOLUME_FIELDS,
        STRUCTURAL_MODEL,
        DANGLING,
    ),
    "persistent_volumes.*.consumers[].node": ("nodes", STRUCTURAL_MODEL, DANGLING),
    "persistent_volumes.*.ordering_dependencies[]": (
        ARTIFACT_VOLUME_FIELDS,
        "structural model and planner graph validation",
        DANGLING_CYCLIC,
    ),
    "persistent_volumes.*.refresh_dependencies[]": (
        ARTIFACT_VOLUME_FIELDS,
        STRUCTURAL_MODEL,
        DANGLING,
    ),
    "accounts.*.domain_ref": (
        "identity_domains",
        SEMANTIC,
        "fatal dangling, ambiguous, or inconsistent topology",
    ),
    "identity_domains.*.authority_account_ref": (
        "accounts",
        SEMANTIC,
        "fatal dangling, ambiguous, or authority outside domain controllers",
    ),
    "identity_forests.*.root_domain_ref": (
        "identity_domains",
        SEMANTIC,
        "fatal dangling or root outside declared membership",
    ),
    "identity_forests.*.domain_refs[]": (
        "identity_domains",
        SEMANTIC,
        "fatal dangling, duplicate, or domain in multiple forests",
    ),
    "identity_facades.*.service_ref": (
        "targetable",
        SEMANTIC,
        "fatal unless target is a named compute service",
    ),
    "deployment_cells.*.tenant_ref": ("deployment_tenants", SEMANTIC, DANGLING),
    "deployment_cells.*.node_refs[]": (
        "nodes",
        SEMANTIC,
        "fatal dangling, duplicate, or node in multiple cells",
    ),
    "accounts.*.node": ("nodes", SEMANTIC, "fatal unless target is a compute node"),
    "relationships.*.source": (
        "eligible:relationship_endpoint",
        SEMANTIC,
        "fatal dangling or ambiguous; subtype may narrow domain",
    ),
    "relationships.*.target": (
        "eligible:relationship_endpoint",
        SEMANTIC,
        "fatal dangling or ambiguous; subtype may narrow domain",
    ),
    "relationships.*.participant.source_action_refs[]": (
        "action_contracts",
        _PARTICIPANT_PHASE,
        "fatal dangling, duplicate alias, or action unavailable to source",
    ),
    "relationships.*.participant.target_action_refs[]": (
        "action_contracts",
        _PARTICIPANT_PHASE,
        "fatal dangling, duplicate alias, or action unavailable to target",
    ),
    "relationships.*.participant.objective_refs[]": (
        "objectives",
        _PARTICIPANT_PHASE,
        "fatal dangling, duplicate alias, or unrelated objective owner",
    ),
    "relationships.*.participant.behavior_specification_refs[]": (
        "behavior_specifications",
        _PARTICIPANT_PHASE,
        "fatal dangling, duplicate alias, or unrelated participant binding",
    ),
    "relationships.*.participant.authority_basis_refs[]": (
        "eligible:authority_anchor",
        _PARTICIPANT_PHASE,
        "fatal dangling, ambiguous, duplicate alias, or wider than source authority",
    ),
    "relationships.*.participant.scope_refs[]": (
        "derived:operating_scope",
        _PARTICIPANT_PHASE,
        "fatal duplicate alias or outside spatial/resource scope of either endpoint or selected control policy",
    ),
    "relationships.*.participant.observation_boundary_refs[]": (
        "observation_boundaries",
        _PARTICIPANT_PHASE,
        "fatal dangling, duplicate alias, or unavailable source observation",
    ),
    "relationships.*.participant.control_specification_ref": (
        "behavior_specifications",
        _PARTICIPANT_PHASE,
        "fatal missing mixed-control policy or contradictory controller direction/scope",
    ),
    "relationships.*.database_access.role_ref": (
        "derived:database_roles",
        SEMANTIC,
        "fatal outside the target database service",
    ),
    "relationships.*.mail_access.listener_ref": (
        "derived:mail_listeners",
        SEMANTIC,
        MAIL_SERVICE_SCOPE,
    ),
    "relationships.*.mail_access.mailbox_ref": (
        "derived:mailboxes",
        SEMANTIC,
        MAIL_SERVICE_SCOPE,
    ),
    "relationships.*.mail_access.domain_ref": (
        "derived:mail_domains",
        SEMANTIC,
        MAIL_SERVICE_SCOPE,
    ),
    "relationships.*.forwarding_edge.forwarder_ref": (
        "runtime:forwarding_agents",
        SEMANTIC,
        "fatal dangling or ambiguous across scenario and node scopes",
    ),
    "nodes.*.runtime.network_detection_engines[].rule_sources[].generated_by": (
        "runtime:forwarding_agents",
        SEMANTIC,
        "fatal dangling or ambiguous across scenario and node scopes",
    ),
    "relationships.*.service_integration.consumer_ref": (
        "runtime:platform_applications",
        SEMANTIC,
        DANGLING,
    ),
    "relationships.*.service_integration.engine_ref": (
        "runtime:platform_applications",
        SEMANTIC,
        DANGLING,
    ),
    "relationships.*.service_integration.auth_principal_ref": (
        "derived:engine_authorization_principals",
        SEMANTIC,
        "fatal outside the engine authorization scope",
    ),
    "relationships.*.proxy_upstream.route_ref": (
        "derived:source_application_routes",
        SEMANTIC,
        "fatal outside the source application",
    ),
    "relationships.*.proxy_upstream.upstream_node_ref": ("nodes", SEMANTIC, DANGLING),
    "relationships.*.proxy_upstream.upstream_service_ref": (
        "derived:upstream_node_services",
        SEMANTIC,
        "fatal without a resolvable upstream node and service",
    ),
    "relationships.*.domain_join.controller_refs[]": (
        "nodes",
        SEMANTIC,
        "fatal dangling, ambiguous, or controller outside target domain",
    ),
    "relationships.*.shared_service.mutable_state_refs[]": (
        "persistent_volumes",
        SEMANTIC,
        "fatal dangling or conflicting state ownership",
    ),
}
