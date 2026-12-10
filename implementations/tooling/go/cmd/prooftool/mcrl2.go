package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const modelLimit = 64 << 10

var (
	autHeader = regexp.MustCompile(`^des \(([0-9]{1,6}), ([0-9]{1,7}), ([0-9]{1,6})\)$`)
	autEdge   = regexp.MustCompile(`^\(([0-9]{1,6}),"([a-z.-]{1,48})",([0-9]{1,6})\)$`)
	autLines  = regexp.MustCompile(`\r\n|[\n\r\v\f\x1c-\x1e]`)
)

type modelEdge struct {
	from, to int
	label    string
}

func decimal(text string) int {
	// Callers match a bounded decimal field before conversion.
	number, _ := strconv.Atoi(text)
	return number
}

func validateAUT(data []byte) error {
	if len(data) > modelLimit {
		return refusal("AUT exceeds byte limit")
	}
	for _, value := range data {
		if value > 127 {
			return refusal("invalid AUT encoding")
		}
	}
	lines := autLines.Split(string(data), -1)
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	header := autHeader.FindStringSubmatch(lines[0])
	if header == nil {
		return refusal("invalid AUT header")
	}
	initial, edges, states := decimal(header[1]), decimal(header[2]), decimal(header[3])
	if states > 512 || initial >= states || edges != len(lines)-1 {
		return refusal("invalid AUT counts")
	}
	return validateModelEdges(lines[1:], states)
}

func validateModelEdges(lines []string, states int) error {
	seen := make(map[modelEdge]struct{}, len(lines))
	for _, line := range lines {
		match := autEdge.FindStringSubmatch(line)
		if match == nil {
			return refusal("invalid AUT edge")
		}
		edge := modelEdge{from: decimal(match[1]), to: decimal(match[3]), label: match[2]}
		if edge.from >= states || edge.to >= states || !modelLabel(edge.label) {
			return refusal("invalid AUT label or endpoint")
		}
		if _, exists := seen[edge]; exists {
			return refusal("duplicate AUT edge")
		}
		seen[edge] = struct{}{}
	}
	return nil
}

func modelLabel(label string) bool {
	switch label {
	case "internal", "crossing.request", "crossing.decision.permit", "crossing.decision.deny",
		"crossing.decision.unsupported", "crossing.transform", "crossing.declassify", "crossing.delivery",
		"crossing.observation", "crossing.replay.reject", "policy.cut.advance":
		return true
	default:
		return false
	}
}

func mcrl2Sandbox(tool, inputs, output, mode string, formula bool) ([]string, error) {
	switch mode {
	case "bisim", "branching-bisim":
	case "weak-bisim", "dpbranching-bisim":
		if formula {
			return nil, refusal("unsupported comparison mode")
		}
	default:
		return nil, refusal("unsupported comparison mode")
	}
	args := sandboxStart("/opt", "/usr", "/etc")
	args = mountRuntime(args, "/usr/lib", "/usr/lib64", "/lib", "/lib64", "/etc/ld.so.cache")
	args = append(args,
		readOnlyBindFlag, tool, "/opt/mcrl2",
		readOnlyBindFlag, inputs, "/input",
		"--bind", output, "/output",
		"--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp",
		"--chdir", "/output", setEnvFlag, "LC_ALL", "C",
		"/opt/mcrl2/usr/bin/ltscompare", "--equivalence="+mode, "--tau=internal", "--in1=aut", "--in2=aut")
	if formula {
		args = append(args, "--counter-example", "--counter-example-file=/output/witness.mcf")
	}
	return append(args, "/input/left.aut", "/input/right.aut"), nil
}

type comparison struct {
	Equivalent bool   `json:"equivalent"`
	Formula    []byte `json:"formula"`
}

func parseDecision(stdout []byte) (bool, error) {
	switch string(stdout) {
	case "true\n":
		return true, nil
	case "false\n":
		return false, nil
	default:
		return false, refusal("invalid checker decision")
	}
}

func readComparison(stdout []byte, output string, formula bool) (comparison, error) {
	const unexpectedCheckerOutput = "unexpected checker output"
	equivalent, err := parseDecision(stdout)
	if err != nil {
		return comparison{}, err
	}
	entries, err := os.ReadDir(output)
	if err != nil {
		return comparison{}, refusal(unexpectedCheckerOutput)
	}
	if !formula || equivalent {
		if len(entries) != 0 {
			return comparison{}, refusal(unexpectedCheckerOutput)
		}
		return comparison{Equivalent: equivalent}, nil
	}
	const witness = "witness.mcf"
	if len(entries) != 1 || entries[0].Name() != witness || !entries[0].Type().IsRegular() {
		return comparison{}, refusal(unexpectedCheckerOutput)
	}
	proof, err := readRegular(filepath.Join(output, witness), modelLimit)
	if err != nil {
		return comparison{}, refusal("invalid checker witness")
	}
	return comparison{Formula: proof}, nil
}

func readRegular(name string, limit int64) ([]byte, error) {
	file, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- An explicit input or a private bounded tool output.
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, refusal("missing, unsafe, or oversized input file")
	}
	return readLimited(file, limit)
}

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, refusal("input exceeds byte limit")
	}
	return data, nil
}

func compareModels(ctx context.Context, root, leftFile, rightFile, mode string, formula bool) (comparison, error) {
	if _, err := mcrl2Sandbox("", "", "", mode, formula); err != nil {
		return comparison{}, err
	}
	stage, err := os.MkdirTemp("", "raes-model-check-")
	if err != nil {
		return comparison{}, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	inputs, output := filepath.Join(stage, "input"), filepath.Join(stage, "output")
	if prepareErr := prepareModels(inputs, output, leftFile, rightFile); prepareErr != nil {
		return comparison{}, prepareErr
	}
	tool, err := requireInstallation(ctx, root, mcrl2Selection())
	if err != nil {
		return comparison{}, err
	}
	argv, err := mcrl2Sandbox(tool, inputs, output, mode, formula)
	if err != nil {
		return comparison{}, err
	}
	budget := commandBudget{wall: 45 * time.Second, cpu: 30, memory: 2 << 30, files: 1 << 20, descriptors: 64}
	stdout, stderr, err := runSandbox(ctx, stage, budget, argv, false)
	if err != nil || len(stderr) >= int(budget.files) {
		return comparison{}, refusal("bounded-tool-failed")
	}
	return readComparison(stdout, output, formula)
}

func prepareModels(inputs, output, left, right string) error {
	for _, folder := range []string{inputs, output} {
		if err := os.Mkdir(folder, 0o700); err != nil {
			return err
		}
	}
	for index, name := range []string{left, right} {
		data, err := readRegular(name, modelLimit)
		if err != nil {
			return refusal("missing, unsafe, or oversized AUT input")
		}
		if err := validateAUT(data); err != nil {
			return err
		}
		dest := []string{"left.aut", "right.aut"}[index]
		if err := os.WriteFile(filepath.Join(inputs, dest), data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func sandboxSetupError(output []byte) bool {
	return strings.HasPrefix(strings.TrimSpace(string(output)), "bwrap:")
}

var errSandboxSpawn = errors.New("offline sandbox could not start")
