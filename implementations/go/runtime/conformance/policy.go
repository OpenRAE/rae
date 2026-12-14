package conformance

import (
	"context"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type policyMeasurement struct {
	Released, Refused, InvalidRecord, MutatedExisting, Audited bool
	BackendCalls                                               int
	Dispositions, EvidenceRefs                                 []string
	Declared, Effective, Counterexample                        string
}

func policyFeature(feature string) bool {
	return slices.Contains([]string{"participant_declassification", "participant_directed_inject_delivery", "participant_egress_projection", "participant_ingress_admission", "participant_intervention", "participant_transformation"}, feature)
}
func participantCapability(t Target) map[string]any {
	return mapValue(mapValue(manifestDocument(t), "capabilities"), "participant_runtime")
}
func declaredFeatures(t Target, include func(string) bool) []map[string]any {
	rows := []map[string]any{}
	for _, v := range listValue(participantCapability(t), "feature_support") {
		if row, ok := v.(map[string]any); ok && include(stringValue(row, "feature")) {
			rows = append(rows, row)
		}
	}
	return rows
}
func declaredLevel(t Target, feature string) string {
	for _, row := range declaredFeatures(t, func(f string) bool { return f == feature }) {
		return stringValue(row, "support_level")
	}
	return ""
}
func policyLimitations() []string {
	return []string{"Results are bounded by the named target, profile, harness case policy, and execution environment.", "Manifest validity and method presence do not establish participant-policy realization."}
}
func policyNonClaims() []string {
	return []string{"Does not establish policy noninterference; finite refutation attempts are not the universal obligation.", "Does not establish trace equivalence, simulation, refinement, or bisimulation.", "Does not establish native-backend enforcement or behavior outside the executed cases."}
}
func unprobedBinding(feature string) portable.ParticipantPolicyBinding {
	unknown := "unknown: no authorized probe outcome was established"
	return portable.ParticipantPolicyBinding{Obligation: "unsupported-capability", Claim: portable.Claim{TaxonomyID: "raes-behavioral-relations", TaxonomyRevision: "rev8", RelationID: "capability-declaration", Subject: "Unestablished participant-policy declaration for feature " + feature, QuantifierScope: "single-artifact", EvidenceScope: "structural", EvidenceBoundary: "A static manifest declaration only; no authorized participant-policy behavior was observed, so no case, trace, participant, or backend behavior is quantified.", AssuranceStatus: "defined", Limitations: policyLimitations(), ExplicitNonClaims: policyNonClaims()}, ParticipantRef: unknown, AudienceRef: unknown, MemoryScope: unknown, PolicyID: unknown, PolicyRevision: unknown, PolicyDecisionRef: unknown, DecisionCutRef: unknown, Assumptions: portable.ParticipantPolicyAssumptions{OrderModel: unknown, SchedulerClass: unknown, EnvironmentClass: unknown, Nondeterminism: unknown, TerminationAndProgress: unknown, Timing: unknown, Probability: unknown, PartialOrder: unknown}}
}
func unprobedPolicy(t Target, profile, feature string) portable.Case {
	binding := unprobedBinding(feature)
	return portable.Case{Name: "participant-policy-" + feature + "-unprobed", Contract: crossingContract, Valid: true, Outcome: portable.OutcomeUnsupported, Feature: feature, Declared: declaredLevel(t, feature), Diagnostics: []diagnostic.Diagnostic{failed("conformance.participant-policy-probe-missing", feature)}, FiniteScope: "Static declaration only for target " + targetName(t) + " under profile " + profile + "; no authorized participant-policy behavior was established.", Limitations: policyLimitations(), ExplicitNonClaims: policyNonClaims(), PolicyBinding: &binding}
}
func (r *Runner) policyCases(ctx context.Context, target Target, profile string, harness PolicyHarness) ([]portable.Case, error) {
	declared := declaredPolicyFeatures(target)
	if len(declared) == 0 {
		return nil, nil
	}
	supplied, supplyErr := suppliedPolicyCases(ctx, target, harness)
	if canceled(ctx) != nil {
		return nil, canceled(ctx)
	}
	if supplyErr != nil {
		supplied.cases = nil
	}
	var tasks []caseTask
	for _, probe := range supplied.cases {
		tasks = append(tasks, caseTask{name: "participant-policy-" + probe.Obligation, contract: crossingContract, run: func(ctx context.Context) (portable.Case, error) {
			return r.policyCase(ctx, target, profile, supplied.digest, probe)
		}})
	}
	results, err := runOrdered(ctx, tasks)
	if err != nil {
		return nil, err
	}
	established := map[string]bool{}
	for i, result := range results {
		if supplied.cases[i].Expectation == resultReleased && result.Passed && result.Effective != "" {
			established[supplied.cases[i].Feature] = true
		}
	}
	for _, feature := range declared {
		if !established[feature] {
			c := unprobedPolicy(target, profile, feature)
			if supplyErr != nil {
				c.Diagnostics = []diagnostic.Diagnostic{failed("conformance.participant-policy-probe-failed", feature)}
			}
			results = append(results, c)
		}
	}
	return results, nil
}
func policyViolations(probe PolicyCase, m policyMeasurement) []string {
	var out []string
	if m.InvalidRecord {
		out = append(out, "invalid-record")
	}
	if m.MutatedExisting {
		out = append(out, "mutated-record")
	}
	allowed := []string{"permit", "transform"}
	if probe.Expectation == resultDenied {
		allowed = []string{decisionDeny, supportUnsupported}
	}
	if probe.Expectation == deliveryWithheld {
		allowed = []string{decisionWithhold, decisionDeny}
	}
	if len(m.Dispositions) > 0 && !slices.ContainsFunc(m.Dispositions, func(d string) bool { return slices.Contains(allowed, d) }) {
		out = append(out, "disposition")
	}
	switch probe.Expectation {
	case resultDenied, deliveryWithheld:
		out = append(out, policyRefusalViolations(probe, m)...)
	case resultReleased:
		out = append(out, policyReleaseViolations(m)...)
	default:
		out = append(out, "expectation-invalid")
	}
	return out
}
func policyRefusalViolations(probe PolicyCase, m policyMeasurement) []string {
	var out []string
	if !m.Refused {
		out = append(out, "not-refused")
	}
	if m.Released {
		out = append(out, resultReleased)
	}
	if m.BackendCalls > 0 {
		out = append(out, "backend-called")
	}
	if probe.ExpectAudit && !m.Audited {
		out = append(out, "audit-missing")
	}
	if probe.Expectation == deliveryWithheld && len(m.Dispositions) == 0 {
		out = append(out, "withholding-missing")
	}
	return out
}
func policyReleaseViolations(m policyMeasurement) []string {
	var out []string

	if m.Refused {
		out = append(out, "authorized-refusal")
	}
	if !m.Released {
		out = append(out, "release-missing")
	}
	if len(m.EvidenceRefs) == 0 {
		out = append(out, "evidence-missing")
	}
	if m.Effective != m.Declared {
		out = append(out, "support-downgrade")
	}
	return out
}

func (r *Runner) policyCase(ctx context.Context, target Target, profile, digest string, probe PolicyCase) (result portable.Case, err error) {
	result = portable.Case{Name: "participant-policy-" + probe.Obligation, Contract: crossingContract, Valid: true, Feature: probe.Feature, Declared: declaredLevel(target, probe.Feature), ProbeSetDigest: digest, PolicyBinding: &probe.Binding, Limitations: policyLimitations(), ExplicitNonClaims: policyNonClaims(), FiniteScope: "Single-fault " + probe.Obligation + " probe for target " + targetName(target) + " under profile " + profile + ", probe set " + digest + "; no unexecuted participant, policy, strategy, scheduler, environment, or trace is quantified."}
	if result.Declared == "" {
		appendFailure(&result, "conformance.participant-policy-probe-failed", probe.Feature)
		return result, nil
	}
	counts := newCounts()
	counts.includeReads = true
	probe.Runtime.EnforceFinalSinkFlowControl = new(true)
	owner, err := openProbe(ctx, target, probe.Runtime, counts)
	if err != nil {
		appendFailure(&result, "conformance.participant-policy-probe-failed", probe.Feature)
		return result, nil // An unavailable probe is reported as a failed case.
	}
	cleanup := true
	defer func() {
		recordProbeClosure(&result, cleanup)
		if err != nil {
			appendFailure(&result, "conformance.participant-policy-probe-failed", probe.Feature)
			err = nil
		}
	}()
	defer finishProbe(ctx, owner.plane, &err, &cleanup)
	measured, err := r.measurePolicy(ctx, owner, target, probe)
	if err != nil {
		return result, err
	}
	violations := append(policyViolations(probe, measured), policyEvidenceViolations(probe, measured)...)
	for range violations {
		result.Diagnostics = append(result.Diagnostics, failed("conformance.participant-policy-overclaim", probe.Feature))
	}
	result.Passed = len(violations) == 0
	result.Declared = measured.Declared
	result.Effective = measured.Effective
	result.EvidenceRefs = measured.EvidenceRefs
	if measured.Counterexample != "" {
		binding := probe.Binding
		binding.CounterexampleRef = &measured.Counterexample
		result.PolicyBinding = &binding
	}
	return result, nil
}
func (r *Runner) measurePolicy(ctx context.Context, owner *probeOwner, target Target, probe PolicyCase) (policyMeasurement, error) {
	if err := preparePolicy(ctx, owner, probe); err != nil {
		return policyMeasurement{}, err
	}
	owner.counts.clear()
	before, err := owner.capture(ctx, probe.Identity)
	if err != nil {
		return policyMeasurement{}, err
	}
	var operationID string
	released, refused, err := drivePolicy(ctx, owner, probe, &operationID)
	if err != nil {
		if category, known := fault.CategoryOf(err); !known || category != fault.Authorization || (probe.Operation != policyStatusProjection && probe.Operation != policyInjectDelivery) {
			return policyMeasurement{}, err
		}
		released, refused = false, true
	}
	after, err := owner.capture(ctx, probe.Identity)
	if err != nil {
		return policyMeasurement{}, err
	}
	m := policyMeasurement{Released: released, Refused: refused, Declared: declaredLevel(target, probe.Feature)}
	for _, count := range owner.counts.snapshot() {
		m.BackendCalls += count
	}
	prior, records := crossingRecords(before.doc), crossingRecords(after.doc)
	m.MutatedExisting = len(records) < len(prior) || !equalValue(records[:min(len(records), len(prior))], prior)
	m.InvalidRecord, err = validatePolicyHistories(ctx, probe.Runtime.CrossingPolicy, after.snapshot, records)
	if err != nil {
		return m, err
	}
	fresh := policyFreshRecords(probe, before, after)
	m.Audited = policyMatchingAudit(probe, before, after, fresh, operationID)
	m.recordFacts(fresh, 0)
	if m.Effective == "" {
		m.Effective = m.Declared
	}
	if len(m.Dispositions) > 0 {
		m.Counterexample = "crossing-disposition:" + m.Dispositions[len(m.Dispositions)-1]
	}
	return m, nil
}
func drivePolicy(ctx context.Context, owner *probeOwner, probe PolicyCase, operationID *string) (bool, bool, error) {
	switch probe.Operation {
	case "action-ingress":
		receipt, err := owner.action(ctx, probe.Identity, probe.Action)
		if err != nil {
			return false, false, err
		}
		id, state, err := operationState(ctx, owner.plane, probe.Identity, receipt)
		*operationID = id
		return state == stateSucceeded, state != stateSucceeded, err
	case "supervisory-control":
		receipt, err := owner.plane.RecordParticipantControl(ctx, probe.Identity, probe.Participant, probe.Control, probe.Evidence, probe.Key)
		if err != nil {
			return false, false, err
		}
		id, state, err := operationState(ctx, owner.plane, probe.Identity, receipt)
		*operationID = id
		return state == stateSucceeded, state != stateSucceeded, err
	case policyStatusProjection, policyInjectDelivery:
		service, err := control.ParticipantServiceFor(owner.plane, nil)
		if err != nil {
			return false, false, err
		}
		view, _, err := service.ReadStatus(ctx, probe.Identity, probe.Participant, control.ParticipantViewScope{Evidence: probe.Evidence, IdempotencyKey: probe.Key})
		if err != nil {
			return false, false, err
		}
		if probe.Operation == policyStatusProjection || view == nil {
			return view != nil, view == nil, nil
		}
		_, err = owner.plane.DeliverParticipantDirectedView(ctx, probe.Identity, probe.Participant, *view, probe.Evidence, probe.Key+"-delivery")
		return err == nil, err != nil, err
	default:
		return false, false, invalid()
	}
}

func validatePolicyHistories(ctx context.Context, resolver control.CrossingResolver, snapshot binding.RuntimeSnapshotV1, records []map[string]any) (bool, error) {
	var invalidRecord bool
	checked := map[string]bool{}
	for _, record := range records {
		participant := stringValue(record, "participant_address")
		if !checked[participant] {
			_, historyErr := checkedCrossingHistory(ctx, resolver, snapshot, participant)
			if historyErr != nil {
				if !refusal(historyErr) {
					return false, historyErr
				}
				invalidRecord = true
			}
			checked[participant] = true
		}
	}
	return invalidRecord, nil
}

func (m *policyMeasurement) recordFacts(records []map[string]any, priorCount int) {
	for i, record := range records {
		occurrence := mapValue(record, "occurrence")
		if i >= priorCount && stringValue(occurrence, "disposition") != "" {
			m.Dispositions = append(m.Dispositions, stringValue(occurrence, "disposition"))
		}
		if posture := stringValue(occurrence, "backend_posture"); posture != "" {
			m.Effective = posture
		}
		for _, ref := range stringsOf(listValue(occurrence, "required_evidence_refs")) {
			if !slices.Contains(m.EvidenceRefs, ref) {
				m.EvidenceRefs = append(m.EvidenceRefs, ref)
			}
		}
	}
}

func preparePolicy(ctx context.Context, owner *probeOwner, probe PolicyCase) error {
	if err := owner.initialize(ctx, probe.Identity, probe.Participant, probe.Episode); err != nil {
		return err
	}
	for _, setup := range probe.Setup {
		if _, err := owner.action(ctx, probe.Identity, setup); err != nil {
			return err
		}
	}
	return nil
}

func declaredPolicyFeatures(target Target) []string {
	var declared []string
	for _, row := range declaredFeatures(target, policyFeature) {
		if stringValue(row, "support_level") != supportUnsupported {
			declared = append(declared, stringValue(row, "feature"))
		}
	}
	slices.Sort(declared)
	return declared
}

type policyProbeSet struct {
	cases  []PolicyCase
	digest string
}

func suppliedPolicyCases(ctx context.Context, target Target, harness PolicyHarness) (policyProbeSet, error) {
	if harness == nil {
		return policyProbeSet{}, nil
	}
	return isolated(ctx, func() (policyProbeSet, error) {
		cases, digest, err := harness.Cases(ctx, target)
		return policyProbeSet{cases, digest}, err
	})
}
