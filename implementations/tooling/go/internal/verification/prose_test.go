package verification

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func proseFixture(t *testing.T) string {
	t.Helper()
	root := fixture(t)
	write(t, root, "docs/decisions/adrs/adr-index.yaml", "adrs: []\n")
	write(t, root, "tools/policy/historical_identity_records.json", `{"schema_version":"historical-identity-records/v3","records":[],"operational_bindings":[],"generated_history_records":[]}`+"\n")
	write(t, root, ".vale.ini", "StylesPath = styles\n")
	write(t, root, "styles/RAES/Rule.yml", "extends: existence\n")
	write(t, root, "styles/config/vocabularies/RAES/accept.txt", "RAES\n")
	packageRoot := t.TempDir()
	write(t, packageRoot, "vale/DocTools/Rule.yml", "extends: existence\n")
	write(t, packageRoot, ".ste.yml", "rules: []\n")
	installer := ensureDevelopmentTool
	t.Cleanup(func() { ensureDevelopmentTool = installer })
	ensureDevelopmentTool = func(_ context.Context, _, name, _ string) (string, error) {
		if name == "doc-tools" {
			return filepath.Join(packageRoot, "tools", "ste-lint.sh"), nil
		}
		return "/usr/bin/true", nil
	}
	commit(t, root, "prose fixture")
	return root
}

func TestNativeProseRetainsSelectionModes(t *testing.T) {
	for _, mode := range []string{"explicit", "changed", "staged", "all-files"} {
		t.Run(mode, func(t *testing.T) {
			root := proseFixture(t)
			write(t, root, "docs/selected.md", "# Reference\n\nThe command checks the file.\n")
			args := []string{laneDocsProse, "-repo-root", root}
			if mode == "explicit" {
				args = append(args, "docs/selected.md")
			} else if mode != "changed" {
				args = append(args, "-"+mode)
			}
			if mode == "staged" {
				git(t, root, "add", "docs/selected.md")
			}
			got := invokeArgs(t, args)
			expectStage(t, got, "vale", statusPassed)
			expectStage(t, got, "ste", statusPassed)
			if got.ExitCode != 0 {
				t.Fatal("maintained prose did not reach both native style tools")
			}
		})
	}
}

func TestNativeProseRefusesStyleAndCatalogFailures(t *testing.T) {
	for _, defect := range []string{"style", "catalog", "unsupported format"} {
		t.Run(defect, func(t *testing.T) { checkNativeProseFailure(t, defect) })
	}
}

func checkNativeProseFailure(t *testing.T, defect string) {
	t.Helper()
	root := proseFixture(t)
	name := "docs/selected.md"
	if defect == "unsupported format" {
		name = "docs/selected.rst"
	}
	write(t, root, name, "Reference\n")
	if defect == "catalog" {
		write(t, root, "tools/policy/historical_identity_records.json", "{}\n")
	}
	if defect == "style" {
		installer := ensureDevelopmentTool
		t.Cleanup(func() { ensureDevelopmentTool = installer })
		ensureDevelopmentTool = func(ctx context.Context, root, tool, local string) (string, error) {
			if tool == "vale" || tool == "ste-cli" {
				return "/usr/bin/false", nil
			}
			return installer(ctx, root, tool, local)
		}
	}
	if got := invokeArgs(t, []string{laneDocsProse, "-repo-root", root, name}); got.ExitCode != 1 {
		t.Fatal("failed prose boundary was accepted")
	}
}

func TestNativeProseProtectsHistoricalText(t *testing.T) {
	root := proseFixture(t)
	write(t, root, "CHANGELOG.md", "# Historical record\n")
	got := invokeArgs(t, []string{laneDocsProse, "-repo-root", root, "CHANGELOG.md"})
	expectStage(t, got, "prose-selection", statusPassed)
	expectStage(t, got, "vale", statusSkipped)
	expectStage(t, got, "ste", statusSkipped)
	if info, err := os.Stat(filepath.Join(root, "CHANGELOG.md")); err != nil || info.Size() == 0 {
		t.Fatal("protected source was changed", err)
	}
}

func TestDocumentationLanesRequireChangedProseValidation(t *testing.T) {
	for _, lane := range []string{laneDocs, laneDocsLocal, laneDocsLinks} {
		t.Run(lane, func(t *testing.T) {
			root := proseFixture(t)
			write(t, root, "docs/Makefile", "docs docs-local docs-links:\n\t@true\n")
			write(t, root, "docs/develop/selected.md", "# Changed maintained prose\n")
			installer := ensureDevelopmentTool
			t.Cleanup(func() { ensureDevelopmentTool = installer })
			ensureDevelopmentTool = func(ctx context.Context, root, tool, local string) (string, error) {
				if tool == "vale" {
					return "/usr/bin/false", nil
				}
				return installer(ctx, root, tool, local)
			}
			got := invokeArgs(t, []string{lane, "-repo-root", root})
			expectStage(t, got, "documentation-build", statusPassed)
			if lane != laneDocsLinks {
				expectStage(t, got, "vale", statusFailed)
				if got.ExitCode != 1 {
					t.Fatal("documentation lane ignored its failed prose gate")
				}
			} else if got.ExitCode != 0 {
				t.Fatal("link lane unexpectedly expanded to prose validation")
			}
		})
	}
}
