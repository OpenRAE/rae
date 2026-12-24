# Go build portability

This preflight covers [issue 2155](https://github.com/OpenRAE/rae/issues/2155) at `1af030e460`.
The product module in `implementations/go` must build for Linux, macOS and Windows.
Compilation gives no assurance about storage durability on a new host.
The [release profile](../../implementations/tooling/release/profile.json) and tooling host requirements stay unchanged.

## What the first compiler error hides

`processor/trial` imports `sdl`. Both `sdl` and `internal/sdl/authoring` import `sdl/module`.
The compiler stops there before it can check two runtime packages.

| Owner | Platform dependency | Boundary to preserve |
| --- | --- | --- |
| [SDL modules](issue-1785-sdl-operations-design.md) | Only `filelock_linux.go` defines `lockFile`. Windows also lacks `O_NOFOLLOW` in `filesystem.go`. | Keep local admission independent of writable storage. Refuse unavailable storage in `cacheRoot` before directory creation or registry traffic, and in `publishLayout` before output creation. |
| [Runtime archive](issue-1797-runtime-transport-api-proposal.md) | Windows lacks `O_NOFOLLOW` and `O_DIRECTORY` in `storage.go`. | Refuse unsupported storage in `Open` before creation. Keep private modes, exclusive staging, link publication, directory sync and exact readback. |
| [Runtime store](issue-1792-runtime-store-design.md) | Windows lacks the Unix owner, link and lock primitives in `sqlite_files.go`. Both new targets lack Linux `Renameat2` with `RENAME_NOREPLACE` in `sqlite_copy.go`. | Keep SQLite ownership and maintenance checks together. Restore calls `acquireLocal` directly. Refuse unsupported operations before writes. Keep memory and PostgreSQL available. Shared SQL code needs `defaultStoreTimeout` from `sqlite.go`. |

## How to contain platform differences

Keep the public interfaces and package dependencies in [the model](../../implementations/architecture.json).
[ADR-126](adrs/adr-126-go-architecture-model.md) checks imports across build constraints.
Run `archcheck -design` before any Go edits.

The full `archcheck` also requires a declared configuration to cover each production file.
Only `linux-amd64` is declared. A Windows-only file would fail this check.
Global configurations apply to both modules and every package's typed API.

Use the pattern in `implementations/tooling/go/internal/researchcapture/candidate_export.go` and its Linux companion.
Keep the default refusal in ordinary Go source. Bind the private operation once on supported hosts.
Keep each binding in its owning package. Never import tooling into the product.

Share compatible Unix operations with a `linux || darwin` constraint on a neutral filename.
The `_linux.go` suffix still excludes macOS even with that constraint.
Keep Linux-only publication primitives separate. A runtime condition cannot hide an undefined symbol from the compiler.

Use the same `lockFile` operation in `publishCache` and `publishLayout`.
Keep per-slot locks in `.locks` and `.raes-layout-locks`, respectively.
Use rooted opens, refuse links and special files, and check descriptor identity.
Preserve cancellation, the 30-second limit, contention retries and release on close.
Hold the lock through recovery, pruning and atomic pointer replacement in `installVersion`.

Neither a process mutex nor a stale lock file gives this protection.
Never replace an exclusive rename with a check followed by an overwriting rename.
Never set missing security flags to zero or skip directory sync to accept a write.

Keep `DecodePolicy`, `DecodeLockfile`, registry authorization, signature checks and archive limits on their existing paths.
Compose the copied `Bundle.Sources()`. Never reopen `RootPath()` as trusted input.
Leave `value` and `value_from` checks in `contract/admission/sdl_environment.go`.
Build settings grant no authority to read host secrets or expand scenario variables.

Keep signing keys and bearer tokens out of command arguments, environment variables, logs and errors.
Use `base/fault` through `operational`, `archiveFailure` and `errUnavailableStore` for unavailable operations.
Preserve cancellation causes and the distinction between damaged evidence and host failure.
Leave logging to the existing host boundary and `internal/base/logrecord`.

## Required build checks

Use the required `go-architecture` job in [canonical verification](../../.github/workflows/canonical-verification.yml).
Keep the unconditional `go build ./...` for both modules in the `go` job, and the locked Linux toolchain.
[The inventory check](../../tools/check_go_module_inventory.py) requires each module once and checks steps that use `${{ matrix.path }}`.
Use a separate step with `go -C implementations/go build ./...`.
Check that each target includes both `./sdl` and `./processor/trial` even if build constraints change.

Keep the target pairs in one fixed list. Linux already builds on amd64.
Use `darwin/arm64` and `windows/amd64` for the additional builds.
Scope `GOOS`, `GOARCH` and `CGO_ENABLED=0` to each invocation. Fail the job on any error.

Keep native tests, tooling and the pinned external consumer on their existing paths.
Some tests call `syscall.Mkfifo`. A product build excludes those test files.
Check the workflow with `test_issue_1858_go_inventory.py` and `test_release_workflows.py`.
Check storage refusals for side effects and value-free errors alongside the existing concurrency and recovery cases.
