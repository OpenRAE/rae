# Agent guidance profile

OpenRAE exposes a machine-readable guidance profile for agents and operators. The
profile gives agents stable rule ids for scope boundaries, invariants, review
priorities, and safe-operating expectations.

The canonical artifact is
`specs/agent-guidance/agent-guidance.yaml`. The MCP tool
`raes_agent_guidance` returns that profile as JSON so an agent can consume it
without scraping prose.

The profile id is `raes-agent-guidance`; the MCP tool name is
`raes_agent_guidance`.

## What users get

Before this profile, agent guidance was split across repository instructions,
MCP tool descriptions, ADRs, policy files, and explanatory docs. An agent could read those sources. But it had no single structured payload that said which boundaries and review rules apply. These rules apply before an agent authors or operates against OpenRAE SDL.

With the guidance profile, users get:

- stable ids for scope and safety rules agents can cite in plans or reviews
- a shared contributor/operator vocabulary for what OpenRAE tools can and cannot
  do
- source references back to the docs, ADRs, policy files, and code that ground
  each rule
- an audience filter for contributor-focused and operator-focused guidance
- an explicit rule that valid SDL is only the valid-fragment completeness
  profile, not evidence of deployability or scientific adequacy

The profile is not a permission system and does not execute SDL. It is a
read-only guidance surface.

## Supported routes

The guidance tools work from an installed distribution and from a source checkout.
Both routes start the `raes-mcp` server. The guidance tools read files and do not write them.

| Route | Command | Source of the documents |
| --- | --- | --- |
| Installed | `raes-mcp` | Copies in the installed `openrae-sdl` distribution |
| Source checkout | `uv run --project implementations/python --frozen raes-mcp` | Files in the checkout that contains the running code |

To install a release, use the wheel URL in the
[release guide](../releasing.md#pinning-from-a-downstream-backend).
You can start the installed server from any directory.
It does not read documents from the current directory or from a repository above the installation.

The distribution includes the guidance profile, and the documents and examples that the reference tools return.
It does not include all the files that `source_refs` names.
Read those files at the tag of your release:

1. Get the installed version with `raes --version`.
2. Open `https://github.com/OpenRAE/sdl/blob/v<version>/<path>`. Replace `<path>` with the source reference.

If a tool cannot find one of its documents, it returns an error with this versioned URL.

## MCP tool

Call `raes_agent_guidance` after `raes_tool_surface` and before an agent starts
authoring, dry-run planning, or making claims about a scenario.

The tool accepts:

- `audience`: `all`, `contributor`, or `operator`

It returns JSON with:

- `scope_boundaries`
- `invariants`
- `review_priorities`
- `safe_operating_expectations`

Each entry has a stable `id`, an `audience`, a list of `surfaces`, a
`statement`, and `source_refs`.

Example response shape:

```json
{
  "status": "ok",
  "audience": "operator",
  "profile": "raes-agent-guidance",
  "version": 1,
  "requirement_refs": ["AUT-811"],
  "guidance": {
    "scope_boundaries": [
      {
        "id": "sdl-authoring-not-execution",
        "audience": ["contributor", "operator"],
        "surfaces": ["mcp", "sdl", "processor"],
        "statement": "...",
        "source_refs": ["..."]
      }
    ]
  }
}
```

## Operating loop

A conservative agent workflow is:

1. Call `raes_tool_surface` to discover the available tool families.
2. Call `raes_agent_guidance` for current boundaries and review priorities.
3. Call `raes_intended_use_profiles` to select the intended claim scope and
   inspect current OpenRAE delivery blockers.
4. Use `sdl_overview` and `sdl_section_reference` for SDL structure.
5. Use language-service tools for small edits and diagnostics.
6. Use `sdl_validate`, `sdl_design_assessment`, `sdl_plan`, and
   `sdl_claims_assessment` before returning claims about readiness,
   portability, execution, or evidence.

The guidance profile keeps the "what should I check?" part of that loop
machine-readable, while the existing SDL tools perform parsing, validation,
formatting, dry-run planning, and claim assessment.

## Validation

`tools/check_agent_guidance.py` validates the profile shape. The policy gate runs it through the nox policy graph. CI fails if the profile drops a required category or uses an unknown audience. CI also fails if the profile duplicates an id or omits source references.

This checker is structural. It does not prove every rule is complete. It keeps
the profile consumable and prevents prompt-only guidance drift.
