// Command raes composes the RAES authoring and runtime commands.
package main

import (
	"context"
	"os"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
	"github.com/OpenRAE/rae/implementations/go/runtime/command"
	"github.com/OpenRAE/rae/implementations/go/runtime/release"
)

func main() {
	os.Exit(command.Run(context.Background(), os.Args[1:], authoring.Streams{In: os.Stdin, Out: os.Stdout, Err: os.Stderr}, release.Version()))
}
