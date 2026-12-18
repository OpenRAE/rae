package cli

import (
	"context"
	"io"
	"os"
	"strings"

	"github.com/spf13/pflag"

	"github.com/OpenRAE/rae/implementations/go/internal/app/semantic"
)

// sdlContract is the default contract selector of the semantic leaves.
const sdlContract = "sdl-yaml/v1"

const (
	outputHuman = "human"
	outputJSON  = "json"
)

type semanticOptions struct {
	contract, output, policy, transform string
}

func (h Host) semantic(operation, summary string) Leaf {
	return h.leaf(spec{path: []string{groupSemantic, operation}, summary: summary, textOperands: true, operands: []string{"SOURCE"},
		define: func(flags *pflag.FlagSet) func(context.Context, call) int {
			options := &semanticOptions{}
			flags.StringVar(&options.contract, "contract", sdlContract, "Explicit versioned contract id.")
			if operation == "transform" {
				flags.StringVar(&options.transform, "transform", "", "Closed transform profile.")
				choiceOption(flags, "transform", true, "canonical", "format")
			}
			flags.StringVar(&options.output, "output", outputHuman, "Presentation: human or json.")
			flags.StringVar(&options.policy, "migration-policy", "reject", "Source migration policy: accept or reject.")
			choiceOption(flags, "output", false, outputHuman, outputJSON)
			choiceOption(flags, "migration-policy", false, "reject", "accept")

			return func(ctx context.Context, c call) int { return c.semantic(ctx, operation, flags, *options) }
		}})
}

func (c call) semantic(ctx context.Context, operation string, flags *pflag.FlagSet, options semanticOptions) int {
	for _, message := range []string{
		c.choice("--output", options.output),
		c.choice("--migration-policy", options.policy),
	} {
		if message != "" {
			return c.usage(message)
		}
	}
	if operation == "transform" {
		if !flags.Changed("transform") {
			return c.usage("Missing option '--transform'.")
		}
		if message := c.choice("--transform", options.transform); message != "" {
			return c.usage(message)
		}
	}
	service, err := semantic.New()
	if err != nil {
		return unexpected(ctx, []string{groupSemantic, operation}, err)
	}
	input, closeInput := c.semanticInput(c.operands[0])
	defer closeInput()
	result := service.Run(ctx, semantic.Command{Operation: operation, Contract: options.contract, MigrationPolicy: options.policy, Transform: options.transform, Input: input})
	return c.renderSemantic(ctx, result, options.output == outputJSON)
}

// semanticInput returns the source; "-" selects standard input. The file
// opens at the first read, so the service checks the contract selector
// before it touches the source. An absent or unreadable source fails that
// read, which the service reports as a bounded input failure.
func (c call) semanticInput(source string) (io.Reader, func()) {
	if source == "-" {
		return c.streams.In, noClose
	}
	input := &deferredFile{name: c.path(source)}
	return input, input.close
}

// deferredFile opens a file at its first read.
type deferredFile struct {
	name string
	file *os.File
	err  error
}

func (d *deferredFile) Read(p []byte) (int, error) {
	if d.file == nil && d.err == nil {
		d.file, d.err = os.Open(d.name)
	}
	if d.err != nil {
		return 0, d.err
	}
	return d.file.Read(p)
}

func (d *deferredFile) close() {
	if d.file != nil {
		_ = d.file.Close()
	}
}

func (c call) renderSemantic(ctx context.Context, result semantic.Result, asJSON bool) int {
	if asJSON {
		if err := c.writeJSON(result); err != nil {
			return unexpected(ctx, []string{groupSemantic, result.Operation}, err)
		}
		return result.Status.ExitCode()
	}
	text := result.Operation + ": " + string(result.Status) + "\n"
	if content, ok := result.Payload["content"].(string); ok {
		text = content
		if !strings.HasSuffix(content, "\n") {
			text += "\n"
		}
	}
	if status := c.output(ctx, groupSemantic, text); status != 0 {
		return status
	}
	for _, finding := range result.Diagnostics {
		c.errorf("%s [%s] %s", finding.Severity, finding.Code, finding.Message)
	}
	return result.Status.ExitCode()
}
