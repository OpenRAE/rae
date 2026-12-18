package command

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

// Commands returns independent root and leaf descriptions used by completion
// and command dispatch. The root has an empty Path and no Run function.
// Group paths are the proper prefixes of leaf paths.
func Commands() []authoring.Command {
	commands := []authoring.Command{{Parameters: []authoring.Parameter{
		{Name: "version", Options: []string{versionOption, "-V"}, Kind: booleanParameter},
		{Name: "log_level", Options: []string{"--log-level"}, Kind: "choice", Default: warningLevel, Choices: []string{"DEBUG", "INFO", warningLevel, "ERROR", "CRITICAL"}},
		{Name: "install_completion", Options: []string{installCompletionOption}, Kind: booleanParameter},
		{Name: "show_completion", Options: []string{showCompletionOption}, Kind: booleanParameter},
	}}}
	commands = append(commands, authoring.Commands()...)
	for _, verb := range []string{checkVerb, "backup", "restore"} {
		parameters := []authoring.Parameter{{Name: "store_path", Kind: pathParameter, Required: true}}
		if verb != checkVerb {
			parameters = append(parameters, authoring.Parameter{Name: "backup_path", Kind: pathParameter, Required: true})
			if verb == "restore" {
				parameters[0], parameters[1] = parameters[1], parameters[0]
			}
		}
		parameters = append(parameters,
			authoring.Parameter{Name: "target", Options: []string{"--target"}, Kind: "text", Required: true},
			authoring.Parameter{Name: "run_scope", Options: []string{"--run-scope"}, Kind: "text", Required: true})
		if verb != checkVerb {
			parameters = append(parameters, authoring.Parameter{Name: "replace", Options: []string{"--replace"}, Kind: booleanParameter, Default: false})
		}
		commands = append(commands, authoring.Command{Path: []string{runtimeGroup, "store", verb}, Parameters: parameters,
			Run: func(ctx context.Context, args []string, streams authoring.Streams) int {
				return store.RunMaintenance(ctx, append([]string{verb}, args...), streams.Out, streams.Err)
			}})
	}
	if err := validateCommands(commands); err != nil {
		panic(err)
	}
	return commands
}

func validateCommands(commands []authoring.Command) error {
	seen := map[string]bool{}
	for _, command := range commands {
		path := strings.Join(command.Path, " ")
		if seen[path] {
			return errors.New("duplicate command")
		}
		seen[path] = true
		if err := validateCommand(command); err != nil {
			return err
		}
	}
	for _, a := range commands {
		if commandShadowsGroup(a, commands) {
			return errors.New("command shadows group")
		}
	}
	return nil
}

func commandShadowsGroup(a authoring.Command, commands []authoring.Command) bool {
	if len(a.Path) == 0 {
		return false
	}
	for _, b := range commands {
		if len(b.Path) > len(a.Path) && slices.Equal(a.Path, b.Path[:len(a.Path)]) {
			return true
		}
	}
	return false
}

func validateCommand(command authoring.Command) error {
	if len(command.Path) > 0 && command.Run == nil {
		return errors.New("missing command action")
	}
	for _, part := range command.Path {
		if part == "" || strings.HasPrefix(part, "-") || strings.ContainsAny(part, " \t\r\n") {
			return errors.New("invalid command path")
		}
	}
	return validateOptions(command.Parameters)
}

func validateOptions(parameters []authoring.Parameter) error {
	options := map[string]bool{helpOption: true}
	for _, p := range parameters {
		for _, option := range p.Options {
			if options[option] {
				return errors.New("invalid option registry")
			}
			options[option] = true
		}
	}
	return nil
}
