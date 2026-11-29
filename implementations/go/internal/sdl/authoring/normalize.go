package authoring

import (
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

type field struct {
	name  string
	value any
	omit  bool
}
type ordered []field

type normalizer struct {
	parser                        *Parser
	id                            string
	hints                         map[string][]string
	order                         map[string][]string
	patterns                      map[string]*regexp.Regexp
	workingLimit, scalarRemaining int64
	scalars                       map[string]string
	fields                        map[fieldValueKey]any
	casing                        map[textValueKey]string
}

func resolve(root map[string]any, pointer string) map[string]any {
	var current any = root
	if pointer == "#" {
		return root
	}
	for _, token := range jsonpointer.Tokens(strings.TrimPrefix(pointer, "#")) {
		current = object(current)[token]
	}
	return object(current)
}
func (w *normalizer) dereference(schema map[string]any, pointer string) (map[string]any, string) {
	for range 16 {
		ref := text(schema["$ref"])
		if ref == "" {
			if model, selected := w.intersectionModel(schema); model != nil {
				return model, selected
			}
			return schema, pointer
		}
		pointer = ref
		schema = resolve(w.parser.schemas[w.id], ref)
	}
	return nil, pointer
}

func (w *normalizer) intersectionModel(schema map[string]any) (map[string]any, string) {
	if schema["properties"] != nil {
		return nil, ""
	}
	var selected map[string]any
	pointer := ""
	for _, raw := range array(schema["allOf"]) {
		reference := text(object(raw)["$ref"])
		if reference == "" || len(w.parser.layoutFor(w.id, reference).Fields) == 0 {
			continue
		}
		model := resolve(w.parser.schemas[w.id], reference)
		if model["properties"] == nil {
			continue
		}
		if selected != nil {
			return nil, ""
		}
		selected, pointer = model, reference
	}
	return selected, pointer
}
func (w *normalizer) walk(schema map[string]any, pointer string, value any, path []string, policy scalarPolicy, view source.View) (result any, failure error) {
	discriminator := modelDiscriminator(schema, value)
	if w.parser.unionLabels[pointer] != nil {
		// A labeled union locates each member under its label, not under a nested tag.
		discriminator = ""
	}
	defer func() {
		if failure == nil {
			result, failure = w.shareScalar(result)
		}
		failure = locatedModelError(failure, path)
		if failure != nil && discriminator != "" {
			failure = &modelError{cause: failure, causes: []error{failure}, discriminator: discriminator, discriminatorPath: jsonpointer.FromTokens(path)}
		}
	}()
	schema, pointer = w.dereference(schema, pointer)
	if schema == nil {
		schema = map[string]any{}
	}
	value = packageShorthand(pointer, value)
	value, err := w.convert(schema, value, policy)
	if err != nil {
		return nil, err
	}
	if err = scalarShape(schema, value); err != nil {
		return nil, err
	}
	if schema["properties"] == nil {
		if result, handled, alternativeErr := w.alternative(schema, pointer, value, path, policy, view); handled {
			return result, alternativeErr
		}
	}
	return w.walkValue(schema, pointer, value, path, policy, view)
}

// scalarShape applies the string type and constant keywords before any branch selection.
func scalarShape(schema map[string]any, value any) error {
	if _, text := value.(string); schema[termType] == stringType && !text {
		return invalid()
	}
	if expected, constant := schema["const"]; constant && expected != value {
		return invalid()
	}
	return nil
}

// alternative walks the value through a model union or the selected branch of a combinator.
func (w *normalizer) alternative(schema map[string]any, pointer string, value any, path []string, policy scalarPolicy, view source.View) (any, bool, error) {
	if labels := w.parser.unionLabels[pointer]; labels != nil {
		if _, mapping := value.(map[string]any); mapping {
			if result, handled, err := w.modelUnion(schema, labels, value, path, policy, view); handled {
				return result, true, err
			}
		}
	}
	chosen, selected := w.choose(alternatives(schema), value)
	if chosen == nil {
		return nil, false, nil
	}
	policy.Convert = nil
	result, err := w.walk(chosen, selected, value, path, policy, view)
	return result, true, err
}
func locatedModelError(err error, path []string) error {
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*modelError](err); ok {
		return err
	}
	return &modelError{path: jsonpointer.FromTokens(path), cause: err}
}
func packageShorthand(pointer string, value any) any {
	if pointer == "#/$defs/Source" {
		if s, ok := value.(string); ok {
			return map[string]any{nameField: s, versionField: "*"}
		}
	}
	return value
}
func (w *normalizer) walkValue(schema map[string]any, pointer string, value any, path []string, policy scalarPolicy, view source.View) (any, error) {
	switch v := value.(type) {
	case map[string]any:
		return w.mapping(schema, pointer, v, path, policy, view)
	case []any:
		return w.sequence(schema, pointer, v, path, policy, view)
	default:
		return value, nil
	}
}
func (w *normalizer) sequence(schema map[string]any, pointer string, items []any, path []string, policy scalarPolicy, view source.View) (any, error) {
	if minimum, ok := schema["minItems"].(float64); ok && float64(len(items)) < minimum {
		// The reference checks the list length with the list field.
		return nil, invalid()
	}
	result := make([]any, len(items))
	var failures []error
	for i, item := range items {
		child := object(schema["items"])
		if positional := array(schema["prefixItems"]); i < len(positional) {
			child = object(positional[i])
		}
		value, err := w.walk(child, pointer+"/items", item, appendPath(path, strconv.Itoa(i)), childPolicy(policy.Items), view.Child(strconv.Itoa(i)))
		if err != nil {
			// The reference reports every refused item, in item order.
			failures = append(failures, err)
			continue
		}
		result[i] = value
	}
	if len(failures) > 0 {
		return nil, &modelError{causes: failures, cause: invalid()}
	}
	return result, nil
}
func alternatives(schema map[string]any) []any {
	if branches := array(schema["anyOf"]); len(branches) > 0 {
		return branches
	}
	return array(schema["oneOf"])
}
func (w *normalizer) choose(branches []any, value any) (map[string]any, string) {
	return w.chooseBranches(branches, value, 0)
}
func (w *normalizer) chooseBranches(branches []any, value any, depth int) (map[string]any, string) {
	if depth >= 16 {
		return nil, ""
	}
	for _, item := range branches {
		schema, pointer := w.dereference(object(item), "")
		if schema["properties"] == nil {
			if nested, selected := w.chooseBranches(alternatives(schema), value, depth+1); nested != nil {
				return nested, selected
			}
		}
		_, isString := value.(string)
		if schemaMatches(schema, value) || pointer == "#/$defs/Source" && isString {
			return object(item), pointer
		}
	}
	return nil, ""
}
func schemaMatches(schema map[string]any, value any) bool {
	if c, has := schema["const"]; has && c != value {
		return false
	}
	switch v := value.(type) {
	case map[string]any:
		return objectMatches(schema, v)
	case []any:
		return schema[termType] == "array"
	case string:
		return schema[termType] == stringType || schema["enum"] != nil
	case bool:
		return schema[termType] == booleanType
	case float64:
		return schema[termType] == numberType || schema[termType] == integerType
	case json.Number:
		return schema[termType] == numberType || schema[termType] == integerType
	case nil:
		return schema[termType] == nullType
	default:
		return len(schema) == 0
	}
}
func objectMatches(schema, value map[string]any) bool {
	if text(schema[termType]) != termObject && schema["properties"] == nil {
		return false
	}
	for _, required := range array(schema["required"]) {
		if _, ok := value[text(required)]; !ok {
			return false
		}
	}
	for name, raw := range object(schema["properties"]) {
		actual, supplied := value[name]
		if expected, present := object(raw)["const"]; supplied && present && actual != expected {
			return false
		}
	}
	return true
}
func (w *normalizer) mapping(schema map[string]any, pointer string, value map[string]any, path []string, policy scalarPolicy, view source.View) (any, error) {
	value = w.contentConstructorInput(pointer, value)
	if err := episodeIntentInput(pointer, schema, value); err != nil {
		return nil, locatedModelError(err, path)
	}
	if pointer == domainProfileSchemaPointer && value["schema_digest"] == nil {
		value = maps.Clone(value)
		delete(value, "schema_digest")
	}
	presentation := w.parser.layoutFor(w.id, pointer)
	if err := w.beforeModel(schema, pointer, value, path, mappingPresentation{layout: presentation, inherited: policy}, view); err != nil {
		return nil, err
	}
	keys, missing := missingRequired(schema, pointer, value, w.keys(value, path, view))
	result := make(ordered, 0, len(value))
	failures := []error{}
	// Fields fail in model order, as the reference reports them; undeclared keys follow.
	for _, name := range fieldOrder(keys, presentation.Fields) {
		if missing[name] {
			failures = append(failures, locatedModelError(invalid(), appendPath(path, name)))
			continue
		}
		normalized, err := w.mappingField(schema, pointer, name, value[name], path, mappingPresentation{layout: presentation, inherited: policy}, view)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		result = append(result, normalized)
	}
	if len(failures) > 0 {
		return nil, &modelError{causes: failures, cause: invalid()}
	}
	result = modelOutput(pointer, result, presentation.Fields)
	result, err := w.profileSchemaOutput(pointer, result, presentation.Fields)
	if err != nil {
		return nil, err
	}
	if err := w.modelCheck(pointer, object(result)); err != nil {
		return nil, modelCheckError(err, path)
	}
	return result, nil
}

// beforeModel applies the reference checks that run before any field of a
// model: removed fields, then the fields that the model parses itself. Both
// refusals name the model.
func (w *normalizer) beforeModel(schema map[string]any, pointer string, value map[string]any, path []string, presentation mappingPresentation, view source.View) error {
	if err := legacyFieldRefusal(presentation.layout.ModelType, value, path); err != nil {
		return err
	}
	if presentation.layout.ModelType == "ExecutionPolicy" && !strictRetryAttempts(value) {
		// The reference checks the raw retry attempts before it converts them.
		return locatedModelError(invalid(), appendPath(path, "retry"))
	}
	for _, name := range modelParsedFields[presentation.layout.ModelType] {
		if raw, present := value[name]; present {
			if _, err := w.mappingField(schema, pointer, name, raw, path, presentation, view); err != nil {
				return locatedModelError(invalid(), path)
			}
		}
	}
	return nil
}

// modelCheckError locates a model check refusal; a field refusal names its field.
func modelCheckError(err error, path []string) error {
	if member, ok := errors.AsType[*memberError](err); ok {
		return locatedModelError(member, appendPath(path, member.field))
	}
	return err
}

// missingRequired appends each absent required field to the presented keys.
func missingRequired(schema map[string]any, pointer string, value map[string]any, keys []string) ([]string, map[string]bool) {
	missing := map[string]bool{}
	for _, required := range array(schema["required"]) {
		name := text(required)
		if pointer == domainProfileSchemaPointer && name == "schema_digest" {
			continue // The native output constructor computes a missing digest.
		}
		if _, present := value[name]; !present {
			missing[name] = true
			keys = append(keys, name)
		}
	}
	return keys, missing
}

type mappingPresentation struct {
	layout    layout
	inherited scalarPolicy
}

func (w *normalizer) mappingField(schema map[string]any, pointer, name string, value any, path []string, presentation mappingPresentation, view source.View) (field, error) {
	child, err := w.propertySchema(schema, name)
	if err != nil {
		return field{}, locatedModelError(err, appendPath(path, name))
	}
	raw, err := w.memoField(pointer, name, value)
	if err != nil {
		return field{}, locatedModelError(err, appendPath(path, name))
	}
	fieldPolicy, present := presentation.layout.Scalar[name]
	if !present {
		fieldPolicy = childPolicy(presentation.inherited.Values)
	}
	childPointer := pointer + "/additionalProperties"
	if _, known := object(schema["properties"])[name]; known {
		childPointer = pointer + "/properties/" + jsonpointer.EscapeToken(name)
	}
	normalized, err := w.walk(child, childPointer, raw, appendPath(path, name), fieldPolicy, view.Child(name))
	if err != nil {
		return field{}, err
	}
	normalized = omitInferredTarget(pointer, name, value, normalized)
	return field{name: name, value: normalized, omit: omitted(normalized, presentation.layout.Omit[name])}, nil
}

// The legacy service discriminator is supplied by the Content constructor,
// before union selection. Profile bindings never receive a service default.
func (w *normalizer) contentConstructorInput(pointer string, value map[string]any) map[string]any {
	if pointer != "#/$defs/Content" {
		return value
	}
	binding, mapping := value["service_materialization"].(map[string]any)
	if !mapping {
		return value
	}
	if _, supplied := binding["interface_profile"]; supplied {
		return value
	}
	if _, legacy := binding["target_service_ref"]; !legacy {
		return value
	}
	profile := resolve(w.parser.schemas[w.id], "#/$defs/DomainProfileBindingModel")
	for name := range object(profile["properties"]) {
		if _, supplied := binding[name]; supplied {
			return value
		}
	}
	result, service := maps.Clone(value), maps.Clone(binding)
	service["interface_profile"] = "service-content"
	result["service_materialization"] = service
	return result
}
func (w *normalizer) propertySchema(schema map[string]any, name string) (map[string]any, error) {
	if child, present := object(schema["properties"])[name]; present {
		return object(child), nil
	}
	patterns := object(schema["patternProperties"])
	for _, pattern := range slices.Sorted(maps.Keys(patterns)) {
		compiled, err := w.propertyPattern(pattern)
		if err != nil {
			return nil, err
		}
		if compiled.MatchString(name) {
			return object(patterns[pattern]), nil
		}
	}
	if schema["additionalProperties"] == false {
		return nil, invalid()
	}
	return object(schema["additionalProperties"]), nil
}
func (w *normalizer) propertyPattern(pattern string) (*regexp.Regexp, error) {
	if w.patterns == nil {
		w.patterns = map[string]*regexp.Regexp{}
	}
	if compiled := w.patterns[pattern]; compiled != nil {
		return compiled, nil
	}
	compiled, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	w.patterns[pattern] = compiled
	return compiled, nil
}
func (w *normalizer) keys(value map[string]any, path []string, view source.View) []string {
	known := view.Keys()
	if known == nil && w.order != nil {
		known = w.order[jsonpointer.FromTokens(path)]
	}
	if known == nil && nodeListPath(path) {
		known = w.hints[jsonpointer.FromTokens(path)]
	}
	keys := make([]string, 0, len(value))
	for _, name := range known {
		if _, present := value[name]; present {
			keys = append(keys, name)
		}
	}
	if len(keys) == len(value) {
		return keys
	}
	seen := map[string]bool{}
	for _, key := range keys {
		seen[key] = true
	}
	for _, key := range slices.Sorted(maps.Keys(value)) {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	return keys
}
func nodeListPath(path []string) bool {
	return len(path) == 3 && path[0] == nodesSection && slices.Contains([]string{featuresSection, conditionsSection, injectsSection}, path[2])
}
func fieldOrder(keys, fields []string) []string {
	if len(fields) == 0 {
		return keys
	}
	remaining := make(map[string]bool, len(keys))
	for _, key := range keys {
		remaining[key] = true
	}
	result := make([]string, 0, len(keys))
	for _, name := range fields {
		if remaining[name] {
			result = append(result, name)
			delete(remaining, name)
		}
	}
	for _, name := range keys {
		if remaining[name] {
			result = append(result, name)
		}
	}
	return result
}
func appendPath(path []string, token string) []string { return append(slices.Clone(path), token) }
func omitted(value any, policies []string) bool {
	return slices.ContainsFunc(policies, func(policy string) bool { return omitValue(value, policy) })
}
func omitValue(value any, policy string) bool {
	switch policy {
	case "always":
		return true
	case nullType:
		return value == nil
	case "empty":
		v, ok := value.(ordered)
		return ok && len(v) == 0
	case "empty-sequence":
		v, ok := value.([]any)
		return ok && len(v) == 0
	case "blank":
		v, ok := value.(string)
		return ok && v == ""
	case "false":
		v, ok := value.(bool)
		return ok && !v
	default:
		return false
	}
}

type modelError struct {
	path                             string
	cause                            error
	causes                           []error
	discriminator, discriminatorPath string
	// code is the typed diagnostic code of a located refusal. Empty means sdl.model.invalid.
	code string
}

func (e *modelError) Error() string { return "sdl model rejected" }
func (e *modelError) Unwrap() error { return e.cause }

func (e *modelError) SourceDiagnostics() []source.Diagnostic {
	result := []source.Diagnostic{}
	for _, err := range e.causes {
		result = append(result, source.Diagnostics(err)...)
	}
	if len(result) == 0 {
		code := e.code
		if code == "" {
			code = "sdl.model.invalid"
		}
		result = append(result, source.Diagnostic{Code: code, Pointer: e.path, Severity: termError})
	}
	if e.discriminator != "" {
		for i := range result {
			prefix := e.discriminatorPath
			if result[i].Pointer == prefix || strings.HasPrefix(result[i].Pointer, prefix+"/") {
				result[i].Pointer = prefix + "/" + jsonpointer.EscapeToken(e.discriminator) + strings.TrimPrefix(result[i].Pointer, prefix)
			}
		}
	}
	return result
}

func modelDiscriminator(schema map[string]any, value any) string {
	if tag, selected := mixedControlForm(schema, value); selected {
		return tag
	}
	selector := object(schema["discriminator"])
	property := text(selector["propertyName"])
	if tag, ok := object(value)[property].(string); ok && object(selector["mapping"])[tag] != nil {
		return tag
	}
	for _, raw := range alternatives(schema) {
		if tag := modelDiscriminator(object(raw), value); tag != "" {
			return tag
		}
	}
	return ""
}

// constructionError locates a contract construction refusal at the input
// instances that the contract check names.
func constructionError(err error, view source.View) error {
	pointers := authoredUndeclaredOrder(validation.InstancePointers(err), validation.UndeclaredPointers(err), view)
	if len(pointers) == 0 {
		return &modelError{cause: err}
	}
	identifiers := validation.IdentifierPointers(err)
	causes := make([]error, len(pointers))
	for i, pointer := range pointers {
		cause := &modelError{path: pointer, cause: err}
		if slices.Contains(identifiers, pointer) {
			cause.code = identifierInvalidCode
		}
		causes[i] = cause
	}
	return &modelError{cause: err, causes: causes}
}

// authoredUndeclaredOrder orders each run of undeclared fields with one
// parent by authored key order, as the reference reports them. Other
// refusals keep their positions.
func authoredUndeclaredOrder(pointers, undeclared []string, view source.View) []string {
	parent := func(pointer string) string { return pointer[:max(strings.LastIndex(pointer, "/"), 0)] }
	for start := 0; start < len(pointers); {
		end := start + 1
		for end < len(pointers) && parent(pointers[end]) == parent(pointers[start]) {
			end++
		}
		var slots []int
		for i := start; i < end; i++ {
			if slices.Contains(undeclared, pointers[i]) {
				slots = append(slots, i)
			}
		}
		order := authoredKeys(view, parent(pointers[start]))
		fields := make([]string, len(slots))
		for i, slot := range slots {
			fields[i] = pointers[slot]
		}
		slices.SortStableFunc(fields, func(a, b string) int {
			return rank(order, a) - rank(order, b)
		})
		for i, slot := range slots {
			pointers[slot] = fields[i]
		}
		start = end
	}
	return pointers
}

// authoredKeys returns the authored keys at a refusal pointer. Union labels
// and tags have no source node, so the walk skips them.
func authoredKeys(view source.View, pointer string) []string {
	for _, token := range jsonpointer.Tokens(pointer) {
		if child := view.Child(token); child.Kind() != "" {
			view = child
		}
	}
	return view.Keys()
}

// rank returns the authored position of the last token of a pointer.
func rank(order []string, pointer string) int {
	tokens := jsonpointer.Tokens(pointer)
	if len(tokens) > 0 {
		if index := slices.Index(order, tokens[len(tokens)-1]); index >= 0 {
			return index
		}
	}
	return len(order)
}

// mixedControlForm returns the tag that the reference mixed-control selector
// chooses: the legacy form when semantics is absent, else the pinned
// semantics. It reports false for any other union.
func mixedControlForm(schema map[string]any, value any) (string, bool) {
	members := array(schema["oneOf"])
	if len(members) != 2 || text(object(members[0])["$ref"]) != "#/$defs/MixedControlParticipantOperation" || text(object(members[1])["$ref"]) != "#/$defs/MixedControlPolicy" {
		return "", false
	}
	semantics, present := object(value)["semantics"]
	if !present {
		return "fixed-coordinate-v1", true
	}
	if semantics == "mixed-control-policy-occurrence/rev1" {
		return "mixed-control-policy-occurrence/rev1", true
	}
	return "", false
}

// strictRetryAttempts reports an absent retry policy, or a retry policy whose
// attempts are a strict integer from 1 to 2^53-1.
func strictRetryAttempts(policy map[string]any) bool {
	raw, present := policy["retry"]
	if !present {
		return true
	}
	attempts, ok := object(raw)["max_attempts"].(json.Number)
	if !ok {
		return false
	}
	count, err := strconv.ParseInt(string(attempts), 10, 64)
	return err == nil && count >= 1 && count <= 9007199254740991
}
