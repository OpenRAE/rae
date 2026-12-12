package sdl

import "testing"

func TestDesignationOrderPrefersTheDeeperPointerAndThenTheLongerNamespace(t *testing.T) {
	for _, test := range []struct {
		a, b designationRecord
	}{
		{designationRecord{Pointer: "/a/b"}, designationRecord{Pointer: "/a"}},
		{designationRecord{Pointer: "/a", Namespace: []string{"x", "y"}}, designationRecord{Pointer: "/a", Namespace: []string{"x"}}},
		{designationRecord{Pointer: "/a", Namespace: []string{"y"}}, designationRecord{Pointer: "/a", Namespace: []string{"x"}}},
		{designationRecord{Pointer: "/b"}, designationRecord{Pointer: "/a"}},
	} {
		if !moreSpecific(test.a, test.b) || moreSpecific(test.b, test.a) {
			t.Fatalf("%+v is not more specific than %+v", test.a, test.b)
		}
	}
}
