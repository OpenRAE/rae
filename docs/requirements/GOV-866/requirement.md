---
id: GOV-866
title: "RAES Project Identity Migration"
status: ACTIVE
type: CONSTRAINT
priority: MUST
created_at: 2026-07-24T19:02:16.997614Z
updated_at: 2026-07-25T16:23:46.815033Z
---

# GOV-866 — RAES Project Identity Migration

## Statement

Repository-owned current-state prose, public command surfaces, package distribution metadata, MCP tool surfaces, machine-readable guidance surfaces, and migration documentation shall use Reproducible Agentic Environments System (RAES) as the canonical project identity, and old retired-identity public command, MCP, package, and guidance aliases shall be removed rather than preserved. Retired-identity identifiers may remain only as documented source import paths, governed contract or schema identifiers, external workflow or service keys, historical records, or other surfaces whose owning migration is out of scope for issue 866.

## Rationale

Issue 866 is a hard-cutover project rename that needs a durable governance and traceability anchor so implementation files, removed public aliases, tests, and migration documentation can be reconciled under the repository policy gates.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `866` (Issue #866 RAES project identity migration)
- IMPLEMENTS → PULL_REQUEST `870` (PR #870 feat: cut over public surfaces to RAES)
- IMPLEMENTS → PULL_REQUEST `879` (PR #879 fix(release): publish package as raes)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-093-raes-rename-and-compatibility-boundaries.md` (ADR-093 RAES rename and compatibility boundaries)
- IMPLEMENTS → DOCUMENTATION `docs/migration/raes-rename.md` (RAES hard cutover migration map)
- IMPLEMENTS → CONFIG `release-please-config.json` (release-please package name set to raes)
- IMPLEMENTS → CONFIG `.github/workflows/release-please.yml` (release workflow validates raes wheel artifacts)
- IMPLEMENTS → SPEC `specs/agent-guidance/agent-guidance.yaml` (RAES canonical agent guidance profile id)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/guidance.go`
- TESTS → TEST `implementations/go/internal/adapter/mcp/server_test.go`
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-907-raes-env-packs-naming-preflight.md` (Issue 907 RAES ecosystem naming preflight)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/identity_manifest.go`
- IMPLEMENTS → POLICY `tools/policy/historical_identity_records.json` (Content-bound historical identity policy records)
