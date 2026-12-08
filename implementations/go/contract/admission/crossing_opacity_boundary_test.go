package admission

import "testing"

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
	} {
		t.Run(test.field, func(t *testing.T) {
			var support map[string]any
			readFullReferenceJSON(t, "testdata/participant-opacity-runtime-reference.json", &support)
			binding := object(support["binding"])
			binding[test.field] = test.value
			if err := validator.exactOpacityRuntimeSupport(binding, support); err == nil {
				t.Fatal("foreign runtime support was admitted")
			}
			context := testOpacityCrossingContext{support: [][]byte{controlJSON(t, support)}}
			if _, err := validator.crossingOpacitySupports(context); err == nil {
				t.Fatal("foreign runtime support was admitted through the crossing context")
			}
		})
	}
}
