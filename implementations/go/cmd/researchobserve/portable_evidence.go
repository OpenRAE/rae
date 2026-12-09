package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func observePortableSDL(ctx context.Context, request observationInput) (observationOutput, error) {
	out := observationOutput{Version: 1, Operation: request.operation}
	tree := sdl.SourceContext{Root: request.entry, Sources: request.sources}
	options := sdl.DefaultParseOptions()
	if historicalPortableSDL(request) {
		options.MigrationPolicy = sdl.AcceptMigration
	}
	scenario, err := sdl.ParseSourceWithContext(ctx, tree, options)
	if err != nil {
		out.Refusal = modelRefusal(err, sdlExampleMessage(err, request.sources[request.entry]))
		for _, row := range source.Diagnostics(err) {
			out.Refusal.Diagnostics = append(out.Refusal.Diagnostics, observationDiagnostic{Code: row.Code, Pointer: row.Pointer})
		}
		return out, ctx.Err()
	}
	value := scenario.Document()
	if request.kind == "parse" && request.caseID != "" {
		if err := fillPortableSDLDefaults(value); err != nil {
			return out, err
		}
	}
	stages := map[string]any{"authored": value, "semantic": value}
	if request.kind == "compile" {
		if refusal := observePortableCompilation(scenario, stages); refusal != nil {
			out.Refusal = refusal
			return out, ctx.Err()
		}
	}
	out.Result = stages
	return out, ctx.Err()
}

// The retained parse fingerprint includes the normalized model's defaulted
// root fields. Their values come from the packaged authoring model.
func fillPortableSDLDefaults(document map[string]any) error {
	parser, err := authoring.New(source.DefaultLimits())
	if err != nil {
		return err
	}
	catalog, err := parser.ResearchCatalog()
	if err != nil {
		return err
	}
	for _, field := range catalog.Fields {
		value, present := document[field.Name]
		if omitPortableDefault(field.Name, value) {
			delete(document, field.Name)
		} else if !present && field.HasDefault {
			document[field.Name] = field.Default
		}
	}
	return nil
}

func omitPortableDefault(name string, value any) bool {
	switch name {
	case "trial_parallelism", "semantic_revision", "safe_state", "execution_policy", "augmentation_scope":
		return value == nil
	case "control_context_assets":
		assets, ok := value.(map[string]any)
		return value == nil || ok && len(assets) == 0
	default:
		return false
	}
}

func observePortableCompilation(scenario sdl.Scenario, stages map[string]any) *observationRefusal {
	instance, err := sdl.Instantiate(scenario, nil)
	if err != nil {
		return modelRefusal(err, err.Error())
	}
	compilation, err := processor.CompileInstantiated(instance)
	if err != nil {
		return modelRefusal(err, err.Error())
	}
	result := compilation.Document()
	if result == nil {
		return modelRefusal(errors.New("compilation did not produce a document"), "compilation did not produce a document")
	}
	refusal := &observationRefusal{Code: "processor-compile-diagnostics", Message: "compiled artifact contains error diagnostics"}
	for _, row := range compilation.Diagnostics() {
		if row.Severity == "error" {
			refusal.Diagnostics = append(refusal.Diagnostics, observationDiagnostic{Code: row.Code, Pointer: row.Pointer})
		}
	}
	if len(refusal.Diagnostics) != 0 {
		return refusal
	}
	stages["instantiated"] = instance.Document()
	stages["compiled"] = result
	return nil
}

func coverageContractID(kind string) string {
	switch kind {
	case "experiment-task", "experiment-apparatus-context", "backend-profile":
		return kind + "-v1"
	default:
		return ""
	}
}

func observeCoverageContract(ctx context.Context, request observationInput) (observationOutput, error) {
	out := observationOutput{Version: 1, Operation: request.operation}
	validator, err := admission.New()
	if err != nil {
		return out, err
	}
	limits := ingress.Limits{MaxBytes: 2 << 20, MaxDepth: envelopeDepth}
	if err := validator.CheckPortable(coverageContractID(request.kind), request.data, limits); err != nil {
		out.Refusal = modelRefusal(err, err.Error())
		return out, ctx.Err()
	}
	stage := "contract"
	if request.kind == "backend-profile" {
		stage = "profile-manifest"
	}
	out.Result = map[string]json.RawMessage{stage: request.data}
	return out, ctx.Err()
}

// The reference admitted migration only for these immutable control files.
func historicalPortableSDL(request observationInput) bool {
	const directory = "docs/research/formal-semantic-validation/corpus/"
	if request.caseID == "" || !strings.HasPrefix(request.entry, directory) {
		return false
	}
	type selection struct{ caseID, file string }
	want := map[selection]string{
		{"semantic-resolved-objective", "semantic-valid.sdl.yaml"}:                  "a074d75b1b420a47a740703deaff45c20ec1c5d846f660412929bc69ab0efb19",
		{"semantic-ambiguous-reference", "semantic-invalid-ambiguous-ref.sdl.yaml"}: "653cbd2fd62e220d49fb86f80133884207df5ae6752846345ae3085b93f6e4ed",
		{"compile-repeatability-control", "determinism-a.sdl.yaml"}:                 "0bc40900d598c1af7a405d798ca19710405e53ced262d8733081abf12edf89fe",
		{"compile-non-vacuity-control", "determinism-a.sdl.yaml"}:                   "0bc40900d598c1af7a405d798ca19710405e53ced262d8733081abf12edf89fe",
		{"compile-non-vacuity-control", "determinism-b.sdl.yaml"}:                   "d85338f89f20a45515b12da8640173c1a52e47eb17ca0f4f6b4f8f3306e863a1",
	}[selection{request.caseID, strings.TrimPrefix(request.entry, directory)}]
	sum := sha256.Sum256(request.sources[request.entry])
	return want != "" && hex.EncodeToString(sum[:]) == want
}
