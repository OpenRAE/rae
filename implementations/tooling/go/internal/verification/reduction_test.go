package verification

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/tooling/go/arch"
)

func TestNativeCoverageReductionUsesCompleteNativeData(t *testing.T) {
	for _, defect := range []string{"none", "duplicate package", "missing statements", "missing counter"} {
		t.Run(defect, func(t *testing.T) { checkNativeCoverageCase(t, defect) })
	}
}

func TestNativeCoverageReductionRejectsUnsafeInputs(t *testing.T) {
	root := ciFixture(t)
	write(t, root, "implementations/tooling/go-coverage-reduce.sh", "exit 99\n")
	evidence := t.TempDir()
	write(t, evidence, "file", "data")
	if err := os.Symlink(t.TempDir(), filepath.Join(evidence, "link")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ groups, evidence, revision string }{
		{"0", evidence, strings.Repeat("a", 40)},
		{"65", evidence, strings.Repeat("a", 40)},
		{"1", "", strings.Repeat("a", 40)},
		{"1", evidence + "\n", strings.Repeat("a", 40)},
		{"1", filepath.Join(evidence, "file"), strings.Repeat("a", 40)},
		{"1", filepath.Join(evidence, "link"), strings.Repeat("a", 40)},
		{"1", evidence, "branch-name"},
	} {
		got := invokeArgs(t, []string{laneCoverageReduce, "-repo-root", root, "-module", toolingDir,
			"-group-count", tc.groups, "-evidence-dir", tc.evidence, "-source-sha", tc.revision})
		expectStage(t, got, "coverage-reduction", statusError)
	}
}

func checkNativeCoverageCase(t *testing.T, defect string) {
	t.Helper()
	root := fixture(t)
	if err := os.RemoveAll(filepath.Join(root, "sample", "other")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("../../../go-coverage-reduce.sh")
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "implementations/tooling/go-coverage-reduce.sh", string(data))
	write(t, root, "sample/value.go", "package sample\nfunc Value() int { return 1 }\n")
	write(t, root, "sample/coverage_test.go", "package sample\nimport \"testing\"\nfunc TestCoverage(t *testing.T) { if Value() != 1 { t.Fatal(\"value\") } }\n")
	evidence := t.TempDir()
	group := filepath.Join(evidence, "go-shards", "sample")
	counters := filepath.Join(group, "data")
	if err := os.MkdirAll(counters, 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "sample")
	binary := filepath.Join(t.TempDir(), "sample.test")
	for _, cmd := range []*exec.Cmd{
		command(t.Context(), dir, "go", "test", "-c", "-cover", "-covermode=atomic", "-coverpkg=.", "-o", binary, "."),
		command(t.Context(), dir, binary, "-test.run=^TestCoverage$", "-test.gocoverdir="+counters),
		command(t.Context(), dir, "go", "tool", "covdata", "textfmt", "-i="+counters, "-o="+filepath.Join(group, "package-profile.out")),
	} {
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("native fixture failed: %v %s", err, output)
		}
	}
	write(t, group, "packages.txt", "example.com/sample\n")
	mutateNativeCoverage(t, group, defect)
	got := invokeArgs(t, []string{"verify-coverage-reduce", "-repo-root", root, "-module", "sample", "-evidence-dir", evidence, "-group-count", "1"})
	want := statusFailed
	if defect == "none" {
		want = statusPassed
	}
	expectStage(t, got, "coverage-reduction", want)
}

func mutateNativeCoverage(t *testing.T, group, defect string) {
	t.Helper()
	switch defect {
	case "duplicate package":
		write(t, group, "packages.txt", strings.Repeat("example.com/sample\n", 2))
	case "missing statements":
		write(t, group, "package-profile.out", "mode: atomic\nexample.com/sample/missing.go:1.1,2.1 1 0\n")
	case "missing counter":
		files, err := filepath.Glob(filepath.Join(group, "data", "covcounters.*"))
		if err != nil || len(files) == 0 {
			t.Fatal("counter fixture is absent", err)
		}
		for _, name := range files {
			if err := os.Remove(name); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestCrossingCoverageFollowsItsObserver(t *testing.T) {
	for name, tc := range map[string]struct {
		module   string
		packages []arch.Package
		want     string
	}{
		"combined product": {productDir, []arch.Package{{Dir: crossingObserver}}, "true"},
		"SDL product":      {productDir, []arch.Package{{Dir: productDir + "/sdl"}}, "false"},
		"other module":     {toolingDir, []arch.Package{{Dir: crossingObserver}}, "false"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, tc.module+"/go.mod", "module example.org/sample\n")
			write(t, dir, "implementations/tooling/go-coverage-reduce.sh", "printf %s \"${PRODUCT_COVERAGE}\" > \"${RUNNER_TEMP}/observed\"\n")
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = root.Close() }()
			evidence := t.TempDir()
			r := runner{root: root, dir: dir, model: &arch.Model{Modules: []arch.Module{{Dir: tc.module}}, Packages: tc.packages},
				reduction: reductionOptions{module: tc.module, evidence: evidence, revision: strings.Repeat("a", 40), groups: 1}}
			if result := r.reduceCoverage(t.Context()); result.ExitCode != 0 {
				t.Fatalf("reduction = %+v", result)
			}
			got, err := fs.ReadFile(os.DirFS(evidence), "observed")
			if err != nil || string(got) != tc.want {
				t.Fatalf("product coverage requirement = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
