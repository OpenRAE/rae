package governance

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
)

var errResearchInputLimit = errors.New("research input exceeds its byte limit")

// ResearchRequest selects a research instrument and its explicit inputs.
// Tool and evidence paths come from the caller, never from candidate records.
type ResearchRequest struct {
	Tool            string
	Root            string
	Mode            string
	NotePath        string
	ObserverPath    string
	ObserverSHA256  string
	SolverPath      string
	SolverSHA256    string
	ManifestPath    string
	ProofToolPath   string
	ProofToolSHA256 string
}

// CheckResearch evaluates one native research instrument against a repository.
func CheckResearch(ctx context.Context, request ResearchRequest) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	switch request.Tool {
	case crossingCaptureFamily, crossingMappingTool, crossingTextParticipantCrossingMachineCheck, "participant-crossing-counterexample-corpus", "participant-crossing-models", crossingTextParticipantCrossingMultiModels, formalValidationTool, specificationCoverageTool, semanticCoverageTool, behavioralClaimsTool, scientificCompletenessTool, sdlLineageTool, exampleLibraryTool, sdlCatalogTool, relatedWorkTool, dslEvaluationTool:
	default:
		return Report{}, errors.New("unknown research instrument")
	}
	if err := validateResearchMode(request); err != nil {
		return Report{}, err
	}
	repo, err := openRepository(request.Root)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = repo.root.Close() }()
	if request.Tool == crossingCaptureFamily {
		return checkCrossingCapture(ctx, repo, request)
	}
	if request.Mode == researchCaptureReplayMode {
		report, native, err := replayNativeResearchCapture(ctx, repo, request)
		if err != nil || native {
			return report, err
		}
	}
	switch request.Tool {
	case crossingMappingTool:
		return checkCrossingMapping(ctx, repo, request)
	case crossingTextParticipantCrossingMachineCheck, "participant-crossing-counterexample-corpus":
		return checkCrossingNative(ctx, repo, request)
	case "participant-crossing-models", crossingTextParticipantCrossingMultiModels:
		_, err := buildCrossingModelBundle(ctx, repo, request.Tool == crossingTextParticipantCrossingMultiModels)
		return crossingModelReport(err)
	case formalValidationTool:
		if request.Mode == researchCaptureReplayMode {
			return replayFormalCapture(ctx, repo, request)
		}
		return checkFormalValidation(ctx, repo, request)
	case specificationCoverageTool:
		if request.Mode == researchCaptureReplayMode {
			return replaySpecificationCoverage(ctx, repo, request)
		}
		return checkSpecificationCoverage(ctx, repo, request)
	case behavioralClaimsTool:
		return checkBehavioralClaims(ctx, repo, request)
	case scientificCompletenessTool:
		return checkScientificCompleteness(ctx, repo, request)
	case sdlLineageTool:
		return checkSDLLineage(ctx, repo, request)
	case exampleLibraryTool:
		return checkExampleLibrary(ctx, repo, request)
	case sdlCatalogTool:
		return checkSDLCatalog(ctx, repo, request)
	case relatedWorkTool:
		return checkRelatedWork(ctx, repo, request)
	case dslEvaluationTool:
		return checkDSLEvaluation(ctx, repo)
	default:
		return checkSemanticCoverage(ctx, repo, request)
	}
}

func validateResearchMode(request ResearchRequest) error {
	if request.ManifestPath != "" && request.Mode != researchCaptureReplayMode && request.Mode != crossingCollectMode {
		return errors.New("an explicit manifest requires capture replay mode")
	}
	switch request.Mode {
	case "":
		return nil
	case string(Inventory):
		if request.Tool == semanticCoverageTool {
			return nil
		}
	case relatedWorkMode:
		if request.Tool == relatedWorkTool {
			return nil
		}
	case crossingCollectMode:
		if request.Tool == crossingCaptureFamily && request.ManifestPath == crossingCaptureProtocol {
			return nil
		}
	case researchCaptureReplayMode:
		if validResearchCaptureRequest(request) {
			return nil
		}
	}
	return errors.New("unknown research instrument mode")
}

func researchText(repo *repository, name string) (string, error) {
	data, err := researchBytes(repo, name)
	if err != nil {
		return "", err
	}
	return researchUTF8(data)
}

func researchUTF8(data []byte) (string, error) {
	if !utf8.Valid(data) {
		return "", errNotUTF8
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n"), nil
}

// Nonblocking open allows the descriptor check to reject a FIFO substituted after Lstat.
func researchBytes(repo *repository, name string) ([]byte, error) {
	return researchBytesWithin(repo, name, math.MaxInt64-1)
}

func researchBytesWithin(repo *repository, name string, limit int64) ([]byte, error) {
	resolved, err := researchPath(repo, name)
	if err != nil {
		return nil, err
	}
	before, err := repo.root.Lstat(resolved)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}
	file, err := repo.root.OpenFile(resolved, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(info, before) {
		return nil, errUnsafePath
	}
	if info.Size() > limit {
		return nil, errResearchInputLimit
	}
	data, err := io.ReadAll(io.LimitReader(file, info.Size()+1))
	if err != nil {
		return nil, err
	}
	if changed, err := repo.root.Lstat(resolved); err != nil || !os.SameFile(info, changed) ||
		int64(len(data)) != info.Size() || !changed.ModTime().Equal(info.ModTime()) {
		return nil, errUnsafePath
	}
	return data, nil
}

func researchRegularPath(repo *repository, name string) (string, bool) {
	if slices.Contains(strings.Split(name, "/"), "..") {
		return "", false
	}
	resolved, err := researchPath(repo, name)
	return resolved, err == nil && repo.file(resolved)
}

func researchPath(repo *repository, name string) (string, error) {
	if filepath.IsAbs(name) || strings.ContainsRune(name, 0) || secretPath(name) {
		return "", errUnsafePath
	}
	// Resolve each component before processing a parent segment. Cleaning the
	// string first could change the meaning of a parent after a symbolic link.
	return repo.resolveLinks(name, make(map[string]bool))
}

func researchVerdict(repo *repository, findings []Finding) (Report, error) {
	if repo.file(exceptionPath) {
		source, err := researchText(repo, exceptionPath)
		if err != nil {
			return Report{}, err
		}
		entries, err := parseExceptions([]byte(source))
		if err != nil {
			return Report{}, err
		}
		findings, err = applyExceptions(findings, entries, "", clock.Read(nil).Format(time.DateOnly))
		if err != nil {
			return Report{}, err
		}
	}
	result := Report{Findings: findings}
	if len(findings) > 0 {
		result.ExitCode = 1
	}
	return result, nil
}

func validResearchCaptureRequest(request ResearchRequest) bool {
	if !filepath.IsLocal(request.ManifestPath) || path.Clean(request.ManifestPath) != request.ManifestPath {
		return false
	}
	if request.Tool == crossingCaptureFamily {
		return strings.HasPrefix(request.ManifestPath, "docs/research/participant-crossing/captures/")
	}
	return (request.Tool == specificationCoverageTool || request.Tool == formalValidationTool) && strings.HasPrefix(request.ManifestPath, "docs/research/"+request.Tool+"/")
}
