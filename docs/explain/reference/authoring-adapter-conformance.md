# Authoring-adapter conformance

Use the published authoring vectors to compare two paths through an adapter.
A path can be a CLI, an MCP or agent tool, a graphical editor or a documentation workflow.
The reference runner tests the results that you submit.
It does not start those products or check who they are.

The normative contract is
[`specs/conformance/authoring-adapters.md`](../../../specs/conformance/authoring-adapters.md).
The vectors and their fixed expected results are in
`contracts/fixtures/authoring-adapters-v1/cases`.
The first profile covers strict SDL validation of one self-contained source.
It also covers declaration rename, with parse and rename refusals.
It does not cover:

- module composition
- materialized artifacts
- unstructured advice in prose
- pack operations
- runtime outcomes

The `rename-invalid-source` vector covers a refusal before the rename starts.
It needs structured parser diagnostics, but no transformation report.
A rename that fails after the source is accepted still needs provenance.

## Submit two results

1. Select a vector from `contracts/fixtures/authoring-adapters-v1/cases`.
2. Give its `input_source` and `operation` to both paths.
3. Make one `analysis.AuthoringOutput` for each result.
4. Put both outputs in an `analysis.AuthoringInput`.
5. Call `analysis.Analyze`.

Each output contains:

- the exact input
- the emitted SDL source, or `nil` for a refusal
- the structured diagnostics of the path
- the transformation report, when the operation makes one

`LeftPath` and `RightPath` are optional labels.

The runner parses the emitted source again and finds the artifact evidence itself.
Submit results that you captured at the boundary of your own adapter.
The fixed fixture remains the oracle. A local baseline does not replace it.

## Read the result

The report separates four relations: canonical artifact, diagnostic, provenance and semantic.
`left_matches_expected` and `right_matches_expected` check each path on its own.
A comparison conforms only when both paths match the vector.
All four relations must also be equivalent or not applicable.
This verdict is derived. Readers of the JSON apply the same rule to the published fields.

When both paths return artifacts, the result also has a semantic comparison.
Keep it with the report. Check its digest against `semantic_result_digest`.
It names the changed subjects and keeps uncertainty.
The canonical digest and the semantic comparison use different named projections.
Do not use one in place of the other.

These examples show the difference:

| Change | Result |
| --- | --- |
| An edit to a description | `artifact_relation: different` and `semantic_relation: equivalent` |
| A changed declaration | A semantic difference |
| A stale source digest in the transformation report | An invalid observation |
| A different derivation digest | A provenance difference, even if the artifact meaning is the same |
| Two identical wrong outputs | Each path fails its own check |

Diagnostic equality uses the code, domain or stage, severity and canonical address.
It includes the count of duplicates.
It does not use the message text or source ranges.
Keep the original diagnostics and transformation reports so that you can check their digests.
An invalid observation gives a fixed reason code.
The report never copies source text or exception details.

The result shows consistency for the exact vector and profile digests only.
It does not prove that adapters are equivalent in general.
It gives no proof of stronger validation, backend behavior or a complete user journey.
