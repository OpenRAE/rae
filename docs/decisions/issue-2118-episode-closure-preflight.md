# Episode closure architecture preflight

Issue [#2118](https://github.com/OpenRAE/rae/issues/2118) needs a semantic check.
It also needs a rule for conditions that hold at once.
It does not need another episode engine or contract family.
This explanation records design guardrails for SEM-222 and DSL-120 before implementation.

The source revision is `e10987428296472b747b48798721bcb1036f6cb8`.
The issue branch uses `go-cutover` as its base.
These findings do not establish completed issue acceptance.

## Separate assertion identity from closure selection

The [assertion model](../../specs/formal/objectives/proposition-and-assertion-semantics.md) defines an assertion as `(proposition_ref, role, polarity)`.
Compare assertions within one policy's scope.
Use the resolved proposition, admitted role, and normalized polarity.
Omitted polarity means `positive`, exactly as the existing assertion model specifies.
Descriptions and assertion names do not change this identity.

Distinct proposition declarations do not become identical merely because their predicates look similar.
This rule does not require predicate equivalence, implication, or satisfiability analysis.

A condition is a conjunction of its assertions.
Its key is a set of these resolved identities.
Set order has no meaning.
Two names for the same assertion contribute one set member.
Reject equal completion and truncation sets.
Names, order, and repeated aliases cannot change that result.

Evidence requirement names are not part of this key.
Different evidence declarations cannot make the same assertion set distinct.
Existing evidence reference validation still applies independently.

Opposite polarity and different roles remain distinct identities.
Neither distinction proves that two conditions cannot hold together.
Different assertion sets can also hold together.
This includes sets that share some members.

The rule detects this bounded form of equivalence.
It does not prove general logical disjointness.
The [section contract](../../specs/sdl/sections.md#participant-episode-structure) must state this limit.
It must also define live closure selection.

## Keep resolution in semantic admission

Go `episodePolicyModel` and Python `ParticipantEpisodePolicy._validate_policy_shape` compare names only.
Their local records cannot resolve assertions from the scenario.
Keep closed-record and unique-key checks at this boundary.
Preserve the exact-name check unless there is a clear reason to change its diagnostic stage.
That check alone cannot establish semantic disjointness.

Go `semanticEpisodeCheck` and Python `EpisodePolicyValidator` own the resolved check.
Reuse their scenario declarations and role checks.
Reuse their variable detection and diagnostic collectors.
Report all conflicting condition IDs in stable order.
Use the typed assertion transport and its defaults.
Do not add another assertion DTO or schema.

The internal key needs no public API or stored identifier.
It needs no shared normalization service.
Index completion keys once; avoid comparing every completion with every truncation.
Retain the source parser's input and composition budgets.

Do not compare incomplete keys after dropping unresolved or invalid members.
If an assertion or proposition reference is unresolved, defer its comparison until binding completes.
Missing declarations still receive the existing reference diagnostics.
Use the existing validation passes after module reference rewriting and instantiation.

Local condition identifiers stay local.
Imported assertion and proposition references retain their namespace.
Concrete scenario admission must apply the same check.
Compilation cannot bypass it.
Keep source names, compiled addresses, provenance, and canonical document identities intact.
The internal key gives no authority to rewrite them.

## Define one decision over one admitted cut

The recommended SEM-222 rule uses one admitted state cut.
It binds one participant and episode generation.
Use the existing ADR-095 decision and history coordinates.
Where time matters, use the shared clock interpretation.

Only evidenced satisfaction establishes a candidate closure.
False, `unknown`, and `unsupported` remain distinct.
Missing evidence does not establish a candidate.

An authored evidence requirement is an obligation, not proof that its capture exists.
Invariant and postcondition satisfaction retain their existing interval and exit-cut meanings.
The bound policy names the owning occurrence for each assertion's scope.
For example, an admitted action's exit cut can establish a postcondition.
Do not require a terminal event to prove its own closure condition.

If several conditions yield one reason, they still yield one episode transition.
Distinct reasons can compete at that cut.
The bound realization policy must define a deterministic choice before adoption.
It must cover every pair of reasons and a three-way tie.
Selection must use admitted semantic inputs.
Declaration order, sorted names, callback arrival, and map iteration cannot decide it.

Without an applicable choice, the model cannot claim a uniquely determined closure reason.
It must not silently select the first condition or manufacture multiple terminal transitions.
Keep the chosen reason and deriving authority in the existing evidence and history relation.

The extension seam belongs at the existing realization-policy binding.
Do not hard-code priority in the compiler.
The portable episode model can leave priority to that policy.
It must still require a declared, reproducible rule.
This clarification needs no new SDL priority field.
It needs no new resolver interface.

A future portable priority option needs a governed contract decision.
An untyped extension or environment variable is insufficient.
Current episode bindings admit allowed reasons and history.
They do not prove that conditions were evaluated or ties resolved.
Do not claim that those checks resolve ties.

The [shared time rules](../../specs/formal/time-model/README.md#temporal-constraints) constrain timeout eligibility before arbitration:

- A deadline includes its full end coordinate. Completion exactly there is on time.
- A later microstep can be late even at the same tick.
- A point window excludes its end. An activity interval can finish at that end.
- A duration specifies an exact tick difference, not a generic maximum elapsed time.
- Missing completion at a partial observation horizon does not prove timeout.
- Event time, clock authority, segment, scope closure, and admitted evidence determine the temporal judgment.

The policy cannot turn inclusive deadline equality into a violation.
The binding must state the selected occurrence, event, and expiry rule for its timeout.
Those choices must respect the named temporal constraint.
An independently defined timeout might also hold at that point.
Its tie with completion uses the declared policy rule.
Do not add a blanket `now >= end` rule or substitute host time for semantic time.

An external event causes interruption.
It stays outside authored terminal and truncation conditions.
It uses the existing authorized control transition and episode history order.
It is not a fallback for an unresolved tie or a synonym for timeout, truncation, or backend failure.

## Reuse the repository owners

Paths in the table are relative to the repository root.
Go package paths start at `implementations/go/`; Python package paths start at `implementations/python/packages/`.

| Concern | Canonical incumbent and boundary |
| --- | --- |
| Semantic authority | `specs/sdl/sections.md` and `specs/formal/participant-episode-model/README.md`. Also use the linked assertion and shared-time specs. Preserve ADR-013, ADR-022, ADR-079, and ADR-095 distinctions. |
| Source and model admission | Go: `internal/sdl/source`, `internal/sdl/authoring/episode_intent.go`, `contract/admission`. Python: `raes.parser`, `raes_contracts.sdl_model.SDLModel`, `raes/participant_episode_policy.py`. Reuse strict keys, bounded parsing, closed shapes, and defaults. |
| Resolved validation | Go: `internal/sdl/authoring/semantic_episode_policies.go` and `semantic_propositions.go`. Python: `raes/validator/_participant_episode_policies.py`. Reuse reference, role, owner, timeout-subject, and evidence checks. |
| Composition and binding | Existing Go authoring rewrite and instantiation paths; Python `raes/composition/_episode_policy.py`, `rename_reference`, and `instantiate_scenario`. Repeat dependent checks after substitution. |
| Public consumers | Go `sdl.Parse`, `sdl.Validate`, `processor.Compile`, and SDL phase admission; Python `parse_sdl` and `compile_runtime_model`. CLI and MCP adapters consume these owners. |
| Compiler metadata | Go `processor/participant_episode_policies.go`; Python `raes_processor/compiler/participant_episode_policies.py` and `models/participant_episode_resources.py`. Preserve policy addresses, refresh dependencies, condition IDs, and reason pairing. |
| Runtime adoption | Go: `runtime/control/participant_episode_binding.go`. Python: `raes_runtime/participant_episode_binding.py`. These bind compatible manifests. They check one policy per participant, admitted reasons, and recorded history. |
| Realized evidence | ADR-013 episode state/history, `RuntimeSnapshot`, and `raes_contracts/participant_episode_closure.py`. The RL closure record links a source signal to an existing terminal fact. It does not declare how to resolve ties. |
| Failure and observation | Go `semanticCollector`, `contract/diagnostic`, and `base/fault`; Python validator sinks, `SDLValidationError`, and `raes_contracts.operational_logging`. ADR-116 owns exceptions/logging; ADR-066 separates logs from evidence. |

## Cross-cutting gates and security boundaries

| Layer in scope | Required treatment |
| --- | --- |
| YAML/JSON ingress and schema shape | Keep strict source parsing, duplicate-key rejection, literal condition keys, finite input limits, and closed episode records. Structural-only schema success does not imply semantic admission. |
| Assertion and policy semantics | Resolve every key member before comparison. Keep role checks, proposition references, and polarity defaults. Keep evidence joins and the one-policy-per-participant rule. |
| Composed and concrete phases | Reuse namespacing and post-binding validation, including deferred proposition references. Do not trust a caller-set validation flag or skip checks for materialized input. |
| Compiler and runtime adoption | Compilation emits intent only. Execution claims need the existing binding and compatible implementation selection. They also need result/history admission. |
| Authorization | No new endpoint, role, or controller authority is needed. A closure policy cannot bypass existing participant/episode grants, mixed-control authority, or authorized interruption. |
| Secrets and environment shapes | This design adds no secrets or environment bindings. It adds no credential resolver or free-form policy blob. Existing redaction and environment validators retain their owners. |
| Host and operating system | The comparison needs no subprocess or network access. It runs no expressions. It puts no tokens in process arguments. Shared semantic clocks supply time. Host watchdogs remain operational limits. |
| Errors and logs | Use existing collectors and envelopes for fatal semantic findings. Keep error strings and operational logs value-free. Use the existing structured diagnostic channel for declaration identifiers. Do not dump predicates, evidence payloads, or source text. |
| Persistence and retry | No new storage or migration is required. Reuse atomic snapshot/history/audit writes. Keep predecessor checks, retry identity, generation fencing, and restore validation. |
| Publication and architecture | Governed schemas remain under `contracts/schemas/`. Existing architecture, schema publication, generated packaging, and requirement traceability checks remain authoritative. |

Source-author diagnostics can name declarations.
Participant-facing output must not reveal hidden terminal-condition state, under EBM-07.
Operational logs cannot serve as closure evidence or participant observations.

No serialized shape change is needed for the resolved comparison.
Do not add a duplicate schema.
Do not change generated bindings to encode the internal key.
If implementation changes a published shape, follow the existing publication ledger and `schema_bundle()` parity rules.
Use `contractgen` for Go contract packaging when published fixtures change; do not edit the embedded archive directly.
If semantic vectors change, keep their independent expected results and manifest consistent.

Do not regenerate an oracle from the implementation under test to make the new rejection pass.

## Verification boundaries and non-goals

Use the existing DSL-120 policy tests, native SDL admission tests, and published fixture conventions.
Cover the original positive fixture and same-name rejection.
Cover alias rejection and reversed declaration order.
Compare explicit and default positive polarity.
Also cover opposite polarity, different roles, and different assertion sets.

Alias multiplicity, assertion-list order, different evidence refs, imported namespaces, and post-binding aliases must not reopen the defect.
Unresolved or missing members must not create partial-key false positives.
Verify fatal collected diagnostics and refusal before compilation through the public entry points.
Native Go coverage is necessary; the existing semantic vectors do not directly cover this alias case.
Check that targeted mutations fail the tests.
Examples remove a key component or restore name-only comparison.

Simultaneous-condition examples must name their policy choice and common state cut.
Include inclusive deadline equality, a later microstep, timeout/truncation competition, and an external interruption.
Keep specification examples distinct from claims about executable runtime arbitration.
The SEM-222 oracle checks episode and closure invariants; it is not an authored-condition evaluator.

Local verification stays targeted under `.gc/plan-rules.md`.
Use an in-scope requirement UID when the branch name has no UID.
Before Go implementation, record its design in `implementations/architecture.json` and pass `archcheck -design` under ADR-126.
This design needs no new package, dependency edge, exported identifier, or runtime service.
Full test, integration, fuzz, mutation campaigns, and completion suites remain CI responsibilities.

Non-goals are a general predicate solver, a new expression language, automatic runtime closure, and another scheduler or clock.
Also excluded are new DTO families, exception hierarchies, logging systems, databases, and deployment settings.
Keep episode closure distinct from objective success and scenario outcome.
It also differs from workflow completion, resource exhaustion, and RL step signals.
Do not rewrite historical research captures or claim runtime adoption from compiler metadata.

## Preflight evidence

This review covered the issue and both requirements.
It checked the relevant specification sections and source owners above.
It used the stated source revision.
An in-memory Python reproduction compiled the original fixture and its assertion alias.
Replacing the alias reference with `ticket-closed` raised `SDLParseError`.
This confirms the name-dependent behavior without changing a fixture or product source.

The corresponding native Go reproduction could not compile because the required shared build cache is read-only in this environment.
Code inspection found the same name-set check in Go; native execution remains unverified.
