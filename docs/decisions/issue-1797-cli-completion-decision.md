# CLI completion design for issue 1797

Status: accepted.

## Reason

Issue [#1797](https://github.com/OpenRAE/rae/issues/1797) preserves existing command and flag names.
The Python CLI uses Typer.
Typer supplies `--install-completion` and `--show-completion`.
These flags remain part of the Go executable.

Completion lists commands and options.
It also lists value choices and paths.
The existing authoring registry exposes only paths, summaries, and execution functions.
Each leaf declares its options and defaults through `pflag`.
Completion reads those same declarations.
It does not maintain a separate list of authoring commands or options.

## Interfaces

`command/authoring.Parameter` describes each input with Go values.
`Command.Parameters` contains each leaf's parameter descriptions.
`internal/adapter/cli.Parameter` and `Leaf.Parameters` read the existing parser declarations.
They carry names, kinds, and defaults.

They also carry choices and path rules.
They state when a value is required or can repeat.
Choice validation reads the same declarations.
Path checks remain with the existing leaf actions.

`runtime/command.Commands` composes the root and leaf records.
The executable uses this registry for completion and checks command collisions before dispatch.

The replay maps these Go records to the frozen CLI registry.
The replay builds its result from Go records.
It does not read the expected result.
Click class names remain a compatibility projection in the replay package.
They do not enter the public Go API.

## Shell behavior and boundary

The executable prints completion scripts for Bash, Zsh, Fish, PowerShell, and pwsh.
Installation writes to the selected shell's user files.
Installation occurs only when the operator passes `--install-completion`.
Printing and requesting candidates do not write user files or run commands.
Completion does not invoke leaf actions, load source content, acquire modules, or run a target.

Shell scripts pass words as arguments rather than constructing executable input from a candidate.
Candidate text excludes control characters.
Path completion reads directory names only.

```mermaid
flowchart LR
    S[Operator shell] -->|words and completion request| R[Runtime command composition]
    L[Authoring parser declarations] -->|parameter descriptions| R
    R -->|candidate names| S
    R -->|explicit installation only| C[User shell configuration]
```

The shell-to-executable boundary treats words as data.
Tests exercise command, option, choice, and path completion through the executable entry point.
Installation tests use a temporary home directory and check repeated installation.
Existing runtime request and execution limits remain unchanged.
Architecture metadata size budgets remain removed.

The implementation uses the existing [`pflag` declaration and inspection API](https://pkg.go.dev/github.com/spf13/pflag).
No new CLI dependency is required.

<!-- go-api implementations/go/command/authoring bc4e1ad9a2ac107087caccb1d39706c134d9d4c49d7bf72caa86e45a1be9421b -->

<!-- go-api implementations/go/internal/adapter/cli 7ba41fe17487df180586a4a27a505cd508c7e51c39de489f3d7dd9bfd642fba4 -->

<!-- go-api implementations/go/runtime/command c6f4fb89e28dd629c5c531f21d75b0fc935c230d96078e60c2ae3a65feffadf1 -->
