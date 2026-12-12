package language

import "testing"

func TestChildAtReadsAMemberOrAnIndexOfAContainer(t *testing.T) {
	mapping := &ordered{keys: []string{"a"}, values: map[string]any{"a": "member"}}
	if child, err := childAt(mapping, "a"); err != nil || child != "member" {
		t.Fatalf("member = %v, %v", child, err)
	}
	sequence := &list{items: []any{"first", "second"}}
	if child, err := childAt(sequence, "1"); err != nil || child != "second" {
		t.Fatalf("index = %v, %v", child, err)
	}
	for name, test := range map[string]struct {
		parent any
		token  string
	}{
		"missing member": {mapping, "b"},
		"not an index":   {sequence, "x"},
		"out of range":   {sequence, "2"},
		"scalar":         {"text", "a"},
	} {
		if _, err := childAt(test.parent, test.token); err == nil {
			t.Fatalf("%s: a child was read", name)
		}
	}
}
