package governance

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

const (
	completenessTestTool     = "scientific-scenario-completeness"
	completenessTestSpec     = "specs/sdl/scientific-scenario-completeness.md"
	completenessTestManifest = "contracts/schema-publication-manifest.json"
	completenessTestEvidence = "implementations/python/tests/test_sdl_parser.py"
	completenessTestExample  = "examples/completeness/rev1/valid-sdl-fragment/minimal.sdl.yaml"
	completenessTestContract = "realization-envelope-v1"
	completenessTestSchema   = "contracts/schemas/realization-envelope/realization-envelope-v1.json"
	completenessTestWitness  = "contracts/fixtures/realization-envelope/realization-envelope-v1/valid/generic.json"
)

const completenessTestSummary = `<!-- scientific-completeness-summary:start -->
| Profile | Complete | Blocking required concerns |
| --- | --- | --- |
| ` + "`valid-sdl-fragment`" + ` | yes | none |
| ` + "`deployable-scenario-intent`" + ` | no | ` + "`credential-intent`" + ` |
| ` + "`participant-evaluation-scenario`" + ` | no | ` + "`credential-intent`" + ` |
| ` + "`controlled-experiment-scenario`" + ` | no | ` + "`credential-intent`" + ` |
| ` + "`reproducible-benchmark-study-input`" + ` | no | ` + "`credential-intent`" + ` |
<!-- scientific-completeness-summary:end -->
`

const completenessTestNames = "'controlled-experiment-scenario', 'deployable-scenario-intent', 'participant-evaluation-scenario', "
const completenessTestNameList = "[" + completenessTestNames + "'reproducible-benchmark-study-input', 'valid-sdl-fragment']"
const completenessTestWitnessSource = "{\"witness\":true}\n"
const completenessTestRefusedSource = "{\"witness\":false}\n"
const completenessTestInvalidWitnessMessage = "concern 'substrate-constraints' witness for 'realization-envelope-v1' is not UTF-8 JSON within the decoder limits"

type completenessTestRecord = map[string]any

type completenessTestObservation struct {
	Taxonomy   completenessTestRecord   `json:"taxonomy"`
	Assessment completenessTestRecord   `json:"assessment"`
	Profiles   []completenessTestRecord `json:"profiles"`
	Revision   string                   `json:"assessment_revision"`
}

func TestScientificCompletenessPolicyReference(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*testing.T, string, *completenessTestObservation)
		want   []Finding
	}{
		{name: "accepted"},
		{name: "incomplete-profile-set", mutate: completenessTestDropProfile, want: []Finding{
			{RuleID: "scientific-completeness-profile-set", Message: "REV1 profiles must exactly match " + completenessTestNameList +
				"; got [" + completenessTestNames + "'valid-sdl-fragment']"},
		}},
		{name: "missing-evidence", mutate: completenessRemove(completenessTestEvidence), want: []Finding{
			completenessFinding("scientific-completeness-evidence-missing", completenessTestEvidence,
				"concern 'source-profile-validity' evidence path is missing or escapes the repository"),
		}},
		{name: "wrong-published-evidence-path", mutate: completenessWrongPublishedPath, want: []Finding{
			completenessFinding("scientific-completeness-contract-evidence-mismatch", completenessTestSchema,
				"concern 'substrate-constraints' contract 'realization-envelope-v1' must cite its published schema path 'contracts/README.md'"),
		}},
		{name: "malformed-manifest", mutate: completenessRemove(completenessTestManifest), want: []Finding{
			{RuleID: "scientific-completeness-manifest-invalid", Message: "cannot validate contract evidence against publication manifest: " +
				"schema publication manifest is missing: " + completenessTestManifest},
		}},
		// test_issue_1678_sweep_t.py checks that decoder failures omit the overflowing literal.
		{name: "manifest-integer-too-long", mutate: completenessWrite(completenessTestManifest, completenessLargeInteger()), want: []Finding{
			{RuleID: "scientific-completeness-manifest-invalid", Message: "cannot validate contract evidence against publication manifest: " +
				"schema publication manifest is not valid JSON: schema publication JSON contains an integer beyond the digit limit"},
		}},
		{name: "complete-and-incomplete-examples", mutate: completenessExamples, want: []Finding{
			{RuleID: "scientific-completeness-example-required", Message: "complete profile 'valid-sdl-fragment' requires a minimal example"},
			{RuleID: "scientific-completeness-example-overclaim", Message: "incomplete profile 'deployable-scenario-intent' must not present an example as completeness evidence"},
		}},
		{name: "missing-example", mutate: completenessRemove(completenessTestExample), want: []Finding{
			completenessFinding("scientific-completeness-example-missing", completenessTestExample,
				"profile 'valid-sdl-fragment' example is missing or escapes the repository"),
		}},
		{name: "eroded-nonclaims", mutate: completenessNonclaims, want: []Finding{
			{RuleID: "scientific-completeness-nonclaim-coverage", Message: "REV1 explicit non-claims must cover: " +
				"['backend conformance', 'behavioral equivalence', 'deployability', 'reproducibility']"},
		}},
		{name: "reader-summary-drift", mutate: completenessRemove(completenessTestSpec), want: []Finding{completenessSummaryFinding()}},
		{name: "required-exclusion", mutate: completenessExclusion, want: []Finding{
			{RuleID: "scientific-completeness-example-overclaim", Message: "incomplete profile 'valid-sdl-fragment' must not present an example as completeness evidence"},
			completenessSummaryFinding(),
			{RuleID: "scientific-completeness-required-exclusion", Message: "deliberately excluded concerns cannot satisfy required profile rows: source-profile-validity"},
		}},
		{name: "missing-witness", mutate: completenessRemove(completenessTestWitness), want: []Finding{completenessMissingWitness()}},
		{name: "escaping-witness", mutate: completenessEscapeWitness, want: []Finding{completenessMissingWitness()}},
		{name: "special-file-witness", mutate: completenessFIFOWitness, want: []Finding{completenessMissingWitness()}},
		{name: "witness-is-not-json", mutate: completenessWrite(completenessTestWitness, "{\n"), want: []Finding{
			completenessFinding("scientific-completeness-witness-invalid", completenessTestWitness,
				"concern 'substrate-constraints' witness for 'realization-envelope-v1' is not valid JSON: "+
					"Expecting property name enclosed in double quotes: line 2 column 1 (char 2)"),
		}},
		{name: "witness-integer-too-long", mutate: completenessWrite(completenessTestWitness, completenessLargeInteger()), want: []Finding{
			completenessUndecodableWitness(),
		}},
		{name: "witness-nesting-too-deep", mutate: completenessWrite(completenessTestWitness,
			`{"value":`+strings.Repeat("[", 100_000)+strings.Repeat("]", 100_000)+"}"), want: []Finding{
			completenessUndecodableWitness(),
		}},
		{name: "witness-is-not-utf8", mutate: completenessWrite(completenessTestWitness, "{\"value\":\"\xff\"}"), want: []Finding{
			completenessUndecodableWitness(),
		}},
		{name: "nonconforming-witness", mutate: completenessWrite(completenessTestWitness, completenessTestRefusedSource), want: []Finding{
			completenessFinding("scientific-completeness-witness-nonconforming", completenessTestWitness,
				"concern 'substrate-constraints' witness does not conform to 'realization-envelope-v1': synthetic contract diagnostic"),
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := completenessTestTree(t)
			observation := newCompletenessTestObservation()
			if test.mutate != nil {
				test.mutate(t, root, &observation)
			}
			observer, digest := completenessTestObserver(t, observation)
			request := ResearchRequest{Tool: completenessTestTool, Root: root, ObserverPath: observer, ObserverSHA256: digest}
			checkClaimTestReport(t, request, test.want...)
		})
	}
}

func completenessFinding(rule, path, message string) Finding {
	return Finding{RuleID: rule, Path: &path, Message: message}
}

func completenessSummaryFinding() Finding {
	return completenessFinding("scientific-completeness-summary-drift", completenessTestSpec,
		"normative reader-facing outcome table does not match the computed profile outcomes")
}

func completenessMissingWitness() Finding {
	return completenessFinding("scientific-completeness-witness-missing", completenessTestWitness,
		"concern 'substrate-constraints' satisfiability witness is missing or escapes the repository")
}

func completenessUndecodableWitness() Finding {
	return completenessFinding("scientific-completeness-witness-invalid", completenessTestWitness, completenessTestInvalidWitnessMessage)
}

func completenessLargeInteger() string {
	return `{"value":` + strings.Repeat("1", 5_000) + "}"
}

func completenessTestTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range map[string]string{
		completenessTestSpec:     completenessTestSummary,
		completenessTestEvidence: "example test file\n",
		completenessTestExample:  "schema_version: raes/sdl/v1\nname: minimal\n",
		completenessTestSchema:   "{}\n",
		completenessTestWitness:  completenessTestWitnessSource,
	} {
		testWrite(t, root, name, []byte(content))
	}
	completenessTestPublication(t, root, completenessTestSchema)
	return root
}

func completenessTestPublication(t *testing.T, root, schemaPath string) {
	t.Helper()
	manifest := `{"schema_version":"schema-publication-manifest/v1","schemas":[{"contract_id":"realization-envelope-v1","schema_path":%q}]}`
	testWrite(t, root, completenessTestManifest, fmt.Appendf(nil, manifest, schemaPath))
}

func newCompletenessTestObservation() completenessTestObservation {
	const family = "scientific-scenario-completeness"
	const revision = "2026-10-31"
	const source = "source-profile-validity"
	const accountConcern = "credential-intent"
	const substrate = "substrate-constraints"
	profiles, outcomes := completenessTestProfiles(source, accountConcern, substrate)
	concerns := []completenessTestRecord{
		{"concern_id": source, "title": "Source validity", "definition": "The input follows a governed profile.", "semantic_owner": "Parser"},
		{"concern_id": accountConcern, "title": "Credential intent", "definition": "Account intent is declared.", "semantic_owner": "SDL"},
		{"concern_id": substrate, "title": "Substrate constraints", "definition": "The substrate has constraints.", "semantic_owner": "Realization"},
	}
	assessment := []completenessTestRecord{
		{"concern_id": source, "status": "implemented", "limitation": "Limited to SDL.", "evidence": []completenessTestRecord{
			{"kind": "test", "path": completenessTestEvidence, "claim": "Parser admission coverage."},
		}},
		{"concern_id": accountConcern, "status": "partial", "limitation": "Some capabilities remain unresolved.", "issue_refs": []string{"#673"}},
		{"concern_id": substrate, "status": "external-contract", "limitation": "Backend-specific.", "external_contract_refs": []string{completenessTestContract},
			"binding_obligation": "Bind the realization envelope.", "satisfiability_witness_refs": map[string]string{completenessTestContract: completenessTestWitness},
			"evidence": []completenessTestRecord{
				{"kind": "contract", "path": completenessTestSchema, "contract_id": completenessTestContract, "claim": "Backend realization boundary."},
			}},
	}
	return completenessTestObservation{
		Revision: revision, Profiles: outcomes,
		Taxonomy: completenessTestRecord{"schema_version": "scientific-completeness-taxonomy/v1",
			"profile_family": family, "revision": "rev1", "concerns": concerns, "profiles": profiles},
		Assessment: completenessTestRecord{"schema_version": "scientific-completeness-assessment/v1",
			"profile_family": family, "taxonomy_revision": "rev1", "assessment_revision": revision,
			"assessed_on": revision, "concerns": assessment},
	}
}

func completenessTestProfiles(source, credential, substrate string) ([]completenessTestRecord, []completenessTestRecord) {
	ids := []string{"valid-sdl-fragment", "deployable-scenario-intent", "participant-evaluation-scenario",
		"controlled-experiment-scenario", "reproducible-benchmark-study-input"}
	var profiles, outcomes []completenessTestRecord
	for index, id := range ids {
		blockers, examples := []string{credential}, []string{}
		dispositions := map[string]string{source: "required", credential: "required", substrate: "required"}
		if index == 0 {
			blockers, examples = []string{}, []string{completenessTestExample}
			dispositions[credential] = "excluded"
		}
		profiles = append(profiles, completenessTestRecord{
			"profile_id": id, "title": "Fixture profile", "intended_claim": "The named profile.",
			"dispositions": dispositions, "example_refs": examples,
			"explicit_non_claims": []string{"No deployability, reproducibility, backend conformance, or behavioral equivalence claim."},
		})
		outcomes = append(outcomes, completenessTestRecord{"profile_id": id, "complete": len(blockers) == 0, "blocking_concerns": blockers})
	}
	return profiles, outcomes
}

func completenessTestObserver(t *testing.T, observation completenessTestObservation) (string, string) {
	t.Helper()
	// The witness response depends on the exact bytes, kind, and contract forwarded by the checker.
	accept := base64.StdEncoding.EncodeToString([]byte(completenessTestWitnessSource))
	refuse := base64.StdEncoding.EncodeToString([]byte(completenessTestRefusedSource))
	body := fmt.Sprintf(`case "$request" in
  *'"operation":"evaluate-completeness"'*)
    case "$request" in *'"input":{}'*) /bin/cat evaluation.json ;; *) exit 98 ;; esac ;;
  *'"operation":"check-contract-fixture"'*)
    case "$request" in *'"contract_id":"realization-envelope-v1"'*) ;; *) exit 98 ;; esac
    case "$request" in *'"kind":"valid"'*) ;; *) exit 98 ;; esac
    case "$request" in
      *'"document":"%s"'*) printf '%%s\n' '{"version":1,"operation":"check-contract-fixture","result":{}}' ;;
      *'"document":"%s"'*) printf '%%s\n' '{"version":1,"operation":"check-contract-fixture","refusal":{"code":"invalid-input","message":"synthetic contract diagnostic","diagnostics":[]}}' ;;
      *) exit 98 ;;
    esac ;;
  *) exit 98 ;;
esac`, accept, refuse)
	observer, digest := claimTestObserver(t, body)
	response, err := json.Marshal(map[string]any{"version": 1, "operation": "evaluate-completeness", "result": observation})
	if err != nil {
		t.Fatal(err)
	}
	testWrite(t, filepath.Dir(observer), "evaluation.json", response)
	return observer, digest
}

func completenessTestDropProfile(t *testing.T, root string, observation *completenessTestObservation) {
	t.Helper()
	profiles := completenessTestRows(t, observation.Taxonomy, "profiles")
	observation.Taxonomy["profiles"] = profiles[:4]
	observation.Profiles = observation.Profiles[:4]
	before, _, found := strings.Cut(completenessTestSummary, "| `reproducible-benchmark-study-input`")
	if !found {
		t.Fatal("summary fixture is missing the profile to remove")
	}
	testWrite(t, root, completenessTestSpec, []byte(before+"<!-- scientific-completeness-summary:end -->\n"))
}

func completenessTestRows(t *testing.T, record completenessTestRecord, member string) []completenessTestRecord {
	t.Helper()
	rows, ok := record[member].([]completenessTestRecord)
	if !ok {
		t.Fatalf("test fixture member %q has type %T, want a list of records", member, record[member])
	}
	return rows
}

func completenessRemove(name string) func(*testing.T, string, *completenessTestObservation) {
	return func(t *testing.T, root string, _ *completenessTestObservation) {
		t.Helper()
		if err := os.Remove(filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
}

func completenessWrongPublishedPath(t *testing.T, root string, _ *completenessTestObservation) {
	t.Helper()
	completenessTestPublication(t, root, "contracts/README.md")
}

func completenessExamples(t *testing.T, _ string, observation *completenessTestObservation) {
	t.Helper()
	profiles := completenessTestRows(t, observation.Taxonomy, "profiles")
	profiles[0]["example_refs"] = []string{}
	profiles[1]["example_refs"] = []string{completenessTestExample}
}

func completenessNonclaims(t *testing.T, _ string, observation *completenessTestObservation) {
	t.Helper()
	for _, profile := range completenessTestRows(t, observation.Taxonomy, "profiles") {
		profile["explicit_non_claims"] = []string{"No additional claim."}
	}
}

func completenessExclusion(t *testing.T, _ string, observation *completenessTestObservation) {
	t.Helper()
	concern := completenessTestRows(t, observation.Assessment, "concerns")[0]
	concern["status"] = "deliberately-excluded"
	concern["exclusion_rationale"] = "Source validity is outside the trial fixture scope."
	for index, outcome := range observation.Profiles {
		outcome["complete"] = false
		outcome["blocking_concerns"] = []string{"credential-intent", "source-profile-validity"}
		if index == 0 {
			outcome["blocking_concerns"] = []string{"source-profile-validity"}
		}
	}
}

func completenessEscapeWitness(t *testing.T, root string, observation *completenessTestObservation) {
	t.Helper()
	completenessRemove(completenessTestWitness)(t, root, observation)
	outside := t.TempDir()
	testWrite(t, outside, "witness.json", []byte(completenessTestWitnessSource))
	if err := os.Symlink(filepath.Join(outside, "witness.json"), filepath.Join(root, completenessTestWitness)); err != nil {
		t.Fatal(err)
	}
}

func completenessFIFOWitness(t *testing.T, root string, observation *completenessTestObservation) {
	t.Helper()
	completenessRemove(completenessTestWitness)(t, root, observation)
	if err := unix.Mkfifo(filepath.Join(root, completenessTestWitness), 0o600); err != nil {
		t.Fatal(err)
	}
}

func completenessWrite(name, content string) func(*testing.T, string, *completenessTestObservation) {
	return func(t *testing.T, root string, _ *completenessTestObservation) {
		t.Helper()
		testWrite(t, root, name, []byte(content))
	}
}

func TestScientificCompletenessRefusesObserverWithWrongPin(t *testing.T) {
	root := completenessTestTree(t)
	observer, digest := completenessTestObserver(t, newCompletenessTestObservation())
	tampered := fmt.Sprintf("%064d", 0)
	if digest == tampered {
		t.Fatal("fixture digest equals the incorrect pin")
	}
	request := ResearchRequest{Tool: completenessTestTool, Root: root, ObserverPath: observer, ObserverSHA256: tampered}
	report, err := CheckResearch(t.Context(), request)
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("incorrect observer pin: report %+v, error %v", report, err)
	}
}
