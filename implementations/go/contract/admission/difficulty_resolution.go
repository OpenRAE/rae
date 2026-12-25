package admission

import (
	"encoding/json"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

const (
	fieldStateCut            = "state_cut"
	fieldObservedCut         = "observed_cut"
	fieldCoordinate          = "coordinate"
	fieldObservationInputs   = "observation_inputs"
	fieldExpectedHistoryHead = "expected_history_head"
	fieldHistoryHead         = "history_head"
	fieldIdempotencyKey      = "idempotency_key"
	fieldPolicyID            = "policy_id"
	fieldPolicyVersion       = "policy_version"
	fieldPolicyDigest        = "policy_digest"
	dispositionDenied        = "denied"

	modelDifficultyDecision    = "DifficultyDecisionRecordModel"
	modelDifficultyObservation = "DifficultyObservationReferenceModel"
	maximumDifficultyInputs    = 64

	addressObservationInputs = "/" + fieldObservationInputs
	addressHistoryHead       = "/" + fieldExpectedHistoryHead
)

// AdaptiveThresholdProfileDigest identifies the one evaluator that
// ResolveDifficulty supports: the rule with the lowest priority number that
// matches its observation selects the action.
const AdaptiveThresholdProfileDigest = "sha256:727da7fd8a5bc39aac13bd40051c62223f8dc839a8080a213fc1f8225ddb467f"

// DifficultyResolution is one adaptive-difficulty decision, or the
// diagnostics that explain why the request has no decision.
type DifficultyResolution struct {
	Decision    Fragment
	Diagnostics []diagnostic.Diagnostic
}

// ResolveDifficulty resolves one exact-cut request against a declared policy
// (SCE-003). It takes a DifficultyPolicy, a DifficultyDecisionRequest and the
// earlier DifficultyDecision fragments of the run in order. It performs no
// effect. An identical repeated request returns its earlier decision. A
// fragment of another profile is an InvalidInput fault.
func ResolveDifficulty(v *Validator, policy, request Fragment, prior []Fragment) (DifficultyResolution, error) {
	if v == nil {
		return DifficultyResolution{}, fragmentInvalid()
	}
	r := difficultyResolver{owner: v}
	var err error
	if r.policy, err = v.difficultyDocument(policy, DifficultyPolicy, modelDifficultyPolicy); err != nil {
		return DifficultyResolution{}, err
	}
	if r.request, err = v.difficultyRequest(request); err != nil {
		return DifficultyResolution{}, err
	}
	for _, decision := range prior {
		document, decisionErr := v.difficultyDocument(decision, DifficultyDecision, modelDifficultyDecision)
		if decisionErr != nil {
			return DifficultyResolution{}, decisionErr
		}
		r.prior = append(r.prior, document)
	}
	if r.fingerprint, err = jsonDigest(r.request); err != nil {
		return DifficultyResolution{}, fragmentInvalid()
	}
	return r.resolve()
}

func difficultyLimits() ingress.Limits { return ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64} }

// difficultyDocument returns the document with each published default, so
// digests and comparisons do not depend on omitted members.
func (e *Validator) difficultyDocument(input Fragment, profile FragmentProfile, model string) (map[string]any, error) {
	owned, err := nativeFragment(input, profile)
	if err != nil {
		return nil, err
	}
	return e.low.DefaultedObjectFragment(termExperimentRunV1, schemaDefinitionsPrefix+model, owned.data, difficultyLimits())
}

func (e *Validator) difficultyRequest(input Fragment) (map[string]any, error) {
	owned, err := nativeFragment(input, DifficultyDecisionRequest)
	if err != nil {
		return nil, err
	}
	request := object(owned.Document())
	request[fieldExpectedHistoryHead] = at(request, fieldExpectedHistoryHead)
	inputs := make([]any, 0, len(array(at(request, fieldObservationInputs))))
	for _, item := range array(at(request, fieldObservationInputs)) {
		reference, observed := difficultyInput(item)
		raw, err := json.Marshal(reference)
		if err != nil {
			return nil, err
		}
		document, err := e.low.DefaultedObjectFragment(termExperimentRunV1, schemaDefinitionsPrefix+modelDifficultyObservation, raw, difficultyLimits())
		if err != nil {
			return nil, err
		}
		document["value"] = observed
		inputs = append(inputs, document)
	}
	request[fieldObservationInputs] = inputs
	return request, nil
}

// difficultyInput separates the archived reference from its transient value.
func difficultyInput(item any) (reference map[string]any, observed any) {
	reference = map[string]any{}
	for name, member := range object(item) {
		if name == "value" {
			observed = member
			continue
		}
		reference[name] = member
	}
	return reference, observed
}

// difficultyRequestShape ports DifficultyDecisionRequestModel.
func difficultyRequestShape(e *Validator) nativeShape {
	reference := e.definitionCheck(termExperimentRunV1, modelDifficultyObservation)
	return nativeShape{
		required: map[string]nativeCheck{
			fieldPolicyID: portableName, fieldPolicyVersion: textOf(1), fieldPolicyDigest: prefixedDigest, termRunID: textOf(1),
			fieldStateCut: e.definitionCheck(termExperimentRunV1, "DifficultyStateCutModel"), "intervention_count": integerFrom(0),
			fieldIdempotencyKey: textOf(1), "requested_at": textOf(1),
		},
		optional: map[string]nativeCheck{
			fieldExpectedHistoryHead: orNull(prefixedDigest),
			fieldObservationInputs: func(v any) bool {
				return len(array(v)) <= maximumDifficultyInputs && listOf(0, func(item any) bool {
					document, observed := difficultyInput(item)
					return difficultyScalar(observed) && reference(document)
				})(v)
			},
		},
	}
}

// portableName accepts the published portable identifier form.
func portableName(v any) bool {
	s, ok := v.(string)
	return ok && portableNamePattern.MatchString(s)
}

var portableNamePattern = regexp.MustCompile(`\A[a-z0-9][a-z0-9_-]{0,63}\z`)

func difficultyScalar(v any) bool {
	switch v.(type) {
	case string, bool, json.Number:
		return true
	}
	return false
}

func difficultyRequestRules(_ *Validator, v any) error {
	inputs := array(at(v, fieldObservationInputs))
	if len(rowSet(inputs, termSourceID)) != len(inputs) {
		return invalid()
	}
	return timestamps(v, "requested_at")
}

type difficultyResolver struct {
	owner           *Validator
	policy, request map[string]any
	prior           []map[string]any
	fingerprint     string
}

func difficultyFinding(code, address, message string) DifficultyResolution {
	return DifficultyResolution{Diagnostics: []diagnostic.Diagnostic{{
		Code: "difficulty." + code, Severity: termError, Domain: "difficulty", Address: address, Message: message,
	}}}
}

func (r difficultyResolver) resolve() (DifficultyResolution, error) {
	if !matchingFields(r.request, r.policy, fieldPolicyID, fieldPolicyVersion, fieldPolicyDigest) {
		return difficultyFinding("policy-mismatch", "/policy_id", "The decision request does not match the declared policy identity."), nil
	}
	if !r.continuousHistory() {
		return difficultyFinding("history-conflict", addressHistoryHead, "The supplied adaptive-decision history is discontinuous or belongs to another scope."), nil
	}
	for _, decision := range r.prior {
		if equal(at(decision, fieldIdempotencyKey), at(r.request, fieldIdempotencyKey)) {
			return r.replay(decision)
		}
	}
	if !equal(at(r.request, fieldExpectedHistoryHead), r.head()) {
		return difficultyFinding("history-conflict", addressHistoryHead, "The expected adaptive-decision history head is stale."), nil
	}
	if len(r.prior) > 0 && !numericGreater(at(r.request, fieldStateCut, fieldCoordinate), at(r.last(), fieldStateCut, fieldCoordinate)) {
		return difficultyFinding("state-cut-conflict", "/state_cut", "The adaptive-decision state cut must advance the current run episode order."), nil
	}
	if stringAt(r.policy, "condition") == conditionFixed {
		return r.fixed()
	}
	return r.adaptive()
}

func (r difficultyResolver) last() map[string]any { return r.prior[len(r.prior)-1] }

func (r difficultyResolver) head() any {
	if len(r.prior) == 0 {
		return nil
	}
	return at(r.last(), fieldHistoryHead)
}

func sameDifficultyOrder(left, right any) bool {
	return matchingFields(left, right, "order_domain", "episode_id")
}

func (r difficultyResolver) continuousHistory() bool {
	var head, cut any
	for _, decision := range r.prior {
		current := at(decision, fieldStateCut)
		if !equal(at(decision, "prior_history_head"), head) ||
			!matchingFields(decision, r.policy, fieldPolicyID, fieldPolicyVersion, fieldPolicyDigest) ||
			!matchingFields(decision, r.request, termRunID) || !sameDifficultyOrder(current, at(r.request, fieldStateCut)) ||
			cut != nil && !numericGreater(at(current, fieldCoordinate), cut) {
			return false
		}
		head, cut = at(decision, fieldHistoryHead), at(current, fieldCoordinate)
	}
	return true
}

func (r difficultyResolver) replay(decision map[string]any) (DifficultyResolution, error) {
	if stringAt(decision, "request_fingerprint") != r.fingerprint {
		return difficultyFinding("idempotency-conflict", "/idempotency_key", "The idempotency identity was already used for a different bounded decision request."), nil
	}
	return r.admitted(decision)
}

func (r difficultyResolver) admitted(decision map[string]any) (DifficultyResolution, error) {
	admitted, err := AdmitFragment(r.owner, DifficultyDecision, decision, difficultyLimits())
	return DifficultyResolution{Decision: admitted}, err
}

func (r difficultyResolver) fixed() (DifficultyResolution, error) {
	if len(array(at(r.request, fieldObservationInputs))) > 0 || !countEqual(at(r.request, "intervention_count"), 0) {
		return difficultyFinding("fixed-authority-invalid", addressObservationInputs, "Fixed difficulty requests must not supply adaptive observations or intervention state."), nil
	}
	return r.decide(conditionFixed, nil)
}

func (r difficultyResolver) adaptive() (DifficultyResolution, error) {
	if finding := r.observationFinding(); finding != nil {
		return *finding, nil
	}
	evaluator := at(r.policy, "evaluator_ref")
	if stringAt(evaluator, fieldRefID) != "adaptive-threshold-v1" || stringAt(evaluator, fieldRefVersion) != "1.0.0" || stringAt(evaluator, "ref_digest") != AdaptiveThresholdProfileDigest {
		return r.decide(statusUnsupported, nil)
	}
	if disposition := r.bounded(); disposition != "" {
		return r.decide(disposition, nil)
	}
	rule := r.selectedRule()
	if rule == nil {
		return r.decide("no-change", nil)
	}
	return r.decide(termSelected, rule)
}

func (r difficultyResolver) observationFinding() *DifficultyResolution {
	inputs, sources := array(at(r.request, fieldObservationInputs)), at(r.policy, "observation_sources")
	if !equalSet(rowSet(inputs, termSourceID), keySet(sources)) {
		finding := difficultyFinding("observation-set-mismatch", addressObservationInputs, "The decision request must supply exactly the policy's declared observation sources.")
		return &finding
	}
	for _, item := range inputs {
		source := at(sources, stringAt(item, termSourceID))
		if !equal(at(item, "source_ref"), at(source, "source_ref")) {
			finding := difficultyFinding("observation-source-mismatch", addressObservationInputs, "An observation input does not match the policy's exact source definition.")
			return &finding
		}
		age := coordinateDistance(at(r.request, fieldStateCut), at(item, fieldObservedCut))
		maximum, bounded := number(at(source, "maximum_age"))
		if !matchingFields(item, r.request, termRunID) || !sameDifficultyOrder(at(item, fieldObservedCut), at(r.request, fieldStateCut)) ||
			age == nil || age.Sign() < 0 || !bounded || age.Cmp(maximum) > 0 {
			finding := difficultyFinding("observation-cut-invalid", addressObservationInputs, "An observation input is outside the declared run, episode, order, or freshness boundary.")
			return &finding
		}
	}
	return nil
}

// coordinateDistance returns the steps from the earlier to the later cut.
func coordinateDistance(later, earlier any) *big.Rat {
	left, lok := number(at(later, fieldCoordinate))
	right, rok := number(at(earlier, fieldCoordinate))
	if !lok || !rok {
		return nil
	}
	return left.Sub(left, right)
}

// bounded returns the disposition that a policy bound forces, or no text.
func (r difficultyResolver) bounded() string {
	bounds := at(r.policy, "bounds")
	if !numericGreater(at(bounds, "maximum_interventions"), at(r.request, "intervention_count")) {
		return "terminal"
	}
	if len(r.prior) == 0 {
		return ""
	}
	if r.closerThan(r.last(), at(bounds, "minimum_decision_interval")) {
		return dispositionDenied
	}
	for _, decision := range slices.Backward(r.prior) {
		if stringAt(decision, "disposition") == termSelected {
			if r.closerThan(decision, at(bounds, "cooldown")) {
				return dispositionDenied
			}
			break
		}
	}
	return ""
}

func (r difficultyResolver) closerThan(decision map[string]any, bound any) bool {
	distance := coordinateDistance(at(r.request, fieldStateCut), at(decision, fieldStateCut))
	minimum, ok := number(bound)
	return distance == nil || !ok || distance.Cmp(minimum) < 0
}

func (r difficultyResolver) selectedRule() any {
	observed := map[string]any{}
	for _, item := range array(at(r.request, fieldObservationInputs)) {
		observed[stringAt(item, termSourceID)] = at(item, "value")
	}
	rules := make([]any, 0, len(object(at(r.policy, "threshold_rules"))))
	for _, rule := range object(at(r.policy, "threshold_rules")) {
		rules = append(rules, rule)
	}
	slices.SortFunc(rules, func(a, b any) int {
		if numericGreater(at(b, "priority"), at(a, "priority")) {
			return -1
		}
		return 1
	})
	for _, rule := range rules {
		if thresholdMatches(stringAt(rule, "operator"), observed[stringAt(rule, "observation_source_id")], at(rule, "threshold")) {
			return rule
		}
	}
	return nil
}

// thresholdMatches compares typed values. An order comparison needs two
// numbers. An equality comparison treats a Boolean as the number 0 or 1, as
// the published profile does.
func thresholdMatches(operator string, observed, threshold any) bool {
	switch operator {
	case "eq":
		return equal(booleanNumber(observed), booleanNumber(threshold))
	case "ne":
		return !equal(booleanNumber(observed), booleanNumber(threshold))
	}
	left, lok := number(observed)
	right, rok := number(threshold)
	if !lok || !rok {
		return false
	}
	order := left.Cmp(right)
	return map[string]bool{"lt": order < 0, "lte": order <= 0, "gte": order >= 0, "gt": order > 0}[operator]
}

func booleanNumber(v any) any {
	if flag, ok := v.(bool); ok {
		if flag {
			return json.Number("1")
		}
		return jsonZero
	}
	return v
}

func (r difficultyResolver) decide(disposition string, rule any) (DifficultyResolution, error) {
	observations := make([]any, 0, len(array(at(r.request, fieldObservationInputs))))
	for _, item := range array(at(r.request, fieldObservationInputs)) {
		reference, _ := difficultyInput(item)
		observations = append(observations, reference)
	}
	affected := []any{}
	if rule != nil {
		affected = array(at(r.policy, termActions, stringAt(rule, "action_id"), "affected_refs"))
	}
	const identityLength = 24
	decision := map[string]any{
		termDecisionID:        "difficulty-decision-" + strings.TrimPrefix(r.fingerprint, "sha256:")[:identityLength],
		fieldIdempotencyKey:   at(r.request, fieldIdempotencyKey),
		"request_fingerprint": r.fingerprint, "prior_history_head": r.head(),
		fieldPolicyID: at(r.policy, fieldPolicyID), fieldPolicyVersion: at(r.policy, fieldPolicyVersion), fieldPolicyDigest: at(r.policy, fieldPolicyDigest),
		termRunID: at(r.request, termRunID), fieldStateCut: at(r.request, fieldStateCut), "observation_refs": observations,
		"trigger_rule_id": at(rule, "rule_id"), "selected_action_id": at(rule, "action_id"), "affected_refs": affected,
		"disposition": disposition, fieldDecidedAt: at(r.request, "requested_at"), "validity_effect": at(r.policy, "validity_effect"),
	}
	head, err := jsonDigest(decision)
	if err != nil {
		return DifficultyResolution{}, err
	}
	decision[fieldHistoryHead] = head
	return r.admitted(decision)
}
