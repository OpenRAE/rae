package arch

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"golang.org/x/tools/go/packages"
)

func TestConsumerStandardPackagesPreserveDependencies(t *testing.T) {
	clock := types.NewPackage("time", "time")
	root := &packages.Package{PkgPath: "example.com/m", Types: types.NewPackage("example.com/m", "m"), Imports: map[string]*packages.Package{"time": {PkgPath: "time", Types: clock}}}
	got, err := consumerStandardPackages([]*packages.Package{root})
	if err != nil || len(got) != 1 || got["time"] != clock {
		t.Fatalf("shared dependencies = %v, %v", got, err)
	}
	root.Imports["time"].Errors = []packages.Error{{Msg: "invalid dependency"}}
	if _, err = consumerStandardPackages([]*packages.Package{root}); err == nil {
		t.Error("dependency load error was ignored")
	}
}

func TestConsumerStandardImportsReuseDeclarations(t *testing.T) {
	m, repo := typedConsumerFixture("package example; import \"io\"; type Value interface { Writer() io.Writer }")
	c := newConsumerTypes(m, repo)
	standard, err := c.standardImports()
	if err != nil || !slices.Equal(standard, []string{"io"}) {
		t.Fatalf("standard imports = %v, %v", standard, err)
	}
	// Discovery binds one parsed declaration; later checks use that exact source.
	repo[m.ConsumerAPI.Packages[0].Declarations].Data = []byte("changed after discovery")
	if err = c.checkPackages(); err != nil {
		t.Fatal(err)
	}
}

func TestConsumerStandardImportsPreservePackageValidation(t *testing.T) {
	for _, tc := range []string{"undeclared dependency", "missing file", "reused source"} {
		t.Run(tc, func(t *testing.T) {
			m, repo := typedConsumerFixture("package example; type Value struct{}")
			switch tc {
			case "undeclared dependency":
				m, repo = typedConsumerFixture("package example; import \"example.com/m/dep\"; type Value dep.Value")
				m.ConsumerAPI.Packages = append(m.ConsumerAPI.Packages, ConsumerPackage{Owner: "rae", Path: "dep"})
			case "missing file":
				delete(repo, m.ConsumerAPI.Packages[0].Declarations)
			case "reused source":
				other := m.ConsumerAPI.Packages[0]
				other.Path = "other"
				m.ConsumerAPI.Packages = append(m.ConsumerAPI.Packages, other)
			}
			if _, err := newConsumerTypes(m, repo).standardImports(); err == nil {
				t.Error("invalid declaration was accepted during import discovery")
			}
		})
	}
}

func typedConsumerFixture(source string) (*Model, fstest.MapFS) {
	name := "implementations/architecture-api/planned/rae/example.go.txt"
	m := validModel()
	m.ConsumerAPI = &ConsumerAPI{Modules: []ConsumerModule{{Owner: "rae", Module: "example.com/m"}}, Packages: []ConsumerPackage{{Owner: "rae", Path: "example", Symbols: []string{"Value"}, Declarations: name, DeclarationsSHA256: contentDigest([]byte(source))}}}
	return m, fstest.MapFS{name: &fstest.MapFile{Data: []byte(source)}}
}

func TestConsumerTypesRejectInvalidContracts(t *testing.T) {
	for _, tc := range []struct{ name, source string }{
		{"undefined field", "package example; type Value struct { Field Missing }"},
		{"undefined selector", "package example; import \"io\"; type Value struct { Field io.DoesNotExist }"},
		{"missing export", "package example; type Other struct {}"},
		{"foreign dependency", "package example; import \"example.com/foreign\"; type Value struct { Field foreign.Value }"},
		{"malformed declaration", "package example; type Value struct {"},
		{"wrong package", "package other; type Value struct {}"},
		{"variable initializer", "package example; type Value struct{}; var F = func() {}"},
		{"implementation body", "package example; type Value struct {}; func Run() {}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, repo := typedConsumerFixture(tc.source)
			if err := newConsumerTypes(m, repo).checkPackages(); err == nil {
				t.Error("invalid public Go contract was accepted")
			}
		})
	}
}

func TestConsumerTypesBindSourceAndPaths(t *testing.T) {
	for _, tc := range []string{"stale source", "unsafe path", "missing file", "large changed source"} {
		t.Run(tc, func(t *testing.T) { checkConsumerSourceCase(t, tc) })
	}

	for _, prefix := range []string{"RUNTIME/", "github.com/OpenRAE/runtime/implementations/go/", "RUNTIME2/", "RUNTIME", "github.com/OpenRAE/example/"} {
		t.Run(prefix, func(t *testing.T) {
			source := "package example; import dep \"" + prefix + "runtime/dep\"; type Value struct { Field dep.Value }"
			m, repo := typedConsumerFixture(source)
			m.ConsumerAPI.Modules = append(m.ConsumerAPI.Modules, ConsumerModule{Owner: "runtime", Repository: "OpenRAE/runtime", Module: "github.com/OpenRAE/runtime/implementations/go"})
			m.ConsumerAPI.Packages[0].Owner = "runtime"
			m.ConsumerAPI.Packages[0].Uses = []string{"runtime:runtime/dep"}
			name := "implementations/architecture-api/planned/runtime/dep.go.txt"
			declaration := []byte("package dep; type Value struct{}")
			repo[name] = &fstest.MapFile{Data: declaration}
			m.ConsumerAPI.Packages = append(m.ConsumerAPI.Packages, ConsumerPackage{Owner: "runtime", Path: "runtime/dep", Symbols: []string{"Value"}, Declarations: name, DeclarationsSHA256: contentDigest(declaration)})
			c := newConsumerTypes(m, repo)
			err := c.checkPackages()
			valid := prefix == "RUNTIME/" || prefix == "github.com/OpenRAE/runtime/implementations/go/"
			if (err == nil) != valid {
				t.Fatalf("runtime declaration check = %v, want valid=%t", err, valid)
			}
			if valid && c.checked[m.consumerImport(m.ConsumerAPI.Packages[0])].Path() != "github.com/OpenRAE/runtime/implementations/go/example" {
				t.Fatal("runtime type has a different module identity")
			}
		})
	}
}

func TestConsumerTypesResolveMethodsAndSharedTypes(t *testing.T) {
	m, repo := typedConsumerFixture("package example; import \"io\"; type Value interface { Read([]byte)(int,error); Writer()io.Writer }")
	m.ConsumerAPI.Packages[0].Symbols = []string{"Value", "Value.Read", "Value.Writer"}
	if err := newConsumerTypes(m, repo).checkPackages(); err != nil {
		t.Fatal(err)
	}
	m.ConsumerAPI.Packages[0].Symbols = []string{"Value.Absent"}
	if err := newConsumerTypes(m, repo).checkPackages(); err == nil {
		t.Error("invented method was accepted")
	}
}

func TestConsumerTypesRequireDeclaredImportClosure(t *testing.T) {
	m, repo := typedConsumerFixture("package example; import \"example.com/m/dep\"; type Value struct{ Field dep.Value }")
	name := "implementations/architecture-api/planned/rae/dep.go.txt"
	source := "package dep; type Value struct{}"
	repo[name] = &fstest.MapFile{Data: []byte(source)}
	m.ConsumerAPI.Packages = append(m.ConsumerAPI.Packages, ConsumerPackage{Owner: "rae", Path: "dep", Symbols: []string{"Value"}, Declarations: name, DeclarationsSHA256: contentDigest([]byte(source))})
	if err := newConsumerTypes(m, repo).checkPackages(); err == nil || !strings.Contains(err.Error(), "absent from uses") {
		t.Errorf("undeclared import check = %v", err)
	}
	m.ConsumerAPI.Packages[0].Uses = []string{"rae:dep"}
	if err := newConsumerTypes(m, repo).checkPackages(); err != nil {
		t.Fatal(err)
	}
}

func TestConsumerTypesRejectDivergentImplementedAPI(t *testing.T) {
	m, repo := typedConsumerFixture("package example; type Value struct { Data int }")
	c := &consumerTypes{model: m, repo: repo, checked: map[string]*types.Package{}, loading: map[string]bool{}, standard: importer.Default()}
	compiled, err := c.Import("example.com/m/example")
	if err != nil {
		t.Fatal(err)
	}
	m.Packages = append(m.Packages, Package{Dir: "m/example", API: map[string][]string{"linux": typeAPI(compiled)}})
	if err = newConsumerTypes(m, repo).checkPackages(); err != nil {
		t.Fatal(err)
	}
	p := &m.ConsumerAPI.Packages[0]
	repo[p.Declarations].Data = []byte("package example; type Value struct { Data string }")
	p.DeclarationsSHA256 = contentDigest(repo[p.Declarations].Data)
	if err = newConsumerTypes(m, repo).checkPackages(); err == nil || !strings.Contains(err.Error(), "typed consumer contract") {
		t.Errorf("changed field contract check = %v", err)
	}
}

// An existing package implements planned extensions one at a time. Each build
// configuration that implements an extension must match its declaration; the
// other extensions stay planned.
func TestConsumerTypesCompareImplementedExtensions(t *testing.T) {
	check := func(source string) *types.Package {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "legacy.go", source, 0)
		if err != nil {
			t.Fatal(err)
		}
		pkg, err := (&types.Config{Importer: importer.Default()}).Check("example.com/m/example", fset, []*ast.File{file}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return pkg
	}
	matching := check("package example; type Value struct{}; func Make(int) Value { return Value{} }")
	divergent := check("package example; type Value struct{}; func Make(string) Value { return Value{} }")
	unimplemented := check("package example; type Value struct{}")
	for _, tc := range []struct {
		name   string
		tagged *types.Package
		valid  bool
	}{
		{"matching", matching, true},
		{"unimplemented in one configuration", unimplemented, true},
		{"divergent in one configuration", divergent, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, repo := typedConsumerFixture("package example; func Make(int) Value; func Later() Value")
			m.Configurations = append(m.Configurations, Configuration{ID: "tagged", GOOS: "linux", GOARCH: "amd64", Tags: []string{"x"}})
			m.Packages = append(m.Packages, Package{Dir: "m/example", API: map[string][]string{"linux": typeAPI(matching), "tagged": typeAPI(tc.tagged)}})
			m.ConsumerAPI.Packages[0].Existing = "m/example"
			m.ConsumerAPI.Packages[0].Symbols = []string{"Value", "Make", "Later"}
			c := newConsumerTypes(m, repo)
			c.existing = map[string]*types.Package{"example.com/m/example": matching}
			err := c.checkPackages()
			if tc.valid != (err == nil) || (err != nil && !strings.Contains(err.Error(), "tagged implements Make differently")) {
				t.Errorf("checkPackages() = %v, want valid=%t", err, tc.valid)
			}
		})
	}
}

func checkConsumerSourceCase(t *testing.T, tc string) {
	t.Helper()
	m, repo := typedConsumerFixture("package example; type Value struct {}")
	p := &m.ConsumerAPI.Packages[0]
	switch tc {
	case "stale source":
		repo[p.Declarations].Data = []byte("package example; type Value struct { Changed string }")
	case "unsafe path":
		p.Declarations = "../example.go.txt"
	case "missing file":
		delete(repo, p.Declarations)
	case "large changed source":
		repo[p.Declarations].Data = []byte(strings.Repeat(" ", 65537))
	}
	if err := newConsumerTypes(m, repo).checkPackages(); err == nil {
		t.Error("unsafe or stale public declaration was accepted")
	}
}
