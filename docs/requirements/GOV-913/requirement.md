---
id: GOV-913
title: "Trust And Integrity Of Reusable Assets"
status: ACTIVE
type: NON_FUNCTIONAL
priority: MUST
wave: 3
created_at: 2026-04-03T07:58:36.322037Z
updated_at: 2026-10-21T00:00:00Z
---

# `GOV-913` — Trust and integrity of reusable assets

## Statement

The ecosystem shall support trust, authenticity and integrity policies for reusable assets. These assets include scenarios, modules, tasks, studies, behavior vocabularies and similar assets.

## Rationale

This requirement comes from the requirement inventory expansion. Reusable assets need clear trust and integrity rules. Without these rules, the meaning of an experiment can change when people reuse its assets.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `1237` (Issue-bound mixed-requirement delivery governance and tooling CLI regression repair)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/requirement_scope.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/requirement_context.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/requirement_workflow.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/verification/hygiene.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/verification/prose.go`
- IMPLEMENTS → CONFIG `.github/workflows/canonical-verification.yml` (Numeric issue branches retain requirement governance in detached verification)
- IMPLEMENTS → CONFIG `Makefile` (Policy delegates context resolution to the canonical gate)
- TESTS → TEST `implementations/tooling/go/governance/requirement_record_test.go`
- DOCUMENTS → DOCUMENTATION `docs/governance/requirement-scopes/README.md` (Closed issue-bound scope format and enforcement semantics)
- DOCUMENTS → DOCUMENTATION `docs/governance/requirement-scopes/1237.json` (Reviewed exact delivery assignments for issue 1237)

- IMPLEMENTS → SPEC `specs/supply-chain/reusable-asset-trust-integrity.md` (Reusable Asset Trust, Authenticity, and Integrity (normative spec))
- IMPLEMENTS → SPEC `contracts/schemas/asset-trust/reusable-asset-trust-policy-v1.json` (reusable-asset-trust-policy-v1 published schema)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-071-reusable-asset-trust-and-integrity-policy.md` (ADR-071: Reusable Asset Trust and Integrity Policy)
- IMPLEMENTS → GITHUB_ISSUE `115` (Trust & integrity of reusable assets (GOV-913))
- IMPLEMENTS → GITHUB_ISSUE `1098` (Upgrade vulnerable Click and cryptography locks and gate OSV findings)
- IMPLEMENTS → CONFIG `.github/workflows/ci.yml` (Required OSV dependency-vulnerability gate)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/devtool/devtool.go`
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1098-gov-913-supply-chain-security-preflight.md` (Dependency vulnerability and gating preflight)
- TESTS → TEST `implementations/tooling/go/internal/verification/remaining_test.go`
- DOCUMENTS → GITHUB_ISSUE `1106` (Cached OSV-Scanner integrity validation)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1106-gov-913-osv-cache-integrity.md` (Repository pin and atomic cache decision)
- DOCUMENTS → GITHUB_ISSUE `1096` (OCI module-registry reliability remediation)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1096-oci-module-registry-reliability-remediation.md` (OCI module-registry reliability decision)
- IMPLEMENTS → GITHUB_ISSUE `1107` (Bound OCI archive parsing and make cache/layout publication gapless)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1107-oci-archive-cache-publication-preflight.md` (Verified-bundle cache admission, bounded archive trees, and durable versioned publication preflight)
- IMPLEMENTS → CODE_FILE `implementations/go/sdl/module/archive.go`
- IMPLEMENTS → CODE_FILE `implementations/go/sdl/module/publication.go`
- TESTS → TEST `implementations/go/internal/sdl/authoring/review_operations_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1216` (Reviewed development artifact locks and policy)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-106-developer-package-and-artifact-management.md` (Accepted development package and artifact architecture)
- IMPLEMENTS → ADR `docs/decisions/adrs/adr-107-artifact-promotion-and-release-admission.md` (Accepted artifact promotion and release admission architecture)
- IMPLEMENTS → CONFIG `implementations/tooling/artifacts.lock.json` (Reviewed raw and installed artifact identities)
- IMPLEMENTS → CONFIG `implementations/tooling/profiles/development-profiles.json` (Supported development platforms and locator classes)
- IMPLEMENTS → CONFIG `implementations/tooling/admission-policy.json` (Artifact, source snapshot, action and OCI admission policy)
- IMPLEMENTS → CONFIG `implementations/tooling/selector-bindings.json` (Literal selector authority bindings)
- IMPLEMENTS → GITHUB_ISSUE `1226` (Output-bound release SBOM and build provenance)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/release/command.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/release_workflows.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/release/admission.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/internal/release/verifier.go`
- IMPLEMENTS → CONFIG `.github/workflows/release-please.yml` (Evidence generation, protected signing, admission gate, and durable retention)
- IMPLEMENTS → CONFIG `implementations/tooling/admission-policy.json` (Approved release producer identities)
- TESTS → TEST `implementations/tooling/go/internal/release/admission_test.go`
- TESTS → TEST `implementations/tooling/go/internal/release/command_failures_test.go`
- TESTS → TEST `implementations/tooling/go/internal/release/command_test.go`
- TESTS → TEST `implementations/tooling/go/internal/release/verifier_test.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/tooling_selection.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/tooling_bind.go`
- IMPLEMENTS → DOCUMENTATION `docs/decisions/package-artifacts/operations.md` (T22 and T23 policy-gate evidence)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1216-development-artifact-lock-policy-preflight.md` (Artifact-lock implementation preflight)
- TESTS → TEST `implementations/tooling/go/governance/tooling_cases_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1217` (Qualify maintained bootstrap clients and host profiles)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1217-bootstrap-clients-host-profiles-preflight.md` (Bootstrap-client and host-profile qualification preflight)
- IMPLEMENTS → CONFIG `.github/workflows/bootstrap-qualification.yml` (Cross-platform bootstrap on each pull request into dev except release-bookkeeping-only changes, and manual development-image checks)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/bootstrap/probe.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/tooling_lock.go`
- IMPLEMENTS → CONFIG `implementations/tooling/profiles/development-profiles.json` (Host identities and capability prerequisites)
- IMPLEMENTS → CONFIG `implementations/tooling/schemas/profiles.schema.json` (Selected artifact, Python closure, and host-profile shapes)
- TESTS → TEST `implementations/tooling/go/bootstrap/bootstrap_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1218` (Lock Python tool, isolated-build, project, and smoke dependency closures)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1218-python-tool-build-smoke-closure-preflight.md` (Python dependency-closure architecture guardrails)
- IMPLEMENTS → GITHUB_ISSUE `839` (Admit third-party action inputs and finish Scorecard evidence)
- IMPLEMENTS → CONFIG `implementations/tooling/artifacts.lock.json` (Pinned Sonar scanner and Scorecard OCI payload identities)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/tooling_workflows.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/tooling_container.go`
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-839-action-input-admission-scorecard-preflight.md` (Action-input and Scorecard architecture guardrails)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-839-scorecard-evidence.md` (Live Scorecard evidence, service boundaries, and offline nonclaims)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/acquire/curl.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/repo_rego.go`
- TESTS → TEST `implementations/tooling/go/acquire/acquire_test.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/install/tool.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/install/root.go`
- TESTS → TEST `implementations/tooling/go/install/qualification_test.go`
- TESTS → TEST `implementations/tooling/go/install/install_test.go`
- IMPLEMENTS → GITHUB_ISSUE `1238` (Reproducible development container image)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1238-development-container-preflight.md` (Development-container authority, security, and platform guardrails)
- IMPLEMENTS → CONFIG `.devcontainer/Dockerfile` (Digest-pinned non-root image with normal signed native packages)
- IMPLEMENTS → CONFIG `.devcontainer/devcontainer.json` (Ready-on-open dev-container entry point)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/bootstrap/container.go`
- IMPLEMENTS → CONFIG `implementations/tooling/profiles/development-profiles.json` (x86_64 container host identity and locked base image)
- IMPLEMENTS → CONFIG `implementations/tooling/artifacts.lock.json` (Digest-pinned development base image)
- IMPLEMENTS → CONFIG `.github/workflows/bootstrap-qualification.yml` (Manual clean-image dev-container lifecycle smoke)
- IMPLEMENTS → CONFIG `tools/policy/requirement_order.yaml` (reusable-asset-integrity phase mapping)
- IMPLEMENTS → DOCUMENTATION `docs/explain/development-container.md` (Development container start, cache, update, and limitation guide)
- IMPLEMENTS → GITHUB_ISSUE `1277` (Verified and documented development-container entry points)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1277-dev-container-entry-points-preflight.md` (Entry-point claim, evidence, and reuse guardrails)
- IMPLEMENTS → GITHUB_ISSUE `1223` (Mirrored and pre-seeded digest-pinned release-test container input)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/issue-1223-oci-mirror-preseed-preflight.md` (OCI mirror, import, and concurrent-run guardrails)
- IMPLEMENTS → CONFIG `implementations/tooling/admission-policy.json` (Graph-bearing OCI admission policy `oci-graph-v1`)
- IMPLEMENTS → CONFIG `implementations/tooling/schemas/artifact-lock.schema.json` (Closed per-platform OCI index, manifest, config, layer, and uncompressed-layer record)
- IMPLEMENTS → CONFIG `implementations/tooling/artifacts.lock.json` (Reviewed multi-platform release-test image graph)
- IMPLEMENTS → CONFIG `implementations/tooling/selector-bindings.json` (Release-test image consumer binding and lock-anchored digest authority)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/governance/tooling_oci.go`
- IMPLEMENTS → DOCUMENTATION `docs/decisions/package-artifacts/operations.md` (Issue #1223 OCI mirror and pre-seed evidence)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/package-artifacts/inventory.md` (Locked I11 container input and disposable C04 layout carrier)
- IMPLEMENTS → DOCUMENTATION `docs/explain/releasing.md` (Exact-SHA verification, pinned real-container input, and exact-distribution release contract)
- TESTS → TEST `implementations/go/internal/sdl/authoring/instantiate_test.go`
- IMPLEMENTS → DOCUMENTATION `docs/research/specification-coverage/index.md` (Release 28.0.0 capture republished against the issue #1223 implementation digest)
- IMPLEMENTS → DOCUMENTATION `docs/research/formal-semantic-validation/index.md` (Release 29.0.0 retest republished against the issue #1223 implementation digest)
- TESTS → TEST `implementations/tooling/go/governance/specification_coverage_semantics_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_boundary_test.go`
- TESTS → TEST `implementations/tooling/go/governance/formal_validation_semantics_test.go`
- TESTS → TEST `implementations/go/processor/analysis/exploit_test.go`

- IMPLEMENTS → GITHUB_ISSUE `1313` (Connected single-maintainer tooling scope with retained trust boundaries)
- IMPLEMENTS → DOCUMENTATION `docs/decisions/package-artifacts/migration.md` (Current scope and dependency ownership)
- DOCUMENTS → DOCUMENTATION `docs/decisions/issue-1313-tooling-scope-preflight.md` (Selected-input and retained-integrity architecture guardrails)

- TESTS → TEST `implementations/tooling/go/install/qualification_proof_test.go`


- IMPLEMENTS → SPEC `specs/formal/participant-semantics/participant-opacity-proof-evidence.json` (Replayed proof evidence bound to the current selected-input and private installer sources)
- IMPLEMENTS → SPEC `contracts/schemas/associated-artifacts/associated-artifact-manifest-v1.json` (associated-artifact-manifest-v1 published schema)

- IMPLEMENTS → GITHUB_ISSUE `1370` (Hosted OSV prerequisite repair: lock MCP SDK 1.30.0 and exclude vulnerable 1.x and 2.x versions)
- TESTS → TEST `implementations/go/internal/adapter/mcp/server_test.go`


- IMPLEMENTS → GITHUB_ISSUE `OpenRAE/rae#973` (Admitted model checker and safe reusable evidence)
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/archive/deb.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/prooftool/mcrl2.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/prooftool/sandbox.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/prooftool/toolchain.go`
- IMPLEMENTS → CODE_FILE `implementations/tooling/go/cmd/prooftool/claims.go`
- TESTS → TEST `implementations/tooling/go/cmd/prooftool/host_test.go`
- TESTS → TEST `implementations/tooling/go/cmd/prooftool/mcrl2_test.go`
