package governance

import (
	"cmp"
	"errors"
	"math/big"
	"slices"
	"strconv"
	"unicode/utf8"
)

const oracleBudget = 4096

type oracleAtom []any

type oracleRecord struct {
	fields   []oracleField
	closed   bool
	universe string
	profile  string
}

type oracleField struct {
	identity string
	rule     any
	presence string
}

// Object order is retained at admission so bounded evaluation can reproduce
// the reference's first error. A chosen object has canonical member order.
type oracleObject []oracleMember

type oracleMember struct {
	name  string
	value any
}

type oracleScope struct {
	path    []string
	posture string // Empty means that this path makes no local statement.
}

type oracleChoiceOptions struct {
	scopes   []oracleScope
	policy   string
	profiles []string
}

// The finite oracle works only on explicitly supplied test worlds.
type oracleWork struct{ remaining int }

func (work *oracleWork) spend(depth int) error {
	if work.remaining <= 0 || depth > 32 {
		return errors.New("limit-exceeded")
	}
	work.remaining--
	return nil
}

type oracleScalarKey struct {
	kind uint8
	text string
}

func oracleScalar(value any) (oracleScalarKey, bool) {
	switch v := value.(type) {
	case nil:
		return oracleScalarKey{}, true
	case bool:
		return oracleScalarKey{kind: 1, text: strconv.FormatBool(v)}, true
	case int:
		return oracleScalarKey{kind: 2, text: strconv.Itoa(v)}, true
	case *big.Int:
		if v != nil {
			return oracleScalarKey{kind: 2, text: v.String()}, true
		}
	case string:
		return oracleScalarKey{kind: 3, text: v}, true
	}
	return oracleScalarKey{}, false
}

func oracleTextWithin(text string, limit int) bool {
	return len(text) <= limit*utf8.UTFMax && utf8.RuneCountInString(text) <= limit
}

func oracleValidIdentity(name string) bool { return name != "" && oracleTextWithin(name, 256) }

func (work *oracleWork) value(value any, depth int) error {
	if err := work.spend(depth); err != nil {
		return err
	}
	switch v := value.(type) {
	case nil, int, bool:
		return nil
	case string:
		if !oracleTextWithin(v, oracleBudget) {
			return errors.New("limit-exceeded")
		}
	case *big.Int:
		if v == nil {
			return errors.New("invalid-value")
		}
		if v.BitLen() > 256 {
			return errors.New("limit-exceeded")
		}
	case oracleObject:
		return work.object(v, depth)
	default:
		return errors.New("invalid-value")
	}
	return nil
}

func (work *oracleWork) object(value oracleObject, depth int) error {
	seen := make(map[string]bool)
	for _, member := range value {
		if !oracleValidIdentity(member.name) {
			return errors.New("invalid-identity")
		}
		if seen[member.name] {
			return errors.New("duplicate-identity")
		}
		seen[member.name] = true
		if err := work.value(member.value, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (work *oracleWork) rule(rule any, depth int) error {
	if err := work.spend(depth); err != nil {
		return err
	}
	switch rule := rule.(type) {
	case oracleAtom:
		for _, atom := range rule {
			switch atom.(type) {
			case nil, int, bool, string, *big.Int:
			default:
				return errors.New("invalid-atom")
			}
			if err := work.value(atom, depth); err != nil {
				return err
			}
		}
	case oracleRecord:
		return work.record(rule, depth)
	default:
		return errors.New("invalid-rule")
	}
	return nil
}

func (work *oracleWork) record(rule oracleRecord, depth int) error {
	if rule.closed && rule.universe == "" {
		return errors.New("closure-universe-required")
	}
	seen := make(map[string]bool)
	for _, field := range rule.fields {
		if !oracleValidIdentity(field.identity) {
			return errors.New("invalid-identity")
		}
		if seen[field.identity] {
			return errors.New("duplicate-identity")
		}
		seen[field.identity] = true
		switch field.presence {
		case "required", "optional", "absent":
		default:
			return errors.New("invalid-presence")
		}
		if err := work.rule(field.rule, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func (work *oracleWork) matches(rule, value any, depth int) (bool, error) {
	if err := work.spend(depth); err != nil {
		return false, err
	}
	if atom, ok := rule.(oracleAtom); ok {
		key, scalar := oracleScalar(value)
		for _, member := range atom {
			if err := work.spend(depth); err != nil {
				return false, err
			}
			if candidate, _ := oracleScalar(member); scalar && key == candidate {
				return true, nil
			}
		}
		return false, nil
	}
	object, ok := value.(oracleObject)
	if !ok {
		return false, nil
	}
	record, ok := rule.(oracleRecord)
	if !ok {
		return false, errors.New("invalid-rule")
	}
	return work.matchesRecord(record, object, depth)
}

func (work *oracleWork) matchesRecord(rule oracleRecord, object oracleObject, depth int) (bool, error) {
	values := make(map[string]any, len(object))
	for _, member := range object {
		values[member.name] = member.value
	}
	if rule.closed && !oracleKnownFields(rule.fields, values) {
		return false, nil
	}
	for _, field := range rule.fields {
		value, present := values[field.identity]
		switch {
		case !present && field.presence == "required", present && field.presence == "absent":
			return false, nil
		case present:
			matched, err := work.matches(field.rule, value, depth+1)
			if err != nil || !matched {
				return false, err
			}
		}
	}
	return true, nil
}

func oracleKnownFields(fields []oracleField, values map[string]any) bool {
	known := 0
	for _, field := range fields {
		if _, present := values[field.identity]; present {
			known++
		}
	}
	return known == len(values)
}

func oracleAccepts(rule, value any, limit int) (bool, error) {
	work := oracleWork{remaining: limit}
	if err := work.rule(rule, 0); err != nil {
		return false, err
	}
	return work.world([]any{rule}, value)
}

func (work *oracleWork) world(rules []any, value any) (bool, error) {
	if err := work.value(value, 0); err != nil {
		return false, err
	}
	for _, rule := range rules {
		matched, err := work.matches(rule, value, 0)
		if err != nil || !matched {
			return false, err
		}
	}
	return true, nil
}

func oracleDenotation(rules, universe []any, limit int) ([]int, error) {
	work := oracleWork{remaining: limit}
	for _, rule := range rules {
		if err := work.rule(rule, 0); err != nil {
			return nil, err
		}
	}
	var result []int
	for index, value := range universe {
		matched, err := work.world(rules, value)
		if err != nil {
			return nil, err
		}
		if matched {
			result = append(result, index)
		}
	}
	return result, nil
}

func oraclePathPrefix(path, prefix []string) bool {
	return len(prefix) <= len(path) && slices.Equal(path[:len(prefix)], prefix)
}

func oraclePosture(path []string, scopes []oracleScope, policy string) (string, error) {
	if policy != "open" && policy != "closed" {
		return "", errors.New("invalid-policy")
	}
	if len(scopes) > 256 {
		return "", errors.New("limit-exceeded")
	}
	for index, scope := range scopes {
		if slices.ContainsFunc(scopes[:index], func(prior oracleScope) bool { return slices.Equal(prior.path, scope.path) }) {
			return "", errors.New("duplicate-scope")
		}
		switch scope.posture {
		case "", "open", "closed":
		default:
			return "", errors.New("invalid-posture")
		}
	}
	return oracleEffectivePosture(path, scopes, policy), nil
}

func oracleEffectivePosture(path []string, scopes []oracleScope, fallback string) string {
	posture, depth := fallback, -1
	for _, scope := range scopes {
		if scope.posture != "" && len(scope.path) > depth && oraclePathPrefix(path, scope.path) {
			posture, depth = scope.posture, len(scope.path)
		}
	}
	return posture
}

type oracleDeclaration map[string]oracleDeclaration

func (declared oracleDeclaration) include(rule any, profiles []string) error {
	record, ok := rule.(oracleRecord)
	if !ok {
		return nil
	}
	if record.profile != "" && !slices.Contains(profiles, record.profile) {
		return errors.New("unsupported-semantics")
	}
	for _, field := range record.fields {
		child := declared[field.identity]
		if child == nil {
			child = make(oracleDeclaration)
			declared[field.identity] = child
		}
		if err := child.include(field.rule, profiles); err != nil {
			return err
		}
	}
	return nil
}

func (work *oracleWork) permitted(value any, path []string, declared oracleDeclaration, options oracleChoiceOptions) (bool, error) {
	if err := work.spend(len(path)); err != nil {
		return false, err
	}
	if declared == nil && oracleEffectivePosture(path, options.scopes, options.policy) != "open" {
		return false, nil
	}
	if object, ok := value.(oracleObject); ok {
		for _, member := range object {
			allowed, err := work.permitted(member.value, append(path, member.name), declared[member.name], options)
			if err != nil || !allowed {
				return false, err
			}
		}
	}
	return true, nil
}

func oracleChoose(rules, offered []any, options oracleChoiceOptions, limit int) (any, bool, error) {
	if options.policy == "" {
		options.policy = "closed"
	}
	if _, err := oraclePosture(nil, options.scopes, options.policy); err != nil {
		return nil, false, err
	}
	work := oracleWork{remaining: limit}
	var declared oracleDeclaration
	if len(rules) != 0 {
		declared = make(oracleDeclaration)
	}
	for _, rule := range rules {
		if err := work.rule(rule, 0); err != nil {
			return nil, false, err
		}
		if err := declared.include(rule, options.profiles); err != nil {
			return nil, false, err
		}
	}
	for _, value := range offered {
		allowed, err := work.offeredWorld(rules, value, declared, options)
		if err != nil {
			return nil, false, err
		}
		if allowed {
			return oracleCopyWorld(value), true, nil
		}
	}
	return nil, false, nil
}

func (work *oracleWork) offeredWorld(rules []any, value any, declared oracleDeclaration, options oracleChoiceOptions) (bool, error) {
	matched, err := work.world(rules, value)
	if err != nil || !matched {
		return false, err
	}
	return work.permitted(value, nil, declared, options)
}

func oracleCopyWorld(value any) any {
	switch value := value.(type) {
	case oracleObject:
		out := slices.Clone(value)
		for index := range out {
			out[index].value = oracleCopyWorld(out[index].value)
		}
		slices.SortFunc(out, func(left, right oracleMember) int { return cmp.Compare(left.name, right.name) })
		return out
	case *big.Int:
		return new(big.Int).Set(value)
	default:
		return value
	}
}

func oracleNormalize(rule any) (any, error) {
	work := oracleWork{remaining: oracleBudget}
	if err := work.rule(rule, 0); err != nil {
		return nil, err
	}
	return oracleOrderedRule(rule), nil
}

func oracleOrderedRule(rule any) any {
	if atom, ok := rule.(oracleAtom); ok {
		return oracleOrderedAtom(atom)
	}
	// Admission has already limited the input to an atom or a record.
	record, _ := rule.(oracleRecord)
	record.fields = slices.Clone(record.fields)
	for index := range record.fields {
		record.fields[index].rule = oracleOrderedRule(record.fields[index].rule)
	}
	slices.SortFunc(record.fields, func(left, right oracleField) int { return cmp.Compare(left.identity, right.identity) })
	return record
}

func oracleOrderedAtom(atom oracleAtom) oracleAtom {
	values := make(map[oracleScalarKey]any, len(atom))
	keys := make([]oracleScalarKey, 0, len(atom))
	for _, value := range atom {
		key, _ := oracleScalar(value)
		if _, present := values[key]; !present {
			keys = append(keys, key)
		}
		values[key] = value
	}
	slices.SortFunc(keys, func(left, right oracleScalarKey) int {
		if order := cmp.Compare(left.kind, right.kind); order != 0 {
			return order
		}
		return cmp.Compare(left.text, right.text)
	})
	out := make(oracleAtom, 0, len(keys))
	for _, key := range keys {
		out = append(out, oracleCopyWorld(values[key]))
	}
	return out
}

func oracleResolveReference(name string, definitions map[string]any, limit int) (any, error) {
	work := oracleWork{remaining: limit}
	seen := make(map[string]bool)
	for {
		if err := work.spend(0); err != nil {
			return nil, err
		}
		if seen[name] {
			return nil, errors.New("reference-cycle")
		}
		seen[name] = true
		value, present := definitions[name]
		if !present {
			return nil, errors.New("unknown-reference")
		}
		if next, reference := value.(string); reference {
			name = next
			continue
		}
		admission := oracleWork{remaining: oracleBudget}
		if err := admission.rule(value, 0); err != nil {
			return nil, err
		}
		return value, nil
	}
}
