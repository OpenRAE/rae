package researchcapture

import (
	"context"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"strings"
)

func readCrossingStage(directory string, report document, perFile, totalLimit int) (map[string][]byte, error) {
	if !hasKeys(report, "version", filesField) || textNumber(report["version"]) != "1" {
		return nil, refusal("crossing stage returned an invalid report")
	}
	pins := object(report[filesField])
	if len(pins) == 0 || len(pins) > 1000 {
		return nil, refusal("crossing stage output inventory is invalid")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	store := evidenceStore{root: directory, repo: root}
	files := map[string][]byte{}
	total := 0
	for _, name := range sortedPaths(pins) {
		sha := text(pins[name])
		if err = crossingOutputPin(name, sha); err != nil {
			return nil, err
		}
		raw, readErr := readCrossingOutput(store, name, sha, perFile)
		if readErr != nil {
			return nil, readErr
		}
		total += len(raw)
		if total > totalLimit {
			return nil, refusal("crossing stage output exceeds its byte limit")
		}
		files[name] = raw
	}
	if err = checkCrossingStageInventory(root, files); err != nil {
		return nil, err
	}
	return files, nil
}

func textNumber(v any) string {
	switch n := v.(type) {
	case json.Number:
		return n.String()
	case int:
		if n == 1 {
			return "1"
		}
	}
	return ""
}

func crossingStage(ctx context.Context, source, executable, input, output, operation, coverage string) (document, error) {
	if err := os.Mkdir(output, 0700); err != nil {
		return nil, err
	}
	args := crossingSandbox(source, executable, input, output, coverage)
	args = append(args, operation)
	raw, err := runInstrument(ctx, args, nil)
	if err != nil {
		return nil, err
	}
	return decodeDocument(raw, documentLimit)
}

func stageCrossingSource(ctx context.Context, s evidenceStore, destination string, pins map[string]string) error {
	if err := os.Mkdir(destination, 0700); err != nil {
		return err
	}
	root, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	_, err = copyPinnedFiles(root, pins, func(name string) ([]byte, error) {
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, contextErr
		}
		if inputErr := s.requireUnlinkedInput(name); inputErr != nil {
			return nil, inputErr
		}
		return s.file(name, documentLimit, true)
	})
	return err
}

func crossingInputPins(s evidenceStore, project map[string]string) (map[string]string, error) {
	pins := maps.Clone(project)
	// These are data inputs, not executable or trust-policy selections.
	for _, name := range []string{"contracts/profiles/behavioral-relation/participant-crossing-dpbb-finite-v1.json", "contracts/profiles/behavioral-relation/participant-crossing-multi-operation-dpbb-finite-v1.json", "contracts/concept-authority/history/behavioral-relations-v1-rev8.json", "specs/formal/participant-semantics/participant-crossing-models.md", "specs/formal/participant-semantics/information-flow-control.md", "specs/formal/participant-semantics/participant-crossing-multi-operation-models.md", "implementations/tooling/artifacts.lock.json", "implementations/tooling/profiles/development-profiles.json", "implementations/tooling/admission-policy.json", "implementations/tooling/selector-bindings.json", "implementations/tooling/schemas/artifact-lock.schema.json", "implementations/tooling/schemas/admission-policy.schema.json", "implementations/tooling/schemas/profiles.schema.json", "implementations/tooling/schemas/selector-bindings.schema.json"} {
		if inputErr := s.requireUnlinkedInput(name); inputErr != nil {
			return nil, inputErr
		}
		raw, err := s.file(name, documentLimit, true)
		if err != nil {
			return nil, err
		}
		pins[name] = digest(raw)
	}
	return pins, nil
}

func stageCrossingExecutables(stage string, opts crossingOptions) (map[string]string, error) {
	result := map[string]string{}
	specs := []struct{ name, file, pin string }{{crossingModelRole, opts.model, opts.modelSHA}, {crossingValidationRole, opts.validator, opts.validatorSHA}, {crossingProofRole, opts.proof, opts.proofSHA}}
	if opts.observer != "" {
		specs = append(specs, struct{ name, file, pin string }{observerRole, opts.observer, opts.observerSHA})
	}
	for _, spec := range specs {
		dir := filepath.Join(stage, spec.name)
		if err := os.Mkdir(dir, 0700); err != nil {
			return nil, err
		}
		file, err := stageInstrument(dir, spec.file, spec.pin)
		if err != nil {
			return nil, err
		}
		result[spec.name] = file
	}
	return result, nil
}

func crossingToolPins(pins map[string]string) map[string]string {
	selected := map[string]string{}
	for name, pin := range pins {
		if strings.HasPrefix(name, "implementations/tooling/") && !strings.HasPrefix(name, "implementations/tooling/go/") {
			selected[name] = pin
		}
	}
	return selected
}

func checkCrossingStageInventory(root *os.Root, files map[string][]byte) error {
	count := 0
	err := fs.WalkDir(root.FS(), ".", func(name string, e fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if e.IsDir() {
			return nil
		}
		if !e.Type().IsRegular() || files[name] == nil {
			return refusal("crossing stage emitted an unlisted or unsafe output")
		}
		count++
		return nil
	})
	if err != nil {
		return err
	}
	if count != len(files) {
		return refusal("crossing stage inventory is incomplete")
	}
	return nil
}

func crossingOutputPin(name, sha string) error {
	if !safePath(name) || path.Clean(name) != name || len(name) > 256 || !strings.HasPrefix(sha, sha256Prefix) || !digestPattern.MatchString(strings.TrimPrefix(sha, sha256Prefix)) {
		return refusal("crossing stage output pin is invalid")
	}
	return nil
}

func readCrossingOutput(store evidenceStore, name, sha string, perFile int) ([]byte, error) {
	if err := store.requireUnlinkedInput(name); err != nil {
		return nil, err
	}
	raw, readErr := store.file(name, int64(perFile), true)
	if readErr != nil || sha256Prefix+digest(raw) != sha {
		return nil, refusal("crossing stage output differs from its pin")
	}
	return raw, nil
}
