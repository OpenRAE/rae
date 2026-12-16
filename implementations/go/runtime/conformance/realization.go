package conformance

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/conformance/realization"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type realizationRun struct {
	cases                   []portable.Case
	probeSet, targetBinding string
	native                  bool
}
type realizationContext struct {
	envelope                          binding.RealizationEnvelopeV1
	basis                             portable.ExecutionBasis
	observer, probeSet, targetBinding string
}

func (c realizationContext) base(name string) portable.Case {
	envelope := document(c.envelope)
	return portable.Case{Name: name, Contract: "realization-envelope-v1", Valid: true, Basis: c.basis, EnvelopeDigest: stringValue(envelope, "digest"), Configuration: stringValue(mapValue(envelope, "configuration"), "configuration_digest"), ProbeSetDigest: c.probeSet, TargetBinding: c.targetBinding}
}
func envelopeBinding(target Target, envelope binding.RealizationEnvelopeV1) string {
	identity, _ := target.Manifest.Identity.Value()
	version, _ := identity.Version.Value()
	doc := document(envelope)
	config := mapValue(doc, "configuration")
	return fmt.Sprintf("backend-target:%s@%s;mode=%s;envelope=%s;configuration=%s", targetName(target), version, stringValue(config, "mode"), stringValue(doc, "digest"), stringValue(config, "configuration_digest"))
}
func envelopeIdentityMatches(offered map[string]any, envelope binding.RealizationEnvelopeV1) bool {
	selected := document(envelope)
	for offeredKey, selectedKey := range map[string]string{"contract_id": "contract_id", "envelope_id": "id", keySchemaVersion: keySchemaVersion, "digest": "digest"} {
		if offered[offeredKey] != selected[selectedKey] {
			return false
		}
	}
	return offered["configuration_digest"] == mapValue(selected, "configuration")["configuration_digest"]
}
func (r *Runner) realizationCases(ctx context.Context, target Target, options TargetOptions) (realizationRun, error) {
	run := realizationRun{}
	offered := mapValue(manifestDocument(target), "realization_envelope")
	if offered == nil {
		return run, nil
	}
	scope := realizationContext{basis: options.Basis, observer: options.ObserverVersion}
	if scope.basis == "" {
		scope.basis = portable.HermeticLive
	}
	if scope.observer == "" {
		scope.observer = "raes-realization-observer/v1"
	}
	if options.Envelope == nil {
		result := scope.base("realization-envelope-binding")
		appendFailure(&result, "conformance.realization-envelope-unavailable", "runtime.target.realization-envelope")
		run.cases = []portable.Case{result}
		return run, nil
	}
	scope.envelope = *options.Envelope
	scope.targetBinding = envelopeBinding(target, scope.envelope)
	run.targetBinding = scope.targetBinding
	if !envelopeIdentityMatches(offered, scope.envelope) {
		result := scope.base("realization-envelope-binding")
		appendFailure(&result, "conformance.realization-envelope-mismatch", "runtime.target.realization-envelope")
		run.cases = []portable.Case{result}
		return run, nil
	}
	positives, positiveDS, err := sdl.EnvelopeProbes(scope.envelope, true) //nolint:contextcheck // The admitted probe owner has no context parameter.
	if err != nil {
		return run, err
	}
	negatives, negativeDS, err := sdl.EnvelopeProbes(scope.envelope, false) //nolint:contextcheck // The admitted probe owner has no context parameter.
	if err != nil {
		return run, err
	}
	ds := append(slices.Clone(positiveDS), negativeDS...)
	if len(ds) > 0 || len(positives) == 0 {
		result := scope.base("realization-envelope-constructive")
		result.Diagnostics = ds
		result.Outcome = portable.OutcomeUnsupported
		run.cases = []portable.Case{result}
		return run, nil
	}
	scope.probeSet, err = realizationProbeSet(positives, negatives)
	if err != nil {
		return run, err
	}
	run.probeSet = scope.probeSet
	if options.Realization == nil {
		result := scope.base("realization-harness-required")
		result.Outcome = portable.OutcomeUnsupported
		result.Diagnostics = []diagnostic.Diagnostic{failed("conformance.realization-harness-missing", "runtime.target.realization-conformance")}
		run.cases = []portable.Case{result}
		return run, nil
	}
	tasks := r.realizationTasks(target, options.Realization, scope, positives, negatives)
	run.cases, err = runOrdered(ctx, tasks)
	if err != nil {
		return run, err
	}
	if options.NativeConformance && scope.basis != portable.NativeLive {
		result := scope.base("native-conformance-basis")
		appendFailure(&result, "conformance.native-basis-required", "runtime.target.execution-basis")
		run.cases = append(run.cases, result)
	}
	run.native = options.NativeConformance && scope.basis == portable.NativeLive && slices.ContainsFunc(run.cases, func(c portable.Case) bool { return c.Passed }) && !slices.ContainsFunc(run.cases, func(c portable.Case) bool { return !c.Passed })
	return run, nil
}
func (r *Runner) realizationCase(ctx context.Context, target Target, harness realization.Harness, scope realizationContext, name string, probe sdl.EnvelopeProbe, positive bool) (portable.Case, error) {
	payload, ok := probe.Payload.Document().(map[string]any)
	if !ok {
		return scope.base(name), invalid()
	}
	request := realization.Request{ProbeDigest: probe.Digest, ProbeKind: "positive", Payload: payload, Negative: !positive, EnvelopeDigest: stringValue(document(scope.envelope), "digest"), ConfigurationDigest: stringValue(mapValue(document(scope.envelope), "configuration"), "configuration_digest"), ObserverVersion: scope.observer}
	if positive {
		compiled, err := processor.CompileInstantiated(probe.Scenario)
		if err != nil {
			return positivePlanFailure(scope, name, probe.Path), nil //nolint:nilerr // Refused constructive planning is a failed case; no harness call is authorized.
		}
		plan, err := planning.PlanWithManifest(compiled, target.Manifest, planning.Options{RealizationEnvelope: &scope.envelope, Scope: materializationProbeScope(target)})
		if err != nil || plan.Plan == nil || errorsPresent(plan.Diagnostics) {
			return positivePlanFailure(scope, name, probe.Path), nil //nolint:nilerr // Refused constructive planning is a failed case; no harness call is authorized.
		}
		provisioning := plan.Plan.Provisioning()
		request.Plan = &provisioning
	} else {
		request.ProbeKind = "negative"
		var err error
		request.ProbeDigest, err = sortedProbeDigest(payload)
		if err != nil {
			return scope.base(name), err
		}
	}
	evidence, err := harness.Execute(ctx, request)
	if err != nil {
		return scope.base(name), err
	}
	return realizationMeasuredCase(name, scope, request, evidence), nil
}
func positivePlanFailure(scope realizationContext, name, path string) portable.Case {
	result := scope.base(name)
	appendFailure(&result, "conformance.positive-probe-plan-failed", path)
	return result
}
func materializationProbeScope(target Target) *planning.Scope {
	versions, _ := target.Manifest.SupportedContractVersions.Value()
	if !slices.Contains(versions, "backend-materialization-attestation-v1") {
		return nil
	}
	name := targetName(target)
	run := "target-conformance-" + nonce()
	return &planning.Scope{TargetName: &name, RunID: &run}
}
func sortedProbeDigest(value any) (string, error) {
	raw, err := admittedBytes(value)
	if err != nil {
		return "", err
	}
	canonical, err := canonjson.Sorted(raw, true)
	if err != nil {
		return "", err
	}
	return digest.SHA256(canonical), nil
}

func realizationProbeSet(positives, negatives []sdl.EnvelopeProbe) (string, error) {
	material := []string{}
	for _, p := range positives {
		material = append(material, p.Digest)
	}
	for _, p := range negatives {
		hash, hashErr := sortedProbeDigest(p.Payload.Document())
		if hashErr != nil {
			return "", hashErr
		}
		material = append(material, hash)
	}
	probeSet, err := sortedProbeDigest(map[string]any{"probe_digests": material})
	if err != nil {
		return "", err
	}
	return probeSet, nil
}

func (r *Runner) realizationTasks(target Target, harness realization.Harness, scope realizationContext, positives, negatives []sdl.EnvelopeProbe) []caseTask {
	tasks := []caseTask{}
	for _, positive := range []bool{true, false} {
		probes := positives
		kind := "positive"
		if !positive {
			probes = negatives
			kind = "negative"
		}
		for index, probe := range probes {
			name := "realization-" + kind + "-" + strconv.Itoa(index+1)
			tasks = append(tasks, caseTask{name, "realization-envelope-v1", func(ctx context.Context) (portable.Case, error) {
				return r.realizationCase(ctx, target, harness, scope, name, probe, positive)
			}})
		}
	}
	return tasks
}
