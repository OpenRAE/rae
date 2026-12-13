package control

import (
	"context"
	"errors"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

// valueFreeError gives the error that leaves a runtime entry point. A runtime
// fault and a context error stay as they are. Any other error can come from a
// backend, and its text can carry payloads or credentials. It becomes a fixed
// fault of the same category that keeps the original only as its cause.
func valueFreeError(err error) error {
	if err == nil {
		return nil
	}
	//nolint:errorlint // Only an unwrapped runtime fault is value-free; a wrapper can add text.
	if known, ok := errors.AsType[*fault.Error](err); ok && error(known) == err {
		return err
	}
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	}
	category, ok := fault.CategoryOf(err)
	if !ok {
		category = fault.Operational
	}
	return fault.New(category, "runtime-foreign-failure", err)
}

// valueFree passes a result through and makes its error value-free.
//
//nolint:ireturn // The type parameter preserves the concrete result type.
func valueFree[T any](value T, err error) (T, error) {
	return value, valueFreeError(err)
}
