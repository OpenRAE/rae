package governance

import "testing"

func TestSpecificationCoverageRejectsInvalidProtocolAndStageJoins(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, rule string
		edit       func(*specificationBundle)
	}{
		{"network-access", "execution-rules", func(b *specificationBundle) {
			object(b.protocol.get("execution_rules")).set("normal_execution_network_access", true)
		}},
		{"empty-claim", "protocol-shape", func(b *specificationBundle) { b.protocol.set("claim", "") }},
		{"classification-rules", "classifications", func(b *specificationBundle) { b.protocol.set("classification_rules", newMapping()) }},
		{"missing-strata", "strata", func(b *specificationBundle) { b.protocol.set("coverage_strata", []any{}) }},
		{"source-floor", "strata", func(b *specificationBundle) {
			object(dslRows(b.protocol.get("coverage_strata"))[0]).set("minimum_sources", 10000)
		}},
		{"source-stratum", researchSourcesField, func(b *specificationBundle) {
			object(dslRows(b.protocol.get(researchSourcesField))[0]).set("stratum_id", "unregistered")
		}},
		{"source-pin", researchSourcesField, func(b *specificationBundle) {
			object(dslRows(b.protocol.get(researchSourcesField))[0]).set("content_sha256", "unpinned")
		}},
		{"source-path", "source-path", func(b *specificationBundle) {
			object(dslRows(b.protocol.get(researchSourcesField))[0]).set("artifact_path", "../outside.md")
		}},
		{"request-sources", "requests", func(b *specificationBundle) {
			object(dslRows(b.protocol.get("requests"))[0]).set(researchSourceRefs, []any{})
		}},
		{"request-stratum", "requests", func(b *specificationBundle) {
			object(dslRows(b.protocol.get("requests"))[0]).set("stratum_id", "unregistered")
		}},
		{"concept-request", "concepts", func(b *specificationBundle) {
			object(dslRows(b.protocol.get("concepts"))[0]).set("request_id", "unregistered")
		}},
		{"concept-carrier", "concepts", func(b *specificationBundle) {
			object(dslRows(b.protocol.get("concepts"))[0]).set("expected_carrier_id", "unregistered")
		}},
		{"concept-stages", "concepts", func(b *specificationBundle) {
			object(dslRows(b.protocol.get("concepts"))[0]).set(researchArtifactStageIDs, []any{"unregistered"})
		}},
		{"load-bearing-type", "concepts", func(b *specificationBundle) {
			object(dslRows(b.protocol.get("concepts"))[0]).set("load_bearing", "yes")
		}},
		{"expected-classification", "classification-boundary", func(b *specificationBundle) {
			object(dslRows(b.protocol.get("concepts"))[0]).set("expected_classification", "unregistered")
		}},
		{"load-bearing-classification", "classification-boundary", func(b *specificationBundle) {
			row := object(dslRows(b.protocol.get("concepts"))[0])
			row.set("expected_classification", researchMissing)
			row.set("load_bearing", true)
		}},
		{"snapshot-protocol", "snapshot-join", func(b *specificationBundle) { b.snapshot.set("protocol_revision", "unregistered") }},
		{"unfinished-execution", "snapshot-status", func(b *specificationBundle) { b.snapshot.set("execution_status", "running") }},
		{"result-classification", "classifications", func(b *specificationBundle) {
			object(dslRows(b.snapshot.get("concept_results"))[0]).set("classification", "unregistered")
		}},
		{"missing-typed-evidence", "typed-evidence", func(b *specificationBundle) {
			object(dslRows(b.snapshot.get("concept_results"))[0]).set("typed_pointer", nil)
		}},
		{"stage-strength", "stage-coverage", func(b *specificationBundle) {
			row := object(dslRows(b.snapshot.get("concept_results"))[0])
			object(dslRows(row.get("stage_results"))[0]).set("validation_strength", "unregistered")
		}},
		{"stage-artifact", "artifact-path", func(b *specificationBundle) {
			row := object(dslRows(b.snapshot.get("concept_results"))[0])
			object(dslRows(row.get("stage_results"))[0]).set("artifact_path", "unregistered.yaml")
		}},
		{"load-bearing-stage", "load-bearing-stages", func(b *specificationBundle) {
			row := object(dslRows(b.snapshot.get("concept_results"))[0])
			object(dslRows(row.get("stage_results"))[0]).set("outcome", researchFailed)
		}},
		{"implementation-path", "implementation-identity", func(b *specificationBundle) {
			object(dslRows(b.snapshot.get("implementation_surfaces"))[0]).set(researchPathField, "unregistered")
		}},
		{"implementation-pin", "implementation-identity", func(b *specificationBundle) {
			object(dslRows(b.snapshot.get("implementation_surfaces"))[0]).set("content_sha256", "unpinned")
		}},
		{"archive-path", "artifact-path", func(b *specificationBundle) {
			object(dslRows(b.snapshot.get("artifacts"))[0]).set(researchPathField, "../outside.py")
		}},
		{"archive-pin", "artifact-digest", func(b *specificationBundle) {
			object(dslRows(b.snapshot.get("artifacts"))[0]).set("sha256", "unpinned")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo, err := openRepository(specificationCoverageTestRepository)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = repo.root.Close() })
			bundle, err := loadSpecificationBundle(repo, specificationCoverageTestRelease)
			if err != nil {
				t.Fatal(err)
			}
			test.edit(bundle)
			bundle.validateProtocol()
			bundle.validateSnapshot()
			for _, finding := range bundle.findings {
				if finding.RuleID == "specification-coverage-"+test.rule {
					return
				}
			}
			t.Fatalf("missing %s refusal: %v", test.rule, bundle.findings)
		})
	}
}
