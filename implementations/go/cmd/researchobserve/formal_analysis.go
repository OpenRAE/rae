package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	command "github.com/OpenRAE/rae/implementations/go/command/authoring"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"

	"github.com/OpenRAE/rae/implementations/go/processor/analysis"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const formalAnalysisOp = "observe-formal-analysis"
const formalSatisfiability = "satisfiability"

type formalAnalysisInput struct {
	Entry     string            `json:"entry"`
	Kind      string            `json:"kind"`
	Sources   map[string][]byte `json:"sources"`
	Evidence  []byte            `json:"evidence"`
	Solver    string            `json:"solver_path"`
	SolverSHA string            `json:"solver_sha256"`
}

func parseFormalAnalysis(fields map[string]json.RawMessage) (*formalAnalysisInput, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	var input formalAnalysisInput
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&input); err != nil || len(fields) != 6 || !fs.ValidPath(input.Entry) || len(input.Sources) != 1 || input.Sources[input.Entry] == nil || len(input.Evidence) == 0 || len(input.Evidence) > 512<<10 || len(input.Sources[input.Entry]) > 512<<10 || !slices.Contains([]string{formalSatisfiability, "exploit-path"}, input.Kind) {
		return nil, errors.New("invalid formal analysis input")
	}
	for part := range strings.SplitSeq(input.Entry, "/") {
		if strings.HasPrefix(part, ".") {
			return nil, errors.New("hidden formal input path")
		}
	}
	return &input, nil
}

func observeFormalAnalysis(ctx context.Context, input *formalAnalysisInput) (observationOutput, error) {
	out := observationOutput{Version: 1, Operation: formalAnalysisOp}
	request := analysis.Request{Kind: input.Kind}
	contract := "exploit-path-analysis-evidence-v1"
	if input.Kind == formalSatisfiability {
		// OpenSolver independently checks the repository's fixed Z3 build pin.
		if !filepath.IsAbs(input.Solver) || input.SolverSHA != "e583c4186a45e72411fa2cb2048401eed03f0f8e5f24694676a8f6271a50b765" {
			return out, errors.New("formal analysis requires the admitted solver pin")
		}
		solver, err := analysis.OpenSolver(input.Solver)
		if err != nil {
			return out, err
		}
		request.Solver = solver
		options := sdl.DefaultParseOptions()
		options.MigrationPolicy = sdl.AcceptMigration
		request.Source = &analysis.SourceInput{Source: sdl.SourceContext{Root: filepath.Base(input.Entry), RootBytes: input.Sources[input.Entry]}, Options: options}
		contract = "scenario-satisfiability-evidence-v2"
	} else {
		request.Input = &analysis.JSONInput{SourceID: filepath.Base(input.Entry), Data: input.Sources[input.Entry]}
	}
	owner, err := admission.New()
	if err != nil {
		return out, err
	}
	historical, err := formalDecodeModel(input.Evidence)
	if err != nil {
		return out, err
	}
	if err = owner.CheckPortable(contract, input.Evidence, ingress.Limits{MaxBytes: 512 << 10, MaxDepth: 128}); err != nil {
		return out, err
	}
	projected, err := formalAnalysisProjection(historical, input.Kind)
	if err != nil {
		return out, err
	}
	raw, err := json.Marshal(projected)
	if err != nil {
		return out, err
	}
	direct, err := analysis.AnalyzeContext(ctx, request)
	if err != nil {
		return out, err
	}
	replay, err := analysis.ReplayBytesContext(ctx, request, raw)
	if err != nil {
		return out, err
	}
	cli, err := formalAnalysisCLI(ctx, input)
	if err != nil {
		return out, err
	}
	out.Result = map[string]any{"direct": direct.Document, "replay": replay.Document, "cli": cli, "historical": historical}
	return out, ctx.Err()
}

func formalAnalysisProjection(historical map[string]any, kind string) (map[string]any, error) {
	raw, err := json.Marshal(historical)
	if err != nil {
		return nil, err
	}
	projected, err := formalDecodeModel(raw)
	if err != nil {
		return nil, err
	}
	if kind != formalSatisfiability {
		return projected, nil
	}
	config, ok := projected["solver_configuration"].(map[string]any)
	if !ok {
		return nil, errors.New("formal evidence lacks its solver configuration")
	}
	digest, err := formalCanonicalDigest(config)
	if err != nil || projected["solver_configuration_digest"] != digest {
		return nil, errors.New("formal solver configuration digest differs")
	}
	if config["profile"] != "raes-z3-finite-domain/v1" || config["package"] != "z3-solver" {
		return nil, errors.New("unknown archived solver identity")
	}
	config["profile"], config["package"], config["package_version"] = "raes-z3-finite-domain/v2", "raes-go-z3-smtlib", "1.0.0"
	projected["solver_configuration_digest"], err = formalCanonicalDigest(config)
	return projected, err
}

func formalCanonicalDigest(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	raw, err = canonjson.JCS(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return formalSHA256Prefix + hex.EncodeToString(sum[:]), nil
}

type formalLimitedOutput struct {
	bytes.Buffer

	limit  int
	cancel context.CancelFunc
}

func (out *formalLimitedOutput) Write(data []byte) (int, error) {
	if len(data) > out.limit-out.Len() {
		out.cancel()
		return 0, errors.New("formal command output exceeds its byte limit")
	}
	return out.Buffer.Write(data)
}

// The observer is a single-request process. The private directory and sole
// environment variable cannot affect another request or caller streams.
func formalAnalysisCLI(ctx context.Context, input *formalAnalysisInput) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	stage, err := stageFormalCommand(input)
	if err != nil {
		return nil, err
	}
	defer stage.close()
	stdout := &formalLimitedOutput{limit: 512 << 10, cancel: cancel}
	stderr := &formalLimitedOutput{limit: 16 << 10, cancel: cancel}
	code, err := runFormalLeaf(ctx, input, stdout, stderr)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if code != 0 || stderr.Len() != 0 {
		return nil, errors.New("formal production command failed")
	}
	raw := stdout.Bytes()
	if _, err = ingress.Parse(raw, ingress.Limits{MaxBytes: 512 << 10, MaxDepth: 128}, ingress.Object); err != nil {
		return nil, err
	}
	return formalDecodeModel(raw)
}
func runFormalLeaf(ctx context.Context, input *formalAnalysisInput, stdout, stderr *formalLimitedOutput) (int, error) {
	profile := "raes-exploit-path-analysis-v1"
	if input.Kind == formalSatisfiability {
		profile = "raes-finite-domain-satisfiability-v1"
	}
	for _, leaf := range command.Commands() {
		if slices.Equal(leaf.Path, []string{"processor", input.Kind}) {
			return leaf.Run(ctx, []string{input.Entry, "--profile", profile}, command.Streams{In: strings.NewReader(""), Out: stdout, Err: stderr}), nil
		}
	}
	return 0, errors.New("formal production command is unavailable")
}

type formalCommandStage struct {
	directory, previous string
	environment         map[string]*string
}

func stageFormalCommand(input *formalAnalysisInput) (*formalCommandStage, error) {
	dir, err := os.MkdirTemp("", "formal-command-")
	if err != nil {
		return nil, err
	}
	stage := &formalCommandStage{directory: dir, environment: map[string]*string{}}
	if stage.previous, err = os.Getwd(); err != nil {
		stage.close()
		return nil, err
	}
	file := filepath.Join(dir, filepath.FromSlash(input.Entry))
	if err = os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		stage.close()
		return nil, err
	}
	if err = os.WriteFile(file, input.Sources[input.Entry], 0o400); err != nil {
		stage.close()
		return nil, err
	}
	if err = os.Chdir(dir); err != nil {
		stage.close()
		return nil, err
	}
	environment := map[string]string{"XDG_CACHE_HOME": filepath.Join(dir, "cache")}
	if input.Kind == formalSatisfiability {
		environment["RAES_Z3"] = input.Solver
	}
	if err = stage.setEnvironment(environment); err != nil {
		stage.close()
		return nil, err
	}
	return stage, nil
}
func (stage *formalCommandStage) setEnvironment(values map[string]string) error {
	for name, value := range values {
		if old, found := os.LookupEnv(name); found {
			stage.environment[name] = &old
		} else {
			stage.environment[name] = nil
		}
		if err := os.Setenv(name, value); err != nil {
			return err
		}
	}
	return nil
}
func (stage *formalCommandStage) close() {
	if stage.previous != "" {
		_ = os.Chdir(stage.previous)
	}
	for name, value := range stage.environment {
		if value == nil {
			_ = os.Unsetenv(name)
		} else {
			_ = os.Setenv(name, *value)
		}
	}
	_ = os.RemoveAll(stage.directory)
}
