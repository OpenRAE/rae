package conformance

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
)

func TestModularHarnessBoundsRejectTheWholeInputBeforeExecution(t *testing.T) {
	valid := ModularCase{Name: "bounded", Obligation: "duplicate", Steps: []ModularStep{{Reopen: true}}}
	required := []string{"duplicate"}
	for _, row := range []struct {
		name   string
		change func(*ModularCase)
	}{
		{"empty-name", func(c *ModularCase) { c.Name = "" }},
		{"overlong-name", func(c *ModularCase) { c.Name = strings.Repeat("a", 97) }},
		{"foreign-name", func(c *ModularCase) { c.Name = "PRIVATE/SENTINEL" }},
		{"unselected-obligation", func(c *ModularCase) { c.Obligation = "strict-denial" }},
		{"empty-steps", func(c *ModularCase) { c.Steps = nil }},
		{"overlong-steps", func(c *ModularCase) { c.Steps = slices.Repeat(c.Steps, 257) }},
		{"empty-step", func(c *ModularCase) { c.Steps = []ModularStep{{}} }},
		{"ambiguous-step", func(c *ModularCase) { c.Steps = []ModularStep{{Reopen: true, Dispatch: "effect:other"}} }},
		{"negative-calls", func(c *ModularCase) { c.ExpectedCalls = map[string]int{"provider.run": -1} }},
	} {
		t.Run(row.name, func(t *testing.T) {
			bad := valid
			bad.Name = "invalid"
			row.change(&bad)
			if validateModularCases([]ModularCase{valid, bad}, required) == nil {
				t.Fatal("an invalid harness suffix admitted its valid prefix")
			}
		})
	}
	accepted := valid
	accepted.Name = strings.Repeat("a", 96)
	accepted.Steps = slices.Repeat(valid.Steps, 256)
	if err := validateModularCases([]ModularCase{accepted}, required); err != nil {
		t.Fatal("the source boundary itself was refused")
	}
	checkModularCaseCountBoundary(t, valid, required)
}
func checkModularCaseCountBoundary(t *testing.T, valid ModularCase, required []string) {
	t.Helper()
	cases := make([]ModularCase, 0, 257)
	for i := range 256 {
		c := valid
		c.Name = fmt.Sprintf("case-%d", i)
		cases = append(cases, c)
	}
	if err := validateModularCases(cases, required); err != nil {
		t.Fatal("256 source cases were refused")
	}
	cases = append(cases, ModularCase{Name: "case-256", Obligation: "duplicate", Steps: valid.Steps})
	if validateModularCases(cases, required) == nil {
		t.Fatal("a 257th source case was accepted")
	}
	if validateModularCases([]ModularCase{valid, valid}, required) == nil {
		t.Fatal("duplicate identities could supply coverage")
	}
}

type boundedModularHarness struct{ cases []ModularCase }

func (h boundedModularHarness) Cases(context.Context, Target) ([]ModularCase, error) {
	return slices.Clone(h.cases), nil
}
func TestInvalidModularHarnessSuffixNeverExecutesItsValidPrefix(t *testing.T) {
	target, options := targetFixture(t, stub.DefaultOptions())
	participant, err := stub.NewParticipantRuntime()
	if err != nil {
		t.Fatal(err)
	}
	native := &countedEpisode{ParticipantRuntime: participant}
	target.Components.Participant = native
	options.Runtime.Store = nil
	valid := ModularCase{Name: "prefix", Obligation: "duplicate", Participant: "participant.behavior.agent", Episode: "episode:probe", Runtime: options.Runtime, Identity: options.Identity, Steps: []ModularStep{{Reopen: true}}}
	bad := valid
	bad.Name = "suffix"
	bad.Steps = nil
	runner, err := New("12.0.0")
	if err != nil {
		t.Fatal(err)
	}
	report, err := runner.CheckModular(t.Context(), target, boundedModularHarness{[]ModularCase{valid, bad}}, ModularSelection{Obligations: []string{"duplicate"}, StoreRoot: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if native.initializes != 0 || report.Passed {
		t.Fatal("an invalid harness suffix allowed native prefix execution")
	}
}
