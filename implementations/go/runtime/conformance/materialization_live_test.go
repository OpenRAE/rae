package conformance

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type materializationPhaseReference struct {
	Document     json.RawMessage   `json:"document"`
	Resources    []json.RawMessage `json:"resources"`
	Requirements []json.RawMessage `json:"requirements"`
}
type materializationLiveReference struct {
	Plan         binding.ProvisioningPlanV1    `json:"plan"`
	Predecessor  binding.RuntimeSnapshotV1     `json:"predecessor"`
	Source       string                        `json:"source"`
	Manifest     backend.Manifest              `json:"manifest"`
	Envelope     binding.RealizationEnvelopeV1 `json:"envelope"`
	Original     materializationPhaseReference `json:"original"`
	Materialized materializationPhaseReference `json:"materialized"`
}

// This explicit fixture compiler returns independent Python phase projections.
// Dynamic execution provenance comes from the source bytes supplied by the owner.
type materializationReferenceCompiler struct {
	reference materializationLiveReference
}

func (c materializationReferenceCompiler) CompileMaterialization(request admission.MaterializationCompileRequest) (admission.MaterializationCompilation, error) {
	phase := c.reference.Original
	if request.ContractID == "materialized-scenario-v1" {
		phase = c.reference.Materialized
	}
	resources := make([][]byte, len(phase.Resources))
	for i, raw := range phase.Resources {
		resources[i] = slices.Clone(raw)
	}
	requirements := make([][]byte, len(phase.Requirements))
	for i, raw := range phase.Requirements {
		requirements[i] = slices.Clone(raw)
	}
	doc, full := slices.Clone(request.Source), slices.Clone(request.Source)
	if request.ContractID == "materialized-scenario-v1" {
		parsed, err := sdl.Parse(request.Source, sdl.DefaultParseOptions())
		if err != nil {
			return admission.MaterializationCompilation{}, err
		}
		doc, err = sdl.DocumentBytes(parsed)
		if err != nil {
			return admission.MaterializationCompilation{}, err
		}
		full, err = sdl.ModelBytes(parsed)
		if err != nil {
			return admission.MaterializationCompilation{}, err
		}
	}
	return admission.MaterializationCompilation{SourceSHA256: digest.SHA256(request.Source), Document: doc, FullDocument: full, Resources: resources, RealizationRequirements: requirements}, nil
}
func (c materializationReferenceCompiler) NormalizeMaterializationNode(request admission.MaterializationNodeProjection) (json.RawMessage, error) {
	node := mapValue(mapValue(document(c.reference.Materialized.Document), "nodes"), request.Name)
	if node == nil {
		return nil, invalid()
	}
	return json.Marshal(node)
}
func (materializationReferenceCompiler) MaterializationExecutionSnapshot() admission.MaterializationExecutionSnapshot {
	return admission.MaterializationExecutionSnapshot{}
}

type reportingReferenceProvisioner struct {
	backend.Provisioner

	reference     materializationLiveReference
	calls         int
	omit, misbind bool
	last          map[string]any
}

func (p *reportingReferenceProvisioner) Apply(ctx context.Context, plan binding.ProvisioningPlanV1, previous binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	p.calls++
	p.last = document(plan)
	result, err := p.Provisioner.Apply(ctx, plan, previous)
	if err != nil || p.omit {
		return result, err
	}
	owner, err := liveAdmission()
	if err != nil {
		return result, err
	}
	planDigest, previousDigest, err := admission.BackendPreparationCommitments(owner, plan, previous)
	if err != nil {
		return result, err
	}
	source := mapValue(p.last, "materialization_source")
	snapshot := document(json.RawMessage(stringValue(source, "snapshot")))
	doc := mapValue(snapshot, "scenario")
	delete(doc, "instantiation_provenance")
	provenance := mapValue(document(p.reference.Materialized.Document), "materialization_provenance")
	mapValue(provenance, "authored_digest")["value"] = source["authored_digest"]
	mapValue(provenance, "instantiated_digest")["value"] = source["instantiated_digest"]
	provenance["plan_digest"], provenance["predecessor_digest"] = planDigest, previousDigest
	provenance["operation_id"], provenance["run_id"] = p.last["operation_id"], source["run_id"]
	if p.misbind {
		provenance["run_id"] = "another-run"
	}
	doc["materialization_provenance"] = provenance
	raw, err := json.Marshal(doc)
	if err != nil {
		return result, err
	}
	submission, err := runtimecontract.NewMaterializationSubmission(raw)
	result.MaterializationAttestation = &submission
	return result, err
}

func materializationLiveFixture(t *testing.T) (Target, TargetOptions, *reportingReferenceProvisioner) {
	t.Helper()
	raw, err := os.ReadFile("testdata/materialization-live-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference materializationLiveReference
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	base, err := stub.NewProvisionerWithConfiguration(stub.Configuration{Envelope: &reference.Envelope})
	if err != nil {
		t.Fatal(err)
	}
	backend := &reportingReferenceProvisioner{Provisioner: base, reference: reference}
	_, options := targetFixture(t, stub.DefaultOptions())
	target := Target{Name: "attesting", Manifest: reference.Manifest, Components: control.Components{Provisioner: backend}}
	options.Profile = profileProvisioningOnly
	options.ReferenceSource = []byte(reference.Source)
	options.Envelope = &reference.Envelope
	options.Runtime.Materialization = materializationReferenceCompiler{reference: reference}
	options.Runtime.Store = &temporalStoreCapture{AtomicStore: options.Runtime.Store}
	options.Identity = operator("target:attesting")
	return target, options, backend
}

func TestNegotiatedMaterializationArchivesOnlyBoundNativeReports(t *testing.T) {
	for _, mode := range []string{"accepted", "omitted", "misbound"} {
		t.Run(mode, func(t *testing.T) { checkMaterializationReport(t, mode) })
	}
}
func checkMaterializationReport(t *testing.T, mode string) {
	t.Helper()
	target, options, native := materializationLiveFixture(t)
	native.omit, native.misbind = mode == "omitted", mode == "misbound"
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	cases, _, err := runner.targetCases(t.Context(), target, profileProvisioningOnly, options)
	if err != nil {
		t.Fatal(err)
	}
	if native.calls != 1 {
		t.Fatalf("native calls:%d", native.calls)
	}
	for _, name := range []string{"target-provisioning", "target-snapshot"} {
		index := slices.IndexFunc(cases, func(c portable.Case) bool { return c.Name == name })
		if index < 0 {
			t.Fatalf("missing case:%s", name)
		}
		if cases[index].Passed != (mode == "accepted") {
			t.Fatalf("%s result differs for %s", name, mode)
		}
	}
	scope := materializationProbeScope(target)
	if scope == nil || scope.TargetName == nil || *scope.TargetName != "attesting" {
		t.Fatal("manifest identity replaced the configured probe scope")
	}
	checkRetainedMaterializationInventory(t, options, mode)
}
func checkRetainedMaterializationInventory(t *testing.T, options TargetOptions, mode string) {
	t.Helper()
	capture, ok := options.Runtime.Store.(*temporalStoreCapture)
	if !ok {
		t.Fatal("missing disposable store capture")
	}
	doc := snapshotDocument(capture.snapshot)
	if mapValue(doc, "entries")["provision.node.host"] == nil {
		t.Fatal("native cleanup inventory was lost")
	}
	archives := listValue(doc, "materialization_attestations")
	expected := 0
	if mode == "accepted" {
		expected = 1
	}
	if len(archives) != expected {
		t.Fatalf("retained archives:%d expected:%d", len(archives), expected)
	}
}

func TestMaterializationNativeCommitmentsMatchIndependentPython(t *testing.T) {
	_, _, backend := materializationLiveFixture(t)
	owner, err := liveAdmission()
	if err != nil {
		t.Fatal(err)
	}
	plan, previous, err := admission.BackendPreparationCommitments(owner, backend.reference.Plan, backend.reference.Predecessor)
	if err != nil {
		t.Fatal(err)
	}
	provenance := mapValue(document(backend.reference.Materialized.Document), "materialization_provenance")
	if plan != provenance["plan_digest"] || previous != provenance["predecessor_digest"] {
		t.Fatalf("independent native commitments differ: plan:%s previous:%s", plan, previous)
	}
}

func TestUnsafeMaterializationTargetNameFailsBeforeNativeExecution(t *testing.T) {
	target, options, native := materializationLiveFixture(t)
	doc := document(target.Manifest)
	doc["supported_contract_versions"] = append(listValue(doc, "supported_contract_versions"), "backend-runtime-descendants-v1")
	raw, marshalErr := json.Marshal(doc)
	if marshalErr != nil {
		t.Fatal(marshalErr)
	}
	if decodeErr := json.Unmarshal(raw, &target.Manifest); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	target.Components.Provisioner = inventoryReferenceProvisioner{native}
	target.Name = "local descendants"
	options.Identity = operator("target:local descendants")
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	cases, _, err := runner.targetCases(t.Context(), target, profileProvisioningOnly, options)
	if err != nil {
		t.Fatal(err)
	}
	if native.calls != 0 {
		t.Fatal("unsafe target identity reached native execution")
	}
	for _, result := range cases {
		if result.Name == "target-provisioning" && result.Passed {
			t.Fatal("unsafe identity passed planning")
		}
	}
}

type inventoryReferenceProvisioner struct{ *reportingReferenceProvisioner }

func (p inventoryReferenceProvisioner) RefreshInventory(ctx context.Context, plan binding.ProvisioningPlanV1, previous binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	return p.Apply(ctx, plan, previous)
}
