package processor

import (
	"encoding/json"
	"math/big"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/internal/base/randstream"
)

// participantActivityKey returns the executable binding of an agent policy
// control and the stream key derived from its public seed.
func participantActivityKey(control admission.Fragment) (map[string]any, randstream.Key, error) {
	document, ok := control.Document().(map[string]any)
	if !ok || document["role"] != "agent-policy" {
		return nil, randstream.Key{}, participantContractInput()
	}
	binding, _ := document["executable_binding"].(map[string]any)
	profile, _ := binding["profile_ref"].(map[string]any)
	entropy, _ := binding["root_entropy"].(map[string]any)
	if profile["ref_id"] != "blake3-xof-participant-v1" || entropy["kind"] != "public-seed" {
		return nil, randstream.Key{}, participantContractInput()
	}
	encoding, _ := entropy["encoding"].(string)
	value, _ := entropy["value"].(string)
	seed, err := randstream.PublicSeed(encoding, value)
	if err != nil {
		return nil, randstream.Key{}, participantContractInput()
	}
	key, err := randstream.DeriveKey("blake3-xof-participant-v1", seed)
	if err != nil {
		return nil, randstream.Key{}, participantContractInput()
	}
	return binding, key, nil
}

// participantActivityBounds parses the inclusive integer bounds. The ordinary
// ingress owner retains its integer-digit and syntax bounds.
func participantActivityBounds(minimum, maximum json.Number, limit int) (*big.Int, *big.Int, error) {
	raw, err := json.Marshal([]json.Number{minimum, maximum})
	if err != nil {
		return nil, nil, participantContractInput()
	}
	if _, err = ingress.Parse(raw, ingress.Limits{MaxBytes: limit, MaxDepth: 64}, ingress.Array); err != nil {
		return nil, nil, participantContractInput()
	}
	low, lowOK := new(big.Int).SetString(string(minimum), 10)
	high, highOK := new(big.Int).SetString(string(maximum), 10)
	if !lowOK || !highOK || high.Cmp(low) < 0 {
		return nil, nil, participantContractInput()
	}
	return low, high, nil
}

// ParticipantActivityDraw is the stream address of one participant draw.
type ParticipantActivityDraw struct {
	PolicyAddress      string
	ParticipantAddress string
	Segment            int64
	Occurrence         int64
	Coordinate         int64
}

// ParticipantActivityInteger draws from one admitted public-seed participant
// stream. It grants no actor, scheduling, or native execution authority.
func ParticipantActivityInteger(control admission.Fragment, at ParticipantActivityDraw, minimum, maximum json.Number) (json.Number, error) {
	const limit = 8 << 20
	policyAddress, participantAddress := at.PolicyAddress, at.ParticipantAddress
	segment, occurrence, coordinate := at.Segment, at.Occurrence, at.Coordinate
	if admission.CheckFragment(control, admission.StochasticControl) != nil || segment < 0 || occurrence < 0 || coordinate < 0 || !strings.HasPrefix(policyAddress, "participant.autonomous-execution.") || !strings.HasPrefix(participantAddress, "participant.behavior.") || len(policyAddress) > limit || len(participantAddress) > limit-len(policyAddress) || len(minimum) > limit || len(maximum) > limit-len(minimum) {
		return "", participantContractInput()
	}
	binding, key, err := participantActivityKey(control)
	if err != nil {
		return "", err
	}
	low, high, err := participantActivityBounds(minimum, maximum, limit)
	if err != nil {
		return "", err
	}
	address := map[string]any{"namespace": binding["namespace"], "policy_address": policyAddress, "participant_address": participantAddress, "time_segment": segment, "occurrence_ordinal": occurrence, "draw_purpose": "agent-policy", "local_coordinate": coordinate}
	raw, err := json.Marshal(address)
	if err != nil {
		return "", participantContractInput()
	}
	canonical, err := canonjson.JCS(raw)
	if err != nil {
		return "", participantContractInput()
	}
	draw, err := randstream.BoundedInt(key, canonical, coordinate, low, high, 32)
	if err != nil {
		return "", participantContractInput()
	}
	if draw.Exhausted || draw.Value == nil {
		return "", fault.New(fault.Operational, "participant-activity-draw-exhausted", nil)
	}
	return json.Number(draw.Value.String()), nil
}
