package governance

import (
	"strings"
	"testing"
)

type formalSemanticFixture struct{ protocol, corpus, snapshot, analysis *mapping }

func TestFormalValidationRejectsInvalidProtocolAndExecutionJoins(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, rule string
		edit       func(formalSemanticFixture)
	}{
		{"protocol-revision", "protocol-scope", func(f formalSemanticFixture) { f.protocol.set("revision", "unregistered") }},
		{"evidence-vocabulary", "evidence-status", func(f formalSemanticFixture) { f.protocol.set("evidence_status_values", []any{"proved"}) }},
		{"claim-evidence", "claim-evidence", func(f formalSemanticFixture) {
			object(dslRows(f.protocol.get("claim_classes"))[0]).set("allowed_evidence", []any{})
		}},
		{"claim-status", "evidence-status", func(f formalSemanticFixture) {
			object(dslRows(f.protocol.get("claim_classes"))[0]).set("expected_evidence_status", "proved")
		}},
		{"participant-references", "participant-fixtures", func(f formalSemanticFixture) {
			row := object(dslRows(f.protocol.get("participant_obligations"))[0])
			row.set("positive_test_ref", "outside.py::missing")
			row.set("negative_test_ref", "outside.py::missing")
		}},
		{"empty-corpus", "case-count", func(f formalSemanticFixture) { f.corpus.set("cases", []any{}) }},
		{"duplicate-case", "case-ids", func(f formalSemanticFixture) {
			rows := dslRows(f.corpus.get("cases"))
			f.corpus.set("cases", append(rows, rows[0]))
		}},
		{"unknown-claim", "case-claim", func(f formalSemanticFixture) {
			object(dslRows(f.corpus.get("cases"))[0]).set("claim_class_id", "unregistered")
		}},
		{"case-polarity", "case-polarity", func(f formalSemanticFixture) {
			object(dslRows(f.corpus.get("cases"))[0]).set("polarity", "unregistered")
		}},
		{"case-replay-mode", "replay-mode", func(f formalSemanticFixture) {
			object(dslRows(f.corpus.get("cases"))[0]).set("replay_mode", "unregistered")
		}},
		{"unsupported-fixture", "unsupported-case", func(f formalSemanticFixture) {
			object(dslRows(f.corpus.get("cases"))[0]).set("replay_mode", researchUnsupported)
		}},
		{"snapshot-protocol", "snapshot-revision", func(f formalSemanticFixture) { f.snapshot.set("protocol_revision", "unregistered") }},
		{"unfinished-execution", "execution-status", func(f formalSemanticFixture) { f.snapshot.set("execution_status", "running") }},
		{"mutable-revision", "revision-pin", func(f formalSemanticFixture) { f.snapshot.set(dslHistoricalRevision, "dev") }},
		{"missing-commands", "commands", func(f formalSemanticFixture) { f.snapshot.set("commands", []any{}) }},
		{"network-command", "commands", func(f formalSemanticFixture) {
			object(dslRows(f.snapshot.get("commands"))[0]).set("network", "enabled")
		}},
		{"missing-observations", "observation-coverage", func(f formalSemanticFixture) { f.snapshot.set(researchObservationsField, []any{}) }},
		{"unknown-observation", "observation-case", func(f formalSemanticFixture) {
			object(dslRows(f.snapshot.get(researchObservationsField))[0]).set("case_id", "unregistered")
		}},
		{"observation-execution", "observation-join", func(f formalSemanticFixture) {
			object(dslRows(f.snapshot.get(researchObservationsField))[0]).set("execution_id", "different")
		}},
		{"observation-replayability", "observation-replayable", func(f formalSemanticFixture) {
			object(dslRows(f.snapshot.get(researchObservationsField))[0]).set("replayable", false)
		}},
		{"observation-evidence", "observation-evidence", func(f formalSemanticFixture) {
			object(dslRows(f.snapshot.get(researchObservationsField))[0]).set("evidence_refs", []any{})
		}},
		{"participant-collection", "participant-observations", func(f formalSemanticFixture) { f.snapshot.set("participant_observations", nil) }},
		{"unknown-participant", "participant-observation-join", func(f formalSemanticFixture) {
			object(dslRows(f.snapshot.get("participant_observations"))[0]).set("obligation_id", "unregistered")
		}},
		{"participant-execution", "participant-observation-join", func(f formalSemanticFixture) {
			object(dslRows(f.snapshot.get("participant_observations"))[0]).set("execution_id", "different")
		}},
		{"failed-participant", "participant-result", func(f formalSemanticFixture) {
			object(dslRows(f.snapshot.get("participant_observations"))[0]).set("negative_outcome", researchFailed)
		}},
		{"participant-evidence", "participant-observation-evidence", func(f formalSemanticFixture) {
			object(dslRows(f.snapshot.get("participant_observations"))[0]).set("evidence_refs", []any{})
		}},
		{"unsafe-case-path", "case-path", func(f formalSemanticFixture) {
			object(dslRows(f.corpus.get("cases"))[0]).set("fixture_path", "../outside.yaml")
		}},
		{"unexpected-comparison", "case-path", func(f formalSemanticFixture) {
			row := object(dslRows(f.corpus.get("cases"))[0])
			row.set("comparison_fixture_path", row.get("fixture_path"))
		}},
		{"missing-limitation", "case-limit", func(f formalSemanticFixture) {
			object(dslRows(f.corpus.get("cases"))[0]).set("limitation", "")
		}},
		{"duplicate-claim", "claim-coverage", func(f formalSemanticFixture) {
			rows := dslRows(f.protocol.get("claim_classes"))
			f.protocol.set("claim_classes", append(rows, rows[0]))
		}},
		{"duplicate-obligation", "participant-coverage", func(f formalSemanticFixture) {
			rows := dslRows(f.protocol.get("participant_obligations"))
			f.protocol.set("participant_obligations", append(rows, rows[0]))
		}},
		{"unknown-protocol-member", "protocol-shape", func(f formalSemanticFixture) { f.protocol.set("unexpected", true) }},
		{"observation-record", "observation-shape", func(f formalSemanticFixture) { f.snapshot.set(researchObservationsField, []any{nil}) }},
		{"participant-record", "participant-observation-shape", func(f formalSemanticFixture) { f.snapshot.set("participant_observations", []any{nil}) }},
		{"analysis-shape", "analysis-shape", func(f formalSemanticFixture) { f.analysis.set("unexpected", true) }},
		{"analysis-results", "analysis-results", func(f formalSemanticFixture) { f.analysis.set("claim_results", "unregistered") }},
		{"analysis-execution", "analysis-join", func(f formalSemanticFixture) { f.analysis.set("execution_id", "different") }},
		{"analysis-claim-limitations", "claim-limitations", func(f formalSemanticFixture) {
			object(dslRows(f.analysis.get("claim_results"))[0]).set("limitations", []any{})
		}},
		{"analysis-claim-id", "analysis-result-join", func(f formalSemanticFixture) {
			object(dslRows(f.analysis.get("claim_results"))[0]).set("claim_class_id", "unregistered")
		}},
		{"analysis-artifact", "claim-artifact", func(f formalSemanticFixture) {
			object(f.analysis.get("claim")).set("evidence_artifacts", []any{"../outside.json"})
		}},
		{"analysis-disclosure", "analysis-disclosure", func(f formalSemanticFixture) { f.analysis.set("plain_language_outcome", "") }},
		{"unsupported-analysis-promotion", "unsupported-overclaim", func(f formalSemanticFixture) { f.corpus.set("cases", []any{}) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo, err := openRepository("../../../..")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = repo.root.Close() })
			release, err := loadFormalRelease(repo, formalValidationTestManifest)
			if err != nil {
				t.Fatal(err)
			}
			protocol, _ := release.document(researchProtocolField)
			corpus, _ := release.document(formalCorpusField)
			snapshot, _ := release.document(researchSnapshotField)
			analysis, _ := release.document(researchAnalysisField)
			test.edit(formalSemanticFixture{protocol, corpus, snapshot, analysis})
			release.validateProtocol()
			cases := release.validateCorpus()
			release.validateSnapshot(cases)
			release.validateAnalysis()
			for _, finding := range release.findings {
				if finding.RuleID == "formal-validation-"+test.rule {
					return
				}
			}
			t.Fatalf("missing %s refusal: %v", test.rule, release.findings)
		})
	}
}

func TestFormalParticipantReferencesRequirePythonDefinitions(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	testWrite(t, root, "fixture.py", []byte("def positive_case():\n    pass\n"))
	testWrite(t, root, "fixture.txt", []byte("def positive_case():\n    pass\n"))
	repo, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = repo.root.Close() })
	for _, ref := range []string{"fixture.py", "fixture.py::", "fixture.py::positive_case[0]", "fixture.txt::positive_case", "fixture.py::missing", "missing.py::positive_case"} {
		if formalTestRef(repo, ref) {
			t.Errorf("invalid participant reference %q was admitted", ref)
		}
	}
	if !formalTestRef(repo, "fixture.py::positive_case") || !formalTestRef(repo, "fixture.py::group::positive_case") {
		t.Fatal("an existing Python function was not admitted")
	}
	if formalTestRef(repo, "fixture.py::"+strings.Repeat("missing", 200)) {
		t.Fatal("a fabricated long function name was admitted")
	}
}
