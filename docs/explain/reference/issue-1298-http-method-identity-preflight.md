# GOV-922 / issue 1298: extensible HTTP method identity preflight

This is the architecture preflight for 2026-09-18. This note makes the
implementation boundary for issue #1298 smaller. It does not implement the
change. It does not define backend WebDAV support. It does not make a new
concept-authority surface.

## Decision and ownership

`RuntimeApplicationRoute.methods` is a collection of HTTP wire-method
identities. It is not one of these:

- A closed OpenRAE enum.
- A governed `x-<owner>:<term>` vocabulary.
- A list of application capabilities.
- An authorization grant.
- A selector for an executor operation.

ADR-026 and `raes/runtime_application.py` stay the owning contract. The
published SDL schemas must show the same shape for consumers that use only the
schemas.

One parser that the field owns must implement the RFC token grammar and the
compatibility rule. The portable grammar is the ASCII HTTP `token` character
set. A method identity must have 1 to 128 characters. These are not valid:
whitespace, separators outside the set, characters that are not ASCII, control
characters, and more than 128 characters. Validation must not trim the input
to make it valid.

A whole-field `${variable}` reference stays an alternative
for authoring only. Validation runs again after substitution. Keep the
128-character limit at the grammar and schema seam that the field owns. Then a
future change to the limit, with evidence, changes one contract. It does not
change many consumers.

The compatibility rule is deliberately asymmetric:

- The nine names that were admitted before are `GET`, `HEAD`, `POST`, `PUT`,
  `DELETE`, `CONNECT`, `OPTIONS`, `TRACE`, and `PATCH`. Each one maps to its
  current uppercase identity, in any case.
- Each other valid method token stays exactly as written. Its case also stays.
- The check for duplicate method and path pairs runs after this alias mapping.
  Thus `get` collides with `GET`. But `PROPFIND` and `PropFind` stay different.

Do not add to the alias set when a different method becomes common. A future
compatibility alias is an explicit migration decision. It is not growth of a
registry. The list order stays the current document order. Do not sort the
methods, because that adds a digest migration that is not related.

## Canonical incumbents to reuse

| Concern | Existing owner and required treatment |
| --- | --- |
| Model and field validation | `RuntimeApplicationRoute`, `coerce_string_list()`, `is_variable_ref()` and `SDLModel` (`extra="forbid"`). Keep the HTTP-token helper local to the HTTP application boundary. Move it only if another actual HTTP token field needs the identical contract. Do not route this through `GovernedVocabulary`, `parse_runtime_enum_or_var()` or the concept catalog. |
| Route uniqueness | `RuntimeApplicationSurface.validate_surface()` owns route-id and method/path collisions. Compare the normalized method identity and exact path here; do not add a second collision index in parser, compiler or validator. |
| Source ingress | `_yaml_loader.py`, `_source_validation.py`, `_mapping_key_analyzer.py`, `_source_profile.py`, `parser.py` and `_model_diagnostics.py` already provide safe YAML, duplicate-key detection, source limits, structural construction and bounded source diagnostics. Validator messages must describe the rule without echoing the rejected token. |
| Variables and concrete admission | `instantiate.py::_substitute_value()`, `_BoundScenarioContent`, `InstantiatedScenario.model_validate()`, `admit_instantiated_scenario()` and `_safe_model_validation_errors()` already substitute then structurally and semantically revalidate. Do not special-case method variables in the substitution engine. |
| Module composition | `raes.composition` expands models through existing closed scenario models. Method values are not identifiers to namespace and must pass through unchanged before ordinary model revalidation. |
| Compilation and comparison | `realization_runtime_concern_profiles.py` and `realization_typed_runtime_projection.py` own the `runtime-applications` projection; `realization_recursive_constraints.py` and `raes_contracts.realization_structure` own recursive comparison. Preserve exact post-alias scalar identity; do not introduce a compiler-only method map or silently case-fold observed values. |
| Canonical snapshots | `canonical.py`, `InstantiatedScenarioSnapshot`, RFC 8785 serialization and `canonical_instantiated_sdl_digest()` own canonical bytes and snapshot admission. Round trips must preserve extension case. The compatibility alias happens before canonicalization, never during digesting or legacy snapshot migration. |
| Published schemas | The hand-governed files under `contracts/schemas/` are normative; `raes_contracts.contracts.bundle::schema_bundle()`, `tools/generate_contract_schemas.py` and `tools/check_generated_schemas.py` must produce identical output. Authoring schemas allow token-or-variable; instantiated, snapshot and materialized schemas allow only concrete tokens. Express non-empty collections, item grammar, the chosen length bound and uniqueness wherever JSON Schema can enforce them. |
| Schema publication | Every changed published schema needs its matching `contracts/schema-publication/entries/*.json` `last_change` summary and content hash, checked by `tools/check_schema_publication.py`. Do not hand-change a schema without its model/source parity and ledger entry. |
| Errors and diagnostics | Reuse `SDLParseError`, `SDLValidationError`, `SDLInstantiationError`, `_model_diagnostics.py`, `Diagnostic` and `portable_diagnostic_payload()`. No new exception hierarchy or HTTP-specific error envelope. Parser and instantiation errors must remain bounded and value-free because some control-plane conflict paths expose `str(ValueError)`. |
| Workflow | Reuse `.ground-control.yaml`, `.gc/plan-rules.md`, `tools/check_repo_policy.py`, `tools/check_requirement_governance.py`, `tools/verify_all.py` and the configured nox checks. This is GOV-922 work; Release Please owns `CHANGELOG.md` and the version. |

## Cross-cutting security and runtime layers

| Layer | Guardrail |
| --- | --- |
| YAML/JSON and config shape | Preserve UTF-8/input/depth/node/alias limits, safe YAML, duplicate key/member rejection, strict model keys and whole-field variable grammar. Direct Pydantic and schema-only ingress must enforce the same method item grammar; scalar-to-list compatibility may reuse `coerce_string_list()` but must not split, strip or uppercase extension tokens. |
| Authentication and authorization | Route inventory is descriptive input and creates no control-plane principal, entitlement, route access, selected operation or backend permission. Existing `ControlPlaneSecurityConfig`, API `_auth.py`, planner authorization and operation admission remain unchanged. |
| Sensitive values and environment | A method token is not a secret reference, environment binding, URI or command. Do not consult environment variables, files, registries or networks while parsing it. Invalid-token diagnostics and audit reasons must not reproduce attacker-controlled values. Existing route disclosure/exposed-field sensitivity and redaction rules remain intact. |
| OS/process exposure | Method acceptance must never construct argv, shell text, executable names, imports, paths or backend handler selection. Any later executor support must use its existing fixed invocation and config interface. It must also use explicit backend capability plus selected-operation admission. Credentials stay out of argv, logs and errors. |
| Error envelopes and observability | Keep `_model_diagnostics.py` escaping/bounds, `_safe_model_validation_errors()` value-free projection, API redacted request errors, bounded audit queues and stable diagnostic envelopes. Log only stable reason/code and owned address, never the supplied method value or raw model payload. No new telemetry is required. |
| Persistence | No new store, migration table, cache or registry is warranted. Authored, instantiated and materialized documents plus canonical snapshots use their existing codecs. Historical uppercase built-ins retain meaning; do not rewrite stored digests or teach the legacy snapshot migrator a current-model normalization. |

## Contract and compatibility guardrails

- Use one owner for the grammar and normalization. It drives Python and the
  generated JSON Schema. Do not keep separate regexes in tests, parser,
  compiler, and schemas.
- Schema acceptance must agree with direct model construction, parsing,
  instantiation, and snapshot admission. This includes anchors on the full
  string. It also includes rejection of a trailing newline or control
  character.
- Keep these checks:
  - `route_id` and URL-path validation.
  - Method lists that are not empty.
  - Duplicate route IDs.
  - Duplicate method and path bindings after the alias mapping.
  - Limits on parameters and responses.
  - Rejection of legacy classification.
  - Sensitivity controls.
  - Validation of services on the same node.
  - Agreement with the proxy upstream.
- Keep the `RuntimeApplicationRouteUpstreamScheme` HTTP/HTTPS enum narrow. It
  describes the scheme from the proxy to the origin. It does not show that
  route methods are closed.
- When the parser accepts a method, this means only that OpenRAE can show and
  compare an observed method. It does not prove observation or application
  support. It does not prove authorization, backend capability, or a
  successful run.
- Validate the two important negative cases. First, do not repair invalid token
  characters. Second, do not force valid extension identities through the
  `x-<owner>:<term>` grammar of the governed vocabulary.

## Required conformance boundaries

The regression tests must cover these paths:

- Authoring parse and direct model construction.
- Variable substitution, and rejection after substitution.
- Composition from files.
- Instantiated admission.
- Projection and comparison of runtime applications.
- Canonical serialization and the snapshot round trip.
- Agreement between Python and the schemas.

The tests must cover these cases:

- `PROPFIND`.
- Two valid private identities that are different only in case.
- The legacy built-in aliases.
- Empty lists and duplicate lists.
- Binding collisions after the alias mapping.
- Failures for whitespace, control characters, characters that are not ASCII,
  and separators.
- The length limit.
- Diagnostics that do not show values.

The current tests for proxy, path, route-id, service reference,
disclosure/redaction, and selected operations are regression boundaries. Do not
replace their behavior.

## Non-goals and anti-patterns

- No HTTP-method controlled-vocabulary catalog or `Enum`.
- No `x-<owner>:<term>` spelling for wire tokens and no generic extension bag.
- No WebDAV provisioning, request dispatch, scanner, route probing or automatic
  observation.
- No claim that a backend can execute every admitted method.
- No redesign of application protocols, proxy upstreams, service bindings,
  published ports, authorization, vulnerabilities or participant visibility.
- No new parser, schema registry, canonicalizer, comparison engine, exception
  hierarchy, logger, API route, persistence layer or workflow.
- No silent rewrite of historical snapshots/digests and no sorting migration
  hidden inside this identity correction.
