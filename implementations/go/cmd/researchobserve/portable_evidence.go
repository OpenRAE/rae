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
		out.Refusal, err = portableSDLRefusal(err, request)
		return out, errors.Join(err, ctx.Err())
	}

	value := scenario.Document()
	if request.kind == "parse" && request.caseID != "" {
		value, err = formalParsedModel(scenario)
		if err != nil {
			return out, err
		}
	}

	stages := map[string]any{"authored": value, "semantic": value}
	if request.kind == "compile" {
		if refusal := observePortableCompilation(scenario, stages, request.caseID != ""); refusal != nil {
			out.Refusal = refusal
			return out, ctx.Err()
		}
		if request.caseID != "" {
			compiled, valid := stages["compiled"].(map[string]any)
			if !valid {
				return out, errors.New("formal compilation lacks a document")
			}
			legacyFormalCompilation(compiled)
		}
	}
	out.Result = stages
	return out, ctx.Err()
}

func observePortableCompilation(scenario sdl.Scenario, stages map[string]any, formal bool) *observationRefusal {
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
	if formal {
		if err := formalCompiledProjection(instance, result); err != nil {
			return modelRefusal(err, err.Error())
		}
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

func formalParsedModel(scenario sdl.Scenario) (map[string]any, error) {
	raw, err := sdl.ModelBytes(scenario)
	if err != nil {
		return nil, err
	}
	value, err := formalDecodeModel(raw)
	if err != nil {
		return nil, err
	}
	return formalFillModel("Scenario", value)
}
func portableSDLRefusal(parseErr error, request observationInput) (*observationRefusal, error) {
	refusal := modelRefusal(parseErr, sdlExampleMessage(parseErr, request.sources[request.entry]))
	if request.caseID != "" {
		kind, payload, err := formalDiagnosticProjection(parseErr, request)
		if err != nil {
			return nil, err
		}
		refusal.Code, refusal.Message = kind, payload
	}
	for _, row := range source.Diagnostics(parseErr) {
		refusal.Diagnostics = append(refusal.Diagnostics, observationDiagnostic{Code: row.Code, Pointer: row.Pointer})
	}
	return refusal, nil
}
func formalCompiledProjection(instance sdl.InstantiatedScenario, result map[string]any) error {
	raw, err := sdl.ModelBytes(instance)
	if err != nil {
		return err
	}
	model, err := formalDecodeModel(raw)
	if err != nil {
		return err
	}
	text, err := formalModelString("InstantiatedScenario", model)
	if err != nil {
		return err
	}
	result["realization_instance"], result["materialization_description"] = text, nil
	for _, value := range formalArray(result["realization_requirements"]) {
		if err = formalRequirementProjection(formalObject(value)); err != nil {
			return err
		}
	}
	return nil
}
func formalRequirementProjection(row map[string]any) error {
	for field, name := range map[string]string{"value_domain": "ExactDomain", "constraint_document": "RealizationConstraintDocument"} {
		if row[field] == nil {
			continue
		}
		text, err := formalModelString(name, row[field])
		if err != nil {
			return err
		}
		row[field] = text
	}
	return nil
}
