package control

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

func TestRuntimeControlV1RefusesConflictingEffectsAndWeakenedSupport(t *testing.T) {
	for _, row := range []struct {
		fixture, disposition, blocker string
	}{
		{"conflict", "conflict", "effect-conflict"},
		{"downgrade", controlWeakened, "support:influence"},
	} {
		t.Run(row.fixture, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
			resolver := installV1EffectIngressWitness(t, owner, row.fixture)
			checkV1IngressRefusal(t, owner, identity, request, component, "control-"+row.disposition)
			evaluation := checkV1ResolvedComposition(t, owner, row.disposition, row.blocker, len(resolver.providerResults))
			if row.disposition == controlWeakened &&
				controlIndexedRows(evaluation[keySupport], keyInstanceID)["influence"]["effective_level"] != "bounded" {
				t.Fatal("weakened composition did not retain its bounded support")
			}
		})
	}
}

func checkV1ResolvedComposition(t *testing.T, owner *runtimeOwner, disposition, blocker string, wantResults int) map[string]any {
	t.Helper()
	history := providerEvaluationHistory(t, owner)[governedTestParticipant]
	if len(history) != 1 {
		t.Fatal("governed v1 refusal did not retain an evaluation")
	}
	evaluation, err := transportObject(history[0])
	composition := controlChild(evaluation, "composition")
	if err != nil || composition[keyDisposition] != disposition || !slices.Contains(controlList(composition["blockers"]), any(blocker)) {
		t.Fatalf("v1 refusal did not retain %q with blocker %q: %v", disposition, blocker, err)
	}
	results := controlIndexedRows(evaluation["results"], keySlotID)
	if len(results) != wantResults {
		t.Fatalf("v1 refusal retained %d result slots, want %d", len(results), wantResults)
	}
	for slot, result := range results {
		if result[keyStatus] != controlResolved {
			t.Fatalf("v1 result %q was not resolved before composition", slot)
		}
	}
	return evaluation
}

func TestRuntimeControlV1UnsatisfiedFactNeverDispatches(t *testing.T) {
	for _, row := range []struct{ status, disposition string }{
		{controlMissing, stateFailed}, {controlStale, controlStale}, {policyUnsupported, policyUnsupported}, {stateFailed, stateFailed},
	} {
		t.Run(row.status, func(t *testing.T) {
			owner := governedProductionTestOwner(t)
			identity, request, _, component := prepareGovernedTestAction(t, owner, "", nil)
			resolver := installV1EffectIngressWitness(t, owner, "teaching-inject")
			fact := controlIndexedRows(resolver.providerResults, keySlotID)["fact"]
			fact[keyStatus], fact[keyPayload] = row.status, nil
			checkV1IngressRefusal(t, owner, identity, request, component, "control-"+row.disposition)
			history := providerEvaluationHistory(t, owner)[governedTestParticipant]
			if len(history) != 1 {
				t.Fatal("unsatisfied v1 fact did not retain an evaluation")
			}
			evaluation, err := transportObject(history[0])
			results := controlIndexedRows(evaluation["results"], keySlotID)
			if err != nil || len(results) != 2 || results["fact"][keyStatus] != row.status || results["rule"][keyStatus] != controlResolved ||
				controlChild(evaluation, "composition")[keyDisposition] != row.disposition {
				t.Fatalf("unsatisfied fact %q did not retain disposition %q: %v", row.status, row.disposition, err)
			}
		})
	}
}

func installV1EffectIngressWitness(t *testing.T, owner *runtimeOwner, name string) *witnessControlResolver {
	t.Helper()
	var raw json.RawMessage
	readMaterializationFixture(t, "../../../../contracts/fixtures/participant-runtime/participant-control-evaluation-v1/valid/"+name+".json", &raw)
	document, err := transportObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	resolver := v1IngressWitness(t, owner)
	resolver.request = controlChild(document, keyRequest)
	resolver.support = controlList(document[keySupport])
	resolver.providerResults = controlList(document["results"])
	selection := controlChild(resolver.request, "selection")
	bindings := controlIndexedRows(selection["bindings"], keyInstanceID)
	providers := make(map[string]backend.ParticipantControlProvider, len(bindings))
	for instance, binding := range bindings {
		configureV1IngressWitness(resolver.request, binding)
		providers[instance] = v1ProviderCallback(func(context.Context, admission.Fragment) ([]admission.Fragment, error) {
			return resolver.resultsFor(instance)
		})
	}
	context := controlChild(resolver.request, keyContext)
	for _, result := range controlIndexedRows(resolver.providerResults, keySlotID) {
		digest, digestErr := commitmentOf(bindings[controlText(result, keyInstanceID)])
		if digestErr != nil {
			t.Fatal(digestErr)
		}
		result[keyBindingDigest] = digest
		effect := controlChild(result, keyPayload)
		if effect[keyKind] == controlEffectKind {
			target := controlChild(effect, "target")
			target[keyParticipantAddress], target[keyEpisodeID] = context[keyParticipantAddress], context[keyEpisodeID]
		}
	}
	resolver.effectEvidence = func(witness *admission.ControlResolutionSnapshot) error {
		return admitV1EffectFixtureEvidence(witness, resolver)
	}
	bindLiveV1ControlProviders(t, owner, resolver, selection, providers)
	return resolver
}

func admitV1EffectFixtureEvidence(witness *admission.ControlResolutionSnapshot, resolver *witnessControlResolver) error {
	cut := controlChild(resolver.request, keyContext)
	witness.AuthorizedEffects = make(map[string][]byte)
	witness.InjectOwners = make(map[string]admission.ControlInjectOwner)
	for _, result := range controlIndexedRows(resolver.providerResults, keySlotID) {
		effect := controlChild(result, keyPayload)
		if effect[keyKind] != controlEffectKind {
			continue
		}
		digest, err := controlEffectContentDigest(effect)
		if err != nil {
			return err
		}
		witness.AuthorizedEffects[digest] = marshalControlWitness(cut)
		target := controlChild(effect, "target")
		delivery := controlChild(target, "delivery_ref")
		witness.InjectOwners[controlText(delivery, keyReference)] = admission.ControlInjectOwner{
			Digest: controlText(delivery, keyDigest), Coordinates: marshalControlWitness(target), AudienceScopeRef: controlText(cut, "audience_ref"),
		}
	}
	return nil
}
