package governance

import (
	"cmp"
	"errors"
	"slices"
	"strings"
)

type oracleVersionBounds struct {
	relation    string
	lower       *string
	upper       *string
	lowerClosed bool
	upperClosed bool
}

type oracleFact struct {
	path     []string
	state    string
	value    any
	hasValue bool
}

type oracleChoiceReport struct {
	basis string
	facts []oracleFact
}

type oracleDemand struct {
	scope              []string
	mode               string
	streams            []string
	retain             bool
	export             bool
	forbidExperimental bool
	forbidden          []string
}

type oracleCaptureKey struct {
	path   []string
	stream string
}

type oracleProducer struct {
	key     oracleCaptureKey
	collect func() any // A valid source returns []any.
}

type oracleCaptureItem struct {
	key    oracleCaptureKey
	values []any
}

type oracleCaptureResult struct {
	collected        []oracleCaptureItem
	retained         []oracleCaptureItem
	exported         []oracleCaptureItem
	operationalCount int
}

type oracleAction struct {
	actor  string
	action string
}

type oracleTriplet [3]string

func oracleVersion(value string) (oracleTriplet, error) {
	var version oracleTriplet
	parts := strings.SplitN(value, ".", 4)
	if len(value) > 64 || len(parts) != len(version) {
		return version, errors.New("incomparable-version")
	}
	for i, part := range parts {
		if part == "" || strings.IndexFunc(part, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
			return version, errors.New("incomparable-version")
		}
		version[i] = strings.TrimLeft(part, "0")
	}
	return version, nil
}

func (left oracleTriplet) compare(right oracleTriplet) int {
	for i, part := range left {
		other := right[i]
		if order := cmp.Compare(len(part), len(other)); order != 0 {
			return order
		}
		if order := cmp.Compare(part, other); order != 0 {
			return order
		}
	}
	return 0
}

func oracleVersionDomain(values []string, bounds oracleVersionBounds) (oracleAtom, error) {
	if bounds.relation != "" && bounds.relation != "numeric-triplet/v1" {
		return nil, errors.New("unsupported-version-relation")
	}
	if len(values) > 256 {
		return nil, errors.New("limit-exceeded")
	}
	lower, err := oracleVersionBound(bounds.lower)
	if err != nil {
		return nil, err
	}
	upper, err := oracleVersionBound(bounds.upper)
	if err != nil {
		return nil, err
	}
	result := make(oracleAtom, 0)
	for _, value := range values {
		version, err := oracleVersion(value)
		if err != nil {
			return nil, err
		}
		if oracleVersionBetween(version, lower, upper, bounds) {
			result = append(result, value)
		}
	}
	return result, nil
}

func oracleVersionBound(bound *string) (oracleTriplet, error) {
	if bound == nil {
		return oracleTriplet{}, nil
	}
	return oracleVersion(*bound)
}

func oracleVersionBetween(version, lower, upper oracleTriplet, bounds oracleVersionBounds) bool {
	low, high := version.compare(lower), version.compare(upper)
	above := bounds.lower == nil || low > 0 || low == 0 && bounds.lowerClosed
	below := bounds.upper == nil || high < 0 || high == 0 && bounds.upperClosed
	return above && below
}

func oracleLookup(value any, path []string) (any, bool) {
	for _, part := range path {
		members, ok := value.(oracleObject)
		if !ok {
			return nil, false
		}
		index := slices.IndexFunc(members, func(member oracleMember) bool { return member.name == part })
		if index < 0 {
			return nil, false
		}
		value = members[index].value
	}
	return value, true
}

func oracleFacts(facts []oracleFact) error {
	work := oracleWork{remaining: oracleBudget}
	for _, fact := range facts {
		if err := work.fact(fact); err != nil {
			return err
		}
	}
	return nil
}

func (work *oracleWork) fact(fact oracleFact) error {
	if err := work.spend(len(fact.path)); err != nil {
		return err
	}
	switch fact.state {
	case "known":
		if !fact.hasValue {
			return errors.New("invalid-value")
		}
		if _, object := fact.value.(oracleObject); object {
			return errors.New("fact-needs-leaf")
		}
		return work.value(fact.value, 0)
	case "absent", "unknown", "redacted", "not-applicable":
		if fact.hasValue {
			return errors.New("knowledge-value-forbidden")
		}
	default:
		return errors.New("invalid-knowledge-state")
	}
	return nil
}

func oracleConsistent(world any, facts []oracleFact) bool {
	for _, fact := range facts {
		value, exists := oracleLookup(world, fact.path)
		switch fact.state {
		case "absent":
			if exists {
				return false
			}
		case "known":
			found, scalar := oracleScalar(value)
			expected, _ := oracleScalar(fact.value)
			if !exists || !scalar || found != expected {
				return false
			}
		}
	}
	return true
}

func oracleAssess(rules []any, facts []oracleFact, universe []any) (string, error) {
	if err := oracleFacts(facts); err != nil {
		return "", err
	}
	permitted, err := oracleDenotation(rules, universe, oracleBudget)
	if err != nil {
		return "", err
	}
	possible, accepted := 0, 0
	for index, world := range universe {
		if oracleConsistent(world, facts) {
			possible++
			if _, found := slices.BinarySearch(permitted, index); found {
				accepted++
			}
		}
	}
	switch {
	case possible == 0:
		return "contradictory-or-unrepresented", nil
	case accepted == possible:
		return "satisfied-in-finite-universe", nil
	case accepted == 0:
		return "violated", nil
	default:
		return "unresolved", nil
	}
}

func oracleReportChoice(selection any, paths [][]string) (oracleChoiceReport, error) {
	work := oracleWork{remaining: oracleBudget}
	if err := work.value(selection, 0); err != nil {
		return oracleChoiceReport{}, err
	}
	if len(paths) > 256 {
		return oracleChoiceReport{}, errors.New("limit-exceeded")
	}
	report := oracleChoiceReport{basis: "backend-selected"}
	for _, path := range paths {
		value, exists := oracleLookup(selection, path)
		if !exists {
			return oracleChoiceReport{}, errors.New("unavailable-report-depth")
		}
		if _, object := value.(oracleObject); object {
			return oracleChoiceReport{}, errors.New("report-needs-leaf-path")
		}
		report.facts = append(report.facts, oracleFact{
			path: slices.Clone(path), state: "known", value: oracleCopyWorld(value), hasValue: true,
		})
	}
	return report, nil
}

type oraclePromotionNode struct {
	children map[string]*oraclePromotionNode
	value    any
	leaf     bool
}

func (node *oraclePromotionNode) insert(path []string, value any) error {
	for _, part := range path {
		if node.leaf {
			return errors.New("promotion-path-conflict")
		}
		if node.children == nil {
			node.children = make(map[string]*oraclePromotionNode)
		}
		if node.children[part] == nil {
			node.children[part] = &oraclePromotionNode{}
		}
		node = node.children[part]
	}
	if node.leaf || len(node.children) != 0 {
		return errors.New("promotion-path-conflict")
	}
	node.value, node.leaf = value, true
	return nil
}

func (node *oraclePromotionNode) record() oracleRecord {
	fields := make([]oracleField, 0, len(node.children))
	for key, child := range node.children {
		var rule any
		if child.leaf {
			rule = oracleAtom{oracleCopyWorld(child.value)}
		} else {
			rule = child.record()
		}
		fields = append(fields, oracleField{identity: key, presence: "required", rule: rule})
	}
	slices.SortFunc(fields, func(left, right oracleField) int { return cmp.Compare(left.identity, right.identity) })
	return oracleRecord{fields: fields}
}

func oraclePromotionFact(facts []oracleFact, path []string) (oracleFact, bool) {
	if len(path) == 0 {
		return oracleFact{}, false
	}
	var selected oracleFact
	found := false
	for _, fact := range facts {
		if slices.Equal(fact.path, path) {
			if found || fact.state != "known" {
				return oracleFact{}, false
			}
			selected, found = fact, true
		}
	}
	return selected, found
}

func oraclePromote(facts []oracleFact, paths [][]string) (oracleRecord, error) {
	if err := oracleFacts(facts); err != nil {
		return oracleRecord{}, err
	}
	var root oraclePromotionNode
	for _, path := range paths {
		fact, ok := oraclePromotionFact(facts, path)
		if !ok {
			return oracleRecord{}, errors.New("promotion-needs-known-fact")
		}
		if err := root.insert(path, fact.value); err != nil {
			return oracleRecord{}, err
		}
	}
	result := root.record()
	if _, err := oracleAccepts(result, oracleObject{}, oracleBudget); err != nil {
		return oracleRecord{}, err
	}
	return result, nil
}

func (key oracleCaptureKey) equal(other oracleCaptureKey) bool {
	return key.stream == other.stream && slices.Equal(key.path, other.path)
}

func (demand oracleDemand) experimental() bool {
	return demand.mode == "selected" || demand.mode == "exhaustive"
}

func oracleValidateDemands(demands []oracleDemand, producers []oracleProducer) error {
	for i, demand := range demands {
		if slices.ContainsFunc(demands[:i], func(prior oracleDemand) bool { return slices.Equal(prior.scope, demand.scope) }) {
			return errors.New("duplicate-demand-scope")
		}
	}
	for _, demand := range demands {
		switch demand.mode {
		case "none", "operational", "inherit", "selected", "exhaustive":
		default:
			return errors.New("invalid-demand")
		}
		if demand.experimental() && len(demand.streams) == 0 {
			return errors.New("capture-scope-required")
		}
		for _, stream := range demand.streams {
			provided := slices.ContainsFunc(producers, func(producer oracleProducer) bool {
				return producer.key.stream == stream && oraclePathPrefix(producer.key.path, demand.scope)
			})
			if !provided {
				return errors.New("unsupported-capture")
			}
		}
	}
	return nil
}

type oracleCaptureStep struct {
	source       oracleProducer
	demand       oracleDemand
	experimental bool
	operational  bool
}

func oraclePlanCapture(producer oracleProducer, demands []oracleDemand, supported, operational []oracleCaptureKey) (oracleCaptureStep, error) {
	step := oracleCaptureStep{source: producer, operational: slices.ContainsFunc(operational, producer.key.equal)}
	scopeDepth := -1
	for _, demand := range demands {
		if demand.mode != "inherit" && len(demand.scope) > scopeDepth && oraclePathPrefix(producer.key.path, demand.scope) {
			step.demand, scopeDepth = demand, len(demand.scope)
		}
	}
	step.experimental = step.demand.experimental() && slices.Contains(step.demand.streams, producer.key.stream)
	if !step.experimental && !step.operational {
		return step, nil
	}
	if oracleCaptureForbidden(producer, step, demands) {
		return oracleCaptureStep{}, errors.New("policy-conflict")
	}
	if step.experimental && !slices.ContainsFunc(supported, producer.key.equal) {
		return oracleCaptureStep{}, errors.New("unsupported-capture")
	}
	if producer.collect == nil {
		return oracleCaptureStep{}, errors.New("invalid-source-result")
	}
	return step, nil
}

func oracleCapture(demands []oracleDemand, producers []oracleProducer, supported, operational []oracleCaptureKey) (oracleCaptureResult, error) {
	if len(demands)+len(producers)+len(supported) > 256 {
		return oracleCaptureResult{}, errors.New("limit-exceeded")
	}
	if err := oracleValidateDemands(demands, producers); err != nil {
		return oracleCaptureResult{}, err
	}
	for _, key := range operational {
		if !slices.ContainsFunc(producers, func(producer oracleProducer) bool { return key.equal(producer.key) }) {
			return oracleCaptureResult{}, errors.New("operational-input-unavailable")
		}
	}
	var plan []oracleCaptureStep
	for _, producer := range producers {
		step, err := oraclePlanCapture(producer, demands, supported, operational)
		if err != nil {
			return oracleCaptureResult{}, err
		}
		if step.experimental || step.operational {
			plan = append(plan, step)
		}
	}
	return oracleCollect(plan)
}

func oracleCollect(plan []oracleCaptureStep) (oracleCaptureResult, error) {
	var result oracleCaptureResult
	work := oracleWork{remaining: oracleBudget}
	for _, step := range plan {
		values, ok := step.source.collect().([]any)
		if !ok {
			return oracleCaptureResult{}, errors.New("invalid-source-result")
		}
		for _, value := range values {
			if err := work.value(value, 0); err != nil {
				return oracleCaptureResult{}, err
			}
		}
		result.add(step, values)
	}
	return result, nil
}

func (result *oracleCaptureResult) add(step oracleCaptureStep, values []any) {
	if step.operational {
		result.operationalCount++
	}
	if !step.experimental {
		return
	}
	item := oracleCaptureItem{key: step.source.key, values: values}
	result.collected = append(result.collected, item)
	if step.demand.retain {
		result.retained = append(result.retained, item)
	}
	if step.demand.export {
		result.exported = append(result.exported, item)
	}
}

type oracleMailbox struct {
	value int
	full  bool
}

type oracleCounters struct {
	values  [2]int
	mailbox [2]oracleMailbox
}

func (model *oracleCounters) apply(actor int, action string) error {
	switch action {
	case "increment":
		model.values[actor]++
	case "send":
		peer := 1 - actor
		if model.mailbox[peer].full {
			return errors.New("action-not-enabled")
		}
		model.mailbox[peer] = oracleMailbox{value: model.values[actor], full: true}
	case "receive":
		message := model.mailbox[actor]
		if !message.full {
			return errors.New("action-not-enabled")
		}
		model.values[actor] = message.value
		model.mailbox[actor] = oracleMailbox{}
	default:
		return errors.New("unknown-action")
	}
	return nil
}

func oracleAbstractRun(schedule []oracleAction, limit int, recordTrace bool) (map[string]int, []any, error) {
	var model oracleCounters
	var trace []any
	for index, operation := range schedule {
		if index >= limit {
			return nil, nil, errors.New("limit-exceeded")
		}
		var actor int
		switch operation.actor {
		case "a":
			actor = 0
		case "b":
			actor = 1
		default:
			return nil, nil, errors.New("unknown-action")
		}
		before := model.values[actor]
		if err := model.apply(actor, operation.action); err != nil {
			return nil, nil, err
		}
		if recordTrace {
			trace = append(trace, oracleObject{
				{name: "actor", value: operation.actor},
				{name: "action", value: operation.action},
				{name: "before", value: before},
				{name: "after", value: model.values[actor]},
			})
		}
	}
	return map[string]int{"a": model.values[0], "b": model.values[1]}, trace, nil
}

func oracleCaptureForbidden(producer oracleProducer, step oracleCaptureStep, demands []oracleDemand) bool {
	for _, demand := range demands {
		if oraclePathPrefix(producer.key.path, demand.scope) &&
			(step.experimental && demand.forbidExperimental || slices.Contains(demand.forbidden, producer.key.stream)) {
			return true
		}
	}
	return false
}
