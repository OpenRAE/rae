# Go cutover migration

## Before you start

Source: the `raes` Python distribution, RAES 11.0.2 or a later Python release.
Target: the Go release that issue #1804 delivers.

Milestone 74 replaces the Python implementation of RAES with a Go
implementation in one cutover. The cutover removes the `raes` Python
distribution. The same cutover moves the runtime to the `OpenRAE/runtime`
repository. The `python-distribution-go-cutover` record in
`specs/evolution/deprecation-records.yaml` is the deprecation notice.

## Preparation and launch order

1. Complete the Go port in `OpenRAE/sdl`, including guide migration #1803 and release tools #1802.
2. Extract the completed runtime under #1894.
3. Prepare runtime CI and releases under #1895 and the SDL-only repository under #1896.
4. Qualify an exact independently versioned SDL/runtime pair under #1897.
5. Activate the joint launch under #1804, remove Python and staged runtime source, and publish the prepared docs.
6. Remove the temporary parity harness later under #1872.

At step 5, activate the prepared SDL inputs together:

- Replace `implementations/go/go.mod` and `go.sum` with `sdl.mod` and `sdl.sum` from `implementations/tooling/release/sdl/`.
- Replace the release commands `build` and `verify` with `build-sdl` and `verify-sdl`. Add `--candidate-root "${GITHUB_WORKSPACE}/candidate"` to `verify-sdl`.
- Give each check in `implementations/tooling/release/sdl-checks.json` to its recorded owner.

The [SDL build design](../decisions/issue-1896-sdl-only-builds.md) gives the reasons.

The documentation work precedes extraction and pair qualification.
Use the tested `go-cutover` checkout until #1897 supplies the qualified release identities.
Do not invent a pair or use `@latest` in its place.

Start with [Go setup](../../CONTRIBUTING.md#set-up-the-repository), the [quickstart](../public/quickstart.md), and [Go libraries](../public/guides/go.md).
Use the [CLI guide](../public/guides/cli.md), [MCP guide](../public/guides/mcp.md), or [HTTP guide](../public/guides/control-plane.md) for another integration route.

## Versions

| Item | Version |
| --- | --- |
| First release that carries the notice | The first `raes` release after 11.0.2 that contains the record |
| Removal eligibility | One release carries the notice |
| First release without the Python distribution | The release that contains the cutover |

## Publishers after the cutover

| Repository | Publishes |
| --- | --- |
| `OpenRAE/runtime` | The `raes` executable and the control-plane HTTP API |
| `OpenRAE/sdl` | The `raes-mcp` server, the public Go modules, the RAES SDL, and the published contracts |

Each artifact has one publisher.

## Surfaces that stay

The Go release keeps these surfaces and their machine-readable behavior:

- the RAES SDL and the published contracts in `contracts/schemas/`;
- the `raes` command: its commands, flags, exit codes, and JSON output;
- the `raes-mcp` server: its tools and their payloads;
- the control-plane HTTP API: its routes, payloads, and status codes.

Diagnostic codes and their locations stay the same. Help text and other free
text can change.

## Python import API

The Python import API has no Python replacement. This includes each module of
the `raes` and `raes_*` packages, for example `raes.parse_sdl_file`. Code that
imports these packages must use the `raes` command, the `raes-mcp` server, or
the HTTP API. Go code can use the [public Go modules](../public/guides/go.md) that issue #1825 defines.

## Control-plane stores

The Go runtime does not read the control-plane stores that the Python runtime
wrote. A run in a store of the Python runtime does not continue under the Go
runtime.
