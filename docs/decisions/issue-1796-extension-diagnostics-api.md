# Issue 1796 extension diagnostic projection

Status: accepted. The user approved this API on 14 December 2026.

## Problem

The second review found that backend and realization-harness diagnostics can contain private values.
The runtime can retain these values in operation status. The conformance runner can include them in report output.
Escaping text does not remove private values.

The existing `contract/diagnostic` package owns the diagnostic carrier.
It has no shared function to convert untrusted diagnostics to fixed public records.
The API contract needs approval for a new public function.
See the [public API contract](issue-1825-public-go-api.md).

## Proposed addition

Add one function to the existing owner:

```go
func FromExtension(input Diagnostic) Diagnostic
```

The result has code `extension.diagnostic`, domain `extension`, address `/diagnostics` and message `An extension reported a diagnostic.`
Only `error`, `warning` and `info` are retained as severity values. An unknown or empty severity becomes `error`.
Every other input field is discarded, including source, pointers and range.
The input is unchanged. The function uses no external service or diagnostic registry.

Use this function when the runtime accepts a backend result.
Use it at the existing backend diagnostic boundary and when the runner accepts harness evidence.
Use it defensively for temporal diagnostics before report construction.
The operation status and both report encodings receive the projected records.
Trusted compiler and runner diagnostics keep their existing codes and locations.
No Python or published schema change is proposed.

## Verification

Use synthetic private-value sentinels in every diagnostic string field.
Check realization evidence, a successful temporal result with a warning, durable operation status and both report encodings.
Verify that warnings remain warnings and unsuccessful outcomes remain failures.
Update declarations, API snapshots, design commitments and the architecture view before production changes.
