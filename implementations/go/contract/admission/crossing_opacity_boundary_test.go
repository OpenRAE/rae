package admission

import (
	"slices"
	"testing"
)

type testOpacityCrossingContext struct {
	crossingTestContext

	support [][]byte
}

func (c testOpacityCrossingContext) CrossingOpacitySupports() [][]byte { return c.support }

func TestCrossingOpacityRequiresAnExactBoundedInventory(t *testing.T) {
	validator := boundTestOwner(t)
	var reference map[string]any
	readFullReferenceJSON(t, "testdata/participant-opacity-runtime-reference.json", &reference)
	if _, err := validator.crossingOpacitySupports(testOpacityCrossingContext{support: [][]byte{controlJSON(t, reference)}}); err != nil {
		t.Fatalf("the exact runtime inventory was refused: %v", err)
	}
	for _, test := range []struct {
		name    string
		context CrossingContext
	}{
		{"missing support owner", crossingTestContext{}},
		{"too many support records", testOpacityCrossingContext{support: make([][]byte, 65)}},
		{"invalid support envelope", testOpacityCrossingContext{support: [][]byte{[]byte(`[]`)}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := validator.crossingOpacitySupports(test.context); err == nil {
				t.Fatal("an incomplete opacity inventory was admitted")
			}
		})
	}
	checkOpacitySupportCommitment(t, validator)
}

func checkOpacitySupportCommitment(t *testing.T, validator *Validator) {
	t.Helper()
	for _, test := range []struct{ field, value string }{
		{termProfileID, "unrelated-opacity-profile"},
		{"profile_revision", "rev-retired"},
		{"carrier_digest", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{"profile_digest", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		{"observation_inventory_digest", "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
	} {
		t.Run(test.field, func(t *testing.T) {
			var support map[string]any
			readFullReferenceJSON(t, "testdata/participant-opacity-runtime-reference.json", &support)
			binding := object(support["binding"])
			binding[test.field] = test.value
			if !opacitySupportShape(validator).holds(support) {
				t.Fatal("the coordinate change must preserve the support envelope shape")
			}
			context := testOpacityCrossingContext{support: [][]byte{controlJSON(t, support)}}
			if _, err := validator.crossingOpacitySupports(context); err == nil {
				t.Fatal("foreign runtime support was admitted through the crossing context")
			}
		})
	}
}

func TestCrossingOpacityRefusesRehashedInventoryWithMissingSafeguards(t *testing.T) {
	validator := boundTestOwner(t)
	for _, test := range []struct {
		name, field, value string
		edit               func(map[string]any)
	}{
		{"missing delivery channel", "profile_channel", "delivery", nil},
		{"unsupported active observation", "surface_ref", "participant-opacity-surface:action-ingress", func(row map[string]any) {
			row[fieldDisposition], row["limitation_ref"] = "unsupported", "limitation:unmediated-active-probe"
		}},
		{"missing history view", "surface_ref", "participant-opacity-surface:history-view", nil},
		{"missing opportunity basis", "surface_ref", "participant-opacity-surface:delivery-failure-omission", func(row map[string]any) {
			row["opportunity_basis_ref"], row["opportunity_basis_revision"] = nil, nil
		}},
		{"missing logical timing bucket", "surface_ref", "participant-opacity-surface:logical-timing-bucket", func(row map[string]any) {
			row["timing_bucket_ref"], row["timing_bucket_revision"] = nil, nil
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var support map[string]any
			readFullReferenceJSON(t, "testdata/participant-opacity-runtime-reference.json", &support)
			inventory := object(support["observation_inventory"])
			rows := array(inventory["surfaces"])
			if test.edit == nil {
				inventory["surfaces"] = slices.DeleteFunc(rows, func(row any) bool { return stringAt(row, test.field) == test.value })
			} else {
				i := slices.IndexFunc(rows, func(row any) bool { return stringAt(row, test.field) == test.value })
				if i < 0 {
					t.Fatal("inventory lacks the target surface")
				}
				test.edit(object(rows[i]))
			}
			assertRehashedOpacityInventoryRefused(t, validator, support)
		})
	}
}

func assertRehashedOpacityInventoryRefused(t *testing.T, validator *Validator, support map[string]any) {
	t.Helper()
	binding := object(support["binding"])
	inventory := defaultedOpacityInventory(support["observation_inventory"])
	digest, err := jsonDigest(inventory)
	if err != nil || digest == binding["observation_inventory_digest"] {
		t.Fatalf("test did not change the inventory digest: %v", err)
	}
	binding["observation_inventory_digest"] = digest
	if !opacitySupportShape(validator).holds(support) || opacitySupport(support) != nil {
		t.Fatal("altered inventory failed shape or digest validation")
	}
	context := testOpacityCrossingContext{support: [][]byte{controlJSON(t, support)}}
	if _, err := validator.crossingOpacitySupports(context); err == nil {
		t.Fatal("crossing admitted the rehashed inventory without its safeguards")
	}
}
