// Command researchobserve returns one native research observation on standard output.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
)

const (
	envelopeBytes      = 64 << 20
	envelopeDepth      = 1024
	catalogOp          = "check-relation-catalog"
	claimOp            = "check-claim-binding"
	completenessOp     = "evaluate-completeness"
	fixtureOp          = "check-contract-fixture"
	familiesOp         = "runtime-families"
	catalogFactsOp     = "catalog-facts"
	referenceFactsOp   = "runtime-reference-facts"
	referencePathsOp   = "observe-reference-paths"
	sdlExampleOp       = "admit-sdl-example"
	expExampleOp       = "admit-experiment-example"
	portableSDLOp      = "observe-portable-sdl"
	coverageContractOp = "observe-coverage-contract"
)

type observationInput struct {
	operation         string
	data              []byte
	contract          string
	kind              string
	entry             string
	caseID            string
	formalParticipant *formalParticipantInput
	formalAnalysis    *formalAnalysisInput
	referencePaths    []string
	sources           map[string][]byte
}

type observationDiagnostic struct {
	Code    string `json:"code"`
	Pointer string `json:"pointer"`
}

type observationRefusal struct {
	Code        string                  `json:"code"`
	Message     string                  `json:"message"`
	Diagnostics []observationDiagnostic `json:"diagnostics"`
}

type observationOutput struct {
	Version   int                 `json:"version"`
	Operation string              `json:"operation"`
	Result    any                 `json:"result,omitempty"`
	Refusal   *observationRefusal `json:"refusal,omitempty"`
}

func main() { os.Exit(run(context.Background(), os.Stdin, os.Stdout, os.Stderr)) }

func run(ctx context.Context, input io.Reader, output, errorOutput io.Writer) int {
	request, err := readObservation(input)
	if err != nil {
		_, _ = fmt.Fprintln(errorOutput, "researchobserve:", err)
		return 2
	}
	response, err := observe(ctx, request)
	if err != nil {
		_, _ = fmt.Fprintln(errorOutput, "researchobserve:", err)
		return 1
	}
	if err := json.NewEncoder(output).Encode(response); err != nil {
		return 1
	}
	return 0
}

func readObservation(input io.Reader) (observationInput, error) {
	data, err := io.ReadAll(io.LimitReader(input, envelopeBytes+1))
	if err != nil {
		return observationInput{}, err
	}
	if _, invalid := ingress.Parse(data, ingress.Limits{MaxBytes: envelopeBytes, MaxDepth: envelopeDepth}, ingress.Object); invalid != nil {
		return observationInput{}, errors.New("invalid request envelope")
	}
	envelope, err := observationObject(data)
	if err != nil || len(envelope) != 3 || string(bytes.TrimSpace(envelope["version"])) != "1" {
		return observationInput{}, errors.New("invalid request envelope")
	}
	var request observationInput
	if invalid := json.Unmarshal(envelope["operation"], &request.operation); invalid != nil {
		return observationInput{}, errors.New("invalid request operation")
	}
	fields, err := observationObject(envelope["input"])
	if err != nil {
		return observationInput{}, err
	}
	return request.parseInput(fields)
}

func (request observationInput) parseInput(fields map[string]json.RawMessage) (observationInput, error) {
	switch request.operation {
	case referencePathsOp:
		paths, err := parseReferencePaths(fields)
		request.referencePaths = paths
		return request, err
	case formalParticipantOp:
		input, err := parseFormalParticipant(fields)
		request.formalParticipant = input
		return request, err
	case formalAnalysisOp:
		input, err := parseFormalAnalysis(fields)
		request.formalAnalysis = input
		return request, err
	case catalogOp, claimOp:
		if len(fields) != 1 {
			return observationInput{}, errors.New("request requires a document input")
		}
	case completenessOp, familiesOp, catalogFactsOp, referenceFactsOp:
		if len(fields) != 0 {
			return observationInput{}, fmt.Errorf("%s requires an empty input", request.operation)
		}
		return request, nil
	case fixtureOp:
		if len(fields) != 3 || !observationString(fields["contract_id"], &request.contract) || !observationString(fields["kind"], &request.kind) {
			return observationInput{}, errors.New("fixture operation requires a contract and kind")
		}
	case coverageContractOp:
		if len(fields) != 2 || !observationString(fields["kind"], &request.kind) || coverageContractID(request.kind) == "" {
			return observationInput{}, errors.New("invalid coverage contract kind")
		}
	case sdlExampleOp, expExampleOp, portableSDLOp:
		return request.parseSources(fields)
	default:
		return observationInput{}, errors.New("unknown request operation")
	}
	if err := json.Unmarshal(fields["document"], &request.data); err != nil || request.data == nil {
		return observationInput{}, errors.New("document input must be Base64")
	}
	return request, nil
}

func observationString(raw json.RawMessage, value *string) bool {
	return json.Unmarshal(raw, value) == nil && *value != ""
}

func observationObject(data []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	open, err := decoder.Token()
	if err != nil || open != json.Delim('{') {
		return nil, errors.New("expected an object")
	}
	members := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok || members[key] != nil {
			return nil, errors.New("invalid or duplicate object member")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		members[key] = value
	}
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data after object")
	}
	return members, nil
}
