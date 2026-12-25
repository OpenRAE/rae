# Go development-artifact admission design

Issue #2080 ports the development-artifact admission tools in [ADR-106](adrs/adr-106-developer-package-and-artifact-management.md) to Go.
The [preflight](issue-2080-development-artifact-admission-preflight.md) records the guardrails.
#1804 removed the Python tools, and the Python, uv and Temporal installers.
The Python comparisons below record how the port was qualified.
This design does not change a lock, a policy, a schema or a profile.

## Decisions from the maintainer

The maintainer made these decisions on 2026-12-06:

- The Go policy check omits the Python-closure checks. #1802 removes them at the cutover with no Go replacement.
  The Python gate continues to enforce them until then.
- The Go tools port the bootstrap operations, including the Go toolchain installation.
  CI and the development container keep the Python entry point; #1804 designs the first Python-free step.
- Defects that this port found in the Python tools are fixed in Go and in Python.

## Owners and public interfaces

All packages are in the tooling layer of the module `implementations/tooling/go`.
None of them is public.

| Package | Purpose | Public interface |
| --- | --- | --- |
| `governance` | The tooling-artifact policy check and exact artifact and host selection | `Check` with tool `tooling-artifact-policy`; `SelectArtifact`, `SelectHost` and `ToolingPolicyDigest` give reference output; `Bind`, `BindHost`, `LockedVersion`, `LockedVersions` and `ContainerHostProfiles` serve consumers |
| `acquire` | The maintained curl client and explicit local inputs | `Bytes`, `File`, `CheckTransfer`, `Request`, `Budget` |
| `archive` | Bounded admission of untrusted archives | `Extract`, `Tree`, `ManifestBytes`, `Describe`, `ParseManifest`, `CopyExact`, `DrainTrailer`, `Entry`, `Limits`, `Ceiling`, `Sink`, `Error` |
| `install` | Private verified installations | `Tool`, `Tree`, `RequireTree`, `Locked`, `TreeLegacy`, `RequirePrivateDirectory` |
| `devtool` | The reviewed command-line tools and their outcomes | `Ensure`, `Tools`, `HostPlatform`, `ScanOSV`, `ClassifyOSV` |
| `bootstrap` | Host profiles, bootstrap kits and the development container | `SetupPlan`, `Inspect`, `Fetch`, `InstallGo`, `GenericTools`, `ProofSupport`, `DevcontainerImage`, `PrepareContainer`, `DefaultKit` |
| `cmd/policycheck` | Command for the policy check and the selection modes | `--tool tooling-artifact-policy` |
| `cmd/devartifact` | Command for acquisition, installation and bootstrap operations | Subcommands with the reference arguments |

`governance` already owns the bounded repository readers, the Python-compatible JSON and YAML constructors and the offline schema compiler.
The policy check reuses them. It does not copy them.
The existing source-snapshot selector becomes the general selector.
The vocabulary path then uses the general selector, as the Python vocabulary tools do.

`acquire` takes the existing curl adapter and local-input reader out of `governance`.
`governance` imports `acquire` for the vocabulary path.
Installation code never imports a check, and the check never acquires or installs.

`Selection` and `HostSelection` have unexported fields.
Only the selection functions make them, after the full validation.
A caller cannot make a selection from untrusted JSON.
Their `MarshalJSON` methods give the reference bytes.
`Bind` and `BindHost` add the acquisition gate's closed checks: the exact platform string, strict manifest entries and one installed shape.
`install` reads a selection through its own small `Locked` interface.

## Compatibility

| Surface | Rule |
| --- | --- |
| Policy findings | Same rule identifiers, messages, paths, deduplication and order as the Python check, without the `tooling-python-` rules |
| Report output | Text lines `[rule] path: message` on stderr; `--json` gives the sorted, indented reference array on stdout; success is silent |
| Exit status | 0 for success, 1 for findings or a refusal, 2 for a usage error, 70 for a defect |
| Selection output | Compact JSON with sorted keys and ASCII escapes, as Python `json.dumps` writes it |
| Host policy digest | SHA-256 of the Python default `json.dumps` form with sorted keys |
| Installation identity | SHA-256 of the compact sorted ASCII form; the same paths as Python, so either implementation verifies the other's installation |
| Bootstrap and tool output | Same JSON keys and values, same refusal messages |

`base/canonjson.Sorted` gives the compact Python form.
A private formatter inserts the default Python separators outside strings.
Workflow YAML uses the existing PyYAML constructor with the tooling profile.
That profile refuses aliases, duplicate keys and failed scalar construction, and it keeps the YAML 1.1 `on` key.

The Go check omits these Python-specific rules:

- every `tooling-python-` rule, which checks the Python closures and the projection generator;
- `tooling-python-ad-hoc-tool`, which scans for `uv tool run`.

The parity tests remove those rules from the Python result before the comparison.

The Go tools are stricter than the reference in these places, and never weaker:

- A tooling authority with a nonstandard JSON number is a parse failure, as in the other schema checks.
- The curl version check accepts ASCII digits only.
- A group-writable directory is private only when the system account database, read through `getent`, shows no other member.
  A host without `getent` counts as another member.
- Kit directories are not group-writable, whatever the process umask is.
- An old GNU sparse tar member is always refused.
- Kit extraction resolves links before it checks confinement, so a link to the stage root cannot reach outside it.
- The single-file, kit and Temporal tar readers read the gzip stream to its end within a bound.
  They refuse a bad gzip footer or an oversized trailer.

## Security and failure boundaries

| Asset or threat | Boundary and control | Verification |
| --- | --- | --- |
| Substituted artifact bytes | The lock holds each SHA-256 and size; installation never accepts a new digest; raw, installed, tree and identity checks stay separate | Tamper tests for each carrier |
| Mutable or secret-bearing locators | Mutable selectors, user information, interpolation and secret query keys are findings or refusals; messages never contain the locator | Locator tests with no echo |
| Archive traversal and expansion | Portable relative paths only; no `.` or `..`; member, byte, depth and trailer limits; links only when confined. Kit and Temporal archives use the tree member and byte ceiling. Kit extraction writes through an `os.Root` handle on the stage | Archive limit and traversal tests; kit and Temporal limit tests |
| Hostile cache or private root | No-follow opens, descriptor identity checks, owner and mode checks, locks, private staging, durable publication and quarantine. A failed sync is an error, also on reuse | Root, lock, race, tamper and sync-failure tests |
| Shared or rebound kit namespace | Fetch and the kit installers require a private kit. Container setup requires a private kit parent. Both use the installation-root check. An archive is verified and read through one no-follow descriptor | Shared-kit and post-check replacement tests |
| Network transfer | Fixed `/usr/bin/curl` arguments, HTTPS only, closed stdin, minimal environment, size and time limits; no custom HTTP code | Argument, budget and exit-code tests; real-curl tests in CI |
| Partial download | Transfer to a private temporary file, then verify, then link into a new path | Crash-residue test |
| Kit replacement | A lock that the Go and Python setups share covers the whole rebuild. A previous kit without a live kit is restored before the cache lookup. The previous kit stays until the new kit is renamed. A failed rename restores it | Failure-injection and interrupted-swap tests |
| Path syntax in a lock version | The lock schema limits a version to one portable path component. The kit installers check each destination name. A legacy carrier path must stay in the checkout's tooling cache and outside the installation root | Schema parity, component and legacy-path tests |
| Special files as archive inputs | Archive inputs open without blocking, and only a regular descriptor of the reviewed size is read | FIFO tests without a writer |
| Partial uv install | Both uv clients and both destinations are checked before either moves; a failed move removes the client that moved | Occupied-destination and failed-move tests |
| Child process abuse | `prlimit` resource limits, a private regular output file, process-group reaping and a fixed environment | Decoder failure tests |
| Workflow credentials | Pinned actions, scoped permissions, no persisted checkout credentials, no `secrets: inherit`, admitted Go acquisition only | Workflow policy tests |
| Diagnostic disclosure | Fixed messages; no locator, environment, credential or raw child output | Message tests |

An unexpected error is a defect.
It gives a fixed message and exit status 70.
`base/fault` categories separate refusals from operational failures.

## Data flows

```mermaid
flowchart LR
    Repo[(Reviewed Git files: lock, policy, profiles, schemas, workflows)]
    Upstream[Upstream HTTPS release hosts]
    Local[Explicit local input]
    subgraph Check[Policy check - read only]
        Reader[Bounded readers]
        Eval[Policy evaluation]
    end
    subgraph Admission[Selection and installation]
        Select[Exact selection]
        Acquire[curl or local admission]
        Archive[Archive admission]
        Store[(Private installation store)]
        Kit[(Private bootstrap kit)]
    end
    Caller[Workflow, nox lane or developer]
    Repo -->|tracked bytes| Reader --> Eval -->|findings| Caller
    Repo -->|authorities| Select -->|validated selection| Acquire
    Upstream -->|bounded bytes| Acquire
    Local -->|no-follow bytes| Acquire
    Acquire -->|verified raw object| Archive -->|admitted entries| Store
    Acquire -->|verified raw archive| Kit
    Kit -->|verified descriptor| Archive -->|kit toolchains| Kit
    Store -->|verified executable path| Caller
    Kit -->|toolchain paths| Caller
```

The trust boundaries are the upstream hosts, the explicit local inputs and the caller's file system.
Only verified bytes cross into the store.
Only a verified path leaves it.

## Installation sequence

```mermaid
sequenceDiagram
    participant C as Caller
    participant S as Selection
    participant I as Installer
    participant A as Acquirer
    C->>S: artifact, version, platform, profile
    S-->>C: validated selection
    C->>I: selection and carrier
    I->>I: check private root and existing target
    alt verified target exists
        I-->>C: executable path
    else
        I->>I: take the identity lock
        I->>A: locked size and digest
        A-->>I: verified raw bytes
        I->>I: admit archive, stage, seal, rename, fsync
        I-->>C: executable path
    end
```

## Policy, architecture and decision records

- Policy as code: the lock schema limits an artifact version to one portable path component.
  No other policy data changes.
  The check evaluates the existing lock, admission policy, profiles, selector bindings and schemas.
- Architecture as code: the model declares the six new packages, the new `governance` imports and API, and each typed API.
  `archcheck -design` passed on the changed model before implementation.
  The tooling layer admits `golang.org/x/sys/unix` for directory-relative no-follow opens and native locks on Linux and macOS.
- Decision records: ADR-106 needs no amendment.
  Its decisions do not change; only the implementation language of the same controls changes.
- Qualification: `bootstrap-qualification.yml` builds the Go command with the Go toolchain that Python installs.
  It runs the Go operations in a separate checkout copy and compares their output with the Python output.
  The hosted parity job runs the Python and Go policy checks on the same fixture repositories.

## Python repairs

| Defect | Repair |
| --- | --- |
| `fetch-inputs` writes curl output to the final path | Transfer to a private temporary file, verify, then link into the new path |
| `fetch-inputs` uses the qualification wrapper, which reports a size refusal as passed | Use the plain transfer outcome |
| The kit swap can lose the previous kit after a failed rename, an interrupted swap or a concurrent setup | Restore the previous kit on failure. Restore a previous kit without a live kit before the cache lookup. Hold the kit lock that the Go setup shares for the whole rebuild |
| A failed uvx install leaves uv in the kit | Check both clients first and remove a moved client on failure |
| Kit operations trust a kit that another principal can change, and reopen an archive by path after its check | Require a private kit, or a private kit parent for container setup, and read the verified descriptor |
| A lock version with path syntax becomes a kit or legacy path | Limit the version in the lock schema, check each kit destination name, and keep a legacy carrier in the tooling cache |
| A stale FIFO in the kit cache blocks setup | Open archive inputs without blocking |
| `.` passes as an archive member path | Refuse `.` in both path checks |
| The host policy digest depends on the string hash order of each process | Sort the projected selection |

## Verification map

| Python reference tests | Go tests |
| --- | --- |
| `test_tooling_artifact_policy.py` | `governance` tooling policy cases and live parity, selection reference cases, `policycheck` tooling tests |
| `test_issue_1137_maintained_client_acquisition.py`, `test_issue_1221_vocabulary_maintained_client_acquisition.py` | `acquire` tests; `governance` acquisition tests |
| `test_issue_1217_bootstrap_profiles.py`, `test_issue_1220_isabelle_acquisition.py` (fetch and budgets) | `acquire` budget and exit tests; `bootstrap` probe, fetch and kit tests |
| `test_issue_1219_verified_tool_installation.py`, `test_vale_tool.py` | `install` tool tests; `archive` single-file tests; `devtool` tests |
| `test_issue_973_debian_tree.py` | `archive` tree, Debian and manifest tests; `install` tree tests |
| `test_issue_1238_development_container.py`, `test_issue_1678_sweep_t.py` (setup and installers) | `bootstrap` container, kit and generic-tool tests; `devartifact` command tests |
| `test_issue_1362` (Temporal input) | `bootstrap` Temporal tests |

The qualification workflow compares the Go output with the Python output on Linux x86-64, Linux arm64 and macOS arm64.
It covers the policy check, host selection, cold and warm generic-tool installation and the Go toolchain kit.

## Removal boundaries

#1802 removes the Python-closure checks.
#1804 removes the Python tools and switches the entry points.
This change removes no Python gate.
</content>
</invoke>

<!-- go-api implementations/tooling/go/acquire 66f2426885818c1479287b9af2402c46c4a6d2bfc2effd6033e93cd74a109c7f -->

<!-- go-api implementations/tooling/go/archive 7a1836057dfb9f86fef1b9722b7d8fcb5a37e323e6760f440c60f9fc02611184 -->

<!-- go-api implementations/tooling/go/install db4ae34fa14fbfc06c42853ef05685a0c5729610e57ea5bb631cce2a0fdf8d3d -->

<!-- go-api implementations/tooling/go/devtool f7b292d31f54087aaa2f6b9562f63e874d2ba82ed0045bf4f6733af4dbe5a3c7 -->

<!-- go-api implementations/tooling/go/bootstrap 7b6c2027eba6139f5528551c7d0100f53775f48abaef2af3d81ad144d166621b -->

<!-- go-api implementations/tooling/go/cmd/devartifact dd92019f9ac35814436893305a3163d7a7ce002936e9c6037a734e820cc1c2fa -->
