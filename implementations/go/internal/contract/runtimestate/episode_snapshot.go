package runtimestate

import (
	"encoding/json"
	"math/big"
	"strconv"
)

// Finding is one violation of a cross-record rule and its address.
type Finding struct{ Address, Message string }

// episodeFindings checks the participant episode results, their histories
// and the agreement of each result with the head of its history.
func episodeFindings(s snapshot) []Finding {
	findings := []Finding{}
	for _, address := range s.EpisodeResults.keys {
		if address == "" {
			findings = append(findings, Finding{"runtime.snapshot.participant-episode-results", "Participant episode result keys must be nonempty."})
			continue
		}
		state, err := parseEpisodeState(s.EpisodeResults.values[address], true)
		if err != nil {
			findings = append(findings, Finding{address, "The participant episode result is invalid."})
			continue
		}
		if state.ParticipantAddress != address {
			findings = append(findings, Finding{address, "The participant episode result key does not match its participant address."})
		}
	}
	for _, address := range s.EpisodeHistory.keys {
		if address == "" {
			findings = append(findings, Finding{"runtime.snapshot.participant-episode-history", "Participant episode history keys must be nonempty."})
			continue
		}
		events, problems := normalizeEpisodeHistory(address, s.EpisodeHistory.values[address])
		if len(problems) > 0 {
			findings = append(findings, problems...)
			continue
		}
		findings = append(findings, episodeSequenceFindings(address, events)...)
	}
	return append(findings, episodeHeadFindings(s)...)
}

func normalizeEpisodeHistory(address string, history []json.RawMessage) ([]episodeEvent, []Finding) {
	events := []episodeEvent{}
	findings := []Finding{}
	for index, raw := range history {
		locator := address + "[" + strconv.Itoa(index) + "]"
		event, err := parseEpisodeEvent(raw)
		if err != nil {
			findings = append(findings, Finding{locator, "The participant episode history event is invalid."})
			continue
		}
		if event.ParticipantAddress != address {
			findings = append(findings, Finding{locator, "The participant episode history event key does not match its participant address."})
			continue
		}
		events = append(events, event)
	}
	return events, findings
}

// episodeSequenceFindings checks that sequence numbers never decrease, that
// a new sequence starts with a reset or restart and that an episode keeps
// its ID within a sequence.
func episodeSequenceFindings(address string, events []episodeEvent) []Finding {
	findings := []Finding{}
	var last *big.Int
	episodes := map[string]string{}
	for index, event := range events {
		locator := address + "[" + strconv.Itoa(index) + "]"
		if last != nil && event.Sequence.Cmp(last) < 0 {
			findings = append(findings, Finding{locator, "The participant episode history sequence number went backward."})
			continue
		}
		if last != nil && event.Sequence.Cmp(last) > 0 && event.EventType != eventEpisodeReset && event.EventType != eventEpisodeRestarted {
			findings = append(findings, Finding{locator, "A new participant episode sequence must start with episode_reset or episode_restarted."})
		}
		if expected, ok := episodes[event.Sequence.String()]; ok && expected != event.EpisodeID {
			findings = append(findings, Finding{locator, "The participant episode ID changed within a sequence number."})
		}
		episodes[event.Sequence.String()] = event.EpisodeID
		last = event.Sequence
	}
	return findings
}

// episodeHeadFindings compares each valid result with the last valid event
// of its participant.
func episodeHeadFindings(s snapshot) []Finding {
	findings := []Finding{}
	for _, address := range s.EpisodeResults.keys {
		history := s.EpisodeHistory.values[address]
		if address == "" || len(history) == 0 {
			continue
		}
		state, err := parseEpisodeState(s.EpisodeResults.values[address], true)
		var head *episodeEvent
		for _, raw := range history {
			if event, eventErr := parseEpisodeEvent(raw); eventErr == nil && event.ParticipantAddress == address {
				head = &event
			}
		}
		if err != nil || head == nil {
			continue
		}
		if finding, ok := episodeHeadFinding(address, state, *head); ok {
			findings = append(findings, finding)
		}
	}
	return findings
}

func episodeHeadFinding(address string, state episodeState, head episodeEvent) (Finding, bool) {
	if state.EpisodeID != head.EpisodeID || state.Sequence.Cmp(head.Sequence) != 0 {
		return Finding{address, "The participant episode result does not match the head of its history."}, true
	}
	terminalHead := episodeEventReason(head.EventType) != ""
	if state.Status == statusTerminated && !terminalHead {
		return Finding{address, "A terminated participant episode result needs a terminal head history event."}, true
	}
	if state.Status == statusTerminated && state.TerminalReason != head.TerminalReason {
		return Finding{address, "The participant episode terminal reason does not match the head history event."}, true
	}
	if state.Status != statusTerminated && terminalHead {
		return Finding{address, "A live participant episode result has a terminal head history event."}, true
	}
	return Finding{}, false
}
