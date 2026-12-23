package arch

import (
	"strings"
	"testing"
)

func TestRuntimeNamespaceCannotBecomeRAEOwned(t *testing.T) {
	m := &Model{Layers: []Layer{{Name: "adapter"}}}
	p := ConsumerPackage{
		Owner: "rae", Path: "runtime/httpapi", Layer: "adapter",
		Symbols: []string{"New"}, Issues: []int{1797}, Consumers: []string{"runtime"},
		Declarations:       "implementations/architecture-api/planned/rae/httpapi.go.txt",
		DeclarationsSHA256: strings.Repeat("a", 64),
	}
	var findings []string
	m.checkConsumerPackages(&ConsumerAPI{Packages: []ConsumerPackage{p}},
		map[string]ConsumerModule{"rae": {Owner: "rae"}},
		func(location, problem string) { findings = append(findings, location+": "+problem) })
	if len(findings) != 1 || !strings.Contains(findings[0], "belong to a runtime") {
		t.Fatalf("RAE-owned runtime path findings = %v, want the ownership refusal", findings)
	}
}

// The public runtime packages keep their current layers until they leave this repository.
func TestRuntimePackagesKeepTheirLayers(t *testing.T) {
	m := &Model{ConsumerAPI: &ConsumerAPI{}}
	layers := []string{"base", "adapter", "runtime", "command", "contract"}
	for name, want := range map[string]string{
		"runtime/httpapi": "adapter", "runtime/command": "adapter", "runtime/release": "base",
		"runtime/control": "runtime", "runtime/provider/providertest": "runtime",
	} {
		for _, layer := range layers {
			pkg := Package{Dir: consumerProductDir + "/" + name, Layer: layer}
			if got := m.consumerLocation(pkg); got != (layer == want) {
				t.Errorf("%s in layer %s: permitted=%t", name, layer, got)
			}
			if !m.runtimeOwned(pkg.Dir) {
				t.Errorf("%s is not runtime code", name)
			}
		}
	}
	for dir, want := range map[string]bool{"cmd/raes": true, "cmd/raes-mcp": false, "contract/runtime": false, "runtimes": false} {
		if got := m.runtimeOwned(consumerProductDir + "/" + dir); got != want {
			t.Errorf("runtimeOwned(%s) = %t", dir, got)
		}
	}
}
