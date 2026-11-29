package language

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// Definition locates one declaration in the authored source.
type Definition struct {
	Name, QualifiedName, Section, Path string
	Range                              source.Range
	Imported                           *authoring.DeclarationSource
}

// MarshalJSON writes the members that the definition carries.
func (d Definition) MarshalJSON() ([]byte, error) {
	record := map[string]any{"name": d.Name, "qualified_name": d.QualifiedName, "section": d.Section, "path": d.Path, "range": d.Range}
	if d.Imported != nil {
		record["path"], record["range"] = d.Imported.Path, d.Imported.Range
		record["module_id"], record["namespace"], record["content_digest"] = d.Imported.ModuleID, d.Imported.Namespace, d.Imported.ContentDigest
		if d.Imported.Source != "" {
			record["source"] = d.Imported.Source
		}
	}
	return json.Marshal(record)
}

// Occurrence locates one use of a symbol.
type Occurrence struct {
	Value string       `json:"value"`
	Path  string       `json:"path"`
	Kind  string       `json:"kind"`
	Range source.Range `json:"range"`
}

// References holds the definitions and occurrences of a symbol.
type References struct {
	Symbol      string
	Definitions []Definition
	Occurrences []Occurrence
}

// References returns the definitions and occurrences of a symbol. A value in
// a purpose-bearing field is an occurrence of a qualified symbol only when it
// resolves to exactly that declaration.
func (s *Service) References(ctx context.Context, request Request, symbol string) (References, error) {
	if err := sizeRefusal(request.Source); err != nil {
		return References{}, err
	}
	found := References{Symbol: symbol, Definitions: []Definition{}, Occurrences: []Occurrence{}}
	if strings.TrimSpace(string(request.Source)) == "" {
		return found, nil
	}
	root, err := checkedSyntax(request)
	if err != nil {
		return References{}, err
	}
	editor, err := s.parser.Editor(ctx, request)
	if err != nil {
		editor = nil
	}
	_, qualified := authoring.QualifiedSection(symbol)
	for _, definition := range s.definitions(root, editor) {
		if qualified && definition.QualifiedName == symbol || !qualified && definition.Name == symbol {
			found.Definitions = append(found.Definitions, definition)
		}
	}
	collectOccurrences(root, nil, occurrenceFilter(editor, symbol, qualified), &found.Occurrences)
	return found, nil
}

// checkedSyntax composes the source with the structural key checks, as the
// reference does. The checks refuse alias cycles before any traversal.
func checkedSyntax(request Request) (source.View, error) {
	checked := source.DefaultOptions()
	checked.Name = request.Name
	if err := source.CheckStructure(request.Source, checked); err != nil {
		return source.View{}, parseRefusal(err)
	}
	root, err := source.ParseSyntax(request.Source, source.DefaultLimits(), request.Name)
	if err != nil {
		return source.View{}, parseRefusal(err)
	}
	return root, nil
}

// definitions returns the authored declarations. A valid document keeps only
// the declarations that its index admits.
func (s *Service) definitions(root source.View, editor *authoring.Editor) []Definition {
	definitions := sectionDefinitions(root, s.parser.SectionFields())
	if editor == nil {
		return definitions
	}
	definitions = mergeDefinitions(definitions, indexedDefinitions(root, editor.Declarations()))
	if editor.Valid() {
		definitions = slices.DeleteFunc(definitions, func(d Definition) bool {
			_, indexed := editor.Declaration(d.QualifiedName)
			return !indexed
		})
	}
	return definitions
}

// occurrenceFilter admits a value that names the symbol. A qualified symbol
// in a purpose-bearing field must resolve to exactly that declaration.
func occurrenceFilter(editor *authoring.Editor, symbol string, qualified bool) func([]string, bool, string) bool {
	spellings := []string{symbol, bareSymbol(symbol)}
	if editor != nil {
		spellings = editor.SymbolSpellings(symbol)
	}
	return func(path []string, mappingKey bool, value string) bool {
		if editor == nil || !qualified {
			return slices.Contains(spellings, value)
		}
		return editor.Admits(symbol, path, mappingKey, value, spellings)
	}
}

func bareSymbol(symbol string) string {
	if _, qualified := authoring.QualifiedSection(symbol); !qualified {
		return symbol
	}
	parts := strings.Split(symbol, ".")
	return parts[len(parts)-1]
}

// sectionDefinitions reads each authored entry of the section mappings,
// including nested entities and variation alternatives and members.
func sectionDefinitions(root source.View, sections []string) []Definition {
	var definitions []Definition
	for _, member := range root.Members() {
		section, _ := member.Key.Scalar()
		if !slices.Contains(sections, section) || member.Value.Kind() != termMapping {
			continue
		}
		definitions = entryDefinitions(section, member.Value, []string{section}, "", definitions)
	}
	return definitions
}

func entryDefinitions(section string, mapping source.View, path []string, prefix string, definitions []Definition) []Definition {
	for _, member := range mapping.Members() {
		if member.Key.Kind() != termScalar {
			continue
		}
		name, _ := member.Key.Scalar()
		location, _ := member.Key.Range()
		entryPath := append(slices.Clone(path), name)
		definitions = append(definitions, Definition{Name: name, QualifiedName: section + "." + prefix + name, Section: section, Path: jsonpointer.FromTokens(entryPath), Range: location})
		if member.Value.Kind() == termMapping {
			definitions = nestedDefinitions(section, member.Value, entryPath, prefix+name+".", definitions)
		}
	}
	return definitions
}

// nestedDefinitions adds the declarations nested below one entry.
func nestedDefinitions(section string, entry source.View, path []string, prefix string, definitions []Definition) []Definition {
	var containers []string
	switch section {
	case "entities":
		containers = []string{"entities"}
	case "variation_points":
		containers = []string{"alternatives", "members"}
	}
	for _, container := range containers {
		nestedPrefix := prefix
		if section == "variation_points" {
			nestedPrefix += container + "."
		}
		if nested := child(entry, container); nested.Kind() == termMapping {
			definitions = entryDefinitions(section, nested, append(slices.Clone(path), container), nestedPrefix, definitions)
		}
	}
	return definitions
}

func child(mapping source.View, key string) source.View {
	for _, member := range mapping.Members() {
		if name, _ := member.Key.Scalar(); member.Key.Kind() == termScalar && name == key {
			return member.Value
		}
	}
	return source.View{}
}

// indexedDefinitions projects typed declarations onto their authored nodes.
// A dictionary declaration is defined by its key; a list record and the
// scenario name are defined by their identifier value.
func indexedDefinitions(root source.View, declarations []authoring.Declaration) []Definition {
	var definitions []Definition
	for _, declaration := range declarations {
		if len(declaration.Tokens) == 0 {
			continue
		}
		definition := Definition{Name: declaration.Address[strings.LastIndex(declaration.Address, ".")+1:], QualifiedName: declaration.Address, Section: declaration.Tokens[0], Path: jsonpointer.FromTokens(declaration.Tokens)}
		if declaration.Origin != nil {
			definition.Imported = declaration.Origin
			definitions = append(definitions, definition)
			continue
		}
		location, ok := definitionRange(root, declaration.Tokens)
		if !ok {
			continue
		}
		definition.Range = location
		definitions = append(definitions, definition)
	}
	return definitions
}

func definitionRange(root source.View, tokens []string) (source.Range, bool) {
	current, key := root, source.View{}
	for _, token := range tokens {
		var ok bool
		key, current, ok = sourceChild(current, token)
		if !ok {
			return source.Range{}, false
		}
	}
	node := key
	if identifierValue(tokens) {
		node = current
	}
	return node.Range()
}

// sourceChild returns the key and value of a mapping member, or the element of a
// sequence at a canonical index. A sequence element has no key.
func sourceChild(current source.View, token string) (source.View, source.View, bool) {
	switch current.Kind() {
	case termMapping:
		for _, member := range current.Members() {
			if name, _ := member.Key.Scalar(); member.Key.Kind() == termScalar && name == token {
				return member.Key, member.Value, true
			}
		}
	case "sequence":
		index, err := strconv.Atoi(token)
		elements := current.Elements()
		if err == nil && decimalToken(token) && index < len(elements) {
			return source.View{}, elements[index], true
		}
	}
	return source.View{}, source.View{}, false
}

func identifierValue(tokens []string) bool {
	return len(tokens) == 1 && tokens[0] == "name" || len(tokens) > 1 && decimalToken(tokens[len(tokens)-2])
}

// mergeDefinitions keeps the first position of each qualified name and the
// typed definition when both exist.
func mergeDefinitions(raw, indexed []Definition) []Definition {
	result := slices.Clone(raw)
	for _, definition := range indexed {
		if index := slices.IndexFunc(result, func(d Definition) bool { return d.QualifiedName == definition.QualifiedName }); index >= 0 {
			result[index] = definition
			continue
		}
		result = append(result, definition)
	}
	return result
}

func collectOccurrences(node source.View, path []string, admits func([]string, bool, string) bool, occurrences *[]Occurrence) {
	switch node.Kind() {
	case termMapping:
		for _, member := range node.Members() {
			token := "?"
			key, isScalar := member.Key.Scalar()
			if member.Key.Kind() == termScalar {
				token = key
			}
			keyPath := append(slices.Clone(path), token)
			if member.Key.Kind() == termScalar && admits(keyPath, true, key) {
				location, _ := member.Key.Range()
				*occurrences = append(*occurrences, Occurrence{Value: key, Path: jsonpointer.FromTokens(keyPath), Kind: "mapping_key", Range: location})
			}
			_ = isScalar
			collectOccurrences(member.Value, keyPath, admits, occurrences)
		}
	case "sequence":
		for i, item := range node.Elements() {
			collectOccurrences(item, append(slices.Clone(path), strconv.Itoa(i)), admits, occurrences)
		}
	case termScalar:
		value, _ := node.Scalar()
		if admits(path, false, value) {
			location, _ := node.Range()
			*occurrences = append(*occurrences, Occurrence{Value: value, Path: jsonpointer.FromTokens(path), Kind: termScalar, Range: location})
		}
	}
}

func decimalToken(token string) bool {
	if token == "" {
		return false
	}
	for _, r := range token {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
