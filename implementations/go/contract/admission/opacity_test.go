package admission

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

func TestOpacityCarrierAndEvidence(t *testing.T) {
	e := boundTestOwner(t)
	for _, test := range []struct{ id, rule, name string }{
		{"participant-opacity-analysis-input-v1", "participant-opacity-finite-carrier-counts", "opaque-pair"},
		{"participant-opacity-model-check-input-v1", "participant-opacity-model-check-graph-joins", "opaque-transition-model"},
		{"participant-opacity-analysis-evidence-v1", "participant-opacity-evidence-joins", "bounded-counterexample"},
		{"participant-opacity-model-check-evidence-v1", "participant-opacity-model-check-evidence-joins", "opaque-transition-model"},
	} {
		t.Run(test.id, func(t *testing.T) {
			v := fixtureObject(t, "fixtures/formal-analysis/"+test.id+"/valid/"+test.name+".json")
			rule, ok := e.checker(test.rule)
			if !ok {
				t.Fatal("missing rule", test.rule)
			}
			if err := rule.check(validation.Invocation{Instance: v}); err != nil {
				t.Fatal(err)
			}
			alterOpacityCountOrDigest(v)
			if err := rule.check(validation.Invocation{Instance: v}); err == nil {
				t.Error("accepted inconsistent counts or checker digest")
			}
		})
	}
}

func TestOpacityEvidenceBoundsDiagnostics(t *testing.T) {
	owner := boundTestOwner(t)
	limits := ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}
	for _, test := range []struct{ id, fixture, unsupportedProfile string }{
		{"participant-opacity-analysis-evidence-v1", "bounded-counterexample", "raes-participant-opacity-unsupported/v1"},
		{"participant-opacity-model-check-evidence-v1", "opaque-transition-model", "raes-participant-opacity-model-check-unsupported/v1"},
	} {
		t.Run(test.id, func(t *testing.T) {
			evidence := fixtureObject(t, "fixtures/formal-analysis/"+test.id+"/valid/"+test.fixture+".json")
			diagnostic := map[string]string{
				"code": "opacity.test.diagnostic", "domain": "participant", "address": "/participant/test",
				"message": "A diagnostic from the reference check.",
			}
			evidence["outcome"], evidence["counterexample"] = "unsupported", nil
			evidence["unsupported"] = map[string]any{"profile": test.unsupportedProfile, "reason_codes": []string{diagnostic["code"]}}
			for _, count := range []int{64, 65} {
				evidence["diagnostics"] = slices.Repeat([]map[string]string{diagnostic}, count)
				raw, err := json.Marshal(evidence)
				if err != nil {
					t.Fatal(err)
				}
				portableErr := owner.CheckPortable(test.id, raw, limits)
				_, fullErr := owner.Validate(test.id, raw, limits, nil)
				if want := count == 64; (portableErr == nil) != want || (fullErr == nil) != want {
					t.Fatalf("diagnostic count %d: portable %v, full %v", count, portableErr, fullErr)
				}
			}
		})
	}
}

func alterOpacityCountOrDigest(v map[string]any) {
	if at(v, "declared_counts") != nil {
		for key := range object(v["declared_counts"]) {
			object(v["declared_counts"])[key] = json.Number("999")
			break
		}
	} else {
		v["checker_configuration_digest"] = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	}
}
