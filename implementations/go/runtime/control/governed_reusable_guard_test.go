package control

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

func TestReusableControlKeepsUnverifiedLinkedSelectionsAwayFromTheBackend(t *testing.T) {
	owner, _ := emptyOwner(t)
	identity, request, _, native := prepareGovernedTestAction(t, owner, "", nil)
	command, ok := request.Command.(governedParticipantActionCommand)
	if !ok {
		t.Fatal("wrong governed fixture")
	}
	input, err := runtimecontract.ParticipantActionInputFor(command.action)
	if err != nil {
		t.Fatal(err)
	}
	var reference participantSelectionFixture
	readMaterializationFixture(t, "../../contract/admission/testdata/participant-decision-runtime-reference.json", &reference)
	reference.ResolvedSelection["action_contract_address"] = input.ActionContractAddress
	selection, err := admission.AdmitFragment(owner.validator, admission.ValidatedActionSelection, reference.ResolvedSelection, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	input.ValidatedSelection = selection
	linked, err := runtimecontract.BindParticipantAction(input)
	if err != nil {
		t.Fatal(err)
	}
	request.Command, err = GovernedParticipantActionCommand(linked, command.evidence)
	if err != nil {
		t.Fatal(err)
	}
	owner.mixed = &mixedControlInstallation{}
	before, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	_, err = owner.Submit(t.Context(), identity, request)
	after, readErr := owner.store.LoadSnapshotState(t.Context())
	if err == nil || readErr != nil || native.calls != 0 || !sameCarrier(before, after) {
		t.Fatal("unverified linked selection reached execution")
	}
}
