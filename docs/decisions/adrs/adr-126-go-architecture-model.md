# ADR-126: Go architecture model

## Status

accepted

## Date

2026-10-31

## Classification

Classification: FM0
Required artifacts: unit tests (`implementations/tooling/go/arch` and the command `implementations/tooling/go/cmd/archcheck`), CI lanes (`.github/workflows/canonical-verification.yml` job `go-architecture`)
Waivers: none

The decision sets the structure of the Go code and its checks. It adds no SDL,
contract, or runtime semantics.

## Context

Milestone 74 ports the codebase to Go. Issue #1775 requires one
machine-readable architecture model for the repository. Checks compiled from
the model must run on the whole repository, and each failure must state its fix.
Each change must also pass a check of its design against the model before code
exists.

ADR-036 gives each Python package one area. The Python packages do not keep
these boundaries: 703 import statements import 1,361 private names from other
modules. ADR-117 added ratchets with baselines for these problems. MOD-001
states its layering rules in Python terms.

The Go compiler enforces some structure. It rejects import cycles. It permits
an import of an `internal` package only from the tree of its parent directory.
Only exported identifiers are visible outside a package. The compiler does not
know layers, permitted dependencies, or the packages that a design declares.

## Decision

### 1. One model for the repository

`implementations/architecture.json` is the only architecture model, with the
schema `raes-go-architecture/v2`. All its directories are relative to the
repository root. The model declares these items:

| Item | Content |
| --- | --- |
| Module | The directory of a `go.mod` file and the module path that it states |
| Layer | A name, a directory, a description, the layers whose packages it may import (`uses`), and the permitted external import paths, each with a reason (`external`) |
| Package | A directory in its layer, a description, a `public` flag, first-party imports, owning design and exact typed API |
| Consumer API | A source-bound design, planned public package paths, repository owners, required identifiers, public dependencies, delivery issues, consumers and executable publishers |

A package can import a package of its own layer. It can also import a public
package of a layer that its layer uses. The `uses` relation has no cycle. An
external path permits the import paths below it.

Typed snapshots may use ordered `api_files` under `implementations/architecture-api/`.
Each file contains declarations for its build configuration.
Loading shares parsed fragments across packages before the same exact API comparison and design commitment.

A package cannot declare both `api_files` and an inline API.
Repository metadata has no custom byte, file-count, or nesting budgets.
CI job timeouts and runner capacity constrain checker execution.
Path confinement, strict parsing, source commitments, and exact type comparison remain mandatory.

### 2. Layers

The layers follow the contract families and the areas of ADR-036 and ADR-115.
They do not copy the Python package structure.

| Layer | Directory | Uses | Content |
| --- | --- | --- | --- |
| `base` | `implementations/go/internal/base` | none | Shared primitives: canonical JSON, digests, random streams, input limits, errors, logging, and the clock |
| `contract` | `implementations/go/internal/contract` | `base` | Bindings and validation of the published contracts, concept authority, vocabularies, and profiles |
| `sdl` | `implementations/go/internal/sdl` | `contract`, `base` | Source loading, the document model, semantic validation, instantiation, and composition |
| `processor` | `implementations/go/internal/processor` | `sdl`, `contract`, `base` | Compilation, planning, trial compilation, and the analysis services |
| `backend` | `implementations/go/internal/backend` | `contract`, `base` | The interfaces that the runtime needs from a backend, backend manifests, and the backend test doubles |
| `runtime` | `implementations/go/internal/runtime` | `backend`, `processor`, `sdl`, `contract`, `base` | The control plane, its stores, distributed execution, and participant control |
| `conformance` | `implementations/go/internal/conformance` | `runtime`, `backend`, `processor`, `sdl`, `contract`, `base` | Processor and backend conformance checks |
| `app` | `implementations/go/internal/app` | `conformance`, `runtime`, `backend`, `processor`, `sdl`, `contract`, `base` | Services that the command line, the MCP server, and the HTTP API share |
| `adapter` | `implementations/go/internal/adapter` | `app`, `runtime`, `contract`, `base` | Thin adapters for the `raes` command, the `raes-mcp` server, and the control-plane HTTP API |
| `command` | `implementations/go/cmd` | `adapter`, `base` | The main packages of the `raes` and `raes-mcp` binaries |
| `parity` | `implementations/go/internal/parity` | none | The checker of the Go implementation against the golden corpus of the Python implementation (issue #1778) |
| `tooling` | `implementations/tooling/go` | none | Development tools: the repository analyzers, the architecture check, and CI checks |

The private packages of the product layers are below `implementations/go/internal`.
Thus the compiler permits imports of them only from `implementations/go`.
A public consumer package is at its planned path in the product module, outside `internal`.
No layer uses `parity` or `tooling`.

### 3. Rules and their checks

Each rule has exactly one check. `archcheck` is the command in
`implementations/tooling/go/cmd/archcheck`. `go build` is the Go compiler,
which each build and test runs.

| Rule | Statement | Check |
| --- | --- | --- |
| ARCH-001 | The model declares each Go module of the repository once, with the directory and the module path of its `go.mod`. No `go.mod` states a `replace` directive. | `archcheck` |
| ARCH-002 | Each layer has a unique name, a directory, and a description. It uses only other declared layers, and the uses have no cycle. | `archcheck` |
| ARCH-003 | Each package has a unique directory in a declared module, and a description. The directory is in its layer, or it is the public path of a planned consumer package of its layer. | `archcheck` |
| ARCH-004 | Each import in the model names a declared package in the same layer, or a public package of a layer that the importer's layer uses. | `archcheck` |
| ARCH-005 | The model declares each Go package, and each declared package has code. | `archcheck` |
| ARCH-006 | The non-test files of each package import exactly the first-party packages that the model declares for it. | `archcheck` |
| ARCH-007 | The test files of each package import only first-party packages that ARCH-004 permits for it. | `archcheck` |
| ARCH-008 | Each external entry has a reason and is in use. A package imports an external path only when its layer lists it. | `archcheck` |
| ARCH-009 | This table states each rule that a check enforces, with that check. | `archcheck` |
| ARCH-010 | The declared package dependency graph has no cycle, including same-layer cycles. | `archcheck` |
| ARCH-011 | Only code in the tree of the parent of an `internal` directory imports the packages below it. | `go build` |
| ARCH-012 | Code outside a package uses only its exported identifiers. These identifiers are the public interface of the package. | `go build` |
| ARCH-013 | Every package has intended typed interfaces per build configuration and a matching owning-design commitment. Actual APIs match those interfaces. | `archcheck` |
| ARCH-014 | The current system view matches model components, dependencies and content-bound design evidence. | `archcheck` |
| ARCH-015 | Planned consumer packages need valid owners, public paths, identifiers and delivery commitments. Dependencies must obey layer rules and have no cycles. Each executable has one publisher. Implemented consumer packages must be public and match their declarations. SDL consumer packages and entrypoints cannot reach runtime code. Runtime code can use other layers only through implemented public SDL consumer packages, including in tests. | `archcheck` |

An external path is an import path outside the standard library and the
declared modules. A standard library path has no dot in its first element.

### 4. The check command

`archcheck` runs from the repository root. It reads the model and checks the
rules that need only the model: ARCH-001 to ARCH-004 and the entries of
ARCH-008. With `-design`, it also checks declared package cycles, API metadata, design commitments and current-view evidence. It needs no proposed product implementation. It type-checks planned declarations against the existing shared API owners without executing them.

Without `-design`, it also
checks the rule table of this ADR and the code. It reads the imports of each Go
file of each declared module with `go/build`, test files included. It ignores
build constraints, so the code of each platform and build tag meets the model.

Each finding names the rule and the location, and it states the change that
fixes it. For example:

```text
archcheck: ARCH-005 implementations/tooling/go/newtool: the model does not declare this package. Fix: declare the package, its layer, and its imports in the model through the design step.
```

The command exits with status 1 on a finding. The `go-architecture` job of the
canonical graph runs it, and the `gate` job requires that job.

### 5. The design step

Before a change writes Go code, it does these steps:

1. Declare each new or changed module, layer, package, import, and external
   entry in the model.
2. Record each package's intended typed API per declared build configuration.
   Link its owning design and record the API digest in that design.
3. Run `archcheck -design` on the changed model.

The change writes the code after the design check passes. In CI, `archcheck`
fails when the code and the model do not agree. Thus the model changes before
the code that needs the change. The plan rules in `.gc/plan-rules.md` require the
design check before implementation starts.

### 5.1 Typed interfaces and current system views

The [current overview](../../develop/go-architecture.md) distinguishes implemented and planned components.
Issue #1825 owns downstream consumer API design. Internal visibility does not grant downstream importability.

The model records explicit GOOS, GOARCH and tag configurations. Each package records `design` and `api`.
The API contains sorted standard Go type/object strings, exact constants, reachable private types and method sets.
The owning design commits to SHA-256 of encoding/json.Marshal bytes for the API map.
This encoding sorts keys and applies its default HTML escaping.
Private implementation changes do not update the interface.

`archcheck -api` prints actual interfaces for review; it never updates intent.
Uncovered production source files fail visibly.
API loading uses the admitted Go loader offline, with read-only module resolution and no proposed-code execution.

The model names the current `overview` and SHA-256 commitments for its evidence `sources`.
`archcheck -view` prints a deterministic component, ownership and dependency section.
The normal check and pre-code check reject stale generated content or changed evidence.
Rooted filesystem reads contain design and evidence references within the repository.
These checks prove artifact consistency, not semantic equivalence or human approval.

### 6. Dependencies

The model is the only list of permitted dependencies. ARCH-006 governs the
first-party imports, and ARCH-008 governs the external imports of each layer.
The golangci-lint `depguard` rule keeps only its denials of standard library
packages (ADR-125). ADR-106 governs the admission of module digests.

### 7. No baseline

The Go code starts with no findings. No check has a baseline or an allowlist.

## Alternatives considered

- **go-arch-lint.** Version 1.19.1 checks the dependencies between components,
  the vendor packages of each component, and the files that no component
  matches. Its `self-inspect` command validates the configuration. Components
  match packages by directory globs, so a new package or a new import between
  permitted components changes no model. Thus a design cannot record them
  before the code. It also has no package visibility, and its messages state no
  fix.
- **depguard rules for each layer.** depguard denies imports by file glob. It
  does not classify packages, record package imports, or report unused
  permissions.
- **Bazel visibility rules.** Bazel would replace the go command, the module
  files, and the CI lanes for the whole repository.

## Consequences

- Each new Go package or import needs a model change. The change shows the
  design in review before the code.
- A package that the model does not classify fails CI.
- The model lists each external dependency with its reason. depguard no longer
  holds an allow list.
- `archcheck` is a small program on the standard Go package loader. The
  repository maintains it and its tests.

## Repository ownership at the Go cutover

The [ownership map](../issue-1891-runtime-repository-boundary.md) fixes the planned repository boundary for the common #1804 Go launch.
The existing model still owns the current modules, packages, typed APIs and imports.
Layer descriptions name their next owners.
Source digests bind the split plan and its full source inventory to the current view.
Do not claim that an absent module or package has moved.
Keep schema version 2 and ARCH-001 through ARCH-014.

Runtime imports only released public SDL, processor, contract and backend APIs from `OpenRAE/rae`.
No `rae` product module or `raes-mcp` imports runtime.
Pure conformance and authoring services stay in `rae`.
Live conformance, execution services and HTTP belong to runtime.
Only runtime publishes the combined `raes` executable.

The [consumer API reference](../issue-1825-public-go-api.md) fixes the external packages and command composition for #1825.
#1892 makes the required primitive moves.
Go still checks `internal` visibility.
The model's `public` flag cannot grant an internal import to the other repository.

Keep current module paths unless a named split dependency requires a change.
Update this same model, API pins and views before moving code.
Do not add a second model or copy semantic code.

The `consumer_api` section records this plan in the same model.
It is required whenever the RAE product module is declared.
Small models without that product module can omit it.
It does not add absent code to the implemented `packages` inventory.
The original plan identified both owners.
The [SDL consumer boundary](#sdl-consumer-boundary-for-1897) limits the release contract to SDL.

Package paths are relative to the owning module and exclude `internal` and `cmd` segments.
`uses` names another planned public package as `owner:path`.
These edges record public type and composition dependencies; implemented internal edges still use the ordinary package graph.
`existing` identifies an implemented package that #1892 will relocate.
Its layer and complete expanded API digest must match `existing_api_sha256`.

`declarations` names a Go declaration file for each new interface, including extensions of an existing package.
`declarations_sha256` binds its exact content.
Files stay under `implementations/architecture-api/planned/`.
They fix types, fields, methods, callbacks and function signatures without product function bodies.
Go's type checker resolves their public imports against each other and the existing shared owners, offline.
Each required identifier must resolve in that typed surface.

`symbols`, `issues` and `consumers` state its required interface and delivery commitments.
`commands` assigns the sole publisher and public composition imports of each executable.
ARCH-015 checks this structure in design and normal checks.

ARCH-014 binds its complete content to the generated overview.
Future implementation issues implement these contracts and record matching actual typed API snapshots.
Compilation and real external-consumer checks still apply.

#1892 moved the nine `existing` packages to their public paths in the product module.
`existing` now names that public package; ARCH-015 requires the public path, issue 1892 and the current API digest.
Private helpers and `contract/corpus` stay below `internal`.
A package at the public path of a planned consumer package implements that package; ARCH-003 places it in the layer of the plan.
An existing package can implement its declared extensions one at a time.

For each build configuration, ARCH-015 compares each implemented extension with its declaration and keeps the others planned.
ARCH-015 also checks the implemented packages, the command entrypoints and their test files against the repository boundary.
A RAE consumer package or entrypoint must not reach runtime code through the model's import graph.
Runtime code and the runtime entrypoint can import another layer only through an implemented RAE consumer package.
Thus the extraction does not break on an `internal` import.

ARCH-001 refuses a `replace` directive, so released module metadata carries no development override.
An external consumer fixture in `implementations/go/testdata/consumer` resolves a pinned `rae` version with `GOWORK=off` and read-only module resolution.

## SDL consumer boundary for #1897

The SDL release has no control over the choice of a runtime.
Thus, `consumer_api` describes only the public SDL packages and `cmd/raes-mcp`.
ARCH-015 requires one `rae` owner for `github.com/OpenRAE/rae/implementations/go` in `OpenRAE/sdl`.
It rejects additional owners, commands, runtime paths and unresolved imports.
A symbolic `RUNTIME/` import cannot resolve to a supplier.
The delivery commitments can still identify runtime consumers.

The package inventory describes actual source until #1804.
The runtime layer, the product tree under `runtime/` and `cmd/raes` belong to execution.
This classification includes `runtime/httpapi`, `runtime/command` and `runtime/release`.
Their layers stay `adapter`, `adapter` and `base`, respectively.

ARCH-003 permits the existing public paths only in their declared layers.
The [extraction inventory](../issue-1891-runtime-extraction-inventory.json) supplies independent evidence of the original paths.
This separation keeps the reverse import checks in force without a second public module.
Go's `runtime` package and the SDL package `contract/runtime` stay available.

## Amendments

| Date | Commit/PR | Summary |
| --- | --- | --- |
| 2026-10-31 | #1778 | Section 2: the `parity` layer holds the checker of the Go implementation against the golden corpus. |
| 2026-11-02 | #1859 | Version 2 binds typed package interfaces to designs, checks package cycles before code, and verifies current system views. |
| 2026-11-03 | #1780 | Bounded API snapshot files retain exact generated binding declarations without enlarging the model bound. |
| 2026-11-04 | #1891 | Recorded the planned runtime repository owner and one-way public dependencies at the common Go cutover; preserved behavioral decisions. |
| 2026-11-05 | #1825 | Declared planned public consumer imports and command publishers in the existing model; added ARCH-015 and generated consumer views. |
| 2026-11-06 | #1892 | Moved the existing consumer packages to their public paths; ARCH-003 places them in their layers, ARCH-015 checks implemented boundaries and extensions, and ARCH-001 refuses `replace` directives. |
| 2026-11-24 | #2020 | Renumbered from ADR-122 to ADR-124 when the dev sync brought the released ADR-122; the decision is unchanged. |
| 2026-11-25 | #2020 | The shared API snapshot read budget is 32 MiB, because the generated binding declarations grew past 16 MiB. |
| 2026-12-17 | #1797 | Share snapshot declarations and parsed fragments. Remove custom metadata resource budgets in favor of CI execution limits. Keep runtime ownership separate from dependency layers. |
| 2026-12-23 | #1897 | `consumer_api` describes only the SDL packages and `raes-mcp`. ARCH-015 refuses a second owner and names no approved runtime. Package paths and layers identify the runtime code. |
| 2026-12-23 | #1804 | Renumbered from ADR-124 to ADR-126 because `dev` accepted another ADR-124; the decision is unchanged. |
