package researchcapture

import (
	"context"
	"maps"
	"path/filepath"
)

func appendCrossingMulti(ctx context.Context, stage, source, model, validator string, opts crossingOptions, admitted map[string][]byte, admission document) error {
	generated := filepath.Join(stage, "multi-generated")
	generation, err := crossingStage(ctx, source, model, "", generated, "multi", crossingCoverageFor(opts, "tooling"))
	if err != nil {
		return err
	}
	inputs, err := readCrossingStage(generated, generation, 32<<20, 64<<20)
	if err != nil {
		return err
	}
	checked := filepath.Join(stage, "multi-checked")
	validation, err := crossingStage(ctx, source, validator, "", checked, "multi", crossingCoverageFor(opts, "tooling"))
	if err != nil {
		return err
	}
	outputs, err := readCrossingStage(checked, validation, 32<<20, 64<<20)
	if err != nil {
		return err
	}
	if !maps.Equal(crossingFilePins(inputs), crossingFilePins(outputs)) {
		return refusal("two-operation model outputs differ from independent regeneration")
	}
	for name, raw := range outputs {
		admitted["multi/"+name] = raw
	}
	admission["two_operation_models"] = document{"generation": generation, "independent_regeneration": validation, "equivalence_result": crossingNotEstablished}
	return nil
}
