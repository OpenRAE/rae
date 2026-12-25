package authoring

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

const (
	admittedOpenReason = "explicitly admitted open/underspecified concern; not backend-realization permission"
	authorDeclared     = "author-declared"
)

var specificityToken = regexp.MustCompile(`[^.\[\]]+|\[\d+\]`)

// Specificity adds an open record for each admitted path without a classification
// record. It reports each path that names no field, member or item of the document.
func (d *Document) Specificity(admittedOpenPaths []string) (map[string]ExplicitnessRecord, []string, error) {
	records := d.Explicitness()
	if !d.Validated() {
		return nil, nil, semanticInvalid()
	}
	var refused []string
	for _, supplied := range admittedOpenPaths {
		path := strings.TrimSpace(supplied)
		if path == "" {
			refused = append(refused, "Cannot classify open specificity for an empty path")
			continue
		}
		addressed, err := d.addressesModel(path)
		if err != nil {
			return nil, nil, err
		}
		if !addressed {
			refused = append(refused, fmt.Sprintf("Cannot classify open specificity for '%s': path does not resolve to a model surface", path))
			continue
		}
		if _, present := records[path]; !present {
			records[path] = ExplicitnessRecord{Path: path, Classification: openTerm, Provenance: authorDeclared, Reason: admittedOpenReason, Variables: []string{}}
		}
	}
	return records, refused, nil
}

type specificityCursor struct {
	value   any
	schema  map[string]any
	pointer string
}

// addressesModel reports whether a path names an existing value or, as its last
// token, a declared field that the author did not supply.
func (d *Document) addressesModel(path string) (bool, error) {
	parser := d.semantic.parser
	query := newScopeQueries(parser, d.contract, d.semantic.root)
	cursor := specificityCursor{value: d.semantic.root, schema: parser.schemas[d.contract], pointer: "#"}
	tokens := specificityToken.FindAllString(path, -1)
	for index, token := range tokens {
		next, found, err := query.specificityStep(cursor, token, index == len(tokens)-1)
		if err != nil || !found {
			return false, err
		}
		cursor = next
	}
	return len(tokens) > 0, nil
}

func (q *scopeQueries) specificityStep(cursor specificityCursor, token string, last bool) (specificityCursor, bool, error) {
	schema, pointer := q.schema(cursor.schema, cursor.pointer, cursor.value)
	if strings.HasPrefix(token, "[") {
		items, _ := cursor.value.([]any)
		index, err := strconv.Atoi(token[1 : len(token)-1])
		if err != nil || index >= len(items) {
			return specificityCursor{}, false, nil //nolint:nilerr // An index beyond the integer range names no item.
		}
		return specificityCursor{items[index], object(schema["items"]), pointer + "/items"}, true, nil
	}
	members, mapping := cursor.value.(map[string]any)
	if !mapping {
		return specificityCursor{}, false, nil
	}
	presentation, model := q.w.parser.lookupLayout(q.w.id, pointer)
	field := token
	if model {
		index := slices.IndexFunc(presentation.Fields, func(name string) bool { return modelFieldName(presentation, name) == token })
		if index < 0 {
			return specificityCursor{}, false, nil
		}
		field = presentation.Fields[index]
	}
	return q.specificityMember(members, schema, pointer, field, model, last)
}

func (q *scopeQueries) specificityMember(members, schema map[string]any, pointer, field string, model, last bool) (specificityCursor, bool, error) {
	member, supplied := members[field]
	if !supplied && !model {
		return specificityCursor{}, false, nil
	}
	child, err := q.w.propertySchema(schema, field)
	if err != nil {
		return specificityCursor{}, false, err
	}
	if !supplied {
		fallback, _, err := q.defaultValue(pointer, field, child)
		if err != nil || fallback == nil && !last {
			return specificityCursor{}, false, err
		}
		member = fallback
	}
	childPointer := pointer + "/additionalProperties"
	if _, declared := object(schema["properties"])[field]; declared {
		childPointer = pointer + "/properties/" + jsonpointer.EscapeToken(field)
	}
	return specificityCursor{member, child, childPointer}, true, nil
}
