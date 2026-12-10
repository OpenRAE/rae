package main

import (
	"testing"
	"time"
)

func TestCaptureDate(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 3, 2, 0, 0, 0, 123456000, time.UTC)
	for _, test := range []struct{ input, utc string }{
		{"2026-03-01T00:00:00+00", "2026-03-01T00:00:00Z"},
		{"2026-03-01 01:02+01:02", "2026-03-01T00:00:00Z"},
		{"20260301T000001-015959", "2026-03-01T02:00:00Z"},
		{"2026-W09-7T00Z", "2026-03-01T00:00:00Z"},
		{"2026W09T00Z", "2026-02-23T00:00:00Z"},
		{"2026-03-01T00:00:00+00:60", "2026-02-28T23:00:00Z"},
		{"2026-03-01T00:00:00.5000019+00:00:00,5", "2026-03-01T00:00:00.000001Z"},
		{"2026-03-02T00:00:00.1234569Z", "2026-03-02T00:00:00.123456Z"},
		{"2026-03-01T00:00:00+24:00", ""},
		{"2026-03-01T00:00:00-235960", ""},
		{"2026-03-01T00:00:00+00:00.5", ""},
		{"2026-03-01T24:00:00Z", ""},
		{"2026-03-01T00:00:60Z", ""},
		{"2026-03-01T0000:00Z", ""},
		{"2026-03-01T00:00:00", ""},
		{"2026-02-29T00Z", ""},
		{"0000-03-01T00Z", ""},
		{"2026-03-02T00:00:00.123457Z", ""},
	} {
		t.Run(test.input, func(t *testing.T) {
			got, err := captureDate(test.input, now)
			if test.utc == "" {
				if err == nil {
					t.Fatalf("captureDate accepted %s", got)
				}
				return
			}
			if err != nil || got.UTC().Format(time.RFC3339Nano) != test.utc {
				t.Fatalf("captureDate = %v, %v; want %s", got, err, test.utc)
			}
		})
	}
}
