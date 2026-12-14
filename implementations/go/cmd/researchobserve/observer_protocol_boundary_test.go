package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

type failedObservationIO struct{}

func (failedObservationIO) Read([]byte) (int, error)  { return 0, io.ErrUnexpectedEOF }
func (failedObservationIO) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestObserverProtocolRejectsBrokenTransportAndAmbiguousObjects(t *testing.T) {
	t.Parallel()
	if _, err := readObservation(failedObservationIO{}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("read error lost: %v", err)
	}
	for _, raw := range []string{`{"x":1,"x":2}`, `{"x":`, `{"x":1`, `{} {}`} {
		if _, err := observationObject([]byte(raw)); err == nil {
			t.Errorf("ambiguous object accepted: %s", raw)
		}
	}
	for _, raw := range []string{
		`{"version":1,"operation":7,"input":{}}`,
		`{"version":1,"operation":"observe-coverage-contract","input":{"kind":"other","document":"e30="}}`,
		`{"version":1,"operation":"observe-formal-participant","input":{"obligation_id":7,"positive_test_ref":"x","negative_test_ref":"y"}}`,
	} {
		if _, err := readObservation(strings.NewReader(raw)); err == nil {
			t.Errorf("invalid selector accepted: %s", raw)
		}
	}
	var stderr bytes.Buffer
	if code := run(t.Context(), strings.NewReader(`{"version":1,"operation":"runtime-families","input":{}}`), failedObservationIO{}, &stderr); code != 1 {
		t.Fatalf("write failure exit = %d", code)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if code := run(ctx, strings.NewReader(`{"version":1,"operation":"runtime-families","input":{}}`), io.Discard, &stderr); code != 1 || !strings.Contains(stderr.String(), "canceled") {
		t.Fatalf("cancelled observation exit %d: %s", code, stderr.String())
	}
}

func TestFormalParticipantProtocolPreservesFiniteScope(t *testing.T) {
	data, err := formalDecodeModel(formalParticipantInputs)
	if err != nil {
		t.Fatal(err)
	}
	row := formalObject(formalObject(data["obligations"])["ordering-before-causality"])
	response := runCompletenessObservation(t, formalParticipantOp, map[string]any{"obligation_id": "ordering-before-causality", "positive_test_ref": row["positive_test_ref"], "negative_test_ref": row["negative_test_ref"]})
	want := map[string]any{"positive_outcome": "passed", "negative_outcome": "passed", "claim_scope": "finite test-local ordering oracle; no production enforcement claim"}
	if response.Result == nil {
		t.Fatalf("native probe refused: %+v", response.Refusal)
	}
	if diff := cmp.Diff(want, *response.Result); diff != "" {
		t.Fatal(diff)
	}
}

func TestFormalCompatibilityProjectionPreservesNonemptyValues(t *testing.T) {
	t.Parallel()
	if _, _, err := formalDiagnosticProjection(errors.New("unmapped"), observationInput{}); err == nil {
		t.Fatal("unmapped diagnostic was projected")
	}
	if _, _, err := formalUnknownField("/nodes", "fixture.yaml"); err == nil {
		t.Fatal("registered field was projected as unknown")
	}
	for _, empty := range []any{nil, []any{}, map[string]any{}} {
		compiled := map[string]any{"safe_states": empty, "participant_episode_policies": empty, "behavior_specifications": map[string]any{"empty": map[string]any{"episode_policy_address": ""}, "bound": map[string]any{"episode_policy_address": "policy"}}}
		legacyFormalCompilation(compiled)
		want := map[string]any{"behavior_specifications": map[string]any{"empty": map[string]any{}, "bound": map[string]any{"episode_policy_address": "policy"}}}
		if diff := cmp.Diff(want, compiled); diff != "" {
			t.Fatal(diff)
		}
	}
	original := map[string]any{"safe_states": map[string]any{"safe": true}, "participant_episode_policies": []any{"policy"}, "other": "retained"}
	raw, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	legacyFormalCompilation(original)
	got, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, got) {
		t.Fatalf("nonempty compilation changed: %s", got)
	}
}

func TestExampleDiagnosticPreservesNativeRefusals(t *testing.T) {
	t.Parallel()
	row := source.Diagnostic{Code: "sdl.mapping_key_conflict", Pointer: "/fields/name", AuthoredKeys: []string{"Name", "name"}}
	if got := exampleMappingMessage(row); !strings.Contains(got, "Structural field keys 'Name' and 'name' both address 'name'.") {
		t.Fatal(got)
	}
	schemas, err := validation.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"unexpected":true}`)
	err = schemas.CheckLocal("experiment-authoring-input-v1", raw, ingress.Limits{MaxBytes: 1 << 20, MaxDepth: 128})
	if err == nil {
		t.Fatal("expected schema refusal")
	}
	if got := experimentExampleMessage(err, raw); !strings.Contains(got, "missing") || !strings.Contains(got, "Experiment spec contract validation failed") {
		t.Fatal(got)
	}
	response := runCompletenessObservation(t, sdlExampleOp, exampleSDLObserverInput("scenario", "%YAML 1.2\n---\nname: test\n"))
	if response.Refusal == nil || !strings.Contains(response.Refusal.Message, "YAML directives") {
		t.Fatalf("directive refusal = %+v", response)
	}
	if got := experimentExampleMessage(err, []byte("[")); got != err.Error() {
		t.Fatalf("malformed YAML changed the native error: %s", got)
	}
	if got := experimentExampleMessage(err, []byte("[]")); got != err.Error() {
		t.Fatalf("nonmapping YAML changed the native error: %s", got)
	}
	if got := exampleConditionInterval("/conditions/test", []byte("[")); got != "" {
		t.Fatalf("malformed YAML was diagnosed as an interval: %s", got)
	}
	if got := exampleConditionInterval("/conditions/test", []byte("conditions:\n  test:\n    interval: 3\n")); got != "" {
		t.Fatalf("integer interval rejected: %s", got)
	}
}
