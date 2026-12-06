package admission

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestPlanProfileAuthorityRejectsDetachedChildAndDuplicatePaths(t *testing.T) {
	owner := boundTestOwner(t)
	for _, test := range []struct {
		name      string
		address   string
		duplicate bool
		accepted  bool
	}{
		{name: "same resource", address: "#/resources/provision.node.host", accepted: true},
		{name: "detached child", address: "#/resources/provision.node.other"},
		{name: "repeated child path", address: "#/resources/provision.node.host", duplicate: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			authority, context, input := profileAuthorityFixture(t)
			parent := object(array(input["bindings"])[0])
			child := object(decodeRuleObject(t, string(requireJSON(t, parent))))
			child["binding_id"] = "child"
			object(child["owner"])["canonical_address"] = test.address
			parent["children"] = []any{child}
			if test.duplicate {
				parent["children"] = []any{child, child}
			}
			constraints := array(input["constraints"])
			childConstraint := object(decodeRuleObject(t, string(requireJSON(t, constraints[0]))))
			childConstraint["binding_path"] = []string{stringAt(parent, "binding_id"), "child"}
			input["constraints"] = append(constraints, childConstraint)
			requireNoError(t, json.Unmarshal(requireJSON(t, input), &authority))
			admitted, err := CheckPlanProfileAuthority(owner, authority, context)
			if admitted != test.accepted || test.accepted && err != nil {
				t.Fatalf("nested profile admitted = %t, want %t; error = %v", admitted, test.accepted, err)
			}
		})
	}
}

func TestPlanProfileAuthorityKeepsOwnedBoundsAndDefinitions(t *testing.T) {
	owner := boundTestOwner(t)
	authority, context, input := profileAuthorityFixture(t)
	transported, err := ResolvePlanProfileAuthority(owner, nil, &authority, nil)
	if err != nil || transported == nil {
		t.Fatalf("existing authority was not transported: %v", err)
	}
	for name, supplied := range map[string]*binding.PlanRealizationProfilesV1{"original": &authority, "transported": transported} {
		if admitted, err := CheckPlanProfileAuthority(owner, *supplied, context); !admitted || err != nil {
			t.Fatalf("%s authority rejected: %v", name, err)
		}
	}
	var authored []binding.DomainProfileBindingV1
	requireNoError(t, json.Unmarshal(requireJSON(t, input["bindings"]), &authored))
	var unsupported binding.PlanRealizationProfilesV1
	if actual, err := ResolvePlanProfileAuthority(owner, authored, &unsupported, &context); err == nil || actual != nil {
		t.Fatal("invalid supplied authority displaced authored bindings")
	}
	if actual, err := ResolvePlanProfileAuthority(owner, authored, nil, &binding.DomainProfileResolutionContextV1{}); err == nil || actual != nil {
		t.Fatal("invalid target context supplied authority")
	}
}

func TestPlanProfileAuthorityLimitsBindingTree(t *testing.T) {
	owner := boundTestOwner(t)
	for _, test := range []struct {
		name  string
		depth int
		count int
	}{
		{"depth", 17, 1},
		{"top level count", 1, 257},
		{"child count", 2, 256},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, context, input := profileAuthorityFixture(t)
			var original binding.DomainProfileBindingV1
			requireNoError(t, json.Unmarshal(requireJSON(t, array(input["bindings"])[0]), &original))
			roots := boundedPlanProfileRoots(t, original, test.depth, test.count)
			if actual, err := ResolvePlanProfileAuthority(owner, roots, nil, &context); err == nil || actual != nil {
				t.Fatal("oversized binding tree became authored authority")
			}
		})
	}
}

func boundedPlanProfileRoots(t *testing.T, original binding.DomainProfileBindingV1, depth, count int) []binding.DomainProfileBindingV1 {
	t.Helper()
	root := original
	for level := 1; level < depth; level++ {
		next := original
		children := []binding.DomainProfileBindingV1{root}
		if level == 1 && count > 1 {
			children = planProfileSiblings(t, original, count)
		}
		requireNoError(t, next.Children.UnmarshalJSON(requireJSON(t, children)))
		root = next
	}
	if depth == 1 {
		return planProfileSiblings(t, original, count)
	}
	return []binding.DomainProfileBindingV1{root}
}

func planProfileSiblings(t *testing.T, original binding.DomainProfileBindingV1, count int) []binding.DomainProfileBindingV1 {
	t.Helper()
	result := make([]binding.DomainProfileBindingV1, count)
	for index := range result {
		result[index] = original
		id := fmt.Sprintf("binding-%d", index)
		requireNoError(t, result[index].BindingId.UnmarshalJSON(requireJSON(t, id)))
	}
	return result
}

func TestPlanProfileAuthorityRejectsOversizeSelectionAndInvalidBinding(t *testing.T) {
	owner := boundTestOwner(t)
	authority, context, input := profileAuthorityFixture(t)
	var valid binding.DomainProfileBindingV1
	requireNoError(t, json.Unmarshal(requireJSON(t, array(input["bindings"])[0]), &valid))
	tooMany := planProfileSiblings(t, valid, 257)
	huge := valid
	requireNoError(t, huge.BindingId.UnmarshalJSON(requireJSON(t, strings.Repeat("x", 4097))))
	for _, selected := range [][]binding.DomainProfileBindingV1{tooMany, {huge}, {{}}} {
		if admitted, err := CheckPlanProfileSelection(owner, authority, selected, context); admitted || err == nil {
			t.Fatal("invalid or unbounded profile selection was admitted")
		}
	}
}
