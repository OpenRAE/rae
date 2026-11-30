package control

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestRuntimeControlInstallationBindsPublishedStages(t *testing.T) {
	raw, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-control-selection-v2/valid/owner-flow.json")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	selected, err := owner.Validate(controlSelectionV2, raw, snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var selection controlSelectionDocument
	if decodeErr := json.Unmarshal(raw, &selection); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	projection, err := admission.AdmitFragment(owner, admission.ControlArtifactReference, map[string]any{
		"kind": "projection", "ref": "projection:unavailable", "revision": "1", "digest": digest.SHA256([]byte("projection")),
	}, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	pins := fixtureControlContractPins(t)
	input := ControlInstallation{Selection: selected, ResolverV2: installationResolver{}, ContractDigests: pins,
		Stages: map[string]ControlStageBinding{}, ProvidersV2: map[string]backend.ParticipantControlProviderV2{}}
	for _, row := range selection.Bindings {
		input.ProvidersV2[row.Instance] = installationProvider{}
	}
	commit := "evaluation"
	for _, slot := range selection.Slots {
		input.Stages[slot.ID] = ControlStageBinding{UnavailableProjection: projection, CommitOn: &commit}
	}
	bound, err := NewParticipantControlBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	commit = "invalid"
	slot := selection.Slots[0].ID
	installed, ok := bound.(*participantControlInstallation)
	if !ok {
		t.Fatal("constructor returned an unexpected binding")
	}
	if stage := installed.input.Stages[slot]; *stage.CommitOn != "evaluation" {
		t.Fatal("caller changed retained stage policy")
	}
	if _, err := NewParticipantControlBinding(input); err == nil {
		t.Fatal("invalid stage policy was admitted")
	}
	commit = "evaluation"
	pins[controlSelectionV2] = digest.SHA256([]byte("unrelated schema"))
	if _, err := NewParticipantControlBinding(input); err == nil {
		t.Fatal("foreign contract digest was admitted")
	}
}

func fixtureControlContractPins(t *testing.T) map[string]string {
	t.Helper()
	pins := map[string]string{}
	for _, contract := range []string{controlSelectionV2, controlEvaluationV2} {
		schema, readErr := os.ReadFile("../../../../contracts/schemas/participant-runtime/" + contract + ".json") // #nosec G304 -- Contract names are fixed above.
		if readErr != nil {
			t.Fatal(readErr)
		}
		canonical, readErr := canonjson.JCS(schema)
		if readErr != nil {
			t.Fatal(readErr)
		}
		pins[contract] = digest.SHA256(canonical)
	}
	return pins
}

type installationResolver struct{ ControlResolverV2 }
type installationProvider struct {
	backend.ParticipantControlProviderV2
}
