# Shared contract models and string enums

Issue #1712 defines this requirement-free refactor. The inspection used
`83458f149a`. The checkout has 116 explicit `ConfigDict` declarations in
`raes_contracts` and 460 direct `(str, Enum)` declarations across packages.
The published schemas have 361 validator entries with 151 distinct paths.
The counts in the issue describe an earlier revision.

Share Pydantic mechanics in `raes_contracts`. Keep each model responsible for
its domain rules. The only source changes outside that package are for the
string enum migration. The existing architecture decisions cover this work.

## Ownership and extension points

| Concern | Existing owner and design boundary |
| --- | --- |
| Base models | `raes_contracts._base` owns the dependency-light `ContractModel`. `contracts.base` already re-exports it and adds field types, so keep both import paths pointing to the same class. Share the closed, frozen configuration at the same low layer. Find the effective configuration through inheritance. Most `frozen=True` declarations already inherit `extra="forbid"`. Keep the `SDLModel` alias rules and the internal `Diagnostic` dataclass distinct from published contract models. |
| Field shapes | Reuse the aliases in `_base`, `contracts.base`, `identifiers`, `addressing` and `variable_references`. Use `Annotated`, `Field` and an appropriate Pydantic validator for an equivalent rule. Keep individual bounds, defaults, strict types and aliases with the field. Keep nonempty text, nonblank text, portable identifiers and governed vocabulary distinct. Digest syntax, digest computation and verification against content serve different purposes. |
| Validator mechanics | Reuse `runtime_values.require_non_empty`, `runtime_values.reject_duplicates`, `contracts.validators.validate_unique_string_values` and `timestamps.parse_rfc3339_datetime` where their contracts match. The duplicate checks differ in which items they skip and whether they report the first duplicate or every duplicate. Pass a field label, existing error text or identity key at the caller when needed. Keep orderedness, cross-field checks, policy decisions and trusted context with their current owners. |
| Schema hooks | Share Pydantic's `handler(core_schema)` and `handler.resolve_ref_schema(...)` sequence at the lowest layer that uses it. Use `contracts.schema_invariants.add_raes_invariant` for existing invariant metadata. Pass the existing clauses and validator path explicitly. Preserve append, extend and replace semantics for `allOf` and `anyOf`. `GovernedVocabulary` resolves a union branch. The participant control context hooks extend their parent hook. Preserve both paths. |
| Serialization | Prefer the existing `Field(exclude_if=...)` pattern where equivalent. Otherwise use one wrap-helper for the repeated operation, with the exact field names supplied by the model. Keep the handler and its return annotation when they define an existing schema. A check against locked Pydantic 2.12.5 showed that two matching dumps can have different serialization-mode schemas. Preserve the explicit null in `DomainProfileBindingModel` and the distinction between null, absent, empty and false. |

Keep mechanics used by top-level models importable without initializing the
`contracts` package facade. Use public names at shared call sites. A public
re-export can preserve an existing import path and class identity. Keep the
current lazy imports where they protect initialization or optional dependencies.
Favor local declarations for real variations over a universal base, a
serializer registry or a schema language layered on top of Pydantic.

## Compatibility constraints

- Preserve Pydantic configuration such as `revalidate_instances`,
  `hide_input_in_errors` and `allow_inf_nan`. Keep validation before and after
  coercion at the same points. Preserve error types, locations, input handling,
  message text and order. A field validator can change these details even when it
  rejects the same inputs as a model validator.
- Compare Python and JSON validation and dumping through public entry points.
  Include existing instances, nested models, unset defaults, aliases and
  include and exclude options. Preservation also covers both JSON Schema modes.
  `uniqueItems` describes the schema and leaves Python enforcement to the model.
  Keep whitespace and input ordering when the current check only rejects input.
- Treat `contracts/schemas/` as normative under ADR-009 and ADR-061.
  `raes_schemas.bundle` owns generation, invariant-path resolution, transform
  order and fresh copies. Keep `schema_constraints`, `schema_factoring` and
  the published-schema reader in their present roles. Preserve every published
  validator path and its callable, even where it names a private method.
  Such a method can delegate shared work while preserving its signature and
  validation phase. Keep paths as literal published identifiers. A callable
  name derived after extraction can change the schema. Preserve definition
  names, references, titles, defaults, discriminators and clause order.
  Keep `schema_resolution` for local pointers in complete schema documents.
  Pydantic's handler resolves references during schema generation.
- Use standard-library `StrEnum` and retain class and member names, values,
  aliases, comparison and hashing behavior, public exports and existing
  serialization. `contracts.runtime_facts._LowercaseNameEnum` supplies
  lowercase `auto()` values to three enums. Their values must survive the
  migration. Keep plain `Enum` uses for other enums and generic enum checks.
- Only the display change from `ClassName.MEMBER` to the value is approved.
  Inspect `str()`, formatting and concatenation at consumers. The
  `realization_observation_demand` concern selector and
  `EvaluationExecutionContract.from_mapping` use string conversion as data.
  Preserve machine comparisons, type-sensitive branches, durable keys and
  digests. Keep explicit `.value` at existing wire boundaries. Enforce UP042 in
  `implementations/python/pyproject.toml` and check all package declarations.

## Cross-cutting gates

| Gate | Incumbents to reuse and behavior to preserve |
| --- | --- |
| Ingress and admission | `raes.parser` and `raes_contracts.json_ingress` retain safe loading, source and version selection, byte, depth and item limits, and rejection of duplicate keys and non-finite numbers. Preserve phase admission in `raes.instantiate` and `raes.materialization`, semantic validation, and the domain profile evaluation budget. Shape validation leaves authority and runtime policy checks with their owners. |
| API and authorization | Keep runtime `control_plane_api/_auth.py`, `control_plane_api_guards`, `control_plane_security.ControlPlaneSecurityConfig` and plan authorization. Retain strict role types, target and subject scope, trusted proxy and bearer rules, request limits, fail-closed defaults and rejection audit. Keep FastAPI and MCP transport checks at their entry points. The HTTP handler checks admission before it returns a validation error. |
| Environment and configuration | Keep `raes.runtime_environment`, `runtime_generated_value`, `raes_contracts.runtime_values` and the manifest configuration registry and binding validators. Preserve literal and source exclusions, portable file-name bounds, producer-private restrictions, and secret-default and finite-number checks. Keep operator secrets outside generated bindings and require redaction where a secret output is allowed. `ControlPlaneConfiguration` retains its runtime option checks. |
| Secrets and host exposure | Keep `secret_references`, `uri_safety`, `runtime_values.enforce_observed_value_redaction`, and the account credential projections in contracts and runtime. Preserve the credential userinfo and secret query rejections, caller-specific URI rules and explicit raw-value withholding. Backend protocols and the injected runtime target are the host boundary under ADR-115. Shared helpers perform only in-process work. Keep references inert and credentials out of argv, new environment bindings, logs and temporary files. |
| Errors, logs and audit | Use `raes_contracts.errors`, `operational_logging` and `diagnostics` under ADR-116. Keep Pydantic failures at their current validation layer and keep exception translation at the existing boundaries. Runtime `_responses.py` and `_operation_routes.py`, CLI `entrypoint` and MCP `server` own error envelopes. Preserve redacted validation details, status codes, diagnostic paths and severity, value-free logs and audit records. Keep the bootstrap import path standard-library-only and Python 3.12 compatible. |
| Storage and workflow | Keep `canonical`, `digests`, `json_serialization` and `immutable_history`. Preserve exact bytes and hash inputs, bounds and integrity checks in the SQLite codec, PostgreSQL store and artifact readers. Keep old records readable. `workflow.contracts`, `workflow.state`, `workflow.semantics` and the runtime Temporal adapters own workflow state, payloads and replay. Preserve transitions, timestamps, revisions and idempotency. |

## Scope and evidence

Schema publication, security policy, storage formats and workflow behavior are
out of scope. Keep controllers, services and repositories at their existing
boundaries. Avoid parallel DTOs, validation layers, exception hierarchies,
logging setup and workflow logic. Keep modules cohesive within ADR-015's cap.

Use the requirement-free route in `.ground-control.yaml` and
`.gc/plan-rules.md`. The structural gate uses `tools/policy/adr_policy.yaml`,
`tools/policy/import_contracts.toml` and `tools/policy/structural_baseline.json`.
ADR-117 and ADR-121 govern dependency direction, cycles, private imports and
class ancestry. Remove or lower baseline entries as the corresponding debt
shrinks.

`tools/check_generated_schemas.py` checks byte identity against publication.
Keep the generated bundle independent of the published files.
Reuse `tools/check_schema_publication.py` and the existing contract fixture,
manifest and runtime boundary tests. Use targeted local checks and leave full
verification to CI.

Only tests that depend on a removed private name may change. Preserve their
behavior assertions through a public interface. Record any retained finding
and the reason in the pull request. Keep the existing behavior and ask the
maintainer where a proposed change requires an exception.

The generated-schema, publication and structural checks passed at the
inspected revision. The local baseline HTTP provider-redaction case
`test_provider_failure_redacts_type_message_chain_and_durable_carriers[validate]`
timed out in `test_issue_1187_control_plane_security_conformance.py`.
