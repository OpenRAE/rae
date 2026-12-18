package control

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type materializationCompilerFixture struct {
	original, materialized materializationPhaseFixture
}

type materializationPhaseFixture struct {
	SourceSHA256             string                         `json:"SourceSHA256"`
	Document                 json.RawMessage                `json:"Document"`
	FullDocument             json.RawMessage                `json:"FullDocument"`
	Resources                []json.RawMessage              `json:"Resources"`
	CollectionIdentities     map[string][]string            `json:"CollectionIdentities"`
	RealizationRequirements  []json.RawMessage              `json:"RealizationRequirements"`
	NodeCollection           json.RawMessage                `json:"NodeCollection"`
	NodeConcerns             map[string][]json.RawMessage   `json:"NodeConcerns"`
	PreparedNodeRequirements map[string][]json.RawMessage   `json:"PreparedNodeRequirements"`
	OrdinarySelections       map[string]string              `json:"OrdinarySelections"`
	NodePresence             map[string]map[string][]string `json:"NodePresence"`
}

func (c materializationCompilerFixture) CompileMaterialization(request admission.MaterializationCompileRequest) (admission.MaterializationCompilation, error) {
	phase := c.materialized
	if request.ContractID == "instantiated-scenario-v1" {
		phase = c.original
	}
	if digest.SHA256(request.Source) != phase.SourceSHA256 {
		return admission.MaterializationCompilation{}, invalidCommand()
	}
	if string(phase.NodeCollection) == "null" {
		phase.NodeCollection = nil
	}
	return admission.MaterializationCompilation{SourceSHA256: phase.SourceSHA256, Document: phase.Document,
		FullDocument: phase.FullDocument, Resources: materializationFixtureBytes(phase.Resources), CollectionIdentities: phase.CollectionIdentities,
		RealizationRequirements: materializationFixtureBytes(phase.RealizationRequirements), NodeCollection: phase.NodeCollection,
		NodeConcerns: materializationFixtureRows(phase.NodeConcerns), PreparedNodeRequirements: materializationFixtureRows(phase.PreparedNodeRequirements),
		OrdinarySelections: phase.OrdinarySelections, NodePresence: phase.NodePresence}, nil
}

func materializationFixtureBytes(raw []json.RawMessage) [][]byte {
	rows := make([][]byte, 0, len(raw))
	for _, item := range raw {
		rows = append(rows, item)
	}
	return rows
}

func materializationFixtureRows(raw map[string][]json.RawMessage) map[string][][]byte {
	rows := make(map[string][][]byte, len(raw))
	for key, items := range raw {
		rows[key] = materializationFixtureBytes(items)
	}
	return rows
}

func (c materializationCompilerFixture) NormalizeMaterializationNode(request admission.MaterializationNodeProjection) (json.RawMessage, error) {
	for _, phase := range []materializationPhaseFixture{c.original, c.materialized} {
		normalized, err := phase.normalizedNode(request)
		if err == nil && normalized != nil {
			return normalized, nil
		}
	}
	return nil, invalidCommand()
}

func (phase materializationPhaseFixture) normalizedNode(request admission.MaterializationNodeProjection) (json.RawMessage, error) {
	var full struct {
		Nodes map[string]json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal(phase.FullDocument, &full); err != nil {
		return nil, err
	}
	for _, resource := range phase.Resources {
		var row struct {
			Payload struct {
				Name string `json:"name"`
				Spec struct {
					Node json.RawMessage `json:"node"`
				} `json:"spec"`
			} `json:"payload"`
		}
		if json.Unmarshal(resource, &row) == nil && row.Payload.Name == request.Name && sameCarrier(row.Payload.Spec.Node, request.Node) {
			return full.Nodes[request.Name], nil
		}
	}
	return nil, invalidCommand()
}

type materializationArchiveFixture struct {
	record      binding.MaterializationArchiveRecordV1
	stored      []byte
	tamper      bool
	unavailable bool
	read        bool
}

type materializationProvisionerFixture struct {
	backend.Provisioner

	result runtimecontract.ApplyResult
	id     string
	calls  int
}

func (*materializationProvisionerFixture) Validate(context.Context, binding.ProvisioningPlanV1) ([]diagnostic.Diagnostic, error) {
	return nil, nil
}

func (fixture *materializationProvisionerFixture) Apply(_ context.Context, plan binding.ProvisioningPlanV1, _ binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	operation, _ := plan.OperationId.Value()
	if string(operation) != `"`+fixture.id+`"` {
		return runtimecontract.ApplyResult{}, invalidCommand()
	}
	fixture.calls++
	return fixture.result, nil
}

func (a *materializationArchiveFixture) PublishMaterialization(_ context.Context, source []byte) (binding.MaterializationArchiveRecordV1, error) {
	if a.unavailable {
		return binding.MaterializationArchiveRecordV1{}, invalidCommand()
	}
	a.stored = slices.Clone(source)
	return a.record, nil
}

func (a *materializationArchiveFixture) ReadMaterialization(_ context.Context, record binding.MaterializationArchiveRecordV1) ([]byte, error) {
	a.read = true
	if !sameCarrier(record, a.record) {
		return nil, invalidCommand()
	}
	source := slices.Clone(a.stored)
	if a.tamper && len(source) != 0 {
		source[0] ^= 1
	}
	return source, nil
}

type materializationFixture struct {
	Submission  string                      `json:"Submission"`
	Plan        binding.ProvisioningPlanV1  `json:"Plan"`
	Manifest    binding.BackendManifestV2   `json:"Manifest"`
	Predecessor binding.RuntimeSnapshotV1   `json:"Predecessor"`
	Actual      binding.RuntimeSnapshotV1   `json:"Actual"`
	Original    materializationPhaseFixture `json:"Original"`
	Current     materializationPhaseFixture `json:"Current"`
}

type materializationInventoryFixture struct {
	materializationFixture

	Envelope json.RawMessage                  `json:"Envelope"`
	Retained []materializationRetainedFixture `json:"Retained"`
}

type materializationRetainedFixture struct {
	SDL    string                                 `json:"SDL"`
	Phase  materializationPhaseFixture            `json:"Phase"`
	Record binding.MaterializationArchiveRecordV1 `json:"Record"`
}

type augmentationCompilerFixture struct {
	materializationCompilerFixture

	prospective materializationPhaseFixture
}

type augmentationProvisionerFixture struct {
	backend.Provisioner

	report binding.BackendAugmentationScopeV1
}

type augmentationTimeFixture struct {
	backend.TimeRuntime
	augmentationProvisionerFixture
}

func (fixture augmentationProvisionerFixture) PrepareAugmentation(context.Context, validation.Value, binding.RuntimeSnapshotV1) (binding.BackendAugmentationScopeV1, error) {
	return fixture.report, nil
}

func (c augmentationCompilerFixture) CompileMaterialization(request admission.MaterializationCompileRequest) (admission.MaterializationCompilation, error) {
	original := c.materializationCompilerFixture
	original.original.SourceSHA256 = digest.SHA256(request.Source)
	return original.CompileMaterialization(request)
}

func (c augmentationCompilerFixture) CompileAugmentationContent(_ context.Context, source sdl.ProspectiveContent) (admission.MaterializationCompilation, error) {
	return admission.MaterializationCompilation{Document: source.JSON(), FullDocument: c.prospective.FullDocument,
		CollectionIdentities: c.prospective.CollectionIdentities, OrdinarySelections: c.prospective.OrdinarySelections}, nil
}

func TestRuntimeAugmentationPreparationBindsThePlan(t *testing.T) {
	var fixtures []struct {
		Report      binding.BackendAugmentationScopeV1 `json:"report"`
		Plan        binding.ProvisioningPlanV1         `json:"request"`
		Manifest    binding.BackendManifestV2          `json:"manifest"`
		Previous    binding.RuntimeSnapshotV1          `json:"previous"`
		Original    materializationPhaseFixture        `json:"original"`
		Prospective materializationPhaseFixture        `json:"prospective"`
	}
	readMaterializationFixture(t, "../../contract/admission/testdata/processor/augmentation-preparation.json", &fixtures)
	fixture := fixtures[0]
	validator, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	sourceCompiler := materializationCompilerFixture{original: fixture.Original}
	compiler := augmentationCompilerFixture{materializationCompilerFixture: sourceCompiler, prospective: fixture.Prospective}
	owner := runtimeOwner{validator: validator, target: &runtimeTarget{manifest: fixture.Manifest},
		materialization: materializationOwner{compiler: compiler}}
	plan, err := owner.admitMaterializationDocument("provisioning-plan-v1", fixture.Plan)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := owner.admitAugmentationPreparation(t.Context(), plan, fixture.Previous, fixture.Report)
	if err != nil || len(expected.expected.FullDocument) == 0 {
		t.Fatalf("bound prospective content yielded %v", err)
	}
	checkBoundAugmentationPreview(t, &owner, fixture.Plan, fixture.Previous, fixture.Report, expected.preview)
	checkClockAugmentationBoundary(t, &owner, fixture.Plan, fixture.Previous, fixture.Report, compiler)
	cut := admission.MaterializationExecutionSnapshot{Plan: plan, Submission: []byte("fixture materialization")}
	compiler.materialized = fixture.Prospective
	compiler.materialized.SourceSHA256 = digest.SHA256(cut.Submission)
	owner.materialization.compiler = compiler
	if err := owner.validatePreparedMaterialization(cut, &expected.expected); err != nil {
		t.Fatalf("materialization matching the preview: %v", err)
	}
	compiler.materialized.FullDocument = fixture.Original.FullDocument
	owner.materialization.compiler = compiler
	if err := owner.validatePreparedMaterialization(cut, &expected.expected); err == nil {
		t.Fatal("materialization that omitted a declared effect was accepted")
	}
	if updateErr := setField(&fixture.Report.BindingDigest, digest.SHA256([]byte("foreign plan"))); updateErr != nil {
		t.Fatal(updateErr)
	}
	if _, err := owner.admitAugmentationPreparation(t.Context(), plan, fixture.Previous, fixture.Report); err == nil {
		t.Fatal("prospective effects from another operation were accepted")
	}
}

func checkClockAugmentationBoundary(t *testing.T, owner *runtimeOwner, plan binding.ProvisioningPlanV1, previous binding.RuntimeSnapshotV1,
	report binding.BackendAugmentationScopeV1, compiler augmentationCompilerFixture) {
	t.Helper()
	mode := materializationPhase{contract: "provisioning-plan-v1", augmentation: true}
	effect := effectRequest{kind: provisioningDomain, plan: plan, materialization: &mode}
	owner.target.components.Time = augmentationTimeFixture{report: report}
	if err := owner.checkTimeAugmentation(t.Context(), effect, previous); err == nil {
		t.Fatal("the clock preparer acquired authority to change authored content")
	}
	if err := setField(&report.Effects, []any{}); err != nil {
		t.Fatal(err)
	}
	if err := setField(&report.Content, string(compiler.original.FullDocument)); err != nil {
		t.Fatal(err)
	}
	compiler.prospective = compiler.original
	owner.materialization.compiler = compiler
	owner.target.components.Time = augmentationTimeFixture{report: report}
	if err := owner.checkTimeAugmentation(t.Context(), effect, previous); err != nil {
		t.Fatalf("the clock preparer's unchanged content was refused: %v", err)
	}
}

func checkBoundAugmentationPreview(t *testing.T, owner *runtimeOwner, plan binding.ProvisioningPlanV1, previous binding.RuntimeSnapshotV1,
	report binding.BackendAugmentationScopeV1, preview string) {
	t.Helper()
	adapter, err := execution.NewLocal(1, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := adapter.Close(); err != nil {
			t.Error(err)
		}
	})
	owner.adapter, owner.supervision = adapter, DefaultSupervision()
	owner.target.components.Provisioner = augmentationProvisionerFixture{report: report}
	mode := materializationPhase{contract: "provisioning-plan-v1", augmentation: true, preview: preview}
	effect := effectRequest{kind: provisioningDomain, plan: plan, materialization: &mode}
	if err := owner.prepareMaterializationAugmentation(t.Context(), effect, previous); err != nil || mode.expected == nil || !mode.required {
		t.Fatalf("the bound report did not authorize its prepared content: %v", err)
	}
	mode.preview, mode.expected = digest.SHA256([]byte("different preview")), nil
	if err := owner.prepareMaterializationAugmentation(t.Context(), effect, previous); err == nil || mode.expected != nil {
		t.Fatal("a changed augmentation preview reached dispatch admission")
	}
}

func TestRuntimeMaterializationReportingUsesTheContractDefault(t *testing.T) {
	var fixtures []materializationFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/materialization-execution.json", &fixtures)
	fixture := fixtures[0]
	source, _ := fixture.Plan.MaterializationSource.Value()
	document, err := transportObject(source)
	if err != nil {
		t.Fatal(err)
	}
	owner := runtimeOwner{scope: "run:run-1", target: &runtimeTarget{manifest: fixture.Manifest},
		materialization: materializationOwner{compiler: materializationCompilerFixture{}, archive: &materializationArchiveFixture{}}}
	for _, tc := range []struct {
		scope string
		want  bool
	}{{"", true}, {"all-phases", true}, {"provisioning", false}} {
		if tc.scope == "" {
			delete(document, "reporting_scope")
		} else {
			document["reporting_scope"] = tc.scope
		}
		var plan binding.EvaluationPlanV1
		if err := setField(&plan.MaterializationSource, document); err != nil {
			t.Fatal(err)
		}
		phase, err := owner.planMaterialization(Evaluation, plan)
		if err != nil || phase == nil || phase.required != tc.want {
			t.Fatalf("reporting scope %q: required=%t, error=%v", tc.scope, phase != nil && phase.required, err)
		}
	}
}

func TestRuntimeRunAugmentationPreviewRetainsExactProgramAuthority(t *testing.T) {
	preview := digest.SHA256([]byte("planned phase and effects"))
	owner := runtimeOwner{scope: "run:fixture"}
	program, err := runtimeDecisionFrom(map[string]any{
		keySchemaVersion: runProgramVersion, "run_scope": owner.scope, "execution_id": "example",
		"plan_digest": preview, "actor_id": "operator", keyAuthorizationScope: []string{"role:operator"},
	})
	if err != nil {
		t.Fatal(err)
	}
	retained, err := runDecisionWithPreviews(program, map[PlanPhase]string{Provisioning: preview})
	if err != nil {
		t.Fatal(err)
	}
	previews, err := readRunAugmentationPreviews(program, retained)
	if err != nil || len(previews) != 1 || previews[Provisioning] != preview || retained.ID() != program.ID() {
		t.Fatalf("reopened preview could not be bound to the original decision: %v", err)
	}
	wrong, err := transportObject(json.RawMessage(retained.JSON()))
	if err != nil {
		t.Fatal(err)
	}
	wrong["actor_id"] = "different operator"
	foreign, err := runtimeDecisionFrom(wrong)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = readRunAugmentationPreviews(program, foreign); err == nil {
		t.Fatal("the reopened decision accepted a preview for another actor")
	}
}

type workflowAugmentationObserver struct {
	ObservationProvider

	calls     int
	operation string
}

func (observer *workflowAugmentationObserver) PrepareAugmentation(_ context.Context, plan validation.Value,
	_ binding.RuntimeSnapshotV1) (binding.BackendAugmentationScopeV1, error) {
	observer.calls++
	document, _ := transportObject(json.RawMessage(plan.JSON()))
	observer.operation, _ = document[keyOperationID].(string)
	return binding.BackendAugmentationScopeV1{}, invalidCommand()
}

func TestRuntimeWorkflowRequiresPreparationForItsObservationDemands(t *testing.T) {
	owner, store := emptyOwner(t)
	claim, err := owner.bindClaim(startupIdentity("operator"), orchestrationDomain, "workflow-preview",
		requestCommitment{valueFree: digest.SHA256([]byte("workflow preview fixture"))})
	if err != nil {
		t.Fatal(err)
	}
	root, err := owner.newClaim(claim, stateRunning)
	if err != nil {
		t.Fatal(err)
	}
	observer := &workflowAugmentationObserver{}
	owner.target.observation = observer
	driver := workflowDriver{owner: owner, root: root, state: store.snapshot}
	var plan binding.OrchestrationPlanV1
	readMaterializationFixture(t, "../../../../contracts/fixtures/plans/orchestration-plan-v1/valid/minimal.json", &plan)
	mode := &materializationPhase{contract: "orchestration-plan-v1", augmentation: true}
	effect := effectRequest{plan: plan, materialization: mode}
	if err := driver.checkWorkflowObserver(t.Context(), effect); err != nil || observer.calls != 0 {
		t.Fatalf("workflow without a demand reached the observer: %v", err)
	}
	if err := setField(&plan.ObservationDemands, []any{observationDemand(t)}); err != nil {
		t.Fatal(err)
	}
	effect.plan = plan
	id, _ := root.Receipt().OperationId.Value()
	if err := driver.checkWorkflowObserver(t.Context(), effect); err == nil || observer.calls != 1 || observer.operation != id {
		t.Fatalf("observer refusal did not stop the bound workflow: %v", err)
	}
}

type runtimeInventoryFixture struct {
	materializationCompilerFixture

	envelope validation.Value
	retained []materializationRetainedFixture
}

func (c runtimeInventoryFixture) MaterializationEnvelope() validation.Value { return c.envelope }

func (runtimeInventoryFixture) MaterializationExecutionSnapshot() admission.MaterializationExecutionSnapshot {
	return admission.MaterializationExecutionSnapshot{}
}

func (c runtimeInventoryFixture) CompileMaterialization(request admission.MaterializationCompileRequest) (admission.MaterializationCompilation, error) {
	checksum := digest.SHA256(request.Source)
	for _, prior := range c.retained {
		if checksum == prior.Phase.SourceSHA256 {
			compiler := materializationCompilerFixture{c.original, prior.Phase}
			return compiler.CompileMaterialization(request)
		}
	}
	return c.materializationCompilerFixture.CompileMaterialization(request)
}

func (c runtimeInventoryFixture) RetainedMaterializationSDL(raw json.RawMessage) ([]byte, error) {
	var record binding.MaterializationArchiveRecordV1
	if err := json.Unmarshal(raw, &record); err != nil {
		return nil, err
	}
	for _, prior := range c.retained {
		if sameCarrier(record, prior.Record) {
			return []byte(prior.SDL), nil
		}
	}
	return nil, invalidCommand()
}

func TestRuntimeInventoryRefreshRequiresRunAndTargetBinding(t *testing.T) {
	var fixtures []materializationInventoryFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/materialization-inventory.json", &fixtures)
	refresh := fixtures[1]
	compiler := materializationCompilerFixture{refresh.Original, refresh.Current}
	for _, row := range []struct {
		name        string
		run, target string
		inventory   bool
		want        bool
	}{
		{"matching run and target", "run:run-1", "descendants", true, true},
		{"foreign run", "run:other", "descendants", true, false},
		{"foreign target", "run:run-1", "other", true, false},
		{"missing inventory authority", "run:run-1", "descendants", false, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner := runtimeOwner{scope: row.run, target: &runtimeTarget{name: row.target, manifest: refresh.Manifest},
				materialization: materializationOwner{compiler: compiler, archive: &materializationArchiveFixture{}}}
			if row.inventory {
				owner.materialization.inventory = runtimeInventoryFixture{materializationCompilerFixture: compiler}
			}
			phase, err := owner.planMaterialization(Provisioning, refresh.Plan)
			if (err == nil) != row.want {
				t.Fatalf("inventory refresh admitted=%t, want %t: %v", err == nil, row.want, err)
			}
			if row.want {
				checkInventoryAttemptBinding(t, phase, refresh.Plan)
			}
		})
	}
}

func checkInventoryAttemptBinding(t *testing.T, phase *materializationPhase, plan binding.ProvisioningPlanV1) {
	t.Helper()
	if phase == nil || !phase.inventory || !phase.refresh || !phase.required {
		t.Fatal("inventory refresh dropped its publication requirements")
	}
	const operation, attempt = "operation:refresh", "attempt:refresh"
	carrier, err := phase.planForOperation(plan, operation, attempt)
	if err != nil {
		t.Fatal(err)
	}
	bound, ok := carrier.(binding.ProvisioningPlanV1)
	if !ok {
		t.Fatal("inventory binding changed the plan kind")
	}
	id, _ := bound.OperationId.Value()
	attemptID, _ := bound.InventoryAttemptId.Value()
	flag, _ := bound.InventoryRefresh.Value()
	if !flag || !sameCarrier(id, operation) || !sameCarrier(attemptID, attempt) {
		t.Fatal("inventory refresh did not carry its new operation and attempt identifiers")
	}
}

type refreshCollectorFixture struct {
	backend.Provisioner

	calls      int
	bound      bool
	attempt    string
	submission string
}

type inventoryRefreshOperator struct{ startupIdentity }

const inventoryFixtureTargetName = "descendants"

func (inventoryRefreshOperator) TargetRef() string { return "target:" + inventoryFixtureTargetName }

func (collector *refreshCollectorFixture) RefreshInventory(_ context.Context, plan binding.ProvisioningPlanV1,
	previous binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	collector.calls++
	rawID, _ := plan.OperationId.Value()
	rawAttempt, _ := plan.InventoryAttemptId.Value()
	var id, attempt string
	refresh, _ := plan.InventoryRefresh.Value()
	if !refresh || json.Unmarshal(rawID, &id) != nil || json.Unmarshal(rawAttempt, &attempt) != nil || id == "" {
		return runtimecontract.ApplyResult{}, invalidCommand()
	}
	expected := collector.attempt
	if expected == "" {
		expected = "attempt:" + id
	}
	if attempt != expected {
		return runtimecontract.ApplyResult{}, invalidCommand()
	}
	collector.bound = true
	report, err := runtimecontract.NewMaterializationSubmission([]byte(collector.submission))
	return runtimecontract.ApplyResult{Success: true, Snapshot: previous, MaterializationAttestation: &report}, err
}

func TestRuntimeInventoryRefreshRequiresAcceptedSourceBeforeDispatch(t *testing.T) {
	for _, row := range []struct {
		name string
		edit func(*binding.MaterializationArchiveRecordV1) error
	}{
		{"missing inventory", func(record *binding.MaterializationArchiveRecordV1) error {
			return record.Inventory.UnmarshalJSON([]byte(`null`))
		}},
		{"foreign run", func(record *binding.MaterializationArchiveRecordV1) error {
			if err := setField(&record.RunId, "another-run"); err != nil {
				return err
			}
			raw, _ := record.Inventory.Value()
			return record.Inventory.UnmarshalJSON(bytes.ReplaceAll(raw, []byte(`"run-1"`), []byte(`"another-run"`)))
		}},
		{"foreign target", func(record *binding.MaterializationArchiveRecordV1) error {
			return editRetainedInventory(record, "target_scope", "target:other")
		}},
		{"foreign source", func(record *binding.MaterializationArchiveRecordV1) error {
			return editRetainedInventory(record, "source_digest", digest.SHA256([]byte("other-source")))
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			owner, store, collector, plan := inventoryRefreshRuntime(t)
			editRefreshPredecessor(t, &store.snapshot.Snapshot, row.edit)
			if _, err := owner.loadSnapshot(t.Context()); err != nil {
				t.Fatalf("the unrelated inventory did not form an admissible snapshot: %v", err)
			}
			effect := inventoryRefreshEffect(t, owner, plan)
			if _, err := owner.providerPredecessor(t.Context(), &effect); err == nil {
				t.Fatal("provider admission accepted the unrelated inventory")
			}
			if _, _, err := owner.submitEffect(t.Context(), inventoryRefreshOperator{"operator"}, effect); err == nil ||
				collector.calls != 0 || len(store.records) != 0 || len(store.events) != 0 {
				t.Fatalf("inventory without a matching source reached a claim or collection: %v", err)
			}
		})
	}
}

func editRefreshPredecessor(t *testing.T, snapshot *binding.RuntimeSnapshotV1, edit func(*binding.MaterializationArchiveRecordV1) error) {
	t.Helper()
	archives, _ := snapshot.MaterializationAttestations.Value()
	var record binding.MaterializationArchiveRecordV1
	if err := encodeTo(archives[0], &record); err != nil {
		t.Fatal(err)
	}
	if err := edit(&record); err != nil {
		t.Fatal(err)
	}
	if err := setField(&snapshot.MaterializationAttestations, []binding.MaterializationArchiveRecordV1{record}); err != nil {
		t.Fatal(err)
	}
}

func editRetainedInventory(record *binding.MaterializationArchiveRecordV1, field, value string) error {
	raw, _ := record.Inventory.Value()
	document, err := transportObject(raw)
	if err != nil {
		return err
	}
	document[field] = value
	return setField(&record.Inventory, document)
}

func TestRuntimeInventoryRefreshKeepsUnverifiedReportIndeterminate(t *testing.T) {
	owner, store, collector, plan := inventoryRefreshRuntime(t)
	baseline := store.snapshot
	effect := inventoryRefreshEffect(t, owner, plan)
	actor := inventoryRefreshOperator{"operator"}
	first, result, err := owner.submitEffect(t.Context(), actor, effect)
	if err != nil || result != nil || collector.calls != 1 || !collector.bound {
		t.Fatalf("refresh made %d collections and returned %v", collector.calls, err)
	}
	id, _ := first.OperationId.Value()
	status, err := owner.Operation(t.Context(), actor, id)
	state, _ := status.State.Value()
	if err != nil || state != stateIndeterminate || !sameWire(store.snapshot, baseline) || len(store.events) != 1 {
		t.Fatalf("invalid refresh settled as %q at revision %d: %v", state, store.snapshot.Revision, err)
	}
	replayed, _, err := owner.submitEffect(t.Context(), actor, effect)
	if err != nil || !sameWire(first, replayed) || collector.calls != 1 || len(store.events) != 1 {
		t.Fatalf("retry changed the indeterminate result or collected again: %v", err)
	}
}

func TestRuntimeInventoryRefreshProjectsOnlyTheVerifiedReport(t *testing.T) {
	owner, store, collector, plan := inventoryRefreshRuntime(t)
	var fixtures []materializationInventoryFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/materialization-inventory.json", &fixtures)
	refresh := fixtures[1]
	envelope, err := owner.validator.Validate("realization-envelope-v1", refresh.Envelope, snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	compiler := runtimeInventoryFixture{materializationCompilerFixture: materializationCompilerFixture{refresh.Original, refresh.Current},
		envelope: envelope, retained: refresh.Retained}
	next := fixtures[2].Retained[1].Record
	rebindFixtureArchiveBytes(t, &next, refresh.Submission)
	archive := &materializationArchiveFixture{record: next}
	owner.materialization = materializationOwner{compiler: compiler, inventory: compiler, archive: archive}
	collector.submission = refresh.Submission
	rawAttempt, _ := plan.InventoryAttemptId.Value()
	if decodeErr := json.Unmarshal(rawAttempt, &collector.attempt); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	effect := inventoryRefreshEffect(t, owner, plan)
	baseline, err := owner.providerPredecessor(t.Context(), &effect)
	if err != nil {
		t.Fatal(err)
	}
	outcome := owner.executeEffect(t.Context(), baseline.Snapshot, effect)
	assertVerifiedInventoryRefresh(t, outcome, archive, collector, store)
}

func assertVerifiedInventoryRefresh(t *testing.T, outcome settlement, archive *materializationArchiveFixture,
	collector *refreshCollectorFixture, store *startupStore) {
	t.Helper()
	if outcome.state != stateSucceeded || outcome.applied == nil || collector.calls != 1 || !archive.read {
		t.Fatalf("inventory refresh settled as %q after %d calls, protected read=%t: %+v", outcome.state, collector.calls, archive.read, outcome.diagnostics)
	}
	const added = "provision.node.later"
	newEntries, _ := outcome.applied.Snapshot.Entries.Value()
	oldEntries, _ := store.snapshot.Snapshot.Entries.Value()
	retained, _ := outcome.applied.Snapshot.MaterializationAttestations.Value()
	if oldEntries[added] != nil || newEntries[added] == nil || len(retained) != 2 || !slices.Contains(outcome.applied.ChangedAddresses, added) {
		t.Fatal("the runtime did not project and archive the newly reported descendant")
	}
}

func inventoryRefreshRuntime(t *testing.T) (*runtimeOwner, *startupStore, *refreshCollectorFixture, binding.ProvisioningPlanV1) {
	t.Helper()
	var fixtures []materializationInventoryFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/materialization-inventory.json", &fixtures)
	refresh := fixtures[1]
	const run = "run:run-1"
	store := pendingStore(t, stateRunning)
	clear(store.records)
	store.run, store.target = run, "target:"+inventoryFixtureTargetName
	store.snapshot.Snapshot = refresh.Predecessor
	if err := setField(&store.snapshot.Snapshot.SchemaVersion, "runtime-snapshot/v1"); err != nil {
		t.Fatal(err)
	}
	collector := &refreshCollectorFixture{submission: "name: incomplete-inventory"}
	target := &runtimeTarget{name: inventoryFixtureTargetName, manifest: refresh.Manifest, components: Components{Provisioner: collector}}
	compiler := runtimeInventoryFixture{materializationCompilerFixture: materializationCompilerFixture{refresh.Original, refresh.Current}}
	owner, err := newRuntimeOwner(t.Context(), target, Options{
		Profile: profile.P1, Store: store, Lease: &ownerLease{}, Authority: startupAuthority{}, Clock: testStartupClock,
		RunScope: run, MaterializationInventory: compiler,
	})
	if err != nil {
		t.Fatal(err)
	}
	owner.materialization.archive = &materializationArchiveFixture{}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	return owner, store, collector, refresh.Plan
}

func inventoryRefreshEffect(t *testing.T, owner *runtimeOwner, plan binding.ProvisioningPlanV1) effectRequest {
	t.Helper()
	phase, err := owner.planMaterialization(Provisioning, plan)
	if err != nil {
		t.Fatal(err)
	}
	commitment, err := owner.requestCommitment(provisioningDomain, plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	effect := effectRequest{kind: provisioningDomain, key: "inventory-refresh", plan: plan, materialization: phase, commitment: commitment}
	if err := owner.bindProvisioningEffect(planCommand{refresh: true}, plan, &effect); err != nil {
		t.Fatal(err)
	}
	return effect
}

func TestRuntimeMaterializationPublishesVerifiedDescendantInventory(t *testing.T) {
	var fixtures []materializationInventoryFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/materialization-inventory.json", &fixtures)
	initial := fixtures[0]
	if err := setField(&initial.Predecessor.SchemaVersion, "runtime-snapshot/v1"); err != nil {
		t.Fatal(err)
	}
	validator, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := validator.Validate("realization-envelope-v1", initial.Envelope, snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	compiler := materializationCompilerFixture{initial.Original, initial.Current}
	record := fixtures[1].Retained[0].Record
	rebindFixtureArchiveBytes(t, &record, initial.Submission)
	archive := &materializationArchiveFixture{record: record}
	owner := runtimeOwner{validator: validator, target: &runtimeTarget{manifest: initial.Manifest},
		materialization: materializationOwner{compiler: compiler, archive: archive,
			inventory: runtimeInventoryFixture{materializationCompilerFixture: compiler, envelope: envelope}}}
	submission, err := runtimecontract.NewMaterializationSubmission([]byte(initial.Submission))
	if err != nil {
		t.Fatal(err)
	}
	effect := effectRequest{plan: initial.Plan, materialization: &materializationPhase{contract: "provisioning-plan-v1", required: true, inventory: true}}
	next, err := owner.publishMaterialization(t.Context(), effect, initial.Predecessor, initial.Actual, submission)
	if err != nil {
		t.Fatalf("inventory publication failed after write=%t and read=%t: %v", archive.stored != nil, archive.read, err)
	}
	refs, _ := next.MaterializationAttestations.Value()
	entries, _ := next.Entries.Value()
	if len(refs) != 1 || !refs[0].Inventory.Present() || entries["provision.node.worker"] == nil || entries["provision.node.leaf"] == nil || !archive.read {
		t.Fatal("snapshot did not retain both descendants and their verified archive reference")
	}
}

func rebindFixtureArchiveBytes(t *testing.T, record *binding.MaterializationArchiveRecordV1, source string) {
	t.Helper()
	artifact, _ := record.Artifact.Value()
	checksum, _ := artifact.Checksum.Value()
	contentDigest := digest.SHA256([]byte(source))
	for _, err := range []error{
		setField(&artifact.Uri, "urn:"+contentDigest),
		setField(&artifact.SizeBytes, len(source)),
		setField(&checksum.Value, strings.TrimPrefix(contentDigest, "sha256:")),
		setField(&artifact.Checksum, checksum),
		setField(&record.Artifact, artifact),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestRuntimeMaterializationArchiveRequiresExactProtectedReadback(t *testing.T) {
	var fixtures []materializationFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/materialization-execution.json", &fixtures)
	fixture := fixtures[0]
	if err := setField(&fixture.Predecessor.SchemaVersion, "runtime-snapshot/v1"); err != nil {
		t.Fatal(err)
	}
	record := materializationReportRecord(t, fixture)
	validator, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	submission, err := runtimecontract.NewMaterializationSubmission([]byte(fixture.Submission))
	if err != nil {
		t.Fatal(err)
	}
	for _, tamper := range []bool{false, true} {
		t.Run(fmt.Sprintf("changed=%t", tamper), func(t *testing.T) {
			archive := &materializationArchiveFixture{record: record, tamper: tamper}
			owner := runtimeOwner{validator: validator, target: &runtimeTarget{manifest: fixture.Manifest},
				materialization: materializationOwner{compiler: materializationCompilerFixture{fixture.Original, fixture.Current}, archive: archive}}
			effect := effectRequest{plan: fixture.Plan, materialization: &materializationPhase{contract: "provisioning-plan-v1", required: true}}
			next, err := owner.publishMaterialization(t.Context(), effect, fixture.Predecessor, fixture.Actual, submission)
			refs, _ := next.MaterializationAttestations.Value()
			if (err != nil) != tamper || (len(refs) == 1) == tamper || !bytes.Equal(archive.stored, submission.SDL) || !archive.read {
				t.Fatalf("archive verification changed=%t returned %d references after readback %t: %v", tamper, len(refs), archive.read, err)
			}
			if !tamper {
				checkRetainedAugmentationPredecessor(t, &owner, fixture, next)
			}
		})
	}
}

func checkRetainedAugmentationPredecessor(t *testing.T, owner *runtimeOwner, fixture materializationFixture, snapshot binding.RuntimeSnapshotV1) {
	t.Helper()
	raw, _ := fixture.Plan.MaterializationSource.Value()
	source, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	preceding, err := owner.precedingAugmentationContent(t.Context(), source, snapshot, admission.MaterializationCompilation{})
	if err != nil || preceding.SourceSHA256 != digest.SHA256([]byte(fixture.Submission)) ||
		!sameCarrier(json.RawMessage(preceding.FullDocument), fixture.Current.FullDocument) {
		t.Fatalf("later phase did not recover its preceding materialization: %v", err)
	}
	source["instantiated_digest"] = digest.SHA256([]byte("alternate planned instance"))
	if _, changedErr := owner.precedingAugmentationContent(t.Context(), source, snapshot, admission.MaterializationCompilation{}); changedErr == nil {
		t.Fatal("later phase reused a report from a different instantiation")
	}
}

func TestRuntimeMaterializationDispatchRetainsOnlyAttestedPublication(t *testing.T) {
	var fixtures []materializationFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/materialization-execution.json", &fixtures)
	fixture := fixtures[0]
	if err := setField(&fixture.Predecessor.SchemaVersion, "runtime-snapshot/v1"); err != nil {
		t.Fatal(err)
	}
	operation, _ := fixture.Plan.OperationId.Value()
	var id string
	if err := json.Unmarshal(operation, &id); err != nil {
		t.Fatal(err)
	}
	runJSON, _ := fixture.Plan.RunId.Value()
	var run string
	if err := json.Unmarshal(runJSON, &run); err != nil || run == "" {
		t.Fatalf("fixture run is missing: %v", err)
	}
	submission, err := runtimecontract.NewMaterializationSubmission([]byte(fixture.Submission))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		name                           string
		missing, unavailable, tampered bool
		published, read                bool
	}{
		{"accepted report", false, false, false, true, true},
		{"missing report", true, false, false, false, false},
		{"archive unavailable", false, true, false, false, false},
		{"archive readback changed", false, false, true, false, true},
	} {
		t.Run(row.name, func(t *testing.T) {
			archive := &materializationArchiveFixture{record: materializationReportRecord(t, fixture), unavailable: row.unavailable, tamper: row.tampered}
			owner, _ := emptyOwnerForRun(t, "run:"+run)
			owner.target.manifest = fixture.Manifest
			owner.materialization = materializationOwner{compiler: materializationCompilerFixture{fixture.Original, fixture.Current}, archive: archive}
			proposal := runtimecontract.ApplyResult{Success: true, Snapshot: fixture.Actual,
				ChangedAddresses: materializationChangedAddresses(fixture.Predecessor, fixture.Actual, nil)}
			if !row.missing {
				proposal.MaterializationAttestation = &submission
			}
			component := &materializationProvisionerFixture{id: id, result: proposal}
			owner.target.components.Provisioner = component
			verifyMaterializationDispatch(t, owner, fixture, archive, component, row.published, row.read)
		})
	}
}

func verifyMaterializationDispatch(t *testing.T, owner *runtimeOwner, fixture materializationFixture, archive *materializationArchiveFixture,
	component *materializationProvisionerFixture, published, read bool) {
	t.Helper()
	actor := startupIdentity("operator")
	commitment, err := owner.requestCommitment(provisioningDomain, fixture.Plan, &fixture.Predecessor)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := owner.bindClaim(actor, provisioningDomain, "reported-operation", commitment)
	if err != nil {
		t.Fatal(err)
	}
	record, err := makeClaim(claim, component.id, referenceTimestamp(testStartupClock()), stateRunning)
	if err != nil {
		t.Fatal(err)
	}
	effect := effectRequest{kind: provisioningDomain, plan: fixture.Plan, materialization: &materializationPhase{contract: "provisioning-plan-v1", required: true}}
	outcome := owner.executeClaimedEffect(t.Context(), fixture.Predecessor, record, effect)
	if outcome.applied == nil || component.calls != 1 {
		t.Fatalf("operation stopped in %q before publishing the admitted result: %+v", outcome.state, outcome.diagnostics)
	}
	refs, _ := outcome.applied.Snapshot.MaterializationAttestations.Value()
	if (outcome.state == stateSucceeded) != published || (len(refs) == 1) != published || archive.read != read {
		t.Fatalf("materialization settled as %q, refs=%d, protected read=%t", outcome.state, len(refs), archive.read)
	}
	if !published && (outcome.state != stateFailed || outcome.applied.Success || !sameWire(outcome.applied.Snapshot, fixture.Actual)) {
		t.Fatal("materialization failure did not preserve the resources that require cleanup")
	}
}

func materializationReportRecord(t *testing.T, fixture materializationFixture) binding.MaterializationArchiveRecordV1 {
	t.Helper()
	var record map[string]any
	readMaterializationFixture(t, "../../../../contracts/fixtures/experiment-core/materialization-archive-record-v1/valid/reference.json", &record)
	projection, err := transportObject(fixture.Current.Document)
	if err != nil {
		t.Fatal(err)
	}
	ref, ok := record["reference"].(map[string]any)
	if !ok {
		t.Fatal("fixture record reference is malformed")
	}
	ref["ref_digest"], err = commitmentOf(map[string]any{"profile": "raes-sdl-materialized/v1", "scenario": projection})
	if err != nil {
		t.Fatal(err)
	}
	artifact, ok := record["artifact"].(map[string]any)
	if !ok {
		t.Fatal("fixture record artifact is malformed")
	}
	artifact["size_bytes"], artifact["source"] = len(fixture.Submission), "designation-test"
	content := digest.SHA256([]byte(fixture.Submission))
	artifact["uri"] = "urn:" + content
	artifact["checksum"] = map[string]string{"algorithm": "sha256", "value": strings.TrimPrefix(content, "sha256:")}
	var admitted binding.MaterializationArchiveRecordV1
	if err := encodeTo(record, &admitted); err != nil {
		t.Fatal(err)
	}
	return admitted
}

func readMaterializationFixture(t *testing.T, path string, destination any) {
	t.Helper()
	raw, err := os.ReadFile(path) //nolint:gosec // Both callers use fixed repository reference paths.
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, destination); err != nil {
		t.Fatal(err)
	}
}
