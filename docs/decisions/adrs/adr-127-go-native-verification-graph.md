# ADR-127: Go-native verification graph

## Status

accepted

## Date

2026-12-08

## Classification

Classification: FM0
Required artifacts: native verification tests and GitHub Actions CodeQL evidence.
Waivers: none

## Context

ADR-014 assigns the verification graph to nox.
The Go implementation needs native lanes for its modules and governance checks.
The nox graph stayed in use until the cutover in #1804.
This record had the number ADR-125 before issue #1804.

## Decision

The Go tooling module owns the native graph.
It declares one set of named lanes and stages.
Each run returns ordered stage results and preserves findings from the native policy checks.
Local lanes use Git changes and select exact tests.
CI runs complete verification, fuzzing, and mutation diagnostics.

The canonical gate requires Go regression replay in a separate job.
That job uses the verifier from the comparison base and isolates the test processes in a container.

Go CodeQL runs in a read-only GitHub Actions job.
A pinned bootstrap revision supplies the locked toolchain.
The build uses the exact event commit and verifies its checkout.
It builds both Go modules and saves the SARIF output as a run artifact.
The job fails when the output contains a finding.
It has no permission to publish results, because it builds candidate code.
The Code Scanning publisher for Actions and JavaScript keeps its build-free boundary.

This decision supersedes ADR-014 from the hard cutover in #1804.
Issue #1801 migrated the other verification entry points before that cutover.

## Consequences

The native graph can run without Python.
The Go architecture model supplies module identities.
The workflow supplies isolated test inputs.
The [verification graph design](../issue-2081-go-verification-graph-design.md) defines the lane and report interfaces.

## Amendments

| Date | Ref | Summary |
| --- | --- | --- |
| 2026-12-25 | #1804 | Accepted at the Go cutover. The Go CodeQL job now fails when its output contains a finding. |
