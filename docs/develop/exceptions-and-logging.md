# Errors and operational logging

This page is the policy for errors and operational logs in the Go code of this repository.
[ADR-116](../decisions/adrs/adr-116-shared-exceptions-and-operational-logging.md) records the decision.
[ADR-125](../decisions/adrs/adr-125-go-engineering-standards.md) records the Go engineering standards.
The shared code is in two packages:

- `implementations/go/base/fault` defines the error categories.
- `implementations/go/internal/base/logrecord` makes log records value-free.

## Scope

The policy applies to the two Go modules, `implementations/go` and `implementations/tooling/go`.
It also applies to their tests.
Research captures and generated files are records, not source.

## Error categories

A classified error is a `fault.Error`.
It has one category, one stable code and an optional wrapped cause.
Its text contains the code and never the text of the cause.

| Category | Meaning | Usual handling |
| --- | --- | --- |
| `InvalidInput` | Input from outside the program does not satisfy a governed contract | Tell the caller what to correct |
| `Conflict` | The request conflicts with the current governed state | Refuse; the caller can try again after the state changes |
| `NotFound` | A named governed object does not exist for the caller | Tell the caller that the object is absent |
| `Authorization` | The caller does not have authority for the operation | Refuse without detail |
| `Operational` | A dependency, a tool, a host resource or a time budget failed | Report the failure; a later attempt can succeed |
| `EvidenceIntegrity` | Evidence does not replay against, or does not match, its governed input | Reject the evidence |

`fault.CategoryOf` finds the nearest classified error in an error chain.
A package can define its own error type when a handler needs more data.

## Return

**E1.** Return a classified error for a domain failure at a public boundary.
Correct code can reach a domain failure because of input, stored state or the environment.
The caller is expected to handle it.

**E2.** Use `panic` only when an internal invariant fails and only a defect can break it.
Never use `panic` for bad input.

**E3.** A constructor of a value checks its invariants and returns an error.
The methods of the value can then rely on the invariants.

**E4.** Return the error that a standard interface requires, for example `io.EOF` from a reader.

**E5.** Do not discard an error.
Check each type assertion.

**E6.** When you replace an error, wrap the cause with `%w` or give it to `fault.New`.
Callers can then use `errors.Is` and `errors.As`.
Do not wrap the cause when the caller must not depend on it.

**E7.** Write error text without values that the surface must not show.
Do not put secrets, credentials, tokens, raw request content or authored content in an error.

Identifiers that the surface already shows are permitted.
Put data that a handler needs in fields of the error type.
Two cases can give the text of a different error:

- A diagnostic for the author of a document can give the error text of a parser, decoder or schema validator for that document.
  The author already has the document.
- The output of a repository tool can give the error text of a parser, decoder, validator, subprocess, network client or the operating system.
  The developer who runs the tool controls the repository content and the tool environment.
  Do not put secrets, credentials or tokens in that output.

**E8.** Return a `diagnostic.Diagnostic` for an expected finding that the caller reports, for example a validation finding.
Return an error when the operation cannot produce its result.

**E9.** Change an error into a category at the boundary that owns the meaning.
Do not wrap the same failure again at each layer.

## Handle

**H1.** Handle an error immediately after the call that returns it.
Classify it with `errors.Is`, `errors.As` or `fault.CategoryOf`.
Never compare error text.

**H2.** Call `recover` only in one of these forms:

- **Boundary.** The outermost handler of a command, a request or a tool call. It writes the error output of the surface. It logs the failure one time.
- **Isolation.** The handler contains a failure of code that OpenRAE does not own, for example a resolver or a callback that a host installs. It changes the failure into a typed outcome or into a classified error. It keeps the type of the panic value and omits the value.

Use `defer` to release resources.

**H3.** Do not suppress an error silently.
A handler that continues after an unexpected failure logs that failure.
An expected outcome, such as an absent optional file, does not need a log record.

**H4.** Return `context.Canceled` and `context.DeadlineExceeded` so that `errors.Is` still finds them.
Do not change a cancellation into a domain failure.

## Log

**L1.** Library code logs with `log/slog` and does not configure logging.
It does not set the default logger, add handlers or set levels.

**L2.** An application configures logging one time, at its entry point.
It gives its handler to `logrecord.NewHandler` and uses the result.
A host that embeds OpenRAE owns its logging configuration.

**L3.** Log a failure one time, at the boundary that handles it.
Do not log an error and then return the same error.

**L4.** Use the error level for an unexpected failure.
Use the warning level for a handled condition that is not normal, for example a degraded operation.
Use the information level for normal lifecycle events and the debug level for diagnostic detail.

**L5.** Use a constant message with typed `slog.Attr` arguments.
Use only bounded arguments without secrets: event names, counts, type names and identifiers that the surface already shows.
Give an error to a record only through `logrecord.Describe`.

**L6.** Never log secrets, tokens, credentials or connection strings.
Never log raw payloads, authored scenario content, environment maps, command lines or the output of a child process.

**L7.** Logs are not command output.
A command writes its results and its errors for the user to the writers that its entry point supplies.
Log records go to standard error.
An output stream that carries a protocol, such as command JSON or MCP stdio, carries no log records.

**L8.** Operational logs are not evidence, audit records or participant observations ([ADR-066](../decisions/adrs/adr-066-observability-evidence-plane-separation.md)).

## Value-free records

`logrecord.NewHandler` changes each record before the host handler gets it:

- It replaces each error value with the description from `logrecord.Describe`. The description keeps the error types and the stable codes of `fault.Error`. It omits the text of foreign errors.
- It escapes control characters, bidirectional controls and line separators. This prevents log injection.
- It removes the source position of the record, because a host path can be private.
- It limits the length of the message and the depth and number of the attributes.

## Boundaries

| Surface | Domain failure | Unexpected failure |
| --- | --- | --- |
| `raes` command leaf | The leaf writes a message to standard error and exits with its documented status. A bad option exits with status 2. | The leaf logs a value-free record and exits with status 70. |
| `raes-mcp` server | The tool returns its error result. | The tool logs a value-free record and returns a fixed error result. The server exits with status 1 when it cannot continue. |
| Repository tool | The tool writes a message to standard error and exits with a status that is not zero. | The tool writes a message to standard error and exits with a status that is not zero. |

The [runtime repository](https://github.com/OpenRAE/runtime) owns the control-plane, backend and Temporal boundaries.

## Enforcement

golangci-lint applies these rules in CI with the configuration in `implementations/.golangci.yml`:

| Linters | Policy rules |
| --- | --- |
| `errcheck`, `forcetypeassert` | E5 |
| `errorlint`, `wrapverb` | E6, H1 |
| `depguard`, `sloglint` | L1, L5 |
| `forbidigo` | L7 |

Go tests check the categories, the value-free records and each boundary.

## Sources

- [Go blog: working with errors](https://go.dev/blog/go1.13-errors): wrapping, `errors.Is` and `errors.As`.
- [Google Go style decisions](https://google.github.io/styleguide/go/decisions): error strings, error flow and panics.
- [Google Go style best practices](https://google.github.io/styleguide/go/best-practices): error structure and logged errors.
- [Package slog](https://pkg.go.dev/log/slog): structured records and handlers.
- [MCP tools](https://modelcontextprotocol.io/specification/2025-06-18/server/tools): tool execution errors.
- [OWASP Logging Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Logging_Cheat_Sheet.html): data to exclude and log injection.
- [OWASP Error Handling Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Error_Handling_Cheat_Sheet.html): generic responses and server-side details.
