# Inspect and format a scenario

Change the host's RAM request, correct an invalid reference, and inspect the accepted declarations.
Use the Go command and local file from the [quickstart](../quickstart.md).
The commands below need no backend or network access.

## Continue in your working directory {#prepare-the-repository-environment}

Keep the quickstart shell open in `first-raes`.
Your directory contains `first-scenario.sdl.yaml`, and `raes` is on `PATH`.
The commands below change only your local copy.

## Change the memory request

Increase the request from 2 GiB to 4 GiB:

```console
sed 's/ram: 2 GiB/ram: 4 GiB/' first-scenario.sdl.yaml > edited.sdl.yaml
mv edited.sdl.yaml first-scenario.sdl.yaml
raes semantic validate first-scenario.sdl.yaml
```

The final command exits with code `0` and prints `validate: success`.
The parser accepted the changed resource request.
No host received that RAM: this is still an authored declaration.
The two nodes remain the network and host declarations.

## Reject and correct a reference

Deliberately link the host to a network that does not exist:

```console
sed 's/      - lab-network/      - missing-network/' first-scenario.sdl.yaml > edited.sdl.yaml
mv edited.sdl.yaml first-scenario.sdl.yaml
```

The edit exits with code `0` and prints nothing.
Now validate the file:

```console
raes semantic validate first-scenario.sdl.yaml
```

This command exits with code `1`.
It prints `validate: invalid` to standard output and the diagnostic to standard error:

```text
validate: invalid
error [sdl.validation] SDL semantic validation reported errors.
```

The YAML structure still parses, but the network reference is invalid.
Restore the declared network name:

```console
sed 's/      - missing-network/      - lab-network/' first-scenario.sdl.yaml > edited.sdl.yaml
mv edited.sdl.yaml first-scenario.sdl.yaml
```

The edit exits with code `0` and prints nothing.
Validate the corrected file:

```console
raes semantic validate first-scenario.sdl.yaml
```

The command exits with code `0` and prints:

```text
validate: success
```

The 4 GiB RAM request remains in the accepted scenario.

## Check the file format

Check the layout of your corrected file:

```console
raes sdl format --check first-scenario.sdl.yaml
```

The command exits with code `1` and writes this line to standard error:

```text
first-scenario.sdl.yaml: not canonical
```

The file is valid, but its text differs from the formatter's canonical layout.
This result is different from the invalid reference above.
Run `raes sdl format --help` to see the formatter options.

Save the formatted output to a separate file:

```console
raes sdl format first-scenario.sdl.yaml > canonical.sdl.yaml
raes sdl format --check canonical.sdl.yaml
```

The final command exits with code `0` and prints nothing.
The first command also returns status `0`; its output goes to `canonical.sdl.yaml`.
Keep the input and output paths different to prevent shell redirection from emptying the input.
Formatting creates no infrastructure.

## Inspect the admitted declarations

Inspect the corrected scenario:

```console
raes semantic inspect first-scenario.sdl.yaml --contract sdl-yaml/v1 --output json
```

The command exits with code `0` and prints JSON.
Find `"status": "success"` and `"scenario_name": "first-scenario"`.
The payload reports `"declaration_count": 5`.
It lists the scenario, two nodes, and two infrastructure declarations.
The output also identifies the effective validation profiles.
See the [semantic command guide](../guides/cli.md) for the result fields and exit statuses.

You changed a resource request, observed rejection, recovered, and checked the accepted file's layout.
These operations validate and inspect declarations.
They do not compile a plan, deploy resources, or establish runtime results.
Scientific conclusions require evidence beyond this exercise.

## Explore a larger scenario

Continue with [validate, compile, and inspect a scenario plan](../sdl/validate-compile-plan.md) to examine a planning result.
For exact fields, use the [SDL schema](https://github.com/OpenRAE/sdl/tree/go-cutover/contracts/schemas/sdl).
For the relationship between declarations and execution, read [OpenRAE concepts](../concepts.md).

The [example catalogue](https://github.com/OpenRAE/sdl/blob/main/examples/README.md) gives purposes, required support, and limits for larger examples.
[Backend ownership](../backends.md) identifies the separate distributions responsible for concrete deployment and native execution.
