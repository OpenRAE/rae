package control

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

const backendSecret = "tenant-7 request payload"

// secretAuthorityError is a foreign error that claims a fault category and
// carries a secret in its text.
type secretAuthorityError struct{}

func (secretAuthorityError) Error() string            { return backendSecret }
func (secretAuthorityError) Category() fault.Category { return fault.Authorization }

// requireValueFree checks that an error leaves the runtime as a fixed fault of
// the wanted category without the backend text.
func requireValueFree(t *testing.T, err, cause error, category fault.Category) {
	t.Helper()
	if err == nil || strings.Contains(err.Error(), backendSecret) || !isCategory(err, category) || !errors.Is(err, cause) {
		t.Fatalf("error %v is not a value-free %v fault of its cause", err, category)
	}
}

func TestValueFreeErrorKeepsRuntimeFaultsAndHidesForeignText(t *testing.T) {
	known := fault.New(fault.Conflict, "runtime-test-conflict", errors.New(backendSecret))
	if got := valueFreeError(known); !errors.Is(got, known) || got.Error() != known.Error() || valueFreeError(nil) != nil {
		t.Fatalf("a runtime fault or nil changed: %v", got)
	}
	for _, bare := range []error{context.Canceled, context.DeadlineExceeded} {
		if got := valueFreeError(fmt.Errorf("%s: %w", backendSecret, bare)); !errors.Is(got, bare) || got.Error() != bare.Error() {
			t.Fatalf("a wrapped context error = %v", got)
		}
	}
	plain := errors.New(backendSecret)
	requireValueFree(t, valueFreeError(plain), plain, fault.Operational)
	requireValueFree(t, valueFreeError(secretAuthorityError{}), secretAuthorityError{}, fault.Authorization)
	wrapped := fmt.Errorf("%s: %w", backendSecret, known)
	requireValueFree(t, valueFreeError(wrapped), known, fault.Conflict)
}

// TestSchedulingBackendErrorTextStaysInsideTheRuntime shows that a scheduler
// pass does not return the text of a backend action or binding error.
func TestSchedulingBackendErrorTextStaysInsideTheRuntime(t *testing.T) {
	for name, configure := range map[string]func(*scheduledNativeFixture) error{
		"action": func(fixture *scheduledNativeFixture) error {
			fixture.admitErr = errors.New(backendSecret)
			return fixture.admitErr
		},
		"binding": func(fixture *scheduledNativeFixture) error {
			fixture.bindErr = secretAuthorityError{}
			return fixture.bindErr
		},
	} {
		t.Run(name, func(t *testing.T) {
			owner, store := emptyOwner(t)
			installed, err := NewSchedulingBinding(schedulingModel(t))
			if err != nil {
				t.Fatal(err)
			}
			owner.scheduling = requireType[*schedulingInstallation](t, installed)
			fixture := schedulingReferenceFixture(t, owner)
			cause := configure(fixture)
			owner.target.components.Participant = fixture
			store.snapshot.Snapshot = fixture.reference.Before
			owner.store = &schedulingCheckpointStore{startupStore: store}
			_, err = owner.ApplyScheduling(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: "foreign-" + name})
			category, _ := fault.CategoryOf(cause)
			if name == "action" {
				category = fault.Operational
			}
			requireValueFree(t, err, cause, category)
		})
	}
}

func TestParticipantExecutionStateHidesBackendErrorText(t *testing.T) {
	owner, store := emptyOwner(t)
	component, _ := installExecutionServiceFixture(t, owner, &store.snapshot.Snapshot)
	component.readbackErr = secretAuthorityError{}
	_, _, err := owner.ParticipantExecutionState(t.Context(), startupIdentity("operator"), executionFixtureScope)
	requireValueFree(t, err, component.readbackErr, fault.Authorization)
}
