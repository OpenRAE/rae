package governance

import "testing"

func TestResearchExceptionsKeepPythonDateAndSelectorBehavior(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ input, want string }{
		{"2026-12-11", "2026-12-11"}, {"20261211", "2026-12-11"},
		{"2026-W01", "2025-12-29"}, {"2026W011", "2025-12-29"},
		{"2026-W01-7", "2026-01-04"}, {"2026W017", "2026-01-04"},
		{"2026-W53-7", "2027-01-03"}, {"2025-W53", ""},
		{"0000-W01", ""}, {"2026-W00", ""}, {"2026-W54", ""},
		{"2026-W01-0", ""}, {"2026-W01-8", ""}, {"9999-W52-7", ""},
	} {
		t.Run(test.input, func(t *testing.T) {
			date, valid := pythonISODate(test.input)
			if valid != (test.want != "") || valid && date.Format("2006-01-02") != test.want {
				t.Fatalf("date = %v, valid = %t; want %q", date, valid, test.want)
			}
		})
	}
}

func TestResearchExceptionSelectorsKeepPythonBehavior(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, yaml, today string
		waived, refused   bool
	}{
		{"mapping-selector", "exceptions: [{rule_id: research-case, paths: {docs/research: null}}]", "2026-12-11", true, false},
		{"set-selector", "exceptions: [{rule_id: research-case, paths: !!set {docs/research: null}}]", "2026-12-11", true, false},
		{"string-selector", "exceptions: [{rule_id: research-case, paths: docs}]", "2026-12-11", false, false},
		{"expired", "exceptions: [{rule_id: research-case, expires_at: '2026-W01'}]", "2026-12-11", false, false},
		{"invalid-date", "exceptions: [{rule_id: research-case, expires_at: impossible}]", "2026-12-11", false, true},
		{"invalid-today", "exceptions: [{rule_id: research-case, expires_at: '2026-12-31'}]", "invalid", false, true},
		{"unhashable-requirement", "exceptions: [{rule_id: research-case, requirement_uid: [REQ-1]}]", "2026-12-11", false, true},
		{"untyped-selector", "exceptions: [{rule_id: research-case, paths: [42]}]", "2026-12-11", false, true},
		{"untyped-entry", "exceptions: [42]", "2026-12-11", false, true},
		{"untyped-collection", "exceptions: 42", "2026-12-11", false, true},
		{"string-collection", "exceptions: text", "2026-12-11", false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			exceptions, err := parseExceptions([]byte(test.yaml))
			if err != nil {
				t.Fatal(err)
			}
			findings := []Finding{finding("research-case", "fixture-only", "docs/research/record.json")}
			remaining, err := applyExceptions(findings, exceptions, "REQ-1", test.today)
			if (err != nil) != test.refused {
				t.Fatalf("exception refusal = %v; want refused %t", err, test.refused)
			}
			if err == nil && (len(remaining) == 0) != test.waived {
				t.Fatalf("remaining = %v; want waived %t", remaining, test.waived)
			}
		})
	}
}
