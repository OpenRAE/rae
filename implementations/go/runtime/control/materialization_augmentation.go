package control

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const (
	augmentationContract = "backend-augmentation-scope-v1"
	instantiatedContract = "instantiated-scenario-v1"
	materializedContract = "materialized-scenario-v1"
)

//nolint:ireturn // The negotiated backend role owns pure augmentation preparation.
func (p *runtimeOwner) augmentationPreparer(phase PlanPhase) backend.AugmentationPreparer {
	var owner any
	switch phase {
	case Provisioning:
		owner = p.target.components.Provisioner
	case Orchestration:
		owner = p.target.components.Orchestrator
	case Evaluation:
		owner = p.target.components.Evaluator
	}
	preparer, _ := owner.(backend.AugmentationPreparer)
	return preparer
}

type preparedMaterialization struct {
	previous admission.MaterializationCompilation
	expected admission.MaterializationCompilation
	preview  string
	required bool
}

func (p *runtimeOwner) prepareMaterializationAugmentation(ctx context.Context, effect effectRequest, previous binding.RuntimeSnapshotV1) error {
	report := effect.materialization
	if report == nil || !report.augmentation || report.refresh {
		return nil
	}
	prepared, err := boundedCall(ctx, p, execution.Control, p.supervision.Execution, func(ctx context.Context) (preparedMaterialization, error) {
		return p.prepareMaterializationContent(ctx, effect, previous)
	})
	if err == nil {
		if report.preview != "" && report.preview != prepared.preview {
			return invalidCommand()
		}
		report.expected = &prepared.expected
		report.required = report.required || prepared.required
	}
	return err
}

func (p *runtimeOwner) prepareMaterializationContent(ctx context.Context, effect effectRequest, previous binding.RuntimeSnapshotV1) (preparedMaterialization, error) {
	plan, err := p.admitMaterializationDocument(effect.materialization.contract, effect.plan)
	if err != nil {
		return preparedMaterialization{}, err
	}
	if err := p.checkObserverAugmentation(ctx, plan, previous); err != nil {
		return preparedMaterialization{}, err
	}
	return p.requestAugmentationPreparation(ctx, p.augmentationPreparer(PlanPhase(effect.kind)), plan, previous)
}

func (p *runtimeOwner) checkObserverAugmentation(ctx context.Context, plan validation.Value, previous binding.RuntimeSnapshotV1) error {
	document, err := transportObject(json.RawMessage(plan.JSON()))
	if err != nil {
		return err
	}
	demands, _ := document["observation_demands"].([]any)
	if len(demands) == 0 {
		return nil
	}
	observer, _ := p.target.observation.(backend.AugmentationPreparer)
	prepared, err := p.requestAugmentationPreparation(ctx, observer, plan, previous)
	if err != nil || prepared.required {
		return invalidCommand()
	}
	return nil
}

func (driver *workflowDriver) checkWorkflowObserver(ctx context.Context, request effectRequest) error {
	if request.materialization == nil || !request.materialization.augmentation {
		return nil
	}
	p := driver.owner
	id, _ := driver.root.Receipt().OperationId.Value()
	bound, err := request.materialization.planForOperation(request.plan, id, "")
	if err != nil {
		return err
	}
	plan, err := p.admitMaterializationDocument(request.materialization.contract, bound)
	if err != nil {
		return err
	}
	_, err = boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.checkObserverAugmentation(ctx, plan, driver.state.Snapshot)
	})
	return err
}

func (p *runtimeOwner) requestAugmentationPreparation(ctx context.Context, preparer backend.AugmentationPreparer,
	plan validation.Value, previous binding.RuntimeSnapshotV1) (preparedMaterialization, error) {
	if !componentPresent(preparer) {
		return preparedMaterialization{}, invalidCommand()
	}
	detached, err := isolatedSnapshot(previous)
	if err != nil {
		return preparedMaterialization{}, err
	}
	report, err := preparer.PrepareAugmentation(ctx, plan, detached)
	if err != nil {
		return preparedMaterialization{}, err
	}
	return p.admitAugmentationPreparation(ctx, plan, previous, report)
}

func (p *runtimeOwner) admitAugmentationPreparation(ctx context.Context, plan validation.Value, previous binding.RuntimeSnapshotV1,
	report binding.BackendAugmentationScopeV1) (preparedMaterialization, error) {
	if err := admission.CheckTransport(report, snapshotLimits()); err != nil {
		return preparedMaterialization{}, err
	}
	raw, err := json.Marshal(report)
	if err != nil || p.validator.CheckPortable(augmentationContract, raw, snapshotLimits()) != nil {
		return preparedMaterialization{}, invalidCommand()
	}
	authority, original, err := p.originalAugmentationContent(plan, previous)
	if err != nil {
		return preparedMaterialization{}, err
	}
	content, _ := report.Content.Value()
	prospective, err := p.projectProspectiveContent(ctx, []byte(content))
	if err != nil {
		return preparedMaterialization{}, err
	}
	diagnostics, err := admission.CheckAugmentationPreparation(p.validator, report, plan, p.target.manifest, previous, original, prospective)
	if err != nil || len(diagnostics) != 0 {
		return preparedMaterialization{}, invalidCommand()
	}
	preceding, err := p.precedingAugmentationContent(ctx, authority, previous, original)
	if err != nil {
		return preparedMaterialization{}, err
	}
	composed, err := p.composeAugmentationContent(original, preceding, prospective)
	if err != nil {
		return preparedMaterialization{}, err
	}
	effects, _ := report.Effects.Value()
	preview, err := commitmentOf(map[string]any{keyEffects: effects, "content": json.RawMessage(content)})
	return preparedMaterialization{previous: preceding, expected: composed, preview: preview, required: len(effects) != 0}, err
}

func (p *runtimeOwner) originalAugmentationContent(plan validation.Value, previous binding.RuntimeSnapshotV1) (
	map[string]any, admission.MaterializationCompilation, error,
) {
	request, err := transportObject(json.RawMessage(plan.JSON()))
	if err != nil {
		return nil, admission.MaterializationCompilation{}, err
	}
	source, _ := request[materializationSourceField].(map[string]any)
	raw, _ := source["snapshot"].(string)
	document, err := transportObject(json.RawMessage(raw))
	if err != nil {
		return nil, admission.MaterializationCompilation{}, err
	}
	body, err := json.Marshal(document["scenario"])
	if err != nil {
		return nil, admission.MaterializationCompilation{}, err
	}
	predecessor, err := materializationPredecessor(previous)
	if err != nil {
		return nil, admission.MaterializationCompilation{}, err
	}
	compiled, err := p.compileBoundMaterialization(admission.MaterializationCompileRequest{
		ContractID: instantiatedContract, Source: body, Plan: plan, Predecessor: predecessor,
	})
	return source, compiled, err
}

func (p *runtimeOwner) projectProspectiveContent(ctx context.Context, raw []byte) (admission.MaterializationCompilation, error) {
	compiler, ok := p.materialization.compiler.(AugmentationContentCompiler)
	if !ok || !componentPresent(compiler) {
		return admission.MaterializationCompilation{}, invalidCommand()
	}
	document, err := transportObject(json.RawMessage(raw))
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	fragment, err := admission.AdmitFragment(p.validator, admission.RealizationValue, document, snapshotLimits())
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	source, err := sdl.AdmitProspectiveContent(fragment)
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	compiled, err := compiler.CompileAugmentationContent(ctx, source)
	if err != nil || !sameCarrier(json.RawMessage(compiled.Document), json.RawMessage(source.JSON())) {
		return admission.MaterializationCompilation{}, invalidCommand()
	}
	// Scope admission binds the producer's original wire content. The checked
	// full projection supplies normalized fields for semantic comparison.
	compiled.Document = slices.Clone(raw)
	return compiled, nil
}

func (p *runtimeOwner) compileBoundMaterialization(request admission.MaterializationCompileRequest) (admission.MaterializationCompilation, error) {
	identity := digest.SHA256(request.Source)
	compiled, err := p.materialization.compiler.CompileMaterialization(request)
	if err != nil || compiled.SourceSHA256 != identity || digest.SHA256(request.Source) != identity {
		return admission.MaterializationCompilation{}, invalidCommand()
	}
	return compiled, nil
}

func (p *runtimeOwner) validatePreparedMaterialization(cut admission.MaterializationExecutionSnapshot, expected *admission.MaterializationCompilation) error {
	if expected == nil {
		return nil
	}
	actual, err := p.compileBoundMaterialization(admission.MaterializationCompileRequest{
		ContractID: materializedContract, Source: cut.Submission, Plan: cut.Plan, Predecessor: cut.Predecessor,
	})
	if err != nil {
		return err
	}
	matches, err := admission.MaterializationContentMatches(*expected, actual)
	if err != nil || !matches {
		return invalidCommand()
	}
	return nil
}

func (p *runtimeOwner) precedingAugmentationContent(ctx context.Context, source map[string]any, previous binding.RuntimeSnapshotV1,
	original admission.MaterializationCompilation) (admission.MaterializationCompilation, error) {
	archives, _ := previous.MaterializationAttestations.Value()
	for _, row := range slices.Backward(archives) {
		run, _ := row.RunId.Value()
		if run != source[keyRunID] {
			continue
		}
		var record binding.MaterializationArchiveRecordV1
		if err := encodeTo(row, &record); err != nil {
			return admission.MaterializationCompilation{}, err
		}
		return p.readPrecedingAugmentation(ctx, source, record)
	}
	return original, nil
}

func (p *runtimeOwner) readPrecedingAugmentation(ctx context.Context, expected map[string]any,
	record binding.MaterializationArchiveRecordV1) (admission.MaterializationCompilation, error) {
	raw, err := json.Marshal(record)
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	source, err := p.materialization.archive.ReadMaterialization(ctx, record)
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	proof := materializationArchiveProof{MaterializationCompiler: p.materialization.compiler, source: source}
	if _, validationErr := p.validator.Validate(materializationArchiveContract, raw, snapshotLimits(), proof); validationErr != nil {
		return admission.MaterializationCompilation{}, validationErr
	}
	compiled, err := p.compileBoundMaterialization(admission.MaterializationCompileRequest{ContractID: materializedContract, Source: source})
	if err != nil || !augmentationSourceMatches(compiled, expected) {
		return admission.MaterializationCompilation{}, invalidCommand()
	}
	return compiled, nil
}

func augmentationSourceMatches(compiled admission.MaterializationCompilation, source map[string]any) bool {
	document, err := transportObject(json.RawMessage(compiled.FullDocument))
	if err != nil {
		return false
	}
	provenance, _ := document["materialization_provenance"].(map[string]any)
	for _, member := range []string{"authored_digest", "instantiated_digest"} {
		commitment, _ := provenance[member].(map[string]any)
		if source[member] == nil || commitment["value"] != source[member] {
			return false
		}
	}
	return true
}

func (p *runtimeOwner) composeAugmentationContent(original, preceding, prospective admission.MaterializationCompilation) (admission.MaterializationCompilation, error) {
	combined, err := admission.ComposeMaterializationContent(p.validator, original, preceding, prospective)
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	if _, checkErr := sdl.AdmitProspectiveContent(combined); checkErr != nil {
		return admission.MaterializationCompilation{}, checkErr
	}
	body, err := json.Marshal(combined.Document())
	if err != nil {
		return admission.MaterializationCompilation{}, err
	}
	profiles := maps.Clone(original.CollectionIdentities)
	if profiles == nil {
		profiles = make(map[string][]string)
	}
	maps.Copy(profiles, preceding.CollectionIdentities)
	maps.Copy(profiles, prospective.CollectionIdentities)
	return admission.MaterializationCompilation{Document: body, FullDocument: body, CollectionIdentities: profiles}, nil
}
