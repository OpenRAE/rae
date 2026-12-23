"""OpenRAE SDL MCP Server - tools for understanding, authoring, and validating SDL scenarios.

Launch via:
    python -m raes_mcp
    # or
    raes-mcp
"""

from __future__ import annotations

from raes_contracts.operational_logging import run_application

from raes_mcp.stdio import StdioServer
from raes_mcp.tools.authoring import register as register_authoring_tools
from raes_mcp.tools.completeness import register as register_completeness_tools
from raes_mcp.tools.experiment_authoring import register as register_experiment_authoring_tools
from raes_mcp.tools.inspection import register as register_inspection_tools
from raes_mcp.tools.language_service import register as register_language_service_tools
from raes_mcp.tools.operations import register as register_operation_tools
from raes_mcp.tools.reference import register as register_reference_tools

_INSTRUCTIONS = """\
You are connected to the Open Reproducible Agentic Environments (OpenRAE)
authoring server. OpenRAE supports agentic environments; OpenRAE SDL is its authored scenario
language.

The SDL is a YAML-based language for specifying scenarios — \
who (entities, accounts, agents), what (nodes, features, \
content), when (scripts, stories, events), and declarative experiment \
semantics (objectives, scoring, conditions, relationships, workflows, \
variables).

Start with `raes_tool_surface` to understand the available tool families, \
then use `raes_agent_guidance` for scope boundaries, invariants, review \
priorities, and safe-operating expectations. Use `raes_intended_use_profiles` \
to select the claim scope and inspect current OpenRAE delivery blockers. Use \
`sdl_overview` to orient \
yourself. Use `sdl_section_reference` for any section you need to understand. \
Use `sdl_get_example` to see real-world annotated scenarios. Use \
`sdl_completions`, `sdl_references`, \
`sdl_format`, `sdl_diagnostics`, and `sdl_apply_edit` for language-service \
workflows. Use `sdl_validate`, `sdl_design_assessment`, `sdl_plan`, and \
`sdl_claims_assessment` to check SDL YAML and avoid overstating what a \
scenario or dry run can prove.

To author an *experiment* (the pre-run specification that binds a task to a \
run plan — selection policies, stochastic controls, episode controls, and replication — \
distinct from the archival run/study records), use `experiment_scaffold` to \
start, `experiment_get_example` to see a worked design, and `experiment_validate` \
to check it.\
"""


def create_server() -> StdioServer:
    """Build and return the configured MCP server instance."""
    mcp = StdioServer(
        name="raes",
        instructions=_INSTRUCTIONS,
    )
    register_reference_tools(mcp)
    register_completeness_tools(mcp)
    register_authoring_tools(mcp)
    register_experiment_authoring_tools(mcp)
    register_language_service_tools(mcp)
    register_inspection_tools(mcp)
    register_operation_tools(mcp)
    return mcp


def main() -> int:
    """Console-script entry point for the `raes-mcp` command.

    Logging is configured before StdioServer is constructed, so log records go to
    standard error with the value-free formatter and stdout carries only the
    MCP protocol.
    """
    return run_application(lambda: create_server().run())
