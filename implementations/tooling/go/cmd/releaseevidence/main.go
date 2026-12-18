// Command releaseevidence builds and admits native release artifacts.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/release"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	status := release.Run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}
