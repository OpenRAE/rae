package arch

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	consumerRAE        = "rae"
	consumerRuntime    = "runtime"
	consumerProductDir = "implementations/go"
)

func (m *Model) checkConsumerAPI() []Finding {
	a := m.ConsumerAPI
	if a == nil {
		if slices.ContainsFunc(m.Modules, func(v Module) bool { return v.Dir == consumerProductDir }) {
			return []Finding{{Rule: ruleConsumer, Location: "consumer_api", Problem: "consumer API: the product module requires its public consumer plan.", Fix: "restore the source-bound consumer_api declaration."}}
		}
		return nil // Models without a consumer plan retain their existing checks.
	}
	var findings []Finding
	report := func(location, problem string) {
		findings = append(findings, Finding{Rule: ruleConsumer, Location: location,
			Problem: "consumer API: " + problem, Fix: "correct the public owner, path or dependency in consumer_api and review its design."})
	}
	if !documentPath(a.Design) || m.Sources[a.Design] == "" {
		report(a.Design, "the consumer design needs a safe, source-bound documentation path.")
	}
	modules := m.checkConsumerModules(a, report)
	packages := m.checkConsumerPackages(a, modules, report)
	m.checkConsumerEdges(a.Packages, packages, report)
	graph := &Model{}
	for _, p := range a.Packages {
		graph.Packages = append(graph.Packages, Package{Dir: p.Owner + ":" + p.Path, Imports: p.Uses})
	}
	for _, f := range graph.checkPackageCycles() {
		report(f.Location, "consumer dependency cycle: "+f.Problem)
	}
	checkConsumerCommands(a.Commands, packages, report)
	return append(findings, m.checkConsumerImports(a)...)
}

// consumerLocation reports whether pkg is at a permitted public path of its layer
// in the product module: a planned consumer package or a public runtime package.
func (m *Model) consumerLocation(pkg Package) bool {
	if m.ConsumerAPI == nil {
		return false
	}
	name := strings.TrimPrefix(pkg.Dir, consumerProductDir+"/")
	if publicRuntime(pkg.Dir) {
		return pkg.Layer == publicRuntimeLayer(name)
	}
	return slices.ContainsFunc(m.ConsumerAPI.Packages, func(p ConsumerPackage) bool {
		return p.Layer == pkg.Layer && p.Path == name
	})
}

// publicRuntime reports whether dir is a public runtime package path of the product module.
func publicRuntime(dir string) bool {
	return within(dir, consumerProductDir+"/runtime")
}

// publicRuntimeLayer returns the layer of a public runtime package path.
func publicRuntimeLayer(name string) string {
	switch name {
	case "runtime/httpapi", "runtime/command":
		return "adapter"
	case "runtime/release":
		return "base"
	}
	return consumerRuntime
}

// runtimeOwned reports whether dir is runtime code or the runtime entrypoint.
// The combined checkout holds this code until the cutover removes it.
func (m *Model) runtimeOwned(dir string) bool {
	pkg, _ := m.pkg(dir)
	return pkg.Layer == consumerRuntime || publicRuntime(dir) || dir == consumerProductDir+"/cmd/raes"
}

// boundary records the implemented SDL packages and entrypoints that may not
// reach runtime code.
type boundary struct {
	model    *Model
	packages map[string]bool // Directories of the consumer packages.
	roots    map[string]bool // Directories of the consumer packages and command entrypoints.
}

func (m *Model) boundary(a *ConsumerAPI) boundary {
	b := boundary{model: m, packages: map[string]bool{}, roots: map[string]bool{}}
	for _, p := range a.Packages {
		b.packages[consumerProductDir+"/"+p.Path] = true
		b.roots[consumerProductDir+"/"+p.Path] = true
	}
	for _, command := range a.Commands {
		b.roots[consumerProductDir+"/"+command.EntryPoint] = true
	}
	return b
}

// problem describes why the package in from may not import dir across the
// repository boundary, with its fix, or returns "".
func (b boundary) problem(from, dir string) (problem, fix string) {
	if b.roots[from] {
		if b.model.runtimeOwned(dir) {
			return "the RAE package imports runtime package " + dir + ".", "remove the reverse dependency; runtime imports RAE, never the opposite."
		}
		if reached := b.reachedRuntime(dir); reached != "" {
			return "the RAE package reaches runtime package " + reached + " through " + dir + ".", "remove the reverse dependency; runtime imports RAE, never the opposite."
		}
	}
	if b.model.runtimeOwned(from) && !b.model.runtimeOwned(dir) && !b.packages[dir] {
		return "runtime code imports " + dir + ", which is not an implemented public RAE consumer package.", "import the public RAE consumer package, or plan it in consumer_api first."
	}
	return "", ""
}

// reachedRuntime returns a runtime-owned package that dir imports directly or
// transitively in the model, or "".
func (b boundary) reachedRuntime(dir string) string {
	seen := map[string]bool{dir: true}
	queue := []string{dir}
	for len(queue) > 0 {
		pkg, _ := b.model.pkg(queue[0])
		queue = queue[1:]
		for _, dep := range pkg.Imports {
			if b.model.runtimeOwned(dep) {
				return dep
			}
			if !seen[dep] {
				seen[dep] = true
				queue = append(queue, dep)
			}
		}
	}
	return ""
}

// checkConsumerImports keeps the implemented packages and entrypoints on the
// repository boundary. A RAE package or entrypoint never reaches runtime code.
// Runtime code reaches the other layers only through implemented public RAE
// consumer packages, because Go rejects its internal imports after extraction.
func (m *Model) checkConsumerImports(a *ConsumerAPI) []Finding {
	b := m.boundary(a)
	var findings []Finding
	for _, pkg := range m.Packages {
		if (b.packages[pkg.Dir] || publicRuntime(pkg.Dir)) && !pkg.Public {
			findings = append(findings, Finding{Rule: ruleConsumer, Location: pkg.Dir, Problem: "consumer API: an implemented consumer package must be public to other layers.", Fix: "set public for the package through the design step."})
		}
		for _, dep := range pkg.Imports {
			if problem, fix := b.problem(pkg.Dir, dep); problem != "" {
				findings = append(findings, Finding{Rule: ruleConsumer, Location: pkg.Dir, Problem: "consumer API: " + problem, Fix: fix})
			}
		}
	}
	return findings
}

// checkConsumerTestImports applies the repository boundary to the imports of
// test files, which move with their package at the extraction.
func (m *Model) checkConsumerTestImports(code Code) []Finding {
	if m.ConsumerAPI == nil {
		return nil
	}
	b := m.boundary(m.ConsumerAPI)
	var findings []Finding
	for _, pkg := range m.Packages {
		for _, dep := range code.Packages[pkg.Dir].Test {
			if problem, fix := b.problem(pkg.Dir, dep); problem != "" {
				findings = append(findings, Finding{Rule: ruleConsumer, Location: pkg.Dir, Problem: "consumer API: a test file: " + problem, Fix: fix})
			}
		}
	}
	return findings
}

func consumerPublicPath(name string) bool {
	if !isRepoDir(name) {
		return false
	}
	for segment := range strings.SplitSeq(name, "/") {
		if !token.IsIdentifier(segment) || segment == "internal" || segment == "cmd" {
			return false
		}
	}
	return true
}

func (m *Model) checkConsumerCommitment(p ConsumerPackage, report func(string, string)) {
	id := p.Owner + ":" + p.Path
	if p.Existing == "" && p.Declarations == "" {
		report(id, "a new consumer API needs exact Go declarations.")
	}
	if len(p.Symbols) == 0 || len(p.Issues) == 0 || len(p.Consumers) == 0 {
		report(id, "consumer packages need public identifiers, delivery issues and named consumers.")
	}
	checkConsumerSymbols(id, p.Symbols, report)
	for _, issue := range p.Issues {
		if issue <= 0 {
			report(id, "consumer delivery issues must be positive issue numbers.")
		}
	}
	for _, consumer := range p.Consumers {
		if !slices.Contains([]string{"environment-packs", "lilrae", "coldlight", consumerRuntime}, consumer) {
			report(id, "unknown consumer "+consumer+".")
		}
	}
	if p.Existing != "" {
		source, ok := m.pkg(p.Existing)
		if !ok || p.Owner != consumerRAE || !slices.Contains(p.Issues, 1892) || p.Existing != consumerProductDir+"/"+p.Path || source.Layer != p.Layer || p.ExistingAPISHA256 != consumerAPIDigest(source) {
			report(id, "a consumer relocation must name the RAE package at its public path, its current API digest and delivery issue 1892.")
		}
	}
}

func checkConsumerCommands(commands []ConsumerCommand, packages map[string]ConsumerPackage, report func(string, string)) {
	const executable = "raes-mcp"
	if len(commands) != 1 {
		report(executable, "declare the consumer executable "+executable+" exactly once.")
	}
	for _, command := range commands {
		if command.Name != executable || command.Owner != consumerRAE || command.EntryPoint != "cmd/"+executable {
			report(command.Name, "the only consumer executable is "+executable+", which RAE publishes from its cmd entrypoint.")
		}
		if len(command.Uses) == 0 {
			report(command.Name, "the consumer command must name its public composition dependencies.")
		}
		for _, dep := range command.Uses {
			if _, ok := packages[dep]; !ok {
				report(command.Name, "consumer command dependency "+dep+" is unresolved.")
			}
		}
	}
}

func (m *Model) checkConsumerModules(a *ConsumerAPI, report func(string, string)) map[string]ConsumerModule {
	modules := map[string]ConsumerModule{}
	for _, module := range a.Modules {
		modules[module.Owner] = module
		if problem := m.consumerModuleProblem(module); problem != "" {
			report(module.Owner, problem)
		}
	}
	if len(a.Modules) != 1 {
		report("modules", "declare the RAE consumer module exactly once.")
	}
	return modules
}

func consumerAPIDigest(pkg Package) string {
	content, err := json.Marshal(pkg.API)
	if err != nil {
		panic(err)
	}
	return contentDigest(content)
}

func (m *Model) checkConsumerPackages(a *ConsumerAPI, modules map[string]ConsumerModule, report func(string, string)) map[string]ConsumerPackage {
	packages := map[string]ConsumerPackage{}
	for _, p := range a.Packages {
		id := p.Owner + ":" + p.Path
		if _, duplicate := packages[id]; duplicate {
			report(id, "duplicate consumer package.")
		}
		packages[id] = p
		if _, ok := modules[p.Owner]; !ok || !consumerPublicPath(p.Path) || m.layer(p.Layer).Name == "" {
			report(id, "a consumer package needs a declared owner, layer and public Go path without internal or cmd.")
		}
		if p.Layer == consumerRuntime || publicRuntime(consumerProductDir+"/"+p.Path) {
			report(id, "execution packages and runtime paths belong to a runtime, not to the SDL consumer API.")
		}
		m.checkConsumerCommitment(p, report)
	}
	return packages
}

func (m *Model) checkConsumerEdges(planned []ConsumerPackage, packages map[string]ConsumerPackage, report func(string, string)) {
	for _, p := range planned {
		id := p.Owner + ":" + p.Path
		for _, dep := range p.Uses {
			target, ok := packages[dep]
			if !ok || dep == id {
				report(id, "consumer dependency "+dep+" is unresolved or self-referential.")
				continue
			}
			if p.Layer != target.Layer && !slices.Contains(m.layer(p.Layer).Uses, target.Layer) {
				report(id, "consumer dependency "+dep+" violates the layer direction.")
			}
		}
	}
}

func checkConsumerSymbols(id string, symbols []string, report func(string, string)) {
	seen := map[string]bool{}
	for _, symbol := range symbols {
		if seen[symbol] {
			report(id, "duplicate consumer public identifier.")
		}
		seen[symbol] = true
		parts := strings.Split(symbol, ".")
		if len(parts) > 2 {
			report(id, "a consumer identifier must name an exported object or method.")
		}
		for _, part := range parts {
			if !token.IsIdentifier(part) || !token.IsExported(part) {
				report(id, "a consumer identifier must be exported.")
			}
		}
	}
}

func (m *Model) consumerModuleProblem(module ConsumerModule) string {
	if module.Owner != consumerRAE || module.Repository != "OpenRAE/sdl" || module.Module != "github.com/OpenRAE/rae/implementations/go" || !slices.ContainsFunc(m.Modules, func(v Module) bool { return v.Dir == consumerProductDir && v.Path == module.Module }) {
		return "the canonical consumer module must retain the existing RAE product module in OpenRAE/sdl."
	}
	return ""
}

// checkSDLInventory reads all product source, including ignored directories and
// files with build constraints. The combined runtime and migration code stays
// active until cutover, but retained source cannot depend on it.
func (m *Model) checkSDLInventory(repo fs.FS) error {
	b := m.boundary(m.ConsumerAPI)
	return fs.WalkDir(repo, consumerProductDir, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || (entry.Name() != goModName && !strings.HasSuffix(name, ".go")) {
			return nil
		}
		return b.checkSDLInventoryFile(repo, name, entry)
	})
}

func sdlInventoryRefusal(name, reason string) error {
	return fmt.Errorf("ARCH-015 %s: SDL inventory: %s", name, reason)
}

func checkSDLInventoryModule(repo fs.FS, name string) error {
	dir := path.Dir(name)
	if dir != consumerProductDir && dir != consumerProductDir+"/testdata/consumer" {
		return sdlInventoryRefusal(name, "undeclared module")
	}
	module, err := readModFile(repo, name)
	if err != nil {
		return err
	}
	want := "github.com/OpenRAE/rae/implementations/go"
	if dir != consumerProductDir {
		want = "example.com/raeconsumer"
	}
	if module.Module.Mod.Path != want || len(module.Replace) != 0 {
		return sdlInventoryRefusal(name, "module identity or replacement differs")
	}
	return nil
}

func (b boundary) checkSDLInventoryFile(repo fs.FS, name string, entry fs.DirEntry) error {
	if !entry.Type().IsRegular() {
		return sdlInventoryRefusal(name, "source must be a regular file")
	}
	if entry.Name() == goModName {
		return checkSDLInventoryModule(repo, name)
	}
	dir := path.Dir(name)
	pkg, declared := b.model.pkg(dir)
	// The consumer module and the transferred console worker are existing test inputs.
	consumer := dir == consumerProductDir+"/testdata/consumer"
	if !declared && !b.packages[dir] && !consumer && name != consumerProductDir+"/internal/testdata/consoleworker/main.go" {
		return sdlInventoryRefusal(name, "undeclared source package")
	}
	if b.model.runtimeOwned(dir) || pkg.Layer == "parity" || name == consumerProductDir+"/internal/testdata/consoleworker/main.go" {
		return nil
	}
	content, err := fs.ReadFile(repo, name)
	if err != nil {
		return err
	}
	file, err := parser.ParseFile(token.NewFileSet(), name, content, parser.ImportsOnly)
	if err != nil {
		return err
	}
	for _, spec := range file.Imports {
		imported, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return err
		}
		if err := b.checkSDLInventoryImport(name, pkg.Layer, imported); err != nil {
			return err
		}
	}
	return nil
}

// checkSDLInventoryImport admits the standard library, the external paths that
// the layer declares and the retained first-party packages.
func (b boundary) checkSDLInventoryImport(name, layer, imported string) error {
	target, local := b.model.dirOf(imported)
	if !local {
		declared := func(external External) bool { return within(imported, external.Path) }
		if !isStandard(imported) && !slices.ContainsFunc(b.model.layer(layer).External, declared) {
			return sdlInventoryRefusal(name, "undeclared external import "+imported)
		}
		return nil
	}
	dependency, known := b.model.pkg(target)
	if b.model.runtimeOwned(target) || dependency.Layer == "parity" || (!known && !b.packages[target]) {
		return sdlInventoryRefusal(name, "runtime or undeclared import "+imported)
	}
	return nil
}
