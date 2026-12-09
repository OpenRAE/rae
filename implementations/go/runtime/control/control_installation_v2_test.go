package control

import (
	"maps"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestRuntimeControlInstallationRequiresPinnedProvidersAndStageInputs(t *testing.T) {
	owner, _ := emptyOwner(t)
	stage, _, _ := controlReferenceStages(t, owner)
	configured := stage.installed
	configured.ContractDigests = map[string]string{controlSelectionV2: controlSelectionV2Digest, controlEvaluationV2: controlEvaluationV2Digest}
	badProjection, err := admission.AdmitFragment(owner.validator, admission.ControlArtifactReference,
		witnessReference("evidence", "unrelated-artifact", controlWitnessDigest), snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	installed, err := NewParticipantControlBinding(configured)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		modify func(*ControlInstallation)
	}{
		{"empty contract pins", func(c *ControlInstallation) { clear(c.ContractDigests) }},
		{"wrong evaluation contract", func(c *ControlInstallation) { c.ContractDigests[controlEvaluationV2] = controlWitnessDigest }},
		{"missing stage binding", func(c *ControlInstallation) { delete(c.Stages, "rule") }},
		{"omitted provider entry", func(c *ControlInstallation) { delete(c.ProvidersV2, "other") }},
		{"nil provider entry", func(c *ControlInstallation) { c.ProvidersV2["other"] = nil }},
		{"foreign tentative predecessor", func(c *ControlInstallation) {
			rule := c.Stages["rule"]
			rule.StatePredecessorSlotID = new("assessment")
			c.Stages["rule"] = rule
		}},
		{"undeclared tentative predecessor", func(c *ControlInstallation) {
			rule := c.Stages["rule"]
			rule.StatePredecessorSlotID = new("fact")
			c.Stages["rule"] = rule
		}},
		{"fallback is a different artifact type", func(c *ControlInstallation) {
			fact := c.Stages["fact"]
			fact.UnavailableProjection = badProjection
			c.Stages["fact"] = fact
		}},
		{"unknown commit policy", func(c *ControlInstallation) {
			fact := c.Stages["fact"]
			fact.CommitOn = new("unconditional")
			c.Stages["fact"] = fact
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := configured
			candidate.Stages, candidate.ContractDigests, candidate.ProvidersV2 = maps.Clone(configured.Stages), maps.Clone(configured.ContractDigests), maps.Clone(configured.ProvidersV2)
			test.modify(&candidate)
			if result, err := NewParticipantControlBinding(candidate); result != nil || err == nil {
				t.Fatal("invalid provider installation was sealed")
			}
		})
	}
	checkInstalledControlComposition(t, owner, installed, configured.ProvidersV2)
}

func checkInstalledControlComposition(t *testing.T, owner *runtimeOwner, installed ParticipantControlBinding, providers map[string]backend.ParticipantControlProviderV2) {
	t.Helper()
	policy := &crossingFixture{policy: transformationTestPolicy(t, owner)}
	legacy := crossingManifest(t)
	supported := crossingManifest(t, "participant_modular_control")
	if checked, err := admitControlInstallation(owner.validator, supported, Options{ParticipantControl: installed, CrossingPolicy: policy}); err != nil || checked == nil {
		t.Fatalf("runtime refused the supported control installation: %v", err)
	} else {
		delete(providers, "other")
		if _, ok := checked.input.ProvidersV2["other"]; !ok {
			t.Fatal("installed providers depended on a mutable caller map")
		}
	}
	if checked, err := admitControlInstallation(owner.validator, legacy, Options{ParticipantControl: installed, CrossingPolicy: policy}); err == nil || checked != nil {
		t.Fatal("runtime installed control without advertised support")
	}
	if checked, err := admitControlInstallation(owner.validator, supported, Options{ParticipantControl: installed}); err == nil || checked != nil {
		t.Fatal("runtime installed control without governed crossings")
	}
}
