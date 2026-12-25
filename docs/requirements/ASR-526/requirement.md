---
id: ASR-526
title: "Conformance And Support Reporting"
status: ACTIVE
type: FUNCTIONAL
priority: MUST
wave: 2
created_at: 2026-04-05T02:05:42.646645Z
updated_at: 2026-04-05T02:05:42.646645Z
---

# Conformance and support reporting

## Statement

The ecosystem shall provide machine-readable and human-readable conformance and support reports for processors and backends.
The reports shall expose the achieved conformance profile or level, passed and failed checks, and declared and observed unsupported or partially supported capabilities.
The reports shall expose the applicable validation basis and diagnostics sufficient to explain gaps or limitations.

## Rationale

People validating their own processors or backends need more than a binary pass/fail outcome. Honest portability requires reports that show what level was achieved, what was not supported, where support was partial or constrained, and what validation basis underlies the claim.

## Traceability

- IMPLEMENTS → GITHUB_ISSUE `222`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/text.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/processor.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/fixtures.go`
- IMPLEMENTS → CODE_FILE `implementations/go/conformance/contract.go`
- IMPLEMENTS → CODE_FILE `implementations/go/internal/adapter/cli/processor.go`
- IMPLEMENTS → DOCUMENTATION `docs/explain/reference/backend-conformance.md`
- IMPLEMENTS → CONFIG `tools/policy/requirement_order.yaml`
- TESTS → TEST `implementations/go/conformance/processor_test.go`
- TESTS → TEST `implementations/go/conformance/fixtures_test.go`
- TESTS → TEST `implementations/go/internal/adapter/cli/processor_test.go`
- TESTS → TEST `implementations/go/conformance/text_test.go`
- TESTS → TEST `implementations/go/conformance/contract_test.go`
- TESTS → TEST `implementations/go/internal/adapter/mcp/server_test.go`
