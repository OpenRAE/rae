package delivery

import (
	json "encoding/json/v2"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
)

const sequenceVersion = "raes-runtime-sequence/v1"

// Sequence carries the exact JSON representation shared by the ledger and Temporal.
type Sequence struct {
	SchemaVersion  string `json:"schema_version"`
	EngineID       string `json:"engine_id"`
	Kind           string `json:"kind"`
	ExecutionID    string `json:"execution_id"`
	ScopeID        string `json:"scope_id"`
	RequestDigest  string `json:"request_digest"`
	WorkerID       string `json:"worker_id"`
	StateQueue     string `json:"state_queue"`
	ActivityBudget int64  `json:"activity_budget_ms"`
	PollInterval   int64  `json:"poll_interval_ms"`
}

// DecodeJSON rejects duplicate fields, unknown fields, and oversized reference objects.
func DecodeJSON(data []byte, target any) error {
	document, err := ingress.Parse(data, ingress.Limits{MaxBytes: 32 << 10, MaxDepth: 4}, ingress.Object)
	if err != nil {
		return invalidReference()
	}
	fields, ok := document.(map[string]any)
	if !ok {
		return invalidReference()
	}
	for _, value := range fields {
		if value == nil {
			return invalidReference()
		}
	}
	if json.Unmarshal(data, target, json.RejectUnknownMembers(true)) != nil {
		return invalidReference()
	}
	return nil
}

// EncodeSequence projects an admitted runtime reference into integer milliseconds.
func EncodeSequence(reference execution.RuntimeSequenceReference) (Sequence, error) {
	if reference.ActivityBudget%time.Millisecond != 0 || reference.PollInterval%time.Millisecond != 0 {
		return Sequence{}, invalidReference()
	}
	value := Sequence{SchemaVersion: reference.SchemaVersion, EngineID: reference.EngineID, Kind: reference.Kind, ExecutionID: reference.ExecutionID,
		ScopeID: reference.ScopeID, RequestDigest: reference.RequestDigest, WorkerID: reference.WorkerID, StateQueue: reference.StateQueue,
		ActivityBudget: reference.ActivityBudget.Milliseconds(), PollInterval: reference.PollInterval.Milliseconds()}
	if _, err := value.Reference(); err != nil {
		return Sequence{}, err
	}
	return value, nil
}

// DecodeSequence validates the reference and supplies the protocol defaults.
func DecodeSequence(data []byte) (Sequence, error) {
	value := Sequence{SchemaVersion: sequenceVersion, ActivityBudget: 60000, PollInterval: 1000}
	if err := DecodeJSON(data, &value); err != nil {
		return Sequence{}, err
	}
	if _, err := value.Reference(); err != nil {
		return Sequence{}, err
	}
	return value, nil
}

// Reference restores the owner-facing reference after checking all ranges.
func (value Sequence) Reference() (execution.RuntimeSequenceReference, error) {
	if value.SchemaVersion != sequenceVersion || !lowerSHA256(value.EngineID) || !lowerSHA256(value.RequestDigest) ||
		(value.Kind != "run" && value.Kind != "experiment") || !boundedText(value.ExecutionID, 256) || !boundedText(value.ScopeID, 256) ||
		!boundedText(value.WorkerID, 256) || !boundedText(value.StateQueue, 128) || value.ActivityBudget < 1 || value.ActivityBudget > 300000 ||
		value.PollInterval < 100 || value.PollInterval > 60000 {
		return execution.RuntimeSequenceReference{}, invalidReference()
	}
	return execution.RuntimeSequenceReference{SchemaVersion: value.SchemaVersion, EngineID: value.EngineID, Kind: value.Kind, ExecutionID: value.ExecutionID,
		ScopeID: value.ScopeID, RequestDigest: value.RequestDigest, WorkerID: value.WorkerID, StateQueue: value.StateQueue,
		ActivityBudget: time.Duration(value.ActivityBudget) * time.Millisecond, PollInterval: time.Duration(value.PollInterval) * time.Millisecond}, nil
}

func lowerSHA256(value string) bool {
	return strings.HasPrefix(value, digest.Prefix) && strings.ToLower(value) == value && digest.Valid(value)
}
func boundedText(value string, limit int) bool {
	return value != "" && utf8.ValidString(value) && utf8.RuneCountInString(value) <= limit
}
