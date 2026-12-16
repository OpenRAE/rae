package governance

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

type crossingChecker struct {
	adapter     *researchObserver
	root        string
	comparisons int
}
type crossingComparison struct {
	Equivalent bool
	Formula    []byte
}

func openCrossingChecker(ctx context.Context, repo *repository, request ResearchRequest) (*crossingChecker, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	adapter, adapterErr := openResearchObserver(request.ProofToolPath, request.ProofToolSHA256)
	if adapterErr != nil {
		return nil, fault.New(fault.InvalidInput, "crossing-proof-adapter-invalid", adapterErr)
	}
	return &crossingChecker{adapter: adapter, root: repo.absolute}, nil
}
func (c *crossingChecker) close() { _ = c.adapter.file.Close() }
func (c *crossingChecker) compare(ctx context.Context, left, right []byte, mode string, formula bool) (crossingComparison, error) {
	fail := func() (crossingComparison, error) {
		return crossingComparison{}, fault.New(fault.Operational, "crossing-proof-adapter-failed", nil)
	}
	if c.comparisons >= 47 || !slices.Contains([]string{crossingTextBisim, "weak-bisim", crossingTextBranchingBisim, crossingTextDpbranchingBisim}, mode) || (formula && mode != crossingTextBisim && mode != crossingTextBranchingBisim) {
		return fail()
	}
	for _, raw := range [][]byte{left, right} {
		if _, err := parseCrossingAUT(raw, false, 512, 65536); err != nil {
			return crossingComparison{}, err
		}
	}
	c.comparisons++
	stage, stageErr := os.MkdirTemp("", "crossing-compare-")
	if stageErr != nil {
		return crossingComparison{}, stageErr
	}
	defer func() { _ = os.RemoveAll(stage) }()
	paths := [2]string{filepath.Join(stage, "left.aut"), filepath.Join(stage, "right.aut")}
	for i, raw := range [][]byte{left, right} {
		if stageErr = os.WriteFile(paths[i], raw, 0600); stageErr != nil {
			return crossingComparison{}, stageErr
		}
	}
	args := []string{"--repo-root", c.root, crossingTextMcrl2, "compare", "--left", paths[0], "--right", paths[1], "--mode", mode}
	if formula {
		args = append(args, "--formula")
	}
	stdout, err := c.invoke(ctx, args)
	if err != nil {
		return crossingComparison{}, err
	}
	return decodeCrossingComparison(stdout, formula)
}

func crossingAdapterError() error {
	return fault.New(fault.Operational, "crossing-proof-adapter-failed", nil)
}

func (c *crossingChecker) invoke(ctx context.Context, args []string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	stdout := observationOutput{limit: 1 << 20, cancel: cancel}
	stderr := observationOutput{limit: 16 << 10, cancel: cancel}
	//nolint:gosec // G204: the executable is an independently pinned descriptor; flags use private validated inputs.
	cmd := exec.CommandContext(ctx, "/proc/self/fd/3", args...)
	cmd.ExtraFiles = []*os.File{c.adapter.file}
	cmd.Dir = c.adapter.dir
	cmd.Env = []string{}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		checkErr := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(checkErr, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return checkErr
	}
	if err := cmd.Run(); err != nil || ctx.Err() != nil || stdout.overflow || stderr.overflow || stderr.buffer.Len() != 0 {
		return nil, crossingAdapterError()
	}

	return stdout.buffer.Bytes(), nil
}

func decodeCrossingComparison(data []byte, formula bool) (crossingComparison, error) {
	value, decodeErr := crossingDecode(data, 1<<20)
	if decodeErr != nil || len(value) != 2 {
		return crossingComparison{}, crossingAdapterError()
	}
	equivalent, ok := value["equivalent"].(bool)
	if !ok {
		return crossingComparison{}, crossingAdapterError()
	}
	if _, exists := value["formula"]; !exists {
		return crossingComparison{}, crossingAdapterError()
	}
	var result struct {
		Equivalent *bool  `json:"equivalent"`
		Formula    []byte `json:"formula"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decodeErr = decoder.Decode(&result); decodeErr != nil || result.Equivalent == nil || len(result.Formula) > 65536 {
		return crossingComparison{}, crossingAdapterError()
	}
	if (!formula || equivalent) && result.Formula != nil {
		return crossingComparison{}, crossingAdapterError()
	}
	if formula && !equivalent && len(result.Formula) == 0 {
		return crossingComparison{}, crossingAdapterError()
	}
	return crossingComparison{Equivalent: equivalent, Formula: result.Formula}, nil
}

type crossingCalibration struct {
	id          string
	left, right []byte
	expected    [4]bool
}

func crossingCalibrations() ([]crossingCalibration, error) {
	model := func(initial, count int, edges []crossingEdge) []byte {
		raw := fmt.Sprintf("des (%d, %d, %d)\n", initial, len(edges), count)
		var edgesText strings.Builder
		for _, edge := range edges {
			_, _ = fmt.Fprintf(&edgesText, "(%d,%q,%d)\n", edge.source, edge.label, edge.target)
		}
		raw += edgesText.String()
		return []byte(raw)
	}
	a, b := crossingTextCrossingRequest, crossingTextCrossingDelivery
	choice := []crossingEdge{{0, a, 3}, {0, crossingTextInternal, 1}, {1, b, 3}, {1, crossingTextInternal, 2}, {2, a, 3}}
	rows := []crossingCalibration{
		{"finite-stutter", model(0, 2, []crossingEdge{{0, a, 1}}), model(0, 3, []crossingEdge{{0, crossingTextInternal, 1}, {1, a, 2}}), [4]bool{false, true, true, true}},
		{"weak-choice", model(0, 4, choice), model(1, 4, choice), [4]bool{false, true, false, false}},
		{"internal-divergence", model(0, 1, nil), model(0, 1, []crossingEdge{{0, crossingTextInternal, 0}}), [4]bool{false, true, true, false}},
	}
	for _, row := range rows {
		for _, raw := range [][]byte{row.left, row.right} {
			if _, err := parseCrossingAUT(raw, false, 512, 65536); err != nil {
				return nil, err
			}
		}
	}
	return rows, nil
}

func checkCrossingNative(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	label := "crossing machine check"
	var err error
	if request.Tool == crossingTextParticipantCrossingMachineCheck {
		_, err = buildCrossingMachine(ctx, repo, request)
	} else {
		label = "crossing corpus"
		err = checkCrossingCorpusNative(ctx, repo, request)
	}
	if ctx.Err() != nil {
		return Report{}, ctx.Err()
	}
	if err != nil {
		if !crossingExpectedRefusal(err) {
			return Report{}, fault.New(fault.Operational, "crossing-check-defect", err)
		}
		return Report{Text: label + ": evidence admission failed", ExitCode: 1}, nil
	}
	return Report{Text: label + ": verified"}, nil
}

func checkCrossingCorpusNative(ctx context.Context, repo *repository, request ResearchRequest) error {
	checker, err := openCrossingChecker(ctx, repo, request)
	if err != nil {
		return err
	}
	defer checker.close()
	bundle, err := buildCrossingCorpus(ctx, repo, checker)
	if err != nil {
		return err
	}
	model, err := buildCrossingModelBundle(ctx, repo, false)
	if err != nil {
		return err
	}
	return admitCrossingCorpus(repo, bundle, model, false)
}
