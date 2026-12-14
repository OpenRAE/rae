package comparison

import "testing"

func TestOwnerProfilePrefersTheSourceThenTheProvenanceThenTheSchema(t *testing.T) {
	for _, test := range []struct {
		input coordinate
		want  string
	}{
		{coordinate{SourceProfile: "source", ProvenanceProfile: "provenance", Schema: "schema"}, "source"},
		{coordinate{ProvenanceProfile: "provenance", Schema: "schema"}, "provenance"},
		{coordinate{Schema: "schema"}, "schema"},
	} {
		if got := ownerProfile(test.input); got != test.want {
			t.Fatalf("ownerProfile(%+v) = %s, want %s", test.input, got, test.want)
		}
	}
}
