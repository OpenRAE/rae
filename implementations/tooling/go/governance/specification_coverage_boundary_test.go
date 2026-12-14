package governance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/sys/unix"
)

const (
	specificationCoverageTestDir      = "docs/research/specification-coverage/"
	specificationCoverageTestIndex    = specificationCoverageTestDir + "bundle-manifest.json"
	specificationCoverageTestRelease  = specificationCoverageTestDir + "bundles/" + ("a" + "ces") + "-standardized-specification-coverage-9347f64-v1.json"
	specificationCoverageTestProtocol = specificationCoverageTestDir + "protocol-v1.json"
	specificationCoverageTestSnapshot = specificationCoverageTestDir + "execution-snapshot-v1.1.json"
	specificationCoverageTestAnalysis = specificationCoverageTestDir + "analysis-v1.1.json"
	specificationCoverageTestMaxBytes = 2 * 1024 * 1024
)

func TestSpecificationCoverageMissingBundle(t *testing.T) {
	root := t.TempDir()
	assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease,
		specificationCoverageBundleInvalid("cannot load evidence record '"+specificationCoverageTestRelease+"'"))
}

func TestSpecificationCoverageBundleJSONAdmission(t *testing.T) {
	for _, tc := range []struct{ name, raw, message string }{
		{"duplicate", `{"revision":1,"revision":2}`, "duplicate JSON key 'revision'"},
		{"non-object", "[]", "'" + specificationCoverageTestSnapshot + "' must contain a JSON object"},
		{"invalid-utf8", "{\"x\":\"\xff\"}", "'" + specificationCoverageTestSnapshot + "' is not valid UTF-8"},
		{"trailing-value", "{} {}", "'" + specificationCoverageTestSnapshot + "' is not valid JSON (Extra data at line 1 column 4)"},
		{"integer-limit", `{"extra":` + strings.Repeat("1", 4301) + `}`, "'" + specificationCoverageTestSnapshot + "' contains an integer beyond the digit limit"},
		{"size-limit", "{}" + strings.Repeat(" ", specificationCoverageTestMaxBytes-1), "'" + specificationCoverageTestSnapshot + "' exceeds the 2097152-byte limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := seedSpecificationCoverageTestBundle(t)
			writeSpecificationCoverageTestPinnedDocument(t, root, "snapshot", []byte(tc.raw))
			assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease, specificationCoverageBundleInvalid(tc.message))
		})
	}

	t.Run("exact-size", func(t *testing.T) {
		root := seedSpecificationCoverageTestBundle(t)
		snapshot := readSpecificationCoverageTestFile(t, root, specificationCoverageTestSnapshot)
		snapshot = append(snapshot, strings.Repeat(" ", specificationCoverageTestMaxBytes-len(snapshot))...)
		writeSpecificationCoverageTestPinnedDocument(t, root, "snapshot", snapshot)
		assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease)
	})
}

//nolint:gocognit // This test checks the complete reference comparison in one fixture.
func TestSpecificationCoverageBundleFileAdmission(t *testing.T) {
	for _, tc := range []struct{ name, path string }{
		{"absolute", "/outside.json"},
		{"escaping-parent", "../outside.json"},
		{"contained-parent", "bundles/../" + specificationCoverageTestProtocol},
		{"escaping-symlink", "outside.json"},
		{"fifo", "fifo.json"},
		{"directory", "bundles"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			manifest := readSpecificationCoverageTestObject(t, specificationCoverageTestRepository, specificationCoverageTestRelease)
			manifest["protocol_path"] = tc.path
			writeSpecificationCoverageTestObject(t, root, specificationCoverageTestRelease, manifest)
			switch tc.name {
			case "contained-parent":
				copySpecificationCoverageTestFile(t, root, specificationCoverageTestProtocol)
			case "escaping-symlink":
				outside := t.TempDir()
				testWrite(t, outside, tc.path, readSpecificationCoverageTestFile(t, specificationCoverageTestRepository, specificationCoverageTestProtocol))
				if err := os.Symlink(filepath.Join(outside, tc.path), filepath.Join(root, tc.path)); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := unix.Mkfifo(filepath.Join(root, tc.path), 0o600); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(filepath.Join(root, tc.path), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			message := "'" + specificationCoverageTestRelease + "' contains unsafe or missing protocol_path"
			assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease, specificationCoverageBundleInvalid(message))
		})
	}

	t.Run("contained-symlink", func(t *testing.T) {
		root := seedSpecificationCoverageTestBundle(t)
		path := filepath.Join(root, "bundle.json")
		if err := os.Symlink(specificationCoverageTestRelease, path); err != nil {
			t.Fatal(err)
		}
		assertSpecificationCoverageTestBundle(t, root, "bundle.json")
	})
}

func TestSpecificationCoverageBundlePinOrder(t *testing.T) {
	for _, label := range []string{"protocol", "snapshot", "analysis"} {
		t.Run(label, func(t *testing.T) {
			root := seedSpecificationCoverageTestBundle(t)
			manifest := readSpecificationCoverageTestObject(t, root, specificationCoverageTestRelease)
			path := manifest[label+"_path"].(string) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			// These bytes would report a duplicate member if decoded before the pin check.
			changed := []byte(`{"item":1,"item":2}`)
			testWrite(t, root, path, changed)
			message := "'" + specificationCoverageTestRelease + "' contains stale " + label + "_sha256"
			assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease, specificationCoverageBundleInvalid(message))

			manifest[label+"_sha256"] = strings.Repeat("G", 64)
			writeSpecificationCoverageTestObject(t, root, specificationCoverageTestRelease, manifest)
			message = "'" + specificationCoverageTestRelease + "' contains invalid " + label + "_sha256"
			assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease, specificationCoverageBundleInvalid(message))

			manifest[label+"_sha256"] = specificationCoverageTestDigest(changed)
			writeSpecificationCoverageTestObject(t, root, specificationCoverageTestRelease, manifest)
			assertSpecificationCoverageTestBundle(t, root, specificationCoverageTestRelease, specificationCoverageBundleInvalid("duplicate JSON key 'item'"))
		})
	}
}

func TestSpecificationCoverageBundleCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	repo := openSpecificationCoverageTestRepo(t, t.TempDir())
	report, err := checkSpecificationCoverageBundle(ctx, repo, specificationCoverageTestRelease)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled check returned %v", err)
	}
	if diff := cmp.Diff(Report{}, report); diff != "" {
		t.Errorf("canceled check report (-want +got):\n%s", diff)
	}
}

func assertSpecificationCoverageTestBundle(t *testing.T, root, manifestPath string, findings ...Finding) {
	t.Helper()
	compareSpecificationCoverageTestPython(t, root, manifestPath, findings)
	want := Report{Findings: findings}
	if len(findings) > 0 {
		want.ExitCode = 1
	}
	report, err := checkSpecificationCoverageBundle(t.Context(), openSpecificationCoverageTestRepo(t, root), manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) == 0 {
		report.Findings = nil
	}
	if diff := cmp.Diff(want, report); diff != "" {
		t.Errorf("reference report mismatch (-want +got):\n%s", diff)
	}
}

func openSpecificationCoverageTestRepo(t *testing.T, root string) *repository {
	t.Helper()
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.root.Close() })
	return repo
}

func specificationCoverageBundleInvalid(message string) Finding {
	return specificationCoverageTestFinding(specificationCoverageTestIndex, "bundle-invalid", message)
}

func specificationCoverageTestFinding(path, rule, message string) Finding {
	return Finding{RuleID: "specification-coverage-" + rule, Message: message, Path: &path}
}
