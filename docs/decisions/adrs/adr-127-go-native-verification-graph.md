# ADR-127: Go-native verification graph

## Status

proposed

## Date

2026-12-08

## Classification

Classification: FM0
Required artifacts: native verification tests and GitHub Actions CodeQL evidence.
Waivers: none

## Context

ADR-014 assigns the verification graph to nox.
The Go port needs native lanes for its modules and governance checks.
The current graph remains in use during the port.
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
The existing Code Scanning publisher keeps its build-free boundary.

This decision supersedes ADR-014 at the hard cutover in #1804.
Issue #1801 migrates the remaining verification entry points before that cutover.

## Consequences

The native graph can run without Python.
The Go architecture model supplies module identities.
The workflow supplies isolated test inputs.
The [verification graph design](../issue-2081-go-verification-graph-design.md) defines the lane and report interfaces.
