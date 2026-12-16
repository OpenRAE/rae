# Go participant-crossing architecture preflight

This note constrains [issue #1798](https://github.com/OpenRAE/rae/issues/1798).
It records no result or proof. It grants no right to publish evidence.
The inspected source revision is `8fb99e09c7808d9da8e2246e36f1be74acb3c03d`.
The issue body and comments were read on 2026-12-14.

[ADR-100](adrs/adr-100-participant-crossing-bisimulation.md) remains the semantic authority.
The [#2084 design](issue-2084-go-proof-and-research-captures-design.md) owns proof tools and research captures.
The [#1794 handoff](issue-1794-participant-evidence-handoff.md) supplies the runtime observation boundaries.
No new ADR is needed: the change preserves those decisions.

## Scope and current-source differences

Port the complete `implementations/formal/participant_crossing/` behavior, including the separate multiple-operation exporter.
The machine lane checks one operation. It grants no result for the multiple-operation profile.

The issue describes an older source state.
At this revision, `export`, `counterexample_corpus`, and `machine_check` rebuild their inputs on every run.
They do not load a retained current result.
The README, `tools/nox_support/machine_check_lane.py`, and issue #1929 establish this live-check boundary.

Some older specs name removed APIs for publication and reproduction.
Do not restore an API merely because an old document names it.
Do not restore removed captures or require hand-edited derived pins after ordinary source changes.
Preserve every historical capture and retention record that remains in the baseline.

The current Python `model-check` job runs the complete carrier and negative corpus.
The existing Go `go-model-check` job qualifies the tool adapter with two small fixtures.
Those fixtures do not meet #1798's full machine-check scope.
Keep the Python tools and gates active until #1804.

The Go qualification job currently has a 30-minute timeout.
That is shorter than the full producer's 36-minute budget, before setup costs.
The full lane needs an explicit job budget that contains the producer budget.

Keep its required-check join and execution-coverage collection in the canonical workflow.
Use the verified source SHA, pinned actions, read-only permissions, and checkout without stored credentials.
Upload only complete admitted inventories through the existing artifact channel. Keep raw diagnostics and caches private.

## Owners and dependency direction

| Concern | Canonical owner and required reuse |
| --- | --- |
| Model export, mapping, and evidence checks | Tooling `governance` owns these checks. Use `cmd/researchcheck` and `CheckResearch`. Reuse `ResearchRequest`, `Report`, `Finding`, safe readers, and report output. |
| Native checker admission and execution | `cmd/prooftool mcrl2 compare`. Reuse `governance.Bind`, `acquire.File`, and `install.RequireTree` through that command. |
| Current runtime observations | A private producer under `implementations/go/runtime/` owns these runs. Use `runtime/control`, `runtime/provider`, and `runtime/store`. |
| Capture identity, retention, replay, and publication | Tooling `internal/researchcapture` owns this lifecycle. Use `cmd/researchcapture`. Extend its admission rules where needed. Keep one owner. |
| Schemas, profiles, and behavioral claims | Product `contract/validation`, `contract/admission`, `contract/profile`, `contract/concept`, and generated `contract/binding` carriers. |

The runtime producer is a private tool. It adds no published consumer command.
It must use public runtime interfaces and existing store/provider seams.
It must not import tooling, reference Python at runtime, or depend on test-private functions.

The tooling checker reads bounded observations from that process.
The runtime producer does not judge a match with the formal model.
Keep each reference command's output shape, findings, and exit status.
Reuse shared report code. Keep the public result envelope unchanged.

Keep `cmd/researchobserve` focused on its existing language and processor observations.
Adding runtime imports there would couple a RAE-owned instrument to code that #1894 moves.
The [repository split](issue-1891-runtime-repository-boundary.md) keeps pure formal tooling in `rae` and runtime-bound producers with runtime.
Record repository, commit, and relative path for both owners when that split occurs.
No destination module or source transfer is authorized here.

Keep the two transition authorities separate, even when housed in the existing governance package.
Check their dependencies. Neither authority may call the other's rules or a shared semantic helper.
Sharing vocabulary, inert storage, ordering, and encoding is allowed.

Sharing a gate table, retry classifier, successor oracle, or abstract-to-concrete generator defeats independence.
The existing internal graph helper handles unlabeled dependencies.
It owns no transition rules.
Tooling cannot import that product-private package. Do not copy it into a new general graph framework.

## Validation and security boundaries

| Layer | Required admission and exposure rule |
| --- | --- |
| Repository files | Reuse governance `repository.go` and `research.go` readers. Reject secret paths, traversal, and special files. Keep the reference's link checks. Bound reads and detect file replacement. |
| JSON ingress | Use `base/ingress` before decoding. Keep its checks for duplicate members, encoding, numbers, root type, and depth. Reject trailing data and unknown fields. |
| Profile and taxonomy | Load through `contract/profile` and `contract/concept`. Apply schema and full semantic admission. Select exact revisions. |
| Runtime carriers | Use generated bindings and `contract/admission.CrossingContext`. Resolve subjects, policy, evidence, and authority. Check stage predecessors, transformations, and opacity against trusted context. |
| Authentication and authorization | Exercise `runtime/control` public admission with scoped synthetic identities. A known idempotency key grants no read authority. |
| Store and history | Reuse sealed `provider.OperationRecord`, its constructors/decoder, and store transition methods. Check retained prefixes and audit binding. Check expected heads, revisions, and atomic publication. |
| Executable identity | Reuse `governance/research_observer.go` for pinned execution. The trusted build supplies the path and independent digest. Candidate data supplies neither. |
| Tool configuration | Keep `artifacts.lock.json`, `profiles/development-profiles.json`, `selector-bindings.json`, `admission-policy.json`, and their schemas authoritative. No commands, hooks, or arbitrary tool paths enter configuration. |
| Native process and host | Use `prooftool`'s mCRL2 admission and AUT validator. Keep Bubblewrap, `prlimit`, private staging, the cleared environment, and child cleanup. No unsandboxed fallback. |
| Errors and observability | Use `base/fault` categories and existing report/refusal envelopes. Keep operational failure distinct from observed runtime refusal. Keep both distinct from scientific incompatibility. |
| Evidence and persistence | Recompute closed metadata and joins. Reuse shared capture locks and exclusive creation. Keep staged publication, sync, retention, and recovery rules. |

An observation request uses the existing versioned protocol from the [#1800 design](issue-1800-research-instruments-design.md).
Require exactly one matching result or refusal, successful exit, and empty stderr.
Malformed requests, missing evidence, timeout, and operational failures cannot become successful observations.
Keep the outer envelope limits: 64 MiB and 1024 nesting levels.
Keep each lower subject limit too.

Bound stdout and stderr during reads, propagate cancellation, and reap children.

Synthetic runtime runs need no credentials or real service setup.
Use the existing public config types. Add no environment-binding shape or authentication shortcut.
Pass observation payloads through stdin or private files, never process arguments.

The checker receives only synthetic AUT inputs and the admitted tool tree.
It receives no checkout, home directory, credentials, or runtime authority.
Collect only allowlisted host provenance. Never dump the environment.

Use the pinned mCRL2 `202607.0` and the qualified Ubuntu 26.04 x86_64 host profile.
The baseline comparison uses `dpbranching-bisim`, `--tau=internal`, and explicit AUT input formats.
Process success alone supplies no decision. The adapter requires exactly `true\n` or `false\n`.

Keep native limits: 45 seconds wall time, 30 seconds CPU time, and 2 GiB address space.
Keep the 1 MiB output-file cap and 64-descriptor cap. Disable core dumps.

An unavailable sandbox or prerequisite fails the check. Tool acquisition stays separate from offline verification.

Keep raw OS errors and subprocess diagnostics private.
Do not print request contents or rejected paths in new failure messages.
Preserve fixed safe refusal text and unexpected-failure handling.
Use constant `slog` messages if logging is needed; libraries do not configure logging.

Reuse the runtime's existing logging boundary. Logging is not a substitute for retained audit or formal evidence.
Add no crossing exception hierarchy. Do not hide defects with blanket recovery.

## Model, codec, and claim invariants

The machine subject remains `participant-crossing-dpbb-finite-v1@rev2`, projection rev1, and taxonomy rev8.
Do not substitute the current taxonomy head or the opacity theorem's rev9.
The multiple-operation subject remains its separately named profile and revision.
Old profile paths keep their historical meaning.
New inventories name the actual Go binary and source bytes.
Do not rewrite the profile to disguise a new Go source binding.

Build each complete reachable fixed point from its own rules.
Check the initial state, unique states, and every enabled edge.
Check closure, domains, and reachability. Reported counts alone cannot prove these facts.
A resource ceiling causes refusal. It never makes a truncated graph valid.

Keep deterministic breadth-first ordinals and successor order.
Keep semantic sidecars and sorted AUT edges.
Python state representation currently affects successor order. Go map order cannot replace it.
Neither can a different tuple order.

Preserve null versus empty containers and integer versus Boolean types.
Use `base/canonjson` for canonical JSON bytes.
Raw file hashes and canonical document digests remain distinct. Manifests never hash themselves.

The general AUT codec allows 4,096 states and 2 MiB by default.
The native adapter and formula checks allow only 512 states and 65,536 bytes.
The multiple-operation exporter has separate 32 MiB artifact and 64 MiB bundle limits.
Its AUT ceiling is 100,000 states.

Its larger model and labels cannot pass the current native adapter unchanged.
Do not raise native limits, expand its label allowlist, or claim a multiple-operation decision as part of this port.
Keep the separate multiple-operation domain checks.
Keep its sharded state and ledger encoding.

Hide only the five declared mediation labels as `internal`.
Denial, unsupported results, replay rejection, policy advance, delivery, and observation remain visible.
Redacting content does not erase the observation event.
A terminal crossing can still retry or advance its policy cut. It is not global termination.

Repeat all five mutations, unchanged-input controls, and three relation calibrations before admitting the baseline result.
Expected inventories and decisions come from reviewed code, never candidate case lists.
Keep the ceiling of 47 comparisons and the producer deadline of 2,160 seconds.
Keep the limits on each child too.
An always-positive checker must fail the negative controls.

Treat every returned formula as an untrusted candidate.
Keep the witness limits: 65,536 bytes, 512 nodes, depth 64, and 2,000,000 work units.
Check it independently against the actual ordered inputs.
Keep its canonical form.
A branching formula explains that relation; it is not a divergence-preserving branching certificate.

The separate divergence witness requires a reachable prefix and nonempty closed internal cycle.
Its argument applies only when the opposing abstract graph has no internal edges.
Unsupported witnesses produce no publishable result.

Positive claims pass full behavioral binding admission.
Reuse `Profiles.CheckBehavioralClaim` for joins. That join projection does not replace full binding validation.
Require `model-check` assurance and evidence scope with `model-checked` status.
A false decision carries no positive relation claim.
Refuse unsigned evidence when the consumer requires authenticity.

## Runtime observation integrity

Use the 25-case table in the #1794 handoff as the coverage inventory, not as precomputed Go answers.
Execute native action submission, projection/directed delivery, provider effects, retries, and v2 admission at their actual owners.
Old Python records report eight matches, fifteen incompatibilities, and two gaps.
Preserve those records. Judge fresh Go runs from their witnessed facts.

Keep `match`, `incompatible`, `observation-gap`, and `invalid-evidence` distinct.
Never fabricate an internal event to complete a trace.
Check before/after snapshots, operation records, commits, audit prefixes, identity, and participant history together.

Reuse contract admission and provider record validation.
Do not copy those rules into the observer.
Assess model traces separately from those production validators.

Witness owned commits through existing provider/store interfaces. Add no database or parallel persistence path.
The observer must not mutate private runtime state to manufacture a trace.

An admitted typed carrier needs no second schema checker within the same trust boundary.
The native AUT check guards another process. It keeps its tighter limits.

Receipt acceptance is not policy permission or successful execution.
Delivery and participant observation are separate facts too.
An authorized backend can fail. This does not imply execution during refusal.
An operation ID, occurrence request ID, idempotency key, policy cut, snapshot revision, and history-head vector are different coordinates.

Same-key replay cannot repeat effects or logical commits. Another operation can invalidate a retry without advancing the policy cut.

Keep unresolved policy, transformed-input readmission, final-sink enforcement, owner effect grants, and v2 identity/epoch checks visible.
Do not disable a production gate to force a historical match.
The handoff's loopback and component tests do not establish production HTTP authentication or full outer-invocation recovery.

## Source binding, retention, and extension seams

Keep subject identity, apparatus stability, and hosted execution provenance separate.
Check each input before and after the run if it can affect output.
This includes producers, validators, admission rules, schemas, locks, and tool inputs.
Reuse #2084's source-closure inventory and independent binary digest.
Reuse its offline module checksums and Go source-state format.

Normalize only the marked release-version source, as the existing inventory owner permits.
An old observation needs a fresh run and source-bound replay to bind new sources.

The typed design must resolve two gaps before coding:

- `researchcapture.evidenceFamily` admits only formal semantic validation and specification coverage.
  Its candidate exporter also confines artifacts to that family's directory.
  Crossing manifests under `specs/formal/participant-semantics/` are not accepted templates for either family.
  Extend the existing lifecycle to admit the crossing family.
  Do not fake another family's snapshot or add another recorder.
  Preserve existing family shapes, history pins, and replay behavior.
- Replay tools currently allow only `observer` and `solver`, with a maximum of two entries.
  Native mCRL2 execution needs its own trusted proof-tool identity, not a renamed solver.
  Any extension must agree across capture options, staging, replay-envelope validation, instrument dispatch, and source inventories.
  Keep the tool name allowlist closed and the executable digest independent of candidate records.

These changes extend a private tooling protocol.
They add no participant schema or semantic authority.
Do not infer that either existing API already accepts crossing recordings.

The family adapter keeps the existing capture shell and lifecycle controls.
It admits the crossing artifact's own closed inventory.
Replay must run the crossing instrument. Compare all recorded findings and results.

Keep fresh Go candidates outside the active Python evidence index until #1804.
Use immutable content-addressed captures. Use the existing hosted CI artifact destination.
Carry exact inventories and retention receipts, then replay before promotion.
Numbered publication still requires a clean `dev` checkout, even though this work targets `go-cutover`.
Do not allocate numbered releases on this branch or rewrite historical narrative indexes.

Exact profile selection is the semantic extension seam.
One admitted choice binds domains, operation budget, and transition authorities.
It also binds labels/projection, limits, and output revision.

The checker-process seam selects the approved comparison mode and formula support.
It changes no model semantics.

The runtime-producer seam carries source identities across #1894.
Each identity names its repository. No reverse import is needed.
Add no plugin registry, generic workflow engine, or dynamic command execution.

## Verification and implementation boundary

The existing defect tests under `implementations/python/tests/` are acceptance references, not optional examples.
Relevant groups include #971 models/export/profile and #972 mapping/integrity/ownership.
They also include #973 mutations/corpus/witnesses/tool admission, #974 machine/offline lane, and #1395 multiple-operation models/export/profile.
Retain their failure cases, exact verdicts, and machine-readable findings in native Go tests.

Extend the existing observer-envelope, capture replay/retention, and runtime crossing/store tests at their respective boundaries.
Use real pinned mCRL2 execution in the hosted lane; mocked decisions supply no formal evidence.
Full test, integration, fuzz, and mutation suites remain CI-only. Local checks select explicit relevant tests.

`implementations/architecture.json` remains the sole package, import, and typed-interface authority.
This preflight does not change it or approve an unrecorded API.

Before writing Go code, bind the chosen runtime producer and changed tooling APIs to the model.
Bind them to their owning design too.

Declare exported identifiers, exact imports, and protocol shapes.
Bind the system view to its sources. Pass `archcheck -design` before writing code.
The existing model passing its check does not validate those future changes.

Non-goals are changing formal models, proofs, profiles, published history, runtime policy, authentication, store semantics, or public participant contracts.
Also excluded are broader equivalence claims, independent reproduction, new services, hosting, signers, proof engines, and publication at cutover.
No implementation source, workflow, schema, capture, or architecture model is changed by this note.

## Approved scope extension

On 2026-12-15, the maintainer expanded #1798 to repair the public provider parity path.
The [design](issue-1798-go-crossing-design.md#approved-runtime-admission-extension) defines that narrow runtime admission change.
This approval supersedes the runtime policy non-goal only for this repair.
