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
		_, _ = fmt.Fprintln(stderr, "researchcheck: capture replay could not complete")
		return 1
	}
	if _, err := fmt.Fprintln(stdout, report.Text); err != nil {
		return 1
	}
	return 0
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
	if !captureReplayVersionValid(request, len(object)) {
		return governance.ResearchRequest{}, invalid
	}
	if request.Family != specificationCoverageTool && request.Family != "formal-semantic-validation" ||
		request.Mode != "recorded" && request.Mode != "source-bound" || !filepath.IsAbs(request.Root) ||
		len(request.SourceRoots) != 1 || request.SourceRoots["OpenRAE/rae"] != request.Root && request.SourceRoots["OpenRAE/sdl"] != request.Root ||
		!filepath.IsLocal(request.Manifest) || path.Clean(request.Manifest) != request.Manifest ||
		!strings.HasPrefix(request.Manifest, "docs/research/"+request.Family+"/") {
		return governance.ResearchRequest{}, invalid
	}
	result := governance.ResearchRequest{Tool: request.Family, Root: request.Root, Mode: "capture-replay", ManifestPath: request.Manifest}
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
		case "solver":
			result.SolverPath, result.SolverSHA256 = tool.Path, tool.SHA256
		default:
			return governance.ResearchRequest{}, invalid
		}
	}
	if request.Version == 2 && result.ObserverPath == "" {
		return governance.ResearchRequest{}, invalid
	}
	return result, nil
}

func captureReplayVersionValid(request captureReplayRequest, count int) bool {
	switch request.Version {
	case 1:
		return count == 6 && len(request.Tools) == 0
	case 2:
		return count == 7 && len(request.Tools) >= 1 && len(request.Tools) <= 2
	default:
		return false
	}
}
