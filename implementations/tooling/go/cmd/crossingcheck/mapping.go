package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
)

type mappingEvent struct {
	Label       string            `json:"label"`
	Coordinates map[string]string `json:"coordinates"`
	Facts       map[string]any    `json:"facts"`
	Ordinal     *int              `json:"ordinal"`
}
type nativeObservation struct {
	Binding       map[string]any `json:"runtime_binding"`
	InputClass    string         `json:"input_class"`
	Cut           string         `json:"cut"`
	Events        []mappingEvent `json:"events"`
	Issues        []string       `json:"runtime_safety_issues"`
	CarrierIssues []string       `json:"carrier_issues"`
	Initial       map[string]any `json:"initial_state"`
	InitialIssues []string       `json:"initial_issues"`
	Timed         bool           `json:"timed"`
	EntryPoint    string         `json:"entry_point"`
	FinalSink     bool           `json:"final_sink_enforced"`
	Configuration map[string]any `json:"configuration"`
	Revisions     [2]int64       `json:"snapshot_revisions"`
	WitnessCount  int            `json:"witness_count"`
	BackendCalls  int            `json:"backend_calls"`
	ErrorType     *string        `json:"observed_error"`
	CrossingAdded int            `json:"crossing_rows_added"`
	RecordsAdded  int            `json:"operation_records_added"`
	Outcomes      []string       `json:"operation_outcomes"`
}

func mappingStep(state singleState, event mappingEvent, input string) (singleState, error) {
	arcs, err := concreteNext(state)
	if err != nil {
		return singleState{}, err
	}
	candidates := []singleState{}
	for _, arc := range arcs {
		if arc.Label != event.Label || arc.Label == termCrossingRequest && arc.Target.Input != input {
			continue
		}
		doc := singleDocument(arc.Target, termConcrete)
		matches := true
		for key, value := range event.Coordinates {
			if doc[key] != value {
				matches = false
				break
			}
		}
		if matches {
			candidates = append(candidates, arc.Target)
		}
	}
	if len(candidates) != 1 {
		return singleState{}, invalid("transition-mismatch")
	}
	return candidates[0], nil
}

func mappingInitial(doc map[string]any, g graph[singleState]) (*singleState, error) {
	if doc == nil {
		return nil, invalid(termInitialStateUnmapped)
	}
	raw, err := encoded(doc)
	if err != nil {
		return nil, err
	}
	for _, s := range g.States {
		candidate, err := encoded(singleDocument(s, termConcrete))
		if err != nil {
			return nil, err
		}
		if string(raw) == string(candidate) {
			return &s, nil
		}
	}
	return nil, invalid(termInitialStateUnmapped)
}

func assessMapping(ctx context.Context, o nativeObservation) (map[string]any, error) {
	g, err := singleModel(ctx, termConcrete, 4096)
	if err != nil {
		return nil, err
	}
	state, initialErr := mappingInitial(o.Initial, g)
	issues := append(slices.Clone(o.Issues), o.CarrierIssues...)
	issues = append(issues, o.InitialIssues...)
	safety := []string{}
	for _, code := range o.Issues {
		if code != "identity-context-mismatch" {
			safety = append(safety, code)
		}
	}
	if initialErr != nil {
		issues = append(issues, termInitialStateUnmapped)
	}
	issues = append(issues, mappingCarrierIssues(o)...)
	states := []map[string]any{}
	if state != nil {
		states = append(states, singleDocument(*state, termConcrete))
	}
	if o.WitnessCount != len(o.Events) {
		issues = append(issues, termMissingWitness)
	}
	state, states, eventIssues := mapEvents(state, states, o)
	issues = append(issues, eventIssues...)
	if o.ErrorType != nil {
		issues = append(issues, "unmodeled-error")
	}
	if o.BackendCalls > 0 {
		issues = append(issues, "external-application-outside-crossing-model")
	}
	if state == nil || state.Phase != termTerminal {
		issues = append(issues, "incomplete-observation")
	}
	slices.Sort(issues)
	issues = slices.Compact(issues)
	slices.Sort(safety)
	safety = slices.Compact(safety)
	gaps, classification := mappingClassification(issues, safety)
	visible := []string{}
	for _, e := range o.Events {
		if !strings.HasPrefix(e.Label, "internal.") {
			visible = append(visible, e.Label)
		}
	}
	return map[string]any{"classification": classification, "issues": issues, "runtime_safety_issues": safety, "observation_gaps": gaps, "unexercised": []string{"enabled-choice-completeness", "production-backend", termIndependentReproduction}, "input_class": o.InputClass, termCut: o.Cut, "entry_point": o.EntryPoint, "runtime_binding": o.Binding, "final_sink_enforced": o.FinalSink, "configuration": o.Configuration, "snapshot_revisions": o.Revisions, "backend_calls": o.BackendCalls, "events": o.Events, "visible_events": visible, termStates: states, "crossing_rows_added": o.CrossingAdded, "operation_records_added": o.RecordsAdded, "operation_outcomes": o.Outcomes, "observed_error": o.ErrorType, termEquivalenceResult: termNotEstablished, termRuntimeRealization: termNotEstablished, "backend_conformance": termNotEstablished}, nil
}

func mappingBundle(ctx context.Context, root *os.Root, input string) (map[string][]byte, error) {
	model, err := generateBundle(ctx, root, false)
	if err != nil {
		return nil, err
	}
	retainModels(model)
	modelPins := map[string]string{}
	for name, raw := range model {
		modelPins[name] = digest(raw)
	}

	dir, err := openRoot(input)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	raw, err := readFile(dir, "native-reports.json", 2<<20)
	if err != nil {
		return nil, err
	}
	doc, err := decodeObject(raw, 2<<20)
	if err != nil || len(doc) != 2 || doc[termVersion] != json.Number("1") {
		return nil, invalid("invalid native mapping report")
	}
	if err = checkMappingCaseShapes(doc); err != nil {
		return nil, err
	}
	var envelope struct {
		Version int                          `json:"version"`
		Cases   map[string]nativeObservation `json:"cases"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&envelope); err != nil || len(envelope.Cases) < 1 || len(envelope.Cases) > 64 {
		return nil, invalid("invalid mapping case inventory")
	}
	reports := map[string]any{}
	counts := map[string]int{}
	for id, o := range envelope.Cases {
		report, assessmentErr := assessMapping(ctx, o)
		if assessmentErr != nil {
			return nil, assessmentErr
		}
		reports[id] = report
		classification, _ := report["classification"].(string)
		counts[classification]++
	}
	cases, err := encoded(reports)
	if err != nil {
		return nil, err
	}
	pins, err := sourcePins(root)
	if err != nil {
		return nil, err
	}
	manifest := map[string]any{termSchema: "participant-crossing-runtime-mapping/v1", termProfile: "participant-crossing-dpbb-finite-v1@rev2", "model": "api-423-run-319-crossing-kernel@rev2", termProjection: "participant-crossing-projection@rev1", "taxonomy": "raes-behavioral-relations@rev8", termSourceDigests: pins, "model_artifact_digests": modelPins, "native_report_digest": digest(raw), termArtifactDigests: map[string]string{termCasesJSON: digest(cases)}, "case_counts": counts, "case_count": len(reports), termEquivalenceResult: termNotEstablished, termRuntimeRealization: termNotEstablished, "backend_conformance": termNotEstablished, termLimitations: []string{"Selected native observations use synthetic local policy/providers and a stub backend.", "A case match compares witnessed states and transitions; it proves no enabled-choice completeness.", "Missing observations and native runtime mismatches remain explicit.", "No bisimulation, independent reproduction, whole-runtime, timing, probability or concurrency claim."}}
	raw, err = encoded(manifest)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{termCasesJSON: cases, termManifestJSON: raw}
	return files, boundedBundle(files, 2<<20, 4<<20)
}

func mapEvents(state *singleState, states []map[string]any, o nativeObservation) (*singleState, []map[string]any, []string) {
	issues := []string{}
	for i, event := range o.Events {
		if state == nil {
			break
		}
		if event.Ordinal == nil || *event.Ordinal != i {
			issues = append(issues, termMissingWitness)
			break
		}
		next, err := mappingStep(*state, event, o.InputClass)
		if err != nil {
			issues = append(issues, "transition-mismatch")
			break
		}
		state = &next
		issues = append(issues, mappingOutcome(*state, event)...)
		states = append(states, singleDocument(*state, termConcrete))
	}
	return state, states, issues
}

func mappingOutcome(state singleState, event mappingEvent) []string {
	issues := []string{}

	if event.Label == termInternalAtomicCommit {
		refused := state.Decision == termDeny || state.Decision == termUnsupported
		if refused && event.Facts["operation_state"] != termFailed || !refused && event.Facts["operation_state"] == termFailed {
			issues = append(issues, "final-outcome-mismatch")
		}
	}
	return issues
}

func mappingClassification(issues, safety []string) ([]string, string) {
	gapCodes := []string{termMissingWitness, "incomplete-observation", termInitialStateUnmapped, "initial-cut-unmapped"}
	gaps := []string{}
	onlyGaps := true
	for _, code := range issues {
		if slices.Contains(gapCodes, code) {
			gaps = append(gaps, code)
		} else {
			onlyGaps = false
		}
	}
	classification := "match"
	switch {
	case len(safety) > 0:
		classification = "invalid-evidence"
	case len(issues) > 0 && onlyGaps:
		classification = "observation-gap"
	case len(issues) > 0:
		classification = "incompatible"
	}
	return gaps, classification
}

func mappingCarrierIssues(o nativeObservation) []string {
	issues := []string{}
	if o.Timed {
		issues = append(issues, "timing-excluded")
	}
	if !slices.Contains([]string{termPlain, termTransform, termDeclassify, termUnsupported, termForbidden}, o.InputClass) {
		issues = append(issues, "input-outside-carrier")
	}
	if o.Cut != "p0" && o.Cut != "p1" {
		issues = append(issues, "cut-outside-carrier")
	}
	return issues
}
