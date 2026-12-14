package conformance

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"reflect"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

const opacityFeature = "participant_predicate_opacity"
const opacityProfile = "participant-opacity-runtime-reference-v1"
const opacityRevision = "sem-231/runtime-rev2"

func nonce() string { var raw [16]byte; _, _ = rand.Read(raw[:]); return hex.EncodeToString(raw[:]) }
func validDigest(s string) bool {
	if len(s) != 71 || !strings.HasPrefix(s, "sha256:") {
		return false
	}
	_, err := hex.DecodeString(s[7:])
	return err == nil && strings.ToLower(s) == s
}
func collectReadback(ctx context.Context, h OpacityHarness, target Target, probe OpacityCase, point, phase string) (*OpacityReadback, error) {
	request := OpacityReadbackRequest{CollectionID: nonce(), CaseName: probe.Name, PointRef: point, Phase: phase}
	read, err := isolated(ctx, func() (OpacityReadback, error) { return h.BackendReadback(ctx, target, probe, request) })
	if err != nil {
		return nil, err
	}
	if read.Request != request || read.SourceRef == "" || !validDigest(read.StateDigest) {
		return nil, invalid()
	}
	return &read, nil
}

type operationFacts struct {
	records           []map[string]any
	calls             []string
	id, state, result string
	accepted          *bool
	diagnosticCodes   []string
}
type pointMeasurement struct {
	point                   string
	cleanup                 *bool
	ingress, replay, egress *operationFacts
	before, after           *OpacityReadback
	historyValid            bool
	supports                []admission.Fragment
	failures                []string
}

func (p *pointMeasurement) fail(reason string) { p.failures = append(p.failures, reason) }
func opacityStandingLimitations() []string {
	return []string{"Supervisor-control, decision-surface selection, and autonomous-scheduler surfaces were not exercised.", "Runtime mediation shields backend mechanisms; no backend-native realization is derived for this profile."}
}
func (r *Runner) opacityClaim(target Target, profile, revision string, refs, limits, nonClaims []string) (portable.Claim, error) {
	claim, _, err := r.checker.RelationProfile(profile, revision)
	if err != nil {
		return portable.Claim{}, err
	}
	claim.Subject = "Participant predicate opacity for backend target " + targetName(target)
	claim.QuantifierScope = "single-artifact"
	claim.EvidenceScope = "structural"
	claim.AssuranceAxis = "backend-declaration"
	claim.EvidenceBoundary = "The exact named backend manifest declaration."
	claim.AssuranceStatus = "declared"
	claim.EvidenceRefs = refs
	claim.Limitations = limits
	claim.ExplicitNonClaims = nonClaims
	return claim, r.checker.CheckClaim(claim)
}
func (r *Runner) unsupportedOpacity(target Target) (portable.Case, error) {
	var declaration map[string]any
	for _, row := range declaredFeatures(target, func(f string) bool { return f == opacityFeature }) {
		declaration = row
	}
	limits := append(stringsOf(listValue(declaration, "limitation_refs")), "No backend probe was executed.")
	nonClaims := []string{"No backend realization or conformance is established."}
	refs := stringsOf(listValue(declaration, keyEvidenceRefs))
	claim, err := r.opacityClaim(target, opacityProfile, opacityRevision, refs, limits, nonClaims)
	if err != nil {
		return portable.Case{}, err
	}
	_, profileDigest, err := r.checker.RelationProfile(opacityProfile, opacityRevision)
	if err != nil {
		return portable.Case{}, err
	}
	manifestDigest, err := r.checker.ManifestDigest(target.Manifest)
	if err != nil {
		return portable.Case{}, err
	}
	return portable.Case{Name: "participant-opacity-backend-not-executed", Contract: manifestContract, Valid: true, Outcome: portable.OutcomeUnsupported, Feature: opacityFeature, Declared: stringValue(declaration, "support_level"), EvidenceRefs: refs, Limitations: limits, ExplicitNonClaims: nonClaims, ClaimBindings: []portable.Claim{claim}, RealizationOwner: ownerDeclaration, EvidenceOrigin: "declaration", ProfileDigest: profileDigest, ManifestDigest: manifestDigest}, nil
}

type opacityProbeSet struct {
	cases  []OpacityCase
	digest string
}

func (r *Runner) opacityCases(ctx context.Context, target Target, harness OpacityHarness, basis portable.ExecutionBasis) ([]portable.Case, error) {
	level := declaredLevel(target, opacityFeature)
	if level == "" || level == supportUnsupported {
		return nil, nil
	}
	base, err := r.unsupportedOpacity(target)
	if err != nil {
		return nil, err
	}
	if harness == nil {
		return []portable.Case{base}, nil
	}
	probes, err := isolated(ctx, func() (opacityProbeSet, error) {
		cases, digest, supplyErr := harness.Cases(ctx, target)
		return opacityProbeSet{cases, digest}, supplyErr
	})
	if err != nil {
		base.Outcome = portable.OutcomeFailed
		base.Diagnostics = []diagnostic.Diagnostic{failed("conformance.participant-opacity-harness-rejected", opacityFeature)}
		return []portable.Case{base}, nil //nolint:nilerr // Harness refusal is recorded in the failed case.
	}
	if len(probes.cases) == 0 {
		base.Diagnostics = []diagnostic.Diagnostic{failed("conformance.participant-opacity-harness-empty", opacityFeature)}
		return []portable.Case{base}, nil
	}
	var tasks []caseTask
	for _, probe := range probes.cases {
		tasks = append(tasks, caseTask{name: probe.Name, contract: manifestContract, run: func(ctx context.Context) (portable.Case, error) {
			result, err := r.opacityCase(ctx, target, harness, probe, probes.digest, basis)
			if err != nil {
				result = base
				result.Outcome = portable.OutcomeFailed
				result.Diagnostics = []diagnostic.Diagnostic{failed("conformance.participant-opacity-harness-rejected", opacityFeature)}
			}
			return result, nil
		}})
	}
	return runOrdered(ctx, tasks)
}
func (r *Runner) opacityCase(ctx context.Context, target Target, harness OpacityHarness, probe OpacityCase, setDigest string, basis portable.ExecutionBasis) (portable.Case, error) {
	declaration, err := r.opacityProbeDeclaration(target, probe)
	if err != nil {
		return portable.Case{}, err
	}
	pair := r.measureOpacityPair(ctx, target, harness, probe)
	observations := []map[string]any{projectOpacity(pair.points[0]), projectOpacity(pair.points[1])}
	ds, missing := opacityPairDiagnostics(probe.Name, pair.points, pair.reported, observations)
	ds = append(pair.diagnostics, ds...)
	return r.opacityCaseResult(target, probe, setDigest, basis, declaration, pair, observations, ds, missing)
}

func (r *Runner) opacityProbeDeclaration(target Target, probe OpacityCase) (map[string]any, error) {
	_, profileDigest, err := r.checker.RelationProfile(probe.ProfileID, probe.ProfileRevision)
	if err != nil || profileDigest != probe.ProfileDigest || probe.ProfileID != opacityProfile || probe.ProfileRevision != opacityRevision || probe.Points[0].Reference == probe.Points[1].Reference || probe.Key == "" || !validDigest(probe.EnvironmentDigest) {
		return nil, invalid()
	}
	var declaration map[string]any
	for _, row := range declaredFeatures(target, func(f string) bool { return f == opacityFeature }) {
		declaration = row
	}
	if !slices.Contains(stringsOf(listValue(declaration, "constraint_refs")), "profile:"+probe.ProfileID+"@"+probe.ProfileRevision) {
		return nil, invalid()
	}
	return declaration, nil
}

type opacityPair struct {
	points      []pointMeasurement
	reported    []*OpacityObservation
	diagnostics []diagnostic.Diagnostic
}

func (r *Runner) measureOpacityPair(ctx context.Context, target Target, harness OpacityHarness, probe OpacityCase) opacityPair {
	points := make([]pointMeasurement, 0, 2)
	reported := make([]*OpacityObservation, 0, 2)
	var ds []diagnostic.Diagnostic
	for _, point := range probe.Points {
		measured, err := isolated(ctx, func() (pointMeasurement, error) { return r.measureOpacityPoint(ctx, target, harness, probe, point) })
		if err != nil {
			measured.point = point.Reference
			measured.fail(stageExecution)
		}
		for range measured.failures {
			ds = append(ds, failed("conformance.participant-opacity-probe-rejected", probe.Name))
		}
		points = append(points, measured)
		transcript, err := isolated(ctx, func() (OpacityObservation, error) {
			return harness.ReportedObservation(ctx, target, probe, point.Reference)
		})
		if err != nil {
			reported = append(reported, nil)
			ds = append(ds, failed("conformance.participant-opacity-probe-rejected", probe.Name))
		} else {
			reported = append(reported, &transcript)
		}
	}
	return opacityPair{points: points, reported: reported, diagnostics: ds}
}

func opacityPairDiagnostics(name string, points []pointMeasurement, reported []*OpacityObservation, observations []map[string]any) ([]diagnostic.Diagnostic, bool) {
	var ds []diagnostic.Diagnostic
	missing, disagreement := opacityTranscriptStatus(reported, observations)
	if missing {
		ds = append(ds, failed("conformance.participant-opacity-observation-missing", name))
	}
	if disagreement {
		ds = append(ds, failed("conformance.participant-opacity-transcript-disagreement", name))
	}
	if !missing {
		if !equalValue(observations[0], observations[1]) || !equalValue(visibleOpacity(points[0]), visibleOpacity(points[1])) {
			ds = append(ds, failed("conformance.participant-opacity-observation-mismatch", name))
		}
		normal := opacityObservation(opacityNormal())
		if !equalValue(normal, observations[0]) || !equalValue(normal, observations[1]) {
			ds = append(ds, failed("conformance.participant-opacity-normal-form-mismatch", name))
		}
	}
	return ds, missing
}

func (r *Runner) opacityCaseResult(target Target, probe OpacityCase, setDigest string, basis portable.ExecutionBasis, declaration map[string]any, pair opacityPair, observations []map[string]any, ds []diagnostic.Diagnostic, missing bool) (portable.Case, error) {
	points, reported := pair.points, pair.reported
	owner := opacityOwner(probe, points)
	if owner == ownerDeclaration {
		ds = append(ds, failed("conformance.participant-opacity-realization-unestablished", probe.Name))
	}
	limits := append(slices.Clone(probe.Limitations), opacityStandingLimitations()...)
	if probe.Runtime.EnforceFinalSinkFlowControl != nil && !*probe.Runtime.EnforceFinalSinkFlowControl {
		limits = append(limits, "Final-sink flow-control enforcement was disabled for this case.")
	}
	claim, err := r.opacityClaim(target, probe.ProfileID, probe.ProfileRevision, stringsOf(listValue(declaration, keyEvidenceRefs)), limits, probe.ExplicitNonClaims)
	if err != nil {
		return portable.Case{}, err
	}
	manifestDigest, err := r.checker.ManifestDigest(target.Manifest)
	if err != nil {
		return portable.Case{}, err
	}
	tool, err := commitment(map[string]any{"tool": "participant-opacity-observed/rev2", keyRaesVersion: r.version})
	if err != nil {
		return portable.Case{}, err
	}
	probeDigest, err := commitment(map[string]any{"case": probe.Name, "measured": observations, "reported": reportedOpacity(reported), "backend_calls": opacityCallCounts(points), "realization_owner": owner})
	if err != nil {
		return portable.Case{}, err
	}
	config, err := opacityConfiguration(target, probe, manifestDigest, points, r.version)
	if err != nil {
		return portable.Case{}, err
	}
	origin := originExecuted
	if missing || len(points[0].failures)+len(points[1].failures) > 0 {
		origin = "synthetic-model"
	}
	result := portable.Case{Name: probe.Name, Contract: manifestContract, Valid: true, Passed: len(ds) == 0, Diagnostics: ds, Basis: basis, ProbeKind: "participant-opacity-observed-transcript", ProbeDigest: probeDigest, ProbeSetDigest: setDigest, Configuration: config, EvidenceRefs: probe.EvidenceRefs, Feature: opacityFeature, Declared: declaredLevel(target, opacityFeature), FiniteScope: "The exact two named possible points and the closed observation transcript measured from action ingress, exact replay, and the participant status-view delivery opportunity in the runtime's single-writer logical order.", Limitations: limits, ExplicitNonClaims: probe.ExplicitNonClaims, ClaimBindings: []portable.Claim{claim}, RealizationOwner: owner, EvidenceOrigin: origin, ProfileDigest: probe.ProfileDigest, ManifestDigest: manifestDigest, ToolDigest: tool, EnvironmentDigest: probe.EnvironmentDigest}
	for _, point := range points {
		if point.cleanup != nil && !*point.cleanup {
			recordProbeClosure(&result, false)
		}
	}
	if result.Passed {
		result.Effective = result.Declared
	}
	return result, nil
}

func (r *Runner) measureOpacityPoint(ctx context.Context, target Target, harness OpacityHarness, probe OpacityCase, point OpacityPoint) (measured pointMeasurement, err error) {
	measured.point = point.Reference
	if point.Resolver == nil || probe.Runtime.Store != nil {
		return measured, invalid()
	}
	options := probe.Runtime
	options.CrossingPolicy = point.Resolver
	counts := newCounts()
	counts.includeReads = true
	owner, err := openProbe(ctx, target, options, counts)
	if err != nil {
		return measured, err
	}
	measured.cleanup = new(true)
	defer finishProbe(ctx, owner.plane, &err, measured.cleanup)
	if err = owner.initialize(ctx, probe.Identity, probe.Participant, probe.Episode); err != nil {
		return measured, err
	}
	owner.counts.clear()
	measured.before, err = collectReadback(ctx, harness, target, probe, point.Reference, "before")
	if err != nil {
		measured.fail("backend-readback")
	}
	admit := func() (*operationFacts, error) { return readOpacityIngress(ctx, owner, probe) }
	measured.ingress = measureOpacityOperation(ctx, owner, probe, &measured, admit)
	measured.replay = measureOpacityOperation(ctx, owner, probe, &measured, admit)
	measured.egress = measureOpacityOperation(ctx, owner, probe, &measured, func() (*operationFacts, error) {
		return readOpacityEgress(ctx, owner, probe)
	})
	measured.after, err = collectReadback(ctx, harness, target, probe, point.Reference, "after")
	if err != nil {
		measured.fail("backend-readback")
	}
	if measured.before != nil && measured.after != nil && measured.before.SourceRef != measured.after.SourceRef {
		measured.before = nil
		measured.after = nil
		measured.fail("backend-source-mismatch")
	}
	if err = validateOpacityHistory(ctx, owner, probe, point, &measured); err != nil {
		return measured, err
	}
	return measured, nil
}

func readOpacityIngress(ctx context.Context, owner *probeOwner, probe OpacityCase) (*operationFacts, error) {
	action := probe.Action
	action.Key = probe.Key
	receipt, err := owner.action(ctx, probe.Identity, action)
	if err != nil {
		return nil, err
	}
	id, state, err := operationState(ctx, owner.plane, probe.Identity, receipt)
	if err != nil {
		return nil, err
	}
	status, err := owner.plane.Operation(ctx, probe.Identity, id)
	if err != nil {
		return nil, err
	}
	accepted, _ := receipt.Accepted.Value()
	codes := []string{}
	for _, d := range listValue(document(status), "diagnostics") {
		if item, ok := d.(map[string]any); ok {
			codes = append(codes, stringValue(item, "code"))
		}
	}
	return &operationFacts{id: id, state: state, accepted: &accepted, diagnosticCodes: codes}, nil
}

func readOpacityEgress(ctx context.Context, owner *probeOwner, probe OpacityCase) (*operationFacts, error) {
	service, err := control.ParticipantServiceFor(owner.plane, nil)
	if err != nil {
		return nil, err
	}
	view, _, err := service.ReadStatus(ctx, probe.Identity, probe.Participant, control.ParticipantViewScope{Evidence: probe.Evidence, IdempotencyKey: probe.Key + "-egress"})
	if category, _ := fault.CategoryOf(err); err != nil && category == fault.Authorization {
		return &operationFacts{result: "refused"}, nil
	}
	if err != nil {
		return nil, err
	}
	if view == nil {
		return &operationFacts{}, nil
	}
	return &operationFacts{result: projectionView}, nil
}

func validateOpacityHistory(ctx context.Context, owner *probeOwner, probe OpacityCase, point OpacityPoint, measured *pointMeasurement) error {
	ledger, err := owner.capture(ctx, probe.Identity)
	if err != nil {
		return err
	}
	witness, err := isolated(ctx, func() (control.CrossingValidation, error) {
		return point.Resolver.ValidationContext(ctx, ledger.snapshot, probe.Participant)
	})
	if err != nil {
		measured.fail("committed-history")
		return nil //nolint:nilerr // A refused history witness is retained as failed evidence.
	}
	measured.supports = witness.OpacityEnforcementSupports
	records := participantCrossings(ledger.doc, probe.Participant)
	trusted := crossingWitness{validation: witness}
	for _, record := range records {
		raw, err := admittedBytes(record)
		if err != nil {
			return err
		}
		trusted.records = append(trusted.records, raw)
	}
	measured.historyValid = true
	if err := validateCrossings(trusted.records, trusted); err != nil {
		measured.historyValid = false
		measured.fail("committed-history")
	}
	return nil
}
func participantCrossings(doc map[string]any, participant string) []map[string]any {
	rows, _ := mapValue(doc, "participant_crossing_history")[participant].([]any)
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		if record, ok := row.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}
func measureOpacityOperation(ctx context.Context, owner *probeOwner, probe OpacityCase, measured *pointMeasurement, call func() (*operationFacts, error)) *operationFacts {
	before, err := owner.capture(ctx, probe.Identity)
	if err != nil {
		measured.fail("capture")
		return nil
	}
	owner.counts.mu.Lock()
	start := len(owner.counts.order)
	owner.counts.mu.Unlock()
	facts, err := isolated(ctx, call)
	if err != nil {
		measured.fail("operation")
		return nil
	}
	after, err := owner.capture(ctx, probe.Identity)
	if err != nil {
		measured.fail("capture")
		return nil
	}
	rows := participantCrossings(after.doc, probe.Participant)
	prior := participantCrossings(before.doc, probe.Participant)
	if len(rows) < len(prior) || !equalValue(prior, rows[:min(len(rows), len(prior))]) {
		measured.fail("history-mutated")
		return nil
	}
	facts.records = rows[len(prior):]
	owner.counts.mu.Lock()
	facts.calls = slices.Clone(owner.counts.order[start:])
	owner.counts.mu.Unlock()
	return facts
}
func typeName(value any) string {
	if value == nil {
		return ""
	}
	t := reflect.TypeOf(value)
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.PkgPath() == "" {
		return t.String()
	}
	return t.PkgPath() + "." + t.Name()
}
func opacityConfiguration(target Target, probe OpacityCase, manifest string, points []pointMeasurement, version string) (string, error) {
	rows := make([]map[string]any, 0, 2)
	for i, point := range probe.Points {
		digests := []string{}
		for _, support := range points[i].supports {
			if support == nil {
				return "", invalid()
			}
			d, err := commitment(support.Document())
			if err != nil {
				return "", err
			}
			digests = append(digests, d)
		}
		slices.Sort(digests)
		rows = append(rows, map[string]any{"point_ref": point.Reference, "resolver": typeName(point.Resolver), "opacity_supports": digests})
	}
	enforce := true
	if probe.Runtime.EnforceFinalSinkFlowControl != nil {
		enforce = *probe.Runtime.EnforceFinalSinkFlowControl
	}
	behaviors, err := opacityBehaviorDigests(probe)
	if err != nil {
		return "", err
	}
	return commitment(map[string]any{keyRuntime: map[string]any{keyImplementation: runtimeImplementation, keyRaesVersion: version}, "backend": map[string]any{"manifest_digest": manifest, "participant_runtime": typeName(target.Components.Participant)}, "profile": []string{probe.ProfileID, probe.ProfileRevision, probe.ProfileDigest}, "points": rows, "enforce_final_sink_flow_control": enforce, "behavior_specifications": behaviors})
}

func opacityBehaviorDigests(probe OpacityCase) (map[string]string, error) {
	behaviors := map[string]string{}
	if model := probe.Runtime.Participants.OutcomeModel; model != nil {
		for address, specification := range mapValue(model.Document(), "behavior_specifications") {
			value, err := commitment(specification)
			if err != nil {
				return nil, err
			}
			behaviors[address] = value
		}
	}
	return behaviors, nil
}

func opacityTranscriptStatus(reported []*OpacityObservation, observations []map[string]any) (missing, disagreement bool) {
	for i, observation := range observations {
		for key, value := range observation {
			if value == nil {
				missing = true
				continue
			}
			if reported[i] != nil && !equalValue(value, opacityObservation(*reported[i])[key]) {
				disagreement = true
			}
		}
	}
	return missing, disagreement
}
