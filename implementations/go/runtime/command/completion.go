package command

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
)

func completionMode() string { return os.Getenv("_RAES_COMPLETE") }

func completeRequest(mode string, args []string, commands []authoring.Command, streams authoring.Streams) int {
	if !slices.Contains([]string{bashCompletion, zshCompletion, fishCompletion, powershellCompletion, pwshCompletion}, mode) {
		return 1
	}
	direct := len(args) > 0
	words := args
	if !direct {
		words = completionWords(mode)
	}
	if len(words) == 0 {
		words = []string{""}
	}
	candidates := completionCandidates(commands, words[:len(words)-1], words[len(words)-1])
	if !direct && mode == fishCompletion && os.Getenv("_TYPER_COMPLETE_FISH_ACTION") == "is-args" {
		if len(candidates) == 0 {
			return 1
		}
		return 0
	}
	if !direct && mode == zshCompletion {
		candidates = legacyZshCandidates(candidates)
	}

	for _, candidate := range candidates {
		if !direct && strings.Contains(mode, "powershell") {
			candidate += "::: "
		}
		if _, err := fmt.Fprintln(streams.Out, candidate); err != nil {
			return outputFailure()
		}
	}
	return 0
}

func legacyZshCandidates(candidates []string) []string {
	if len(candidates) == 0 {
		return []string{"_files"}
	}
	for i, candidate := range candidates {
		candidates[i] = "'" + strings.ReplaceAll(candidate, "'", "'\\''") + "'"
	}
	return []string{"compadd -- " + strings.Join(candidates, " ")}
}

func completionWords(mode string) []string {
	if mode == bashCompletion {
		words := splitCompletionWords(os.Getenv("COMP_WORDS"))
		index, err := strconv.Atoi(os.Getenv("COMP_CWORD"))
		if err != nil || index < 1 {
			return []string{""}
		}
		// Do not allocate from a supplied index: an absent current word is empty.
		if index >= len(words) {
			return append(words[min(1, len(words)):], "")
		}
		return words[1 : index+1]
	}
	line := os.Getenv("_TYPER_COMPLETE_ARGS")
	words := splitCompletionWords(line)
	if len(words) > 0 {
		words = words[1:]
	}
	if strings.Contains(mode, "powershell") || mode == pwshCompletion {
		current := os.Getenv("_TYPER_COMPLETE_WORD_TO_COMPLETE")
		if current != "" && len(words) > 0 {
			words = words[:len(words)-1]
		}
		return append(words, current)
	}
	if strings.HasSuffix(line, " ") || len(words) == 0 {
		words = append(words, "")
	}
	return words
}

// splitCompletionWords parses shell words without evaluating substitutions.
// An unfinished quote or escape is valid while the operator is typing.
func splitCompletionWords(line string) []string {
	var result []string
	var word strings.Builder
	var quote rune
	escaped, started := false, false
	for _, r := range line {
		switch {
		case escaped:
			word.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, started = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, started = r, true
		case unicode.IsSpace(r):
			if started {
				result = append(result, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if escaped {
		word.WriteByte('\\')
	}
	if started {
		result = append(result, word.String())
	}
	return result
}

type completionPosition struct {
	path       []string
	parameters []authoring.Parameter
	expecting  *authoring.Parameter
	operands   int
	literal    bool
}

func completionCandidates(commands []authoring.Command, args []string, incomplete string) []string {
	position := completionPosition{parameters: commands[0].Parameters}
	for _, arg := range args {
		position.consume(commands, arg)
	}
	if position.expecting != nil {
		return parameterCandidates(*position.expecting, incomplete)
	}
	if !position.literal {
		if values, ok := inlineCandidates(position.parameters, incomplete); ok {
			return values
		}
	}
	return positionalCandidates(commands, position.path, position.parameters, position.operands, incomplete, position.literal)
}

func (p *completionPosition) consume(commands []authoring.Command, arg string) {
	if p.expecting != nil {
		p.expecting = nil
		return
	}
	if !p.literal && arg == "--" {
		p.literal = true
		return
	}
	if !p.literal && strings.HasPrefix(arg, "-") {
		name, _, inline := strings.Cut(arg, "=")
		option := findOption(p.parameters, name)
		if option != nil && option.Kind != booleanParameter && !inline {
			p.expecting = option
		}
		return
	}
	next := append(slices.Clone(p.path), arg)
	if parameters := commandParameters(commands, next); parameters != nil {
		p.path, p.parameters = next, parameters
	} else {
		p.operands++
	}
}

func findOption(parameters []authoring.Parameter, name string) *authoring.Parameter {
	for i, p := range parameters {
		if slices.Contains(p.Options, name) {
			return &parameters[i]
		}
	}
	return nil
}

func inlineCandidates(parameters []authoring.Parameter, incomplete string) ([]string, bool) {
	name, value, inline := strings.Cut(incomplete, "=")
	if !inline {
		return nil, false
	}
	p := findOption(parameters, name)
	if p == nil {
		return nil, false
	}
	values := parameterCandidates(*p, value)
	for i := range values {
		values[i] = name + "=" + values[i]
	}
	return values, true
}

func commandParameters(commands []authoring.Command, path []string) []authoring.Parameter {
	for _, command := range commands {
		if slices.Equal(command.Path, path) {
			return command.Parameters
		}
		if len(command.Path) > len(path) && slices.Equal(command.Path[:len(path)], path) {
			return []authoring.Parameter{}
		}
	}
	return nil
}

func positionalCandidates(commands []authoring.Command, path []string, parameters []authoring.Parameter, operands int, incomplete string, literal bool) []string {
	if !literal && strings.HasPrefix(incomplete, "-") {
		candidates := []string{helpOption}
		for _, p := range parameters {
			candidates = append(candidates, p.Options...)
		}
		return filteredCandidates(candidates, incomplete)
	}
	var candidates []string
	for _, command := range commands {
		if len(command.Path) > len(path) && slices.Equal(command.Path[:len(path)], path) {
			candidates = append(candidates, command.Path[len(path)])
		}
	}
	if p := operandAt(parameters, operands); p != nil {
		candidates = append(candidates, parameterCandidates(*p, incomplete)...)
	}
	return filteredCandidates(candidates, incomplete)
}

func operandAt(parameters []authoring.Parameter, index int) *authoring.Parameter {
	for i, p := range parameters {
		if len(p.Options) > 0 {
			continue
		}
		if index == 0 {
			return &parameters[i]
		}
		index--
	}
	return nil
}

func parameterCandidates(p authoring.Parameter, incomplete string) []string {
	if p.Kind != pathParameter {
		return filteredCandidates(p.Choices, incomplete)
	}
	dir, prefix := filepath.Split(incomplete)
	search := dir
	if search == "" {
		search = "."
	}
	entries, err := os.ReadDir(search)
	if err != nil {
		return nil
	}
	var candidates []string
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) || strings.HasPrefix(entry.Name(), ".") && !strings.HasPrefix(prefix, ".") {
			continue
		}
		value := dir + entry.Name()
		if entry.IsDir() {
			value += string(filepath.Separator)
		}
		candidates = append(candidates, value)
	}
	return filteredCandidates(candidates, incomplete)
}

func filteredCandidates(candidates []string, prefix string) []string {
	result := []string{}
	for _, candidate := range candidates {
		if strings.HasPrefix(candidate, prefix) && !strings.ContainsFunc(candidate, unicode.IsControl) {
			result = append(result, candidate)
		}
	}
	slices.Sort(result)
	return slices.Compact(result)
}
