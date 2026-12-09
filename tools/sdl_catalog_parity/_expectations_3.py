"""Reference-edge expectations, part 3 (split from one registry literal)."""

from __future__ import annotations

from tools.sdl_catalog_parity._expectations_cloud import CLOUD_RESOURCE_EXPECTATIONS
from tools.sdl_catalog_parity._paths import (
    DANGLING,
    DANGLING_CYCLIC,
    DANGLING_UNREACHABLE,
    NON_PRECONDITION_ROLE,
    ORDER_POINT_SCOPE,
    SEMANTIC,
    STRUCTURAL,
    VARIATION_MEMBERS,
    VARIATION_SCOPE,
    WRONG_SLOT_CANDIDATE,
)

_FATAL_DANGLING = "fatal dangling"

EXPECTATIONS_PART_3: dict[str, tuple[(str, str, str)]] = {
    **{
        source: (
            "assertions",
            SEMANTIC,
            "fatal unless observed positive postconditions cover each exact target",
        )
        for source in (
            "safe_state.default.assertion_refs[]",
            "safe_state.scopes[].state.assertion_refs[]",
        )
    },
    "execution_policy.default.clock_ref": ("clocks", SEMANTIC, _FATAL_DANGLING),
    "execution_policy.default.evidence_refs[]": (
        "evidence_requirements",
        SEMANTIC,
        _FATAL_DANGLING,
    ),
    "execution_policy.scopes[].policy.clock_ref": (
        "clocks",
        SEMANTIC,
        _FATAL_DANGLING,
    ),
    "execution_policy.scopes[].policy.evidence_refs[]": (
        "evidence_requirements",
        SEMANTIC,
        _FATAL_DANGLING,
    ),
    "evidence_requirements.*.source_refs[]": (
        "eligible:observation_subject",
        SEMANTIC,
        DANGLING,
    ),
    "evidence_requirements.*.scope_refs[]": (
        "eligible:observation_subject",
        SEMANTIC,
        DANGLING,
    ),
    "evidence_requirements.*.channel_refs[]": ("targetable", SEMANTIC, DANGLING),
    "evidence_requirements.*.trigger_ref": ("targetable", SEMANTIC, DANGLING),
    "evidence_requirements.*.boundary_ref": ("targetable", SEMANTIC, DANGLING),
    "clocks.*.time_domain_ref": ("time_domains", SEMANTIC, _FATAL_DANGLING),
    "nodes.*.guest_wall_clock.clock_ref": (
        "clocks",
        SEMANTIC,
        "fatal dangling or unavailable at boot",
    ),
    "nodes.*.guest_wall_clock.mapping_ref": (
        "time_domain_mappings",
        SEMANTIC,
        "fatal dangling, incompatible endpoints, or conflicting mappings for one clock",
    ),
    "time_domain_mappings.*.source_domain_ref": (
        "time_domains",
        SEMANTIC,
        "fatal dangling, duplicate, or cyclic mapping",
    ),
    "time_domain_mappings.*.target_domain_ref": (
        "time_domains",
        SEMANTIC,
        "fatal dangling, duplicate, or cyclic mapping",
    ),
    "time_progression_policies.*.clock_ref": (
        "clocks",
        SEMANTIC,
        "fatal dangling or incompatible reset/replay lifecycle",
    ),
    "temporal_constraints.*.clock_ref": ("clocks", SEMANTIC, _FATAL_DANGLING),
    "temporal_constraints.*.subject_refs[]": (
        "declared",
        SEMANTIC,
        "fatal dangling or ambiguous",
    ),
    "variation_points.*.target.variable": (
        "variables",
        SEMANTIC,
        "fatal dangling or wrong variable type",
    ),
    "variation_points.*.target.owner": (
        "targetable",
        SEMANTIC,
        "fatal dangling or wrong slot owner type",
    ),
    "variation_points.*.domain.allowed_refs[]": (
        "targetable",
        SEMANTIC,
        WRONG_SLOT_CANDIDATE,
    ),
    "variation_points.*.alternatives.*.reference": (
        "targetable",
        SEMANTIC,
        WRONG_SLOT_CANDIDATE,
    ),
    "variation_points.*.members.*.reference": (
        "targetable",
        SEMANTIC,
        WRONG_SLOT_CANDIDATE,
    ),
    "variation_points.*.alternatives.*.requires[].point": (
        "variation_points",
        SEMANTIC,
        DANGLING,
    ),
    "variation_points.*.alternatives.*.requires[].members[]": (
        VARIATION_MEMBERS,
        SEMANTIC,
        VARIATION_SCOPE,
    ),
    "variation_points.*.alternatives.*.excludes[].point": (
        "variation_points",
        SEMANTIC,
        DANGLING,
    ),
    "variation_points.*.alternatives.*.excludes[].members[]": (
        VARIATION_MEMBERS,
        SEMANTIC,
        VARIATION_SCOPE,
    ),
    "variation_points.*.members.*.requires[].point": (
        "variation_points",
        SEMANTIC,
        DANGLING,
    ),
    "variation_points.*.members.*.requires[].members[]": (
        VARIATION_MEMBERS,
        SEMANTIC,
        VARIATION_SCOPE,
    ),
    "variation_points.*.members.*.excludes[].point": (
        "variation_points",
        SEMANTIC,
        DANGLING,
    ),
    "variation_points.*.members.*.excludes[].members[]": (
        VARIATION_MEMBERS,
        SEMANTIC,
        VARIATION_SCOPE,
    ),
    "variation_points.*.precedence[].before": (
        VARIATION_MEMBERS,
        STRUCTURAL,
        ORDER_POINT_SCOPE,
    ),
    "variation_points.*.precedence[].after": (
        VARIATION_MEMBERS,
        STRUCTURAL,
        ORDER_POINT_SCOPE,
    ),
    "variation_points.*.fixed_positions.*.$key": (
        VARIATION_MEMBERS,
        STRUCTURAL,
        ORDER_POINT_SCOPE,
    ),
    "objectives.*.assigned_participant": ("agents", SEMANTIC, DANGLING),
    "objectives.*.owner": ("entities", SEMANTIC, DANGLING),
    "objectives.*.actions[]": (
        "action_contracts",
        SEMANTIC,
        "fatal undeclared contract or outside assigned participant actions",
    ),
    "objectives.*.targets[]": ("eligible:objective_subject", SEMANTIC, DANGLING),
    "objectives.*.success.assertions[]": (
        "assertions",
        SEMANTIC,
        "fatal dangling, ambiguous, or precondition role",
    ),
    "objectives.*.depends_on[]": ("objectives", SEMANTIC, DANGLING_CYCLIC),
    "objectives.*.window.stories[]": ("stories", SEMANTIC, DANGLING),
    "objectives.*.window.scripts[]": (
        "scripts",
        SEMANTIC,
        "fatal dangling or outside referenced stories",
    ),
    "objectives.*.window.events[]": (
        "events",
        SEMANTIC,
        "fatal dangling or outside referenced scripts",
    ),
    "objectives.*.window.workflows[]": ("workflows", SEMANTIC, DANGLING),
    "objectives.*.window.steps[]": (
        "workflow_steps",
        SEMANTIC,
        "fatal malformed, dangling, or outside referenced workflows",
    ),
    "workflows.*.start": ("workflow_steps", SEMANTIC, "fatal dangling step"),
    "workflows.*.steps.*.when.assertions[]": (
        "assertions",
        SEMANTIC,
        NON_PRECONDITION_ROLE,
    ),
    "workflows.*.steps.*.when.objectives[]": ("objectives", SEMANTIC, DANGLING),
    "workflows.*.steps.*.when.steps.*.step": (
        "workflow_steps",
        SEMANTIC,
        "fatal dangling, self-referential, non-executable, or unavailable before evaluation",
    ),
    "workflows.*.steps.*.cases.*.when.assertions[]": (
        "assertions",
        SEMANTIC,
        NON_PRECONDITION_ROLE,
    ),
    "workflows.*.steps.*.cases.*.when.objectives[]": (
        "objectives",
        SEMANTIC,
        DANGLING,
    ),
    "workflows.*.steps.*.cases.*.when.steps.*.step": (
        "workflow_steps",
        SEMANTIC,
        "fatal dangling, self-referential, non-executable, or unavailable before evaluation",
    ),
    "workflows.*.steps.*.objective": ("objectives", SEMANTIC, DANGLING),
    "workflows.*.steps.*.procedure_ref": (
        "action_contracts",
        SEMANTIC,
        "fatal dangling or non-procedure granularity",
    ),
    "workflows.*.steps.*.scaffold_refs[]": (
        "observation_boundaries",
        SEMANTIC,
        "fatal dangling or scaffold-incompatible boundary",
    ),
    "workflows.*.steps.*.allowed_action_families[]": (
        "action_contracts",
        SEMANTIC,
        "fatal dangling or non-aggregate granularity",
    ),
    "workflows.*.steps.*.next": ("workflow_steps", SEMANTIC, DANGLING_UNREACHABLE),
    "workflows.*.steps.*.on_success": (
        "workflow_steps",
        SEMANTIC,
        DANGLING_UNREACHABLE,
    ),
    "workflows.*.steps.*.on_failure": (
        "workflow_steps",
        SEMANTIC,
        DANGLING_UNREACHABLE,
    ),
    "workflows.*.steps.*.on_exhausted": (
        "workflow_steps",
        SEMANTIC,
        DANGLING_UNREACHABLE,
    ),
    "workflows.*.steps.*.then": ("workflow_steps", SEMANTIC, DANGLING_UNREACHABLE),
    "workflows.*.steps.*.else": ("workflow_steps", SEMANTIC, DANGLING_UNREACHABLE),
    "workflows.*.steps.*.cases.*.next": (
        "workflow_steps",
        SEMANTIC,
        DANGLING_UNREACHABLE,
    ),
    "workflows.*.steps.*.default": ("workflow_steps", SEMANTIC, DANGLING_UNREACHABLE),
    "workflows.*.steps.*.branches[]": (
        "workflow_steps",
        SEMANTIC,
        "fatal dangling or outside a closed parallel branch",
    ),
    "workflows.*.steps.*.join": (
        "workflow_steps",
        SEMANTIC,
        "fatal dangling, non-join, multiply owned, or outside branch closure",
    ),
    "workflows.*.steps.*.workflow": (
        "workflows",
        SEMANTIC,
        "fatal dangling or cyclic",
    ),
    "workflows.*.steps.*.compensate_with": (
        "workflows",
        SEMANTIC,
        "fatal dangling, cyclic, or invalid as a compensation target",
    ),
}

EXPECTATIONS_PART_3.update(CLOUD_RESOURCE_EXPECTATIONS)
