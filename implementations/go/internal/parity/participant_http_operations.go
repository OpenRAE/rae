package parity

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func participantInjectSubmit(f participantHTTPFixture, r *http.Request, raw []byte) (any, string, int, error) {
	var application binding.ParticipantInjectApplicationV1
	if status, err := decodePortableBody(raw, "participant-inject-application-v1", &application); status != http.StatusOK {
		return nil, "", status, err
	}
	key, _ := application.RequestKey.Value()
	if retryKeyConflict(r, key) {
		return nil, "", http.StatusConflict, nil
	}
	receipt, err := f.plane.DeliverParticipantInject(r.Context(), f.identity, application)
	status, err := participantRuntimeStatus(err, http.StatusConflict)
	return receipt, "", status, err
}

// decodePortableBody admits a bounded request body under its published
// contract. It returns the HTTP refusal status, or 200 when it admits the body.
func decodePortableBody(raw []byte, contract string, target any) (int, error) {
	limits := ingress.Limits{MaxBytes: 256 << 10, MaxDepth: 16}
	if len(raw) > limits.MaxBytes {
		return http.StatusRequestEntityTooLarge, nil
	}
	validator, err := participantFixtureValidator()
	if err != nil {
		return 0, err
	}
	if validator.CheckPortable(contract, raw, limits) != nil {
		return http.StatusUnprocessableEntity, nil //nolint:nilerr // The HTTP result carries the body refusal.
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return 0, err
	}
	return http.StatusOK, nil
}

// retryKeyConflict reports a retry key header that differs from the body key.
func retryKeyConflict(r *http.Request, key string) bool {
	keys := r.Header.Values("Idempotency-Key")
	return len(keys) != 0 && keys[0] != key
}

type operationReader[T any] func(control.ControlPlane, context.Context, control.Identity, string) (*T, error)

// injectRead maps an operation reader to its route. An absent record is 404.
func injectRead[T any](read operationReader[T]) participantHTTPRoute {
	return func(f participantHTTPFixture, r *http.Request, _ []byte) (any, string, int, error) {
		record, err := read(f.plane, r.Context(), f.identity, r.PathValue("operation_id"))
		if err == nil && record == nil {
			return nil, "", http.StatusNotFound, nil
		}
		status, err := participantRuntimeStatus(err, http.StatusConflict)
		return record, "", status, err
	}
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
	if category, _ := fault.CategoryOf(err); category == fault.Authorization {
		return http.StatusNotFound, nil
	}
	return participantRefusalStatus(err)
}

// participantRefusalStatus maps a runtime refusal as the reference route
// refusal does. An operational refusal is 503. Other refusals are 409.
func participantRefusalStatus(err error) (int, error) {
	if category, _ := fault.CategoryOf(err); category == fault.Operational {
		return http.StatusServiceUnavailable, nil
	}
	return participantRuntimeStatus(err, http.StatusConflict)
}
