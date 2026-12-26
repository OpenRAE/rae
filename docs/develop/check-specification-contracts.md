# Check specifications and contracts

Compare a local checkout with its exact specifications and published schemas.
These checks do not deploy a backend or qualify a live service.
OpenRAE/sdl owns the portable artifacts and admission checks.
Each backend distribution owns its native effects and cleanup.

## Prepare the checkout

Use the [repository setup](../../CONTRIBUTING.md#set-up-the-repository).
Run these commands from the repository root.
They describe the development checkout, not a published release.

1. Record the revision with `git rev-parse HEAD`.
2. Complete the Go toolchain setup.
3. Select the exact reference for the artifact under review.

Use the [SDL reference](../../specs/sdl/README.md) for authored meaning.
Use the [schema index](../../contracts/schemas/README.md) for portable shape.
Use the [formal index](../../specs/formal/README.md) for invariants and evidence limits.

## Check authority and catalog agreement

Run each relevant check:

```shell
go -C implementations/tooling/go run ./cmd/policycheck \
  -tool authority-boundary -repo-root "$PWD"
go -C implementations/tooling/go run ./cmd/researchcheck \
  -tool sdl-catalog-parity -repo-root "$PWD"
go -C implementations/tooling/go run ./cmd/policycheck \
  -tool schema-publication -repo-root "$PWD" -base-rev origin/dev
```

`origin/dev` is the fetched integration revision used for comparison.
Use the base revision that applies to your change.
Exit `0` means that the selected structural checks passed.
A nonzero result names a mismatch or an unavailable prerequisite.
Read the diagnostic before you edit either authority or implementation.

The authority check compares roots and registered artifact families.
The catalog check compares SDL prose tables, published schemas, and the Go registries.
The publication check compares the schema inventory and compatibility with the base revision.
None of these checks proves deployed backend behavior.

## Compare generated bindings

Run the read-only comparison:

```shell
contractgen="$(mktemp -d)/contractgen"
go -C implementations/tooling/go build -o "$contractgen" ./cmd/contractgen
"$contractgen" -check
```

The command generates the Go bindings and the embedded corpus in memory.
It compares the complete file set and exact bytes with the checked-in output.
Exit `0` means that the generated output matches the published schemas.
It does not prove semantic conformance beyond that equality.

If the command reports drift, compare the published schema with the generated output.
Keep published authority under the existing contract review rules.
Do not overwrite published files to clear a mismatch.
Run the command without `-check` to write the generated output after a reviewed schema change.
It does not write into `contracts/schemas/`.

## Check fixture behavior

Select only the tests for the fixture family you changed.
For example, check the raw YAML corpus with:

```shell
go -C implementations/go test ./sdl \
  -run '^(TestPublishedSDLFixturesKeepTheirResult|TestMigrationFixturesNeedAnExplicitPolicy)$'
```

These tests check acceptance, rejection, and explicit migration of checked-in YAML.
JSON Schema checks normalized objects after source decoding.
It cannot check YAML duplicate keys, directives, tags, or alias limits.

For JSON contract fixtures, keep derived seals separate from the literal payload.
Use `implementations/go/conformance` and
`implementations/go/contract/admission` where the test requires them.
Leave invalid fixtures unchanged.
A structurally valid fixture can still fail contextual admission.

## Check prose and rendered pages

Run the existing writing check on explicit changed paths:

```shell
go -C implementations/tooling/go run ./cmd/goverify docs-prose \
  -repo-root "$PWD" specs/README.md contracts/README.md
```

Replace the two paths with the maintained prose you changed.
Follow the [style guide](../explain/reference/documentation-style-guide.md) for meaning and STE review.
Examine repository pages in a local Markdown view.
Check headings, links, retained fragments, diagram alternatives, and keyboard focus.
Use `make -C docs docs-local` for public pages.
Full documentation, proof, integration, fuzz, and completion suites run in CI/CD.

Keep the revision, commands, results, corrections, and remaining limits in the PR.
One successful check does not establish the stronger claims in a formal specification.
