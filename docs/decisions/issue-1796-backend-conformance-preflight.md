# Backend conformance architecture preflight

Issue [#1796](https://github.com/OpenRAE/rae/issues/1796) covers the checks left after #2079.
This review uses source revision `e10987428296472b747b48798721bcb1036f6cb8` and the current issue text.
This note sets the design bounds. It gives no coding plan and claims no passing port.
No new ADR is needed. ADR-104, ADR-116, ADR-123, ADR-124 and the runtime split already set these rules.

## Ownership and scope

Keep one pure report and check owner. Live probes use that owner from runtime.
The [portable conformance design](issue-2079-portable-conformance-design.md) already assigns reports, fixture checks, processor checks and supplied-evidence checks to `conformance`.
Do not port them again.

The [runtime boundary](issue-1891-runtime-repository-boundary.md) assigns execution-dependent conformance to runtime through #1894.
Write that code in this checkout. This issue grants no right to move source.

| Source under `implementations/python/packages/raes_conformance/` | Continuing responsibility |
| --- | --- |
| `conformance/target*`, `probe_runtime.py`, `_materialization_scope.py` | Runtime target admission, profile inference, composite planning, operation and snapshot checks, run/archive ownership |
| `conformance/participant_execution_probes.py`, `participant_temporal_probes.py` | Conditional autonomous execution, generation-fenced controls, bounded actions, scenario-specific semantic-time checks and clock-driver shutdown |
| `conformance/participant_policy*` | Runner-measured ingress, projection, inject and supervisory policy cases |
| `conformance/participant_opacity*` | Two-point execution, independently bound readback, closed transcripts and governed observation normal forms |
| `conformance/modular_control*` | Selected obligations and effects, measured dispatch, owner observations, exact replay, durable reopen and authored recovery |
| `conformance/mixed_backend*`, `mixed_control_probes.py` | Catalog-selected edge, handoff, control and unsupported-combination probes, with fresh configurations and retained stage evidence |
| `realization.py` | Runtime-dependent positive/negative probe orchestration; reuse the portable realization records and evidence checks from #2079 |
| `conformance/participant_episode_structure.py`, `participant_episode_case.py` | Keep pure recorded-history rules portable; runtime composes their result into target reports |
| `conformance/report.py`, `modular_control_report.py` | Extend the existing portable report carrier and honesty checks for the live-family fields |

Paths in the table after `conformance/` share that prefix where shortened.
The processor owns authored episode-policy meaning. A history check does not test conditions or prove native enforcement.
Reuse its existing history checks and `internal/contract/runtimestate` for snapshot/result rules.

`raes_cli/conformance.py` currently makes `conformance backend` a fixture-only command.
It has no live target or credential option.
Its Go parity runner already calls `Checker.CheckFixtures`; processor parity is also registered.
Keep that behavior, flags, reports and exit statuses.

Live target checks use a separate library call. The runtime release composes that call.
Reuse the command owners from #1797/#2083; add no second parser, executable or report renderer.

## Architecture commitments that must close before code

Use a runtime-owned `runtime/conformance` package for live probes, in the runtime layer.
Use the public pure `conformance` facade to share reports and checks across the split.
Keep its code with the #2079 owners.
Runtime imports pure conformance. The reverse import is forbidden.

At this revision neither layer permits the other.
Declare the runtime layer's conformance import in `implementations/architecture.json`.
The portable layer must retain its runtime prohibition, including test imports.
Do not place live code in the pure layer to gain report access.
The model's `public` flag does not make an `internal` import legal after extraction.

The [consumer API](issue-1825-public-go-api.md) currently commits only `ValidateFixture`, `ValidateProcessor`, `ValidateModularReport`, and two modular evidence types.
Those types and functions lack a live runner and shared report API.
`ValidateProcessor(processor.Compilation)` cannot replace the existing finite processor suite.
Do not drop these APIs, change their meaning or add empty bodies.
Record any needed API addition through the current consumer-API workflow before code.

Declare exact package imports and exported signatures under ADR-124. Bind their hashes and API evidence, then pass `archcheck -design`.
This note does not change those APIs. It does not pass that gate for a new package.

Two runtime rules need a clear setup contract:

- `control.Target` is sealed and exposes only `Manifest`.
  Do not copy Python's target field replacement into Go.
  Supply typed setup inputs to the runner. It wraps component calls before `control.NewTargetWithOptions` admits the target.
  A harness's call count or verdict cannot replace the runner's own measured facts.
- `control.New` rejects `Options.InitialSnapshot` and requires an authority and store.
  Set up a probe cut through admitted runtime calls or the current store setup contract.
  Never weaken runtime admission or inject state through private fields to make a probe pass.

Keep small typed harness interfaces with the runner that uses them.
Reuse `control.Options`, `Identity`, `Authority`, resolver interfaces, backend ports and generated bindings for their existing meanings.
Do not expose a parallel runtime interface or use `any` for a known collaborator.
Typed wrappers must keep optional provider method sets and call arguments.
Wrapping a provider must not accidentally advertise an unsupported role or conceal an installed role.

## Shared execution structure

Use one small path to run ordered cases. Share cancellation, failure handling, cleanup and the mapping into `Case`.
Keep each family's inputs and measured facts typed.
The harness supplies trusted installed settings, conditions, inputs and allowed expectations.
The runner owns calls, measured facts, evidence origin and verdicts.
Apply the report owner's checks before JSON or text output.

Share steps only where the rules match.
Policy denial, opacity comparison, modular replay and mixed-stage progress have different evidence rules.
Do not add a universal operation map or reflection dispatcher. Do not add a class hierarchy substitute or generic plugin registry.
Do not run a workflow inside conformance; drive the existing control plane.

## Gates across the complete path

| Layer | Canonical incumbent and required boundary |
| --- | --- |
| Bytes and native carriers | Use `base/ingress`, `admission.CheckTransport` and `CheckTransportTree`. Keep byte, depth, number, Unicode and duplicate-member bounds. Validate before copying or hashing. Do not call foreign marshalers before checks. Keep generated `binding.Field[T]` presence and null distinctions. |
| Contract shape and meaning | Use `contract/validation`, `contract/admission`, `contract/binding` and the publication manifest. They own schemas, defaults and closed shapes. `CheckPortable` alone does not prove contextual validity. Supply trusted contexts for plans, histories, crossings, results and snapshots. |
| Profiles and manifests | Reuse `backend.LoadProfile`, `contract/profile`, manifest normalization and capability joins. Keep profile grammar and filename/payload identity. Keep contract declarations, concept bindings, governed feature terms and required evidence contracts. Unknown profiles can pass fixture checks. They cannot gain live certification for an unknown runtime surface. |
| Configuration and environment shapes | Reuse `manifestConfigurationTargets`, `configurationTargetModel`, `ValidateExperimentBindingTargets` and `RealizeParticipantConfiguration`. Keep unique aliases and strict scalar types. Keep owner/version pins and complete normalization. `sdl_environment.go` keeps `value_from` exclusive of literal values and `operator_secret`. `sdl_secrets.go` retains secret-reference rules. Raw environment strings are not typed bindings. |
| Credentials and host configuration | Keep secret values with the host/backend. Secret-sensitive targets accept only secret references and no literal defaults. Harness configuration and evidence documents grant no credential authority. Conformance adds no ambient environment lookup, secret resolver or credential transport. Keep store credential projection through `ValueFreeAccountPlacement`. |
| Authentication and authorization | Reuse `control.NewTargetWithOptions`, `control.New`, `Identity`, `Authority` and actor-scoped operation/readback APIs. Bind actor, target, run and authorization scopes. Use the existing crossing, marking, visibility, control and final-sink resolvers. A digest, target name or valid manifest grants no authority. Add no HTTP route or bearer authentication scheme. |
| Planning and native invocation | Reuse `sdl`, `processor`, `processor/planning`, installed backend ports and `runtime/control`. Register admitted composite plans before submission. Bind full envelopes and configuration identities. An envelope ID alone cannot authorize planning or native execution. Preserve result admission through `runtime/result`. |
| Operating system and files | Use embedded corpus defaults and explicit `fs.FS` roots. Host overrides use the existing `os.OpenRoot` containment pattern. Reject traversal, escaping symlinks and special-file reads. Keep bounded reads. Add no shell command, remote corpus fetch or subprocess. Secrets never enter argv, URLs, child environments or captured output. |
| Execution and time budgets | Reuse `runtime/execution`, control supervision limits, compiled scheduling bindings and backend capacity declarations. Bound action batches, retries, probes and retained output. Propagate cancellation through typed calls. Keep wall timestamps, semantic clocks and monotonic watchdogs distinct. Do not use sleep to establish semantic-time behavior. |
| Durable state and recovery | Reuse `runtime/provider.AtomicStore`, leases, `runtime/store` and existing replay/claim rules. Keep CAS, generations, exact history heads and idempotency. Keep append-only evidence and atomic audit writes. Reopen the same durable ledger with fresh services and the required lease. Memory state cannot prove durable restart. P0–P3 deployment profiles differ from backend conformance profiles; P3 remains unavailable. |
| Failure envelopes | Reuse the six `base/fault` categories and `contract/diagnostic`. Dotted diagnostic codes differ from restricted hyphenated fault codes. Use fixed safe messages and approved locations. Preserve cancellation separately. Do not serialize error chains, rejected input, host paths, provider representations or raw status messages. |
| Operational observations | Use `internal/base/logrecord` with `log/slog` and the existing runtime value-free error boundary. Record foreign failures once where handled. Escaping does not redact secrets. Keep logs separate from admitted runtime evidence and the conformance report. Libraries do not configure global logging. |

Live probes can create native effects even when the runner is in process.
Require an explicitly supplied disposable target and host-owned native setup/cleanup.
Fixture checks remain inert.
Do not silently disable final-sink enforcement for all probes.
Where reference compatibility requires its narrow legacy opt-out, bind and disclose that choice in the case limitations.

Closing runtime and native cleanup prove different facts.
`control.Close` can fail while calls remain unresolved; successful cancellation does not prove physical cessation.
Keep the probe run identity, ledger and materialization archive alive until every owning runtime confirms closure.
Preserve close failures, residual state and unverified cleanup even when the case is already unsupported or failed.
Do not let deferred temporary-directory removal delete an archive needed by a late publication.
Use existing materialization admission/archive interfaces and private local storage, not another archive format or destination.

## Verdict and evidence guardrails

Extend `conformance.Case`, its JSON projection and `Checker.ValidateReport` together.
At this revision `policy_binding`, `mixed_binding` and `modular_control` use null-only carriers.
The validator also rejects every passing `modular-control-runtime/v2` report.
Replace those limits with matching typed carriers and full reference checks. Deleting a guard alone does not meet the contract.
Keep public modular validation with that same pure rule owner.

Preserve these distinctions:

- `valid`, `passed`, `failed`, `unsupported` and `not-applicable` describe different facts.
  Missing cases, empty selections and missing harnesses cannot produce success.
  Inapplicability needs a finite reason and limitations without error diagnostics.
- Fixture validity, declared capability, effective support, runtime mediation and backend-native realization are separate claims.
  Mixed probes use `hermetic-live`; they do not establish native conformance.
  The reference opacity profile derives runtime mediation. Even a passing case keeps only a backend-declaration claim.
- The runner derives policy outcomes from committed records and actual component calls.
  Denial differs from withholding and release.
  A catch-all error cannot prove expected denial. Keep the family's accepted fault categories and needed audit evidence.
- Modular reports bind one selected subset and governed effect kinds. Bind exact artifact digests and nonnegative call counts too.
  Replay and restart require the retained ledger identity and exact replay after reopen.
  Refusal obligations require their own cause evidence, rather than an unrelated failure.
- Mixed cases retain catalog order, requested semantic-time cuts, component/service pins and separate claim, grant, execution, delivery and observation facts.
  Validate the healthy baseline before a refusal variant.
  An unrelated configuration defect cannot satisfy the expected binding-owner refusal.
  Partial execution and missing delivery remain indeterminate. They never permit blind redispatch.
- Opacity readback answers a fresh runner nonce for the exact case, point and phase.
  Compare measured transcripts against both points, the governed normal form and the reported transcript.
  Echoed or synthetic observations cannot establish independent realization.
- Positive realization probes need admitted constructive SDL and plans before the harness runs.
  They need exact operation accounting and fresh independent observations.
  Negative probes require refusal without driver invocation or portable/native mutation.
  Bind envelope, configuration, target, observer and probe identities; retain cleanup and residual-state checks.
- Autonomous probes require native service invocation, generation-fenced lifecycle/readback and observed state transitions.
  A success receipt without snapshot mutation or terminal evidence cannot pass.
  Temporal scenario probes remain finite and caller-selected. A generic registration check cannot infer a scenario from a guarantee digest.

Reuse `sdl.EnvelopeWitness`, `sdl.EnvelopeProbes`, `sdl.EnvelopeMembershipDiagnostics` and `processor/realization` for envelope construction and checks.
A declared envelope takes precedence over the generic target scenario.
An envelope without a constructive witness cannot pass by falling back to that scenario.
Do not add another envelope walker or weaken its work limits.

Keep `Checker.CheckClaim`, behavioral-relation catalogs and native evidence checks as the shared claim gate.
Never upgrade finite evidence to universal noninterference, equivalence, exactly-once effects or native enforcement.
Preserve diagnostic codes, addresses, order, JSON field names, nulls, empty collections, counts and required case references.
Render terminal-safe text from that same validated report.

Use `base/canonjson` and `base/digest` with the owning projection.
JCS, sorted compact JSON and raw fixture bytes have different identities.
Preserve normalized manifest omissions, exact profile revisions, lowercase `sha256:` pins and producer/observer identities.
Do not hash secret-bearing configuration values into report metadata as an improvised redaction scheme.
Unknown JSON keys and free-form identifiers can contain secrets even when their characters look safe.
Use the existing schema-derived locations and safe diagnostic projections.

## Extension points and verification boundaries

Vary the profile ID, corpus roots and caller-selected scenario through explicit inputs.
Keep the selected obligation/effect set and typed harness setup explicit too.
A bounded backend can supply an in-envelope scenario without editing the canonical witness.
Another backend uses the same ports and case runner. It adds no backend-name branch.

A new profile uses its published artifact. Live support still needs a known runtime-surface contract.
New effect kinds follow the governed effect union, not a second local catalog.

Keep clocks, store setup/reopen, readback collection and producer version explicit.
Tests can then vary them through the same authority checks.

Reuse `internal/parity`, its registered runners, inventory and frozen corpus; never regenerate expected results from Go.
Command goldens do not exercise all live library probes, and their comparison strips diagnostic messages.
Use independent source-bound vectors and scoped defect tests. Cover the missing live facts and secret-leak checks.

Keep a source-case map that accounts for every scoped Python check, limit and defect, including already-covered #2079 behavior.
Do not count self-round-trips as parity. Do not run Python from product code.

The principal reference tests are under `implementations/python/tests/`:
`test_runtime_conformance.py`, `test_realization_honesty_conformance.py`, `test_backend_conformance_cli.py`,
and the issue tests for 222, 309, 606, 663, 965, 1017, 1071, 1187, 1211, 1551, 1667 and 1678.
Follow their helper imports for policy, opacity, execution and temporal cases rather than selecting tests only by filename.
Retain secret-sentinel assertions across JSON, text, logs and durable carriers, plus refusal-without-effect and failed-close cases.
Reuse `backend/stub`, `runtime/provider/providertest`, targeted Go table tests and the existing regression evidence format.

Repository gates remain `.ground-control.yaml`, `.gc/plan-rules.md`, `implementations/architecture.json`,
`implementations/.golangci.yml`, `.gremlins.yaml` and `.github/workflows/canonical-verification.yml`.
Use the locked tooling environment, explicit-path policy/prose checks and targeted local tests.
CI owns full tests, integration, coverage, mutation and fuzz suites.
This issue has no Requirements section; do not invent a requirement UID.

## Non-goals

Do not change Python, SDL meaning, published schemas, profile rules or frozen golden provenance.
Do not add concrete backends, credentials, production qualification runs, hosting, remote processing or repository moves.
Do not add another schema set, validation framework, exception hierarchy, store, workflow engine, scheduler or plugin system.
Do not change runtime admission to accommodate a probe, expose private runtime state, or confuse operational logs with evidence.
Keep `docs/lessons/README.md` as the existing dated integration-finding convention.
Record an actual integration observation with its source and limits; do not invent a lesson or use lessons as architecture authority.

## Materialization commitment compatibility

The live materialization probe exposed a shared-owner serialization gap.
Bind plans with the existing native plan projection, including collection defaults.
Bind predecessors with the existing native snapshot factories and nullable model headers.
Reuse the backend-preparation projection rules.

Keep arbitrary payload nulls intact.
Keep plan, operation, run, producer, inventory and protected archive checks mandatory.
Verify this change with an independent Python report and foreign-run refusal.

The protected archive renders submitted SDL before publication, as Python does.
The runtime must bind that rendered record to its protected readback bytes.
When rendering changes bytes, compare the compiler's complete original and retained models.
This comparison includes materialization provenance. Refuse changed content, lineage or checksum.
An unchanged byte sequence needs no second compilation.

## Ordinary actions with reusable control

The reusable-control probes dispatch an ordinary governed action after their control cycles.
Compile the action authority and reusable policy into the runtime's required shared model.
The source harness supplies those two inputs separately.
An installed reusable policy alone must not reject an unlinked ordinary action.
Keep the existing refusal for linked selections until their live proposal authorization is supplied.
The ordinary action still needs actor and audience authority, crossing admission, final-sink checks and a native result.

## Review corrections

Recover foreign callback failures inside each owned runtime lifetime.
Register closure immediately after construction. Attempt closure even when the caller cancels.
Keep failed closure in the result and retain its residual marker.

Policy probes require the existing final flow-sink authorization resolver.
A harness cannot disable that enforcement or waive negative-case audit evidence.
Only an authorization refusal on a projection or directed-delivery path can be an expected thrown refusal.
Every negative result still needs a matching retained policy disposition and audit evidence.
The unsafe Python exception and enforcement shortcuts are not copied into a passing security claim.
Python and its published schemas remain unchanged.

Provisioning-only target probes use the [approved native planning projection](issue-1796-provisioning-projection-api.md).

## Second review corrections

Successful submission does not prove successful execution.
Orchestration and evaluation probes require an accepted receipt and a retained succeeded operation state.
A failed or indeterminate operation fails its target case even when submission returns no error.
This corrects the same receipt-discard limitation in the Python probe without changing Python.

Backend and harness diagnostics use the [approved shared projection](issue-1796-extension-diagnostics-api.md).
No extension-controlled message, address, code, domain, source, pointer or range crosses the durable or report boundary.
The runtime also projects the diagnostics in returned apply results. Fixed public severity preserves error and warning meaning.
Both report encodings receive the projected records.

Trusted materialization predecessor documents must contain an explicit `entries` object before model defaults are applied.
Default factories must not turn a missing owner document into an admitted empty snapshot.
