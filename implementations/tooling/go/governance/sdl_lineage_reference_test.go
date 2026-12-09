package governance

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"golang.org/x/sys/unix"
)

const (
	lineageTestTool         = "sdl-lineage"
	lineageTestLedger       = "contracts/provenance/sdl-lineage-ledger-v2.json"
	lineageTestSchema       = "contracts/schemas/sdl/sdl-authoring-input-v1.json"
	lineageTestConcepts     = "contracts/concept-authority/concept-families-v1.json"
	lineageTestModels       = "contracts/concept-authority/reference-models-v1.json"
	lineageTestManifest     = "contracts/schema-publication-manifest.json"
	lineageTestAuthority    = "contracts/example.json"
	lineageTestProse        = "docs/explain/sdl/lineage.md"
	lineageTestManifestDoc  = `{"schema_version":"schema-publication-manifest/v1","schemas":[{"contract_id":"example-v1","schema_path":"contracts/example.json"}]}`
	lineageTestAuthorityDoc = `{"properties":{"example":{},"a/b":{"~":null}},"items":[0,1,2]}`
	lineageTestFamily       = `{"collection":"example_family","identity":"example_id","children":[]}`
	lineageTestRuntime      = `[` + lineageTestFamily + `]`
)

func TestSDLLineageMissingLedgerReference(t *testing.T) {
	const message = "ledger validation failed: missing or unsafe repository artifact '" + lineageTestLedger + "'"
	checkLineageReport(t, ResearchRequest{Tool: lineageTestTool, Root: t.TempDir()}, lineageFinding("lineage-ledger-invalid", message))
}

func lineageFinding(rule, message string) Finding {
	path := lineageTestLedger
	return Finding{RuleID: rule, Path: &path, Message: message}
}

func checkLineageReport(t *testing.T, request ResearchRequest, expected ...Finding) {
	t.Helper()
	report, err := CheckResearch(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	wantExit := 0
	if len(expected) > 0 {
		wantExit = 1
	}
	if report.ExitCode != wantExit || report.Text != "" {
		t.Errorf("exit %d and text %q, want exit %d and empty text", report.ExitCode, report.Text, wantExit)
	}
	if len(expected) != 0 || len(report.Findings) != 0 {
		if diff := cmp.Diff(expected, report.Findings); diff != "" {
			t.Errorf("findings (-reference +Go):\n%s", diff)
		}
	}
}

func seedLineageRepo(t *testing.T) (string, map[string]any) {
	t.Helper()
	const runtimeAuthority = "contracts/runtime.json"
	root := t.TempDir()
	for path, content := range map[string]string{
		lineageTestSchema:                `{"properties":{"example":{}}}`,
		lineageTestConcepts:              `{"families":{}}`,
		lineageTestModels:                `{"models":{}}`,
		lineageTestManifest:              lineageTestManifestDoc,
		lineageTestAuthority:             lineageTestAuthorityDoc,
		runtimeAuthority:                 `{"definition":{}}`,
		"docs/example.md":                "Source audit\n",
		"ADR-000":                        "Internal authority\n",
		"docs/explain/sdl/precedents.md": "Precedents\n",
		lineageTestProse:                 "Lineage\n",
		"docs/explain/sdl/related-work-comparison.md":      "Related work\n",
		"docs/explain/sdl/validation.md":                   "Validation\n",
		"implementations/python/packages/raes/__init__.py": "",
	} {
		testWrite(t, root, path, []byte(content))
	}
	path := "../../../../contracts/fixtures/provenance/sdl-lineage-ledger-v1/valid/minimal.json"
	raw, err := os.ReadFile(path) // #nosec G304 -- Fixed repository fixture.
	if err != nil {
		t.Fatal(err)
	}
	var ledger map[string]any
	if err := json.Unmarshal(raw, &ledger); err != nil {
		t.Fatal(err)
	}
	subject := lineageTestObject(ledger, "subjects")
	family := maps.Clone(subject)
	family["subject_id"], family["subject_kind"] = "runtime-family:example_family", "runtime_family"
	family["authority"] = map[string]any{"artifact": runtimeAuthority, "pointer": "#/definition"}
	claim := maps.Clone(lineageTestObject(subject, "claims"))
	claim["raes_boundaries"] = []any{map[string]any{"artifact": runtimeAuthority, "symbol_or_pointer": "#/definition"}}
	family["claims"] = []any{claim}
	ledger["subjects"] = []any{subject, family}
	return root, ledger
}

func lineageTestObject(parent map[string]any, members string) map[string]any {
	return parent[members].([]any)[0].(map[string]any) //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
}

func lineageRequest(t *testing.T, root string, ledger map[string]any, runtime string) ResearchRequest {
	t.Helper()
	doc, err := json.Marshal(ledger)
	if err != nil {
		t.Fatal(err)
	}
	doc = append(doc, '\r', '\n')
	testWrite(t, root, lineageTestLedger, doc)
	observer, digest := claimTestObserver(t, `case "$request" in
  *'"operation":"check-contract-fixture"'*)
    case "$request" in *'"contract_id":"sdl-lineage-ledger-v1"'*) ;; *) exit 98 ;; esac
    case "$request" in *'"kind":"valid"'*) ;; *) exit 98 ;; esac
    case "$request" in *'"document":"`+base64.StdEncoding.EncodeToString(doc)+`"'*) ;; *) exit 98 ;; esac
    printf '%s\n' '{"version":1,"operation":"check-contract-fixture","result":{}}' ;;
  *'"operation":"runtime-families"'*)
    case "$request" in *'"input":{}'*) ;; *) exit 98 ;; esac
    printf '%s\n' '{"version":1,"operation":"runtime-families","result":{"runtime_families":`+runtime+`}}' ;;
  *) exit 98 ;;
esac`)
	return ResearchRequest{Tool: lineageTestTool, Root: root, ObserverPath: observer, ObserverSHA256: digest}
}

func TestSDLLineageSubjectDriftReference(t *testing.T) {
	for _, tc := range []struct {
		name, authoring, families, runtime string
		want                               []Finding
	}{
		{"accepted", `{"properties":{"example":{}}}`, `{"families":{}}`, lineageTestRuntime, nil},
		{"missing", `{"properties":{"example":{},"beta":{},"alpha":{}}}`, `{"families":{"concept":{}}}`, lineageTestRuntime, []Finding{
			lineageFinding("lineage-current-subjects-missing", "missing canonical subjects: ['concept-family:concept', 'sdl-field:alpha', 'sdl-field:beta']"),
		}},
		{"unexpected", `{"properties":{}}`, `{"families":{}}`, lineageTestRuntime, []Finding{
			lineageFinding("lineage-current-subjects-unexpected", "unexpected current subjects: ['sdl-field:example']"),
		}},
		{"observer-authority", `{"properties":{}}`, `{"families":{}}`, `[` + lineageTestFamily + `,{"collection":"runtime_root","identity":"runtime_id","children":[{"collection":"nested","identity":"nested_id","children":[]}]}]`, []Finding{
			lineageFinding("lineage-current-subjects-missing", "missing canonical subjects: ['runtime-family:runtime_root']"),
			lineageFinding("lineage-current-subjects-unexpected", "unexpected current subjects: ['sdl-field:example']"),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, ledger := seedLineageRepo(t)
			testWrite(t, root, lineageTestSchema, []byte(tc.authoring))
			testWrite(t, root, lineageTestConcepts, []byte(tc.families))
			checkLineageReport(t, lineageRequest(t, root, ledger, tc.runtime), tc.want...)
		})
	}
}

func TestSDLLineageAuthorityReference(t *testing.T) {
	for _, tc := range []struct {
		name, authority, manifest, pointer, rule, path, message string
	}{
		{"contract-mismatch", lineageTestAuthorityDoc, `{"schema_version":"schema-publication-manifest/v1","schemas":[{"contract_id":"example-v1","schema_path":"contracts/other.json"}]}`, "#/properties/example", "lineage-authority-contract-mismatch", lineageTestLedger, "sdl-field:example: contract 'example-v1' is not published at 'contracts/example.json'"},
		{"invalid-manifest", lineageTestAuthorityDoc, `{"number":` + strings.Repeat("1", 4301) + `}`, "#/properties/example", "lineage-schema-publication-manifest-invalid", lineageTestManifest, "schema publication manifest has no schemas catalog"},
		{"invalid-authority-syntax", "{", lineageTestManifestDoc, "#/properties/example", "lineage-authority-invalid", lineageTestLedger, "sdl-field:example: invalid JSON authority"},
		{"invalid-authority-encoding", "\xff", lineageTestManifestDoc, "#/properties/example", "lineage-authority-invalid", lineageTestLedger, "sdl-field:example: invalid JSON authority"},
		{"invalid-authority-integer", `{"number":` + strings.Repeat("1", 4301) + `}`, lineageTestManifestDoc, "#/properties/example", "lineage-authority-invalid", lineageTestLedger, "sdl-field:example: invalid JSON authority"},
		{"invalid-authority-depth", strings.Repeat("[", 100_000) + strings.Repeat("]", 100_000), lineageTestManifestDoc, "#/properties/example", "lineage-authority-invalid", lineageTestLedger, "sdl-field:example: invalid JSON authority"},
		{"unresolved-authority", lineageTestAuthorityDoc, lineageTestManifestDoc, "#/properties/missing", "lineage-authority-pointer-missing", lineageTestLedger, "sdl-field:example: pointer '#/properties/missing' does not resolve in contracts/example.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, ledger := seedLineageRepo(t)
			subject := lineageTestObject(ledger, "subjects")
			subject["authority"].(map[string]any)["pointer"] = tc.pointer //nolint:errcheck,forcetypeassert // The seeded test fixture has this declared shape.
			lineageTestObject(lineageTestObject(subject, "claims"), "raes_boundaries")["symbol_or_pointer"] = "symbolWithoutPointer"
			testWrite(t, root, lineageTestManifest, []byte(tc.manifest))
			testWrite(t, root, lineageTestAuthority, []byte(tc.authority))
			checkLineageReport(t, lineageRequest(t, root, ledger, lineageTestRuntime), Finding{RuleID: tc.rule, Path: &tc.path, Message: tc.message})
		})
	}
}

func TestSDLLineageClaimPointerReference(t *testing.T) {
	for _, tc := range []struct {
		name, pointer, document string
		resolves                bool
	}{
		{"position", "#/items/2", lineageTestAuthorityDoc, true},
		{"escaped-members", "#/properties/a~1b/~0", lineageTestAuthorityDoc, true},
		{"leading-zeros", "#/items/0002", lineageTestAuthorityDoc, false},
		{"unicode-decimal", "#/items/٢", lineageTestAuthorityDoc, false},
		{"unicode-nondecimal", "#/items/²", lineageTestAuthorityDoc, false},
		{"beyond-length", "#/items/3", lineageTestAuthorityDoc, false},
		{"unbounded-position", "#/items/" + strings.Repeat("1", 4301), lineageTestAuthorityDoc, false},
		{"unbounded-document", "#/schema_version", `{"number":` + strings.Repeat("1", 4301) + `}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const path = "claims/authority.json"
			root, ledger := seedLineageRepo(t)
			claim := lineageTestObject(lineageTestObject(ledger, "subjects"), "claims")
			boundary := lineageTestObject(claim, "raes_boundaries")
			boundary["artifact"], boundary["symbol_or_pointer"] = path, tc.pointer
			claim["internal_authority_refs"] = []string{"ADR-000", path + tc.pointer}
			testWrite(t, root, path, []byte(tc.document))
			request := lineageRequest(t, root, ledger, lineageTestRuntime)
			if tc.resolves {
				checkLineageReport(t, request)
				return
			}
			checkLineageReport(t, request, lineageFinding("lineage-claim-pointer-missing", "claim pointer '"+tc.pointer+"' does not resolve in "+path))
		})
	}
}

func TestSDLLineageCaptureBibliographyAndProseOrderReference(t *testing.T) {
	root, ledger := seedLineageRepo(t)
	const capturePath = "docs/source.txt"
	source := lineageTestObject(ledger, "sources")
	source["archival_capture"] = map[string]any{
		"artifact": capturePath, "sha256": strings.Repeat("0", 64), "scope": "Source body only.",
	}
	testWrite(t, root, capturePath, []byte("pinned bytes changed\r\n"))
	testWrite(t, root, "tools/policy/exceptions.yaml", []byte("exceptions:\n  - rule_id: lineage-source-capture-digest\n    paths:\n      - "+lineageTestLedger+"\n"))
	claim := lineageTestObject(lineageTestObject(ledger, "subjects"), "claims")
	claim["internal_authority_refs"] = []string{"specs/sdl/does-not-exist.md"}
	cite := lineageTestObject(ledger, "citations")
	cite["doi"] = "10.1109/NCA.2018.8548324"
	cite["canonical_url"] = "https://doi.org/10.1109/NCA.2018.8548324"
	otherCite := map[string]any{
		"citation_id": "different-publication", "title": "Different Publication", "authors_or_maintainer": []string{"Example Author"},
		"year": 2026, "doi": "10.1109/nca.2018.8548324", "canonical_url": "https://example.org/wrong-publication",
		"verified_on": "2026-07-12", "verification_evidence": "docs/example.md",
	}
	ledger["citations"] = []any{cite, otherCite}
	testWrite(t, root, lineageTestProse, []byte("A DIRECT PORT. [2018 and 2020](https://doi.org/10.1109/NCA.2018.8548324)\n"))
	if err := os.Remove(filepath.Join(root, "docs/explain/sdl/validation.md")); err != nil {
		t.Fatal(err)
	}
	const validation = "docs/explain/sdl/validation.md"
	prose := lineageTestProse
	checkLineageReport(t, lineageRequest(t, root, ledger, lineageTestRuntime),
		lineageFinding("lineage-source-capture-digest", "source 'example-publication' capture digest differs"),
		lineageFinding("lineage-internal-artifact-missing", "internal artifact 'specs/sdl/does-not-exist.md' is missing or unsafe"),
		lineageFinding("lineage-doi-identity-conflict", "DOI '10.1109/nca.2018.8548324' has conflicting title/year"),
		lineageFinding("lineage-doi-url-mismatch", "different-publication: DOI URL does not match DOI"),
		Finding{RuleID: "lineage-ambiguous-port-claim", Path: &prose, Message: "replace ambiguous port wording with revision-, plane-, boundary-, and compatibility-qualified terms"},
		Finding{RuleID: "lineage-doi-label-year-mismatch", Path: &prose, Message: "DOI '10.1109/NCA.2018.8548324' is verified as 2026, but its link label says [2018, 2020]"},
		Finding{RuleID: "lineage-prose-missing", Path: new(validation), Message: "governed current prose 'docs/explain/sdl/validation.md' is missing"},
	)
}

func TestSDLLineageCaptureHashKeepsExactBytes(t *testing.T) {
	const capturePath = "docs/source.txt"
	root, ledger := seedLineageRepo(t)
	capture := []byte("Archive line one\r\nArchive line two\r\n")
	sum := sha256.Sum256(capture)
	lineageTestObject(ledger, "sources")["archival_capture"] = map[string]any{
		"artifact": capturePath, "sha256": hex.EncodeToString(sum[:]), "scope": "Source body only.",
	}
	request := lineageRequest(t, root, ledger, lineageTestRuntime)
	testWrite(t, root, capturePath, capture)
	checkLineageReport(t, request)
	testWrite(t, root, capturePath, []byte(strings.ReplaceAll(string(capture), "\r\n", "\n")))
	checkLineageReport(t, request, lineageFinding("lineage-source-capture-digest", "source 'example-publication' capture digest differs"))
}

func TestSDLLineageInvalidJSONPrecedenceReference(t *testing.T) {
	for _, tc := range []struct{ name, path, document, rule, message string }{
		{"ledger-integer", lineageTestLedger, `{"number":` + strings.Repeat("1", 4301) + `}`, "lineage-ledger-invalid", "ledger validation failed: '" + lineageTestLedger + "' contains an integer beyond the digit limit"},
		{"ledger-depth", lineageTestLedger, strings.Repeat("[", 100_000) + strings.Repeat("]", 100_000), "lineage-ledger-invalid", "ledger validation failed: '" + lineageTestLedger + "' nests beyond the JSON decoder depth"},
		{"catalog-integer", lineageTestSchema, `{"number":` + strings.Repeat("1", 4301) + `}`, "lineage-canonical-catalog-invalid", "'" + lineageTestSchema + "' contains an integer beyond the digit limit"},
		{"catalog-no-properties", lineageTestSchema, `{"properties":[]}`, "lineage-canonical-catalog-invalid", "authoring schema has no properties catalog"},
		{"catalog-no-families", lineageTestConcepts, `{"families":null}`, "lineage-canonical-catalog-invalid", "concept-family catalog has no families"},
		{"catalog-no-models", lineageTestModels, `{}`, "lineage-canonical-catalog-invalid", "reference-model catalog has no models"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, ledger := seedLineageRepo(t)
			request := lineageRequest(t, root, ledger, lineageTestRuntime)
			testWrite(t, root, tc.path, []byte(tc.document))
			testWrite(t, root, lineageTestManifest, []byte("invalid downstream JSON"))
			checkLineageReport(t, request, lineageFinding(tc.rule, tc.message))
		})
	}
}

//nolint:gocognit // This test checks the complete reference comparison in one fixture.
func TestSDLLineageUnsafeLedgerBoundary(t *testing.T) {
	const message = "ledger validation failed: missing or unsafe repository artifact '" + lineageTestLedger + "'"
	for _, kind := range []string{"escaping-link", "fifo"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, lineageTestLedger)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if kind == "fifo" {
				if err := unix.Mkfifo(path, 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				outside := t.TempDir()
				testWrite(t, outside, "ledger.json", []byte("{}"))
				if err := os.Symlink(filepath.Join(outside, "ledger.json"), path); err != nil {
					t.Fatal(err)
				}
			}
			checkLineageReport(t, ResearchRequest{Tool: lineageTestTool, Root: root}, lineageFinding("lineage-ledger-invalid", message))
		})
	}
}

func TestSDLLineageObserverFailuresBoundary(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"observer-crash", "exit 23", "observer execution failed"},
		{"observer-noisy", `printf 'diagnostic\n' >&2`, "observer execution failed"},
		{"unclosed-runtime-record", `case "$request" in
  *'"operation":"check-contract-fixture"'*)
    printf '%s\n' '{"version":1,"operation":"check-contract-fixture","result":{}}' ;;
  *'"operation":"runtime-families"'*)
    printf '%s\n' '{"version":1,"operation":"runtime-families","result":{"runtime_families":[{"collection":"hidden","identity":"id","children":[],"override":"ignored"}]}}' ;;
esac`, "runtime"},
		{"unmatched-response", `printf '%s\n' '{"version":1,"operation":"runtime-families","result":{"runtime_families":[]}}'`, "response does not match the request"},
		{"observer-pinned-digest", "exit 0", "SHA-256 mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, ledger := seedLineageRepo(t)
			request := lineageRequest(t, root, ledger, lineageTestRuntime)
			request.ObserverPath, request.ObserverSHA256 = claimTestObserver(t, tc.body)
			if tc.name == "observer-pinned-digest" {
				request.ObserverSHA256 = strings.Repeat("0", 64)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			report, err := CheckResearch(ctx, request)
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(report.Findings) != 0 {
				t.Errorf("observer failure must return an operational error containing %q, got report %+v and error %v", tc.want, report, err)
			}
		})
	}
}
