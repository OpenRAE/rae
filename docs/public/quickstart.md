# Validate your first scenario

Build the Go `raes` command and validate a small Scenario Description Language (SDL) file.
The result is `validate: success`.
This exercise uses public example data and local files.
It needs no account, deployment backend, or runtime credentials.

These are prepared Go instructions for the combined launch.
The published Python release remains supported until issue #1804 performs the cutover.
Read [installation and ownership](guides/go.md#installation-and-ownership) before selecting release artifacts.

## Install OpenRAE

Use Go 1.27.5, Git, and Bash on Linux x86_64.
The [product module](https://github.com/OpenRAE/sdl/blob/go-cutover/implementations/go/go.mod) records the required toolchain.
The build needs access to the repository's locked Go dependencies.
The validation exercise then runs locally.

From a new working directory, build the prepared command:

```console
git clone --branch go-cutover https://github.com/OpenRAE/sdl.git
cd rae
export GOENV=off GOWORK=off GOTOOLCHAIN=local
go version
git rev-parse HEAD
mkdir -p .cache
go -C implementations/go build -mod=readonly -o ../../.cache/raes ./cmd/raes
export PATH="$PWD/.cache:$PATH"
mkdir first-raes
cd first-raes
```

Continue only if each command exits with code `0`.
If the toolchain differs, install the repository's admitted Go version before building.
Do not change the module version or disable dependency checks to bypass a failure.
The extraction imports the completed runtime into its repository.
The staged executable remains here until #1804 removes that source copy.
After cutover, `OpenRAE/runtime` supplies `raes`; `OpenRAE/sdl` supplies `raes-mcp`.

Keep this shell and directory open for both lessons.
An unversioned checkout build reports `raes 0.0.0+unknown` with `raes --version`.
That output is not a released artifact identity.

## Save the scenario

Copy this complete example into `first-scenario.sdl.yaml` in your working directory:

{{< first-scenario >}}

Keep the indentation as shown.
The `nodes` section declares one network and one host.
The `infrastructure` section requests one instance of each and links the host to the network.

## Validate the file

Run this command from the same directory:

```console
raes semantic validate first-scenario.sdl.yaml
```

The command exits with code `0` and prints:

```text
validate: success
```

If the command cannot find the file, check its name and your working directory.
If validation fails, compare your copy with the complete example, including indentation.
Add `--output json` when another program needs the result.

OpenRAE checked the structure and current semantic rules.
It created no infrastructure and ran no participant.
Validation alone establishes no deployment result or scientific conclusion.
Continue with the [first-scenario tutorial](tutorials/first-scenario.md) in this same environment.

Delete the disposable scenario copies and exercise directory when finished.
No backend cleanup is needed.
