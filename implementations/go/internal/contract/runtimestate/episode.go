package runtimestate

import (
	"encoding/json"
	"math/big"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
)

const episodeSchemaVersion = "participant-episode-state/v1"

func episodeStatuses() []string { return []string{"initializing", statusRunning, statusTerminated} }
func episodeReasons() []string {
	return []string{statusCompleted, statusTimedOut, statusTruncated, "interrupted"}
}
func episodeActions() []string { return []string{actionInitialize, "reset", "restart"} }

func episodeEventTypes() []string {
	return []string{eventEpisodeInitialized, "episode_running", "episode_completed", "episode_timed_out", "episode_truncated", "episode_interrupted", eventEpisodeReset, eventEpisodeRestarted}
}

// episodeEventReason returns the terminal reason that an event type requires.
func episodeEventReason(eventType string) string {
	return map[string]string{"episode_completed": statusCompleted, "episode_timed_out": statusTimedOut, "episode_truncated": statusTruncated, "episode_interrupted": "interrupted"}[eventType]
}

// episodeEventAction returns the control action that an event type requires.
func episodeEventAction(eventType string) string {
	return map[string]string{eventEpisodeInitialized: actionInitialize, eventEpisodeReset: "reset", eventEpisodeRestarted: "restart"}[eventType]
}

// episodeState is a participant episode state that passed its rules.
type episodeState struct {
	ParticipantAddress, EpisodeID, Status, TerminalReason string
	Sequence                                              *big.Int
	LastAction                                            string
}

// CheckEpisodeState reports whether a participant episode state envelope
// satisfies the episode state rules.
func CheckEpisodeState(data []byte) error {
	_, err := parseEpisodeState(data, false)
	return err
}

func parseEpisodeState(data []byte, dumped bool) (episodeState, error) {
	required := []string{fieldStateSchemaVersion, fieldParticipantAddress, fieldEpisodeID, fieldSequenceNumber, fieldStatus, "initialized_at", fieldUpdatedAt, "last_control_action"}
	if dumped {
		required = required[1:]
	}
	fields, ok := requiredFields(data, required)
	if !ok {
		return episodeState{}, errState
	}
	sequence, ok := nonNegativeInteger(fields[fieldSequenceNumber])
	if !ok {
		return episodeState{}, errState
	}
	state := episodeState{
		ParticipantAddress: pyrepr.Str(fields[fieldParticipantAddress]), EpisodeID: pyrepr.Str(fields[fieldEpisodeID]), Status: pyrepr.Str(fields[fieldStatus]),
		Sequence: sequence, LastAction: pyrepr.Str(fields["last_control_action"]), TerminalReason: textOrEmpty(fields["terminal_reason"]),
	}
	if !validEpisodeState(state, fields) || !validEpisodeGeneration(state, fields["previous_episode_id"]) {
		return episodeState{}, errState
	}
	return state, nil
}

// requiredFields decodes a JSON object that has every required member.
func requiredFields(data []byte, required []string) (map[string]any, bool) {
	var fields map[string]any
	if decode(data, &fields) != nil || fields == nil {
		return nil, false
	}
	for _, key := range required {
		if _, present := fields[key]; !present {
			return nil, false
		}
	}
	return fields, true
}

// textOrEmpty returns the text of a value, or the empty string for null.
func textOrEmpty(value any) string {
	if value == nil {
		return ""
	}
	return pyrepr.Str(value)
}

// validEpisodeState checks the vocabulary, the nonempty fields and the
// terminal-state invariants of an episode state.
func validEpisodeState(state episodeState, fields map[string]any) bool {
	reason, terminated, previous := fields["terminal_reason"], fields["terminated_at"], fields["previous_episode_id"]
	valid := slices.Contains(episodeStatuses(), state.Status) && slices.Contains(episodeActions(), state.LastAction) &&
		(reason == nil || slices.Contains(episodeReasons(), state.TerminalReason)) &&
		pyrepr.Str(valueOr(fields, fieldStateSchemaVersion, episodeSchemaVersion)) != "" && state.ParticipantAddress != "" && state.EpisodeID != "" &&
		pyrepr.Str(fields["initialized_at"]) != "" && pyrepr.Str(fields[fieldUpdatedAt]) != "" &&
		(terminated == nil || pyrepr.Str(terminated) != "") && (previous == nil || pyrepr.Str(previous) != "")
	terminal := state.Status == statusTerminated
	return valid && terminal == (reason != nil) && terminal == (terminated != nil)
}

// validEpisodeGeneration checks the first generation and the link of a later
// generation to its predecessor.
func validEpisodeGeneration(state episodeState, previous any) bool {
	if state.Sequence.Sign() == 0 {
		return state.LastAction == actionInitialize && previous == nil
	}
	return state.LastAction != actionInitialize && previous != nil && pyrepr.Str(previous) != state.EpisodeID
}

// nonNegativeInteger returns the exact value of an integer JSON number that
// is at least zero.
func nonNegativeInteger(value any) (*big.Int, bool) {
	number, ok := value.(json.Number)
	if !ok || !pyrepr.IsInteger(number) {
		return nil, false
	}
	result, ok := new(big.Int).SetString(number.String(), 10)
	return result, ok && result.Sign() >= 0
}

// episodeEvent is a participant episode history event that passed its rules.
type episodeEvent struct {
	EventType, Timestamp, ParticipantAddress, EpisodeID string
	TerminalReason, ControlAction                       string
	Sequence                                            *big.Int
}

// CheckEpisodeEvent reports whether one participant episode history event
// satisfies the event rules.
func CheckEpisodeEvent(data []byte) error {
	_, err := parseEpisodeEvent(data)
	return err
}

func parseEpisodeEvent(data []byte) (episodeEvent, error) {
	fields, ok := requiredFields(data, []string{"event_type", "timestamp", fieldParticipantAddress, fieldEpisodeID, fieldSequenceNumber})
	if !ok {
		return episodeEvent{}, errState
	}
	sequence, ok := nonNegativeInteger(fields[fieldSequenceNumber])
	if !ok {
		return episodeEvent{}, errState
	}
	event := episodeEvent{
		EventType: pyrepr.Str(fields["event_type"]), Timestamp: pyrepr.Str(fields["timestamp"]), ParticipantAddress: pyrepr.Str(fields[fieldParticipantAddress]),
		EpisodeID: pyrepr.Str(fields[fieldEpisodeID]), Sequence: sequence, TerminalReason: textOrEmpty(fields["terminal_reason"]), ControlAction: textOrEmpty(fields["control_action"]),
	}
	reason, action := fields["terminal_reason"], fields["control_action"]
	valid := slices.Contains(episodeEventTypes(), event.EventType) && (reason == nil || slices.Contains(episodeReasons(), event.TerminalReason)) &&
		(action == nil || slices.Contains(episodeActions(), event.ControlAction)) && event.Timestamp != "" && event.ParticipantAddress != "" && event.EpisodeID != ""
	if !valid || event.TerminalReason != episodeEventReason(event.EventType) || event.ControlAction != episodeEventAction(event.EventType) {
		return episodeEvent{}, errState
	}
	restart := event.EventType == eventEpisodeReset || event.EventType == eventEpisodeRestarted
	if event.EventType == eventEpisodeInitialized && sequence.Sign() != 0 || restart && sequence.Sign() == 0 {
		return episodeEvent{}, errState
	}
	return event, nil
}
