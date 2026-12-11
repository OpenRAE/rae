package governance

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/sys/unix"
)

func catalogParityRead(t *testing.T, root, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, path)) // #nosec G304 -- Caller chooses known test fixture paths.
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func catalogParityNativeRequest(t *testing.T) ResearchRequest {
	t.Helper()
	source, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	observer := filepath.Join(t.TempDir(), "researchobserve")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", observer, "./cmd/researchobserve") // #nosec G204 G702 -- Fixed product command and private test output path.
	build.Dir, build.Env = filepath.Join(source, "implementations/go"), append(os.Environ(), "GOWORK=off")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the Go observer: %v\n%s", err, output)
	}
	root := t.TempDir()
	for _, tree := range []string{"specs", "docs/decisions/adrs", "docs/explain", "docs/migration"} {
		if err := os.CopyFS(filepath.Join(root, tree), os.DirFS(filepath.Join(source, tree))); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{catalogTestSchema, "docs/research/language-extensibility/scope-inventory.md"} {
		testWrite(t, root, path, []byte(catalogParityRead(t, source, path)))
	}
	return ResearchRequest{Tool: catalogParityTestTool, Root: root, ObserverPath: observer,
		ObserverSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(catalogParityRead(t, "", observer))))}
}

func TestSDLCatalogParityParserBoundaries(t *testing.T) {
	t.Parallel()
	request := catalogParityNativeRequest(t)
	const heading = "## Complete top-level field catalog\n\n"
	const table = heading + "| Field | Kind | Shape | Lifecycle | Presence/default | Identity | References | Semantic owner |\n" +
		"| --- | --- | --- | --- | --- | --- | --- | --- |\n"
	const row = "| `name` | metadata | scalar | normalized | required | scenario_name | none | `specs/sdl/document-model.md` |\n"
	const size = 512 << 10
	const schemaLimits = "schema is not UTF-8 JSON within the decoder limits"
	for _, tc := range []struct {
		name, path, document, rule, message string
	}{
		{"duplicate", catalogTestSections, table + row + row, "parse", "duplicate top-level field 'name' at lines 5 and 6"},
		{"exact-byte-limit", catalogTestSections, strings.Repeat("é", size/2), "parse", "missing catalog heading: ## Complete top-level field catalog"},
		{"over-byte-limit", catalogTestSections, strings.Repeat("é", size/2) + "x", "parse", "catalog exceeds 524288-byte size limit"},
		{"exact-row-limit", catalogTestSections, table + strings.Repeat(row, 512), "parse", "duplicate top-level field 'name' at lines 5 and 6"},
		{"over-row-limit", catalogTestSections, table + strings.Repeat(row, 513), "parse", "catalog exceeds 512-row limit"},
		{"reference-four-columns", catalogTestReferences, catalogTestReferenceColumns(4), "reference-parse", "catalog under '## 6. Machine-checkable reference-edge index' has 4 columns; expected 5"},
		{"reference-six-columns", catalogTestReferences, catalogTestReferenceColumns(6), "reference-parse", "catalog under '## 6. Machine-checkable reference-edge index' has 6 columns; expected 5"},
		{"schema-malformed-json", catalogTestSchema, "{", "schema-parse", "Expecting property name enclosed in double quotes: line 1 column 2 (char 1)"},
		{"schema-invalid-utf8", catalogTestSchema, "\xff\xfe not utf-8", "schema-parse", schemaLimits},
		{"schema-excessive-integer", catalogTestSchema, `{"number":` + strings.Repeat("1", 4301) + `}`, "schema-parse", schemaLimits},
		{"schema-excessive-depth", catalogTestSchema, `{"nested":` + strings.Repeat("[", 100000) + strings.Repeat("]", 100000) + `}`, "schema-parse", schemaLimits},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := catalogParityRead(t, request.Root, tc.path)
			testWrite(t, request.Root, tc.path, []byte(tc.document))
			t.Cleanup(func() { testWrite(t, request.Root, tc.path, []byte(original)) })
			got, err := CheckResearch(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			if got.ExitCode != 1 || len(got.Findings) == 0 {
				t.Fatalf("expected a parser finding and exit 1, got %+v", got)
			}
			if diff := cmp.Diff(catalogParityFinding(tc.path, tc.rule, tc.message), got.Findings[0]); diff != "" {
				t.Errorf("first parse finding (-reference +Go):\n%s", diff)
			}
		})
	}
}

func catalogTestReferenceColumns(columns int) string {
	var text strings.Builder
	text.WriteString("## 6. Machine-checkable reference-edge index\n\n")
	for _, cell := range []string{"field", "---", "value"} {
		text.WriteByte('|')
		text.WriteString(strings.Repeat(" "+cell+" |", columns))
		text.WriteByte('\n')
	}
	return text.String()
}

func TestSDLCatalogParityDetectsChangedModelDefault(t *testing.T) {
	t.Parallel()
	request := catalogParityNativeRequest(t)
	catalog := catalogTestNativeObservation(t, request.ObserverPath, "catalog-facts")
	references := catalogTestNativeObservation(t, request.ObserverPath, "runtime-reference-facts")
	catalogTestSetObserver(t, &request, catalog, references)
	catalogParityCheckReport(t, request)

	var envelope struct {
		Version   int    `json:"version"`
		Operation string `json:"operation"`
		Result    struct {
			Fields          []map[string]any             `json:"fields"`
			MappingSections []string                     `json:"mapping_sections"`
			ModuleSections  []string                     `json:"module_sections"`
			PhaseFields     map[string]map[string]string `json:"phase_fields"`
		} `json:"result"`
	}
	if err := json.Unmarshal(catalog, &envelope); err != nil {
		t.Fatal(err)
	}
	var changed bool
	for _, field := range envelope.Result.Fields {
		if field["name"] == "version" && field["default"] == "*" {
			field["default"], changed = "v999", true
		}
	}
	if !changed {
		t.Fatal("could not change the observed version default")
	}
	modified, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	catalogTestSetObserver(t, &request, modified, references)
	got, err := CheckResearch(t.Context(), request)
	if err != nil {
		if !strings.Contains(err.Error(), "default") {
			t.Fatalf("expected the changed default to cause refusal, got %v", err)
		}
		return
	}
	for _, finding := range got.Findings {
		if got.ExitCode == 1 && finding.RuleID == "sdl-catalog-field-default" && strings.Contains(finding.Message, "version") {
			return
		}
	}
	t.Errorf("catalog parity accepted the changed version default with unchanged prose and schema: %+v", got)
}

func catalogTestNativeObservation(t *testing.T, observer, operation string) []byte {
	t.Helper()
	command := exec.CommandContext(t.Context(), observer) // #nosec G204 G702 -- This test built the executable in a private directory.
	command.Stdin = strings.NewReader(fmt.Sprintf(`{"version":1,"operation":%q,"input":{}}`, operation))
	data, err := command.Output()
	if err != nil {
		t.Fatalf("run native %s observation: %v", operation, err)
	}
	return data
}

func catalogTestSetObserver(t *testing.T, request *ResearchRequest, catalog, references []byte) {
	t.Helper()
	// The fixture replays the native results so each test can change one fact
	// independently of the schema, layout, and normative field catalog.
	contents := fmt.Sprintf("#!/bin/sh\nrequest=$(/bin/cat)\ncase \"$request\" in\n"+
		"*'\"operation\":\"catalog-facts\"'*) /bin/cat <<'CATALOG'\n%s\nCATALOG\n;;\n"+
		"*'\"operation\":\"runtime-reference-facts\"'*) /bin/cat <<'REFERENCES'\n%s\nREFERENCES\n;;\n"+
		"*) printf '%%s' \"$request\" | %q;;\nesac\n", catalog, references, request.ObserverPath)
	observer := filepath.Join(t.TempDir(), "observer")
	if err := os.WriteFile(observer, []byte(contents), 0o700); err != nil { // #nosec G306 -- The fixture is a private executable required by the observer protocol.
		t.Fatal(err)
	}
	request.ObserverPath, request.ObserverSHA256 = observer, fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))
}

func TestSDLCatalogParityRejectsNonRepositoryAuthorities(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		make func(t *testing.T, path string)
	}{
		{"outside-symlink", func(t *testing.T, path string) {
			t.Helper()
			outside := t.TempDir()
			testWrite(t, outside, "sections.md", []byte("authority outside the repository"))
			if err := os.Symlink(filepath.Join(outside, "sections.md"), path); err != nil {
				t.Fatal(err)
			}
		}},
		{"named-pipe", func(t *testing.T, path string) {
			t.Helper()
			if err := unix.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, path := range catalogParityTestAuthorities()[1:] {
				testWrite(t, root, path, nil)
			}
			tc.make(t, filepath.Join(root, catalogTestSections))
			want := catalogParityFinding(catalogTestSections, "missing", "required catalog authority is missing: "+catalogTestSections)
			catalogParityCheckReport(t, ResearchRequest{Tool: catalogParityTestTool, Root: root}, want)
		})
	}
}
