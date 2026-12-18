package verification

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// newEvidenceFile reserves a new private report directory. A successful tool
// cannot reuse a stale report from a previous invocation.
func newEvidenceFile(parent, kind string) (string, error) {
	if parent == "" || slices.Contains(strings.Split(filepath.ToSlash(parent), "/"), ".secrets") {
		return "", errors.New("unsafe evidence directory")
	}
	dir, err := filepath.Abs(parent)
	if err != nil {
		return "", err
	}
	current := string(filepath.Separator)
	for component := range strings.SplitSeq(strings.TrimPrefix(dir, current), string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, statErr := os.Lstat(current)
		if errors.Is(statErr, os.ErrNotExist) {
			if createErr := os.Mkdir(current, 0o700); createErr != nil {
				return "", createErr
			}
			continue
		}
		if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("evidence parent is not a regular directory")
		}
	}
	private, err := os.MkdirTemp(dir, kind+"-")
	if err != nil {
		return "", err
	}
	return filepath.Join(private, "report.json"), nil
}

func validEvidenceJSON(ctx context.Context, name string) bool {
	_, ok := readEvidenceJSON(ctx, name)
	return ok
}

func readEvidenceJSON(ctx context.Context, name string) ([]byte, bool) {
	root, err := os.OpenRoot(filepath.Dir(name))
	if err != nil {
		return nil, false
	}
	defer func() { _ = root.Close() }()
	baseRunner := runner{root: root}
	reader := hygieneRun{runner: baseRunner}
	data, err := reader.read(ctx, filepath.Base(name))
	return data, err == nil && json.Valid(data)
}

func completeProofQualification(ctx context.Context, name string) bool {
	data, ok := readEvidenceJSON(ctx, name)
	if !ok {
		return false
	}
	var report map[string]any
	if json.Unmarshal(data, &report) != nil {
		return false
	}
	notRun, ok := report["not_run_cases"].(map[string]any)
	if !ok || len(notRun) != 0 {
		return false
	}
	closure, _ := report["real_proof_closure"].(map[string]any)
	preflight, _ := closure["preflight"].(map[string]any)
	if preflight["outcome"] != statusPassed {
		return false
	}
	passed, ok := report["passed_cases"].([]any)
	return ok && slices.ContainsFunc(passed, func(item any) bool { return item == "T11-egress-denied-admission" })
}
