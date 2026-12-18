# Implementations

This reference identifies the implementation and artifact owners in this checkout.
The implementations consume `specs/` and `contracts/`.
They do not define normative meaning.

| Tree | Responsibility | Reader route |
| --- | --- | --- |
| `go/` | Prepared Go SDL, processor, contracts, backend interfaces, commands, and staged runtime | [Go implementation](go/README.md) |
| `tooling/go/` | Native verification, admission, governance, and development tools | [Native command reference](../docs/develop/native-verification.md) |
| `formal/participant_crossing/` | Model-check adapter and negative corpus | [Counterexample guide](formal/participant_crossing/README.md) |

Use the [contributor setup](../CONTRIBUTING.md#set-up-the-repository) and exact module locks.
Python remains the released behavior reference until #1804 removes its implementation and tooling.
Do not replace active gates before that point.

`OpenRAE/rae` retains language, processor, normative contracts, public modules, portable stubs, and `raes-mcp`.
`OpenRAE/runtime` receives the completed execution, HTTP, store, and worker implementation under #1894.
It becomes the sole publisher of the composed `raes` executable at #1804.
The [ownership plan](../docs/decisions/issue-1891-runtime-repository-boundary.md) governs that extraction.

Each concrete backend distribution owns native execution, credentials, rollback, and teardown.
A reference stub is not a production backend.
