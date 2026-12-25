# Repository design tools

This page tells you how to run the repository design tools by hand.
The Ground Control server reads schema version 1 of `.ground-control.yaml`.
Schema version 1 has no design commands, so `/implement` does not run these tools.
The comments in `.ground-control.yaml` keep the same commands for a later schema version.

## Prerequisites

Use the pinned Go toolchain.
[CONTRIBUTING.md](../../CONTRIBUTING.md) tells you how to set up the checkout.
The tools need no credentials.

## Commands

Run each command from the repository root.
No command changes HEAD, the index, or the tracked and untracked working tree.

| Command | What it checks |
| --- | --- |
| `go -C implementations/go build ./...` | Each package of the product module compiles. |
| `go -C implementations/tooling/go build ./...` | Each package of the tooling module compiles. |
| `archcheck` | The source agrees with the [architecture model](go-architecture.md). |
| `archcheck -design` | The model agrees with the design documents before you change the source. |
| `archcheck -view` | Prints the architecture view that the model gives. |

Build `archcheck` outside the checkout, and run it with the pinned toolchain on `PATH`:

```sh
tools_dir="$(mktemp -d)"
go -C implementations/tooling/go build -o "$tools_dir/archcheck" ./cmd/archcheck
goroot="$(go -C implementations/tooling/go env GOROOT)"
PATH="$goroot/bin:$PATH" "$tools_dir/archcheck"
```

The full policy set and the full test suite run in CI.

## Acceptance adapter

The acceptance command in `.ground-control.yaml` reads one JSON object from stdin:

```json
{"test_file": "implementations/tooling/go/governance/boundary_test.go", "test_name": "TestExample"}
```

`test_file` is one of the test files that the command lists.
The command refuses all other files.
`test_name` is the exact name of a top-level Go test.

The command runs that test and writes one JSON object to stdout:

```json
{"test_name": "TestExample", "matches": 1, "status": "failed", "message": "want 2"}
```

| Status | Meaning |
| --- | --- |
| `failed` | The test ran and failed. |
| `passed` | The test ran and passed. |
| `broken` | No test has the exact name, the package did not compile, or the test did not finish. |

`matches` gives the number of tests that ran with the exact name.
The command exits nonzero for an invalid request.
