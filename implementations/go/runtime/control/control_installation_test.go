package control

import (
	"bytes"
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

type legacyInstallationResolver struct{ ControlResolver }
type legacyInstallationProvider struct {
	backend.ParticipantControlProvider
}

func TestRuntimeLegacyControlInstallationBindsOnlySelectedProviders(t *testing.T) {
	raw, err := os.ReadFile("../../../../contracts/fixtures/participant-runtime/participant-control-selection-v1/valid/teaching-inject.json")
	if err != nil {
		t.Fatal(err)
	}
	owner, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	selected, err := owner.Validate(controlSelectionV1, raw, snapshotLimits(), nil)
	if err != nil {
		t.Fatal(err)
	}
	service := &legacyInstallationProvider{}
	input := ControlInstallation{Selection: selected, Resolver: legacyInstallationResolver{},
		Providers: map[string]backend.ParticipantControlProvider{"influence": service}}
	bound, err := NewParticipantControlBinding(input)
	if err != nil {
		t.Fatal(err)
	}
	installed, ok := bound.(*participantControlInstallation)
	if !ok {
		t.Fatal("constructor returned an unexpected binding")
	}
	checkLegacyProviderBindings(t, input)
	t.Run("protocol revision changed after validation", func(t *testing.T) {
		checkLegacySelectionRevision(t, owner, input)
	})
	checkControlInstallationAdmission(t, owner, installed)
	delete(input.Providers, "influence")
	if installed.input.Providers["influence"] != service {
		t.Fatal("caller removed the installed provider through the input map")
	}
}

func checkLegacySelectionRevision(t *testing.T, owner *admission.Validator, input ControlInstallation) {
	t.Helper()
	const original, changed = "participant-control-provider/v1", "participant-control-provider/v2"
	projected := input.Selection.JSON()
	start := bytes.Index(projected, []byte(original))
	if start < 0 {
		t.Fatal("the v1 selection did not contain its provider revision")
	}
	copy(projected[start:start+len(original)], changed)
	if bytes.Contains(input.Selection.JSON(), []byte(changed)) {
		t.Fatal("editing the copy changed the validated selection")
	}
	if _, err := NewParticipantControlBinding(input); err != nil {
		t.Fatalf("editing the copy made the original selection unusable: %v", err)
	}
	invalid, err := owner.Validate(controlSelectionV1, projected, snapshotLimits(), nil)
	if err == nil {
		t.Fatal("the revised provider protocol was admitted under a v1 selection")
	}
	input.Selection = invalid
	if _, err := NewParticipantControlBinding(input); err == nil {
		t.Fatal("a mixed provider revision reached installation")
	}
}

type foreignControlInstallation struct{ ParticipantControlBinding }

func checkControlInstallationAdmission(t *testing.T, validator *admission.Validator, installed *participantControlInstallation) {
	t.Helper()
	supported := crossingManifest(t, "participant_modular_control")
	unsupported := crossingManifest(t)
	for _, row := range []struct {
		name                string
		binding             ParticipantControlBinding
		crossing            CrossingResolver
		support, wantActive bool
	}{
		{"matching declared support", installed, &crossingFixture{}, true, true},
		{"missing crossing authority", installed, (*crossingFixture)(nil), true, false},
		{"missing capability", installed, &crossingFixture{}, false, false},
		{"foreign installation", foreignControlInstallation{installed}, &crossingFixture{}, true, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			manifest := unsupported
			if row.support {
				manifest = supported
			}
			active, err := admitControlInstallation(validator, manifest, Options{
				ParticipantControl: row.binding, CrossingPolicy: row.crossing,
			})
			if (err == nil) != row.wantActive || (active == installed) != row.wantActive {
				t.Fatalf("control installation admitted=%t, want %t: %v", active != nil, row.wantActive, err)
			}
		})
	}
}

func checkLegacyProviderBindings(t *testing.T, input ControlInstallation) {
	t.Helper()
	for _, row := range []struct {
		name   string
		change func(*ControlInstallation)
	}{
		{"different provider instance", func(value *ControlInstallation) {
			value.Providers = map[string]backend.ParticipantControlProvider{"other": &legacyInstallationProvider{}}
		}},
		{"absent resolver", func(value *ControlInstallation) { value.Resolver = (*legacyInstallationResolver)(nil) }},
		{"mixed provider revisions", func(value *ControlInstallation) { value.ResolverV2 = installationResolver{} }},
	} {
		t.Run(row.name, func(t *testing.T) {
			changed := input
			row.change(&changed)
			if _, err := NewParticipantControlBinding(changed); err == nil {
				t.Fatal("an unusable control provider binding was admitted")
			}
		})
	}
}
