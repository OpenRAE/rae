// Command goverify runs the native repository verification graph.
package main

import (
	"context"
	"io"
	"os"
	"os/signal"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/verification"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	return verification.Run(ctx, args, stdin, stdout, stderr)
}
