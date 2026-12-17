package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
)

func TestMappingKeepsGapsContradictionsAndSafetySeparate(t *testing.T) {
	initial := singleDocument(concreteInitial(), "concrete")
	for _, row := range []struct {
		name                  string
		input                 nativeObservation
		classification, issue string
	}{
		{"timing", nativeObservation{InputClass: "plain", Cut: "p0", Initial: initial, Timed: true}, "incompatible", "timing-excluded"},
		{"backend", nativeObservation{InputClass: "plain", Cut: "p0", Initial: initial, BackendCalls: 1}, "incompatible", "external-application-outside-crossing-model"},
		{"error", nativeObservation{InputClass: "plain", Cut: "p0", Initial: initial, ErrorType: new("ConflictError")}, "incompatible", "unmodeled-error"},
		{"identity", nativeObservation{InputClass: "plain", Cut: "p0", Initial: initial, Issues: []string{"identity-context-mismatch"}}, "incompatible", "identity-context-mismatch"},
		{"missing", nativeObservation{InputClass: "plain", Cut: "p0", Initial: initial, Events: []mappingEvent{}, Issues: []string{}, InitialIssues: []string{}}, "observation-gap", "incomplete-observation"},
		{"contradiction", nativeObservation{InputClass: "plain", Cut: "p0", Initial: initial, Events: []mappingEvent{{Label: "crossing.delivery", Ordinal: new(0)}}, WitnessCount: 1}, "incompatible", "transition-mismatch"},
		{"unsafe", nativeObservation{InputClass: "plain", Cut: "p0", Initial: initial, Issues: []string{"audit-prefix-changed"}}, "invalid-evidence", "audit-prefix-changed"},
		{"unmapped", nativeObservation{InputClass: "plain", Cut: "p0", InitialIssues: []string{"initial-cut-unmapped"}}, "observation-gap", "initial-cut-unmapped"},
	} {
		t.Run(row.name, func(t *testing.T) {
			got, err := assessMapping(t.Context(), row.input)
			if err != nil {
				t.Fatal(err)
			}
			if got["classification"] != row.classification {
				t.Fatal("wrong classification", got["classification"])
			}
			issues, ok := got["issues"].([]string)
			if !ok {
				t.Fatal("invalid issue list")
			}
			found := slices.Contains(issues, row.issue)
			if !found {
				t.Fatal("lost finding", row.issue)
			}
		})
	}
}

func TestMappingWitnessOrderAndFinalOutcomeRemainBinding(t *testing.T) {
	o := completeMappingObservation(t)
	report, err := assessMapping(t.Context(), o)
	if err != nil || report["classification"] != "match" {
		t.Fatal("complete synthetic path rejected", report, err)
	}
	for i := range o.Events {
		if o.Events[i].Label == "internal.atomic-commit" {
			o.Events[i].Facts["operation_state"] = "failed"
		}
	}
	report, err = assessMapping(t.Context(), o)
	if err != nil || report["classification"] != "incompatible" {
		t.Fatal("final outcome contradiction hidden", report, err)
	}
	o.Events[0].Ordinal = new(1)
	report, err = assessMapping(t.Context(), o)
	if err != nil || report["classification"] == "match" {
		t.Fatal("out of order witnesses admitted", report, err)
	}
}

func completeMappingObservation(t *testing.T) nativeObservation {
	t.Helper()
	state := concreteInitial()
	o := nativeObservation{InputClass: "plain", Cut: "p0", Initial: singleDocument(state, "concrete")}
	for state.Phase != "terminal" {
		arcs, err := concreteNext(state)
		if err != nil {
			t.Fatal(err)
		}
		selected := arcs[0]
		if state.Phase == "idle" {
			for _, arc := range arcs {
				if arc.Label == "crossing.request" && arc.Target.Input == "plain" {
					selected = arc
					break
				}
			}
		}
		event := mappingEvent{Label: selected.Label, Ordinal: new(len(o.Events)), Facts: map[string]any{"operation_state": "succeeded"}}
		o.Events = append(o.Events, event)
		state = selected.Target
	}
	o.WitnessCount = len(o.Events)
	return o
}

func TestMappingReportRefusesNullScalarsAndUnknownFields(t *testing.T) {
	o := nativeObservation{InputClass: "plain", Cut: "p0", Initial: singleDocument(concreteInitial(), "concrete")}
	raw, err := json.Marshal(map[string]any{"version": 1, "cases": map[string]nativeObservation{"synthetic": o}})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := decodeObject(raw, 2<<20)
	if err != nil || checkMappingCaseShapes(doc) != nil {
		t.Fatal("valid native report refused", err)
	}
	for _, replacement := range [][2]string{{`"timed":false`, `"timed":null`}, {`"backend_calls":0`, `"backend_calls":null`}, {`"cut":"p0"`, `"cut":false`}} {
		bad := bytes.Replace(raw, []byte(replacement[0]), []byte(replacement[1]), 1)
		if bytes.Equal(bad, raw) {
			t.Fatal("invalid report fixture was unchanged")
		}
		doc, err = decodeObject(bad, 2<<20)
		if err == nil && checkMappingCaseShapes(doc) == nil {
			t.Fatal("invalid native report scalar admitted")
		}
	}
}
