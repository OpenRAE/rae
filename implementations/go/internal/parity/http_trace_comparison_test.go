package parity

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTraceComparisonKeepsOperationIdentityLinks(t *testing.T) {
	const first = "294fa266-e667-482f-9cd5-19360cc3da1a"
	const second = "f4a89026-2e45-429a-9655-1e178c8c76b4"
	raw := json.RawMessage(`{"responses":[{"status_code":200,"body":{"schema_version":"runtime-operation/v1","operation_id":"` + first + `","accepted":true}},{"status_code":200,"body":{"schema_version":"runtime-operation/v1","operation_id":"` + first + `"}}]}`)
	normalized, err := httpTraceComparison(raw)
	if err != nil {
		t.Fatal(err)
	}
	other := json.RawMessage(strings.ReplaceAll(string(raw), first, second))
	equivalent, err := httpTraceComparison(other)
	if err != nil || string(normalized) != string(equivalent) {
		t.Fatalf("valid fresh identities did not compare equally: %v", err)
	}
	broken := json.RawMessage(strings.Replace(string(raw), first, "not-a-uuid", 1))
	if _, checkErr := httpTraceComparison(broken); checkErr == nil {
		t.Fatal("malformed operation identity was projected away")
	}
	mismatched := json.RawMessage(strings.Replace(string(raw), first, second, 1))
	different, err := httpTraceComparison(mismatched)
	if err == nil && string(normalized) == string(different) {
		t.Fatal("readback of a different operation compared equally")
	}
}
