// Command raes-mcp serves the OpenRAE authoring tools over the Model Context
// Protocol on standard input and output. Standard output carries only the
// protocol; value-free log records go to standard error.
package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/OpenRAE/rae/implementations/go/internal/adapter/mcp"
	"github.com/OpenRAE/rae/implementations/go/internal/base/logrecord"
	"github.com/OpenRAE/rae/implementations/go/internal/base/release"
)

func main() {
	os.Exit(run(os.Stdin, os.Stdout, os.Stderr))
}

// run serves one session and returns the exit status: 0 when the client ends
// the session, 1 after an unexpected failure.
func run(in io.ReadCloser, out io.WriteCloser, errOut io.Writer) int {
	handler, err := logrecord.NewHandler(slog.NewTextHandler(errOut, &slog.HandlerOptions{Level: slog.LevelWarn}))
	if err != nil {
		return 1
	}
	logger := slog.New(handler)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server, err := mcp.New(mcp.Options{Release: release.Version(), Logger: logger})
	if err == nil {
		err = server.Serve(ctx, in, out)
	}
	if err != nil && ctx.Err() == nil {
		logger.Error("application stopped after an unexpected error", slog.String("failure", logrecord.Describe(err)))
		return 1
	}
	return 0
}
