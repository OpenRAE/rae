package sdl

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
)

// Transformation holds a published transformation report and its new artifacts.
// Scenario is nil when the report refuses the operation.
type Transformation struct {
	Scenario Scenario
	Report   binding.ArtifactTransformationReportV1
	Bindings []binding.ExternalConceptBindingsV1
}

// Migrate converts one legacy source under the operation profile and explicit
// author context of request. It changes no input and accepts no imports. A
// request without a profile is a progressive-semantics author context.
func Migrate(source, request []byte, options ParseOptions) (Transformation, error) {
	if err := options.Validate(); err != nil {
		return Transformation{}, err
	}
	parser, err := scenarioParser(options.Limits)
	if err != nil {
		return Transformation{}, err
	}
	document, envelope, err := parser.Migrate(source, request)

	return transformation(parser, document, envelope, err)
}

// Transform renames or removes one exact declaration of a validated scenario.
// It retargets the linked concept documents that request supplies.
func Transform(ctx context.Context, scenario Scenario, request []byte) (Transformation, error) {
	admitted, err := nativeScenario(scenario)
	if err != nil {
		return Transformation{}, err
	}
	document, envelope, err := admitted.parser.TransformContext(ctx, admitted.document, request)

	return transformation(admitted.parser, document, envelope, err)
}

// LegacyClassificationDigest returns the source digest that the assertions of
// a classification migration must reference.
func LegacyClassificationDigest(source []byte, limits Limits) (string, error) {
	if err := limits.Validate(); err != nil {
		return "", err
	}
	parser, err := scenarioParser(limits)
	if err != nil {
		return "", err
	}
	identity, err := parser.LegacyClassificationDigest(source)
	if err != nil {
		return "", publicSourceError(err)
	}
	return identity, nil
}

func transformation(parser *authoring.Parser, document *authoring.Document, envelope []byte, err error) (Transformation, error) {
	if err != nil {
		return Transformation{}, publicSourceError(err)
	}
	var published struct {
		Report   binding.ArtifactTransformationReportV1 `json:"report"`
		Bindings []binding.ExternalConceptBindingsV1    `json:"binding_documents"`
	}
	if json.Unmarshal(envelope, &published) != nil {
		return Transformation{}, invalidScenario()
	}
	result := Transformation{Report: published.Report, Bindings: published.Bindings}
	if document != nil {
		result.Scenario = newScenario(document, parser)
	}
	return result, nil
}
