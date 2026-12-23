package language

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// Fixed refusal reasons. A pointer token is caller text, so no reason echoes it.
const (
	missingSegment  = "missing path segment"
	notAContainer   = "path segment does not address a mapping or list"
	notAnIndex      = "list path segment is not a canonical array index"
	indexOutOfRange = "list index is out of range"
)

// ordered is a mapping that keeps insertion order, as the reference data does.
type ordered struct {
	keys   []string
	values map[string]any
}

func (o *ordered) set(key string, value any) {
	if _, present := o.values[key]; !present {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

func (o *ordered) remove(key string) {
	delete(o.values, key)
	for i, existing := range o.keys {
		if existing == key {
			o.keys = append(o.keys[:i], o.keys[i+1:]...)
			return
		}
	}
}

// MarshalJSON writes the members in insertion order.
func (o *ordered) MarshalJSON() ([]byte, error) {
	var buffer bytes.Buffer
	buffer.WriteByte('{')
	for i, key := range o.keys {
		if i > 0 {
			buffer.WriteByte(',')
		}
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		value, err := json.Marshal(o.values[key])
		if err != nil {
			return nil, err
		}
		buffer.Write(name)
		buffer.WriteByte(':')
		buffer.Write(value)
	}
	buffer.WriteByte('}')
	return buffer.Bytes(), nil
}

// list is a mutable sequence, so edits through a parent pointer remain visible.
type list struct{ items []any }

// MarshalJSON writes the items. An empty sequence stays a sequence.
func (l *list) MarshalJSON() ([]byte, error) {
	if l.items == nil {
		return []byte("[]"), nil
	}
	return json.Marshal(l.items)
}

// ApplyEdit applies one edit to the root buffer and checks the result. The
// edit never changes imported sources or the caller's bytes.
func (s *Service) ApplyEdit(ctx context.Context, request Request, edit Edit) (Rewrite, error) {
	if err := sizeRefusal(request.Source); err != nil {
		return Rewrite{}, err
	}
	editor, err := s.parser.Editor(ctx, request)
	if err != nil {
		return Rewrite{}, parseRefusal(err)
	}
	if strings.TrimSpace(string(request.Source)) == "" {
		// Completion accepts an empty document. An edit does not.
		return Rewrite{}, emptyRefusal()
	}
	tokens, err := editorPointer(edit.Pointer)
	if err != nil {
		return Rewrite{}, err
	}
	value, err := editValue(edit.Value)
	if err != nil {
		return Rewrite{}, err
	}
	edited, err := applyEdit(orderedTree(editor, editor.Data(), nil), strings.TrimSpace(strings.ToLower(edit.Operation)), edit.Operation, tokens, value)
	if err != nil {
		return Rewrite{}, err
	}
	content, err := render(edited)
	if err != nil {
		return Rewrite{}, err
	}
	findings, err := s.findings(ctx, withSource(request, content), true)
	if err != nil {
		return Rewrite{}, err
	}
	return Rewrite{Content: content, Findings: findings}, nil
}

// editValue converts a supplied value to the ordered edit form. Raw JSON keeps
// its member order.
func editValue(value any) (any, error) {
	raw, ok := value.(json.RawMessage)
	if !ok {
		encoded, err := json.Marshal(value)
		if err != nil {
			return nil, errEdit("value is not a JSON value")
		}
		raw = encoded
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	result, err := orderedJSON(decoder)
	if err != nil {
		return nil, errEdit("value is not a JSON value")
	}
	return result, nil
}

func orderedJSON(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		return orderedObject(decoder)
	case json.Delim('['):
		return orderedList(decoder)
	default:
		return token, nil
	}
}

// orderedObject decodes the members of an object after its opening token.
func orderedObject(decoder *json.Decoder) (any, error) {
	result := &ordered{values: map[string]any{}}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		item, err := orderedJSON(decoder)
		if err != nil {
			return nil, err
		}
		name, _ := key.(string)
		result.set(name, item)
	}
	_, err := decoder.Token()
	return result, err
}

// orderedList decodes the items of an array after its opening token.
func orderedList(decoder *json.Decoder) (any, error) {
	result := &list{}
	for decoder.More() {
		item, err := orderedJSON(decoder)
		if err != nil {
			return nil, err
		}
		result.items = append(result.items, item)
	}
	_, err := decoder.Token()
	return result, err
}

// orderedTree rebuilds normalized data with the authored key order.
func orderedTree(editor *authoring.Editor, value any, path []string) any {
	switch typed := value.(type) {
	case map[string]any:
		result := &ordered{values: map[string]any{}}
		for _, key := range editor.Keys(path) {
			result.set(key, orderedTree(editor, typed[key], append(append([]string{}, path...), key)))
		}
		return result
	case []any:
		result := &list{}
		for i, item := range typed {
			result.items = append(result.items, orderedTree(editor, item, append(append([]string{}, path...), jsonIndex(i))))
		}
		return result
	case float64:
		// A float keeps its float presentation through the JSON round trip.
		return json.Number(source.FloatText(typed))
	default:
		return value
	}
}

func applyEdit(data any, operation, authored string, tokens []string, value any) (any, error) {
	if len(tokens) == 0 {
		if authored != termSet {
			return nil, errEdit("root pointer supports only the set operation")
		}
		return value, nil
	}
	if operation != termSet && operation != "delete" && operation != "append" {
		return nil, errEdit("operation must be one of: set, delete, append")
	}
	parent := data
	for i, token := range tokens[:len(tokens)-1] {
		next, err := segment(parent, token, tokens[i+1], operation == termSet)
		if err != nil {
			return nil, err
		}
		parent = next
	}
	final := tokens[len(tokens)-1]
	switch operation {
	case termSet:
		return data, assign(parent, final, value)
	case "delete":
		return data, remove(parent, final)
	default:
		target, err := childAt(parent, final)
		if err != nil {
			return nil, err
		}
		items, ok := target.(*list)
		if !ok {
			return nil, errEdit("append target is not a list")
		}
		items.items = append(items.items, value)
		return data, nil
	}
}

func segment(current any, token, next string, create bool) (any, error) {
	switch typed := current.(type) {
	case *ordered:
		if _, present := typed.values[token]; !present {
			if !create {
				return nil, errEdit(missingSegment)
			}
			if jsonpointer.IsArrayIndex(next) {
				typed.set(token, &list{})
			} else {
				typed.set(token, &ordered{values: map[string]any{}})
			}
		}
		return typed.values[token], nil
	case *list:
		index, err := listIndex(typed, token)
		if err != nil {
			return nil, err
		}
		return typed.items[index], nil
	default:
		return nil, errEdit(notAContainer)
	}
}

func childAt(parent any, token string) (any, error) {
	switch typed := parent.(type) {
	case *ordered:
		item, present := typed.values[token]
		if !present {
			return nil, errEdit(missingSegment)
		}
		return item, nil
	case *list:
		index, err := listIndex(typed, token)
		if err != nil {
			return nil, err
		}
		return typed.items[index], nil
	default:
		return nil, errEdit(notAContainer)
	}
}

func assign(parent any, token string, value any) error {
	switch typed := parent.(type) {
	case *ordered:
		typed.set(token, value)
		return nil
	case *list:
		if token == "-" {
			typed.items = append(typed.items, value)
			return nil
		}
		index, err := listIndex(typed, token)
		if err != nil {
			return err
		}
		typed.items[index] = value
		return nil
	default:
		return errEdit(notAContainer)
	}
}

func remove(parent any, token string) error {
	switch typed := parent.(type) {
	case *ordered:
		if _, present := typed.values[token]; !present {
			return errEdit(missingSegment)
		}
		typed.remove(token)
		return nil
	case *list:
		index, err := listIndex(typed, token)
		if err != nil {
			return err
		}
		typed.items = append(typed.items[:index], typed.items[index+1:]...)
		return nil
	default:
		return errEdit(notAContainer)
	}
}

func listIndex(values *list, token string) (int, error) {
	if !jsonpointer.IsArrayIndex(token) {
		return 0, errEdit(notAnIndex)
	}
	index, ok := jsonpointer.ArrayIndex(token, len(values.items))
	if !ok {
		return 0, errEdit(indexOutOfRange)
	}
	return index, nil
}

// render writes edited data as the reference safe-dump presentation.
func render(data any) ([]byte, error) {
	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	options := source.DefaultOptions()
	options.KeyScope = "data"
	options.Limits.MaxInputBytes = int64(len(encoded)) + 1
	document, err := source.Decode(encoded, options)
	if err != nil {
		if _, ok := errors.AsType[*RefusalError](err); ok {
			return nil, err
		}
		return nil, errEdit("the edited document cannot be written as SDL YAML")
	}
	return document.Render(int64(len(encoded))*4 + 4096)
}

func jsonIndex(i int) string { return strconv.Itoa(i) }
