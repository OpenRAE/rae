# Migrate Python API consumers {#validate-sdl-from-python}

The Go cutover removes the Python import API.
There is no replacement Python distribution.
Use the [Go library guide](go.md), [command-line guide](cli.md), or [HTTP guide](control-plane.md) for the corresponding Go surface.
The [migration reference](https://github.com/OpenRAE/sdl/blob/go-cutover/docs/migration/go-cutover.md) records publisher and persistence boundaries.
This page retains the published Python guide address.

## Before you start

Use the [Go quickstart](../quickstart.md) for a tested checkout and local scenario.
Keep historical Python stores separate; Go does not resume their runs.

## Read and validate a file

Use the bounded Go `sdl.ParseFile` procedure in the [Go guide](go.md#read-and-validate-a-file).
The supplied filesystem and module trust policy govern imported source.

## Validate text already in memory

Use [Go source-buffer admission](go.md#validate-text-already-in-memory).
Re-admit changed source before compilation.

## Admit an import-free experiment family

Use [Go family admission](go.md#admit-a-family-and-inspect-identity).
Admission grants no permission to execute a trial.

## Transform an admitted artifact

Read the [Go transformation boundary](go.md#transform-an-admitted-artifact).
Consumers retain file transactions, report review, and persistence ownership.

## Finish

Continue with [compilation and plan inspection](../sdl/validate-compile-plan.md#compile-the-scenario).
Historical Python signatures remain in the versioned source history.
Do not treat this migration page as a Python installation procedure.
