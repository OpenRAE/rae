package parity

import (
	"encoding/json"
	"net/http"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func participantInjectSubmit(f participantHTTPFixture, r *http.Request, raw []byte) (any, string, int, error) {
	limits := ingress.Limits{MaxBytes: 256 << 10, MaxDepth: 16}
	if len(raw) > limits.MaxBytes {
		return nil, "", http.StatusRequestEntityTooLarge, nil
	}
	validator, err := participantFixtureValidator()
	if err != nil {
		return nil, "", 0, err
	}
	if validator.CheckPortable("participant-inject-application-v1", raw, limits) != nil {
		return nil, "", http.StatusUnprocessableEntity, nil //nolint:nilerr // The HTTP result carries the body refusal.
	}
	var application binding.ParticipantInjectApplicationV1
	if decodeErr := json.Unmarshal(raw, &application); decodeErr != nil {
		return nil, "", 0, decodeErr
	}
	key, _ := application.RequestKey.Value()
	if keys := r.Header.Values("Idempotency-Key"); len(keys) != 0 && keys[0] != key {
		return nil, "", http.StatusConflict, nil
	}
	receipt, err := f.plane.DeliverParticipantInject(r.Context(), f.identity, application)
	status, err := participantRuntimeStatus(err, http.StatusConflict)
	return receipt, "", status, err
}

func participantInjectRead(f participantHTTPFixture, r *http.Request, _ []byte) (any, string, int, error) {
	delivery, err := f.plane.InjectDelivery(r.Context(), f.identity, r.PathValue("operation_id"))
	if err == nil && delivery == nil {
		return nil, "", http.StatusNotFound, nil
	}
	status, err := participantRuntimeStatus(err, http.StatusConflict)
	return delivery, "", status, err
}

func participantCancellationRead(f participantHTTPFixture, r *http.Request, _ []byte) (any, string, int, error) {
	result, err := f.plane.ParticipantCancellationStatus(r.Context(), f.identity, r.PathValue("operation_id"))
	status, err := participantCancellationHTTPStatus(err)
	return result, "", status, err
}

func participantCancellationDispatch(f participantHTTPFixture, r *http.Request, _ []byte) (any, string, int, error) {
	result, err := f.plane.DispatchParticipantCancellation(r.Context(), f.identity, r.PathValue("operation_id"))
	status, err := participantCancellationHTTPStatus(err)
	return result, "", status, err
}

func participantCancellationHTTPStatus(err error) (int, error) {
	category, _ := fault.CategoryOf(err)
	if category == fault.Authorization {
		return http.StatusNotFound, nil
	}
	if category == fault.Operational {
		return http.StatusServiceUnavailable, nil
	}
	return participantRuntimeStatus(err, http.StatusConflict)
}
