# Go participant control and flow preflight

Issue #1794 starts from the merged #1791 runtime at `6bffe0b622`.
Extend the same operation owner. Use the existing contract rules.
The Go types and tests at that revision cover only part of the issue.

The [runtime split decision](issue-1891-runtime-repository-boundary.md) governs ownership.
Live execution and its tests stage here for #1894. Published contracts, processor models, and formal authority stay in `rae`.

## Semantic ownership and gaps

| Area | Incumbent and boundary |
| --- | --- |
| Decision surface and exposure | Keep derivation from the compiled `RuntimeModel` in `processor`. It owns tools, affordances, visibility, exposure authority, and anchors. Use `contract/admission/decision*.go` to check the wire contract. `runtime/control` owns live delivery and selection admission. `DeliverParticipantDirectedView` takes a prepared status view. The declared API lacks the Python entry points for live v2 selection and status, context, and history reads. Settle the typed entry points with the #1797 transport owner before code. |
| Participant control and effects | `runtime/control` owns live evaluation, version choice, and the decision before dispatch. Reuse `NewParticipantControlBinding`, the `backend` control roles, `RecordParticipantControl`, and the effect and cancellation paths. `contract/admission` owns context, occurrence, selection, fold, composition, and effect rules. `control_installation.go` checks installed providers. `crossing.go` still refuses evaluation with that binding installed. The effect drain reads stored effects. Run installed providers through the same live decision and commit path. |
| Crossing | `runtime/control` owns ingress, egress, history, and recovery. Use `CrossingResolver` and the existing operation boundary. Use `contract/admission/crossing*` to check stages and their joins. Go currently refuses required operations, transformations, and opacity at the crossing gates. Recovery also refuses stored opacity evidence. Match the supported Python cases at admission, commit, and restart. |
| Information state, opacity, and final sinks | `contract/admission` owns the `information_*`, `opacity*`, and `flow_*` rules. `runtime/control` binds them to the live cut, observation, memory scope, and sink. `runtime/result` checks backend proposals against the request and its predecessor. Use `FlowSinkResolver` and `crossingFlowPermits`. Check that every release and effect goes through its final sink. |

Use the owning package for each rule. Give each caller only the typed inputs it needs.
Keep the runtime owner, store handles, and full snapshots out of pure rules and portable contracts.
Keep `contract/runtime` request and result types at the backend boundary.
Avoid a copy of the Python mixins, a generic participant manager, and a second operation or workflow engine.

Across #1894, dependencies run from runtime to public `rae` packages. Keep runtime out of `rae` product imports.

A crossing result subject identifies content. It cannot supply an action to run.
Keep the original request for replay. Check the actual transformed command or view against the result subject.
Use the existing typed action or view entry to admit the governed content.
Check that the backend gets the admitted content and that the caller sees the admitted view.

## Meaning the port must preserve

- Share common validation and decision rules behind version-specific adapters at the published contract boundary.
  Preserve each schema ID, field presence, null, default, precision, enum, ordering, digest, and refusal.
  Control evaluation, occurrence, and selection keep their original history and negotiation rules.
  Decision surface v1 remains historical. Its observation order cannot become the v2 decision epoch.
- Bind a v2 surface to its episode generation, derivation anchor, exact history cut, and policy revision.
  Keep the view and assurance projection separate. Bind delivery and selection to the canonical participant-view digest.
  Establish projection, disclosure, delivery, observation, selection, admission, and execution as distinct facts.
  Recheck the live anchor, delivery, and authority before admitting a selection. Preserve the original submission options.
- Keep semantic time, decision epoch, policy-effective order, snapshot revision, and each history head distinct.
  Resolve delivery at the delivery cut. Use a frontier when the declared order calls for one.
  Retain the immutable history prefix across replay, recovery, controller changes, and episode boundaries.
  Reset affects memory only under the admitted memory and reset policy.
- Use deny precedence and fail closed for required unresolved authority, support, or evidence.
  Preserve the distinct permit, deny, withhold, downgrade, and failure outcomes.
  A transformation needs a fresh subject and proof of its source and losses. Re-admit it where the contract requires.
  Check confidentiality and integrity independently, including per-owner release authority, labels, and conservative joins.
  Keep monitor advice, declared support, admitted coverage, and observed realization distinct.
- Preserve optional, advisory, required, proven-inapplicable, and unresolved obligations under ADR-111.
  Admit the bounded dependency graph before effects. Commit eligibility, scoped state, effect claims, and budgets together.
  Independently authorized consequences can survive parent refusal. Success-dependent effects require parent success.
  A provider can propose an effect. Only its owner can dispatch it after commit.
  A failed commit dispatches nothing.

Extend through the published profile reference and revision. Use the typed source, sink, and authority resolvers.
Select supported settings at setup. Check which obligations apply at each cut.
Keep independent owners even when their current audiences match.

Use ADR-114 to publish and agree on any future owner or profile change.
Avoid open policy or label maps, runtime-loaded scenario code, and a parallel profile registry.

Keep the supported opacity profile at its exact revision. Preserve uniform denial and the covered channel checks.
Bind compact evidence to trusted support on restore. Check what the participant can see, including order and refusal details.
Keep the finite checker in `processor/analysis`. Live enforcement uses the installed profile and its runtime evidence.

## Cross-cutting gates

| Boundary | Required incumbent and check |
| --- | --- |
| Host identity and HTTP | Use host-minted `control.Identity` and `Authority`. Check target, run, role, participant, controller, episode, and audience on reads, writes, replay, and audit. #1797 owns `control_plane_api/_auth.py`, `control_plane_api_guards.py`, and `control_plane_api/_responses.py` parity. Keep proxy header checks and the trusted proxy boundary. Check bearer tokens in constant time. Reject an invalid bearer token before proxy lookup. Keep body and concurrency limits, fixed error envelopes, `no-store`, and snapshot revision headers. Keep full snapshot access with the administrator. |
| Wire and native values | Use `base/ingress`, `base/address`, generated `contract/binding` types, offline `contract/validation`, and `contract/admission`. Check the wire shape at intake. Use sealed fragments and check runtime facts with trusted owner context. Bound references, bytes, depth, counts, numbers, histories, total work, and time before copies, encoding, hashes, or calls. Reuse `base/canonjson` and `base/digest`. |
| Installation and capability | Use `control.Options`, `NewParticipantControlBinding`, `NewMixedControlBinding`, `NewInjectDeliveryBinding`, `runtime/profile`, and `RuntimeModel`. Check the model, store profile, budget, provider slots, and stage dependencies. Check the manifest, installed provider, and its current willingness. An advertised capability cannot grant authority. |
| Backend and workflow | Use `backend` role ports, `contract/runtime`, `runtime/execution`, and `runtime/result`. Give callbacks isolated inputs. Check response shape, scope, revision, allowed changes, and evidence sources before commit. Use existing worker grants, supervision, workflow checkpoints, and compensation. A timeout or cancellation acknowledgement cannot prove that work stopped. |
| Durable state and recovery | Use the `runtime/provider` lease, sealed records, atomic claims and terminal commits, and revision and history-head checks. Keep origin authority, claim keys, request commitments, budgets, and append-only evidence through restart. A matching authorized retry reads the stored result. Apply the replay rule to changed or stale requests. Read back uncertain commits. Block uncertain effects until recovery settles them. Preserve the P0, P1, and P2 boundaries. |
| Final sinks | Use `CrossingResolver`, `FlowSinkResolver`, `admission.FlowControlContext`, and the information and opacity contexts. Check the subject, destination, current cut, release authority, evidence, and support at the final sink. Include views, injects, streams, and errors. An earlier permit cannot satisfy this check. Commit required evidence before release or effect. |
| Environment, secrets, and OS | Use `ValueFreeAccountPlacement`, `processor/generated_consumers.go`, and `contract/admission/sdl_environment.go`. Follow `backend_account_credentials.py` and `runtime_fact_*`. Require unique environment names and a literal or `value_from`. Keep generated value, reference, classification, scope, and freshness checks. Resolve authorized secrets only at the existing sink. Leave process, file, network, and lease behavior with host, backend, and store adapters. Core decisions need no new environment keys or OS access. Keep secrets out of argv, URLs, environment dumps, child output, and stored records. |
| Errors, logs, and evidence | Use `base/fault`, `contract/diagnostic`, and `log/slog` under ADR-116 and ADR-123. Use fixed, bounded diagnostics for callback errors, including the stored copy. Keep the audit allowlist in `control_plane_audit.py` and the provider audit checks. Omit raw causes, secrets, policy bodies, host paths, payloads, and private assurance data from public errors, logs, and evidence. Keep logs separate from committed audit. |

## Evidence and gate ownership

The issue's 633-file count is from `036d1af96`. This revision tracks 33 files under the formal participant directory.
Use the [coverage matrix](../../specs/formal/participant-semantics/semantic-coverage.md), current manifests, and pinned historical source references to find dependencies.
Counts and Python path matches are discovery aids. Map claims at the clause and witness level.

| Claim group | Existing evidence and Go witness boundary for #1798 |
| --- | --- |
| Decision, exposure, and participant state | Use `SEM-219-220-226.F`, ADR-095, and affected behavior, visibility, causality, time, and runtime rows. Name the Go derivation, v2 admission, delivery, history, and view checks for each in-scope Python call. |
| Crossing and semantic flow | Use `SEM-230.F`, `SEM-232.F`, the [runtime mapping](../../specs/formal/participant-semantics/participant-crossing-runtime-mapping.md), and `implementations/formal/participant_crossing/`. Observe public status, v2 selection, and ingress calls. Record resolver, stage, sink, backend calls, revision, history, and audit facts. The rev2 capture records 8 matches, 15 incompatibilities, and 2 observation gaps. Keep those classes and the independent model. |
| Opacity, flow enforcement, and control | Use `SEM-231.F`, `SEM-233-ASR-536.F`, `SEM-235.F`, and the applicability and profile amendments. Map opacity, reconstruction, sink checks, evaluation, and effect claims and dispatch. Include `SEM-234.F`, `ACT-617.F`, and `DSL-142.F` where a case uses mixed control or directed delivery. Keep the Isabelle theorem, pure model checks, runtime evidence, and backend realization distinct. |

For each Python-dependent claim, give #1798 the exact source and profile or model identities, Go entry and test, observed facts, and applicable limitations.
Keep missing observations and model incompatibilities visible. A returned view cannot prove observation. A receipt cannot prove a backend effect.

Use the existing offline case binding and content-addressed capture rules if new evidence is required.
Use fresh implementation-specific identities for Go evidence. Keep published captures and pure formal producers with their current owner.

The [golden corpus](issue-1778-parity-corpus-design.md) remains the exposed-surface compatibility contract.
Reuse `implementations/go/internal/parity`, its admission inventory, runner inventory, fixtures, and comparison rules.
`TestCorpus` skips unregistered runners in normal mode. This revision has participant HTTP cases but no registered HTTP runner.
Use typed core checks and establish actual served parity through the #1797 adapter seam. A skipped case cannot satisfy acceptance.

Trace each Python bound, denial, recovery branch, and issue-named defect to a Go test.
Use the Python suites for #972, #964, #1003, #1069, #1363, #1369, #1373, and #1870 as starting points.
Include allowed behavior alongside refusal, and verify state, audit, call counts, and retry behavior where applicable.

Before code, record the exact changed package, import, and exported API commitments in `implementations/architecture.json` and the planned declarations.
The implementation must pass #1775 `archcheck -design` on that model. After coding, use the standard architecture and module verification lanes.
Use `.ground-control.yaml`, `.gc/plan-rules.md`, ADR-124, and the requirement-free route. Do not assign a requirement UID.

Use the checked-in `.github/workflows/canonical-verification.yml` lanes and the rules in `implementations/.golangci.yml` and `implementations/.gremlins.yaml`.
Keep local checks narrow. CI runs the full tests, fuzzing, mutation checks, and completion gates.

## Scope limits

Keep changes within the Go port and its verification. Published schemas, profiles, SDL meaning, Python, formal models, proofs, and captures retain their existing content.
Leave transport composition to #1797, formal rechecking to #1798, extraction to #1894, and release to #1804.
The issue authorizes no new backend qualification, universal equivalence or opacity claim, storage service, policy language, or deployment change.
