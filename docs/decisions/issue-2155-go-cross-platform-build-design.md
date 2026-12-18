# Portable Go builds

[Issue 2155](https://github.com/OpenRAE/rae/issues/2155) requires the product module to build for three systems.
The [preflight](issue-2155-go-cross-platform-build-preflight.md) records the affected code and the limits.

## Architecture

Three packages call file primitives that some systems do not have.
Each package keeps a private set of host primitives in ordinary Go source.
The default set refuses every operation.
A source file for a supported host binds the real primitives once, before callers run.
No public interface, package import or module dependency changes.

| Owner | Private interface | Host primitives |
| --- | --- | --- |
| `sdl/module` | `host` and `requireStorage` | Open without following a link. Try an exclusive kernel lock. |
| `runtime/archive` | `host` | Open without following a link. |
| `runtime/store` | `host` | Open without following a link. Try an exclusive kernel lock. Read the file owner and link count. Rename without replacement. |

| Operation | Linux | macOS | Windows |
| --- | --- | --- | --- |
| Build of all product packages | Yes | Yes | Yes |
| Local SDL admission and trial processing | Yes | Yes | Yes |
| Memory and PostgreSQL stores | Yes | Yes | Yes |
| Module cache and local OCI publication | Yes | Yes | Refused |
| Protected run archive | Yes | Yes | Refused |
| SQLite store and its `check` command | Yes | Yes | Refused |
| SQLite `backup` and `restore` commands | Yes | Refused | Refused |

A cell with "Yes" states that the code has the primitives.
CI tests native behavior on Linux only.
The release target stays Linux amd64.

Linux and macOS share `flock`, `O_NOFOLLOW` and file ownership data.
One source file with the `linux || darwin` constraint binds them in each package.
Linux alone supplies `renameat2` with `RENAME_NOREPLACE`.

After #1804, `sdl/module` stays in this repository and the runtime packages move to another repository.
A shared owner for these calls would need a new public package.
Each package thus keeps its own small binding and returns its own errors.

Windows has no `O_NOFOLLOW`, no owner identifier in its file data, and no permission bits for other users.
The storage controls need these facts, so Windows storage is refused.
[ADR-124](adrs/adr-124-go-architecture-model.md) also requires the declared Linux build to cover each production file.

## Failure behavior

Each refusal occurs before the operation creates a file or a directory.

- `cacheRoot` refuses before registry traffic.
- `publishLayout` refuses before it creates the output directory.
- `archive.Open` refuses before it creates the archive directory.
- `acquireLocal` refuses before it creates the store directory.
- `backup` and `restore` refuse before they open a store.

The errors keep the operational fault category of [ADR-116](adrs/adr-116-shared-exceptions-and-operational-logging.md).
Their text contains no path or host value.

## Security

The protected assets are the module cache, the run archive, the SQLite ledger and the CI verdict.

| Threat and boundary | Control | Verification |
| --- | --- | --- |
| A host without a primitive writes with a weaker control | The default primitives refuse. The entry check runs before the first write. | Refusal cases for each owner check the error and the absence of new files. |
| A link replaces a stored file | Open without following a link, then compare file identity. | Existing link, special file and replacement cases. |
| Two processes write one slot or ledger | Hold an exclusive kernel lock. | Existing concurrent writer and cancellation cases. |
| A copy overwrites a competing file | Rename without replacement, or refuse. | Existing destination race case and the new refusal case. |
| A later change breaks one target | The required `go-architecture` job builds three fixed targets. | Workflow test for the targets and the packages. |

A build gives no evidence of storage durability on macOS.
This risk remains until a native macOS test exists.

## Data flow

```mermaid
flowchart LR
    Caller[Product caller]
    Registry[Module registry]
    subgraph Process[Product process]
        Local[Local SDL admission and trials]
        Entry[Storage entry check]
        Owner[Module cache / archive / SQLite owner]
        Host[Host primitives]
    end
    subgraph Disk[Private host directory]
        Files[(Cache / archive / ledger files)]
    end
    Caller -->|SDL sources| Local
    Caller -->|Storage request| Entry
    Entry -->|Refusal without a write| Caller
    Entry -->|Admitted request| Owner
    Registry -->|Untrusted module bytes| Owner
    Owner -->|Open / lock / rename request| Host
    Host -->|Checked file operation| Files
```

## Build check

The required `go-architecture` job runs one more step for the product module.
This job starts first and has sufficient time. The product row of the `go` job has little time left.
It builds all packages for `linux/amd64`, `darwin/arm64` and `windows/amd64` with CGO disabled.
It also names `./sdl` and `./processor/trial`, so a build constraint cannot remove them without an error.
The step uses the locked Linux toolchain, and it has no secret.

ADR-123 and ADR-124 already govern the required Go gates and the architecture model.
This change needs no new decision record, schema or policy rule.

## References

- [Go build constraints](https://pkg.go.dev/cmd/go#hdr-Build_constraints)
- [Go `os.Root`](https://pkg.go.dev/os#Root)
- [Linux `rename(2)`](https://man7.org/linux/man-pages/man2/rename.2.html)
