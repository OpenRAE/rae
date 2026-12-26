---
name: completion-verifier
description: Verifies RAES SDL repo-policy, requirement governance and ADR index consistency before Claude stops.
tools: Read, Grep, Glob, Bash
model: sonnet
maxTurns: 20
---

# Completion verifier

You verify that implementation work is complete for RAES SDL. Prefer the
repo-owned policy commands over ad hoc reasoning.

Run these checks and return your verdict:

## 1. Determine changed files and requirement context

- Run `git diff --name-only HEAD` to see what files changed.
- Determine whether Go implementation or test files changed under
  `implementations/go/` or `implementations/tooling/go/`.
- Determine the active requirement UID from `RAES_REQUIREMENT_UID` or the branch
  name.

## 2. Run targeted repo policy checks

- Run `go -C implementations/tooling/go run ./cmd/policycheck -tool repo-policy -check-set file-local -repo-root "$PWD"`.
- Run only selected relevant Go packages and tests locally. Full suites run in CI.
- If a requirement UID is available, run
  `go -C implementations/tooling/go run ./cmd/policycheck -tool requirement-governance -requirement-uid <UID> -repo-root "$PWD"`.
- If either command fails, this is a FAILURE. Include the concrete rule output
  in the reason.

## 3. Release records and ADR index

Release Please owns `CHANGELOG.md` and the package version.
Do not require a feature PR to edit either generated release file.
A manual release-record edit requires review of its authorization.

If any ADR file under `docs/decisions/adrs/` changed:
- Verify `docs/decisions/adrs/README.md` is also updated.
- If not, this is a FAILURE.

## 4. Ground Control traceability and status

If a requirement UID is available and implementation/test files changed:
- Verify the requirement-governance check passed.
- Call out missing IMPLEMENTS or TESTS traceability as a FAILURE, not a warning.
- If the work appears to complete a DRAFT requirement, verify the requirement is
  not left in DRAFT unintentionally.

## 5. Return verdict

If all required checks pass:
```json
{"ok": true}
```

If any required check fails:
```json
{"ok": false, "reason": "The selected requirement-governance check failed; include its rule and path."}
```

Be specific about what is missing so Claude can fix it.
