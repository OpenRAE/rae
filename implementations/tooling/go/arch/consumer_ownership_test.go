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
		Declarations:       "implementations/architecture-api/planned/runtime/runtime/httpapi.go.txt",
		DeclarationsSHA256: strings.Repeat("a", 64),
	}
	var findings []string
	m.checkConsumerPackages(&ConsumerAPI{Packages: []ConsumerPackage{p}},
		map[string]ConsumerModule{"rae": {Owner: "rae"}},
		func(location, problem string) { findings = append(findings, location+": "+problem) })
	if len(findings) != 1 || !strings.Contains(findings[0], "belong to runtime") {
		t.Fatalf("RAE-owned runtime path findings = %v, want the ownership refusal", findings)
	}
}
