package arch

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func sdlInventoryFixture(t *testing.T) (*Model, string) {
	t.Helper()
	m := validModel()
	m.Modules = append(m.Modules, Module{Dir: consumerProductDir, Path: "github.com/OpenRAE/rae/implementations/go"})
	m.Layers = append(m.Layers, Layer{Name: "runtime", Dir: consumerProductDir + "/runtime", Doc: "execution"}, Layer{Name: "helper", Dir: consumerProductDir + "/internal/helper", Doc: "test helper", External: []External{{Path: "example.org/library", Reason: "the library"}}})
	for _, pkg := range []Package{
		{Dir: consumerProductDir + "/runtime/control", Layer: "runtime", Doc: "execution", Public: true},
		{Dir: consumerProductDir + "/internal/helper", Layer: "helper", Doc: "test helper"},
	} {
		pkg.Design = "docs/design.md"
		pkg.API = map[string][]string{"linux": {}}
		m.Packages = append(m.Packages, pkg)
	}
	m.Sources = map[string]string{"docs/design.md": "bound"}
	m.ConsumerAPI = &ConsumerAPI{
		Design: "docs/design.md",
		Modules: []ConsumerModule{
			{Owner: consumerRAE, Repository: "OpenRAE/sdl", Module: "github.com/OpenRAE/rae/implementations/go"},
		},
		Packages: []ConsumerPackage{{Owner: consumerRAE, Path: "example", Layer: "base", Symbols: []string{"Value"}, Issues: []int{1896}, Consumers: []string{consumerRuntime}, Declarations: "implementations/architecture-api/planned/rae/example.go.txt"}},
		Commands: []ConsumerCommand{
			{Name: "raes-mcp", Owner: consumerRAE, EntryPoint: "cmd/raes-mcp", Uses: []string{"rae:example"}},
		},
	}
	source := "package example; type Value struct{}"
	m.ConsumerAPI.Packages[0].DeclarationsSHA256 = contentDigest([]byte(source))
	root := writeTree(t, map[string]string{
		consumerProductDir + "/go.mod":         "module github.com/OpenRAE/rae/implementations/go\n\ngo 1.27.5\n",
		m.ConsumerAPI.Packages[0].Declarations: source,
	})
	return m, root
}

func TestSDLInventory(t *testing.T) {
	for _, tc := range sdlInventoryCases() {
		t.Run(tc.name, func(t *testing.T) { checkSDLInventoryCase(t, tc) })
	}
}

// The runtime repository owns these transferred roots. Their last comparison in
// this repository was before #1804 removed them.
func TestTransferredRuntimeSourceStaysRemoved(t *testing.T) {
	for _, root := range []string{"runtime", "internal/runtime", "internal/parity", "internal/testdata/consoleworker", "cmd/raes"} {
		if names := extractionGit(t, "ls-files", "--cached", "--others", "--exclude-standard", "--", consumerProductDir+"/"+root); len(names) != 0 {
			t.Errorf("%s has source that left the SDL module: %s", root, names)
		}
	}
	for _, pkg := range consumerModel(t).Packages {
		if slices.Contains([]string{"runtime", "parity"}, pkg.Layer) {
			t.Errorf("%s has the removed layer %s", pkg.Dir, pkg.Layer)
		}
	}
}

type sdlInventoryCase struct {
	name, path, source string
	valid              bool
}

func sdlInventoryCases() []sdlInventoryCase {
	return []sdlInventoryCase{
		{"empty declared module", "", "", true},
		{"portable runtime vocabulary", "contract/runtime/value.go", "package runtime; import _ \"runtime\"", true},
		{"direct runtime import", "example/value.go", "package example; import _ \"github.com/OpenRAE/rae/implementations/go/runtime/control\"", false},
		{"runtime module import", "example/value.go", "package example; import _ \"github.com/OpenRAE/runtime/implementations/go/runtime/control\"", false},
		{"other runtime import", "example/value.go", "package example; import _ \"example.org/other/runtime\"", false},
		{"undeclared test import", "example/value_test.go", "package example; import _ \"example.org/other/runtime\"", false},
		{"undeclared tagged import", "example/tagged.go", "//go:build hidden\n\npackage example; import _ \"example.org/other/runtime\"", false},
		{"declared library prefix", "internal/helper/value.go", "package helper; import _ \"example.org/library2\"", false},
		{"declared library", "internal/helper/value.go", "package helper; import _ \"example.org/library/sub\"", true},
		{"consumer module import", "testdata/consumer/value.go", "package consumer; import _ \"example.org/library\"", false},
		{"transitive runtime import", "example/value.go", "package example; import _ \"github.com/OpenRAE/rae/implementations/go/internal/helper\"", false},
		{"test runtime import", "example/value_test.go", "package example; import _ \"github.com/OpenRAE/rae/implementations/go/runtime/control\"", false},
		{"tagged runtime import", "example/tagged.go", "//go:build hidden\n\npackage example; import _ \"github.com/OpenRAE/rae/implementations/go/runtime/control\"", false},
		{"hidden helper", ".hidden/main.go", "package main", false},
		{"test data helper", "testdata/helper/main.go", "package main", false},
		{"hidden module", ".hidden/go.mod", "module example.com/hidden", false},
		{"nested module", "example/nested/go.mod", "module example.com/hidden", false},
		{"consumer module", "testdata/consumer/go.mod", "module example.com/raeconsumer", true},
	}
}

func checkSDLInventoryCase(t *testing.T, tc sdlInventoryCase) {
	t.Helper()
	m, root := sdlInventoryFixture(t)
	name := "implementations/architecture-api/planned/rae/runtime.go.txt"
	declaration := []byte("package runtime; type Value struct{}")
	if err := os.WriteFile(filepath.Join(root, name), declaration, 0o600); err != nil {
		t.Fatal(err)
	}
	m.ConsumerAPI.Packages = append(m.ConsumerAPI.Packages, ConsumerPackage{Owner: consumerRAE, Path: "contract/runtime", Layer: "base", Symbols: []string{"Value"}, Issues: []int{1896}, Consumers: []string{consumerRuntime}, Declarations: name, DeclarationsSHA256: contentDigest(declaration)})
	if tc.path != "" {
		writeSDLInventorySource(t, root, tc.path, tc.source)
	}
	if tc.name == "transitive runtime import" {
		writeSDLInventorySource(t, root, "internal/helper/helper.go", "package helper; import _ \"github.com/OpenRAE/rae/implementations/go/runtime/control\"")
	}

	err := m.CheckConsumerTypes(t.Context(), root)
	if tc.valid {
		if err != nil {
			t.Fatal(err)
		}
	} else if err == nil || !strings.Contains(err.Error(), "SDL inventory") {
		t.Errorf("inventory check = %v; want an SDL inventory refusal", err)
	}
}

func writeSDLInventorySource(t *testing.T, root, relative, source string) {
	t.Helper()
	name := filepath.Join(root, consumerProductDir, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
}
