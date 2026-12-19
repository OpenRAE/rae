package capture

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func testOffer(changes map[string]any) map[string]any {
	offer := map[string]any{
		"offer_id": "file", "output_contract": "whole-file-v1", "field_selectors": []string{}, "artifact_roles": []string{"observation"},
		"media_types": []string{"application/octet-stream"}, "capture_kind": "artifact", "source_classes": []string{"*"}, "source_refs": []string{"nodes.source"},
		"scopes": []string{"network"}, "scope_refs": []string{"nodes.scope"}, "channel_kinds": []string{"file-artifact"}, "channel_refs": []string{"channel"},
		"window_kinds": []string{"run"}, "integrity_modes": []string{"sha256-digest"}, "sensitivity": "internal", "availability": "available", "fidelity": "complete",
		"disclosure": "full", "retention_policy_refs": []string{"keep"}, "export_policy": "not-required",
	}
	maps.Copy(offer, changes)
	return offer
}

func testDimensions() Dimensions {
	return Dimensions{
		OutputContract: "whole-file-v1", ArtifactRoles: []string{"observation"}, MediaTypes: []string{"application/octet-stream"}, CaptureKind: "artifact",
		SourceRefs: []string{"nodes.source"}, Scopes: []string{"network"}, ScopeRefs: []string{"nodes.scope"}, ChannelRefs: []string{"channel"},
		WindowKinds: []string{"run"}, IntegrityModes: []string{"sha256-digest"}, Sensitivity: "internal", Disclosure: "full", RetentionPolicyRefs: []string{"keep"}, ExportPolicy: "not-required",
	}
}

func offerFailures(t *testing.T, dimensions Dimensions, offers ...map[string]any) []string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"capture_offers": offers})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseOffers(raw, 10_000)
	if err != nil {
		t.Fatal(err)
	}
	failures, err := parsed.Failures(dimensions)
	if err != nil {
		t.Fatal(err)
	}
	return failures
}

func TestOneOfferMustCoverEveryDimension(t *testing.T) {
	if failures := offerFailures(t, testDimensions(), testOffer(nil)); len(failures) != 0 {
		t.Fatal("complete offer refused", failures)
	}
	for name, test := range map[string]struct {
		change  map[string]any
		failure string
	}{
		"contract":  {map[string]any{"output_contract": "participant-behavior-history-event-stream-v1"}, "output-contract-mismatch"},
		"media":     {map[string]any{"media_types": []string{"application/vnd.tcpdump.pcap"}}, "media-type-mismatch"},
		"fidelity":  {map[string]any{"fidelity": "lossy"}, "fidelity-insufficient"},
		"available": {map[string]any{"availability": "unavailable"}, "availability-insufficient"},
		"window":    {map[string]any{"window_kinds": []string{"task"}}, "window-mismatch"},
		"retention": {map[string]any{"retention_policy_refs": []string{"drop"}}, "retention-mismatch"},
		"redaction": {map[string]any{"redaction_policy": "mask"}, "redaction-policy-mismatch"},
		"scope ref": {map[string]any{"scope_refs": []string{"*"}}, "scope-ref-mismatch"},
	} {
		t.Run(name, func(t *testing.T) {
			if failures := offerFailures(t, testDimensions(), testOffer(test.change)); !slices.Equal(failures, []string{test.failure}) {
				t.Fatal("offer failures =", failures, "want", test.failure)
			}
		})
	}
	if failures := offerFailures(t, testDimensions(), testOffer(map[string]any{"source_refs": []string{"other"}}), testOffer(map[string]any{"scope_refs": []string{"other"}})); len(failures) != 1 {
		t.Fatal("separate offers were combined", failures)
	}
	if failures := offerFailures(t, testDimensions()); !slices.Equal(failures, []string{"offer-missing"}) {
		t.Fatal("missing offers =", failures)
	}
}

func TestOfferWorkIsBounded(t *testing.T) {
	raw, err := json.Marshal(map[string]any{"capture_offers": []any{testOffer(nil)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ParseOffers(raw, 3); err == nil {
		t.Fatal("offer preparation exceeded its work limit")
	}
	parsed, err := ParseOffers(raw, 40)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = parsed.Failures(testDimensions()); err != nil {
		t.Fatal(err)
	}
	if _, err = parsed.Failures(testDimensions()); err == nil {
		t.Fatal("repeated matching exceeded its work limit")
	}
	if _, err = ParseOffers([]byte(`{"capture_offers":{}}`), 100); err == nil {
		t.Fatal("malformed offers admitted")
	}
}

func TestSpecDimensionsProjectEveryGovernedTerm(t *testing.T) {
	const source = `{"capture_windows":[{"window_id":"w","window_kind":"run"},{"window_id":"x","window_kind":"run"}],"capture_requirements":{"file":{"requirement_id":"file","capture_kind":"artifact","capture_scope":"network","channel_ref":{"ref_kind":"measurement-channel","ref_id":"channel"},"window_refs":["w","x"],"expected_media_types":["application/octet-stream"],"required_artifact_roles":["observation"],"output_contract":"whole-file-v1","field_selectors":[],"sensitivity":"internal","integrity_requirements":["none","sha256-digest"],"retention_policy":"keep"}}}`
	var spec binding.ExperimentCaptureSpecV1
	if err := json.Unmarshal([]byte(source), &spec); err != nil {
		t.Fatal(err)
	}
	projected, err := SpecDimensions(spec)
	if err != nil {
		t.Fatal(err)
	}
	dimensions := projected["file"]
	dimensions.SourceRefs, dimensions.ScopeRefs = []string{"nodes.source"}, []string{"nodes.scope"}
	if failures := offerFailures(t, dimensions, testOffer(nil)); len(failures) != 0 || !slices.Equal(dimensions.WindowKinds, []string{"run"}) || !slices.Equal(dimensions.IntegrityModes, []string{"sha256-digest"}) {
		t.Fatal("projected dimensions differ", dimensions, failures)
	}
	for _, change := range []struct{ old, replacement string }{{`"window_refs":["w","x"]`, `"window_refs":["missing"]`}, {`"window_id":"x"`, `"window_id":"w"`}} {
		var changed binding.ExperimentCaptureSpecV1
		if err := json.Unmarshal([]byte(strings.Replace(source, change.old, change.replacement, 1)), &changed); err != nil {
			t.Fatal(err)
		}
		if _, err := SpecDimensions(changed); err == nil {
			t.Fatal("unresolved capture window admitted", change.replacement)
		}
	}
}
