// Command researchcapture records, replays, and publishes immutable research captures.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	status := researchcapture.Run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(status)
}
