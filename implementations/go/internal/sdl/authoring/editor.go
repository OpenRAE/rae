package authoring

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// DeclarationSource records where an imported declaration was authored.
type DeclarationSource struct {
	Path, ModuleID, ContentDigest, Source string
	Namespace                             []string
	Range                                 source.Range
}

// Declaration describes one indexed declaration. Tokens is empty for a
// name-only entry of an incomplete document.
type Declaration struct {
	Address, Kind, ModelPath  string
	Tokens                    []string
	Referenceable, Targetable bool
	Origin                    *DeclarationSource
}

// CompletionItem is one editor completion candidate.
type CompletionItem struct{ Label, Kind, Detail, InsertText string }

// Editor is a request-local view of normalized, possibly incomplete source.
// A document that validates structurally resolves references with the same
// index and rules as semantic validation. An incomplete document resolves
// through a partial index of the entries that validate alone, plus the names
// of the other entries. A partial view grants no semantic admission.
type Editor struct {
	parser *Parser
	data   map[string]any
	model  map[string]any
	// trial is the authored data of the model: all data when complete, the
	// entries that validate alone otherwise, and nil when they do not validate.
	trial     map[string]any
	baseline  *relationshipTrial
	complete  bool
	index     *declarationIndex
	operating *declarationIndex
	source    *source.Document
	hints     map[string][]string
}

// Editor loads normalized source for editor operations. Empty source is an
// empty document. A source refusal keeps its structured findings.
func (p *Parser) Editor(ctx context.Context, request Request) (*Editor, error) {
	if err := ctx.Err(); err != nil {
		return nil, fault.New(fault.Operational, "sdl-operation-canceled", err)
	}
	editor := &Editor{parser: p, data: map[string]any{}, index: emptyIndex()}
	if strings.TrimSpace(string(request.Source)) == "" {
		return editor, nil
	}
	parsed, value, hints, err := p.normalizedSource(request.Source, request.Name)
	if err != nil {
		return nil, err
	}
	editor.source, editor.data, editor.hints = parsed, value, hints
	if model, ok := p.editorModel(value, hints, parsed); ok {
		editor.complete, editor.model, editor.trial = true, model, value
		editor.index = orderedDeclarations(model, nil)
		editor.operating = operatingScopeIndex(model)
		return editor, nil
	}
	editor.model, editor.trial = p.partialModel(value, hints, parsed)
	editor.index = orderedDeclarations(editor.model, nil)
	editor.addEntryNames()
	return editor, nil
}

// Data returns a copy of the normalized source data.
func (e *Editor) Data() map[string]any { return object(cloneTree(e.data)) }

// Valid reports whether the document validates structurally.
func (e *Editor) Valid() bool { return e.complete }

// normalizedSource decodes strict source and applies shorthand and migration
// rules, before model construction.
func (p *Parser) normalizedSource(raw []byte, name string) (*source.Document, map[string]any, map[string][]string, error) {
	parsed, err := source.Decode(raw, p.options(name, "reject"))
	if err != nil {
		return nil, nil, nil, err
	}
	if revision, present := object(parsed.Value())["semantic_revision"]; present && revision != "raes-progressive-semantics/v1" {
		return nil, nil, nil, invalid()
	}
	value := object(parsed.NormalizedValue())
	hints := map[string][]string{}
	if err = shorthands(value, hints); err != nil {
		return nil, nil, nil, err
	}
	if _, err = migrateVM(value, parsed, "reject", name); err != nil {
		return nil, nil, nil, err
	}
	return parsed, value, hints, nil
}

// editorModel returns the defaulted model of a structurally valid document.
func (p *Parser) editorModel(value map[string]any, hints map[string][]string, parsed *source.Document) (map[string]any, bool) {
	_, modelData, err := p.construct(object(cloneTree(value)), authoringContract, hints, parsed)
	if err != nil || len(modelData) == 0 {
		return nil, false
	}
	var model map[string]any
	if json.Unmarshal(modelData, &model) != nil {
		return nil, false
	}
	return model, true
}

// partialModel validates each top-level entry with the metadata fields, then
// the union of the entries that validate alone. It returns the model and the
// union, or an empty model and nil when the union does not validate.
func (p *Parser) partialModel(value map[string]any, hints map[string][]string, parsed *source.Document) (map[string]any, map[string]any) {
	base := map[string]any{}
	for name, field := range value {
		if !slices.Contains(p.editor.Sections, name) {
			base[name] = field
		}
	}
	union := object(cloneTree(base))
	for _, section := range p.editor.Sections {
		if field, present := value[section]; present {
			p.keepValidEntries(union, base, section, field, hints, parsed)
		}
	}
	model, ok := p.editorModel(union, hints, parsed)
	if !ok {
		return map[string]any{}, nil
	}
	return model, union
}

// keepValidEntries adds to union each entry of a section that validates alone
// with the base fields. A section that is not a declaration map is one entry.
func (p *Parser) keepValidEntries(union, base map[string]any, section string, field any, hints map[string][]string, parsed *source.Document) {
	entries, isMap := field.(map[string]any)
	if !isMap || !slices.Contains(declarationSections(), section) {
		candidate := object(cloneTree(base))
		candidate[section] = field
		if _, ok := p.editorModel(candidate, hints, parsed); ok {
			union[section] = field
		}
		return
	}
	for name, entry := range entries {
		candidate := object(cloneTree(base))
		candidate[section] = map[string]any{name: entry}
		if _, ok := p.editorModel(candidate, hints, parsed); !ok {
			continue
		}
		kept := object(union[section])
		if kept == nil {
			kept = map[string]any{}
		}
		kept[name] = entry
		union[section] = kept
	}
}

// addEntryNames gives each top-level entry that the partial index lacks a
// name-only declaration. Infrastructure keys mirror node names, so they get
// no bare alias.
func (e *Editor) addEntryNames() {
	for _, section := range e.parser.editor.Sections {
		category := sectionCategory(section)
		category.declared = category.declared || category.target
		entries, ok := e.data[section].(map[string]any)
		if !category.declared || !ok {
			continue
		}
		keys := make([]string, 0, len(entries))
		for name := range entries {
			keys = append(keys, name)
		}
		slices.Sort(keys)
		for _, name := range keys {
			address := section + "." + name
			if _, present := e.index.declarations[address]; present {
				continue
			}
			alias := name
			if section == infrastructureField {
				alias = ""
			}
			named := sectionCategory(section)
			named.collisionKind = declarationKind(section)
			e.index.add(address, alias, named)
		}
	}
}

func emptyIndex() *declarationIndex {
	return &declarationIndex{aliases: map[string]map[string]declaration{}, addresses: map[string]bool{}, declarations: map[string]declaration{}}
}

// Declarations returns the indexed declarations, ordered by address.
func (e *Editor) Declarations() []Declaration { return e.index.records() }

// Declarations returns the declaration records of an admitted document,
// ordered by address.
func (d *Document) Declarations() ([]Declaration, error) {
	if !d.Validated() {
		return nil, semanticInvalid()
	}
	return d.semantic.index.records(), nil
}

// records projects the index without exposing its mutable state.
func (d *declarationIndex) records() []Declaration {
	addresses := make([]string, 0, len(d.declarations))
	for address := range d.declarations {
		addresses = append(addresses, address)
	}
	slices.Sort(addresses)
	result := make([]Declaration, 0, len(addresses))
	for _, address := range addresses {
		entry := d.declarations[address]
		path := strings.Join(entry.tokens, ".")
		if len(entry.tokens) == 0 {
			path = address
		}
		result = append(result, Declaration{
			Address: address, Kind: entry.collisionKind, ModelPath: path,
			Tokens: slices.Clone(entry.tokens), Referenceable: entry.declared, Targetable: entry.target,
		})
	}
	return result
}

// Resolve returns the candidates of a value for one domain token, as the field
// resolver of semantic validation does. Operating scope uses its derived index.
func (e *Editor) Resolve(value, domain string) []string {
	if domain == operatingScopeDomain {
		if e.operating == nil {
			return nil
		}
		return sortedKeys(e.operating.aliases[value])
	}
	purposes, ok := domainPurposes(domain)
	if !ok {
		return nil
	}
	result := e.index.referenceResult(value, purposes)
	if len(result.eligible) == 0 {
		return nil
	}
	return result.domain
}

// Spellings returns the aliases that denote the same declarations as a symbol.
func (e *Editor) Spellings(symbol string) []string {
	targets := e.index.aliases[symbol]
	if len(targets) == 0 {
		return []string{symbol}
	}
	var spellings []string
	for alias, candidates := range e.index.aliases {
		for address := range candidates {
			if _, shared := targets[address]; shared {
				spellings = append(spellings, alias)
				break
			}
		}
	}
	slices.Sort(spellings)
	return spellings
}

// Declaration returns the declaration at an exact canonical address.
func (e *Editor) Declaration(address string) (Declaration, bool) {
	entry, ok := e.index.declarations[address]
	if !ok {
		return Declaration{}, false
	}
	path := strings.Join(entry.tokens, ".")
	if len(entry.tokens) == 0 {
		path = address
	}
	return Declaration{Address: address, Kind: entry.collisionKind, ModelPath: path, Tokens: slices.Clone(entry.tokens), Referenceable: entry.declared, Targetable: entry.target}, true
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// cloneTree copies decoded JSON-like data, so trial edits never change the source.
func cloneTree(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			result[key] = cloneTree(item)
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for i, item := range typed {
			result[i] = cloneTree(item)
		}
		return result
	default:
		return value
	}
}

// SourceDiagnostics returns copies of the source and migration advisories.
func (d *Document) SourceDiagnostics() []source.Diagnostic {
	if d == nil {
		return nil
	}
	return copySourceDiagnostics(d.warnings)
}

func copySourceDiagnostics(items []source.Diagnostic) []source.Diagnostic {
	result := slices.Clone(items)
	for i := range result {
		result[i].AuthoredKeys = slices.Clone(result[i].AuthoredKeys)
		if result[i].Related != nil {
			related := *result[i].Related
			result[i].Related = &related
		}
	}
	return result
}

// SourceView returns a read-only cursor over the checked authored source.
// Its key order is the authored order.
func (d *Document) SourceView() source.View {
	if d == nil || d.source == nil {
		return source.View{}
	}
	return d.source.View()
}
