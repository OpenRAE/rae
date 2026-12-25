package arch

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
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

const completedExtractionRevision = "67d84de8d17366c0b25d124ef85662d6ccd7f2bf"
const completedExtractionSHA256 = "b8ad668e330a015972d3e071209ed150faaaf1b7c23dca04b6242a4237156ff0"

// The completed record selects these mixed migration files. All other transfer
// paths follow the architecture owners and the original ownership inventory.
const transferredParityFiles = `adapter_operations.go
adapter_vocabulary.go
cli_description.go
cli_description_test.go
compare.go
console_binary.go
console_transport_test.go
console_worker.go
console_worker_test.go
corpus_fixture_test.go
corpus_test.go
coverage.go
http_adapter_test.go
http_audience_test.go
http_configuration_test.go
http_description.go
http_execution_state_test.go
http_plan_authority_test.go
http_trace.go
http_trace_comparison.go
http_trace_comparison_test.go
inventory.go
machine.go
main_test.go
parity.go
participant_http.go
participant_http_comparison.go
participant_http_test.go
participant_http_units_test.go
public_guide_test.go
publication_comparison.go
runner-inventory.json
runners.go
runtime_http_registry.go
storage.go
store_operations.go
store_operations_test.go`

func transferredPath(m *Model, inventory extractionInventory, name string) bool {
	if within(name, consumerProductDir+"/internal/parity") {
		return slices.Contains(strings.Fields(transferredParityFiles), strings.TrimPrefix(name, consumerProductDir+"/internal/parity/"))
	}
	if name == consumerProductDir+"/internal/testdata/consoleworker/main.go" {
		return true
	}
	if slices.Contains([]string{"docs/public/api/http.md", "docs/public/api/runtime.md", "docs/public/guides/assigned-trials.md"}, name) {
		return true
	}
	if within(name, consumerProductDir+"/runtime/conformance/testdata") && slices.Contains([]string{"reference_execution.py", "reference_materialization_live.py", "reference_mixed.py", "reference_mixed_control.py", "reference_modular.py", "reference_opacity.py", "reference_policy.py", "reference_realization_live.py", "reference_temporal.py"}, strings.TrimPrefix(name, consumerProductDir+"/runtime/conformance/testdata/")) {
		return false
	}
	return transferredModelPath(m, inventory, name)
}

func transferredModelPath(m *Model, inventory extractionInventory, name string) bool {
	if within(name, consumerProductDir+"/runtime") {
		return true
	}
	for _, pkg := range m.Packages {
		if m.runtimeOwned(pkg.Dir) && within(name, pkg.Dir) {
			return true
		}
	}
	for _, rule := range inventory.Rules {
		if rule.Owner == consumerRuntime && rule.Disposition == "moved" && within(name, rule.OldPrefix) {
			return true
		}
	}
	return false
}

func transferredTests(t *testing.T, name string, content []byte) []string {
	t.Helper()
	if !strings.HasSuffix(name, "_test.go") {
		return nil
	}
	file, err := parser.ParseFile(token.NewFileSet(), name, content, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, declaration := range file.Decls {
		fn, ok := declaration.(*ast.FuncDecl)
		if ok && fn.Recv == nil && (strings.HasPrefix(fn.Name.Name, "Test") || strings.HasPrefix(fn.Name.Name, "Fuzz")) {
			names = append(names, fn.Name.Name)
		}
	}
	return names
}

func TestSDLTransferDelta(t *testing.T) {
	m := consumerModel(t)
	inventory := loadExtractionInventory(t)
	selected, expected, tests := expectedSDLTransfer(t, m, inventory)
	if len(expected) != 752 || contentDigest(selected) != "68990ab4d483439867ce890a01a78b835de99f3db8db282e22169c6f5826443c" {
		t.Fatalf("completed transfer set differs from %s: %d paths, %s", completedExtractionSHA256, len(expected), contentDigest(selected))
	}
	if contentDigest([]byte(tests.String())) != "2315182fe99e22fb73aea59453e0e7f6137369cdcc68d49c37672f2bbc910697" {
		t.Fatal("completed named test inventory differs")
	}
	// Check both membership directions, including working files and new files.
	actual := actualSDLTransfer(t, m, inventory)
	if problems := transferProblems(expected, actual, approvedTransferDelta()); len(problems) != 0 {
		t.Fatal(strings.Join(problems, "\n"))
	}
}

// transferProblems compares the transferred records with the current records and the approved changes.
func transferProblems(expected, actual map[string]string, approved map[string][2]string) []string {
	problems := []string{}
	for name, blobs := range approved {
		before := fmt.Sprintf("100644 blob %s\t%s", blobs[0], name)
		after := fmt.Sprintf("100644 blob %s\t%s", blobs[1], name)
		if expected[name] != before || actual[name] != after || before == after {
			problems = append(problems, "stale transfer exception: "+name)
		}
	}
	for name, want := range expected {
		if _, ok := approved[name]; !ok && actual[name] != want {
			problems = append(problems, fmt.Sprintf("unrecorded transfer delta: %s: got %s, want %s", name, actual[name], want))
		}
	}
	for name := range actual {
		if _, ok := expected[name]; !ok {
			problems = append(problems, "unrecorded transfer addition: "+name)
		}
	}
	return problems
}

func TestSDLTransferDeltaRefusesDrift(t *testing.T) {
	record := func(mode, blob, name string) string { return mode + " blob " + blob + "\t" + name }
	for name, change := range map[string]func(actual map[string]string, approved map[string][2]string){
		"approved": nil,
		"changed blob": func(actual map[string]string, _ map[string][2]string) {
			actual["kept.go"] = record("100644", "c", "kept.go")
		},
		"changed mode": func(actual map[string]string, _ map[string][2]string) {
			actual["kept.go"] = record("100755", "a", "kept.go")
		},
		"deleted test": func(actual map[string]string, _ map[string][2]string) { delete(actual, "kept.go") },
		"added file": func(actual map[string]string, _ map[string][2]string) {
			actual["new.go"] = record("100644", "a", "new.go")
		},
		"reverted change": func(actual map[string]string, _ map[string][2]string) {
			actual["edited.go"] = record("100644", "a", "edited.go")
		},
		"further change": func(actual map[string]string, _ map[string][2]string) {
			actual["edited.go"] = record("100644", "c", "edited.go")
		},
		"stale exception":  func(_ map[string]string, approved map[string][2]string) { approved["kept.go"] = [2]string{"a", "b"} },
		"absent exception": func(_ map[string]string, approved map[string][2]string) { delete(approved, "edited.go") },
	} {
		t.Run(name, func(t *testing.T) {
			expected := map[string]string{"kept.go": record("100644", "a", "kept.go"), "edited.go": record("100644", "a", "edited.go")}
			actual := map[string]string{"kept.go": expected["kept.go"], "edited.go": record("100644", "b", "edited.go")}
			approved := map[string][2]string{"edited.go": {"a", "b"}}
			if change != nil {
				change(actual, approved)
			}
			if problems := transferProblems(expected, actual, approved); (len(problems) == 0) != (change == nil) {
				t.Fatalf("transfer check: %v", problems)
			}
		})
	}
}

// These SDL edits are absent from the completed extraction. The #1897 change inventory records
// the edits until that issue. #1804 adds the parity edits that give each recorded key a runner.
func approvedTransferDelta() map[string][2]string {
	return map[string][2]string{
		"docs/migration/runtime-lifetime.md":                                        {"74aade0052d4465281ba1d4caea62fec7e332cd2", "c0afa2934f0897999e118b84c088fb886878b13c"},
		"docs/public/api/http.md":                                                   {"ce8a2d8d2806a99b4021362ae3ec353782d40062", "64cef24ce642a4d2d395e5970312f1205858c30e"},
		"docs/public/api/runtime.md":                                                {"37b9dd447e4b2ebf4798682468bb621ec9df41b1", "9a20ff405f7be48b95b29de5cd24ce594812881d"},
		"docs/public/guides/assigned-trials.md":                                     {"16765ee111fa3d5788c4b80f9bb517eee2eb4734", "ffefb5a303d9599f3f0dd589194cf94731711748"},
		"docs/public/guides/control-plane.md":                                       {"5e52f6f2847e89645ce86aea080d5eed2932753e", "e17300fd6d550ef762e5023a11ee8484bf3c7491"},
		"docs/public/guides/external-injects.md":                                    {"2e2892a5cc99170313fdbb2fec464d54580b93a4", "7342ccbfc4b727e28be4c8717c3edfb892754115"},
		"docs/public/guides/supervised-execution.md":                                {"d88f70bd01591d8fc2a3b15354b2eafea9da7dcd", "79fec04e8b6affd0cfe2de941ca89703e00269b3"},
		"implementations/go/internal/parity/adapter_operations.go":                  {"518387392aadd8a03e2ccac69bf27af49784ab04", "5c87af65401a9f546fdcf242a5fd8c7f5f04786f"},
		"implementations/go/internal/parity/corpus_test.go":                         {"f64e4c72af6784674d7caa5be7ab3cc513694840", "7963b8cf44123ed54727fc900614d9119d21729a"},
		"implementations/go/internal/parity/coverage.go":                            {"e20e1b6edd6b776fb4911bc293aacd801c98a3f7", "cd0b79bdefdaa69d01193ff6169eb75f14448b28"},
		"implementations/go/internal/parity/parity.go":                              {"2155512c8c3f198bea1416c718612449b29ea233", "5ab7b4d8b556f1930a4abfe52ca389b9231f5e6a"},
		"implementations/go/internal/parity/participant_http.go":                    {"63cd64206606ad8f62ec563fcd7bd5a6128e3f70", "b3dcf2d7460286e1b3eb2e7f730a9563daaf2f3e"},
		"implementations/go/internal/parity/runner-inventory.json":                  {"3263ada1d3b44de0d884cbd6c32588185775272f", "54eef106c32a2ac6f0df4733dda5abbf6adf58bc"},
		"implementations/go/internal/parity/runners.go":                             {"04d4f3d81df302c41f7d47e3fe8cdb9af80196c0", "56b83cb88266a53c210ffafb8aba816855f8f826"},
		"implementations/go/runtime/command/command.go":                             {"7ea342ba0b80fdb64961650be26698010f48e3d9", "34dc4e7a79fe294850b3e514baa81927a54201f9"},
		"implementations/go/runtime/conformance/target_test.go":                     {"6f50b998c654c6d914fceeccaad39f3c9d30cc6d", "52bd2bc78fd2361d1ad31cc30459f423318201e0"},
		"implementations/go/runtime/control/inject_delivery_runtime_test.go":        {"362c3912cc6a10dc5c6beae10864cf235b0dcdf2", "327f4811ca9d1ba33f70d0028996f677949fcd5b"},
		"implementations/go/runtime/experiment/assignment_test.go":                  {"460dfa97df8f4ffffdb70404f85c6b647bd61e5b", "1b5ccb6fcb7d2cfa1103b85ac2b93ef9d50201e7"},
		"implementations/go/runtime/experiment/experiment_terms.go":                 {"73d4ad7ef9511aa2831dbf9ac8ef2de742fc3d32", "9dcd12c1e9adc930894d89a109b6c506c5d56775"},
		"implementations/go/runtime/experiment/fixtures_test.go":                    {"e35af0684c1642abb46f8248fa4a0ee7f23a0f6b", "292f94ce94a3d5dc3c6e1f2241c034023df8bdef"},
		"implementations/go/runtime/experiment/record_authority_boundaries_test.go": {"f3fbb31b7b639e6b669aa36426399638d4a66d8d", "d956c5055d787c7739a2e6cb72167b1b29be579a"},
		"implementations/go/runtime/experiment/record_validation.go":                {"d47c03c5245203b4cde928cb2c7910cbf16222da", "c9874b21dcbfa4f4dab75ecd406f1e2fd294fc3f"},
		"implementations/go/runtime/httpapi/openapi.json":                           {"f8c753959ad32e64c8a85c74dd2ebcf2c55d075d", "7d4c0d8ff39c4d14597362689fd647e8812edf96"},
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

func expectedSDLTransfer(t *testing.T, m *Model, inventory extractionInventory) ([]byte, map[string]string, *strings.Builder) {
	t.Helper()
	raw := extractionGit(t, "ls-tree", "-r", "-z", "--full-tree", completedExtractionRevision)
	var selected []byte
	expected := map[string]string{}
	var tests strings.Builder
	for record := range strings.SplitSeq(strings.TrimSuffix(string(raw), "\x00"), "\x00") {
		name := extractionPath(t, record)
		if !transferredPath(m, inventory, name) {
			continue
		}
		selected = append(selected, []byte(record+"\x00")...)
		expected[name] = record
		if strings.HasSuffix(name, "_test.go") {
			content := extractionGit(t, "show", completedExtractionRevision+":"+name)
			for _, test := range transferredTests(t, name, content) {
				fmt.Fprintf(&tests, "%s\t%s\n", name, test)
			}
		}
	}
	return selected, expected, &tests
}

func actualSDLTransfer(t *testing.T, m *Model, inventory extractionInventory) map[string]string {
	t.Helper()
	names := extractionGit(t, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", "implementations/go", "docs")
	actual := map[string]string{}
	for name := range strings.SplitSeq(strings.TrimSuffix(string(names), "\x00"), "\x00") {
		if !transferredPath(m, inventory, name) {
			continue
		}
		info, err := os.Lstat(filepath.Join(extractionRoot(t), name))
		if err != nil {
			t.Fatal(err)
		}
		if !info.Mode().IsRegular() {
			t.Fatalf("transfer source is not a regular file: %s", name)
		}
		mode := "100644"
		if info.Mode()&0o111 != 0 {
			mode = "100755"
		}
		blob := strings.TrimSpace(string(extractionGit(t, "hash-object", "--no-filters", "--", name)))
		actual[name] = fmt.Sprintf("%s blob %s\t%s", mode, blob, name)
	}
	return actual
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
