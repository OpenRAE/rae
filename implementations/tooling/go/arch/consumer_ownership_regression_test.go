package arch

import (
	"strings"
	"testing"
)

func TestRegressionRuntimeOwnerKeepsAdapterAndReleaseLayers(t *testing.T) {
	for _, layer := range []string{"runtime", "adapter", "base"} {
		t.Run(layer, func(t *testing.T) {
			m := &Model{Layers: []Layer{{Name: layer}}}
			p := ConsumerPackage{
				Owner: "runtime", Path: "runtime/httpapi", Layer: layer,
				Symbols: []string{"New"}, Issues: []int{1797}, Consumers: []string{"runtime"},
				Declarations:       "implementations/architecture-api/planned/runtime/runtime/httpapi.go.txt",
				DeclarationsSHA256: strings.Repeat("a", 64),
			}
			var findings []string
			m.checkConsumerPackages(&ConsumerAPI{Packages: []ConsumerPackage{p}},
				map[string]ConsumerModule{"runtime": {Owner: "runtime"}},
				func(location, problem string) { findings = append(findings, location+": "+problem) })
			if len(findings) != 0 {
				t.Fatalf("runtime owner in %s layer: %v, want no findings", layer, findings)
			}
		})
	}
}
