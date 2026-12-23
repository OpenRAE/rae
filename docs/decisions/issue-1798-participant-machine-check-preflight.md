# Go participant-crossing machine check

This preflight constrains [issue #1798](https://github.com/OpenRAE/rae/issues/1798).
It reviews repository revision `98e50ccc89f9aa38a9c9d2dbbc26adaa8e1f8429`.
It adds no implementation, scientific claim, schema, or evidence selection.
The decisions below apply to the proposed implementation.

## Ownership and evidence boundaries

Use the existing tooling `internal/researchcapture` owner to coordinate trusted stages and manage captures.
Keep model generation, native comparison, and independent result admission in separate sandboxed stages.
Coordinate them from the host with fixed operations and verified byte handoffs.
Do not run the whole pipeline inside the existing replay sandbox.
Its mounts and deadline do not support that use.

Reuse `cmd/prooftool mcrl2 compare` for each native comparison.
It already admits the installation, validates AUT inputs, fixes arguments, isolates execution, and bounds outputs.
Keep tool paths private to that command.
Do not add another installer, native process runner, or selectable checker implementation.

Keep domain-specific graph, mutation, and witness logic separate from capture storage and tool admission.
Use a private tooling owner for those pure operations; do not make `researchcapture` a second semantic authority.
Build on the fixed-operation research observer/checker handoff from [#1800](issue-1800-research-instruments-design.md).
Extend that handoff only where crossing-specific inputs require it.
Do not introduce a generic workflow engine or plugin registry.

Abstract and concrete models keep separate transition rules.
Shared graph storage, codecs, traversal, and digest utilities may be inert.
Shared policy, successor, decision, or transition implementations would defeat the comparison.
Check that separation through helper imports too.
Different function addresses alone do not show it.

Runtime observations use `runtime/control`, `runtime/provider`, and `runtime/store` through their declared interfaces.
Portable bindings and admission remain in `contract/binding` and `contract/admission`.
Runtime-bound observation drivers follow [#1891](issue-1891-runtime-repository-boundary.md) and #1894 to the runtime owner.
Keep normative models, proofs, historical captures, and shared tooling in `rae`.
Do not add a tooling dependency on runtime internals or copy provider record validation.

The tooling module pins an older product module in `implementations/tooling/go/go.mod`.
Do not assume checkout APIs exist in that dependency.
Use the existing product-built observer boundary for current product calls.
A changed pin needs dependency checks and source pins.
A local replacement does not show that released modules work together.

## Security and shared controls

| Layer | Existing owner and required checks |
| --- | --- |
| Input syntax | Use `base/ingress.Parse` before shape admission. Preserve duplicate-member, encoding, number, depth, and byte refusals. Plain `encoding/json.Unmarshal` does not enforce these rules. |
| Shapes and bindings | Reuse generated `contract/binding`, `contract/validation`, and `contract/admission`. Admit the exact crossing parameter kind, boolean fields, required keys, revisions, and context. Do not copy published DTOs or validators. |
| Profile and claim joins | Use `contract/profile.Load`, exact `RelationProfile` lookup, and `CheckBehavioralClaimInCatalog` with the profile's catalog revision. Do not use the newest catalog in its place. Preserve complete claim admission through `contract/admission`. |
| Source and data selection | Reuse `researchcapture` source inventories, build closures, `replayInputPins`, and independent approved digests. Keep source code, replay data, native tools, and observations separate. Candidate records cannot select tools, commands, mounts, or trust policy. |
| File access | Use rooted, bounded regular-file reads and private staging. Reject absolute paths, traversal, backslashes, links in every component, devices, and FIFOs. A rooted read prevents escape. It can still follow links within that root. `O_NOFOLLOW` on the leaf alone does not close this gap. |
| Artifact policy | Keep `implementations/tooling/artifacts.lock.json`, `admission-policy.json`, `selector-bindings.json`, development profiles, and their schemas authoritative. Reuse `governance.Bind`, `acquire.File`, and `install.RequireTree` through `prooftool`. |
| Native boundary | Keep mCRL2 `202607.0`, Linux x86_64, and the admitted complete tree. Use fixed `/usr/bin/bwrap` and `/usr/bin/prlimit`. Keep the network off and inputs read-only. Clear the environment and close stdin. Use private outputs and reap process groups. Missing isolation fails closed. |
| Credentials and host exposure | Keep runtime credentials and the caller home out of each stage. Do not mount the whole repository. Do not inherit host variables or database endpoints. Arguments contain only fixed options and admitted synthetic paths. Keep secrets out of argv, environment, requests, errors, and evidence. No new authentication or env-binding schema is needed. |
| Errors and observability | Reuse `base/fault` categories and existing command exit conventions. Keep input refusals, operational failures, and defects separate. Emit only admitted machine-readable output on stdout. Keep native diagnostics private. Public messages must be safe and bounded. Do not add new error classes. Keep evidence separate from operational logs. |
| Persistence | Reuse capture inventory, immutable identities, family locks, exclusive writes, durable staging, retention checks, and atomic publication. Failed or cancelled stages produce no success record. They publish no partial bundle. No new database or lifecycle state machine is needed. |

The existing capture decoder does not impose the crossing document's depth limit of 32.
Apply the crossing limit at its domain boundary without weakening the shared parser.
The capture file helper can follow links for some historical reads.
Crossing input admission needs the stricter component checks used by `requireUnlinkedInput`.
Do not assume every existing helper has the stricter policy required here.

The independent validator receives admitted graphs, sidecars, raw decisions, and witness candidates.
It rebuilds the closed inventory and claim from fixed rules.
It must not accept a generator's success flag, candidate case list, expected verdict, or self-supplied digest as authority.
Sandbox separation limits authority. It does not show that a separate party reproduced the result.

## Semantic and resource invariants

The references are `implementations/formal/participant_crossing/` and its issue-specific tests.
Keep every reachable state and edge. Keep the exact initial state, unique states and edges, and semantic sidecars. Keep the output order stable.
Never convert graph exhaustion into a sampled or successful result.

Use Python tuple order to number states and render edges. Go map order cannot define artifact order.

Only the declared mediation labels project to `internal`.
Unknown, error, and visible actions cannot disappear.
Preserve the distinction between semantic transition counts and deduplicated AUT edge counts.
Preserve exact bytes, canonical JSON identity, and prefixed SHA-256 identities as distinct contracts.
Use `base/canonjson` for canonical identity, with each format's existing newline convention.
Preserve null versus false, JSON booleans versus numbers, finding order, and array order.

The single-operation machine decision covers `participant-crossing-dpbb-finite-v1@rev2` only.
The multi-operation exporter has its own profile, model revision, label set, and larger limits.
It does not extend the machine-check claim.
Pass codec limits at the caller boundary. Do not widen the native adapter for an unrelated export.

| Boundary | Existing limits to preserve |
| --- | --- |
| Single-operation graph construction and export codec | 4,096 states; 2 MiB AUT input limit. |
| Native comparison input | 512 states and 65,536 bytes per AUT file, with exact ASCII grammar and labels. |
| Corpus and machine bundles | 2 MiB per artifact; 8 MiB total; exact inventory. |
| Multi-operation export | 100,000 states; 32 MiB per artifact; 64 MiB total. |
| Formula validation | 65,536 bytes; 512 nodes; depth 64; 2,000,000 evaluation work units. |
| Mapping source inventory | 10,000 files; 128 MiB aggregate; 16 MiB per source file in the Python mapping exporter. |
| Shared capture inventory | 10,000 source files; 128 MiB aggregate; 2 MiB document/source reads. Keep history and receipt limits from #2084. |
| Native invocation | 45 seconds wall time; 30 seconds CPU; 2 GiB address space; 1 MiB output files; 64 descriptors; no core dumps. |
| Complete machine production | At most 47 comparisons within 2,160 seconds. |

These are different boundaries, not one global size setting.
Do not route a 32 MiB artifact or a 16 MiB mapping source through a 2 MiB capture reader silently.
Give each domain a bounded handoff where needed. Keep capture manifest limits.

The existing `researchcapture.runInstrument` deadline is 600 seconds.
Its file-size cap is 64 MiB and its stdout limit is 2 MiB.
The machine budget cannot fit inside that deadline in the worst case.
The coordinator needs fixed stage budgets and one deadline for the whole run.
Keep existing replay defaults unchanged.
Budgets come from trusted code, never candidate manifests.

Transfer large artifacts through bounded private files; stdout carries a small admitted report.
Reap child processes on success, failure, cancellation, and deadline expiry.

Rerun all five mutations, the unchanged control, and all three relation calibrations on every machine check.
Preserve the four-mode matrix, including the divergence case's weak and branching positive results.
Every mutation must also fail against the unchanged concrete model under the selected relation.
Validate four auxiliary formulas independently and retain the reachable nonempty internal-cycle check.
The divergence argument assumes the abstract graph has no internal edges.
It does not cover all graph pairs.


Operational failure, malformed output, absent witness, and unsupported witness produce no decision.
A negative baseline carries no positive claim.

Runtime mapping checks witnessed edges. It must not invent hidden continuations.
Reuse occurrence context admission, provider record decoding, transition checks, history heads, and atomic store contracts.
Keep participant, episode, audience, controller, principal, target, run, policy-cut, and operation identity joins.
Preserve history prefixes, audit prefixes, unrelated records, receipts, commit revision, and record/snapshot/audit atomicity.
Retain unknown outcomes, interrupted publication, replay refusal, and known mapping gaps as evidence findings.

The finite model result does not prove runtime realization.
It does not prove authorization correctness, backend conformance, opacity, or noninterference.

## Source identity and workflow

Bind each stage to its repository, full commit, path, and source bytes.
Bind its tool digest, input digests, and exact result bytes too.
Use the build-closure and module-checksum rules from [#2084](issue-2084-go-proof-and-research-captures-design.md).
Include selected Go sources, assembly, embeds, lock files, toolchain, profiles, selectors, admission rules, and validation schemas.
Keep model subjects separate from apparatus, but check both for stability before and after execution.
A digest rewrite cannot turn an old observation into a current Go run.

Bind actual runtime-owner inputs by repository and revision after the split.

The current `validGoSourceState` and `goSourcePins` accept only the fixed `rae` repository identity.
`approvedSource` accepts only product Go, tooling Go, and contract paths.
Do not disguise runtime-repository inputs as `rae` sources or add arbitrary roots to bypass these checks.
When the split occurs, the capture owner needs a versioned source contract for evidence from both repositories.

The current Python code rebuilds models and corpus on each run following #1929.
It does not require a committed replacement corpus for each source edit.
`participant-crossing-machine-check.md` still names removed publication interfaces and retained-corpus behavior.
This is a documentation/code discrepancy, not permission to restore those interfaces or edit the formal model.
Use the current code and `test_issue_974_machine_check_publication.py` for behavioral parity.
Ask for a ruling if a code change would alter a normative obligation.

Keep published captures, retention receipts, historical Python path bindings, formal models, and proofs byte-for-byte unchanged.
Prepare fresh Go candidates through the existing record/replay/export route.
The machine bundle is not a capture snapshot/analysis pair.
Preserve the existing family's template, artifact-ID, observation-run, and paired-document checks when joining them.
Do not invent a family or relabel machine output to bypass that shape.

Do not activate them in the Python evidence index or assign numbered research releases on this branch.
#1804 selects current evidence; clean `dev` publication remains a separate operation.
Unsigned bundles cannot satisfy authenticity requirements, even when every digest matches.

Extend the existing `.github/workflows/canonical-verification.yml` Go model-check lane and proof-build handoff.
Keep its pinned actions, exact revision and binary verification, credential-free execution, locked local acquisition, and hosted coverage collection.
The existing Go lane checks only small adapter fixtures; it does not yet satisfy #1798's full machine acceptance.
Its 30-minute job limit also needs to accommodate the 36-minute producer budget and setup.
Keep Python `participant-crossing-machine-check`, nox dispatch, and its offline installed environment in force until #1804.
Use existing native verification ownership rather than a second workflow definition for the same check.

Before code changes, declare exact packages, imports, entry points, and exported identifiers in `implementations/architecture.json`.
Run the ADR-126 design check against that declaration before implementation.
This preflight does not claim that a concrete Go API declaration has passed.
No requirement UID is invented: issue #1798 has no Requirements section.
Historical SEM-232 lane context is not authority to expand this issue's requirement scope.

Port defect coverage from tests for #971, #972, #973, #974, #1373, and #1395.
Include mapping ownership/export tests and the #974 validation-dependency drift regression.
Use the existing parity source pins and case maps.
Link each reference case to a Go case.

Test always-positive checkers, changed sources, shared transition authority, incomplete closure, malformed witnesses, unsafe files, partial publication, and substituted stage outputs.
Local verification selects explicit relevant tests only.
Pinned live mCRL2 replay, full regression, mutation, fuzz, and coverage gates run in CI.

## Non-goals

No new relation, profile, projection, scientific claim, model semantics, proof, authentication system, or runtime API is authorized.
Do not broaden single-operation claims to multi-operation behavior.
Do not replace runtime stores, normalize away historical findings, run recorded shell commands, or weaken host isolation.
Do not add a scheduler, service, generic stage framework, parallel schema family, or custom error taxonomy.
The extensibility seam is a closed stage role with an approved executable identity, bounded artifacts, and a fixed budget profile.
The existing profile identity selects graph limits and labels; candidate input cannot supply executable behavior or arbitrary resource policy.
