package admission

import "testing"

func TestPortableRegistryRefusesMalformedData(t *testing.T) {
	for _, raw := range []string{
		`{"contracts": {"a": "semantic"}, "event_streams": ["s"]} {}`,
		`{"contracts": {"a": "strong"}, "event_streams": ["s"]}`,
		`{"contracts": {}, "event_streams": ["s"]}`,
		`{"contracts": {"a": "semantic"}, "event_streams": [], "extra": 1}`,
	} {
		if _, err := decodePortableRegistry([]byte(raw)); err == nil {
			t.Errorf("decodePortableRegistry(%s) error = nil, want a refusal", raw)
		}
	}
	if root, strength, ok := PortableContract("workflow-history-event-stream-v1"); !ok || root != "array" || strength != portableSemantic {
		t.Errorf("PortableContract(event stream) = %q, %q, %v", root, strength, ok)
	}
	if _, _, ok := PortableContract("unknown-v1"); ok {
		t.Error("PortableContract(unknown) ok = true")
	}
}
