# Validate SDL from Go

Read a local scenario through the public Go SDL package and print its admitted name.
The example creates no runtime, network connection, or infrastructure.
Use the [quickstart](../quickstart.md) for the composed command instead.

## Installation and ownership

The current `go-cutover` checkout holds the source of both owners until #1804.
The prepared documentation uses the implementation and examples in that checkout.
The published Python site remains active until #1804.

| Owner | Module and artifacts |
| --- | --- |
| `OpenRAE/sdl` | `github.com/OpenRAE/rae/implementations/go`; SDL, processor, contracts, portable backend APIs, and `raes-mcp`. |
| `OpenRAE/runtime` | `github.com/OpenRAE/runtime/implementations/go`; execution, HTTP, stores, workers, and the composed `raes` executable. |

The runtime repository supplies the reference implementation, and it imports the public SDL module.
Any conformant runtime can use the same public packages.
The operational examples use the staged import paths in this checkout.
The reference runtime has its own module path for those packages.
The SDL libraries and `raes-mcp` do not need a runtime.
Concrete backend distributions retain their own setup, credentials, native effects, and cleanup.

Use the checked-out module for these preparation exercises.
Do not install another `raes` from the SDL release after extraction.
The repositories have independent versions; matching version numbers do not establish compatibility.
The [release rehearsal](https://github.com/OpenRAE/sdl/blob/go-cutover/docs/decisions/issue-1897-sdl-cutover-rehearsal.md) records the SDL candidate, contract identities, checksums, and installation results.
No Go release exists before #1804.
Do not select `latest` or treat this checkout as a release.

For deployment migration, read the
[cutover reference](https://github.com/OpenRAE/rae/blob/go-cutover/docs/migration/go-cutover.md).
Go does not read Python-written control-plane stores.
The cutover assumes no in-flight Python Temporal histories and reconfirms that premise before activation.

## Before you start

Use Go 1.27.5 and the checkout from the quickstart.
Save its [first scenario](../_static/examples/first-scenario.sdl.yaml) in your working directory.
You need read access to that file and its source directory.

For a separate application, select an exact reviewed RAE module version in `go.mod`.
Do not use a committed local `replace` or a floating branch as release evidence.
The complete example below also runs from the product module during checkout verification.

## Read and validate a file

Save this program as `read-scenario.go`:

```go
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: read-scenario FILE")
		os.Exit(2)
	}
	if err := readScenario(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "SDL validation failed")
		os.Exit(1)
	}
}

func readScenario(path string) error {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	scenario, err := sdl.ParseFile(root.FS(), filepath.Base(path), sdl.DefaultParseOptions())
	if err != nil {
		return err
	}
	fmt.Println(scenario.Document()["name"])
	return nil
}
```

From the quickstart's `first-raes` directory, build against the checked-out module and run the program:

```console
go -C ../implementations/go build -mod=readonly -o ../../first-raes/read-scenario ../../first-raes/read-scenario.go
./read-scenario first-scenario.sdl.yaml
```

Exit `0` prints `first-scenario`.
Exit `1` means that the file could not be read or admitted.
Exit `2` means that the required path argument was absent.
The example reports no private input in its failure message.
Applications can inspect the public diagnostic types when the author needs detailed local feedback.

`ParseFile` composes imports within the supplied filesystem.
The root confines operating-system access to its directory.
Supply the module owner's explicit trust policy when your composition requires it.
Keep default byte, depth, alias, import, and composition limits enabled.

## Validate text already in memory

Use `sdl.Parse(bytes, sdl.DefaultParseOptions())` for an import-free source buffer.
Use `sdl.ParseSources` or `sdl.ParseFile` when imports need additional source files.
An admitted `Scenario` retains its owner; `Document()` returns a separate projection.
Editing that projection does not edit the admitted scenario.
Reparse changed source before compilation.

## Admit a family and inspect identity

Use `sdl.AdmitFamily` to obtain the admitted family consumed by experiment-authoring APIs.
Use `sdl.CanonicalBytes` or `sdl.CanonicalDigest` for the owner's canonical representation.
Canonical identity does not establish behavioral or backend equivalence.
Compilation, planning, and runtime permission remain separate operations.

## Transform an admitted artifact

The public [SDL reference](../api/sdl.md) lists implemented Go entry points.
The [language reference](../api/sdl-semantics.md) describes source edits and diagnostics.
Use the existing language owner for edits and re-admit its output.
Keep the original file until the result and diagnostics pass your review.
Consumers own file transactions, pack layout, persistence, and user-interface behavior.

## Finish

The example returns an in-memory admitted scenario and prints its name.
No backend cleanup is needed.
Remove disposable files when finished.
Continue with [compilation and plan inspection](../sdl/validate-compile-plan.md#compile-the-scenario).
