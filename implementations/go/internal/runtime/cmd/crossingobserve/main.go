// Command crossingobserve returns synthetic observations from public runtime calls.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const crossingOperation = "observe-crossing-cases"
const integrityOperation = "validate-crossing-integrity"

type observerInput struct {
	ControlScenario json.RawMessage `json:"control_scenario"`
	Control         json.RawMessage `json:"control"`
	Flow            json.RawMessage `json:"flow"`
	Decision        json.RawMessage `json:"decision"`
	Scenario        json.RawMessage `json:"scenario"`
	Implementation  json.RawMessage `json:"implementation"`
}

func main() { os.Exit(run(context.Background(), os.Stdin, os.Stdout, os.Stderr)) }

type observerRequest struct {
	Version   int             `json:"version"`
	Operation string          `json:"operation"`
	Input     json.RawMessage `json:"input"`
}

func readObserverRequest(input io.Reader) (observerRequest, error) {
	raw, err := io.ReadAll(io.LimitReader(input, (64<<20)+1))
	if err != nil {
		return observerRequest{}, err
	}
	if _, err = ingress.Parse(raw, ingress.Limits{MaxBytes: 64 << 20, MaxDepth: 1024}, ingress.Object); err != nil {
		return observerRequest{}, err
	}
	var request observerRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&request); err != nil || request.Version != 1 {
		return observerRequest{}, errObservation
	}
	return request, nil
}
func run(ctx context.Context, input io.Reader, output, errorOutput io.Writer) int {
	request, err := readObserverRequest(input)
	if err != nil {
		return observationFailure(errorOutput, 2)
	}
	var result any
	var status int
	switch request.Operation {
	case crossingOperation:
		result, status = observeCrossingRequest(ctx, request.Input)
	case integrityOperation:
		result, status = validateCrossingRequest(ctx, request.Input)
	default:
		return observationFailure(errorOutput, 2)
	}
	if status != 0 {
		return observationFailure(errorOutput, status)
	}
	response := map[string]any{"version": 1, "operation": request.Operation, "result": result}
	data, err := json.Marshal(response)
	if err != nil || len(data) > 64<<20 {
		return observationFailure(errorOutput, 1)
	}
	if _, err = output.Write(append(data, '\n')); err != nil {
		return 1
	}
	return 0
}
func observeCrossingRequest(ctx context.Context, raw json.RawMessage) (any, int) {
	var fixtures observerInput
	if err := observerStrictDecode(raw, &fixtures); err != nil || !fixtures.complete() {
		return nil, 2
	}
	result, err := observeCrossingCases(ctx, fixtures)
	if err != nil {
		return nil, 1
	}
	identity, err := observerSourceDigests()
	if err != nil {
		return nil, 1
	}
	return map[string]any{"cases": result, "source_digests": identity}, 0
}
func (input observerInput) complete() bool {
	return input.ControlScenario != nil && input.Control != nil && input.Flow != nil && input.Decision != nil && input.Scenario != nil && input.Implementation != nil
}
func validateCrossingRequest(ctx context.Context, raw json.RawMessage) (any, int) {
	var evidence struct {
		Cases map[string]*crossingObservation `json:"cases"`
	}
	if err := observerStrictDecode(raw, &evidence); err != nil || len(evidence.Cases) == 0 || len(evidence.Cases) > 64 {
		return nil, 2
	}
	shape, err := crossingWireShape(raw)
	if err != nil {
		return nil, 2
	}
	findings, err := validateCrossingCases(ctx, evidence.Cases)
	if err != nil {
		return nil, 1
	}
	for name := range shape {
		if !slices.Contains(findings[name], "history-integrity-invalid") {
			findings[name] = append(findings[name], "history-integrity-invalid")
			slices.Sort(findings[name])
		}
	}
	return map[string]any{"cases": findings}, 0
}

func observationFailure(out io.Writer, status int) int {
	_, _ = fmt.Fprintln(out, "crossingobserve: observation failed admission")
	return status
}

var errObservation = errors.New("crossing observation could not complete")

func observerDecode(raw []byte, target any) error {
	if _, err := ingress.Parse(raw, observerLimits(), ingress.Object); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func observerStrictDecode(raw []byte, target any) error {
	if _, err := ingress.Parse(raw, ingress.Limits{MaxBytes: 64 << 20, MaxDepth: 128}, ingress.Object); err != nil {
		return err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}
