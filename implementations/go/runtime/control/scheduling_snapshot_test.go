package control

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestSchedulingSnapshotOwnershipCoversPublishedFields(t *testing.T) {
	record := reflect.TypeFor[binding.RuntimeSnapshotV1]()
	for field := range record.Fields() {
		field, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if schedulingSnapshotOwner(field) == "" {
			t.Fatalf("snapshot member %s has no commit owner", field)
		}
	}
}

func TestSchedulingSnapshotRejectsIdenticalSecondWrite(t *testing.T) {
	var before, current, incoming binding.RuntimeSnapshotV1
	_ = json.Unmarshal([]byte(`{"metadata":{"shared":0,"other":0}}`), &before)
	_ = json.Unmarshal([]byte(`{"metadata":{"shared":1,"other":0}}`), &current)
	_ = json.Unmarshal([]byte(`{"metadata":{"shared":1,"other":0}}`), &incoming)
	if _, err := mergeSchedulingSnapshot(before, current, incoming); err == nil {
		t.Fatal("identical writes claimed commutativity without an authored rule")
	}
	_ = json.Unmarshal([]byte(`{"metadata":{"shared":0,"other":2}}`), &incoming)
	merged, err := mergeSchedulingSnapshot(before, current, incoming)
	if err != nil {
		t.Fatal(err)
	}
	document, _ := transportObject(merged)
	expected, _ := transportObject(json.RawMessage(`{"metadata":{"shared":1,"other":2}}`))
	if !sameWire(document, expected) {
		t.Fatal("independent mapping deltas were lost")
	}
}
