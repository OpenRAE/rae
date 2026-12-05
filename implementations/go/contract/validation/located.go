package validation

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
)

// locatedError keeps the input locations of a refused instance. The
// locations are JSON Pointers into the checked input and hold no values.
type locatedError struct {
	cause    error
	pointers []string
	// identifiers are the pointers whose value is not a portable identifier.
	identifiers []string
	// undeclared are the pointers of fields that the schema does not declare.
	undeclared []string
}

func (e *locatedError) Error() string { return e.cause.Error() }
func (e *locatedError) Unwrap() error { return e.cause }

func located(cause error, pointers ...string) error {
	if cause == nil {
		return nil
	}
	if _, ok := errors.AsType[*locatedError](cause); ok {
		return cause
	}
	return &locatedError{cause: cause, pointers: pointers}
}

// memberError locates a model check refusal at a member of the instance.
type memberError struct {
	cause  error
	tokens []string
}

func (e *memberError) Error() string { return e.cause.Error() }
func (e *memberError) Unwrap() error { return e.cause }

// AtMember locates a model check refusal at a member of the checked
// instance, as a reference field validator reports it. The tokens are
// unescaped member names and array indices below the instance.
func AtMember(err error, tokens ...string) error {
	if err == nil {
		return nil
	}
	if inner, ok := errors.AsType[*memberError](err); ok {
		// A refusal of a nested member keeps its own location below the member.
		return &memberError{cause: inner.cause, tokens: append(slices.Clone(tokens), inner.tokens...)}
	}
	return &memberError{cause: err, tokens: slices.Clone(tokens)}
}

// IdentifierPointers returns the located pointers whose value fails the
// portable identifier rule. The reference reports them with their own code.
func IdentifierPointers(err error) []string {
	if failure, ok := errors.AsType[*locatedError](err); ok {
		return slices.Clone(failure.identifiers)
	}
	return nil
}

// UndeclaredPointers returns the located pointers of fields that the schema
// does not declare. The reference reports them in authored key order.
func UndeclaredPointers(err error) []string {
	if failure, ok := errors.AsType[*locatedError](err); ok {
		return slices.Clone(failure.undeclared)
	}
	return nil
}

// InstancePointers returns the input JSON Pointers that a construction
// refusal names, in reporting order. It returns nil for an unlocated error.
func InstancePointers(err error) []string {
	if failure, ok := errors.AsType[*locatedError](err); ok {
		return slices.Clone(failure.pointers)
	}
	return nil
}

// failureLocations returns the instance locations of the leaf schema
// failures, as the reference model reports them:
//   - the null branch of an optional value adds no location;
//   - a failure inside a conditional model rule is located at its model;
//   - a tagged union reports only its selected member, below the member tag.
func failureLocations(err error, raw map[string]any, root any, data []byte, concrete bool) (pointers, identifiers, undeclared []string) {
	failure, ok := errors.AsType[*jsonschema.ValidationError](err)
	if !ok {
		return nil, nil, nil
	}
	f := schemaFailures{raw: raw, root: root, data: data, concrete: concrete}
	f.visit(failure, nil, nil)
	return f.withoutBlockedModelRules(), f.identifiers, f.undeclared
}

// withoutBlockedModelRules drops a model rule failure when a field of the
// same model also failed.
func (f *schemaFailures) withoutBlockedModelRules() []string {
	return slices.DeleteFunc(slices.Clone(f.pointers), func(pointer string) bool {
		return slices.Contains(f.modelRules, pointer) && slices.ContainsFunc(f.pointers, func(other string) bool {
			return strings.HasPrefix(other, pointer+"/") && !slices.Contains(f.modelRules, other)
		})
	})
}

type schemaFailures struct {
	raw      map[string]any
	root     any
	data     []byte
	concrete bool
	// modelRules are the pointers of model rules. The reference runs a model
	// rule only when every field of its model is valid.
	modelRules            []string
	pointers, identifiers []string
	undeclared            []string
}

// unionTag is a member tag that follows the first depth instance tokens.
type unionTag struct {
	depth int
	tag   string
}

func (f *schemaFailures) visit(current *jsonschema.ValidationError, model []string, tags []unionTag) {
	if _, rules := current.ErrorKind.(*kind.AllOf); rules {
		model = current.InstanceLocation
	}
	if f.labeledUnion(current, model, tags) {
		return
	}
	if branch, tag, union := f.unionBranch(current); union {
		if branch == nil {
			f.add(current.InstanceLocation, tags)
			return
		}
		f.visit(branch, model, append(slices.Clone(tags), unionTag{len(current.InstanceLocation), tag}))
		return
	}
	for _, cause := range current.Causes {
		f.visit(cause, model, tags)
	}
	if len(current.Causes) == 0 && !optionalBranch(current) {
		f.leaf(current, model, tags)
	}
}

// ruleLocation returns the location of the rule that a leaf failure breaks,
// and whether that rule is a conditional model rule.
func (f *schemaFailures) ruleLocation(current *jsonschema.ValidationError, model []string) ([]string, bool) {
	location := current.InstanceLocation
	conditional := model != nil && conditionalRule.MatchString(current.SchemaURL)
	if conditional {
		location = model
	}
	if mapBound.MatchString(schemaFragment(current.SchemaURL)) && len(model) >= 2 {
		// A bound that a model sets on the values of one of its maps is a rule
		// of that model.
		location = model[:len(model)-2]
	}
	if f.concrete && f.placeholderRule(current) {
		// A materialized scenario refuses any variable placeholder in its root model.
		location = nil
	}
	return location, conditional
}

// leaf records the reference location of one leaf failure.
func (f *schemaFailures) leaf(current *jsonschema.ValidationError, model []string, tags []unionTag) {
	location, conditional := f.ruleLocation(current, model)
	if members := f.memberNames(current, location); members != nil && !conditional && !inlineAlternative.MatchString(current.SchemaURL) {
		// The reference locates a missing or an undeclared field at the field.
		_, undeclared := current.ErrorKind.(*kind.AdditionalProperties)
		for _, name := range members {
			if pointer := f.add(append(slices.Clone(location), name), tags); undeclared {
				f.undeclared = append(f.undeclared, pointer)
			}
		}
		return
	}
	if holderRule(current) && len(location) > 0 {
		// A forbidden member and a repeated item are refused by the holding model.
		location = location[:len(location)-1]
	}
	pointer := f.add(location, tags)
	if conditional && !slices.Contains(f.modelRules, pointer) {
		f.modelRules = append(f.modelRules, pointer)
	}
	if f.identifierRule(current) && !slices.Contains(f.identifiers, pointer) {
		f.identifiers = append(f.identifiers, pointer)
	}
}

// identifierRule reports a failure of the portable identifier text rule.
func (f *schemaFailures) identifierRule(current *jsonschema.ValidationError) bool {
	switch current.ErrorKind.(type) {
	case *kind.Pattern, *kind.Not, *kind.MinLength, *kind.MaxLength:
	default:
		return false
	}
	schema, _ := atDefaultPath(f.raw, schemaFragment(current.SchemaURL))
	rule := jsonObject(schema)
	return rule["pattern"] == "^[a-z0-9]" && jsonObject(rule["not"])["pattern"] == "[^a-z0-9_-]"
}

func (f *schemaFailures) add(location []string, tags []unionTag) string {
	tokens := make([]string, 0, len(location)+len(tags))
	for i := 0; i <= len(location); i++ {
		for _, tag := range tags {
			if tag.depth == i {
				tokens = append(tokens, tag.tag)
			}
		}
		if i < len(location) {
			tokens = append(tokens, location[i])
		}
	}
	pointer := instancePointer(tokens)
	if !slices.Contains(f.pointers, pointer) {
		f.pointers = append(f.pointers, pointer)
	}
	return pointer
}

// unionBranch returns the failure of the selected member of a tagged union.
// A union without a selectable member returns a nil branch.
func (f *schemaFailures) unionBranch(current *jsonschema.ValidationError) (*jsonschema.ValidationError, string, bool) {
	keyword := "oneOf"
	if _, one := current.ErrorKind.(*kind.OneOf); !one {
		if _, union := current.ErrorKind.(*kind.AnyOf); !union {
			return nil, "", false
		}
		keyword = "anyOf"
	}
	schema, _ := atDefaultPath(f.raw, schemaFragment(current.SchemaURL))
	members, _ := jsonObject(schema)[keyword].([]any)
	value, _ := atDefaultPath(f.root, instancePointer(current.InstanceLocation))
	target, tag, tagged := memberTarget(schema, members, value)
	if !tagged {
		return nil, "", false
	}
	for i, member := range members {
		reference, _ := jsonObject(member)["$ref"].(string)
		if target == "" || reference != target {
			continue
		}
		suffix := "/" + keyword + "/" + strconv.Itoa(i)
		for _, cause := range current.Causes {
			if strings.HasSuffix(cause.SchemaURL, suffix) {
				return cause, tag, true
			}
		}
	}
	return nil, tag, true
}

// selectedUnionTags names the tags of union members that a reference selector
// function chooses. Every other tagged union declares a discriminator.
var selectedUnionTags = map[string]string{ //nolint:gochecknoglobals // Immutable reference tag table.
	"#/$defs/MixedControlParticipantOperation": "fixed-coordinate-v1",
	"#/$defs/MixedControlPolicy":               "mixed-control-policy-occurrence/rev1",
}

// memberTarget returns the member reference and tag that a union selects for
// a value. An empty target means that no member matches the tag.
func memberTarget(schema any, members []any, value any) (string, string, bool) {
	fields, _ := value.(map[string]any)
	selector, _ := jsonObject(schema)["discriminator"].(map[string]any)
	if mapping, ok := selector["mapping"].(map[string]any); ok {
		property, _ := selector["propertyName"].(string)
		tag, _ := fields[property].(string)
		target, _ := mapping[tag].(string)
		return target, tag, true
	}
	if len(members) == 0 {
		return "", "", false
	}
	for _, member := range members {
		reference, _ := jsonObject(member)["$ref"].(string)
		if _, selected := selectedUnionTags[reference]; !selected {
			return "", "", false
		}
	}
	// The mixed-control selector chooses the legacy form only when semantics is absent.
	semantics, present := fields["semantics"]
	tag := selectedUnionTags["#/$defs/MixedControlParticipantOperation"]
	if present {
		tag, _ = semantics.(string)
	}
	for reference, candidate := range selectedUnionTags {
		if candidate == tag {
			return reference, tag, true
		}
	}
	return "", tag, true
}

func instancePointer(tokens []string) string {
	var builder strings.Builder
	for _, token := range tokens {
		builder.WriteByte('/')
		builder.WriteString(escape(token))
	}
	return builder.String()
}

// conditionalRule matches a keyword below a then or else branch of allOf.
var conditionalRule = regexp.MustCompile(`/allOf/\d+/(?:then|else)(?:/|$)`)

// inlineAlternative matches an inline member of anyOf or oneOf. A field rule
// there is a model rule, such as "declare at least one of these fields".
var inlineAlternative = regexp.MustCompile(`/(?:anyOf|oneOf)/\d+$`)

// mapBound matches an inline bound that a model sets on the values of a map.
var mapBound = regexp.MustCompile(`/patternProperties/[^/]+/allOf/\d+/properties/`)

// optionalMember matches the keyword location of an anyOf member.
var optionalMember = regexp.MustCompile(`/anyOf/\d+$`)

// optionalBranch reports the null member of an optional value. A rule that
// requires null elsewhere is a real failure.
func optionalBranch(failure *jsonschema.ValidationError) bool {
	mismatch, ok := failure.ErrorKind.(*kind.Type)
	return ok && len(mismatch.Want) == 1 && mismatch.Want[0] == jsonNull && optionalMember.MatchString(failure.SchemaURL)
}

// jsonObject returns the members of a JSON object value, or nil for another value.
func jsonObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	return object
}

// unionMembers indexes the members of each discriminated union by reference.
func unionMembers(root any) map[string]string {
	result := map[string]string{}
	var walk func(any)
	walk = func(node any) {
		switch typed := node.(type) {
		case map[string]any:
			addUnionMembers(result, jsonObject(typed["discriminator"]))
			for _, child := range typed {
				walk(child)
			}
		case []any:
			for _, child := range typed {
				walk(child)
			}
		}
	}
	walk(root)
	return result
}

// addUnionMembers records the tag property of each mapped union member.
func addUnionMembers(result map[string]string, selector map[string]any) {
	property, _ := selector["propertyName"].(string)
	if property == "" {
		return
	}
	for _, target := range jsonObject(selector["mapping"]) {
		if reference, ok := target.(string); ok {
			result[reference] = property
		}
	}
}

// modelUniqueList reports a list whose repeats the reference refuses in the
// holding model rather than in a field validator.
func modelUniqueList(fragment string) bool {
	switch fragment {
	case "/$defs/GeneratedArtifactConsumer/properties/selected_outputs", "/$defs/SafeState/properties/assertion_refs":
		return true
	default:
		return false
	}
}

// holderRule reports a failure that the reference reports at the holder of
// the instance: a member that the model forbids, or a repeat in a list that
// the holding model checks.
func holderRule(failure *jsonschema.ValidationError) bool {
	switch failure.ErrorKind.(type) {
	case *kind.FalseSchema:
		return true
	case *kind.UniqueItems:
		return modelUniqueList(schemaFragment(failure.SchemaURL))
	default:
		return false
	}
}

// schemaFragment returns the decoded JSON Pointer fragment of a schema URL.
func schemaFragment(location string) string {
	_, fragment, _ := strings.Cut(location, "#")
	if decoded, err := url.PathUnescape(fragment); err == nil {
		return decoded
	}
	return fragment
}

// memberNames returns the fields that a required or closed object rule names:
// missing fields in model field order, then undeclared fields by name.
func (f *schemaFailures) memberNames(failure *jsonschema.ValidationError, location []string) []string {
	switch rule := failure.ErrorKind.(type) {
	case *kind.Required:
		schema, _ := atDefaultPath(f.raw, schemaFragment(failure.SchemaURL))
		order, _ := jsonObject(schema)["required"].([]any)
		return slices.SortedStableFunc(slices.Values(rule.Missing), func(a, b string) int {
			return slices.Index(order, any(a)) - slices.Index(order, any(b))
		})
	case *kind.AdditionalProperties:
		order := memberOrder(f.data, location)
		return slices.SortedStableFunc(slices.Values(rule.Properties), func(a, b string) int {
			return cmp.Or(slices.Index(order, a)-slices.Index(order, b), strings.Compare(a, b))
		})
	default:
		return nil
	}
}

// memberOrder returns the member names of the object at a location of JSON
// data, in data order. It returns nil when the location holds no object.
func memberOrder(data []byte, location []string) []string {
	decoder := json.NewDecoder(bytes.NewReader(data))
	for _, token := range location {
		if !descend(decoder, token) {
			return nil
		}
	}
	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return nil
	}
	var names []string
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			return nil
		}
		text, _ := name.(string)
		names = append(names, text)
		if skipValue(decoder) != nil {
			return nil
		}
	}
	return names
}

// descend moves the decoder to the value of one object member or array item.
func descend(decoder *json.Decoder, token string) bool {
	start, err := decoder.Token()
	if err != nil {
		return false
	}
	switch start {
	case json.Delim('{'):
		return seekMember(decoder, token)
	case json.Delim('['):
		index, convErr := strconv.Atoi(token)
		return convErr == nil && seekItem(decoder, index)
	default:
		return false
	}
}

// seekMember moves the decoder to the value of a named object member.
func seekMember(decoder *json.Decoder, token string) bool {
	for decoder.More() {
		name, err := decoder.Token()
		if err != nil {
			return false
		}
		if name == token {
			return true
		}
		if skipValue(decoder) != nil {
			return false
		}
	}
	return false
}

// seekItem moves the decoder to the array item at an index.
func seekItem(decoder *json.Decoder, index int) bool {
	for i := 0; decoder.More(); i++ {
		if i == index {
			return true
		}
		if skipValue(decoder) != nil {
			return false
		}
	}
	return false
}

// skipValue consumes one JSON value.
func skipValue(decoder *json.Decoder) error {
	var value json.RawMessage
	return decoder.Decode(&value)
}

// labeledUnion visits every member failure of a recorded union of models
// under its member label, as the reference reports a value that no member
// admits. It reports false for any other failure.
func (f *schemaFailures) labeledUnion(current *jsonschema.ValidationError, model []string, tags []unionTag) bool {
	if _, union := current.ErrorKind.(*kind.AnyOf); !union {
		return false
	}
	fragment := schemaFragment(current.SchemaURL)
	recorded, err := unionLabels()
	labels := recorded["#"+fragment]
	if err != nil || labels == nil {
		return false
	}
	schema, _ := atDefaultPath(f.raw, fragment)
	members, _ := jsonObject(schema)["anyOf"].([]any)
	position := map[string]int{}
	for i, member := range members {
		if jsonObject(member)["type"] != jsonNull {
			position["/anyOf/"+strconv.Itoa(i)] = len(position)
		}
	}
	if len(position) != len(labels) {
		return false
	}
	depth := len(current.InstanceLocation)
	for _, cause := range current.Causes {
		cut := strings.LastIndex(cause.SchemaURL, "/anyOf/")
		if cut < 0 {
			continue
		}
		if index, member := position[cause.SchemaURL[cut:]]; member {
			f.visit(cause, model, append(slices.Clone(tags), unionTag{depth, labels[index]}))
		}
	}
	return true
}

// placeholderRule reports a refused value that holds a variable placeholder.
func (f *schemaFailures) placeholderRule(current *jsonschema.ValidationError) bool {
	if _, refused := current.ErrorKind.(*kind.Not); !refused {
		return false
	}
	value, _ := atDefaultPath(f.root, instancePointer(current.InstanceLocation))
	text, _ := value.(string)
	return placeholder.MatchString(text)
}

// placeholder matches an SDL variable placeholder.
var placeholder = regexp.MustCompile(`\$\{(?:(?:[a-z0-9][a-z0-9_-]{0,63}|__private)\.)*[a-z0-9][a-z0-9_-]{0,63}\}`)

// jsonNull is the JSON Schema type name of null.
const jsonNull = "null"
