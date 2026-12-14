package parity

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"path"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func participantControl(f participantHTTPFixture, r *http.Request, raw []byte) (any, string, int, error) {
	limits := ingress.Limits{MaxBytes: 256 << 10, MaxDepth: 16}
	document, err := ingress.Parse(raw, limits, ingress.Object)
	if err != nil {
		var rejected *ingress.Error
		if errors.As(err, &rejected) && rejected.Code == ingress.TooLarge {
			return nil, "", http.StatusRequestEntityTooLarge, nil
		}
		return nil, "", http.StatusUnprocessableEntity, nil
	}
	validator, err := participantFixtureValidator()
	if err != nil {
		return nil, "", 0, err
	}
	intent, err := admission.AdmitFragment(validator, admission.ParticipantControlIntent, document, limits)
	if err != nil {
		return nil, "", http.StatusUnprocessableEntity, nil //nolint:nilerr // The HTTP result carries the body refusal.
	}
	receipt, err := f.plane.RecordParticipantControl(r.Context(), f.identity, r.PathValue("participant_address"), intent, nil, r.Header.Get("Idempotency-Key"))
	status, err := participantRuntimeStatus(err, http.StatusConflict)
	return receipt, "", status, err
}

func participantEpisode(f participantHTTPFixture, r *http.Request, raw []byte) (any, string, int, error) {
	body, err := decodeEpisodeHTTPBody(raw)
	if err != nil {
		return nil, "", http.StatusUnprocessableEntity, nil //nolint:nilerr // The HTTP result carries the body refusal.
	}
	input, status := participantEpisodeInput(path.Base(r.URL.Path), r.PathValue("participant_address"), body)
	if status != http.StatusOK {
		return nil, "", status, nil
	}
	command, err := control.ParticipantCommand(input)
	if err != nil {
		status, err = participantRuntimeStatus(err, http.StatusConflict)
		return nil, "", status, err
	}
	receipt, err := f.plane.Submit(r.Context(), f.identity, control.Request{
		Command: command, IdempotencyKey: r.Header.Get("Idempotency-Key"),
	})
	status, err = participantRuntimeStatus(err, http.StatusConflict)
	return receipt, "", status, err
}

func decodeEpisodeHTTPBody(raw []byte) (map[string]json.RawMessage, error) {
	var body map[string]json.RawMessage
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]json.RawMessage{}, nil
	}
	err := json.Unmarshal(raw, &body)
	return body, err
}

func participantEpisodeInput(action, participant string, body map[string]json.RawMessage) (control.ParticipantCommandInput, int) {
	var input control.ParticipantCommandInput
	switch action {
	case "initialize":
		id, valid := episodeID(body)
		if !valid || !episodeFields(body, "episode_id") {
			return input, http.StatusUnprocessableEntity
		}
		input.Initialize = &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant, EpisodeID: id}
	case resetAction, "restart":
		return participantEpisodeReplacement(action, participant, body)
	case "terminate":
		reason, reasonValid := episodeString(body, "terminal_reason", "interrupted")
		detail, detailValid := episodeString(body, "detail", "terminated by operator")
		if !reasonValid || !detailValid || !episodeFields(body, "terminal_reason", "detail") {
			return input, http.StatusUnprocessableEntity
		}
		switch reason {
		case "completed", "timed_out", "truncated", "interrupted":
			input.Terminate = &runtimecontract.EpisodeTerminateRequest{ParticipantAddress: participant, TerminalReason: reason, Detail: detail}
		default:
			return input, http.StatusBadRequest
		}
	default:
		return input, http.StatusNotFound
	}
	return input, http.StatusOK
}

func participantEpisodeReplacement(action, participant string, body map[string]json.RawMessage) (control.ParticipantCommandInput, int) {
	var input control.ParticipantCommandInput
	id, idValid := episodeID(body)
	fallback := "reset by operator"
	if action == "restart" {
		fallback = "restarted by operator"
	}
	reason, reasonValid := episodeString(body, "reason", fallback)
	if !idValid || !reasonValid || !episodeFields(body, "episode_id", "reason") {
		return input, http.StatusUnprocessableEntity
	}
	if action == resetAction {
		input.Reset = &runtimecontract.EpisodeResetRequest{ParticipantAddress: participant, EpisodeID: id, Reason: reason}
	} else {
		input.Restart = &runtimecontract.EpisodeRestartRequest{ParticipantAddress: participant, EpisodeID: id, Reason: reason}
	}
	return input, http.StatusOK
}

func episodeFields(body map[string]json.RawMessage, allowed ...string) bool {
	for _, name := range allowed {
		delete(body, name)
	}
	return len(body) == 0
}

func episodeID(body map[string]json.RawMessage) (*string, bool) {
	raw, ok := body["episode_id"]
	if !ok {
		return nil, true
	}
	var id *string
	err := json.Unmarshal(raw, &id)
	return id, err == nil
}

func episodeString(body map[string]json.RawMessage, name, fallback string) (string, bool) {
	raw, ok := body[name]
	if !ok {
		return fallback, true
	}
	var value *string
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return "", false
	}
	return *value, true
}
