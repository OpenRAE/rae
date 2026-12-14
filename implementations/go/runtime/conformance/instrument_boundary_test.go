package conformance

import (
	"reflect"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
)

func TestInstrumentationBoundaryPreservesEveryOptionalParticipantRole(t *testing.T) {
	inputs := []backend.ParticipantRuntime{
		struct{ backend.ParticipantRuntime }{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
		}{},
		struct {
			backend.ParticipantRuntime
			resetManyMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			resetManyMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			resetManyMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			toolAttachMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			toolAttachMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			resetManyMethods
			toolAttachMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			resetManyMethods
			toolAttachMethods
		}{},
		struct {
			backend.ParticipantRuntime
			deliveryMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			deliveryMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			deliveryMethods
		}{},
		struct {
			backend.ParticipantRuntime
			resetManyMethods
			deliveryMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			resetManyMethods
			deliveryMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			resetManyMethods
			deliveryMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			toolAttachMethods
			deliveryMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			toolAttachMethods
			deliveryMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			resetManyMethods
			toolAttachMethods
			deliveryMethods
		}{},
		struct {
			backend.ParticipantRuntime
			autonomyMethods
			participantControlMethods
			resetManyMethods
			toolAttachMethods
			deliveryMethods
		}{},
	}
	roles := []reflect.Type{
		reflect.TypeFor[backend.AutonomousParticipantRuntime](), reflect.TypeFor[backend.ControlledAutonomousParticipantRuntime](),
		reflect.TypeFor[backend.CoordinatedParticipantResetRuntime](), reflect.TypeFor[backend.InvocationToolParticipantRuntime](),
		reflect.TypeFor[backend.DeliveryInvocationParticipantRuntime](),
	}
	for _, input := range inputs {
		counts := newCounts()
		wrapped := instrumentParticipant(input, counts)
		for _, role := range roles {
			if reflect.TypeOf(input).Implements(role) != reflect.TypeOf(wrapped).Implements(role) {
				t.Fatalf("instrumentation changed %v for %T", role, input)
			}
		}
		if len(counts.snapshot()) != 0 {
			t.Fatal("role inspection produced native call evidence")
		}
	}
	if instrumentParticipant(nil, newCounts()) != nil {
		t.Fatal("an absent participant became an installed role")
	}
}

func TestInstrumentationBoundaryPreservesEveryOptionalProvisionerRole(t *testing.T) {
	inputs := []backend.Provisioner{
		struct{ backend.Provisioner }{},
		struct {
			backend.Provisioner
			preparerMethods
		}{},
		struct {
			backend.Provisioner
			preparerMethods
			profilePreparerMethods
		}{},
		struct {
			backend.Provisioner
			inventoryMethods
		}{},
		struct {
			backend.Provisioner
			preparerMethods
			inventoryMethods
		}{},
		struct {
			backend.Provisioner
			preparerMethods
			profilePreparerMethods
			inventoryMethods
		}{},
		struct {
			backend.Provisioner
			augmentationMethods
		}{},
		struct {
			backend.Provisioner
			preparerMethods
			augmentationMethods
		}{},
		struct {
			backend.Provisioner
			preparerMethods
			profilePreparerMethods
			augmentationMethods
		}{},
		struct {
			backend.Provisioner
			inventoryMethods
			augmentationMethods
		}{},
		struct {
			backend.Provisioner
			preparerMethods
			inventoryMethods
			augmentationMethods
		}{},
		struct {
			backend.Provisioner
			preparerMethods
			profilePreparerMethods
			inventoryMethods
			augmentationMethods
		}{},
	}
	roles := []reflect.Type{reflect.TypeFor[backend.PreparingProvisioner](), reflect.TypeFor[backend.ProfilePreparingProvisioner](), reflect.TypeFor[backend.InventoryReporter](), reflect.TypeFor[backend.AugmentationPreparer]()}
	for _, input := range inputs {
		wrapped := instrumentProvisioner(input, newCounts())
		for _, role := range roles {
			if reflect.TypeOf(input).Implements(role) != reflect.TypeOf(wrapped).Implements(role) {
				t.Fatalf("instrumentation changed %v for %T", role, input)
			}
		}
	}
	if instrumentProvisioner(nil, newCounts()) != nil || instrumentOrchestrator(nil, newCounts()) != nil || instrumentEvaluator(nil, newCounts()) != nil || instrumentOperations(nil, newCounts()) != nil {
		t.Fatal("an absent backend component became installed")
	}
}
