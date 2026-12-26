package admission

import (
	"encoding/json"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

type difficultyVector struct {
	Name    string
	Policy  int
	Request json.RawMessage
	Prior   []json.RawMessage
	Result  *struct {
		Decision    json.RawMessage
		Diagnostics []struct{ Code, Domain, Address, Message string }
	}
}

func (c difficultyVector) resolve(t *testing.T, v *Validator, policies []json.RawMessage) (DifficultyResolution, error) {
	t.Helper()
	limits := ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 64}
	policy, err := AdmitFragment(v, DifficultyPolicy, decodeRuleObject(t, string(policies[c.Policy])), limits)
	if err != nil {
		return DifficultyResolution{}, err
	}
	request, err := AdmitFragment(v, DifficultyDecisionRequest, decodeRuleObject(t, string(c.Request)), limits)
	if err != nil {
		return DifficultyResolution{}, err
	}
	prior := make([]Fragment, 0, len(c.Prior))
	for _, raw := range c.Prior {
		decision, err := AdmitFragment(v, DifficultyDecision, decodeRuleObject(t, string(raw)), limits)
		if err != nil {
			t.Fatal("a prior decision must be admissible:", err)
		}
		prior = append(prior, decision)
	}
	return ResolveDifficulty(v, policy, request, prior)
}

// SCE-003: the vectors come from the Python reference resolver.
func TestDifficultyResolutionMatchesIndependentPython(t *testing.T) {
	t.Parallel()
	var reference struct {
		Policies []json.RawMessage
		Cases    []difficultyVector
	}
	readFullReferenceJSON(t, "testdata/difficulty-resolution-vectors.json", &reference)
	if len(reference.Cases) != 154 {
		t.Fatal("difficulty resolution inventory changed", len(reference.Cases))
	}
	v := boundTestOwner(t)
	for _, c := range reference.Cases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			got, err := c.resolve(t, v, reference.Policies)
			if c.Result == nil {
				if category, ok := fault.CategoryOf(err); !ok || category != fault.InvalidInput {
					t.Fatalf("error = %v; want an InvalidInput fault", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			c.check(t, got)
		})
	}
}

func (c difficultyVector) check(t *testing.T, got DifficultyResolution) {
	t.Helper()
	decided := len(c.Result.Decision) > 0 && string(c.Result.Decision) != "null"
	if (got.Decision != nil) != decided || len(got.Diagnostics) != len(c.Result.Diagnostics) {
		t.Fatalf("resolution = %+v; want %+v", got, c.Result)
	}
	if got.Decision != nil {
		want := decodeRuleObject(t, string(c.Result.Decision))
		if CheckFragment(got.Decision, DifficultyDecision) != nil || !equal(got.Decision.Document(), want) {
			t.Fatalf("decision differs (-want +got):\n%s", cmp.Diff(want, got.Decision.Document()))
		}
	}
	for i, want := range c.Result.Diagnostics {
		d := got.Diagnostics[i]
		if d.Code != want.Code || d.Domain != want.Domain || d.Address != want.Address || d.Message != want.Message {
			t.Errorf("diagnostic = %+v; want %+v", d, want)
		}
	}
}

func TestDifficultyResolutionRefusesForeignFragments(t *testing.T) {
	t.Parallel()
	v := boundTestOwner(t)
	foreign, err := AdmitFragment(v, RealizationValue, map[string]any{}, ingress.Limits{MaxBytes: 1 << 10, MaxDepth: 8})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveDifficulty(v, foreign, foreign, nil); err == nil {
		t.Error("a foreign fragment resolved")
	}
	if _, err := ResolveDifficulty(nil, foreign, foreign, nil); err == nil {
		t.Error("an absent validator resolved")
	}
}
