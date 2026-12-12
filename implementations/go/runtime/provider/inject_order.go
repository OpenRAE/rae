package provider

import (
	"cmp"
	"encoding/json"
	"slices"
	"sync"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

// errInjectHistoryIntegrity reports stored inject claims that do not replay
// as one admitted history. No request caused this failure.
var errInjectHistoryIntegrity = fault.New(fault.EvidenceIntegrity, "runtime-inject-history-integrity", nil)

// validateStoredInjectHistory replays the stored claims without the new
// claim. They must be unique and form one chain from the genesis head.
func validateStoredInjectHistory(retained [][]byte) error {
	if len(retained) == 0 {
		return nil
	}
	last := new(binding.InjectOccurrenceV1)
	prior := retained[:len(retained)-1]
	if json.Unmarshal(retained[len(retained)-1], last) != nil || validateInjectClaim(last, prior) != nil || validateInjectOrder(last, prior) != nil {
		return errInjectHistoryIntegrity
	}
	return nil
}

// injectOrderGenesis is the predecessor of the first inject claim in a store.
const injectOrderGenesis = "inject-order:genesis"

// orderSchemas applies the request schema defaults before the head digest.
var orderSchemas = sync.OnceValues(func() (*validation.Validator, error) { return validation.New(nil) }) //nolint:gochecknoglobals // The compiled contract schemas are immutable.

type orderedClaim struct {
	occurrence  *binding.InjectOccurrenceV1
	position    int64
	predecessor string
}

// validateInjectOrder refuses a claim set that is not one chain from the genesis head.
// Each claim must have the next position and name the head of the claim before it.
func validateInjectOrder(candidate *binding.InjectOccurrenceV1, retained [][]byte) error {
	claims := make([]orderedClaim, 0, len(retained)+1)
	for _, raw := range retained {
		occurrence := new(binding.InjectOccurrenceV1)
		if json.Unmarshal(raw, occurrence) != nil {
			return ErrConflict
		}
		claims = append(claims, orderOf(occurrence))
	}
	claims = append(claims, orderOf(candidate))
	slices.SortStableFunc(claims, func(left, right orderedClaim) int { return cmp.Compare(left.position, right.position) })
	head := injectOrderGenesis
	for index, claim := range claims {
		if claim.position != int64(index)+1 || claim.predecessor != head {
			return ErrConflict
		}
		var err error
		if head, err = injectOrderHead(claim.occurrence); err != nil {
			return ErrConflict
		}
	}
	return nil
}

func orderOf(occurrence *binding.InjectOccurrenceV1) orderedClaim {
	order, _ := occurrence.Order.Value()
	number, _ := order.Position.Value()
	// A position that is not an int64 cannot be equal to its index in the chain.
	position, _ := number.Int64()
	predecessor, _ := order.Predecessor.Value()
	return orderedClaim{occurrence: occurrence, position: position, predecessor: predecessor}
}

// injectOrderHead gives the opaque head that the next claim must name as its predecessor.
func injectOrderHead(occurrence *binding.InjectOccurrenceV1) (string, error) {
	schemas, err := orderSchemas()
	if err != nil {
		return "", err
	}
	request, _ := occurrence.Request.Value()
	raw, err := json.Marshal(request)
	if err != nil {
		return "", err
	}
	defaulted, err := schemas.Defaulted("inject-trigger-request-v1", raw, recordLimits())
	if err != nil {
		return "", err
	}
	body, err := canonical(defaulted)
	if err != nil {
		return "", err
	}
	head, err := canonical(map[string]any{keyDomain: "raes.inject-order-head/v1", keyRequest: digest.SHA256(body), "position": orderOf(occurrence).position})
	if err != nil {
		return "", err
	}
	return digest.SHA256(head), nil
}
