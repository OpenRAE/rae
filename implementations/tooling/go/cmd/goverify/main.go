// Command goverify runs the native repository verification graph.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/verification"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	status := verification.Run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}
