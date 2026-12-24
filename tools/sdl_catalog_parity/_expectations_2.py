"""Reference-edge expectations, part 2 (split from one registry literal)."""

from __future__ import annotations

from tools.sdl_catalog_parity._paths import (
    DANGLING,
    MIXED_CONTROL_IDS,
    NON_PRECONDITION_ROLE,
    SEMANTIC,
    STALE_LOCAL_REF,
    STRUCTURAL,
    STRUCTURAL_SEMANTIC,
    SWITCH_BACKED,
)

EXPECTATIONS_PART_2: dict[str, tuple[(str, str, str)]] = {
    **{
        f"{section}.*.control_context.*.declaration_ref": (
            "control_context_assets",
            "semantic validation and instantiation",
            "fatal missing, ambiguous, incompatible, stale, or competing selection",
        )
        for section in ("agents", "behavior_specifications")
    },
    "agents.*.affiliations[]": ("entities", SEMANTIC, DANGLING),
    "agents.*.actions[]": ("action_contracts", SEMANTIC, DANGLING),
    "agents.*.starting_accounts[]": ("accounts", SEMANTIC, DANGLING),
    "agents.*.interactive_access.*.target_ref": (
        "nodes",
        SEMANTIC,
        "fatal dangling, ambiguous, or non-compute target",
    ),
    "agents.*.interactive_access.*.account_ref": (
        "accounts",
        SEMANTIC,
        "fatal dangling, same-node mismatch, or outside participant starting accounts",
    ),
    "agents.*.starting_assertions[]": ("assertions", SEMANTIC, NON_PRECONDITION_ROLE),
    "agents.*.initial_knowledge.hosts[]": (
        "nodes",
        SEMANTIC,
        "fatal unless the target is a compute node",
    ),
    "agents.*.initial_knowledge.subnets[]": (
        "infrastructure",
        SEMANTIC,
        SWITCH_BACKED,
    ),
    "agents.*.initial_knowledge.services[]": (
        "derived:node_services",
        SEMANTIC,
        DANGLING,
    ),
    "agents.*.initial_knowledge.accounts[]": ("accounts", SEMANTIC, DANGLING),
    "agents.*.allowed_subnets[]": ("infrastructure", SEMANTIC, SWITCH_BACKED),
    "agents.*.authority_anchors[]": ("eligible:authority_anchor", SEMANTIC, DANGLING),
    "agents.*.operating_scope[]": (
        "derived:operating_scope",
        SEMANTIC,
        "fatal dangling or ambiguous outside compute nodes, switch-backed infrastructure, services, and content",
    ),
    "agents.*.observation_boundaries[]": (
        "observation_boundaries",
        SEMANTIC,
        DANGLING,
    ),
    "action_contracts.*.interactions.*.related_actions[]": (
        "action_contracts",
        SEMANTIC,
        DANGLING,
    ),
    "action_contracts.*.interactions.*.target": (
        "eligible:action_target",
        SEMANTIC,
        DANGLING,
    ),
    "action_contracts.*.interactions.*.shared_state_refs[]": (
        "eligible:shared_state",
        SEMANTIC,
        DANGLING,
    ),
    "action_contracts.*.effects.*.target_refs[]": (
        "eligible:action_target",
        SEMANTIC,
        "fatal dangling or ambiguous when it names a declaration; other refs are boundary information",
    ),
    "action_contracts.*.temporal_contracts.*.backend_disclosure_refs[]": (
        "derived:backend_timing_disclosures",
        STRUCTURAL,
        "fatal dangling local disclosure id",
    ),
    "action_contracts.*.backend_timing_disclosures.*.affected_temporal_ids[]": (
        "derived:temporal_contracts",
        STRUCTURAL,
        "fatal dangling local temporal id",
    ),
    "observation_boundaries.*.view_rules.*.information_ref": (
        "derived:boundary_information",
        SEMANTIC,
        "fatal outside declared boundary information",
    ),
    "observation_boundaries.*.view_rules.*.evidence_refs[]": (
        "derived:boundary_evidence",
        SEMANTIC,
        "fatal outside declared boundary evidence",
    ),
    "observation_boundaries.*.view_transitions.*.information_ref": (
        "derived:boundary_view_rules",
        SEMANTIC,
        "fatal without a matching view rule",
    ),
    "observation_boundaries.*.view_transitions.*.evidence_refs[]": (
        "derived:boundary_evidence",
        SEMANTIC,
        "fatal outside declared boundary evidence",
    ),
    "outcome_interpretation_rules.*.source_bindings.*.ref": (
        "action_contracts,objectives,workflows",
        SEMANTIC,
        "fatal dangling for sdl-bound layers",
    ),
    "outcome_interpretation_rules.*.target_bindings.*.ref": (
        "objectives,workflows",
        SEMANTIC,
        "fatal dangling for sdl-bound layers",
    ),
    "behavior_specifications.*.participant_refs[]": ("agents", SEMANTIC, DANGLING),
    "behavior_specifications.*.participant_role_refs[]": (
        "derived:agent_roles",
        SEMANTIC,
        "fatal unless bound by a referenced participant",
    ),
    "behavior_specifications.*.action_contract_refs[]": (
        "action_contracts",
        SEMANTIC,
        DANGLING,
    ),
    "behavior_specifications.*.observation_boundary_refs[]": (
        "observation_boundaries",
        SEMANTIC,
        DANGLING,
    ),
    "behavior_specifications.*.outcome_interpretation_rule_refs[]": (
        "outcome_interpretation_rules",
        SEMANTIC,
        DANGLING,
    ),
    "behavior_specifications.*.authority_scope_refs[]": (
        "eligible:authority_scope",
        SEMANTIC,
        DANGLING,
    ),
    "behavior_specifications.*.tool_affordances.*.tool_ref": (
        "content",
        SEMANTIC,
        "fatal dangling, ambiguous, or outside the `scenario-content` tools-and-artifacts reference model",
    ),
    "behavior_specifications.*.tool_affordances.*.action_contract_refs[]": (
        "action_contracts",
        SEMANTIC,
        "fatal dangling, outside the owning behavior specification, or outside a resolved participant",
    ),
    "behavior_specifications.*.tool_affordances.*.observation_boundary_refs[]": (
        "observation_boundaries",
        SEMANTIC,
        "fatal dangling, outside the owner/participant, or without explicit view classification",
    ),
    "behavior_specifications.*.tool_affordances.*.participant_refs[]": (
        "agents",
        SEMANTIC,
        "fatal dangling, outside the owning behavior specification, or an authored `__private` segment",
    ),
    "behavior_specifications.*.tool_affordances.*.participant_role_refs[]": (
        "derived:agent_roles",
        SEMANTIC,
        "fatal unless at least one participant has the role and every participant "
        "with the role is inside the owning behavior specification",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.participant_ref": (
        "agents",
        SEMANTIC,
        "fatal dangling or outside the owning behavior specification",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.inject_ref": (
        "injects",
        SEMANTIC,
        "fatal dangling or outside the anchored event occurrence",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.occurrence.event_ref": (
        "events",
        SEMANTIC,
        "fatal dangling or not containing the bound inject",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.occurrence.script_ref": (
        "scripts",
        SEMANTIC,
        "fatal dangling or not containing the anchored event",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.occurrence.story_ref": (
        "stories",
        SEMANTIC,
        "fatal dangling or not containing the anchored script",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.source_item_ref": (
        "targetable",
        SEMANTIC,
        DANGLING,
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.result_item_ref": (
        "targetable",
        SEMANTIC,
        "fatal dangling, ambiguous, hidden, or unclassified at the participant boundary",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.observation_boundary_ref": (
        "observation_boundaries",
        SEMANTIC,
        "fatal dangling or outside the owner/participant",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.temporal_constraint_refs[]": (
        "temporal_constraints",
        SEMANTIC,
        "fatal dangling or not binding this delivery declaration",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.evidence_requirement_refs[]": (
        "evidence_requirements",
        SEMANTIC,
        "fatal dangling or not binding this delivery declaration",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.control_transition_ref": (
        MIXED_CONTROL_IDS,
        STRUCTURAL_SEMANTIC,
        "fatal dangling, wrong-kind, or incomplete control agreement",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.controller_ref": (
        "agents",
        SEMANTIC,
        "fatal disagreement with the selected control-transition target controller",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.control_authority_scope_refs[]": (
        "eligible:authority_scope",
        SEMANTIC,
        "fatal dangling, ambiguous, or disagreement with the selected target-state scope",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.control_evidence_refs[]": (
        "targetable",
        SEMANTIC,
        "fatal dangling, control disagreement, or absent evidence-requirement coverage",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.control.permitted_transition_ref": (
        MIXED_CONTROL_IDS,
        SEMANTIC,
        "fatal dangling, wrong-kind, or cross-form binding",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.control.controller_ref": (
        "derived:source-state-controller",
        SEMANTIC,
        "fatal unless the permitted transition's source-state controller",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.control.authority_scope_refs[]": (
        "derived:source-state-scope",
        SEMANTIC,
        "fatal dangling, ambiguous, or widening the source-state scope",
    ),
    "behavior_specifications.*.participant_inject_deliveries.*.control.evidence_refs[]": (
        "targetable",
        SEMANTIC,
        "fatal outside the transition and source-state evidence, or absent evidence-requirement coverage",
    ),
    "behavior_specifications.*.behavior_mode": (
        "vocabulary:behavior_mode",
        STRUCTURAL,
        "fatal invalid vocabulary value",
    ),
    "behavior_specifications.*.mixed_control.participant_ref": (
        "agents",
        SEMANTIC,
        "fatal unless owned by the enclosing behavior specification",
    ),
    "behavior_specifications.*.mixed_control.controller_states.*.controller_ref": (
        "agents-or-self",
        SEMANTIC,
        "fatal operator/role/identity impersonation or dangling agent",
    ),
    "behavior_specifications.*.mixed_control.controller_states.*.authority_basis_refs[]": (
        "derived:controller_authority_anchors",
        SEMANTIC,
        "fatal dangling, ambiguous, or authority widening",
    ),
    "behavior_specifications.*.mixed_control.controller_states.*.scope_refs[]": (
        "derived:behavior-and-controller-scope",
        SEMANTIC,
        "fatal dangling, ambiguous, or scope widening",
    ),
    "behavior_specifications.*.mixed_control.controller_states.*.evidence_refs[]": (
        "declared",
        SEMANTIC,
        DANGLING,
    ),
    "behavior_specifications.*.mixed_control.transitions.*.from_state_ref": (
        MIXED_CONTROL_IDS,
        STRUCTURAL_SEMANTIC,
        STALE_LOCAL_REF,
    ),
    "behavior_specifications.*.mixed_control.transitions.*.to_state_ref": (
        MIXED_CONTROL_IDS,
        STRUCTURAL_SEMANTIC,
        STALE_LOCAL_REF,
    ),
    "behavior_specifications.*.mixed_control.transitions.*.proposal_ref": (
        MIXED_CONTROL_IDS,
        STRUCTURAL_SEMANTIC,
        STALE_LOCAL_REF,
    ),
    "behavior_specifications.*.mixed_control.transitions.*.evidence_refs[]": (
        "declared",
        SEMANTIC,
        "fatal dangling, ambiguous, or silent handoff",
    ),
    "behavior_specifications.*.mixed_control.transitions.*.completion_evidence_refs[]": (
        "declared",
        SEMANTIC,
        "fatal dangling, ambiguous, or silent handoff",
    ),
    "behavior_specifications.*.mixed_control.permitted_transitions.*.from_state_ref": (
        MIXED_CONTROL_IDS,
        STRUCTURAL_SEMANTIC,
        "fatal dangling local ref, revoked source, or disjoint window",
    ),
    "behavior_specifications.*.mixed_control.permitted_transitions.*.to_state_ref": (
        MIXED_CONTROL_IDS,
        STRUCTURAL_SEMANTIC,
        "fatal dangling local ref, revoked destination, disjoint window, or controller change outside a handoff",
    ),
    "behavior_specifications.*.mixed_control.permitted_transitions.*.evidence_refs[]": (
        "declared",
        SEMANTIC,
        DANGLING,
    ),
    "behavior_specifications.*.mixed_control.permitted_transitions.*.completion_evidence_refs[]": (
        "declared",
        STRUCTURAL_SEMANTIC,
        "fatal dangling, ambiguous, or absent on a handoff",
    ),
    "behavior_specifications.*.mixed_control.script_steps[].permitted_transition_ref": (
        MIXED_CONTROL_IDS,
        STRUCTURAL,
        "fatal dangling local ref",
    ),
    "behavior_specifications.*.mixed_control.script_steps[].target_step_ref": (
        MIXED_CONTROL_IDS,
        SEMANTIC,
        "fatal unless an earlier step produces exactly one eligible target",
    ),
    "behavior_specifications.*.realization_profile_ref": (
        "opaque:realization_profile",
        STRUCTURAL,
        "fatal invalid reference shape; resolution belongs to realization",
    ),
    "behavior_specifications.*.backend_feature_support_refs[]": (
        "registry:behavior_features",
        SEMANTIC,
        "fatal unsupported feature identifier",
    ),
    "behavior_specifications.*.evidence_contract_refs[]": (
        "contract:participant_evidence",
        SEMANTIC,
        "fatal unknown contract identifier",
    ),
}
