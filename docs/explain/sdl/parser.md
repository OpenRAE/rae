# SDL parser behavior

The parser (`implementations/go/internal/sdl/authoring`) transforms raw YAML into a validated
`Scenario` object through `sdl-yaml/v1` decoding, source-marked safe
composition, canonical-field validation, shorthand expansion, and typed model
construction.

Untrusted consumers use `sdl.ParseSources`. See
[Supplied-Source Parsing](supplied-source-parsing.md) and the
[issue #1757 consumer-parse preflight](issue-1757-consumer-parse-preflight.md).

This layer is intentionally about syntax, normalization, and structural model
construction. It is usually an `FM0` surface under the repository's
[coding standards](../reference/coding-standards.md). Parser work normally
needs ordinary tests. It does not need state-machine modeling or solver-backed
formal artifacts, unless it also adds new semantic invariants above raw syntax.
The mapping-key gate is `FM1`; portable declaration identity, canonical-address
injectivity, and cross-stage coherence are `FM2`. Table-driven, property, and
differential tests pin grammar parity, ambiguity rejection, literal-map
preservation, and processor/runtime agreement.

## Canonical fields and migration

Canonical SDL structural fields use exact lower-case `snake_case`:

- `name` is canonical; `Name` is migration syntax.
- `start_time` is canonical; `start-time` is migration syntax.
- `semantic_version` is canonical; `Semantic-Version` is migration syntax.

Declaration identities are preserved exactly but must already use the portable
local-id grammar `^[a-z0-9][a-z0-9_-]{0,63}$` (node local ids have a 35-character
maximum). The parser never lowercases or sanitizes an invalid id. Native/data
map keys such as entity facts remain under their own contracts.

```yaml
# "my-switch" is a portable declaration id; structural field "type" is exact.
nodes:
  my-switch:
    type: switch
```

Ordinary parsing is strict. Callers doing a deliberate conversion can select
`sdl.AcceptMigration` or use `raes sdl format`; each recognized rewrite
produces a source-ranged `sdl.noncanonical_field` or
`sdl.noncanonical_merge` warning. The formatter emits strict, typed, longhand
YAML and never invents identifier renames.

Field aliases do not imply precedence. Writing both `Name` and `name`, or both
`password-strength` and `password_strength`, in one structural mapping is a
fatal `sdl.mapping_key_conflict`. Exact duplicates are also fatal in
user-defined and native maps, but distinct valid declaration ids such as
`web-app` and `web_app` remain distinct.

The check runs over the composed YAML node graph before the parser builds a
native mapping, so it retains both authored spellings and source ranges. YAML
anchors remain supported. Strict parsing rejects a `<<` merge. Explicit
migration accepts a `<<` merge only when all inherited and local effective keys
are disjoint. The parser rejects cyclic aliases.

## Source profile

`sdl-yaml/v1` is UTF-8, exactly one YAML 1.2.2 document, and uses Core-schema
scalar resolution. Explicit tags/directives, non-string keys, non-finite or
non-JSON values, cyclic aliases, and resource-budget exhaustion fail before
model construction. The YAML 1.1 words `yes`, `no`,
`on`, and `off` remain strings. The normative rules and exact budgets are in
`specs/sdl/document-model.md`.

## Shorthand expansion

Several shorthand forms are expanded before model construction:

| Shorthand | Expands To |
|-----------|------------|
| `source: "pkg-name"` | `source: {name: "pkg-name", version: "*"}` |
| `infrastructure: {node: 3}` | `infrastructure: {node: {count: 3}}` |
| `roles: {admin: "username"}` | `roles: {admin: {username: "username"}}` |
| `features: [svc-a, svc-b]` (on nodes) | `features: {svc-a: "", svc-b: ""}` |

Source expansion only applies to actual SDL `source` fields. It does not apply
inside `relationships` and `agents`, where `source` is a plain string reference.
It also does not apply to user-defined map keys that have the name `source`.

Shorthand expansion also works when the shorthand value is a full variable
placeholder. For example, `infrastructure: {web: ${replicas}}` expands to
`infrastructure: {web: {count: ${replicas}}}`.

## Variables

Full-value `${var_name}` placeholders and embedded `${var_name}` tokens are
preserved as literal strings during parsing. Variable names use the same
portable local-id grammar. Structural validation accepts placeholders only in
fields whose owning contract permits parameterization. The parser does not
substitute variables or evaluate expressions, and no placeholder may define or
rename an SDL identity.

The intended boundary is:

- **Concrete identifiers**: mapping keys that define named scenario elements such as `nodes.web`, `features.apache`, `accounts.db-admin`, `relationships.app-to-db`
- **Variable-backed values**: attributes on those elements such as hostnames, ports, counts, CIDRs, paths, timings, descriptions, and other field values

So a hostname may come from `${hostname}`, but a node key like `web` may not.

## Duration grammar

Script and event times accept the documented OCR time units:

- `y`, `year`
- `mon`, `month`
- `w`, `week`
- `d`, `day`
- `h`, `hour`
- `m`, `min`, `minute`
- `s`, `sec`, `second`
- `ms`, `us`/`µs`, `ns`

Durations may be written with spaces or `+` separators, such as `1h 30min`
or `1m+30`. Sub-second values are rounded up to whole seconds, so `1 ms`
parses as `1`. Negative numeric durations are rejected rather than silently
coerced.

## Format and schema boundaries

The parser accepts one source profile:

- **`sdl-yaml/v1`:** top-level `name` plus SDL sections under the source rules above.

Older metadata/mode-based scenario YAMLs are intentionally rejected. They must
be migrated to SDL before parsing.

`contracts/schemas/sdl/sdl-authoring-input-v1.json` validates the normalized,
typed authoring object after source decoding and shorthand expansion. It is not
a raw-YAML grammar and cannot validate tags, aliases, duplicate keys, scalar
resolution, or source limits. Canonical shipped examples use longhand values so
their strict decoded object validates against it directly.

## Validation pipeline

1. **Source-profile preflight** — enforce UTF-8 size, tokens, aliases, and YAML 1.2 Core rules
2. **Safe YAML composition** — build a source-marked standard-tag node graph
3. **Mapping-key preflight** — reject exact/canonical collisions and migration syntax by default
4. **Safe construction** — construct JSON-domain native values only after ambiguity checks
5. **Typed normalization** — expand shorthands and normalize declared field values
6. **Model construction** — structural validation (types, ranges, required fields)
7. **Module expansion** — resolve descriptor-bearing file-backed imports with explicit namespaces and one aggregate composition budget
8. **Declaration indexing** — retain typed provenance, reject canonical-address collisions, and build aliases
9. **Semantic validation** — exact cross-reference checks plus variable-reference checks (see [validation.md](validation.md))

After success, `sdl.Validate` can still return non-fatal advisories (for example, for compute nodes without explicit `resources`).

## API

```go
package example

import (
    "context"
    "os"

    "github.com/OpenRAE/rae/implementations/go/sdl"
    "github.com/OpenRAE/rae/implementations/go/sdl/language"
)

func inspect(ctx context.Context, source, legacy []byte) error {
    options := sdl.DefaultParseOptions()

    // Parse from bytes. Parse from a file in an explicit directory.
    scenario, err := sdl.Parse(source, options)
    if err != nil {
        return err
    }
    if _, err = sdl.ParseFile(os.DirFS("."), "scenario.sdl.yaml", options); err != nil {
        return err
    }

    // Structural validation only (skip cross-reference checks).
    if _, err = sdl.AuthoredScenario(source, options); err != nil {
        return err
    }

    // Explicit legacy conversion; ordinary parsing remains strict.
    formatted, err := language.Format(sdl.SourceContext{Root: "old.sdl.yaml", RootBytes: legacy}, options)
    if err != nil || formatted.Status == "invalid" {
        return err
    }

    // Versioned semantic identity requires successful semantic validation.
    if _, err = sdl.CanonicalDigest(scenario); err != nil {
        return err
    }

    // Instantiation returns the closed portable artifact. A snapshot passes
    // the same admission gate before compilation.
    concrete, err := sdl.Instantiate(scenario, nil)
    if err != nil {
        return err
    }
    snapshot, err := sdl.CanonicalBytes(concrete)
    if err != nil {
        return err
    }
    identity, err := sdl.CanonicalDigest(concrete)
    if err != nil {
        return err
    }
    _, err = sdl.AdmitSnapshotWithContext(ctx, snapshot, identity)
    return err
}
```

Use `sdl.ParseFile(...)` for SDL that uses top-level `imports:`. Import
expansion is file-backed and deterministic, so in-memory `sdl.Parse(...)`
rejects module/import composition by design. The tests
`implementations/go/processor/determinism_test.go` show this determinism. They
run the `parse → instantiate → compile` pipeline more than once over
representative scenarios, including a module-import scenario. The compiled
output is byte-identical.

Top-level composition supports:

- explicit `module` descriptors on every imported unit
- `imports` using backward-compatible `path:` or canonical `source:`
- `source:` classes `local:`, `oci:`, and `locked:`
- repo-owned trust and resolution files:
  - `raes.lock.json`
  - `raes-trust.yaml`

`sdl.ParseFile(...)` reads files by pathname and trusts the workspace policy.
Do not use it for untrusted input. Use `sdl.ParseSources(...)` for that input:

```go
package example

import (
    "errors"

    "github.com/OpenRAE/rae/implementations/go/sdl"
)

// importCode returns, for example, "sdl.import.digest-missing".
func importCode(root, lock, module []byte) string {
    _, err := sdl.ParseSources(map[string][]byte{
        "sdl/pack.sdl.yaml":            root,
        "sdl/raes.lock.json":           lock,
        "sdl/kits/web/module.sdl.yaml": module,
    }, "sdl/pack.sdl.yaml", sdl.DefaultParseOptions())

    var refusal interface{ Code() string }
    if errors.As(err, &refusal) {
        return refusal.Code()
    }
    return ""
}
```

The operation reads only the supplied bytes. Each import at each depth must:

- be `local:`
- have a `sha256:` digest pin
- match exactly one record in the `raes.lock.json` of the directory of its
  importing document

The operation never reads `raes-trust.yaml`. The result passed full semantic
validation.

Import `source:` values are not treated as ordinary SDL package-source
shorthand. They are resolved by the composition layer, not expanded into
`{name, version}` package dictionaries.

Every import supplies one portable `namespace`; filenames and source paths are
never converted into identity. Composition alone creates dotted qualified
names and the reserved `__private` segment. Raw dotted declaration keys are
invalid, including when migration acceptance is enabled.

## Error types

Each refusal is an error with a stable `Code()`, a `Category()`, and value-free
text. Use `errors.As` to read them. `Diagnostics()` returns the findings.

- **Source and structure:** YAML syntax errors and structural validation failures.
  - Mapping-key diagnostics carry a stable code, a JSON Pointer, and source ranges.
  - Invalid declaration keys and scalar ids use `sdl.identifier.invalid` and do
    not echo the invalid spelling.
  - Other model failures use `sdl.model.invalid`. They do not echo the input.
- **Import:** the code of each import refusal is an `sdl.import.*` value, such as
  `sdl.import.lock-mismatch`
  (see [ADR-119](../../decisions/adrs/adr-119-consumer-parse-of-supplied-sdl-sources.md)).
- **Semantic:** the code is `sdl-semantic-invalid`. `Diagnostics()` lists all
  issues.

Imported-unit typed-model failures use the same bounded `sdl.model.invalid`
diagnostics as root declarations, with the imported source file and field
pointer. These cases also return a field diagnostic:

- a malformed import version constraint
- a blank import version or module version
- an import version or module version longer than 256 characters

An imported unit with a removed scoring section gets the same ADR-073 error as a
root document. `module.ResolveLock` and `raes sdl resolve` validate the root
document as `sdl.ParseFile` does before they resolve imports. They write no
lockfile for a root that this validation rejects.

Authored behavior refs using the reserved `__private` segment fail before
composition; generated private refs remain valid in expanded SDL.
See [behavior composition](../../decisions/issue-297-behavior-authoring.md) for
reference scope, compatibility, and the authoring/runtime boundary.
