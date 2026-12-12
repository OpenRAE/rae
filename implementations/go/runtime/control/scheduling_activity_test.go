package control

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

func activityOwner(t *testing.T) *runtimeOwner {
	t.Helper()
	return schedulingOwnerForSource(t, "activity-reference.sdl.yaml")
}

func schedulingOwnerForSource(t *testing.T, name string) *runtimeOwner {
	t.Helper()
	owner, _ := emptyOwner(t)
	source := readTestdata(t, name)
	scenario, err := sdl.Parse(source, sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	installation, err := NewSchedulingBinding(compiled.Model())
	if err != nil {
		t.Fatal(err)
	}
	owner.scheduling = requireType[*schedulingInstallation](t, installation)
	return owner
}

func TestSchedulingActivityProgressMatchesReference(t *testing.T) {
	owner := activityOwner(t)
	raw, err := os.ReadFile("testdata/activity-progress.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference struct {
		Control json.RawMessage       `json:"control"`
		Rows    []activityProgressRow `json:"rows"`
	}
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	document, err := transportObject(reference.Control)
	if err != nil {
		t.Fatal(err)
	}
	control, err := admission.AdmitFragment(owner.validator, admission.StochasticControl, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	policy := owner.scheduling.policies[0]
	owner.stochastic = map[string]admission.Fragment{policy.Stochastic: control}
	for i, row := range reference.Rows {
		checkActivityProgressRow(t, owner, policy, i, row)
	}
}

type activityProgressRow struct {
	Before          json.RawMessage `json:"before"`
	After           json.RawMessage `json:"after"`
	Provenance      json.RawMessage `json:"provenance"`
	Selected        int             `json:"selected"`
	Tick            int64           `json:"tick"`
	Success         bool            `json:"success"`
	Failure         *string         `json:"failure"`
	ProtocolFailure bool            `json:"protocol_failure"`
	Instance        string          `json:"instance"`
}

func checkActivityProgressRow(t *testing.T, owner *runtimeOwner, policy scheduledPolicy, i int, row activityProgressRow) {
	t.Helper()
	state, err := transportObject(row.Before)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := owner.selectSchedulingActivity(policy, state, row.Tick)
	if err != nil || selected == nil || *selected != row.Selected {
		t.Fatalf("case %d selection=%v err=%v", i, selected, err)
	}
	updated, err := owner.advanceSchedulingActivity(policy, state, row.Tick, row.Instance, row.Success, row.Failure, row.ProtocolFailure)
	if err != nil {
		t.Fatalf("case %d progress: %v", i, err)
	}
	if !sameTransport(updated, row.After) {
		t.Fatalf("case %d progress differs from Python", i)
	}
	provenance, err := schedulingActivityProvenance(policy, state, row.Tick, row.Instance, map[bool]string{true: "succeeded", false: "failed"}[row.Success])
	if err != nil {
		t.Fatal(err)
	}
	if !sameTransport(provenance, row.Provenance) {
		t.Fatalf("case %d provenance differs from Python", i)
	}
}

// sameTransport reports whether two values have the same transport object.
func sameTransport(actual, expected any) bool {
	got, gotErr := transportObject(actual)
	want, wantErr := transportObject(expected)
	return gotErr == nil && wantErr == nil && sameWire(got, want)
}
