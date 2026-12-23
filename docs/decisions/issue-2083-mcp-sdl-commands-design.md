# Go MCP server and authoring commands

This design covers issue #2083 on `go-cutover`.
The [preflight](issue-2083-mcp-sdl-commands-preflight.md) records the retained behavior and its limits.
The [consumer API](issue-1825-public-go-api.md) fixes the command composition shape.
Python and the published schemas stay unchanged.

## Scope

The Go code supplies the `raes-mcp` server and these `raes` leaf commands:

| Group | Leaves |
| --- | --- |
| `sdl` | `format`, `resolve`, `verify-imports`, `publish` |
| `semantic` | `parse`, `validate`, `normalize`, `resolve`, `compile`, `transform`, `inspect`, `conformance` |
| `processor` | `manifest`, `plan`, `reconcile`, `satisfiability`, `exploit-path` |
| `conformance` | `processor` |

The runtime repository owns the composed `raes` binary, its root options, group help and `conformance backend` (#1797).

## Owners

| Package | Layer | Purpose |
| --- | --- | --- |
| `command/authoring` | adapter | Public composition records: `Streams`, `Command` and `Commands` |
| `internal/adapter/cli` | adapter | The leaf commands: argument binding, input reading, output and exit status |
| `internal/adapter/mcp` | adapter | The MCP tool registry, argument binding, result shape and stdio session |
| `cmd/raes-mcp` | command | The `raes-mcp` executable |
| `internal/app/processing` | app | Backend-manifest input, the processor manifest, plan inspection, the reconciliation report, analysis and the processor conformance suite |
| `internal/app/modules` | app | SDL formatting and the module resolve, verify and publish flows |
| `internal/base/release` | base | The release version that Release Please updates |

ADR-121 lets an adapter import only the app, contract and base layers.
The two new app packages give the leaves one service call each.
Existing owners keep their work:

- `internal/app/authoring` supplies each MCP tool text.
- `internal/app/semantic` supplies each `semantic` result and its status.
- `internal/sdl/authoring` formats source. `sdl/module` resolves, verifies and publishes modules.
- `sdl`, `processor` and `processor/planning` parse, compile and plan.
- `processor/analysis` runs satisfiability and exploit-path analysis and admits the solver.
- `internal/conformance` runs the processor suite and encodes its report.
- `base/fault` classifies failures. `internal/base/logrecord` makes log records value-free.

The plan, reconciliation and module flows move out of the parity runners into the app packages.
Those flows are application work, so an adapter must not hold them.
The adapters bind arguments, call one service and write its result.

## Decisions

### Libraries

The MCP adapter owns the stdio session with the standard library. Issue #1804 replaced the MCP Go SDK here.
The released server changed its wire rules after the first port, and the SDK cannot give those rules.

The session accepts protocol versions `2024-11-05`, `2025-03-26`, `2025-06-18` and `2025-11-25`.
It answers another requested version with `2025-11-25`.
It accepts `initialize`, `notifications/initialized`, `ping`, `tools/list` and `tools/call` only.
It answers each request in order before it reads the next frame, so it needs no cancellation message.
It refuses a frame with an integer of more than 4,300 digits, as the reference does.
Its error codes are `-32700`, `-32600`, `-32601`, `-32602` and `-32002`.

The [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) `v1.9.0` stays as an independent client in the tests.
`tools/parity_mcp_session.py` records the released session, and the adapter tests compare each response.
The adapter binds arguments itself, so the reference binding rules stay exact.
An unknown tool name gives a tool error result, as in the reference.

The command adapter uses [`spf13/pflag`](https://github.com/spf13/pflag) `v1.1.0`.
It supplies the GNU long-option grammar of the retained commands.
That grammar has options between operands, `--name=value`, repeated options and the `--` terminator.
The standard `flag` package stops at the first operand and accepts single-dash long options.
The architecture model lists both external paths for the adapter layer (ADR-125 section 8).

### Composition

`command/authoring.Commands` returns new records each time.
Each record has the leaf path, a summary and `Run`.
`Run` gets the leaf arguments and the streams, and returns the exit status.
It never calls `os.Exit` and never changes process state.
The host owns dispatch, root options, group help and the log handler.

`internal/adapter/cli.Leaves` takes a `Host`.
The host gives the working directory, the release version and the solver path.
`command/authoring` uses the process directory and `release.Version`.
The parity runner uses a temporary directory, so cases run in parallel.

### Solver path

The satisfiability leaf finds Z3 with the standard Go method.
It uses `RAES_Z3` when that variable is set, else `exec.LookPath("z3")`.
`analysis.OpenSolver` then checks the platform, size, digest and permissions.
A different executable fails that check and does not run.
CI keeps `RAES_TEST_Z3` for the parity and analysis tests.

### Release version

`internal/base/release.Version` returns the one Go release version.
A function keeps the version value out of the API snapshot.
Release Please updates it.
`processor/analysis` uses it in place of its own constant.

The leaves give it to `processor manifest`, `processor plan` and `conformance processor`.
The MCP server gives it to the reference manifests.
`serverInfo.version` has the separate MCP server version `1`.

### Source workspace

Each leaf opens the directory of its root source with `os.OpenRoot`.
The services read the root and its local imports only through that contained filesystem.
A local import cannot leave the directory through `..` or a symlink, as the reference bounds imports to the root's directory.
Reconcile opens one workspace for each version.
Source, lockfile and trust-policy reads stop one byte after the source limit, so the owner refuses an oversized input.

`sdl format` applies the limit to the text after newline normalization, as the reference does.
Normalization can make a source at most half as long, so `sdl format` reads twice the limit plus one byte.
A larger source stays over the limit after normalization, and the parser refuses it before a write.
The `semantic` leaves open the source at its first read, so the service refuses an unknown contract before it opens the source.

### Module cache

The leaves resolve OCI imports through `sdl/module` with an explicit registry.
The registry cache is in the user cache directory, `<user cache>/raes/module-cache`, as other Go tools keep theirs.
The reference kept the cache next to the source file.
The cache location is not machine-readable output.

The registry creates and opens the cache only at the first OCI resolution.
Local commands need no writable cache.
Without a user cache directory, the registry has no cache, and only an OCI import fails with `module-cache-unavailable`.
`modules.OpenRegistry` applies the `raes-trust.yaml` policy next to the root source when it exists.

### Shared report and parse owners

`internal/conformance.Checker.EncodeText` renders the human conformance report from the validated JSON projection.
`conformance backend` (#1797) uses the same renderer.
`sdl.ParseFileWithContext` and `sdl.ParseSourceWithContext` now return the public parse diagnostics, as `sdl.ParseWithContext` does.
A refusal line can then name each parse code and position.
`processor plan` and `processor reconcile` write each planner diagnostic with the reference members: `code`, `domain`, `address`, `message` and `severity`.

### Module signing

`sdl publish` gives the publisher a key only when the operator supplies `--private-key`.
`module.Registry.Publish` reads a nil key as no key and a non-nil key, also an empty one, as a supplied key.
A supplied key needs a signer, and an empty key is not a valid PEM key, as in the reference.

### MCP argument binding

The reference uses pydantic in lax mode.
The Go binder keeps these rules:

| Input | Result |
| --- | --- |
| Required property absent | `missing` |
| String property with a non-string value | `string_type` |
| Boolean property with `true` or `false` | the value |
| Boolean property with a number equal to 0 or 1 | the matching value |
| Boolean property with another whole number in the signed 64-bit range | `bool_parsing` |
| Boolean property with another number | `bool_type` |
| Boolean property with `0`, `1`, `f`, `t`, `n`, `y`, `no`, `on`, `off`, `yes`, `true` or `false` text, any case | the matching value |
| Boolean property with other text | `bool_parsing` |
| Boolean property with an object, array or null | `bool_type` |
| Absent optional property | the schema default |
| Unknown property | refused; with no field error, the text is `arguments do not match the tool input schema` |

The binder refuses a number of 2^64 or more from its exponent, before an integer conversion.

The error text is `Invalid arguments for tool <name>: <field>: expected <type> (<codes>)`.
Fields follow the schema order and join with `; `.
The text never holds a rejected value.

### Results and failures

A successful tool returns one text item and `isError: false`.
A tool error returns one text item and `isError: true`.
The server declares no output schema and returns no `structuredContent`.
An unexpected service failure returns `the tool failed with an internal error; the server log records the failure`.
The server then logs one value-free record on standard error.

A leaf maps an unexpected failure, a panic or a failed output write to exit status 70.
It logs one value-free record through `slog.Default`.
Expected refusals keep their reference status and one value-free standard-error line.

## Data flows

```mermaid
flowchart LR
    Client([MCP client]) -- JSON-RPC lines on stdin --> Session
    Session -- JSON-RPC lines on stdout --> Client
    subgraph MCP[raes-mcp process]
        Session[Stdio session] --> Bind[Argument binder]
        Bind --> Tools[Authoring service]
        Tools --> Resources[(Packaged resources)]
        Bind -. value-free records .-> Log[(stderr)]
    end
    Operator([Operator or host]) -- argv, stdin --> Leaf
    Leaf -- JSON or text on stdout --> Operator
    subgraph CLI[raes leaf]
        Leaf[Leaf adapter] --> Services[Semantic, plan, module, analysis and conformance services]
        Leaf -- contained reads --> Work[(Root source directory)]
        Services -- writes lockfile, layout, formatted source --> Work
        Services -- fetch --> Registry([OCI registry])
        Services -- verified descriptor --> Z3([Z3 process])
        Leaf -. value-free records .-> Err[(stderr)]
    end
```

Trust boundaries:

- The MCP client is untrusted. Tool input is text only. The server reads no files and starts no process.
- The command operator is trusted for the paths that it names. Authored content in those files is untrusted, and its local imports stay in the root directory.
- The OCI registry is untrusted. `sdl/module` verifies digests, signatures and trust policy.
- The Z3 executable is outside the process. `OpenSolver` admits it by digest.

## Sequence

```mermaid
sequenceDiagram
    participant C as Client
    participant S as Stdio session
    participant B as Binder
    participant A as Authoring service
    C->>S: tools/call name, arguments
    alt session not ready
        S-->>C: error -32002
    else unknown tool
        S-->>C: isError, Unknown tool
    else known tool
        S->>B: raw arguments
        alt arguments refused
            B-->>C: isError, argument error text
        else bound
            B->>A: typed call
            alt service error
                A-->>B: error
                B-->>C: isError, fixed internal text
            else text
                A-->>B: text
                B-->>C: text
            end
        end
    end
```

## Security controls

| Threat | Control | Verification |
| --- | --- | --- |
| Tool results disclose rejected argument values | The binder names the field, type and error code only | Argument-error tests with a sentinel value |
| Tool results disclose internal error text | Fixed internal text; one value-free log record | Boundary test with a failing service |
| Large requests exhaust memory | The MCP session ends after a frame of more than 1,000,000 bytes. The services keep the 64 KiB tool input limit and the `semantic` 8 MiB limit | Limit and frame tests |
| A local import reads outside the workspace | `os.OpenRoot` on the root source's directory; no `..` or symlink escape | Escaping-symlink test |
| Oversized workspace files exhaust memory | Bounded reads of sources, lockfiles and trust policies | Bounded-read tests |
| Protocol output is corrupted by logs | Logs go to standard error only | Stdio session test |
| A crafted manifest causes decoder exhaustion | `processing.LoadManifest` bounds bytes and depth before admission | Decoder-limit tests |
| Plan output discloses credentials | `admission.ValueFreeAccountPlacement` projects account placements | Plan-output test |
| Command errors disclose paths, URLs or authored text | Fixed refusal lines with the failure kind only | Refusal tests with a sentinel |
| A replaced solver executable runs | `OpenSolver` checks the digest on the open descriptor | Existing solver tests; lookup tests |
| Parallel commands share process state | Leaves take the directory from `Host` and change no process state | Parallel parity run |

Residual risks:

- Authored files that the operator names can be large. The services keep their existing input limits.
- `sdl publish` writes below the output directory that the operator names. `sdl/module` keeps the layout checks.

## Checks and supporting artifacts

| Artifact | Change |
| --- | --- |
| `implementations/architecture.json` | Adds the seven packages, the adapter external paths and the parity use of the adapter layer |
| `implementations/architecture-api/` | Adds the typed API of each new package |
| `docs/develop/go-architecture.md` | Regenerated current view |
| `release-please-config.json` | Moves the Go version file to `internal/base/release` |
| Policy as code | No change. The existing archcheck, depguard, OSV and regression gates cover the new code. |
| ADRs | No change. ADR-116, ADR-125 and ADR-126 already govern the decisions. |

The parity runners for the leaves and tools in scope call the adapters.
They keep only the projection that the recorder applied.
Adapter tests cover the stdio session, argument errors, the error boundary, the limits and each defect test in scope.

## API commitments

The model holds the intended API of each new package.

<!-- ste-disable STE-5.1 -->

<!-- go-api implementations/go/cmd/raes-mcp dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->
<!-- go-api implementations/go/internal/adapter/mcp 60b9f308c3dab83f06e956d15aa66129e488f9eeaeca927b3d22bdc3077b241b -->
<!-- go-api implementations/go/internal/app/modules fbe8fd1443c2dbce31d0dd6441bd65c7272def9bce24082befd248c4b3694e9e -->
<!-- go-api implementations/go/internal/app/processing 87524cb2355a3b26a8c211bb57aafd5f247d2b2e3866641a03e8e8dc1f2bb5fe -->
<!-- go-api implementations/go/internal/base/release adbe6d3a1c95ba2b694a48af41417a4abbfdb2ca3f3f96085599f1f9b79f01b6 -->

<!-- ste-enable STE-5.1 -->

## Sources and review

- [MCP specification 2025-11-25](https://modelcontextprotocol.io/specification/2025-11-25): lifecycle, tools and cancellation.
- [MCP Go SDK v1.9.0](https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk/mcp): the client of the session tests.
- [pflag v1.1.0](https://pkg.go.dev/github.com/spf13/pflag): GNU long-option parsing.
- [Go `os/exec`](https://pkg.go.dev/os/exec): `LookPath` and its current-directory rule.
- [Go `log/slog`](https://pkg.go.dev/log/slog): host-owned handlers and `slog.Default`.
- [Pydantic conversion table](https://docs.pydantic.dev/latest/concepts/conversion_table/): lax boolean rules.

The text uses ASD-STE100 rules and the project technical names.
