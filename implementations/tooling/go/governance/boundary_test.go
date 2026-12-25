package governance

import (
	"encoding/json"
	"testing"
)

func TestReaderProfiles(t *testing.T) {
	data := []byte(`{"value":1,"value":1}`)
	value, err := decodeJSON(data, 0, false)
	if err != nil {
		t.Fatalf("ordinary JSON error = %v, want the reference's last-member behavior", err)
	}
	object, ok := value.(*mapping)
	if !ok || object.get("value") != json.Number("1") {
		t.Fatalf("ordinary JSON value = %v, want value=1", value)
	}
	if _, err := decodeJSON(data, 0, true); err == nil {
		t.Fatal("bounded strict JSON accepts duplicate members")
	}
	if _, err := decodeJSON([]byte(`{"value":1}`), 1, false); err == nil {
		t.Fatal("bounded JSON accepts more than its byte limit")
	}
}
