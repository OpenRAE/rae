package language

import "testing"

const clockScenario = `name: guest-clock
nodes:
  workstation:
    type: compute
    guest_wall_clock: {clock_ref: guest, mapping_ref: real-to-guest}
clocks:
  guest: {time_domain_ref: guest}
time_domain_mappings:
  real-to-guest: {source_domain_ref: real, target_domain_ref: guest}
`

func TestClockCompletionSelectsTheFieldDomain(t *testing.T) {
	s := newService(t)
	request := Request{Source: []byte(clockScenario)}
	for field, want := range map[string][2]string{
		"clock_ref":   {"reference:clocks", "guest"},
		"mapping_ref": {"reference:time_domain_mappings", "real-to-guest"},
	} {
		got, err := s.Completions(t.Context(), request, "/nodes/workstation/guest_wall_clock/"+field, "")
		if err != nil {
			t.Fatal(err)
		}
		if got.Context != want[0] || len(got.Items) != 1 || got.Items[0].Label != want[1] {
			t.Errorf("Completions(%s) = %+v, want %v", field, got, want)
		}
	}
}
