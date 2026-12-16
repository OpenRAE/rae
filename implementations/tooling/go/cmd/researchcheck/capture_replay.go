package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const captureRequestLimit = 2 << 20
const specificationCoverageTool = "specification-coverage"

type captureReplayTool struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type captureReplayRequest struct {
	Version     int                          `json:"version"`
	Family      string                       `json:"family"`
	Mode        string                       `json:"mode"`
	Root        string                       `json:"bundle_root"`
	Manifest    string                       `json:"manifest_path"`
	SourceRoots map[string]string            `json:"source_roots"`
	Tools       map[string]captureReplayTool `json:"tools"`
}

func runCaptureReplay(ctx context.Context, input io.Reader, stdout, stderr io.Writer) int {
	request, err := readCaptureReplay(input)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "researchcheck: invalid capture replay request")
		return 2
	}
	report, err := governance.CheckResearch(ctx, request)
	if err != nil || report.Text == "" {
		writeCaptureReplayFailure(stderr, err)
		return 1
	}
	if _, err := fmt.Fprintln(stdout, report.Text); err != nil {
		return 1
	}
	return 0
}

func writeCaptureReplayFailure(stderr io.Writer, err error) {
	if classified, ok := errors.AsType[*fault.Error](err); ok {
		_, _ = fmt.Fprintln(stderr, "researchcheck: capture replay failed:", classified.Code())
		return
	}
	_, _ = fmt.Fprintln(stderr, "researchcheck: capture replay could not complete")
}

func readCaptureReplay(input io.Reader) (governance.ResearchRequest, error) {
	invalid := errors.New("invalid capture replay request")
	raw, err := io.ReadAll(io.LimitReader(input, captureRequestLimit+1))
	if err != nil {
		return governance.ResearchRequest{}, invalid
	}
	value, err := ingress.Parse(raw, ingress.Limits{MaxBytes: captureRequestLimit, MaxDepth: 64}, ingress.Object)
	if err != nil {
		return governance.ResearchRequest{}, invalid
	}
	var request captureReplayRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return governance.ResearchRequest{}, invalid
	}
	object, ok := value.(map[string]any)
	if !ok {
		return governance.ResearchRequest{}, invalid
	}
	if !captureReplayEnvelopeValid(request, len(object)) {
		return governance.ResearchRequest{}, invalid
	}
	result := governance.ResearchRequest{Tool: request.Family, Root: request.Root, Mode: "capture-replay", ManifestPath: request.Manifest}
	if request.Mode == "collect" {
		result.Mode = "capture-collect"
	}
	return captureReplayTools(request, result)
}

func captureReplayTools(request captureReplayRequest, result governance.ResearchRequest) (governance.ResearchRequest, error) {
	invalid := errors.New("invalid capture replay tools")
	for name, tool := range request.Tools {
		pin, err := hex.DecodeString(tool.SHA256)
		if err != nil || len(pin) != 32 || strings.ToLower(tool.SHA256) != tool.SHA256 || tool.Path != "/tools/"+name {
			return governance.ResearchRequest{}, invalid
		}
		switch name {
		case "observer":
			result.ObserverPath, result.ObserverSHA256 = tool.Path, tool.SHA256
		case "proof":
			if request.Family != crossingCaptureTextParticipantCrossing {
				return governance.ResearchRequest{}, invalid
			}
			result.ProofToolPath, result.ProofToolSHA256 = tool.Path, tool.SHA256
		case "solver":
			result.SolverPath, result.SolverSHA256 = tool.Path, tool.SHA256
		default:
			return governance.ResearchRequest{}, invalid
		}
	}
	if request.Family == crossingCaptureTextParticipantCrossing && (request.Version != 2 || result.ProofToolPath == "" || result.SolverPath != "") {
		return governance.ResearchRequest{}, invalid
	}
	if request.Version == 2 && result.ObserverPath == "" {
		return governance.ResearchRequest{}, invalid
	}
	return result, nil
}

func captureReplayEnvelopeValid(request captureReplayRequest, count int) bool {
	if request.Version == 1 && (count != 6 || len(request.Tools) != 0) || request.Version == 2 && (count != 7 || len(request.Tools) < 1 || len(request.Tools) > 3) || request.Version != 1 && request.Version != 2 {
		return false
	}
	if request.Family != specificationCoverageTool && request.Family != "formal-semantic-validation" && request.Family != crossingCaptureTextParticipantCrossing ||
		request.Mode != "recorded" && request.Mode != "source-bound" && (request.Family != crossingCaptureTextParticipantCrossing || request.Mode != "collect") || !filepath.IsAbs(request.Root) ||
		len(request.SourceRoots) != 1 || request.SourceRoots["OpenRAE/rae"] != request.Root ||
		!filepath.IsLocal(request.Manifest) || path.Clean(request.Manifest) != request.Manifest ||
		!strings.HasPrefix(request.Manifest, "docs/research/"+request.Family+"/") {
		return false
	}
	return true
}
