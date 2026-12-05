package parity

import (
	"context"
	"encoding/json"
	"io/fs"
	"sync"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

// commandConformance is the command group of the conformance runners.
const commandConformance = "conformance"

// conformanceChecker shares one checker: construction compiles the published schemas.
var conformanceChecker = sync.OnceValues(func() (*conformance.Checker, error) { return conformance.NewChecker(recordedReleaseVersion) }) //nolint:gochecknoglobals // Shared immutable conformance owner.

// conformanceProcessorRunner runs the processor suite with the reference
// processor. A text report has no machine-readable output; the corpus keeps
// only its exit status.
func conformanceProcessorRunner() Runner {
	return func(ctx context.Context, c Case) (json.RawMessage, error) {
		checker, err := conformanceChecker()
		if err != nil {
			return nil, err
		}
		request, text, manifest, valid := conformanceProcessorArguments(c)
		if !valid {
			return formatEnvelope(2, nil)
		}
		if !manifest {
			if request.Backend, err = conformance.ReferenceBackend(recordedReleaseVersion); err != nil {
				return nil, err
			}
		}
		report, err := checker.CheckProcessor(ctx, conformance.ReferenceProcessor(recordedReleaseVersion), request)
		if err != nil {
			return nil, err
		}
		return conformanceEnvelope(checker, report, text)
	}
}

// conformanceEnvelope writes the report and its exit status: 1 when the
// report did not pass.
func conformanceEnvelope(checker *conformance.Checker, report conformance.Report, text bool) (json.RawMessage, error) {
	encoded, err := checker.EncodeReport(report)
	if err != nil {
		return nil, err
	}
	code := 0
	if !report.Passed {
		code = 1
	}
	if text {
		return formatEnvelope(code, nil)
	}
	var output map[string]any
	if err := json.Unmarshal(encoded, &output); err != nil {
		return nil, err
	}
	// The recorder keeps diagnostic codes and locations, not free text.
	withoutMessages(output)
	for _, item := range anyList(output["cases"]) {
		if record, ok := item.(map[string]any); ok {
			withoutMessages(record)
		}
	}
	return formatEnvelope(code, output)
}

func withoutMessages(record map[string]any) {
	for _, item := range anyList(record[termDiagnostics]) {
		if diagnostic, ok := item.(map[string]any); ok {
			delete(diagnostic, "message")
		}
	}
}

func anyList(value any) []any {
	items, _ := value.([]any)
	return items
}

// conformanceProcessorArguments reads the options. It reports the request,
// whether the format is text, whether a manifest was supplied and whether
// the arguments are valid.
func conformanceProcessorArguments(c Case) (request conformance.ProcessorRequest, text, manifest, valid bool) {
	if len(c.Args) < 2 || c.Args[0] != commandConformance || c.Args[1] != "processor" {
		return request, false, false, false
	}
	args := c.Args[2:]
	for index := 0; index < len(args); index += 2 {
		if index+1 >= len(args) {
			return request, false, false, false
		}
		name, value := args[index], args[index+1]
		switch name {
		case "--feature":
			request.Features = append(request.Features, value)
		case flagFormat:
			if value != termJSON && value != termText {
				return request, false, false, false
			}
			text = value == termText
		case flagManifest:
			backend, ok := processorTarget(c.Files[value])
			if !ok {
				return request, false, false, false
			}
			request.Backend, manifest = backend, true
		default:
			return request, false, false, false
		}
	}
	return request, text, manifest, true
}

// conformanceBackendRunner runs the fixture suite over the recorded case
// files. A fixture that cannot be read fails the command with status 1.
func conformanceBackendRunner() Runner {
	return func(_ context.Context, c Case) (json.RawMessage, error) {
		checker, err := conformanceChecker()
		if err != nil {
			return nil, err
		}
		selection, roots, text, valid := conformanceBackendArguments(c)
		if !valid {
			return formatEnvelope(2, nil)
		}
		tree, err := caseTree(c)
		if err != nil {
			return nil, err
		}
		if selection.Fixtures, err = fs.Sub(tree, roots[0]); err != nil {
			return nil, err
		}
		if selection.Profiles, err = fs.Sub(tree, roots[1]); err != nil {
			return nil, err
		}
		report, err := checker.CheckFixtures(selection)
		if category, known := fault.CategoryOf(err); err != nil && known && category == fault.Operational {
			return formatEnvelope(1, nil)
		}
		if err != nil {
			return nil, err
		}
		return conformanceEnvelope(checker, report, text)
	}
}

// conformanceBackendArguments reads the options. The recorded cases name
// both roots explicitly.
func conformanceBackendArguments(c Case) (selection conformance.Fixtures, roots [2]string, text, valid bool) {
	selection.Profile = "orchestration-evaluation"
	if len(c.Args) < 2 || c.Args[0] != commandConformance || c.Args[1] != "backend" {
		return selection, roots, false, false
	}
	args := c.Args[2:]
	for index := 0; index < len(args); index += 2 {
		if index+1 >= len(args) {
			return selection, roots, false, false
		}
		name, value := args[index], args[index+1]
		switch name {
		case "--profile":
			selection.Profile = value
		case "--fixtures-root":
			roots[0] = value
		case "--profiles-root":
			roots[1] = value
		case flagFormat:
			if value != termJSON && value != termText {
				return selection, roots, false, false
			}
			text = value == termText
		default:
			return selection, roots, false, false
		}
	}
	return selection, roots, text, fs.ValidPath(roots[0]) && fs.ValidPath(roots[1])
}

// caseTree returns the case files and the directories that the case setup
// creates.
func caseTree(c Case) (fstest.MapFS, error) {
	tree := fstest.MapFS{}
	for name, data := range c.Files {
		if name != "setup.json" {
			tree[name] = &fstest.MapFile{Data: data}
		}
	}
	if raw, present := c.Files["setup.json"]; present {
		var setup struct {
			Directories []string `json:"directories"`
		}
		if err := json.Unmarshal(raw, &setup); err != nil {
			return nil, err
		}
		for _, directory := range setup.Directories {
			tree[directory] = &fstest.MapFile{Mode: fs.ModeDir | 0o755}
		}
	}
	return tree, nil
}
