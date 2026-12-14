package governance

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/sys/unix"
)

const languageEvaluationTestTool = "dsl-language-evaluation"
const languageEvaluationTestDir = "docs/research/dsl-language-evaluation/"
const languageEvaluationTestManifest = languageEvaluationTestDir + "bundle-manifest.json"
const languageEvaluationTestProtocol = languageEvaluationTestDir + "protocol-v1.json"
const languageEvaluationTestSnapshot = languageEvaluationTestDir + "execution-snapshot-v1.json"
const languageEvaluationTestAnalysis = languageEvaluationTestDir + "analysis-v1.json"
const languageEvaluationTestSupplement = languageEvaluationTestDir + "analysis-accessibility-v1.json"
const languageEvaluationTestInvalidBundle = "dsl-evaluation-bundle-invalid"

func TestDSLLanguageEvaluationMissingManifest(t *testing.T) {
	checkLanguageEvaluationTestReport(t, t.TempDir(), languageEvaluationBundleFinding(languageEvaluationMissing(languageEvaluationTestManifest)))
}

func TestDSLLanguageEvaluationPublishedBundles(t *testing.T) {
	checkLanguageEvaluationTestReport(t, "../../../..")
}

func TestDSLLanguageEvaluationBoundedJSON(t *testing.T) {
	const limit = 2 * 1024 * 1024
	for _, tc := range []struct{ name, raw, message string }{
		{"duplicate", `{"revision":1,"revision":2}`, "duplicate JSON key 'revision'"},
		{"nested-duplicate", `{"binding":{"scope":1,"scope":2}}`, "duplicate JSON key 'scope'"},
		{"non-object", "[]", "'" + languageEvaluationTestManifest + "' must contain a JSON object"},
		{"invalid-utf8", "{\"x\":\"\xff\"}", "'" + languageEvaluationTestManifest + "' is not valid UTF-8"},
		{"malformed", "{\n?", "'" + languageEvaluationTestManifest + "' is not valid JSON (Expecting property name enclosed in double quotes at line 2 column 1)"},
		{"trailing-value", "{} {}", "'" + languageEvaluationTestManifest + "' is not valid JSON (Extra data at line 1 column 4)"},
		{"decimal-integer-limit", `{"x":` + strings.Repeat("1", 4301) + "}", "'" + languageEvaluationTestManifest + "' contains an integer beyond the digit limit"},
		{"depth-limit", strings.Repeat("[", 100_000) + strings.Repeat("]", 100_000), "'" + languageEvaluationTestManifest + "' exceeds the JSON decoder depth limit"},
		{"over-size", "{}" + strings.Repeat(" ", limit-1), "'" + languageEvaluationTestManifest + "' exceeds the 2097152-byte limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			testWrite(t, root, languageEvaluationTestManifest, []byte(tc.raw))
			checkLanguageEvaluationTestReport(t, root, languageEvaluationBundleFinding(tc.message))
		})
	}
	t.Run("exact-size", func(t *testing.T) {
		root := languageEvaluationFixture(t)
		manifest := languageEvaluationRead(t, root, languageEvaluationTestManifest)
		manifest = append(manifest, strings.Repeat(" ", limit-len(manifest))...)
		testWrite(t, root, languageEvaluationTestManifest, manifest)
		checkLanguageEvaluationTestReport(t, root)
	})
}

func TestDSLLanguageEvaluationManifestEntries(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		change        func(map[string]any)
	}{
		{"non-list-supplements", "'" + languageEvaluationTestManifest + "' supplemental_bundles must be a list with at most 32 entries", func(m map[string]any) {
			m["supplemental_bundles"] = nil
		}},
		{"33-supplements", "'" + languageEvaluationTestManifest + "' supplemental_bundles must be a list with at most 32 entries", func(m map[string]any) {
			m["supplemental_bundles"] = make([]any, 33)
		}},
		{"non-object-supplement", "'" + languageEvaluationTestManifest + "' supplemental_bundles[0] must be an object", func(m map[string]any) {
			m["supplemental_bundles"] = []any{"not-an-object"}
		}},
		{"duplicate-id", "'" + languageEvaluationTestManifest + "' bundle ids must be unique stable ids", func(m map[string]any) {
			languageEvaluationRecord(m, "supplemental_bundles", 0)["bundle_id"] = m["bundle_id"]
		}},
		{"unstable-id", "'" + languageEvaluationTestManifest + "' bundle ids must be unique stable ids", func(m map[string]any) {
			m["bundle_id"] = []any{"not-an-id"}
		}},
		{"unexpected-entry-field", "bundle entry fields must exactly match ['analysis_path', 'bundle_id', 'claim_binding', 'protocol_path', 'revision', 'snapshot_path']; got ['analysis_path', 'bundle_id', 'claim_binding', 'extra', 'protocol_path', 'revision', 'snapshot_path']", func(m map[string]any) {
			languageEvaluationRecord(m, "supplemental_bundles", 0)["extra"] = true
		}},
		{"absolute-entry", "bundle entry contains unsafe protocol_path", func(m map[string]any) {
			m["protocol_path"] = "/outside.json"
		}},
		{"parent-entry", "bundle entry contains unsafe snapshot_path", func(m map[string]any) {
			m["snapshot_path"] = "docs/../snapshot.json"
		}},
		{"missing-entry", languageEvaluationMissing(languageEvaluationTestSupplement), func(m map[string]any) {
			m["analysis_path"] = languageEvaluationTestSupplement
			m["protocol_path"] = languageEvaluationTestManifest
			m["snapshot_path"] = languageEvaluationTestManifest
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.name == "unexpected-entry-field" {
				root = languageEvaluationFixture(t)
			}
			manifest := languageEvaluationObject(t, "../../../..", languageEvaluationTestManifest)
			tc.change(manifest)
			languageEvaluationWrite(t, root, languageEvaluationTestManifest, manifest)
			checkLanguageEvaluationTestReport(t, root, languageEvaluationBundleFinding(tc.message))
		})
	}
	t.Run("32-supplements", func(t *testing.T) {
		root := languageEvaluationFixture(t)
		manifest := languageEvaluationObject(t, root, languageEvaluationTestManifest)
		entry := languageEvaluationRecord(manifest, "supplemental_bundles", 0)
		supplements := make([]any, 32)
		for i := range supplements {
			supplements[i] = map[string]any{
				"bundle_id": fmt.Sprintf("accessibility-%d", i), "revision": entry["revision"],
				"protocol_path": entry["protocol_path"], "snapshot_path": entry["snapshot_path"],
				"analysis_path": entry["analysis_path"], "claim_binding": entry["claim_binding"],
			}
		}
		manifest["supplemental_bundles"] = supplements
		languageEvaluationWrite(t, root, languageEvaluationTestManifest, manifest)
		checkLanguageEvaluationTestReport(t, root)
	})
}

func TestDSLLanguageEvaluationRejectsUnsafeManifestFiles(t *testing.T) {
	for _, kind := range []string{"directory", "fifo", "escaping-symlink"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, languageEvaluationTestManifest)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			var err error
			switch kind {
			case "directory":
				err = os.Mkdir(path, 0o700)
			case "fifo":
				err = unix.Mkfifo(path, 0o600)
			case "escaping-symlink":
				outside := t.TempDir()
				testWrite(t, outside, "manifest.json", []byte("{}"))
				err = os.Symlink(filepath.Join(outside, "manifest.json"), path)
			}
			if err != nil {
				t.Fatal(err)
			}
			checkLanguageEvaluationTestReport(t, root, languageEvaluationBundleFinding(languageEvaluationMissing(languageEvaluationTestManifest)))
		})
	}
}

func languageEvaluationFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, path := range []string{
		languageEvaluationTestManifest, languageEvaluationTestProtocol, languageEvaluationTestSnapshot, languageEvaluationTestAnalysis,
		languageEvaluationTestDir + "protocol-v2.json", languageEvaluationTestDir + "execution-snapshot-accessibility-v1.json", languageEvaluationTestSupplement,
		"docs/explain/getting-started.md", "docs/explain/reference/glossary.md", "docs/explain/sdl/parser.md",
		"docs/research/related-work-comparison/protocol-v1.json", "examples/library/catalog.yaml",
		"implementations/python/packages/raes/language_service.py", "implementations/python/packages/raes_mcp/tools/completeness.py",
		"specs/agent-guidance/agent-guidance.yaml", "specs/formal/participant-semantics/README.md", "specs/sdl/diagnostics.md", "specs/sdl/references.md",
	} {
		testWrite(t, root, path, languageEvaluationRead(t, "../../../..", path))
	}
	for _, path := range []string{"examples/scenarios", "implementations/python/packages/raes_cli"} {
		if err := os.MkdirAll(filepath.Join(root, path), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func languageEvaluationRead(t *testing.T, root, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, path)) // #nosec G304 -- Caller selects a fixed fixture path.
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func languageEvaluationObject(t *testing.T, root, path string) map[string]any {
	t.Helper()
	var result map[string]any
	decoder := json.NewDecoder(strings.NewReader(string(languageEvaluationRead(t, root, path))))
	decoder.UseNumber()
	if err := decoder.Decode(&result); err != nil {
		t.Fatal(err)
	}
	return result
}

func languageEvaluationWrite(t *testing.T, root, path string, value map[string]any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	testWrite(t, root, path, data)
}

func languageEvaluationRecord(object map[string]any, key string, index int) map[string]any {
	return object[key].([]any)[index].(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
}

func languageEvaluationBundleFinding(message string) Finding {
	return Finding{RuleID: languageEvaluationTestInvalidBundle, Message: message, Path: new(languageEvaluationTestManifest)}
}

func languageEvaluationMissing(path string) string {
	return "missing or unsafe repository artifact '" + path + "'"
}

//nolint:gocognit // This test checks the complete reference comparison in one fixture.
func checkLanguageEvaluationTestReport(t *testing.T, root string, want ...Finding) {
	t.Helper()
	if interpreter := os.Getenv("GOVERNANCE_REFERENCE_PYTHON"); interpreter != "" {
		absolute, err := filepath.Abs(root)
		if err != nil {
			t.Fatal(err)
		}
		reference := languageEvaluationReferenceFindings(t, interpreter, absolute)
		if len(want) != 0 || len(reference) != 0 {
			if diff := cmp.Diff(want, reference); diff != "" {
				t.Errorf("findings (-want +Python):\n%s", diff)
			}
		}
	}
	report, err := CheckResearch(t.Context(), ResearchRequest{Tool: languageEvaluationTestTool, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 0 || len(report.Findings) != 0 {
		if diff := cmp.Diff(want, report.Findings); diff != "" {
			t.Errorf("findings (-reference +Go):\n%s", diff)
		}
	}
	wantExit := 0
	if len(want) != 0 {
		wantExit = 1
	}
	if report.ExitCode != wantExit || report.Text != "" {
		t.Errorf("exit %d and text %q, want exit %d and empty text", report.ExitCode, report.Text, wantExit)
	}
}
