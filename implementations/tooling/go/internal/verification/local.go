package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/tooling/go/arch"
)

const sourceLimit = 4 * 1024 * 1024

// Terminal actions of a Go test event.
const (
	eventPass = "pass"
	eventFail = "fail"
	eventSkip = "skip"
)

type localPackage struct {
	dir   string
	files []string
}

type localRun struct {
	selection

	available bool
	packages  []localPackage
	unsafeGo  bool
}

func (r runner) localSteps() []step {
	state := new(localRun)
	return []step{
		{"change-selection", func(ctx context.Context) stageResult {
			state.selection, state.available = r.changes(ctx)
			if !state.available {
				if r.base == "" && state.base == "" {
					return skip(needCI)
				}
				return refusal(statusError, needCI, 1)
			}
			state.packages, state.unsafeGo = r.selectGo(ctx, state.changes)
			result := pass()
			result.Changes = state.changes
			return result
		}},
		{"whitespace", func(ctx context.Context) stageResult { return r.whitespace(ctx, state) }},
		{laneHygiene, func(ctx context.Context) stageResult { return r.feedbackHygiene(ctx, state) }},
		{"go-format", func(ctx context.Context) stageResult { return r.formatChanged(ctx, state) }},
		{"go-vet", func(ctx context.Context) stageResult { return r.vetChanged(ctx, state) }},
		{policyRepo, func(ctx context.Context) stageResult { return r.localPolicy(ctx, state, policyRepo) }},
		{policyRequirements, func(ctx context.Context) stageResult {
			return r.localPolicy(ctx, state, policyRequirements)
		}},
		{"selected-tests", func(ctx context.Context) stageResult { return r.testChanged(ctx, state) }},
	}
}

func (r runner) feedbackHygiene(ctx context.Context, state *localRun) stageResult {
	opts := options{root: r.dir, all: !state.available}
	if state.available {
		opts.base = state.base
	}
	checked := runHygiene(ctx, laneHygiene, opts)
	return summarizeHygiene(checked)
}

func summarizeHygiene(checked report) stageResult {
	result := pass()
	for _, stage := range checked.Stages {
		result.Findings = append(result.Findings, stage.Findings...)
		if stage.ExitCode != 0 {
			result.Status, result.ExitCode = statusFailed, 1
			result.Reason = "native hygiene or secret check failed: " + stage.Name
		}
	}
	return result
}

func (r runner) whitespace(ctx context.Context, state *localRun) stageResult {
	base := state.base
	if !state.available {
		emptyTree, result := captureCommand(command(ctx, r.dir, "git", "hash-object", "-t", "tree", "--stdin"))
		base = strings.TrimSpace(string(emptyTree))
		if result.ExitCode != 0 || !objectID(base) {
			return refusal(statusError, "tracked whitespace check could not run", 1)
		}
	}
	result := runCommand(command(ctx, r.dir, "git", "diff", "--check", "--no-ext-diff", "--no-textconv", base, "--"))
	if result.ExitCode != 0 {
		return result
	}
	for _, entry := range state.changes {
		if entry.Untracked {
			if result := r.untrackedWhitespace(ctx, entry.Path); result.ExitCode != 0 {
				return result
			}
		}
	}
	return pass()
}

func (r runner) untrackedWhitespace(ctx context.Context, name string) stageResult {
	info, err := r.root.Lstat(name)
	if err != nil {
		return refusal(statusError, "untracked path could not be inspected", 1)
	}
	if !info.Mode().IsRegular() {
		return pass()
	}
	data, result := captureCommand(command(ctx, r.dir, "git", "diff", "--no-index", "--check",
		"--no-ext-diff", "--no-textconv", "--", os.DevNull, name))
	// The no-index diff sets bit 1 whenever a new file differs from the empty input.
	if result.Status == statusFailed && result.ExitCode == 1 && len(data) == 0 {
		return pass()
	}
	return result
}

func (r runner) selectGo(ctx context.Context, changes []change) ([]localPackage, bool) {
	packages := []localPackage{}
	unsafe := false
	for _, entry := range changes {
		file := entry.Path
		if entry.Kind == "D" || !strings.HasSuffix(file, ".go") || !r.inModule(file) {
			continue
		}
		dir := path.Dir(file)
		if !packagePath(dir) {
			unsafe = true
			continue
		}
		info, err := r.root.Lstat(file)
		if err != nil || !info.Mode().IsRegular() {
			unsafe = true
			continue
		}
		index := slices.IndexFunc(packages, func(p localPackage) bool { return p.dir == dir })
		if index < 0 {
			if !r.modeledPackage(ctx, dir) {
				unsafe = true
				continue
			}
			packages = append(packages, localPackage{dir: dir, files: []string{file}})
		} else {
			packages[index].files = append(packages[index].files, file)
		}
	}
	return packages, unsafe
}

func (r runner) modeledPackage(ctx context.Context, name string) bool {
	dir := filepath.Join(r.dir, filepath.FromSlash(name))
	data, result := captureCommand(command(ctx, dir, "go", "list", "-m", "-json"))
	var actual struct {
		Path string `json:"Path"`
		Dir  string `json:"Dir"`
		Main bool   `json:"Main"`
	}
	if result.ExitCode != 0 || json.Unmarshal(data, &actual) != nil || !actual.Main {
		return false
	}
	return slices.ContainsFunc(r.model.Modules, func(module arch.Module) bool {
		expected, ok := r.moduleDir(module.Dir)
		return ok && actual.Dir == expected && actual.Path == module.Path
	})
}

func (r runner) inModule(name string) bool {
	for _, module := range r.model.Modules {
		if allowedPath(module.Dir) && strings.HasPrefix(name, module.Dir+"/") {
			return true
		}
	}
	return false
}

func packagePath(dir string) bool {
	if strings.Contains(dir, "...") {
		return false
	}
	for part := range strings.SplitSeq(dir, "/") {
		if part == "testdata" || strings.HasPrefix(part, ".") || strings.HasPrefix(part, "_") {
			return false
		}
	}
	return true
}

func localGoScope(state *localRun) (stageResult, bool) {
	switch {
	case !state.available || state.unsafeGo:
		return skip(needCI), false
	case len(state.packages) == 0:
		return skip("no directly changed Go package; CI verification required"), false
	default:
		return pass(), true
	}
}

func (r runner) formatChanged(ctx context.Context, state *localRun) stageResult {
	if result, ok := localGoScope(state); !ok {
		return result
	}
	for _, pkg := range state.packages {
		for _, file := range pkg.files {
			data, result := captureCommand(command(ctx, r.dir, "gofmt", "-l", "--", file))
			if result.ExitCode != 0 {
				return result
			}
			if len(data) != 0 {
				return refusal(statusFailed, "changed Go source needs formatting", 1)
			}
		}
	}
	return pass()
}

func (r runner) vetChanged(ctx context.Context, state *localRun) stageResult {
	if result, ok := localGoScope(state); !ok {
		return result
	}
	for _, pkg := range state.packages {
		dir := filepath.Join(r.dir, filepath.FromSlash(pkg.dir))
		if result := runCommand(command(ctx, dir, "go", "vet", ".")); result.ExitCode != 0 {
			return result
		}
	}
	return pass()
}

func (r runner) testChanged(ctx context.Context, state *localRun) stageResult {
	if !r.trusted {
		return skip("test execution requires -trusted-checkout")
	}
	if result, ok := localGoScope(state); !ok {
		return result
	}
	targets, err := r.exactTests(ctx, state.packages)
	if err != nil {
		return refusal(statusError, "changed Go tests could not be identified; CI verification required", 1)
	}
	if len(targets) == 0 {
		return skip("no directly changed Go test selected; CI verification required")
	}
	result := pass()
	for _, target := range targets {
		verdict := runExactTests(ctx, target)
		result.Tests = append(result.Tests, verdict.Tests...)
		result.SkippedTests = append(result.SkippedTests, verdict.SkippedTests...)
		if verdict.ExitCode != 0 && result.ExitCode == 0 {
			result.Status, result.ExitCode, result.Reason = verdict.Status, verdict.ExitCode, verdict.Reason
		}
	}
	if result.ExitCode == 0 && len(result.Tests) == 0 {
		result.Status, result.Reason = statusSkipped, "all selected tests reported a skip"
	}
	return result
}

type testTarget struct {
	dir   string
	names []string
}

type packageTestFiles struct {
	TestGoFiles  []string `json:"TestGoFiles"`
	XTestGoFiles []string `json:"XTestGoFiles"`
}

func (r runner) exactTests(ctx context.Context, packages []localPackage) ([]testTarget, error) {
	var targets []testTarget
	for _, pkg := range packages {
		if !slices.ContainsFunc(pkg.files, isTestFile) {
			continue
		}
		dir := filepath.Join(r.dir, filepath.FromSlash(pkg.dir))
		names, err := r.packageTests(ctx, dir, pkg.files)
		if err != nil {
			return nil, err
		}
		if len(names) != 0 {
			targets = append(targets, testTarget{dir: dir, names: names})
		}
	}
	return targets, nil
}

func isTestFile(name string) bool { return strings.HasSuffix(name, "_test.go") }

func (r runner) packageTests(ctx context.Context, dir string, files []string) ([]string, error) {
	data, result := captureCommand(command(ctx, dir, "go", "list", "-json", "."))
	var active packageTestFiles
	if result.ExitCode != 0 || json.Unmarshal(data, &active) != nil {
		return nil, errors.New("go list could not identify buildable changed tests")
	}
	var names []string
	counts := map[string]int{}
	packageDir := path.Dir(files[0])
	activeFiles := slices.Concat(active.TestGoFiles, active.XTestGoFiles)
	for _, name := range activeFiles {
		if name != path.Base(name) || !isTestFile(name) {
			return nil, errors.New("invalid Go test inventory")
		}
		file := path.Join(packageDir, name)
		tests, err := r.testsIn(file)
		if err != nil {
			return nil, err
		}
		for _, test := range tests {
			counts[test]++
		}
		if slices.Contains(files, file) {
			names = append(names, tests...)
		}
	}
	for _, test := range names {
		if counts[test] != 1 {
			return nil, errors.New("selected test name is ambiguous")
		}
	}
	slices.Sort(names)
	return names, nil
}

func (r runner) testsIn(name string) ([]string, error) {
	info, err := r.root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > sourceLimit {
		return nil, errors.New("changed Go test is not a bounded regular file")
	}
	file, err := r.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, sourceLimit+1))
	if err != nil || len(data) > sourceLimit {
		return nil, errors.New("changed Go test cannot be read within the size limit")
	}
	source, err := parser.ParseFile(token.NewFileSet(), name, data, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var tests []string
	for _, decl := range source.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Recv == nil && isTestName(fn.Name.Name) {
			tests = append(tests, fn.Name.Name)
		}
	}
	return tests, nil
}

func isTestName(name string) bool {
	suffix, ok := strings.CutPrefix(name, "Test")
	if !ok || name == "TestMain" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(suffix)
	return !unicode.IsLower(first)
}

type testEvent struct {
	Action  string `json:"Action"`
	Package string `json:"Package"`
	Test    string `json:"Test"`
}

func exactPattern(names []string) string {
	patterns := make([]string, len(names))
	for i, name := range names {
		patterns[i] = regexp.QuoteMeta(name)
	}
	return "^(" + strings.Join(patterns, "|") + ")$"
}

func runExactTests(ctx context.Context, target testTarget) stageResult {
	data, result := captureCommand(command(ctx, target.dir, "go", goTest, "-json", "-count=1", "-run", exactPattern(target.names), "."))
	completed, skipped, err := observedTests(data, target.names)
	if result.ExitCode == 0 && err != nil {
		return refusal(statusError, "Go did not complete the exact selected tests", 1)
	}
	result.Tests, result.SkippedTests = completed, skipped
	return result
}

type namedTest struct {
	packagePath string
	terminal    string
}

func observedTests(data []byte, wanted []string) (completed, skipped []string, err error) {
	seen := map[string]namedTest{}
	decoder := json.NewDecoder(bytes.NewReader(data))
	for decoder.More() {
		var event testEvent
		if decodeErr := decoder.Decode(&event); decodeErr != nil {
			return completed, skipped, decodeErr
		}
		if event.Test == "" || strings.Contains(event.Test, "/") {
			continue
		}
		if eventErr := observeEvent(seen, wanted, event); eventErr != nil {
			return completed, skipped, eventErr
		}
	}
	for _, name := range wanted {
		test := seen[name]
		switch test.terminal {
		case eventPass:
			completed = append(completed, test.packagePath+"."+name)
		case eventFail:
			completed = append(completed, test.packagePath+"."+name)
			err = errors.New("a named test failed")
		case eventSkip:
			skipped = append(skipped, test.packagePath+"."+name)
		default:
			return completed, skipped, errors.New("a named test did not reach a terminal event")
		}
	}
	return completed, skipped, err
}

func observeEvent(seen map[string]namedTest, wanted []string, event testEvent) error {
	prior, started := seen[event.Test]
	switch event.Action {
	case "run":
		if !slices.Contains(wanted, event.Test) || started || event.Package == "" {
			return errors.New("unexpected test execution")
		}
		seen[event.Test] = namedTest{packagePath: event.Package}
	case eventPass, eventSkip, eventFail:
		if !started || prior.packagePath != event.Package || prior.terminal != "" {
			return errors.New("unexpected test completion")
		}
		prior.terminal = event.Action
		seen[event.Test] = prior
	}
	return nil
}
