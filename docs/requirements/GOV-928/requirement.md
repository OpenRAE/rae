---
id: GOV-928
title: "Trusted Package Publishing"
status: ACTIVE
type: NON_FUNCTIONAL
priority: MUST
wave: 3
created_at: 2026-05-15T04:13:16.700063Z
updated_at: 2026-12-19T00:00:00Z
---

# GOV-928 trusted package publishing

## Statement

Package and registry uploads shall use short-lived, identity-bound credentials.
The release workflow shall use the registry's trusted publishing flow where supported.
It shall avoid long-lived release tokens where the registry supports that flow.

## Rationale

This requirement came from the old governance backlog. It was moved here before the old governance repo was deleted. Package publication is a supply-chain trust boundary. Its rules should be separate from the rules for the integrity of each built artifact.

## Traceability

- IMPLEMENTS → CODE_FILE `implementations/tooling/release-please/run.cjs` (Reads the full commit range for the version and notes of a release PR, #1841.)
- TESTS → TEST `implementations/tooling/release-please/run.test.cjs` (Tests old breaking commits, normal releases, and the refusal of a history with gaps.)

- IMPLEMENTS → CODE_FILE `.github/workflows/release-please.yml` (Checks the exact SHA, then publishes the GitHub Release.)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/release/admission.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/release/command.go`
- IMPLEMENTS → CODE_FILE `.github/workflows/canonical-verification.yml` (Checks one commit. It is read-only, and other workflows can call it.)
- TESTS → TEST `implementations/tooling/go/internal/release/command_failures_test.go`
- TESTS → TEST `implementations/tooling/go/internal/release/admission_test.go`
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1125-gov-928-exact-sha-release-verification-preflight.md` (Design and trust limits of the exact SHA check.)
- DOCUMENTS → DOCUMENTATION `docs/explain/releasing.md` (Guide for the release operator. It gives the limits of a manual recovery.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-684-public-release-acceptance-preflight.md` (Proof of the public publisher, release controls, and the plan to accept a release.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1227-release-publication-preflight.md` (Design to publish the tested files and to recover a partial release.)
- IMPLEMENTS → GITHUB_ISSUE `684` (Past work on automatic PyPI publishing.)
- IMPLEMENTS → GITHUB_ISSUE `1227` (Publish the tested files. Recover a partial release.)
- IMPLEMENTS → GITHUB_ISSUE `1125` (The repo checks the exact SHA of each release.)
- IMPLEMENTS → GITHUB_ISSUE `1110` (Admit a release only after real container tests on the exact SHA.)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1110-required-container-release-gate.md` (Design of the required real container gate and the limits of its proof.)
