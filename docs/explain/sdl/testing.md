# SDL testing

Use this guide to select tests for an SDL change.
Complete [contributor setup](../../../CONTRIBUTING.md#set-up-the-repository) first.
Run the commands below from the repository root.
Full suites run in CI/CD only.

## Testing ladder

Select the smallest test that can detect a wrong result.
Use the [coding standards](../reference/coding-standards.md) to classify the change.

1. Use unit tests for parser, model, validator, compiler, and planner behavior.
2. Use property tests for generated inputs and invariants.
3. Use named invariant tests for references, graphs, visibility, and portability.
4. Use the required formal artifacts for the applicable FM level.

Formal tools are outside the ordinary local loop.
The canonical CI graph owns proof replay and its required gate.
See `.github/workflows/canonical-verification.yml` for its current jobs.

## Test suites

### Unit tests (standard run)

For parser or validator changes, select the relevant package and test names:

```shell
go -C implementations/go test ./internal/sdl/source -run 'TestReferenceDecoding' -count=1
```

This test checks source decoding, diagnostics, and source ranges.
The `internal/sdl/authoring` package owns imports, references, and semantic validation.
Exit `0` means the selected cases passed.
It does not qualify a backend or establish complete requirement coverage.

### Fuzz tests (CI only)

CI runs the native Go fuzz targets.
Do not run fuzz suites locally.
For a regression, select a relevant deterministic case from the owning package.
The parser must return a scenario or its documented parse or validation error.

### Full suite

The canonical verification workflow owns full test selection and coverage reduction.
Use the [development workflow](../../DEVELOPMENT_WORKFLOW.md#run-verification) for targeted local commands.
A passing local package does not establish full-suite coverage.

### Example scenarios

Reusable SDL files live in `examples/scenarios/`.
The disk-backed example check is:

```shell
go -C implementations/go test ./sdl -run 'Example|Fixtures' -count=1
```

These tests validate each example against the published authoring schema.
They also check that each published YAML fixture is accepted or refused as its directory states.
The source-profile corpus lives in `contracts/fixtures/sdl/sdl-yaml-v1/`.
The [complex scenario briefs](complex-scenarios.md) explain example design.

A valid example is an authoring input.
It does not prove native deployment or experiment validity.
Exposure, evidence, and participant claims need their own named checks.

## Adding new scenarios

Use the corpus that matches the artifact:

- Put reusable positive examples in `examples/scenarios/*.sdl.yaml`.
- Put published positive and negative fixtures in the `valid/` and `invalid/` directories of `contracts/fixtures/sdl/`.
- Keep synthetic fixtures and other refusal cases beside the rule they test.

Do not put invalid SDL in the positive example corpus.
Use `sdl.ParseFile` or `sdl.Parse` for scenario loading.
These functions perform source checks, model validation, and semantic validation.
Use `sdl.Validate` to read the advisories.
Preserve their documented error types.
Do not create a second corpus root or discovery schema.
