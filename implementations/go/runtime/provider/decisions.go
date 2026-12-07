package provider

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
)

const (
	sequenceDecisionVersion  = "runtime-sequence-binding/v1"
	sequenceReferenceVersion = "raes-runtime-sequence/v1"
)

type sequenceReferenceWire struct {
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

type sequenceDecisionWire struct {
	SchemaVersion      string                `json:"schema_version"`
	Reference          sequenceReferenceWire `json:"reference"`
	ActorID            string                `json:"actor_id"`
	AuthorizationScope []string              `json:"authorization_scope"`
}

type runtimeDecision struct {
	id, schema string
	wire       []byte
	sequence   *SequenceDecision
}

func (d runtimeDecision) ID() string            { return d.id }
func (d runtimeDecision) SchemaVersion() string { return d.schema }
func (d runtimeDecision) JSON() []byte          { return bytes.Clone(d.wire) }
func (d runtimeDecision) Sequence() *SequenceDecision {
	if d.sequence == nil {
		return nil
	}
	out := *d.sequence
	out.AuthorizationScope = slices.Clone(out.AuthorizationScope)
	return &out
}

func (runtimeDecision) runtimeDecision() {
	// This marker restricts direct implementations of RuntimeDecision to this package.
}

// RuntimeStoreDigest binds the non-secret identity of a single ledger.
func RuntimeStoreDigest(identity LedgerIdentity) (string, error) {
	coordinates := identity.Coordinates
	switch identity.Kind {
	case "in-memory-ledger":
		if len(coordinates) != 1 || !nonnegativeCoordinate(coordinates[0]) {
			return "", invalidRecord()
		}
	case "local-ledger":
		if len(coordinates) != 1 || !textCoordinate(coordinates[0], 4096) {
			return "", invalidRecord()
		}
	case "postgresql-ledger":
		if (len(coordinates) != 4 && len(coordinates) != 5) || !textCoordinate(coordinates[0], 256) ||
			!nonnegativeCoordinate(coordinates[1]) || !textCoordinate(coordinates[2], 256) || !textCoordinate(coordinates[3], 256) {
			return "", invalidRecord()
		}
		if len(coordinates) == 5 && !textCoordinate(coordinates[4], 256) {
			return "", invalidRecord()
		}
	default:
		return "", invalidRecord()
	}
	value, err := canonical([]any{identity.Kind, coordinates})
	if err != nil {
		return "", err
	}
	return digest.SHA256(value), nil
}

func textCoordinate(value any, limit int) bool {
	text, ok := value.(string)
	return ok && validText(text, limit)
}

func nonnegativeCoordinate(input any) bool {
	switch n := input.(type) {
	case int:
		return n >= 0
	case int64:
		return n >= 0
	case uint64:
		return true
	case json.Number:
		value, err := n.Int64()
		return err == nil && value >= 0
	default:
		return false
	}
}

func canonical(document any) ([]byte, error) {
	raw, err := json.Marshal(document)
	if err != nil {
		return nil, invalidRecord()
	}
	out, err := canonjson.JCS(raw)
	if err != nil {
		return nil, invalidRecord()
	}
	return out, nil
}

// NewSequenceDecision seals the actor and exact admitted delivery coordinates.
//
//nolint:ireturn // Runtime decisions use the provider-owned sealed interface.
func NewSequenceDecision(input SequenceDecision) (RuntimeDecision, error) {
	reference := input.Reference
	if reference.SchemaVersion != sequenceReferenceVersion || !validDigest(reference.EngineID) ||
		(reference.Kind != "run" && reference.Kind != "experiment") || !validText(reference.ExecutionID, 256) ||
		!validText(reference.ScopeID, 256) || !validDigest(reference.RequestDigest) || !validText(reference.WorkerID, 256) ||
		!validText(reference.StateQueue, 128) || !validText(input.ActorID, 256) || !validScopes(input.AuthorizationScope) ||
		!validDuration(reference.ActivityBudget, time.Millisecond, 300*time.Second) ||
		!validDuration(reference.PollInterval, 100*time.Millisecond, time.Minute) {
		return nil, invalidRecord()
	}
	wire, err := canonical(sequenceDecisionWire{
		sequenceDecisionVersion,
		sequenceReferenceWire{reference.SchemaVersion, reference.EngineID, reference.Kind, reference.ExecutionID,
			reference.ScopeID, reference.RequestDigest, reference.WorkerID, reference.StateQueue,
			reference.ActivityBudget.Milliseconds(), reference.PollInterval.Milliseconds()},
		input.ActorID, input.AuthorizationScope,
	})
	if err != nil {
		return nil, err
	}
	id, err := canonical([]string{sequenceDecisionVersion, reference.Kind, reference.ScopeID, reference.ExecutionID})
	if err != nil {
		return nil, err
	}
	input.AuthorizationScope = slices.Clone(input.AuthorizationScope)
	return runtimeDecision{id: digest.SHA256(id), schema: sequenceDecisionVersion, wire: wire, sequence: &input}, nil
}

func validDuration(value, minimum, maximum time.Duration) bool {
	return value >= minimum && value <= maximum && value%time.Millisecond == 0
}

// DecodeRuntimeDecision restores a supported typed decision from a provider.
//
//nolint:ireturn // Runtime decisions use the provider-owned sealed interface.
func DecodeRuntimeDecision(data []byte) (RuntimeDecision, error) {
	const decisionMaxBytes = 128 * 1024
	document, err := ingress.Parse(data, ingress.Limits{MaxBytes: decisionMaxBytes, MaxDepth: 8}, ingress.Object)
	if err != nil {
		return decodeExperimentDecision(data)
	}
	fields, ok := document.(map[string]any)
	if !ok {
		return nil, invalidRecord()
	}
	schema, _ := fields["schema_version"].(string)
	switch schema {
	case runScopeVersion, runGuaranteesVersion, runProgramVersion, runPhaseVersion:
		return decodeRunDecision(schema, data)
	case sequenceDecisionVersion:
	default:
		return decodeExperimentDecision(data)
	}
	var wire sequenceDecisionWire
	if decodeDecisionFields(data, &wire) != nil {
		return nil, invalidRecord()
	}
	reference := wire.Reference
	if reference.ActivityBudget < 1 || reference.ActivityBudget > 300000 ||
		reference.PollInterval < 100 || reference.PollInterval > 60000 {
		return nil, invalidRecord()
	}
	return NewSequenceDecision(SequenceDecision{
		Reference: execution.RuntimeSequenceReference{
			SchemaVersion: reference.SchemaVersion, EngineID: reference.EngineID, Kind: reference.Kind,
			ExecutionID: reference.ExecutionID, ScopeID: reference.ScopeID, RequestDigest: reference.RequestDigest,
			WorkerID: reference.WorkerID, StateQueue: reference.StateQueue,
			ActivityBudget: time.Duration(reference.ActivityBudget) * time.Millisecond,
			PollInterval:   time.Duration(reference.PollInterval) * time.Millisecond,
		},
		ActorID: wire.ActorID, AuthorizationScope: wire.AuthorizationScope,
	})
}

//nolint:ireturn // Runtime decisions use the provider-owned sealed interface.
func decodeExperimentDecision(data []byte) (RuntimeDecision, error) {
	record, err := experiment.DecodeDecision(data)
	if err != nil {
		return nil, invalidRecord()
	}
	return runtimeDecision{id: record.ID(), schema: record.SchemaVersion(), wire: record.JSON()}, nil
}

func decodeDecisionFields(data []byte, wire any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(wire)
}

// ValidateIdenticalDecision refuses a change under an existing decision ID.
func ValidateIdenticalDecision(existing, candidate RuntimeDecision) error {
	if existing == nil || candidate == nil || existing.ID() != candidate.ID() ||
		!bytes.Equal(existing.JSON(), candidate.JSON()) {
		return ErrConflict
	}
	return nil
}
