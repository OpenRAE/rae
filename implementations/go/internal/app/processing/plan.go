package processing

import (
	"context"
	"encoding/json"
	"io/fs"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/app/modules"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// accountLimits bounds one account-placement payload during its projection.
var accountLimits = ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 128} //nolint:gochecknoglobals // Immutable bound.

// PlanRequest selects the scenario and the target of a plan inspection.
// Files holds the scenario and its local imports; Root names the scenario.
// Cache is the module cache directory; empty selects the user cache.
type PlanRequest struct {
	Files    fs.FS
	Root     string
	Cache    string
	Manifest binding.BackendManifestV2
}

// Report is the published-contract document of a dry run. Valid is false
// when the document carries error diagnostics.
type Report struct {
	Document map[string]any
	Valid    bool
}

// Plan compiles a scenario and plans it against the target. It applies,
// provisions and starts nothing. Account-placement payloads are projected
// value-free. A refusal of the scenario is a classified error.
func Plan(ctx context.Context, request PlanRequest) (Report, error) {
	compiled, err := compileScenario(ctx, request.Files, request.Root, request.Cache)
	if err != nil {
		return Report{}, err
	}
	result, err := planning.PlanWithManifest(compiled, request.Manifest, planning.Options{})
	if err != nil {
		return Report{}, err
	}
	provisioning, err := valueFreeAccounts(result.Plan.Provisioning())
	if err != nil {
		return Report{}, err
	}
	document, err := documentOf(map[string]any{
		termScenarioName: compiled.Model().View().Name, "provisioning": provisioning,
		"orchestration": result.Plan.Orchestration(), "evaluation": result.Plan.Evaluation(),
		termDiagnostics: diagnosticPayloads(result.Diagnostics),
	})
	if err != nil {
		return Report{}, err
	}
	return Report{Document: document, Valid: result.Plan.Valid()}, nil
}

// compileScenario parses and compiles a root source. The module registry
// resolves its OCI imports.
//
//nolint:ireturn // The processor API returns a sealed native compilation handle.
func compileScenario(ctx context.Context, files fs.FS, root, cache string) (processor.Compilation, error) {
	scenario, err := parseScenario(ctx, files, root, cache, sdl.DefaultParseOptions())
	if err != nil {
		return nil, err
	}
	return processor.Compile(scenario, nil)
}

//nolint:ireturn // The SDL API returns a sealed native source handle.
func parseScenario(ctx context.Context, files fs.FS, root, cache string, options sdl.ParseOptions) (sdl.Scenario, error) {
	registry, err := modules.OpenRegistry(files, root, cache)
	if err != nil {
		return nil, err
	}
	defer func() { _ = registry.Close() }()
	return sdl.ParseSourceWithContext(ctx, sdl.SourceContext{Root: root, FS: files, Trust: registry}, options)
}

// valueFreeAccounts replaces each account-placement payload with its
// value-free projection, so credential material stays out of the report.
func valueFreeAccounts(plan binding.ProvisioningPlanV1) (binding.ProvisioningPlanV1, error) {
	operations, _ := plan.Operations.Value()
	owner, err := contractOwner()
	if err != nil {
		return binding.ProvisioningPlanV1{}, err
	}
	for i := range operations {
		operation := &operations[i]
		if kind, _ := operation.ResourceType.Value(); kind != "account-placement" {
			continue
		}
		payload, _ := operation.Payload.Value()
		raw, err := valueFreeAccount(owner, payload)
		if err != nil {
			return binding.ProvisioningPlanV1{}, err
		}
		if err = operation.Payload.UnmarshalJSON(raw); err != nil {
			return binding.ProvisioningPlanV1{}, err
		}
	}
	return plan, nil
}

func valueFreeAccount(owner *admission.Validator, payload map[string]json.RawMessage) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	document, err := ingress.Parse(raw, accountLimits, ingress.Object)
	if err != nil {
		return nil, err
	}
	fragment, err := admission.AdmitFragment(owner, admission.RealizationValue, document, accountLimits)
	if err != nil {
		return nil, err
	}
	projected, err := admission.ValueFreeAccountPlacement(fragment)
	if err != nil {
		return nil, err
	}
	return json.Marshal(projected.Document())
}

// documentOf returns the generic JSON form of a native value. Numbers keep
// their exact text.
func documentOf(value any) (map[string]any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var document map[string]any
	return document, decodeNumbers(raw, &document)
}
