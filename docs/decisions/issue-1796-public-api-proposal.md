# Backend conformance API additions

Status: accepted. The user approved this proposal in Codex chat on 2026-12-13.
This proposal covers issue [#1796](https://github.com/OpenRAE/rae/issues/1796).
The source revision is `e10987428296472b747b48798721bcb1036f6cb8` on `go-cutover`.
The [architecture preflight](issue-1796-backend-conformance-preflight.md) records the source assessment and protection boundaries.

## Decision

Add public access to the existing portable conformance checks, reports and realization evidence checks.
Add a runtime-owned library for live backend probes.
Keep the existing three validation signatures and two modular evidence declarations.
Keep Python, published schemas, report fields and profile rules unchanged.

The [consumer API reference](issue-1825-public-go-api.md) fixes the current declarations.
It states: "The port issues must follow those contracts."
Those declarations provide no report carrier or live runner.
The proposed additions supply that missing boundary.
They do not replace the declared functions with a different finite suite.

## Portable owner

Expose the existing `internal/conformance` implementation at the public `conformance` path.
Move its package; do not copy its checks or create a second report implementation.
Update its existing Go imports and architecture commitments.
Its evidence subpackage retains its own responsibility.

The public package exposes the existing `Checker`, `Report`, `Case`, `Claim`, `Fixtures` and processor suite carriers.
It retains these existing operations:

```go
func NewChecker(version string) (*Checker, error)
func (c *Checker) CheckFixtures(selection Fixtures) (Report, error)
func (c *Checker) CheckContract(id string, data []byte, context any) ([]diagnostic.Diagnostic, error)
func (c *Checker) ValidateReport(report Report) error
func (c *Checker) EncodeReport(report Report) ([]byte, error)
```

The contract check retains the existing admission context semantics.
The `any` context is the existing contract admission boundary, not a harness interface.
Runtime collaborators use their specific existing interfaces.

Extend the existing case carrier with typed policy, mixed-backend and modular-control bindings.
Update its JSON projection and claim checks together.
Expose bounded claim construction through this same owner.

`Checker.ManifestDigest` reuses the existing normalized manifest projection.
`Checker.RelationProfile` returns the governed claim coordinates and content digest.
The runtime uses these methods without copying profile or serializer rules.
This keeps claim wording and evidence references consistent across runners.

Expose the existing realization records and evidence checks at `conformance/realization`.
This is a package move with matching import updates.
The runtime runner then uses the existing `Harness`, `Request` and `Evidence` types.
It reuses the existing operation, observation and transformation checks.
Neither portable package imports runtime.

## Runtime owner

Declare `runtime/conformance` in the existing runtime layer.
Add the runtime layer's dependency on portable conformance.
Record its runtime repository ownership for extraction through #1894.
This issue performs no repository transfer.

The proposed entry points are:

```go
func New(version string) (*Runner, error)
func (r *Runner) CheckTarget(ctx context.Context, target Target, options TargetOptions) (conformance.Report, error)
func (r *Runner) CheckModular(ctx context.Context, target Target, harness ModularHarness, selection ModularSelection) (conformance.Report, error)
func (r *Runner) CheckMixed(ctx context.Context, harness MixedHarness, cases []string) (conformance.Report, error)
func (r *Runner) CheckTemporal(ctx context.Context, target Target, request TemporalRequest) (conformance.Case, error)
```

`version` identifies the report producer.
`TargetOptions` selects the profile, corpus roots, reference scenario and optional family harnesses.
`ModularSelection` selects obligations and effect kinds.
`TemporalRequest` supplies the scenario, admitted stochastic controls and finite clock advances.
Typed declarations will fix all fields before the ADR-126 design check.

The [portable declarations](../../implementations/architecture-api/planned/rae/conformance.go.txt) fix the report and checker interfaces.
The [realization declarations](../../implementations/architecture-api/planned/rae/conformance/realization.go.txt) retain the existing evidence types.
The [runtime declarations](https://github.com/OpenRAE/sdl/blob/91c414c9f177ffdba01d92405f9248c0e2567ff7/implementations/architecture-api/planned/runtime/runtime/conformance.go.txt) fix each family input and harness.

`Target` supplies the manifest and typed component construction inputs:

```go
type Target struct {
    Name       string
    Manifest   backend.Manifest
    Components control.Components
    Providers  control.TargetOptions
}
```

Mixed configurations also supply `Components map[string]Target` for the installed component identities.
The runner rebuilds their admitted targets from these typed inputs.
This permits independent component-call counts without access to sealed runtime state.
The reusable-control intent builder takes `head *int64`, which preserves the contract's nullable history ordinal.

The runner instruments these inputs before `control.NewTargetWithOptions` admits the target.
It preserves each optional backend role and its method arguments.
It does not accept a replacement control plane or a harness-supplied call count.

Temporal requests can supply the governed realization envelope needed to plan their scenario.
The runner does not infer that envelope from a manifest identity.

Family harnesses supply typed inputs and independent observations.
They supply no verdict, provenance classification or measured runtime fact.
The runner constructs and drives the real control plane.
Each family keeps its own judgment rules.
Shared mechanics cover ordering, cancellation, failure isolation, closure and case projection.
No universal operation dispatcher, new workflow engine or provider registry is introduced.

## Authority and data flows

```mermaid
flowchart LR
    Host[Trusted embedding host] -->|explicit components and providers| Runner[Runtime conformance runner]
    Harness[Installed typed harness] -->|case inputs and independent observations| Runner
    Runner -->|instrumented components| Admission[Existing target and runtime admission]
    Admission -->|authorized operations| Runtime[Existing runtime control plane]
    Runtime -->|native invocations| Backend[Disposable backend]
    Runtime -->|atomic records and snapshots| Ledger[(Existing protected probe ledger)]
    Ledger -->|retained operation and evidence facts| Runner
    Runner -->|measured cases| Portable[Portable report and claim checks]
    Portable -->|validated report| Host
```

The host owns credentials, native setup and disposal.
A valid manifest or digest grants no execution authority.
The runner uses the existing identity, authority, store, lease and resolver contracts.
It does not weaken `control.New` or use private state to install probe preconditions.

Runtime closure and native cleanup remain separate facts.
An unresolved close retains the ledger and materialization archive for late publication.
Refusal cases must prove that prohibited backend calls and disclosures did not occur.
Errors, logs and reports use the existing value-free failure boundary.

## Compatibility and checks

`raes conformance backend` remains a fixture-only command.
Its existing Go parity runner continues to use `CheckFixtures`.
The command adapters retain their current owners and flags.
This proposal adds no executable, remote service, credential lookup or publication destination.

Before code, update the consumer declarations, dependency model, API commitments and architecture view.
Run `archcheck -design` on that model.
The model retains its 4 MiB limit and the 32 MiB external API read limit.
The existing profile and provider snapshots use the model's inline form.
The realization snapshot uses that form too.

This changes their storage location, not their typed declarations or checks.
Keep a source-case map for the scoped Python limits, checks and defect tests.
Use independent reference vectors and explicit local test selections.

CI runs the full, integration, coverage, mutation and fuzz suites.

The existing lessons guide remains the dated integration-finding convention.
No integration lesson is asserted by this design proposal.

The design follows [Effective Go](https://go.dev/doc/effective_go#interfaces_and_types) for interface composition.
It follows [Google Go best practices](https://google.github.io/styleguide/go/best-practices) for focused interfaces and test doubles.
The [W3C conformance guidance](https://www.w3.org/TR/qaframe-spec/) supports explicit claim scope and evidence limits.

<!-- go-api implementations/go/conformance 80342691ed4b92961f4b0e3b5299a3793f2136374900c156faa0297b66145593 -->

<!-- go-api implementations/go/conformance/realization 0496e19eb88f2155662ea75eb46bfe9a6557899fbb10db2829aefb443c6eba49 -->

<!-- go-api implementations/go/runtime/conformance 9b09c5ab4da3f15453a4e65562a3f2e4fbc5463b27f47d70db7599b43ce9b4b9 -->
