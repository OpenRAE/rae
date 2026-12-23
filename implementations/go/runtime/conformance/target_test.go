package conformance

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type operator string

func (o operator) ActorRef() string  { return "operator" }
func (o operator) ScopeRef() string  { return "role:operator" }
func (o operator) TargetRef() string { return string(o) }

type authority struct{}

func (authority) Authorize(context.Context, control.Identity, string, string) error { return nil }

func targetFixture(t *testing.T, flags stub.Options) (Target, TargetOptions) {
	t.Helper()
	flags.WithRealizationEnvelope = true
	manifest, err := stub.ManifestWithVersion(flags, "12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../../contracts/realization-envelopes/reference-emulation/in-process-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var envelope binding.RealizationEnvelopeV1
	if err = json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	provisioner, err := stub.NewProvisionerWithConfiguration(stub.Configuration{Envelope: &envelope})
	if err != nil {
		t.Fatal(err)
	}
	identity, _ := manifest.Identity.Value()
	name, _ := identity.Name.Value()
	target := Target{Name: name, Manifest: manifest, Components: control.Components{Provisioner: provisioner}}
	if flags.WithOrchestrator {
		target.Components.Orchestrator, err = stub.NewOrchestrator()
		if err != nil {
			t.Fatal(err)
		}
	}
	if flags.WithEvaluator {
		target.Components.Evaluator, err = stub.NewEvaluator()
		if err != nil {
			t.Fatal(err)
		}
	}
	budget := control.DefaultSupervision()
	// Cold schema loading under the race detector must not use the product budgets.
	for _, limit := range []*time.Duration{&budget.Admission, &budget.Execution, &budget.Observation, &budget.Commit, &budget.Drain} {
		*limit = 2 * time.Minute
	}
	options := TargetOptions{Envelope: &envelope, Runtime: control.Options{Store: store.NewMemory(), Authority: authority{}, Supervision: budget}, Identity: operator("target:" + name), ReferenceSource: []byte("name: conformance\nnodes: {vm: {type: compute}}\n")}
	return target, options
}

func TestBackendProfileInference(t *testing.T) {
	for _, row := range []struct {
		flags stub.Options
		want  string
	}{{stub.Options{}, profileProvisioningOnly}, {stub.Options{WithOrchestrator: true}, "orchestration-capable"}, {stub.Options{WithOrchestrator: true, WithEvaluator: true}, profileOrchestrationEvaluation}, {stub.Options{WithOrchestrator: true, WithEvaluator: true, WithParticipantRuntime: true}, profileFullControlPlane}} {
		manifest := profileTestManifest(t, row.flags)
		if got := ProfileForManifest(manifest); got != row.want {
			t.Errorf("profile = %q, want %q", got, row.want)
		}
	}
}

func TestBackendTargetChecksRuntimeMutation(t *testing.T) {
	target, options := targetFixture(t, stub.Options{WithOrchestrator: true, WithEvaluator: true})
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := r.CheckTarget(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"target-manifest", "target-provisioning", "target-snapshot"} {
		index := slices.IndexFunc(report.Cases, func(c portable.Case) bool { return c.Name == name })
		if index < 0 {
			t.Errorf("case %q is absent", name)
			continue
		}
		if !report.Cases[index].Passed {
			t.Errorf("case %s = %+v, want pass", name, report.Cases[index])
		}
	}
	if _, err := r.checker.EncodeReport(report); err != nil {
		t.Fatal(err)
	}
}

type inertProvisioner struct{ backend.Provisioner }

func (p inertProvisioner) Apply(_ context.Context, _ binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return runtimecontract.ApplyResult{Success: true, Snapshot: snapshot}, nil
}
func (p inertProvisioner) Prepare(ctx context.Context, plan binding.ProvisioningPlanV1, snapshot binding.RuntimeSnapshotV1) (runtimecontract.RealizationPreparation, error) {
	preparer, ok := p.Provisioner.(backend.PreparingProvisioner)
	if !ok {
		return runtimecontract.RealizationPreparation{}, invalid()
	}
	return preparer.Prepare(ctx, plan, snapshot)
}
func TestBackendTargetRejectsNoMutation(t *testing.T) {
	target, options := targetFixture(t, stub.Options{WithOrchestrator: true, WithEvaluator: true})
	target.Components.Provisioner = inertProvisioner{target.Components.Provisioner}
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := r.CheckTarget(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed {
		t.Fatal("inert backend passed")
	}
	found := false
	for _, c := range report.Cases {
		found = found || slices.ContainsFunc(c.Diagnostics, func(d diagnostic.Diagnostic) bool {
			return d.Code == "conformance.provisioning-empty" || d.Code == "conformance.provisioning-failed"
		})
	}
	if !found {
		t.Fatalf("no provisioning refusal: %+v", report.Diagnostics)
	}
}

func TestTargetRetainsSelectedModularCoverageFailures(t *testing.T) {
	target, options := targetFixture(t, stub.Options{WithOrchestrator: true, WithEvaluator: true})
	options.ModularSelection = &ModularSelection{Obligations: []string{"duplicate"}}
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := r.CheckTarget(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	if report.Passed || !slices.ContainsFunc(report.Cases, func(c portable.Case) bool {
		return c.ModularControl != nil && c.ModularControl.Obligation == "duplicate" && c.Outcome == portable.OutcomeUnsupported
	}) {
		t.Fatal("selected modular coverage disappeared")
	}
	if _, err = r.checker.EncodeReport(report); err != nil {
		t.Fatal(err)
	}
}
func TestTargetFeatureDeclarationDoesNotCertifyToolRealization(t *testing.T) {
	target := policyTarget(t)
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	cases, err := r.featureCases(target, profileFullControlPlane)
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 8 {
		t.Fatalf("feature cases %d, want 8", len(cases))
	}
	for _, c := range cases {
		if !c.Passed {
			t.Fatal(c)
		}
		if c.Feature == "tool_affordances" || c.Feature == "scoped_tool_affordances" {
			if c.Effective != "" || c.ManifestDigest == "" {
				t.Fatal("tool declaration was upgraded to realization")
			}
		}
	}
}

func TestTargetDrivesParticipantLifecycle(t *testing.T) {
	target, options := targetFixture(t, stub.DefaultOptions())
	participant, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	target.Components.Participant = participant
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := r.CheckTarget(t.Context(), target, options)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"participant-initialize", "participant-reset", "participant-terminate", "participant-restart", "participant-snapshot-consistent"} {
		index := slices.IndexFunc(report.Cases, func(c portable.Case) bool { return c.Name == name })
		if index < 0 {
			t.Errorf("missing lifecycle case %s", name)
			continue
		}
		if !report.Cases[index].Passed {
			t.Error(report.Cases[index])
		}
	}
}

func TestNegotiatedTargetSnapshotRequiresAnArchivedAttestation(t *testing.T) {
	r, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	result, err := r.targetSnapshotCase(binding.RuntimeSnapshotV1{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(result.Diagnostics, func(d diagnostic.Diagnostic) bool { return d.Code == "conformance.materialization-not-archived" }) {
		t.Fatal("negotiated reporting had no archive evidence")
	}
	ordinary, err := r.targetSnapshotCase(binding.RuntimeSnapshotV1{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(ordinary.Diagnostics, func(d diagnostic.Diagnostic) bool { return d.Code == "conformance.materialization-not-archived" }) {
		t.Fatal("unnegotiated reporting acquired an archive obligation")
	}
}

func TestMaterializationProbeBindsTheDeclaredTargetIdentity(t *testing.T) {
	target, _ := targetFixture(t, stub.DefaultOptions())
	target.Name = "independent-target"
	if got := targetName(target); got != "independent-target" {
		t.Fatalf("configured target identity was replaced by manifest identity: %s", got)
	}
}

func TestTargetNamesCannotConflictBeforeProbeExecution(t *testing.T) {
	target, options := targetFixture(t, stub.DefaultOptions())
	target.Name = "independent-target"
	target.Providers.Name = "another-target"
	if _, err := openProbe(t.Context(), target, options.Runtime, nil); err == nil {
		t.Fatal("conflicting target identities reached runtime admission")
	}
}

func profileTestManifest(t *testing.T, flags stub.Options) backend.Manifest {
	t.Helper()
	manifest, err := stub.Manifest(stub.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	caps := mapValue(doc, "capabilities")
	if caps == nil {
		t.Fatal("manifest has no capabilities")
	}
	if !flags.WithOrchestrator {
		delete(caps, "orchestrator")
	}
	if !flags.WithEvaluator {
		delete(caps, "evaluator")
	}
	if !flags.WithParticipantRuntime {
		delete(caps, "participant_runtime")
	}
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	manifest = backend.Manifest{}
	if err = json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	return manifest
}

func TestProvisioningOnlyDefaultProbeExecutesItsNativePhase(t *testing.T) {
	target, options := targetFixture(t, stub.DefaultOptions())
	doc := manifestDocument(target)
	caps := mapValue(doc, "capabilities")
	for _, role := range []string{"orchestrator", "evaluator", "participant_runtime"} {
		delete(caps, role)
	}
	bindings := []any{}
	for _, row := range objectRows(listValue(doc, "concept_bindings")) {
		scope := stringValue(row, "scope")
		if strings.HasPrefix(scope, "capabilities.orchestrator.") || strings.HasPrefix(scope, "capabilities.evaluator.") || strings.HasPrefix(scope, "capabilities.participant_runtime.") {
			continue
		}
		bindings = append(bindings, row)
	}
	doc["concept_bindings"] = bindings
	raw, marshalErr := json.Marshal(doc)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	if decodeErr := json.Unmarshal(raw, &target.Manifest); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	target.Components.Orchestrator = nil
	target.Components.Evaluator = nil
	target.Components.Participant = nil
	options.ReferenceSource = nil
	native := &countedProvisioningProbe{Provisioner: target.Components.Provisioner}
	target.Components.Provisioner = native
	captured := &temporalStoreCapture{AtomicStore: options.Runtime.Store}
	options.Runtime.Store = captured
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	cases, _, err := runner.targetCases(t.Context(), target, profileProvisioningOnly, options)
	if err != nil {
		t.Fatalf("default probe error:%v native calls:%d", err, native.calls)
	}
	if native.calls != 1 {
		t.Fatalf("default provisioning calls:%d cases:%+v", native.calls, cases)
	}
	if len(mapValue(snapshotDocument(captured.snapshot), "entries")) == 0 {
		t.Fatal("default provisioning produced no native inventory")
	}
	for _, result := range cases {
		if result.Name == "target-provisioning" && !result.Passed {
			t.Fatal("default provisioning-only probe failed")
		}
	}
}

type countedProvisioningProbe struct {
	backend.Provisioner

	calls int
}

func (p *countedProvisioningProbe) Apply(ctx context.Context, plan binding.ProvisioningPlanV1, previous binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	p.calls++
	return p.Provisioner.Apply(ctx, plan, previous)
}
