# Numeric parameter derivations and snapshot identity

This preflight covers [issue #2116](https://github.com/OpenRAE/rae/issues/2116), DSL-101 and SEM-218.
It inspects revision `e10987428296472b747b48798721bcb1036f6cb8` on 2026-12-14.
It defines the approved design. Implementation and verification remain separate evidence.

The defect is in SDL binding and portable derivation checks.
It does not require a backend, a new service, or a new provenance schema.
[P4a](../../specs/formal/sdl-phases/README.md#p4a-public-scalar-derivation-consistency),
[ADR-078](adrs/adr-078-closed-sdl-phase-contracts-and-portable-derivation-evidence.md)
and the [configurable parameter design](issue-1481-configurable-runtime-parameters-preflight.md) remain the governing boundaries.

## Observed failure

Substitution uses host-language number formatting before sealing.
Canonical JSON then removes facts that this formatting used.
Readback cannot reproduce the selected text from the saved numeric binding.

Python reproduces these results for both root defaults and exported module defaults:

| Source default | Selected model | Saved binding | Independent readback |
| --- | --- | --- | --- |
| `1` | `model-1` | `1` | Accepted |
| `1.0` | `model-1.0` | `1` | Refused |
| `1e0` | `model-1.0` | `1` | Refused |
| `1.5` | `model-1.5` | `1.5` | Accepted |

The root `1.0` reproduction gives the issue's exact snapshot digest:
`sha256:703bb45dcf93c719f34b68dee4f57d9523bc861b61ad602affed56ead499b2fd`.
The authored digest is identical for `1`, `1.0` and `1e0`.
Negative zero and `1e20` also fail readback in the root reproduction.

Go has the corresponding paths in `internal/sdl/authoring/bindings.go` and `instantiation_provenance.go`.
Both call `pythonScalar`, which distinguishes integral floats from integers.
Go execution was unavailable: the shared build cache was read-only, and a host hook prohibited a private cache override.
These Go findings come from source inspection, not an executed reproduction.

## Rendering decision

Render numbers by value when substituting them into text.
Use the existing JCS canonicalizer for this rule.
Under that rule, `1`, `1.0` and `1e0` interpolate as `1`; `1.5` interpolates as `1.5`.
Signed zero follows JCS and renders as `0`.
Root and module binding must use this same rule.
Derivation checks and finite-image rendering must also use it.

A single whole-field parameter segment returns its typed input.
It does not render text.
The field owner still checks that typed value.
Do not stringify whole-field numbers to satisfy a string-only field.
Keep existing string and boolean interpolation behavior; Python booleans are not numbers for this dispatch.
Literal text and declaration keys do not undergo numeric normalization.

An in-memory check alone is too weak.
The result must also obey these rules:

```text
admit(read(seal(instance)), digest(instance)) succeeds
render(derivation, persisted_bindings) matches the stored field through its owner
```

Use one substitution renderer within each SDL owner.
Do not change every call to Go's `pythonScalar` globally.
`structuredInput` also uses that helper for `WorkflowCompensationPolicy.order`.
That field normalization is unrelated to numeric parameter substitution.
The proposed helper needs no exported API or new package.

## Identity and revision boundary

The authored semantic digest binds the normalized numeric value.
It does not retain YAML spelling or the host-language numeric type.
Exact-source provenance uses the separate `source_byte_digest` boundary in `raes/semantic_revisions.py`.
Do not add spelling witnesses, hidden Python state, or string-valued numeric bindings to the existing provenance records.

The recommended rendering changes behavior beyond the failing example.
A currently valid `1e-6` interpolation produces `model-1e-06`; direct JCS rendering would produce `model-0.000001`.
Those model names are different selected values, even when their numeric inputs compare equal.
A global renderer change would thus change the meaning of existing input.
It cannot claim to preserve that meaning.

The approved revision and adoption boundary below applies
[progressive semantics](../../specs/evolution/progressive-semantics.md) and the
[evolution policy](../../specs/evolution/versioning-deprecation-and-migration.md).
Use the existing revision carriers for an explicit current-only cutover.
It does not require a second interpreter or a general legacy migration service.
The approved boundary below names the new revision.
It does not permit an unversioned change.
The producer and consumer revisions below govern the implementation.

Keep these version axes separate:

- `semantic_revision` selects interpretation and must remain consistent across the import graph.
- `raes-sdl-semantic/v2` identifies the existing authored projection.
- Snapshot profile `/v2` and `/v3` identify different existing serialization projections.
  The snapshot contract suffixes do not match these profile numbers.
- Package versions and module versions do not select numeric rendering semantics.

A changed projection or meaning needs a revision decision and evidence.
Different content has a different digest.
That alone needs no new hash rule.
Snapshot `/v3` already exists for public field names and must not be repurposed as a numeric-rendering marker.
The selected revision must reach every phase through its existing owner.
This includes parsing, schemas, imports, formatting, binding, snapshots and comparison.

Never rewrite a selected model while reading or verifying a snapshot.
Never retry both renderers until one matches the stored field.
That would make the candidate output select its own verification rule.
Refuse an inconsistent old snapshot.
Only a governed migration that checks its source and keeps its selected meaning can admit it.
The existing VM/default migration is not authority for numerical repair.

## Canonical owners and cross-cutting gates

Python paths in this table start at `implementations/python/packages/`.
Go paths start at `implementations/go/`.
The published SDL contracts are `sdl-authoring-input-v1`, `scenario-instantiation-request-v1`, `instantiated-scenario-v1` and both `instantiated-scenario-snapshot` contracts.
Their authority is `contracts/schemas/sdl/`.

| Boundary and canonical incumbents | Required behavior |
| --- | --- |
| Source ingress: Python `_yaml_loader`, `_source_profile`, `parser`; Go `internal/sdl/source`, `base/ingress` | Keep byte, depth, scalar and import budgets. Keep duplicate-member rules and revision checks. Do not read source again to recover spelling during snapshot admission. |
| Binding and composition: Python `raes.instantiate._substitute_value`, `_bind_scenario_content`, `composition/_expand`; Go `internal/sdl/authoring.substitution`, `composition.bind`, `resolveInstantiation` | Share numeric rendering between root and module paths. Keep single-pass tokens and typed whole-field values. Keep type, finite-domain, origin and reserved variation checks. |
| Phase contracts: Python `Variable`, `ParameterBinding`, `ParameterDerivation`, `InstantiationProvenance`, `InstantiatedScenario`; Go `contract/validation`, `contract/binding`, `checkInstantiationProvenance` | Keep closed shapes and finite values. Binding identities and pointers stay unique. Keep declaration, token and P4a output checks. Schema validity alone does not suffice. |
| Field admission: Python `_scenario_instantiation`, `_capability_binding_normalization`; Go `concreteOutputMatches`, `concreteOutputValue` | Reuse the field owner for coercion, aliases and field rules. Keep reference checks. Do not add another numeric validator or weaken output equality. |
| Numeric identity: Python `raes_contracts.canonical`, `raes.canonical`; Go `base/canonjson`, `base/digest`, `authoring.semantic` | Reuse JCS and SHA-256. Keep their numeric domain. Keep semantic identity separate from exact-source identity. Do not replace JCS with sorted JSON, host `repr`, or custom float formatting. |
| Snapshot admission: Python canonical snapshot models and admitted scenario helpers; Go `sdl.AdmitSnapshotWithContext`, `contract/admission.SDLPhaseOwner` | Rebuild the native phase. Verify its digest through the owning profile. Keep exact request commitments and source equality. A caller-computed checksum grants no permission. |
| Finite domains and lowering: Python `finite_derivation_image`, `compiler/realization_recursive_constraints`; Go `ParameterDerivationImage`, `processor/realization/compile_recursive.go` | Derive images with the same renderer and field owner. Keep deduplication and member, scalar and work budgets. Repeated references share one binding. Multiple independent finite images remain unsupported. |
| Safe publication: Python `_capability_constraints._runtime_scalar_constraints`; Go `importConstraintWalk.mapping` and layout metadata | Keep classification, `command_redacted`, public-field allowlists and `x-raes-realization-dimension` exclusions. Numeric type does not prove a value is public. Do not publish private alternatives or capture more fields. |
| Environment and config: `RuntimeEnvironmentVariable`, generated-value contracts, Go schema construction and `internal/contract/sdlrules` | Keep string value shapes and `value`/`value_from` exclusion. Keep sensitivity and generated-source rules. This change needs no host environment input, credentials or new config shape. |
| Errors and observations: Python `SDLInstantiationError`, safe validation diagnostics, `raes_contracts.operational_logging`; Go `base/fault`, `contract/diagnostic`, app pipeline, `internal/base/logrecord` | Use existing input-error envelopes for numeric refusals. Return bounded codes and locations. Omit values and allowed domains. Keep value-free logs for unexpected failures. Add no exception family or logger. |

## Security, runtime and persistence boundaries

```mermaid
flowchart LR
    U[Author] -->|source and parameters| F[(Untrusted source files)]
    F -->|bounded source bytes| P
    subgraph Native[Native SDL admission boundary]
        P[Source and model admission] -->|typed bindings| B[Numeric substitution]
        B -->|fields and derivation records| V[Field and semantic validation]
        V -->|admitted instance| S[Canonical sealing]
        R[Snapshot admission] -->|verified instance| C[Compiler constraints]
    end
    S -->|canonical bytes and digest| D[(Snapshot storage)]
    D -->|untrusted bytes and expected digest| R
    C -->|admitted plan| A[Separate authenticated runtime admission]
```

Protect the selected field, its binding evidence, snapshot identity and private parameter data.
Reject inconsistent bindings, outputs or derivation records even if the caller recomputes the digest.
A digest authenticates neither the author nor permission to execute a plan.

Existing runtime principal, target, role and plan-origin checks remain separate gates.
Python's incumbents are `control_plane_api/_auth.py`, `ControlPlaneSecurityConfig` and `manager_plan_admission.py`.
Go runtime admission stays in `runtime/control/provider_admission.go`.

There is no new HTTP route, controller, transport DTO, secret resolver or backend operation.
Runtime services consume admitted plans; they must not implement an alternative numeric repair path.
No new process starts, argv token, shell expansion or host environment binding is needed.
Values remain data if an existing driver later consumes them.

Persist canonical bytes through the current trial, plan and materialization carriers.
Keep their existing identity and provenance joins.
Use native snapshot readback on reload; add no numeric side table, repair-on-load hook or store migration by inference.
An instantiated SDL snapshot is not `runtime-snapshot-v1` state.
Go `runtime/store/snapshot.go` owns runtime state and its revision checks.
It must not become an SDL number converter.

Source, instantiated snapshot, plan and materialized-world digests retain separate meanings.
No repository, database schema, transaction or runtime journal change is justified by this defect.

## Extensibility and evidence obligations

The seam is the SDL scalar renderer selected by the admitted interpretation.
Root defaults, explicit parameters, imports and finite alternatives all use that seam.
The rule must not depend on a parameter name, module name, software component or backend.
Future admitted numeric forms extend this owner and its round-trip evidence, not each consumer.
The existing revision context supplies policy selection; do not add a free-form formatting flag to each API.

Native regression evidence must cover `1`, `1.0`, `1e0` and `1.5` through saved canonical bytes and the expected digest.
Include module defaults and explicit module parameters, nested namespaces, repeated tokens, finite alternatives and typed whole-field controls.
An ordinary model JSON round trip misses this defect because it can retain `1.0`.
Test changed fields, bindings, types, pointers and digests as separate refusals.
Keep boolean/number separation and classified-value non-disclosure controls.

Check signed zero, exponent thresholds and safe-integer boundaries before promising a portable numeric domain.
In the current Python helpers, `JCS(1e20)` emits an integer spelling that fails JCS when decoded as an integer and encoded again.
A new renderer alone does not resolve that domain problem.
Admitted cases must survive both numeric-domain checks; unsupported cases must fail before producing an unusable sealed artifact.
Do not widen integer bounds or round values silently to make a test pass.

Reuse Python `test_sdl_phase_contracts`, `test_sdl_canonicalization` and `test_issue_1481_parameter_authority` patterns.
Reuse Go `sdl/snapshot_test.go`, `snapshot_boundaries_test.go`, `parameter_images_test.go` and realization image tests.
The regression must run without the port harness.
Require no installed second implementation, backend choice equality, live backend or new fixture recorder.

## Workflow and implementation boundary

`.ground-control.yaml`, `.gc/plan-rules.md`, `tools/check_repo_policy.py` and the existing verification graph own workflow checks.
Use an issue requirement UID such as `DSL-101` when the branch carries none.
Local verification stays targeted; CI owns full policy, integration, fuzz and completion suites.

Nine existing targeted Python cases passed during this preflight.
They cover JSON equality, finite numbers, safe errors, repeated tokens, classified values and typed whole-field binding.

The existing architecture model already declares the SDL owners and their canonicalization imports.
No new package, dependency edge or exported identifier is proposed here.
Any later architecture change must be declared and pass `archcheck -design` before implementation.

Published schema changes, if revision selection requires them, follow ADR-061 and generated-schema parity.
Keep publication records, generated Go bindings and Python schema generation consistent.
Do not edit generated bindings alone, frozen ADR text, release-owned versions, changelogs or historical research captures.
No new ADR is needed to duplicate the existing phase, authority or evolution decisions.

Non-goals are lossless YAML presentation, a new expression language, arbitrary-precision numeric support and universal legacy interpretation.
Changing realization permission, choosing backend models, redesigning storage, and migrating already selected models are also outside this preflight.

## Approved revision and adoption boundary

The author selected a current-only cutover for issue #2116.
The producer revision is `raes-progressive-semantics/v1`.
The consumer revision is `raes-progressive-semantics/v2`.
Version-aware readers require `/v2` and refuse `/v1` before normalization.
Ordinary APIs interpret untagged source under current `/v2` semantics, as the existing current-only contract specifies.
Imports must agree with the root revision.

Formatting cannot change a carried revision.

Manual adoption is the supported `/v1` to `/v2` migration.
The author first keeps the original source and its exact byte digest.
To preserve an existing selected model, replace its numeric interpolation with the exact selected string before changing the revision.
The author then selects `/v2`, validates, instantiates and seals a new artifact.
The old source and snapshot remain unchanged.

There is no automatic conversion or cross-revision equivalence claim.
Rollback uses the retained artifact with its original consumer.
The current consumer does not execute `/v1` semantics.

The authored projection remains `raes-sdl-semantic/v2`.
Its algorithm and fields do not change.
A carried semantic revision participates in that projection.
Equivalent numeric source spellings have the same value-based authored digest under the same selected revision.
Exact source-byte digests distinguish their spellings.
Snapshot profiles remain `/v2` and `/v3`; neither selects numeric interpretation.

A carried revision in current phase contracts must select `/v2`.
Older tagged snapshots fail admission; inconsistent untagged snapshots also fail P4a.
Readback never changes their fields or tries an alternative renderer.

Numeric bindings must remain inside the existing canonical domain after canonical bytes are decoded.
Reject a binding such as `1e20` before emitting an instance if canonical readback would produce an unsupported integer.
Do not expand numeric limits or change the shared canonicalizer.
Use this check for root and module bindings and every finite alternative, including unselected members.

The Go owner remains `internal/sdl/authoring`.
Public entry points remain `sdl.Instantiate`, `sdl.CanonicalBytes`, `sdl.CanonicalDigest` and `sdl.AdmitSnapshotWithContext`.
No exported identifier, package or import edge changes.
Python reuses `parameter_derivations`, `instantiate` and the existing canonical helpers.
The existing security boundaries and data flow above apply without a new runtime boundary.

## Requirement ownership

The existing `sdl-language` phase owns the native Go SDL package and its generated contract bindings and corpus.
Its ownership map retains the runtime boundary.
The existing issue-scope record assigns exact files to DSL-101 or SEM-218.
The ownership regression admits the native SDL paths and refuses runtime and undeclared package paths.
This extends the existing map; it adds no enforcement layer or exception.

## Snapshot integrity and source authentication

P4a verifies the stored field against the recorded binding and derivation.
It does not authenticate the provenance claim against unavailable authoring source.
ADR-078 defines these provenance records as claims, not proof of an author or execution process.
Source replay additionally requires the original source bytes and an independently selected trust policy.

The snapshot digest covers every finite-domain member.
A changed domain must fail admission against the original trusted expected digest.
A caller who supplies changed bytes and their new digest identifies a different artifact.
That caller has not authenticated the original source or inherited the original snapshot identity.
Native tests cover both derivation domains and whole-field capability domains at this boundary.
Runtime execution still requires separate authorization.

Current comparison and migration fixtures select `/v2` and carry newly derived identities.
Retained `/v1` input captures remain unchanged.
The existing model recorder supplies current refusal verdicts for those retained inputs.
The canonical parity recorder supplies current refusal verdicts for retained old revision inputs.

The current migration fixtures use newly recorded structural results.
CI produced the updated parity corpus; artifact `16724900834` records the source revision.
The frozen regression inputs remain unchanged.
Their current MCP, CLI and schema verdicts reflect the selected revision.
Retained optional-field cases also record current revision refusals.
The shared-rule recorder refreshes its source package digest without changing case data.
