package control

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

// deliveryClaim holds the logical identities that one inject delivery uses.
// world identifies the world occurrence, the delivery and the control application.
// control identifies the control occurrence and the delivery. It is empty for a disclosure.
type deliveryClaim struct{ world, control string }

func (c deliveryClaim) conflicts(other deliveryClaim) bool {
	return c.world == other.world || c.control != "" && c.control == other.control
}

type deliveryControlRef struct {
	EventID  string `json:"event_id"`
	Revision int64  `json:"occurrence_revision"`
	Digest   string `json:"digest"`
}

type worldDeliveryKey struct {
	Occurrence any                 `json:"occurrence"`
	Address    string              `json:"delivery_address"`
	Control    *deliveryControlRef `json:"control"`
}

type controlDeliveryKey struct {
	EventID string `json:"event_id"`
	Address string `json:"delivery_address"`
}

func deliveryClaimOf(application binding.ParticipantInjectApplicationV1, correlation binding.InjectOccurrenceCorrelationV1) (deliveryClaim, error) {
	address, _ := application.DeliveryAddress.Value()
	occurrence, _ := correlation.Occurrence.Value()
	var control *deliveryControlRef
	if raw, present := application.Control.Value(); present && json.Unmarshal(raw, &control) != nil {
		return deliveryClaim{}, provider.ErrConflict
	}
	world, err := commitmentOf(worldDeliveryKey{Occurrence: occurrence, Address: address, Control: control})
	if err != nil || control == nil {
		return deliveryClaim{world: world}, err
	}
	pair, err := commitmentOf(controlDeliveryKey{EventID: control.EventID, Address: address})
	return deliveryClaim{world: world, control: pair}, err
}

// requireUnclaimedDelivery refuses a delivery that repeats a retained logical delivery.
// A succeeded delivery record retains its application and correlation in its participant result.
// Call it after the baseline load: the commit then refuses a delivery that a concurrent writer
// retains first, because that writer changes the participant history heads of the claim.
func (p *runtimeOwner) requireUnclaimedDelivery(ctx context.Context, application binding.ParticipantInjectApplicationV1,
	correlation binding.InjectOccurrenceCorrelationV1) error {
	candidate, err := deliveryClaimOf(application, correlation)
	if err != nil {
		return err
	}
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return err
	}
	for _, record := range records {
		retained, found, err := retainedDeliveryClaim(record)
		if err != nil {
			return err
		}
		if found && candidate.conflicts(retained) {
			return provider.ErrConflict
		}
	}
	return nil
}

func retainedDeliveryClaim(record provider.OperationRecord) (deliveryClaim, bool, error) {
	payload, found := retainedDeliveryPayload(provider.OperationData(record))
	if !found {
		return deliveryClaim{}, false, nil
	}
	invalid := fault.New(fault.EvidenceIntegrity, "runtime-inject-delivery-invalid", nil)
	var content binding.ParticipantInjectDeliveryV1
	if json.Unmarshal(payload, &content) != nil {
		return deliveryClaim{}, false, invalid
	}
	source, _ := content.Application.Value()
	var application binding.ParticipantInjectApplicationV1
	if encodeTo(source, &application) != nil {
		return deliveryClaim{}, false, invalid
	}
	reference, _ := content.Correlation.Value()
	var correlation binding.InjectOccurrenceCorrelationV1
	if encodeTo(reference, &correlation) != nil {
		return deliveryClaim{}, false, invalid
	}
	claim, err := deliveryClaimOf(application, correlation)
	if err != nil {
		return deliveryClaim{}, false, invalid
	}
	return claim, true, nil
}

// retainedDeliveryPayload gives the disclosed delivery of a succeeded delivery record.
// Another participant result is not a delivery.
func retainedDeliveryPayload(data provider.OperationRecordData) (json.RawMessage, bool) {
	state, _ := data.Status.State.Value()
	if state != stateSucceeded || data.ParticipantResult == nil {
		return nil, false
	}
	var stored participantProjection
	if json.Unmarshal(data.ParticipantResult, &stored) != nil || stored.Contract != injectDeliveryContract {
		return nil, false
	}
	return stored.Payload, true
}
