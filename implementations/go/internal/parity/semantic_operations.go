package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"io"

	"github.com/OpenRAE/rae/implementations/go/internal/app/semantic"
)

// semanticCommand is the adapter binding of one recorded raes semantic call.
type semanticCommand struct {
	operation, name, contract, policy, transform string
	// human is the reference CLI's default output; its text stdout is not a JSON observation.
	human bool
}

// semanticOperationRunner binds recorded arguments and files, then renders the
// shared service result. It holds no semantic decisions.
func semanticOperationRunner() Runner {
	service, loadErr := semantic.New()
	return func(ctx context.Context, c Case) (json.RawMessage, error) {
		if loadErr != nil {
			return nil, loadErr
		}
		bound, ok := semanticArguments(c.Args)
		if !ok {
			return formatEnvelope(2, nil)
		}
		var input io.Reader
		name := bound.name
		if name == "-" {
			name = "stdin.bin"
		}
		if raw, present := c.Files[name]; present {
			input = bytes.NewReader(raw)
		}
		result := service.Run(ctx, semantic.Command{Operation: bound.operation, Contract: bound.contract, MigrationPolicy: bound.policy, Transform: bound.transform, Input: input})
		if bound.human {
			return formatEnvelope(result.Status.ExitCode(), nil)
		}
		projected, err := machineJSON(result)
		if err != nil {
			return nil, err
		}
		return formatEnvelope(result.Status.ExitCode(), projected)
	}
}

func semanticArguments(args []string) (semanticCommand, bool) {
	bound := semanticCommand{contract: termSdlYamlV1, policy: "reject", human: true}
	if len(args) < 3 || args[0] != termSemantic {
		return bound, false
	}
	bound.operation = args[1]
	switch bound.operation {
	case "parse", "validate", "normalize", "resolve", "compile", "transform", "inspect", commandConformance:
	default:
		return bound, false
	}
	name, arguments, ok := operationArguments(args[2:], true)
	if !ok {
		return bound, false
	}
	bound.name = name
	for _, argument := range arguments {
		if !bound.option(argument.name, argument.value) {
			return bound, false
		}
	}
	return bound, true
}

func (c *semanticCommand) option(option, value string) bool {
	switch option {
	case "--contract":
		c.contract = value
	case "--migration-policy":
		if value != "accept" && value != "reject" {
			return false
		}
		c.policy = value
	case "--output":
		if value != termJSON && value != "human" {
			return false
		}
		c.human = value == "human"
	case "--transform":
		if c.operation != termTransform || value != termCanonical && value != "format" {
			return false
		}
		c.transform = value
	default:
		return false
	}
	return true
}
