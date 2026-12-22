package researchcapture

import (
	"context"
	"os"
	"path/filepath"
)

func (s evidenceStore) crossingMapping(ctx context.Context, stage, source, observer, validator string, opts crossingOptions) (map[string][]byte, document, error) {
	raw, err := s.crossingObservationInput(ctx, source, observer, opts)
	if err != nil {
		return nil, nil, err
	}
	observerArgs := crossingSandbox(source, observer, "", "", crossingCoverageFor(opts, "product"))
	observed, err := runInstrument(ctx, observerArgs, raw)
	if err != nil {
		return nil, nil, err
	}
	report, err := decodeDocument(observed, documentLimit)
	if err != nil || !hasKeys(report, "version", "cases") || textNumber(report["version"]) != "1" || len(object(report["cases"])) < 1 || len(object(report["cases"])) > 64 {
		return nil, nil, refusal("invalid native crossing observation report")
	}
	input := filepath.Join(stage, "mapping-input")
	if err = os.Mkdir(input, 0700); err != nil {
		return nil, nil, err
	}
	if err = os.WriteFile(filepath.Join(input, "native-reports.json"), observed, 0600); err != nil {
		return nil, nil, err
	}
	output := filepath.Join(stage, "mapping-output")
	admission, err := crossingStage(ctx, source, validator, input, output, "mapping", crossingCoverageFor(opts, "tooling"))
	if err != nil {
		return nil, nil, err
	}
	files, err := readCrossingStage(output, admission, 2<<20, 4<<20)
	if err != nil {
		return nil, nil, err
	}
	files["native-reports.json"] = observed
	files["observations.json"] = raw
	return files, document{"observation_origin": crossingObservationOrigin(opts), "observer_sha256": opts.observerSHA, "observation_path": opts.observations, "observation_sha256": digest(raw), "native_report_sha256": digest(observed), "admission": admission}, nil
}

func (s evidenceStore) crossingObservationInput(ctx context.Context, source, observer string, opts crossingOptions) ([]byte, error) {
	if opts.observations == "" {
		args := crossingSandbox(source, observer, "", "", crossingCoverageFor(opts, "product"))
		return runInstrument(ctx, append(args, "record"), nil)
	}
	if err := s.requireUnlinkedInput(opts.observations); err != nil {
		return nil, err
	}
	raw, err := s.file(opts.observations, documentLimit, true)
	if err != nil || digest(raw) != opts.observationsSHA {
		return nil, refusal("native observation input differs from its approved digest")
	}
	if _, err = decodeDocument(raw, documentLimit); err != nil {
		return nil, err
	}
	return raw, nil
}

func crossingObservationOrigin(opts crossingOptions) document {
	if opts.observations != "" {
		return document{modeField: "validation-replay", "current_runtime_execution": false, "original_producer_identity": crossingNotEstablished}
	}
	return document{modeField: "native-recording", "current_runtime_execution": len(opts.observerIdentity) != 0,
		producerSHAField: opts.observerSHA, "build_identity": opts.observerIdentity}
}
