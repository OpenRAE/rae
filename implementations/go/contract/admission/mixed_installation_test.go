package admission

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestMixedInstallationChecksDoNotRequireInvocationWillingness(t *testing.T) {
	owner := boundTestOwner(t)
	for _, kind := range []string{"edge", "handoff"} {
		t.Run(kind, func(t *testing.T) { checkMixedInstallationChecksDoNotRequireInvocationWillingness(t, owner, kind) })
	}
}

func checkMixedInstallationChecksDoNotRequireInvocationWillingness(t *testing.T, owner *Validator, kind string) {
	t.Helper()
	root, context := mixedBackendFixture(t, owner, kind)
	profile, err := owner.Validate("mixed-participant-composition-profile-v1", context.profile, ingress.Limits{MaxBytes: 8 << 20, MaxDepth: 64}, context)
	if err != nil {
		t.Fatal(err)
	}
	var declaration binding.MixedBackendExecutionBindingV1
	if err = json.Unmarshal(controlJSON(t, root), &declaration); err != nil {
		t.Fatal(err)
	}
	context.admission = nil
	if err = CheckMixedBackendBindings(owner, profile, []binding.MixedBackendExecutionBindingV1{declaration}, context); err != nil {
		t.Fatal(err)
	}
	if err = CheckMixedBackendBindings(owner, profile, []binding.MixedBackendExecutionBindingV1{declaration, declaration}, context); err == nil {
		t.Fatal("duplicated installation was accepted")
	}
	if err = CheckMixedBackendBindings(owner, profile, nil, context); err == nil {
		t.Fatal("required native installation was omitted")
	}
}
