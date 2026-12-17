package main

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"
)

func TestRecordNativePublicStatusCuts(t *testing.T) {
	cases, err := recordedObservations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 2 {
		t.Fatal("wrong native case inventory")
	}
	for id, o := range cases {
		raw, marshalErr := json.Marshal(o)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		var decoded observation
		if decodeErr := json.Unmarshal(raw, &decoded); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		report, checkErr := observe(t.Context(), decoded)
		if checkErr != nil || len(report.Issues) > 0 {
			t.Fatal(id, report.Issues, checkErr)
		}
		if report.CrossingAdded != 2 || len(o.Commits) != 1 || len(o.Events) != 0 {
			t.Fatal("native cuts or hidden observation gap lost", id)
		}
	}
}

func TestObservationWireRejectsNullScalarsAndUnknownFields(t *testing.T) {
	o := nativeObservation(t)
	raw, err := json.Marshal(map[string]observation{"synthetic": o})
	if err != nil {
		t.Fatal(err)
	}
	var valid bytes.Buffer
	if run(t.Context(), bytes.NewReader(raw), &valid, io.Discard) != 0 {
		t.Fatal("valid native observation refused")
	}
	for _, substitution := range [][2]string{{`"timed":false`, `"timed":null`}, {`"backend_calls":0`, `"backend_calls":null`}, {`"cut":"p0"`, `"cut":null`}, {`"policy_cuts":["cut:old","cut:new"]`, `"policy_cuts":["cut:old"]`}, {`"events":[]`, `"events":[],"unknown":true`}} {
		bad := bytes.Replace(raw, []byte(substitution[0]), []byte(substitution[1]), 1)
		if bytes.Equal(bad, raw) {
			t.Fatal("wire regression did not change its input")
		}
		var out bytes.Buffer
		if run(t.Context(), bytes.NewReader(bad), &out, io.Discard) == 0 {
			t.Fatal("invalid native wire admitted")
		}
	}
}

func TestNativeRetryStartingStateRequiresThePriorAudit(t *testing.T) {
	cases, err := recordedObservations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	o := cases["native-status-denied"]
	o.Before, o.BeforeRevision = o.After, o.AfterRevision
	o.RecordsBefore = o.RecordsAfter
	o.AuditBefore = o.Audit
	o.Commits = nil
	before := object(o.Before)
	records, bad := decodeRecords(o.RecordsBefore)
	if bad {
		t.Fatal("native record failed to decode")
	}
	initial, gaps := initialState(o, before, records)
	if initial == nil || len(gaps) > 0 {
		t.Fatal("retained native refusal was not mapped", gaps)
	}
	o.AuditBefore = nil
	initial, gaps = initialState(o, before, records)
	if initial != nil || len(gaps) == 0 {
		t.Fatal("a later audit certified the initial state")
	}
}
