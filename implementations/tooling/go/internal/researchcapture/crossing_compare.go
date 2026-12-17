package researchcapture

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

func runCrossingComparisons(ctx context.Context, root, proof, inputs string) (map[string][]byte, error) {
	outputs := map[string][]byte{}
	for _, job := range crossingComparisons(false) {
		raw, err := crossingCompare(ctx, root, proof, inputs, job)
		if err != nil {
			return nil, err
		}
		outputs[crossingComparisonPrefix+job.id+".json"] = raw
	}
	equivalent, err := crossingDecision(outputs["comparison-baseline.json"])
	if err != nil {
		return nil, err
	}
	if !equivalent {
		jobs := crossingComparisons(true)
		job := jobs[len(jobs)-1]
		raw, err := crossingCompare(ctx, root, proof, inputs, job)
		if err != nil {
			return nil, err
		}
		outputs[crossingComparisonPrefix+job.id+".json"] = raw
	}
	return outputs, nil
}

func crossingCompare(ctx context.Context, root, proof, inputs string, job crossingComparison) ([]byte, error) {
	// This host adapter runs only the independently pinned prooftool command.
	// prooftool retains native admission, its fixed sandbox, and 45-second limit.
	args := []string{"--repo-root", root, "mcrl2", "compare", "--mode", job.mode, "--left", filepath.Join(inputs, job.left), "--right", filepath.Join(inputs, job.right)}
	if job.formula {
		args = append(args, "--formula")
	}
	raw, err := crossingProofCommand(ctx, proof, args)
	if err != nil {
		return nil, err
	}
	if _, decisionErr := crossingDecision(raw); decisionErr != nil {
		return nil, decisionErr
	}
	name := filepath.Join(inputs, crossingComparisonPrefix+job.id+".json")
	// #nosec G304 -- A fixed comparison name beneath the private generated stage is created exclusively.
	file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	_, err = file.Write(raw)
	closeErr := file.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return raw, nil
}

func crossingProofCommand(ctx context.Context, proof string, args []string) ([]byte, error) {
	bounded, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(bounded, proof, args...) // #nosec G204 -- Independently pinned private executable and the closed comparison inventory.
	cmd.Env = crossingSafeEnvironment()
	cmd.Stdin = nil
	stdout, stderr := limitedOutput{limit: documentLimit}, limitedOutput{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return nil, refusal("crossing model comparison could not start")
	}
	defer func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }()
	if err := cmd.Wait(); err != nil {
		return nil, refusal("crossing model comparison failed or exceeded its bound")
	}
	return stdout.data.Bytes(), nil
}
