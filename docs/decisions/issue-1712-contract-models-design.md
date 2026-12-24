# Issue 1712: Shared contract model mechanics design

Date: 2026-11-29

Contract: issue #1712, chunk 03 of the Engineering Quality Refactor. The run has
no Ground Control requirement. The binding guardrails are in the
[preflight note](issue-1712-contract-models-preflight.md). ADR-015, ADR-036,
ADR-117 and ADR-121 govern the module layers. No ADR changes.

## Outcome and constraints

`raes_contracts` models use one implementation for each repeated Pydantic
mechanic. Every `(str, Enum)` class in the packages becomes a `StrEnum`, and
ruff enforces UP042.

The refactor keeps all observable behavior. This includes return values,
exception types, messages, error locations and order, logs, CLI, MCP and HTTP
output, persisted bytes, digests, and both JSON Schema modes. The maintainer
approved one exception on 2026-10-29: text that showed an enum member as
`ClassName.MEMBER` now shows the member value.

The maintainer approved a second change on 2026-11-29. Seven closed, frozen
models that inherit `BaseModel` move to the shared frozen base. Thus
`isinstance(value, ContractModel)` becomes true for them. Only inputs that
already break a declared `ContractModel` parameter type see a change.

The maintainer made a third decision on 2026-11-29. `str()` and formatting of a
migrated enum member give its value everywhere, also where code uses the
result as data. The old `ClassName.MEMBER` text was not intended data. No
committed fixture, schema or contract file contains it. The pull request lists
each known data site.

## Repository assessment

The assessment used `dev` at `83458f149a`.

| Mechanic | Current state |
| --- | --- |
| Model configuration | 116 `ConfigDict` declarations. 74 `ContractModel` subclasses declare `frozen=True`, with or without the inherited `extra="forbid"`. `_domain_profile_contracts` has a private `_FrozenContractModel`. Seven closed, frozen models inherit `BaseModel`. |
| Base modules | `_base` defines `ContractModel` and two field types. `contracts.base` defines 16 more field types. Top-level modules cannot import `contracts.base` without a layer inversion, so five of them declare their own SHA-256 digest type. |
| Schema hooks | 119 `__get_pydantic_json_schema__` methods. 117 start with `handler(core_schema)` and `handler.resolve_ref_schema(...)`. |
| Serializers | 20 wrap model serializers. 15 remove a field when it is `None`, empty or a default text. |
| Small validators | 9 `_require_unique`, 4 `_require_sorted_unique`, 3 `_require_unique_refs` and 14 `_require_non_empty*` copies. 205 inline duplicate checks, 42 inline sorted-unique checks and 21 inline blank-text checks have the same shape. |
| Enums | 460 `(str, Enum)` classes: 166 in `raes_contracts`, 249 in `raes` and 45 in other packages. `contracts.runtime_facts._LowercaseNameEnum` gives lowercase `auto()` values to three enums. |

## Architecture

### Components

| Module | Public interface | Change |
| --- | --- | --- |
| `raes_contracts._base` | `ContractModel`, `FrozenContractModel`, all shared field types including `Sha256DigestString` and `StrictSha256DigestString`, `resolved_json_schema`, `drop_absent_fields`, `is_none`, `is_empty` | It becomes the one owner of shared Pydantic model mechanics. It imports Pydantic, the standard library and the `digests` pattern constant. |
| `raes_contracts.contracts.base` | The same names | It re-exports the `_base` names, so the existing public import path and class identity do not change. It keeps its RFC 3339 and digest helpers. |
| `raes_contracts._validation` | `require_distinct`, `require_no_duplicates`, `require_sorted_unique`, `require_sorted_and_unique`, `require_non_blank`, plus the existing helpers | It becomes the one owner of small value checks. Each check returns the checked value. Two checks take the caller's label and build the shared message text. |
| Contract model modules | No interface change | They use the shared names. Model names, fields, validator names and validation phases do not change. |
| `implementations/python/pyproject.toml` | Ruff configuration | UP042 leaves the ignore list. Ruff then rejects a new `(str, Enum)` class. |

`_base` and `_validation` are private modules of `raes_contracts`. Under
ADR-117, every module of that package can import them. Other packages use the
public `contracts.base` path.

### Mechanics

- `FrozenContractModel` is `ContractModel` with `frozen=True`. Pydantic merges
  a subclass configuration with its parent configuration. A model with more
  options declares only its added keys.
- `resolved_json_schema(core_schema, handler)` returns
  `handler.resolve_ref_schema(handler(core_schema))`. This is the Pydantic
  pattern for a model schema hook. Each hook keeps its own clauses, their order
  and its append, extend or replace semantics.
- `drop_absent_fields(payload, model, *names, absent=is_none)` removes each
  named key whose model value meets `absent`. Each model keeps its own
  `model_serializer(mode="wrap")` method and return annotation. Thus the
  serialization-mode schema does not change.
- `require_distinct`, `require_sorted_unique` and `require_non_blank` raise
  `ValueError` with the caller's message. A message with keyword context is a
  `str.format` template, and the check builds it only on failure.
  `require_no_duplicates` and `require_sorted_and_unique` build the message
  text that their removed local copies built. The callers keep their location
  and phase.
- `require_distinct` builds the distinct set before it reads the length. Thus a
  sequence that grows during iteration cannot pass with a duplicate.
- A module whose models share more options declares one module base. The
  safe-state and execution-policy models use this rule.
- The `StrEnum` migration keeps class names, member names, values, aliases,
  equality, hashing and wire output. `StrEnum` gives lowercase `auto()` values,
  so `_LowercaseNameEnum` is removed.

### Failure behavior

The shared code raises the same exceptions as the code that it replaces. It
logs nothing and translates nothing. A Pydantic validator still reports the
same error type, location and message. A model validator stays a model
validator, and a field validator stays a field validator.

### Rejected alternatives

- `Field(exclude_if=...)` in place of the wrap serializers. It gives the same
  dumps, but Pydantic 2.12.5 then publishes the complete serialization-mode
  schema in place of an open object.
- `json_schema_extra` callables in place of the schema hooks. A subclass
  configuration replaces the parent callable, and two context hooks extend
  their parent hook. Hidden schema changes could follow.
- `Annotated` validators in place of model validators. They change error
  locations and the order of reported errors.
- A universal base hook or a schema language over Pydantic. The preflight
  rejects both.

## Systems security engineering

| Asset | Threat | Control | Verification |
| --- | --- | --- | --- |
| Admission of untrusted contract input | A shared check accepts input that a local check rejected. | Each helper uses the replaced comparison and the caller's message. Limits, strict types and phases stay with the model. | Targeted contract tests and CI. |
| Published schemas | Schema drift changes the normative contract (ADR-009). | Hooks keep their clauses. Serializers keep their annotations. | `tools/check_generated_schemas.py` and a schema snapshot of 1,351 models in both modes. |
| Published validator paths | A moved validator breaks a published locator. | No referenced validator moves or changes its name. | Generated-schema check and locator resolution. |
| Digests and stored records | An enum string conversion changes a hash input or key. | Enum values keep their wire form. No stored record contains `ClassName.MEMBER` text. The pull request lists the known data sites. | Repository search, the snapshot of enum values, targeted tests and CI. |
| Model immutability | A model loses `frozen` or `extra="forbid"`. | The effective configuration of each model is compared before and after. | Configuration snapshot. |

The residual risk is a data use of `str(member)` that no test exercises. The
audit and CI reduce this risk. No new trust boundary, secret or host access
exists.

## Data flows

The data flows do not change. The diagram shows where the shared mechanics act.

```text
Client or author [external entity]
  -- untrusted JSON --> Bounded ingress (json_ingress) [process]
  ===== trust boundary: contract admission =====
Bounded ingress
  -- parsed values --> Model validation (ContractModel, shared checks) [process]
Model validation
  -- admitted model --> Serialization (wrap serializers, drop_absent_fields) [process]
Serialization
  -- canonical payload --> Digest and store [store]
Serialization
  -- response payload --> HTTP, MCP and CLI output [external entity]
Schema generation (resolved_json_schema hooks) [process]
  -- generated schemas --> Published schema check [process]
Published schemas [store]
  -- normative schemas --> Published schema check
```

## Diagrams

```mermaid
classDiagram
    BaseModel <|-- ContractModel
    ContractModel <|-- FrozenContractModel
    FrozenContractModel <|-- DiagnosticModel
    FrozenContractModel <|-- TrialHandoffModel
    FrozenContractModel <|-- ContractModels
    StrEnum <|-- ContractEnums
```

## Policy and architecture as code

- Policy as code: UP042 leaves the ruff ignore list in
  `implementations/python/pyproject.toml`.
- Architecture as code: the ADR-117 checks in `tools/policy/` apply without
  change. The new imports use public names or private modules in the same
  package. The structural baseline cannot grow.
