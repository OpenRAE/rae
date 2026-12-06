package admission

import (
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestArchivalExperimentRejectsMalformedTextBeforeContractAdmission(t *testing.T) {
	for _, tc := range []struct {
		name, input, code string
	}{
		{"non-UTF-8", "name: \xff", codeExperimentYAML},
		{"comments without a document", "# archived experiment\n", codeExperimentRoot},
		{"unknown mapping tag", "!fixture {name: sample}", codeExperimentYAML},
		{"unknown sequence tag", "values: !fixture [sample]", codeExperimentYAML},
		{"invalid nested scalar", "values: [!!bool sample]", codeExperimentYAML},
		{"overdeep collection", "values: " + strings.Repeat("[", 513) + "null" + strings.Repeat("]", 513), codeExperimentYAML},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value, err := ParseExperiment([]byte(tc.input), nil)
			var classified *fault.Error
			if value.ContractID() != "" || !errors.As(err, &classified) || classified.Code() != tc.code {
				t.Fatalf("malformed text admitted or misclassified: %v", err)
			}
		})
	}
}

func TestArchivalExperimentRejectsOversizeStatAndDistinguishesDiscoveryErrors(t *testing.T) {
	dir := fstest.MapFS{"large.exp.yaml": {Data: bytes.Repeat([]byte{'a'}, experimentInputBytes+1)}}
	base, err := dir.Open("large.exp.yaml")
	if err != nil {
		t.Fatal(err)
	}
	file := &experimentBoundaryFile{File: base, reader: strings.NewReader("unopened payload")}
	value, err := LoadExperiment(experimentBoundaryFS{file: file}, "large.exp.yaml", nil)
	var classified *fault.Error
	if value.ContractID() != "" || !errors.As(err, &classified) || classified.Code() != "input-too-large" || file.read != 0 || file.closed != 1 {
		t.Fatalf("oversized file was read, leaked or misclassified: read=%d closed=%d err=%v", file.read, file.closed, err)
	}
	if paths, discoveryErr := DiscoverExperiments(dir, "large.exp.yaml"); discoveryErr != nil || len(paths) != 0 {
		t.Fatalf("regular file was treated as an experiment directory: %v, %v", paths, discoveryErr)
	}
	paths, err := DiscoverExperiments(experimentBoundaryFS{openErr: fs.ErrPermission}, "fixtures")
	if len(paths) != 0 || !errors.As(err, &classified) || classified.Code() != "experiment-read-failed" {
		t.Fatalf("directory stat failure looked like an empty inventory: %v, %v", paths, err)
	}
}
