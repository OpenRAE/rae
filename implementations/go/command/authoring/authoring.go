// Package authoring exports the authoring leaf commands that the runtime
// raes command composes (issue #1825). Each record identifies one leaf and
// its implementation. Run gets the leaf arguments, keeps the leaf's argument
// parsing, help, diagnostics and output, and returns its exit status. It
// never calls os.Exit and never changes process streams.
package authoring

import (
	"context"
	"io"

	"github.com/OpenRAE/rae/implementations/go/internal/adapter/cli"
	"github.com/OpenRAE/rae/implementations/go/internal/base/release"
)

// Streams are the standard streams of one leaf run.
type Streams struct {
	In       io.Reader
	Out, Err io.Writer
}

// Command is one authoring leaf command.
type Command struct {
	Parameters []Parameter
	Path       []string
	Summary    string
	Run        func(context.Context, []string, Streams) int
}

// Commands returns new records, so one host cannot change the registry of
// another. Relative paths resolve against the process directory.
func Commands() []Command {
	leaves := cli.Leaves(cli.Host{Release: release.Version()})
	commands := make([]Command, 0, len(leaves))
	for _, leaf := range leaves {
		run := leaf.Run
		parameters := make([]Parameter, len(leaf.Parameters))
		for i, p := range leaf.Parameters {
			parameters[i] = Parameter(p)
		}
		commands = append(commands, Command{
			Parameters: parameters,
			Path:       append([]string(nil), leaf.Path...),
			Summary:    leaf.Summary,
			Run: func(ctx context.Context, args []string, streams Streams) int {
				return run(ctx, args, cli.Streams{In: streams.In, Out: streams.Out, Err: streams.Err})
			},
		})
	}
	return commands
}

// Parameter describes one operand or option from the leaf's parser declaration.
// Kind is text, boolean, choice, or path. An empty Options slice denotes an
// operand. Default is nil, a string, or a bool. Each registry owns its slices.
type Parameter struct {
	Name     string
	Options  []string
	Kind     string
	Default  any
	Required bool
	Multiple bool
	Choices  []string
	Existing bool
}
