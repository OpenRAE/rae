// Package command composes the raes executable from authoring and runtime commands.
package command

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
)

// Logging is process state. Serialize root invocations and restore the host's
// logger after each one; leaf commands continue to receive explicit streams.
var rootLogging sync.Mutex //nolint:gochecknoglobals // Immutable compiled data or a synchronized process-level cache.

// Run dispatches one invocation and returns its process exit status.
func Run(ctx context.Context, args []string, streams authoring.Streams, version string) int {
	return runRoot(ctx, args, streams, version)
}

func runRoot(ctx context.Context, args []string, streams authoring.Streams, version string) (status int) {
	if streams.Out == nil {
		streams.Out = io.Discard
	}
	if streams.Err == nil {
		streams.Err = io.Discard
	}
	if streams.In == nil {
		streams.In = strings.NewReader("")
	}
	rootLogging.Lock()
	defer rootLogging.Unlock()
	previous := slog.Default()
	defer slog.SetDefault(previous)
	level := slog.LevelWarn
	logger := func() {
		slog.SetDefault(slog.New(slog.NewTextHandler(streams.Err, &slog.HandlerOptions{Level: level})))
	}
	logger()
	defer func() {
		if recover() != nil {
			slog.ErrorContext(ctx, "application stopped after an unexpected error")
			status = 70
		}
	}()
	commands := Commands()
	if mode := completionMode(); mode != "" {
		return completeRequest(mode, args, commands, streams)
	}
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		arg := args[0]
		if arg == "--" {
			args = args[1:]
			break
		}
		var status int
		var done bool
		args, status, done = rootOption(ctx, arg, args[1:], streams, version, func(next slog.Level) { level = next; logger() })
		if done {
			return status
		}
	}
	return dispatchRoot(ctx, args, streams, commands)
}

func dispatchRoot(ctx context.Context, args []string, streams authoring.Streams, commands []authoring.Command) int {
	if len(args) == 0 {
		return rootHelp(streams.Out, nil, 2)
	}
	leaves := commands[1:]
	for _, leaf := range leaves {
		if len(args) >= len(leaf.Path) && slices.Equal(args[:len(leaf.Path)], leaf.Path) {
			return leaf.Run(ctx, args[len(leaf.Path):], streams)
		}
	}
	if args[len(args)-1] == helpOption {
		prefix := args[:len(args)-1]
		if !knownGroup(prefix, leaves) {
			return rootUsage(streams.Err, "No such command: "+strings.Join(prefix, " "))
		}
		return rootHelp(streams.Out, prefix, 0)
	}
	return rootUsage(streams.Err, "No such command: "+strings.Join(args, " "))
}

func rootOption(ctx context.Context, arg string, args []string, streams authoring.Streams, version string, setLevel func(slog.Level)) ([]string, int, bool) {
	switch {
	case arg == versionOption || arg == "-V":
		return args, printVersion(streams.Out, version), true
	case arg == helpOption:
		return args, rootHelp(streams.Out, nil, 0), true
	case arg == showCompletionOption || arg == installCompletionOption:
		return args, shellCompletion(ctx, arg == installCompletionOption, streams), true
	case arg == "--log-level" || strings.HasPrefix(arg, "--log-level="):
		return logLevelOption(arg, args, streams, setLevel)
	default:
		return args, rootUsage(streams.Err, "No such option: "+arg), true
	}
}

func logLevelOption(arg string, args []string, streams authoring.Streams, setLevel func(slog.Level)) ([]string, int, bool) {
	_, value, inline := strings.Cut(arg, "=")
	if !inline {
		if len(args) == 0 {
			return args, rootUsage(streams.Err, "Missing value for '--log-level'."), true
		}
		value, args = args[0], args[1:]
	}
	levels := map[string]slog.Level{"DEBUG": slog.LevelDebug, "INFO": slog.LevelInfo, warningLevel: slog.LevelWarn, "ERROR": slog.LevelError, "CRITICAL": slog.LevelError + 4}
	level, ok := levels[strings.ToUpper(value)]
	if !ok {
		return args, rootUsage(streams.Err, "Invalid value for '--log-level'."), true
	}
	setLevel(level)
	return args, 0, false
}

func printVersion(out io.Writer, version string) int {
	if version == "" {
		version = "0.0.0+unknown"
	}
	if _, err := fmt.Fprintln(out, "raes "+version); err != nil {
		return outputFailure()
	}
	return 0
}

func rootHelp(out io.Writer, prefix []string, status int) int {
	var lines strings.Builder
	fmt.Fprintf(&lines, "Usage: raes %s[OPTIONS] COMMAND [ARGS]...\n\n  OpenRAE SDL and runtime CLI.\n\nOptions:\n", strings.Join(append(slices.Clone(prefix), ""), " "))
	if len(prefix) == 0 {
		lines.WriteString("  --version, -V  Show version and exit.\n  --log-level [DEBUG|INFO|WARNING|ERROR|CRITICAL]\n  --install-completion  Install completion for the current shell.\n  --show-completion  Show completion for the current shell.\n")
	}
	lines.WriteString("  --help  Show this message and exit.\n\nCommands:\n")

	seen := map[string]bool{}
	for _, leaf := range Commands()[1:] {
		if len(leaf.Path) > len(prefix) && slices.Equal(leaf.Path[:len(prefix)], prefix) {
			name := leaf.Path[len(prefix)]
			if !seen[name] {
				fmt.Fprintln(&lines, "  "+name)
				seen[name] = true
			}
		}
	}
	if _, err := io.WriteString(out, lines.String()); err != nil {
		return outputFailure()
	}
	return status
}

func rootUsage(out io.Writer, message string) int {
	if _, err := fmt.Fprintf(out, "Usage: raes [OPTIONS] COMMAND [ARGS]...\nTry 'raes --help' for help.\n\nError: %s\n", message); err != nil {
		return outputFailure()
	}
	return 2
}

func knownGroup(prefix []string, leaves []authoring.Command) bool {
	if slices.Equal(prefix, []string{runtimeGroup}) || slices.Equal(prefix, []string{runtimeGroup, "store"}) {
		return true
	}
	for _, leaf := range leaves {
		if len(leaf.Path) > len(prefix) && slices.Equal(leaf.Path[:len(prefix)], prefix) {
			return true
		}
	}
	return false
}

func outputFailure() int { slog.Error("application stopped after an unexpected error"); return 70 }
