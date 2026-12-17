package researchcapture

import (
	"context"
	"io/fs"
	"path"
	"strings"
)

func (s evidenceStore) prepareReplayInputs(ctx context.Context, opts captureOptions) (string, error) {
	if opts.inputOutput == "" || !safePath(opts.inputOutput) || path.Clean(opts.inputOutput) != opts.inputOutput {
		return "", usageError("inputs requires a new repository-relative output file")
	}
	roots := opts.inputRoots
	if len(roots) == 0 {
		roots = []string{s.family.folder(), "contracts", "examples", "specs", "docs/explain", "docs/decisions", "docs/research/primary", "docs/research/inject-readback-first-sync-evidence", "implementations/python/tests", "implementations/python/packages"}
	}
	collector := replayInputCollector{store: s, pins: map[string]string{}}
	for _, root := range roots {
		if err := collector.walk(ctx, root); err != nil {
			return "", err
		}
	}
	pins := collector.pins
	rows := make([]any, 0, len(pins))
	for _, name := range sortedPaths(pins) {
		rows = append(rows, document{pathField: name, sha256Field: pins[name]})
	}
	raw, err := canonical(document{versionField: 1, filesField: rows}, true)
	if err != nil || len(raw) > documentLimit {
		return "", refusal("replay data inventory exceeds its document limit")
	}
	if err = s.ensureDir(path.Dir(opts.inputOutput)); err != nil {
		return "", err
	}
	if err = s.createSized(opts.inputOutput, raw); err != nil {
		return "", err
	}
	result, err := canonical(document{pathField: opts.inputOutput, sha256Field: digest(raw)}, false)
	return string(result), err
}

type replayInputCollector struct {
	store evidenceStore
	pins  map[string]string
	total int
}

func (c *replayInputCollector) walk(ctx context.Context, root string) error {
	if !safePath(root) || path.Clean(root) != root || !approvedReplayInput(path.Join(root, "input")) {
		return refusal("replay input root is outside the data allowlist")
	}
	if err := c.store.requireUnlinkedInput(root); err != nil {
		return err
	}
	return fs.WalkDir(c.store.repo.FS(), root, func(name string, entry fs.DirEntry, walkErr error) error { return c.visit(ctx, name, entry, walkErr) })
}
func (c *replayInputCollector) visit(ctx context.Context, name string, entry fs.DirEntry, walkErr error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if walkErr != nil {
		return walkErr
	}
	if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "__pycache__" {
		if entry.IsDir() {
			return fs.SkipDir
		}
		return nil
	}
	checkName := name
	if entry.IsDir() {
		checkName = path.Join(name, "input")
	}
	if !approvedReplayInput(checkName) {
		return refusal("unsafe replay input path")
	}
	if entry.Type()&fs.ModeSymlink != 0 {
		return refusal("replay data tree contains a symbolic link")
	}
	if entry.IsDir() || strings.HasSuffix(name, ".pyc") || c.pins[name] != "" {
		return nil
	}
	return c.pin(name)
}
func (c *replayInputCollector) pin(name string) error {
	raw, err := c.store.file(name, documentLimit, true)
	if err != nil {
		return err
	}
	c.total += len(raw)
	if c.total > sourceLimit || len(c.pins) >= sourceCount {
		return refusal("replay data inventory exceeds its budget")
	}
	c.pins[name] = digest(raw)
	return nil
}
