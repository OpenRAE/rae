package cli

import (
	"strings"

	"github.com/spf13/pflag"
)

// Parameter describes one operand or option from the leaf's parser declaration.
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

func (s spec) parameters() []Parameter {
	flags := pflag.NewFlagSet("", pflag.ContinueOnError)
	flags.SortFlags = false
	s.define(flags)
	result := make([]Parameter, 0, len(s.operands)+flags.NFlag())
	for _, operand := range s.operands {
		p := Parameter{Name: strings.ToLower(operand), Kind: "path", Required: true, Existing: true}
		if s.textOperands {
			p.Kind, p.Existing = "text", false
		}
		result = append(result, p)
	}
	flags.VisitAll(func(f *pflag.Flag) {
		p := Parameter{Name: strings.ReplaceAll(f.Name, "-", "_"), Options: []string{"--" + f.Name}, Kind: "text"}
		if f.DefValue != "" {
			p.Default = f.DefValue
		}
		switch f.Value.Type() {
		case "bool":
			p.Kind, p.Default = "boolean", f.DefValue == "true"
		case "stringArray":
			p.Multiple, p.Default = true, nil
		}
		if names := f.Annotations["name"]; len(names) > 0 {
			p.Name = names[0]
		}
		if _, ok := f.Annotations["empty-default"]; ok {
			p.Default = ""
		}
		if values := f.Annotations["choices"]; len(values) > 0 {
			p.Kind, p.Choices = "choice", append([]string(nil), values...)
		}
		_, p.Required = f.Annotations["required"]
		if values := f.Annotations["path"]; len(values) > 0 {
			p.Kind, p.Existing = "path", values[0] == "existing"
		}
		result = append(result, p)
	})
	return result
}

func annotate(flags *pflag.FlagSet, name, key string, values ...string) {
	if err := flags.SetAnnotation(name, key, values); err != nil {
		panic(err)
	}
}

func choiceOption(flags *pflag.FlagSet, name string, required bool, choices ...string) {
	annotate(flags, name, "choices", choices...)
	if required {
		annotate(flags, name, "required")
	}
}

func pathOption(flags *pflag.FlagSet, name string, existing bool) {
	value := "any"
	if existing {
		value = "existing"
	}
	annotate(flags, name, "path", value)
}

func (c call) choice(name, value string) string {
	f := c.flags.Lookup(strings.TrimPrefix(name, "--"))
	return choice(name, value, f.Annotations["choices"]...)
}
