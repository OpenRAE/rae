"""Completion metadata for SDL language-service helpers."""

from __future__ import annotations

from ._reference_targetability import ReferencePurpose, reference_domain
from .participant_relationships import PARTICIPANT_RELATIONSHIP_REFERENCE_SECTIONS
from .variation import COLLECTION_TARGET_SPECS, REFERENCE_TARGET_SPECS, STRUCTURAL_TARGET_SPECS, TIMING_TARGET_SPECS
from .variation_structure import ResourceConsumerSlot

_OBJECTIVE_SUBJECT = reference_domain(ReferencePurpose.OBJECTIVE_SUBJECT)
_ACTION_TARGET = reference_domain(ReferencePurpose.ACTION_TARGET)
_SHARED_STATE = reference_domain(ReferencePurpose.SHARED_STATE)
_OBSERVATION_SUBJECT = reference_domain(ReferencePurpose.OBSERVATION_SUBJECT)
_AUTHORITY_ANCHOR = reference_domain(ReferencePurpose.AUTHORITY_ANCHOR)
_AUTHORITY_SCOPE = reference_domain(ReferencePurpose.AUTHORITY_SCOPE)
_OPERATING_SCOPE = reference_domain(ReferencePurpose.OPERATING_SCOPE)
_DERIVED_COMPLETION_DOMAINS = {
    "derived:controller_authority_anchors": _AUTHORITY_ANCHOR,
    "derived:behavior-and-controller-scope": _AUTHORITY_SCOPE,
}


def reference_completion_target(path: list[str], field: str) -> str | None:
    """Select the same field-purpose domain for completion and reference navigation."""

    if len(path) == 4 and path[0] == "nodes" and path[2] == "guest_wall_clock" and path[3] == field:
        return {"clock_ref": "clocks", "mapping_ref": "time_domain_mappings"}.get(field)
    if (
        len(path) >= 6
        and path[0] == "behavior_specifications"
        and path[2] == "participant_inject_deliveries"
        and path[4] == "control"
        and field == "evidence_refs"
    ):
        return reference_domain(ReferencePurpose.TARGETABLE)
    target = REFERENCE_COMPLETION_TARGETS.get((path[0], field))
    return _DERIVED_COMPLETION_DOMAINS.get(target, target) if target is not None else None


# Relationship subtypes narrow this domain; the language service selects the subtype purpose.
RELATIONSHIP_ENDPOINT_DOMAIN = reference_domain(ReferencePurpose.RELATIONSHIP_ENDPOINT)

# A variation point's owner resolves in its target slot's owner section, and a candidate
# (`reference` or governed `allowed_refs` entry) where the slot's candidates do; the
# language service selects them from the authored slot.
VARIATION_OWNER_TARGETS = {
    slot.value: spec[0]
    for specs in (REFERENCE_TARGET_SPECS, COLLECTION_TARGET_SPECS, TIMING_TARGET_SPECS)
    for slot, spec in specs.items()
}
VARIATION_CANDIDATE_TARGETS = {
    slot.value: target
    for specs in (REFERENCE_TARGET_SPECS, COLLECTION_TARGET_SPECS)
    for slot, (_owner, target) in specs.items()
}
VARIATION_OWNER_TARGETS.update({slot: spec[0] for slot, spec in STRUCTURAL_TARGET_SPECS.items()})
VARIATION_SLOT_TARGETS = {
    "owner": VARIATION_OWNER_TARGETS,
    "reference": VARIATION_CANDIDATE_TARGETS,
    "allowed_refs": VARIATION_CANDIDATE_TARGETS,
    "references": {slot: spec[1] for slot, spec in STRUCTURAL_TARGET_SPECS.items()},
    "node": {slot.value: STRUCTURAL_TARGET_SPECS[slot.value][1] for slot in ResourceConsumerSlot},
}

REFERENCE_COMPLETION_TARGETS = {
    ("safe_state", "assertion_refs"): "assertions",
    **{
        ("relationships", field): section
        for field, section in PARTICIPANT_RELATIONSHIP_REFERENCE_SECTIONS.items()
        if section != "named"
    },
    ("relationships", "authority_basis_refs"): _AUTHORITY_ANCHOR,
    ("relationships", "scope_refs"): _OPERATING_SCOPE,
    ("relationships", "control_specification_ref"): "behavior_specifications",
    ("nodes", "features"): "features",
    ("nodes", "conditions"): "conditions",
    ("nodes", "injects"): "injects",
    ("infrastructure", "links"): "infrastructure",
    ("infrastructure", "dependencies"): "infrastructure",
    ("features", "dependencies"): "features",
    ("conditions", "proposition"): "propositions",
    ("propositions", "subjects"): _OBSERVATION_SUBJECT,
    ("propositions", "evidence_requirements"): "evidence_requirements",
    ("assertions", "proposition"): "propositions",
    ("events", "assertions"): "assertions",
    ("events", "injects"): "injects",
    ("scripts", "events"): "events",
    ("stories", "scripts"): "scripts",
    ("content", "target"): "nodes",
    ("content", "target_service_ref"): "derived:node_services",
    ("content", "shared_service_relationship_ref"): "relationships",
    ("content", "ordering_content_refs"): "content",
    ("content", "readback_assertion_refs"): "assertions",
    ("content", "evidence_requirement_refs"): "evidence_requirements",
    ("content", "observation_boundary_refs"): "observation_boundaries",
    ("accounts", "node"): "nodes",
    ("accounts", "domain_ref"): "identity_domains",
    ("identity_domains", "authority_account_ref"): "accounts",
    ("identity_forests", "root_domain_ref"): "identity_domains",
    ("identity_forests", "domain_refs"): "identity_domains",
    ("identity_facades", "service_ref"): "targetable",
    ("deployment_cells", "tenant_ref"): "deployment_tenants",
    ("deployment_cells", "node_refs"): "nodes",
    ("relationships", "source"): RELATIONSHIP_ENDPOINT_DOMAIN,
    ("relationships", "target"): RELATIONSHIP_ENDPOINT_DOMAIN,
    ("relationships", "controller_refs"): "nodes",
    ("relationships", "mutable_state_refs"): "persistent_volumes",
    ("agents", "declaration_ref"): "control_context_assets",
    ("behavior_specifications", "declaration_ref"): "control_context_assets",
    ("agents", "affiliations"): "entities",
    ("agents", "starting_accounts"): "accounts",
    ("agents", "starting_assertions"): "assertions",
    ("agents", "target_ref"): "nodes",
    ("agents", "account_ref"): "accounts",
    ("agents", "authority_anchors"): _AUTHORITY_ANCHOR,
    ("agents", "operating_scope"): _OPERATING_SCOPE,
    ("action_contracts", "target"): _ACTION_TARGET,
    ("action_contracts", "shared_state_refs"): _SHARED_STATE,
    ("action_contracts", "target_refs"): _ACTION_TARGET,
    ("behavior_specifications", "participant_refs"): "agents",
    ("behavior_specifications", "action_contract_refs"): "action_contracts",
    ("behavior_specifications", "observation_boundary_refs"): "observation_boundaries",
    ("behavior_specifications", "outcome_interpretation_rule_refs"): "outcome_interpretation_rules",
    ("behavior_specifications", "authority_scope_refs"): _AUTHORITY_SCOPE,
    ("behavior_specifications", "authority_basis_refs"): "derived:controller_authority_anchors",
    ("behavior_specifications", "scope_refs"): "derived:behavior-and-controller-scope",
    ("behavior_specifications", "evidence_refs"): reference_domain(ReferencePurpose.DECLARED),
    ("behavior_specifications", "completion_evidence_refs"): reference_domain(ReferencePurpose.DECLARED),
    ("behavior_specifications", "tool_ref"): "content",
    ("behavior_specifications", "participant_ref"): "agents",
    ("behavior_specifications", "inject_ref"): "injects",
    ("behavior_specifications", "event_ref"): "events",
    ("behavior_specifications", "script_ref"): "scripts",
    ("behavior_specifications", "story_ref"): "stories",
    ("behavior_specifications", "source_item_ref"): "targetable",
    ("behavior_specifications", "result_item_ref"): "targetable",
    ("behavior_specifications", "observation_boundary_ref"): "observation_boundaries",
    ("behavior_specifications", "temporal_constraint_refs"): "temporal_constraints",
    ("behavior_specifications", "evidence_requirement_refs"): "evidence_requirements",
    ("behavior_specifications", "assertion_refs"): "assertions",
    ("behavior_specifications", "temporal_constraint_ref"): "temporal_constraints",
    ("behavior_specifications", "memory_reset_authority_ref"): "targetable",
    ("behavior_specifications", "controller_ref"): "agents",
    ("behavior_specifications", "control_authority_scope_refs"): _AUTHORITY_SCOPE,
    ("behavior_specifications", "control_evidence_refs"): "targetable",
    ("evidence_requirements", "source_refs"): _OBSERVATION_SUBJECT,
    ("evidence_requirements", "scope_refs"): _OBSERVATION_SUBJECT,
    ("evidence_requirements", "channel_refs"): "targetable",
    ("evidence_requirements", "trigger_ref"): "targetable",
    ("evidence_requirements", "boundary_ref"): "targetable",
    ("clocks", "time_domain_ref"): "time_domains",
    ("time_domain_mappings", "source_domain_ref"): "time_domains",
    ("time_domain_mappings", "target_domain_ref"): "time_domains",
    ("time_progression_policies", "clock_ref"): "clocks",
    ("temporal_constraints", "clock_ref"): "clocks",
    ("temporal_constraints", "subject_refs"): "declared",
    ("objectives", "assigned_participant"): "agents",
    ("objectives", "owner"): "entities",
    ("objectives", "actions"): "action_contracts",
    ("objectives", "targets"): _OBJECTIVE_SUBJECT,
    ("objectives", "depends_on"): "objectives",
    ("objectives", "assertions"): "assertions",
    ("injects", "from_entity"): "entities",
    ("injects", "to_entities"): "entities",
    ("workflows", "start"): "workflow_steps",
    ("workflows", "assertions"): "assertions",
    ("workflows", "procedure_ref"): "action_contracts",
    ("workflows", "scaffold_refs"): "observation_boundaries",
    ("workflows", "allowed_action_families"): "action_contracts",
    ("variation_points", "owner"): "targetable",
    ("variation_points", "reference"): "targetable",
    ("variation_points", "allowed_refs"): "targetable",
    ("variation_points", "point"): "variation_points",
    ("variation_points", "variable"): "variables",
}

SECTION_FIELD_COMPLETIONS = {
    "augmentation_scope": ("default", "scopes"),
    "realization": ("default", "scopes"),
    "nodes": (
        "type",
        "description",
        "os",
        "resources",
        "features",
        "conditions",
        "services",
        "roles",
        "endpoint_persona",
        "guest_wall_clock",
    ),
    "infrastructure": ("count", "links", "dependencies", "properties"),
    "features": ("type", "source", "version", "dependencies"),
    "conditions": ("proposition", "command", "interval", "source", "description"),
    "propositions": (
        "description",
        "subjects",
        "basis",
        "predicate",
        "quantifier",
        "threshold",
        "evidence_requirements",
    ),
    "assertions": ("description", "proposition", "role", "polarity"),
    "entities": ("name", "role", "facts", "entities"),
    "injects": ("source", "from_entity", "to_entities"),
    "events": ("assertions", "injects"),
    "scripts": ("start_time", "end_time", "speed", "events"),
    "stories": ("speed", "scripts"),
    "content": (
        "type",
        "target",
        "format",
        "source",
        "path",
        "items",
        "service_materialization",
    ),
    "accounts": (
        "username",
        "node",
        "password_strength",
        "auth_method",
        "credential_bindings",
        "spn",
        "domain_ref",
    ),
    "identity_domains": ("profile", "dns_name", "netbios_name", "authority_account_ref"),
    "identity_forests": ("root_domain_ref", "domain_refs"),
    "identity_facades": ("service_ref", "protocol"),
    "deployment_tenants": ("description",),
    "deployment_cells": ("tenant_ref", "node_refs", "cross_tenant_isolation"),
    "relationships": (
        "type",
        "participant",
        "source",
        "target",
        "properties",
        "domain_controller",
        "domain_join",
        "forest_trust",
        "identity_federation",
        "carrier_placement",
        "shared_service",
    ),
    "control_context_assets": (
        "asset_id",
        "asset_version",
        "kind",
        "content",
        "participant_addresses",
        "role_refs",
        "publication_authority_ref",
        "retention_policy_ref",
        "provenance_refs",
        "schema_version",
    ),
    "agents": (
        "control_context",
        "affiliations",
        "role",
        "actions",
        "starting_accounts",
        "starting_assertions",
        "initial_knowledge",
        "interactive_access",
    ),
    "behavior_specifications": (
        "control_context",
        "semantic_version",
        "lifecycle_state",
        "participant_refs",
        "participant_role_refs",
        "action_contract_refs",
        "observation_boundary_refs",
        "outcome_interpretation_rule_refs",
        "authority_scope_refs",
        "behavior_mode",
        "mixed_control",
        "realization_profile_ref",
        "backend_feature_support_refs",
        "evidence_contract_refs",
        "tool_affordances",
        "participant_inject_deliveries",
        "episode_policy",
        "extension_policy",
        "extensions",
    ),
    "evidence_requirements": (
        "source_refs",
        "source_class",
        "scope_refs",
        "scope",
        "window",
        "trigger_ref",
        "boundary_ref",
        "boundary_kind",
        "channel",
        "channel_refs",
        "artifact_role",
        "media_types",
        "sensitivity",
        "redaction",
        "integrity",
        "retention",
        "loss_disclosure",
    ),
    "time_domains": ("kind", "tick_period_seconds", "epoch", "visibility", "description"),
    "clocks": (
        "time_domain_ref",
        "authority_kind",
        "authority_ref",
        "monotonicity",
        "supports_pause",
        "supports_reset",
        "supports_jump",
        "description",
    ),
    "time_domain_mappings": (
        "source_domain_ref",
        "target_domain_ref",
        "mapping_kind",
        "scale",
        "offset_ticks",
        "description",
    ),
    "time_progression_policies": (
        "clock_ref",
        "advancement_mode",
        "pacing_ratio",
        "synchronization_mode",
        "step_ticks",
        "drift_bound_ticks",
        "reset_behavior",
        "replay_behavior",
        "description",
    ),
    "temporal_constraints": (
        "constraint_kind",
        "clock_ref",
        "subject_refs",
        "start",
        "end",
        "duration_ticks",
        "cadence_ticks",
        "description",
    ),
    "objectives": ("assigned_participant", "owner", "actions", "targets", "success", "window", "depends_on"),
    "workflows": ("start", "steps"),
    "variables": ("type", "default", "required", "allowed_values", "description"),
    "variation_points": (
        "kind",
        "target",
        "domain",
        "alternatives",
        "members",
        "minimum",
        "maximum",
        "precedence",
        "fixed_positions",
        "unit",
        "description",
    ),
}
