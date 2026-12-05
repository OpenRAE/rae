package runtimestate

import (
	"encoding/json"
	"math/big"
	"regexp"

	"github.com/OpenRAE/rae/implementations/go/base/address"
)

const (
	autonomousRoot = "runtime.snapshot.participant-autonomous-execution-states"
	episodeField   = "." + fieldEpisodeID
)

var sha256Digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// autonomousState is the scheduler readback of one autonomous participant.
type autonomousState struct {
	PolicyAddress  string      `json:"policy_address"`
	PolicyDigest   string      `json:"policy_digest"`
	Participant    string      `json:"participant_address"`
	EpisodeID      string      `json:"episode_id"`
	Implementation string      `json:"participant_implementation_ref"`
	Clock          string      `json:"clock_address"`
	Segment        json.Number `json:"time_segment"`
	Lifecycle      string      `json:"lifecycle_state"`
	Attempted      json.Number `json:"attempted_actions"`
	Succeeded      json.Number `json:"succeeded_actions"`
	Failed         json.Number `json:"failed_actions"`
	InFlight       json.Number `json:"in_flight"`
}

// autonomousFindings checks the identity, addresses and action accounting
// of each scheduler readback. The reference stops the snapshot check after
// any of these findings.
func autonomousFindings(s snapshot) []Finding {
	findings := []Finding{}
	for _, key := range s.Autonomous.keys {
		if key == "" {
			findings = append(findings, Finding{autonomousRoot, "Autonomous participant state keys must be nonempty."})
			continue
		}
		findings = append(findings, autonomousStateFindings(autonomousRoot+"."+key, key, s.Autonomous.values[key])...)
	}
	return findings
}

// autonomousStateFindings checks the identity, addresses and action
// accounting of one autonomous participant state.
func autonomousStateFindings(locator, key string, state autonomousState) []Finding {
	findings := ruleFindings(locator, rule{key != state.PolicyAddress+".state."+state.Participant, "The autonomous participant state key must equal the embedded policy and participant address."})
	if !sha256Digest.MatchString(state.PolicyDigest) {
		findings = append(findings, Finding{locator + ".policy_digest", "The autonomous participant policy digest must be a canonical sha256 digest."})
	}
	for _, field := range []struct{ name, value string }{
		{"policy_address", state.PolicyAddress}, {fieldParticipantAddress, state.Participant},
		{"participant_implementation_ref", state.Implementation}, {"clock_address", state.Clock},
	} {
		if !address.Valid(field.value) {
			findings = append(findings, Finding{locator + "." + field.name, "The field must be a canonical compiled address."})
		}
	}
	accounted := new(big.Int).Add(bigOf(state.Succeeded), bigOf(state.Failed))
	accounted.Add(accounted, bigOf(state.InFlight))
	terminal := state.Lifecycle == statusCompleted || state.Lifecycle == statusFailed
	return append(findings, ruleFindings(locator,
		rule{accounted.Cmp(bigOf(state.Attempted)) != 0, "Attempted actions must equal succeeded, failed and in-flight actions."},
		rule{terminal && bigOf(state.InFlight).Sign() != 0, "A terminal autonomous participant state cannot keep in-flight actions."},
	)...)
}

func bigOf(number json.Number) *big.Int {
	value, ok := new(big.Int).SetString(number.String(), 10)
	if !ok {
		return new(big.Int)
	}
	return value
}

// autonomousRuntimeFindings binds each scheduler readback to its shared
// clock and its live participant episode.
func autonomousRuntimeFindings(s snapshot) []Finding {
	findings := []Finding{}
	for _, key := range s.Autonomous.keys {
		state := s.Autonomous.values[key]
		locator := autonomousRoot + "." + key
		clock, ok := s.TimeModel.Clocks[state.Clock]
		if !ok {
			findings = append(findings, Finding{locator + ".clock_address", "The autonomous participant state needs matching shared-time state."})
		} else {
			if clock.Coordinate == nil || bigOf(state.Segment).Cmp(bigOf(clock.Coordinate.Segment)) != 0 {
				findings = append(findings, Finding{locator + ".time_segment", "The time segment must match the bound shared clock segment."})
			}
			active := state.Lifecycle != statusCompleted && state.Lifecycle != statusFailed
			if active && (clock.State == statusRunning || clock.State == "paused") && state.Lifecycle != clock.State {
				findings = append(findings, Finding{locator + ".lifecycle_state", "The lifecycle must match the bound shared clock lifecycle."})
			}
		}
		findings = append(findings, autonomousEpisodeFindings(s, state, locator)...)
	}
	return findings
}

func autonomousEpisodeFindings(s snapshot, state autonomousState, locator string) []Finding {
	raw, ok := s.EpisodeResults.values[state.Participant]
	var episode map[string]any
	if !ok || decode(raw, &episode) != nil || episode == nil {
		return []Finding{{locator + episodeField, "The autonomous participant state needs matching participant episode state."}}
	}
	findings := []Finding{}
	if episode[fieldEpisodeID] != state.EpisodeID {
		findings = append(findings, Finding{locator + episodeField, "The episode ID must match the live participant episode."})
	}
	if episode[fieldParticipantAddress] != state.Participant {
		findings = append(findings, Finding{locator + ".participant_address", "The state must match the embedded episode participant."})
	}
	if episode[fieldStatus] == statusTerminated {
		findings = append(findings, Finding{locator + episodeField, "The state cannot reference a terminated episode."})
	}
	return findings
}

// timeModelState is the shared-time readback of a snapshot.
type timeModelState struct {
	Clocks map[string]struct {
		State      string `json:"state"`
		Coordinate *struct {
			Segment json.Number `json:"segment"`
		} `json:"coordinate"`
	} `json:"clocks"`
}
