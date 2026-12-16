package control

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	materializationAttestationContract = "backend-materialization-attestation-v1"
	materializationArchiveContract     = "materialization-archive-record-v1"
	materializationInventoryContract   = "backend-runtime-descendants-v1"
	materializationSourceField         = "materialization_source"
	materializationArchivesField       = "materialization_attestations"
)

type materializationOwner struct {
	compiler  admission.MaterializationCompiler
	archive   MaterializationArchivePublisher
	inventory admission.MaterializationInventoryContext
}

type materializationPhase struct {
	contract     string
	required     bool
	inventory    bool
	refresh      bool
	augmentation bool
	expected     *admission.MaterializationCompilation
	preview      string
}

func configuredMaterialization(options Options) materializationOwner {
	archive, _ := options.MaterializationArchive.(MaterializationArchivePublisher)
	var compiler admission.MaterializationCompiler = options.Materialization
	if !componentPresent(compiler) {
		compiler = options.MaterializationInventory
	}
	if !componentPresent(compiler) {
		compiler = options.MaterializationArchive
	}
	return materializationOwner{compiler: compiler, archive: archive, inventory: options.MaterializationInventory}
}

func (p *runtimeOwner) planMaterialization(phase PlanPhase, carrier any) (*materializationPhase, error) {
	document, err := transportObject(carrier)
	if err != nil {
		return nil, err
	}
	versions, _ := p.target.manifest.SupportedContractVersions.Value()
	source, _ := document[materializationSourceField].(map[string]any)
	reporting := slices.Contains(versions, materializationAttestationContract)
	augmentation := slices.Contains(versions, augmentationContract)
	augmentationRequired := document["augmentation_scope_required"] == true || source["augmentation_scope_required"] == true
	refresh, _ := document["inventory_refresh"].(bool)
	if !reporting && source == nil && !augmentationRequired && !refresh {
		return nil, nil //nolint:nilnil // An ordinary phase has no negotiated report.
	}
	if !reporting || source == nil || !componentPresent(p.materialization.archive) ||
		!componentPresent(p.materialization.compiler) || !declared(p.target.manifest.RealizationEnvelope) {
		return nil, invalidCommand()
	}
	if source[keyRunID] != strings.TrimPrefix(p.scope, "run:") ||
		!p.supportsMaterializationAugmentation(phase, augmentation, augmentationRequired, refresh) {
		return nil, invalidCommand()
	}
	inventory := phase == Provisioning && slices.Contains(versions, materializationInventoryContract)
	if !p.supportsMaterializationInventory(inventory, refresh, source["target_scope"]) {
		return nil, invalidCommand()
	}
	return &materializationPhase{contract: string(phase) + "-plan-v1", required: phase == Provisioning || source["reporting_scope"] != provisioningDomain,
		inventory: inventory, refresh: refresh, augmentation: augmentation}, nil
}

func (p *runtimeOwner) supportsMaterializationAugmentation(phase PlanPhase, negotiated, required, refresh bool) bool {
	if !negotiated {
		return !required
	}
	if refresh {
		return true
	}
	compiler, _ := p.materialization.compiler.(AugmentationContentCompiler)
	return componentPresent(compiler) && componentPresent(p.augmentationPreparer(phase))
}

func (p *runtimeOwner) supportsMaterializationInventory(inventory, refresh bool, target any) bool {
	if !inventory {
		return !refresh
	}
	return componentPresent(p.materialization.inventory) && target == p.targetRef()
}

type inventoryRefreshSource struct {
	Run    string `json:"run_id"`
	Target string `json:"target_scope"`
	Digest string `json:"instantiated_digest"`
}

func (source inventoryRefreshSource) admitPredecessor(_ context.Context, snapshot binding.RuntimeSnapshotV1) error {
	archives, _ := snapshot.MaterializationAttestations.Value()
	for _, archive := range archives {
		run, _ := archive.RunId.Value()
		if run != source.Run {
			continue
		}
		raw, _ := archive.Inventory.Value()
		var report binding.BackendRuntimeDescendantsV1
		if json.Unmarshal(raw, &report) != nil {
			continue
		}
		target, _ := report.TargetScope.Value()
		reportRun, _ := report.RunId.Value()
		digest, _ := report.SourceDigest.Value()
		if target == source.Target && reportRun == source.Run && digest == source.Digest {
			return nil
		}
	}
	return invalidCommand()
}

func (p *runtimeOwner) bindEffectOperation(effect *effectRequest, record provider.OperationRecord) error {
	id, _ := record.Receipt().OperationId.Value()
	phase := materializationPhase{}
	if effect.materialization != nil {
		phase = *effect.materialization
	}
	carrier, err := phase.planForOperation(effect.plan, id, "attempt:"+id)
	if err != nil {
		return err
	}
	effect.plan = carrier
	switch plan := effect.plan.(type) {
	case binding.ProvisioningPlanV1:
		if effect.preparation != nil {
			return nil
		}
		return p.bindProvisioningEffect(planCommand{refresh: phase.refresh}, plan, effect)
	case binding.OrchestrationPlanV1:
		effect.apply = func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return p.target.components.Orchestrator.Start(ctx, plan, snapshot)
		}
	case binding.EvaluationPlanV1:
		effect.apply = func(ctx context.Context, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
			return p.target.components.Evaluator.Start(ctx, plan, snapshot)
		}
	default:
		return invalidCommand()
	}
	return nil
}

func (phase materializationPhase) planForOperation(carrier any, id, attempt string) (any, error) {
	switch plan := carrier.(type) {
	case binding.ProvisioningPlanV1:
		if phase.inventory {
			if err := setField(&plan.InventoryAttemptId, attempt); err != nil {
				return nil, err
			}
		}
		err := setField(&plan.OperationId, id)
		return plan, err
	case binding.OrchestrationPlanV1:
		err := setField(&plan.OperationId, id)
		return plan, err
	case binding.EvaluationPlanV1:
		err := setField(&plan.OperationId, id)
		return plan, err
	default:
		return nil, invalidCommand()
	}
}

type materializationExecutionProof struct {
	admission.MaterializationCompiler

	cut admission.MaterializationExecutionSnapshot
}

func (proof materializationExecutionProof) MaterializationExecutionSnapshot() admission.MaterializationExecutionSnapshot {
	return proof.cut
}

type materializationArchiveProof struct {
	admission.MaterializationCompiler

	source []byte
}

func (proof materializationArchiveProof) ArchivedMaterializationSDL() []byte {
	return slices.Clone(proof.source)
}

type materializationInventoryProof struct {
	admission.MaterializationInventoryContext

	cut admission.MaterializationExecutionSnapshot
}

func (proof materializationInventoryProof) MaterializationExecutionSnapshot() admission.MaterializationExecutionSnapshot {
	return proof.cut
}

func (effect effectRequest) isInventoryRefresh() bool {
	return effect.materialization != nil && effect.materialization.refresh
}

func (effect effectRequest) resultMatches(previous binding.RuntimeSnapshotV1, result runtimecontract.ApplyResult) bool {
	if effect.isInventoryRefresh() {
		return len(result.ChangedAddresses) == 0 && len(result.Details) == 0 && sameWire(previous, result.Snapshot)
	}
	return planResultMatches(effect.plan, previous, result)
}

func (p *runtimeOwner) finishMaterialization(ctx context.Context, effect effectRequest, previous binding.RuntimeSnapshotV1,
	proposal *runtimecontract.ApplyResult) error {
	submission := proposal.MaterializationAttestation
	proposal.MaterializationAttestation = nil
	if !proposal.Success {
		return nil
	}
	if effect.materialization == nil {
		if submission != nil {
			return invalidCommand()
		}
		return nil
	}
	if submission == nil {
		if effect.materialization.required {
			return invalidCommand()
		}
		return nil
	}
	snapshot, err := boundedCall(ctx, p, execution.Effect, p.supervision.Execution, func(ctx context.Context) (binding.RuntimeSnapshotV1, error) {
		return p.publishMaterialization(ctx, effect, previous, proposal.Snapshot, *submission)
	})
	if err == nil {
		proposal.Snapshot = snapshot
		if effect.materialization.inventory {
			proposal.ChangedAddresses = materializationChangedAddresses(previous, snapshot, proposal.ChangedAddresses)
		}
	}
	return err
}

func (effect effectRequest) failedMaterialization(previous binding.RuntimeSnapshotV1, actual runtimecontract.ApplyResult) settlement {
	if effect.isInventoryRefresh() {
		return effectRefusal(stateIndeterminate, "runtime.materialization-attestation-invalid", "The runtime could not validate or archive the inventory refresh report.")
	}
	actual.Success = false
	if effect.materialization != nil && effect.materialization.inventory {
		actual.Snapshot, actual.ChangedAddresses = previous, nil
	}
	outcome := effectRefusal(stateFailed, "runtime.materialization-attestation-invalid", "The runtime could not validate or archive the materialization report.")
	outcome.applied = &actual
	return outcome
}

func (p *runtimeOwner) publishMaterialization(ctx context.Context, effect effectRequest, previous, actual binding.RuntimeSnapshotV1,
	submission runtimecontract.MaterializationSubmission) (binding.RuntimeSnapshotV1, error) {
	cut, err := p.materializationCut(effect.materialization.contract, effect.plan, previous, actual, submission.SDL)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	var inventory *binding.BackendRuntimeDescendantsV1
	if effect.materialization.inventory {
		proof := materializationInventoryProof{MaterializationInventoryContext: p.materialization.inventory, cut: cut}
		snapshot, report, inventoryErr := admission.AdmitRuntimeDescendantInventory(p.validator, proof)
		if inventoryErr != nil {
			return binding.RuntimeSnapshotV1{}, inventoryErr
		}
		actual, inventory = snapshot, &report
	} else if validateErr := p.validateMaterialization(cut, submission); validateErr != nil {
		return binding.RuntimeSnapshotV1{}, validateErr
	}
	if checkErr := p.validatePreparedMaterialization(cut, effect.materialization.expected); checkErr != nil {
		return binding.RuntimeSnapshotV1{}, checkErr
	}
	record, err := p.archiveMaterialization(ctx, submission.SDL, inventory)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	document, err := transportObject(actual)
	if err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	retained, _ := document[materializationArchivesField].([]any)
	document[materializationArchivesField] = append(retained, record)
	if encodeErr := encodeTo(document, &actual); encodeErr != nil {
		return binding.RuntimeSnapshotV1{}, encodeErr
	}
	_, err = p.checkedSnapshot(actual)
	return actual, err
}

func (p *runtimeOwner) validateMaterialization(cut admission.MaterializationExecutionSnapshot, submission runtimecontract.MaterializationSubmission) error {
	body, err := json.Marshal(map[string]string{keyContractID: submission.ContractID, "sdl": string(submission.SDL)})
	if err != nil {
		return err
	}
	proof := materializationExecutionProof{MaterializationCompiler: p.materialization.compiler, cut: cut}
	_, err = p.validator.Validate(materializationAttestationContract, body, snapshotLimits(), proof)
	return err
}

func (p *runtimeOwner) archiveMaterialization(ctx context.Context, source []byte, inventory *binding.BackendRuntimeDescendantsV1) (binding.MaterializationArchiveRecordV1, error) {
	record, err := p.materialization.archive.PublishMaterialization(ctx, slices.Clone(source))
	if err != nil || ctx.Err() != nil {
		return binding.MaterializationArchiveRecordV1{}, invalidCommand()
	}
	if inventory != nil {
		if retained, present := record.Inventory.Value(); present && !sameCarrier(retained, *inventory) {
			return binding.MaterializationArchiveRecordV1{}, invalidCommand()
		}
		if encodeErr := setField(&record.Inventory, inventory); encodeErr != nil {
			return binding.MaterializationArchiveRecordV1{}, encodeErr
		}
	}
	raw, err := json.Marshal(record)
	if err != nil {
		return binding.MaterializationArchiveRecordV1{}, err
	}
	var detached binding.MaterializationArchiveRecordV1
	if decodeErr := json.Unmarshal(raw, &detached); decodeErr != nil {
		return binding.MaterializationArchiveRecordV1{}, decodeErr
	}
	retained, err := p.materialization.archive.ReadMaterialization(ctx, detached)
	if err != nil || p.verifyMaterializationArchiveContent(source, retained) != nil {
		return binding.MaterializationArchiveRecordV1{}, invalidCommand()
	}
	proof := materializationArchiveProof{MaterializationCompiler: p.materialization.compiler, source: retained}
	accepted, err := p.validator.Validate(materializationArchiveContract, raw, snapshotLimits(), proof)
	if err != nil {
		return binding.MaterializationArchiveRecordV1{}, err
	}
	value, err := accepted.Transport()
	admitted, ok := value.(binding.MaterializationArchiveRecordV1)
	if err != nil || !ok {
		return binding.MaterializationArchiveRecordV1{}, invalidCommand()
	}
	return admitted, nil
}

func materializationChangedAddresses(previous, next binding.RuntimeSnapshotV1, reported []string) []string {
	before, _ := previous.Entries.Value()
	after, _ := next.Entries.Value()
	changed := slices.Clone(reported)
	for address, prior := range before {
		if !sameCarrier(prior, after[address]) {
			changed = append(changed, address)
		}
	}
	for address := range after {
		if _, found := before[address]; !found {
			changed = append(changed, address)
		}
	}
	slices.Sort(changed)
	return slices.Compact(changed)
}

func (p *runtimeOwner) materializationCut(contract string, plan any, previous, actual binding.RuntimeSnapshotV1,
	source []byte) (admission.MaterializationExecutionSnapshot, error) {
	var cut admission.MaterializationExecutionSnapshot
	var err error
	cut.Plan, err = p.admitMaterializationDocument(contract, plan)
	if err != nil {
		return cut, err
	}
	manifest, err := json.Marshal(p.target.manifest)
	if err != nil {
		return cut, err
	}
	manifest, err = admission.ManifestModelProjection(p.validator, "backend-manifest-v2", manifest)
	if err != nil {
		return cut, err
	}
	cut.Manifest, err = p.validator.Validate("backend-manifest-v2", manifest, snapshotLimits(), nil)
	if err != nil {
		return cut, err
	}
	cut.Actual, err = p.admitMaterializationDocument("runtime-snapshot-v1", actual)
	if err != nil {
		return cut, err
	}
	cut.Predecessor, err = materializationPredecessor(previous)
	cut.Submission = slices.Clone(source)
	return cut, err
}

func (p *runtimeOwner) admitMaterializationDocument(contract string, input any) (validation.Value, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return validation.Value{}, err
	}
	return p.validator.Validate(contract, raw, snapshotLimits(), nil)
}

func materializationPredecessor(snapshot binding.RuntimeSnapshotV1) ([]byte, error) {
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	schemas, err := supervisionSchemas()
	if err != nil {
		return nil, err
	}
	value, err := schemas.Defaulted("runtime-snapshot-v1", raw, snapshotLimits())
	if err != nil {
		return nil, err
	}
	document, _ := value.(map[string]any)
	delete(document, keySchemaVersion)
	return json.Marshal(document)
}

// Rendering may change a submission's bytes. Retained bytes must still describe
// the complete admitted content and provenance, before their record is admitted.
func (p *runtimeOwner) verifyMaterializationArchiveContent(source, retained []byte) error {
	if bytes.Equal(source, retained) {
		return nil
	}
	if _, err := runtimecontract.NewMaterializationSubmission(retained); err != nil {
		return invalidCommand()
	}
	original, err := p.compileBoundMaterialization(admission.MaterializationCompileRequest{ContractID: materializedContract, Source: slices.Clone(source)})
	if err != nil {
		return err
	}
	archived, err := p.compileBoundMaterialization(admission.MaterializationCompileRequest{ContractID: materializedContract, Source: slices.Clone(retained)})
	if err != nil {
		return err
	}
	for _, full := range [][]byte{original.FullDocument, archived.FullDocument} {
		if err := p.validator.CheckPortable(materializedContract, full, snapshotLimits()); err != nil {
			return err
		}
	}
	if !sameCarrier(json.RawMessage(original.FullDocument), json.RawMessage(archived.FullDocument)) {
		return invalidCommand()
	}
	return nil
}
