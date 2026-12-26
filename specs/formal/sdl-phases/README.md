# SDL phase contracts

Classification: FM2, refinement/constraint semantics.

This note states the invariants for ADR-078. It is a lightweight formal model,
not a machine-checked proof and not an operational semantics for scenario
behavior.

## Domains

Let:

- `C` be the closed set of executable scenario-content fields;
- `A` be a normalized authoring object;
- `E` be an expanded authoring object;
- `I` be an instantiated scenario;
- `M` be a descriptive materialized scenario;
- `S` be an instantiated snapshot;
- `tokens(x)` be every `${portable-id}` token occurring in a string value of
  `x` (mapping keys are not substitution sites); and
- `fields(x)` be the object's top-level member names.

The phase shapes are:

```text
fields(A) subset-of C union {module, imports, realization, variables, variation_points}
fields(E) subset-of C union {variables, variation_points, expansion_provenance}
fields(I) subset-of C union {instantiation_provenance}
fields(M) subset-of C union {materialization_provenance}
fields(S) = {profile, scenario}
```

The subset relation accounts for optional members of a closed shape. No member
outside the relevant set is admitted. `name` is required in `A`, `E`, and `I`;
`instantiation_provenance` is additionally required in `I`; both `profile` and
`scenario` are required in `S`. `M` requires `name` and
`materialization_provenance`; it describes the world without granting execution
authority.

## Phase-specific member catalog

This table is the complete phase-specific member partition. `C` members are
excluded because they are shared executable content. The table is mechanically
checked against the closed phase models; `optional`, `required`, and `forbidden`
describe member admission, not whether an author chose to write an optional
value.

| Member | Normalized authoring | Expanded authoring | Instantiated | Materialized | Transfer disposition |
| --- | --- | --- | --- | --- | --- |
| `module` | optional | forbidden | forbidden | forbidden | Consumed by expansion; verified module facts are represented by `expansion_provenance.imports` when imports are resolved. |
| `imports` | optional | forbidden | forbidden | forbidden | Consumed by expansion; resolved imports move to `expansion_provenance.imports` and later `instantiation_provenance.imports`. |
| `realization` | optional | forbidden | forbidden | forbidden | Normalized designation records move to `expansion_provenance.realization_designations` and later `instantiation_provenance.realization_designations`. |
| `variables` | optional | optional | forbidden | forbidden | Selected values move to provenance bindings; variable definitions do not survive instantiation. |
| `variation_points` | optional | optional | forbidden | forbidden | Composition preserves and namespaces family declarations. Recorded-selection integration consumes them before instantiation; unresolved non-empty families fail closed. |
| `expansion_provenance` | forbidden | optional | forbidden | forbidden | Its portable import, constraint, explicitness, and realization records feed instantiation provenance. |
| `instantiation_provenance` | forbidden | forbidden | required | forbidden | Required portable derivation context for an instantiated artifact; materialization refers to the source digest, never copies its history onto a different world. |
| `materialization_provenance` | forbidden | forbidden | forbidden | required | Descriptive producer, execution, source and field/member lineage for the post-materialization world. |

## Transition relations

The supported transitions are partial functions:

```text
normalize : Source -> A or error
expand    : A -> E or error
bind      : (A or E) x Parameters -> I or error
snapshot  : I -> S or error
describe  : (I, admitted execution, realized scope) -> M or error
```

`expand` may be the identity on executable content when no imports exist, but
the trusted expanded representation remains distinct. There is no supported
transition from `I` back to `A` or `E`, and no parser treats `S` as source.
The ordinary source parser also reads `M`, with no composition or binding.
Its shared compiler/planner output is inspection-only. Executing a description
requires an explicit new authoring derivation.

## Invariants

### P1: phase exclusion

```text
{module, imports, realization} intersect fields(E) = empty
{module, imports, realization, variables, variation_points} intersect fields(I) = empty
{module, imports, realization, variables, variation_points} intersect fields(S) = empty
```

The last line applies to snapshot-envelope members; the nested `scenario` must
itself satisfy the instantiated rule.

The authored `realization` block is therefore authoring machinery, not
executable content. Its normalized designation records survive under provenance
so downstream realization can resolve the scoped cascade without admitting the
source block into `E` or `I`.

### P2: concreteness

```text
tokens(I) = empty
tokens(S) = empty
```

This includes provenance strings. Substitution is single-pass, but a selected
value that reintroduces a token is not an admitted concrete artifact.

### P3: binding environment closure

For provenance `P`, define its qualified binding environment:

```text
B(P)[root_binding.parameter] = root_binding.value
B(P)[import.namespace ++ import_binding.parameter] = import_binding.value
```

Root binding identities have one segment. Import-local binding identities have
one segment. Import namespaces are non-empty segment tuples. Every resulting
key in `B(P)` is unique.

### P4: capability evidence consistency

For each capability constraint `q` in `P`:

```text
q.parameter in domain(B(P))
B(P)[q.parameter] in-json q.allowed_values
resolve_json_pointer(I, q.field_pointer) =json B(P)[q.parameter]
```

`q.field_pointer` addresses an admitted scalar node capability, infrastructure
count, or runtime leaf. `=json` distinguishes booleans from
numbers; numeric JSON values compare by numeric value. `in-json` uses the same
equality. Allowed domains contain no duplicate JSON values.

### P4a: Public scalar derivation consistency

For each `parameter_derivations` record `d`, every typed parameter segment
references an input in `B(P)`, its value matches the declared `VariableType`, and
any retained finite input domain contains it under `in-json`. Repeated references
to one identity MUST have the same type and domain. Literal segments MUST contain
no unresolved tokens. The record's non-root RFC 6901 pointer resolves to a public
runtime scalar and is unique across capability constraints and derivations.

`resolve_json_pointer(I, d.field_pointer) =json render(d, B(P))` MUST hold.
`render` preserves the input type for a single whole-field parameter segment;
otherwise it concatenates literal segments and the substitution text of each selected input.
Under `raes-progressive-semantics/v2`, numeric substitution text is its RFC 8785 JSON encoding.
Thus `1`, `1.0` and `1e0` render as `1`; signed zero renders as `0`.
String and boolean conversion is unchanged.

A numeric binding MUST remain inside the existing canonical numeric domain after canonical decoding.
If it does not, binding MUST fail before emitting an instance.
The same rule applies to module parameters and finite derivation images. Namespace rewriting prefixes every
parameter identity and the addressed declaration, never literal content.

This evidence preserves constrained specificity and processor provenance.
Unenumerated inputs represent binding selection, not an author-wide finite
domain. Single-input finite interpolations may retain their transformed image;
multiple independent finite images are unsupported rather than approximated.
Owning field validation, safe publication, plan binding and runtime comparison
remain separate gates. See SEM-218's configurable scalar binding authority.

### P5: explicitness evidence closure

For every explicitness record `r` and every parameter identity `p` in
`r.parameters`:

```text
p in domain(B(P))
```

Model paths are unique within one provenance object. This preserves SEM-218
classification across serialization without reconstructing variable
declarations.

### P6: Import evidence order and portability

Resolved import records occur in declared preorder: an import record precedes
the records for its nested imports, and sibling subtrees retain declaration
order. Namespace tuples recover nesting without parsing dotted display text.

Requested/resolved source identities contain no absolute host/cache path or
registry user information. Digest fields are empty only when the source class
does not produce that digest; otherwise they use `sha256:<64 lowercase hex>`.

### P7: admission

```text
admitted(I) iff
  closed_shape(I)
  and tokens(I) = empty
  and provenance_consistent(I)
  and semantic_validator(I) succeeds
```

JSON Schema checks `closed_shape` and token/scalar syntax. Runtime model
validation checks provenance relations. Semantic validation checks the SDL
reference and graph rules. No one layer is described as proving all three.

### P8: canonical snapshot identity

For admitted `I`:

```text
S(I) = {
  "profile": "raes-sdl-instantiated-snapshot/v2",
  "scenario": I
}

bytes(I)  = JCS(S(I))
digest(I) = "sha256:" ++ lowercase_hex(SHA256(bytes(I)))
```

Changing concrete content or provenance changes the snapshot input. Equality
of `digest(I)` is identity under this canonical profile, not behavioral
equivalence or bisimilarity.

## Evidence mapping

Materialized admission additionally requires exact native-identity differences
from `I`, complete instance bindings and a match with the returned resource
inventory in the producer's operation domain. The original execution authority
gate remains independent and precedes attestation acceptance. Its canonical
identity is `SHA256(JCS({profile: "raes-sdl-materialized/v1", scenario: M}))`.
See [the materialization contract](../../sdl/materialization-attestation.md)
and the `Materialization` tests of `implementations/go/contract/admission` for source-binding
and origin evidence. The runtime repository tests archival and restart. A producer assertion does not prove physical-world truth.

- typed phase and provenance records:
  `implementations/go/internal/sdl/authoring` and
  `implementations/go/contract/admission/source_provenance.go`
- transition and admission functions:
  `implementations/go/internal/sdl/authoring/instantiate.go`
- typed processor lowering:
  `implementations/go/processor` and
  `implementations/go/processor/planning`
- canonical snapshot:
  `implementations/go/sdl/snapshot.go`
- external contracts:
  `contracts/schemas/sdl/instantiated-scenario-v1.json` and
  `instantiated-scenario-snapshot-v1.json`
- model/schema/cross-phase tests:
  `implementations/go/contract/admission/source_provenance_test.go` and
  `implementations/go/internal/sdl/authoring`

The serialized round-trip tests are differential evidence: compilation of an
in-process artifact and its JSON-deserialized counterpart must agree, including
capability and explicitness semantics.
