package governance

import "testing"

func TestFormalRetestRejectsUnboundHistoricalAndProductionEvidence(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, rule string
		edit       func(*mapping)
	}{
		{"mutable-revision", "revision-pin", func(s *mapping) { s.set("raes_revision", "dev") }},
		{"missing-versions", "version-disclosure", func(s *mapping) { s.set("versions", newMapping()) }},
		{"missing-commands", "commands", func(s *mapping) { s.set("commands", nil) }},
		{"missing-participants", "participant-observation-coverage", func(s *mapping) { s.set("participant_observations", []any{}) }},
		{"failed-participant", "participant-observation-join", func(s *mapping) {
			object(dslRows(s.get("participant_observations"))[0]).set("positive_outcome", researchFailed)
		}},
		{"baseline-pin", formalBaselineSelection, func(s *mapping) { object(s.get("baseline")).set(formalReleaseSHAField, "unpinned") }},
		{"baseline-execution", formalBaselineSelection, func(s *mapping) { object(s.get("baseline")).set("execution_id", "different") }},
		{"baseline-revision", formalBaselineSelection, func(s *mapping) { object(s.get("baseline")).set(formalReleaseRevisionField, "different") }},
		{"unexplained-deviation", formalBaselineDrift, func(s *mapping) { s.set("deviations", []any{newMapping()}) }},
		{"duplicate-observation", "observation-coverage", func(s *mapping) {
			rows := dslRows(s.get(researchObservationsField))
			s.set(researchObservationsField, append(rows, rows[0]))
		}},
		{"observation-execution", "observation-join", func(s *mapping) {
			object(dslRows(s.get(researchObservationsField))[0]).set("execution_id", "different")
		}},
		{"observation-replayability", "observation-replayable", func(s *mapping) { object(dslRows(s.get(researchObservationsField))[0]).set("replayable", false) }},
		{"observation-limitations", "observation-evidence", func(s *mapping) { object(dslRows(s.get(researchObservationsField))[0]).set("limitations", []any{}) }},
		{"unknown-observation", "observation-case", func(s *mapping) { object(dslRows(s.get(researchObservationsField))[0]).set("case_id", "unregistered") }},
		{"fabricated-envelope", formalProductionJoin, func(s *mapping) {
			object(dslRows(s.get(researchObservationsField))[0]).set("evidence_profile", "invented")
		}},
		{"historical-outcome", "replay-drift", func(s *mapping) {
			object(dslRows(s.get(researchObservationsField))[0]).set(formalOutcomeField, "different")
		}},
		{"missing-production-evidence", formalProductionJoin, func(s *mapping) {
			rows := dslByID(dslRows(s.get(researchObservationsField)), "case_id")
			rows["finite-domain-satisfiable-v2"].set(formalEvidencePathField, "missing.json")
		}},
		{"production-artifact-pin", formalProductionJoin, func(s *mapping) {
			rows := dslByID(dslRows(s.get(researchObservationsField)), "case_id")
			rows["finite-domain-satisfiable-v2"].set("evidence_artifact_sha256", "unpinned")
		}},
		{"production-source", formalProductionJoin, func(s *mapping) {
			rows := dslByID(dslRows(s.get(researchObservationsField)), "case_id")
			rows["finite-domain-satisfiable-v2"].set("source_digest", "different")
		}},
		{"production-command", formalProductionCommand, func(s *mapping) {
			rows := dslByID(dslRows(s.get("commands")), "command_id")
			rows["finite-domain-satisfiable-v2"].set("argv", []any{"unregistered"})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo, err := openRepository("../../../..")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = repo.root.Close() })
			release, err := loadFormalRelease(repo, formalValidationTestDir+"bundles/retest-v74.json")
			if err != nil {
				t.Fatal(err)
			}
			snapshot, _ := release.document(researchSnapshotField)
			test.edit(snapshot)
			release.validateProtocol()
			cases := release.validateCorpus()
			release.validateSnapshot(cases)
			for _, finding := range release.findings {
				if finding.RuleID == "formal-validation-"+test.rule {
					return
				}
			}
			t.Fatalf("missing %s refusal: %v", test.rule, release.findings)
		})
	}
}
