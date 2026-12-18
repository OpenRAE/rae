package verification

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const valeConfigPath = ".vale.ini"

type proseRun struct {
	runner

	paths                    []string
	vale, ste, config, style string
	ready                    bool
}

func (r runner) proseSteps() []step {
	p := &proseRun{runner: r}
	return []step{
		{"prose-selection", p.selectPaths},
		{"prose-tools", p.prepare},
		{"vale", p.lintVale},
		{"ste", p.lintSTE},
	}
}

func (p *proseRun) selectPaths(ctx context.Context) stageResult {
	paths, ok := p.changedPaths(ctx)
	if !ok {
		return refusal(statusError, "changed prose selection is unavailable", 1)
	}
	for _, name := range paths {
		if !allowedPath(name) || !regularPath(p.root, name) {
			return refusal(statusError, "selected prose path is unsafe or unreadable", 1)
		}
	}
	report, err := governance.Check(ctx, governance.Request{Tool: "prose-selection", Root: p.dir, Paths: paths})
	if err != nil || report.ExitCode != 0 {
		return nativeResult(report, err)
	}
	var selected struct {
		Maintained []string `json:"maintained"`
		Protected  []string `json:"protected"`
	}
	if err := json.Unmarshal([]byte(report.Text), &selected); err != nil {
		return refusal(statusError, "protected prose selection is unavailable", 1)
	}
	p.paths, p.ready = selected.Maintained, true
	result := pass()
	if len(selected.Protected) > 0 {
		// Protected paths remain visible for the required manual review.
		result.Reason = "protected prose requires source review: " + strings.Join(selected.Protected, ", ")
	}
	return result
}

func (p *proseRun) changedPaths(ctx context.Context) ([]string, bool) {
	if selectionModes(options{staged: p.staged, all: p.all, base: p.base, paths: p.forward}) > 1 {
		return nil, false
	}
	if p.staged || p.all {
		state := hygieneRun{runner: p.runner}
		args := []string{"diff", "--cached", "--name-only", "--diff-filter=d", "-z", "--"}
		if p.all {
			args = []string{"ls-files", "--cached", "--others", "--exclude-standard", "-z", "--"}
		}
		paths, result := state.gitPaths(ctx, args...)
		return paths, result.ExitCode == 0
	}
	if len(p.forward) > 0 {
		return p.forward, true
	}
	r := p.runner
	if r.base == "" {
		r.base = gitHead
	}
	selection, ok := r.changes(ctx)
	if !ok {
		return nil, false
	}
	paths := []string{}
	for _, entry := range selection.changes {
		if entry.Kind != "D" {
			paths = append(paths, entry.Path)
		}
	}
	return paths, true
}

func (p *proseRun) prepare(ctx context.Context) stageResult {
	if !p.ready || len(p.paths) == 0 {
		return skip("no maintained prose selected")
	}
	p.ready = false
	tools := make([]string, 0, 3)
	for _, name := range []string{"vale", "ste-cli", "doc-tools"} {
		binary, err := ensureDevelopmentTool(ctx, p.dir, name, "")
		if err != nil {
			return refusal(statusError, "locked documentation tools are unavailable", 1)
		}
		tools = append(tools, binary)
	}
	p.vale, p.ste = tools[0], tools[1]
	packageRoot := filepath.Dir(filepath.Dir(tools[2]))
	p.style = filepath.Join(packageRoot, ".ste.yml")
	if !regularPath(p.root, valeConfigPath) {
		return refusal(statusError, "Vale configuration is unavailable", 1)
	}
	config, err := p.root.ReadFile(valeConfigPath)
	if err != nil || p.copyStyles(packageRoot) != nil {
		return refusal(statusError, "documentation styles could not be staged", 1)
	}
	p.config = filepath.Join(p.scratch, valeConfigPath)
	if err := os.WriteFile(p.config, config, 0o600); err != nil { // #nosec G703 -- The graph created this private scratch directory; the filename is fixed.
		return refusal(statusError, "private Vale configuration could not be written", 1)
	}
	p.ready = true
	return pass()
}

func (p *proseRun) copyStyles(packageRoot string) error {
	for _, dir := range []string{"styles/RAES", "styles/config"} {
		if err := fs.WalkDir(p.root.FS(), dir, p.copyStyle); err != nil {
			return err
		}
	}
	// The admitted installer has already verified the complete shared package.
	entries, err := filepath.Glob(filepath.Join(packageRoot, "vale/DocTools/*.yml"))
	if err != nil || len(entries) == 0 {
		return fs.ErrInvalid
	}
	for _, name := range entries {
		data, err := os.ReadFile(name) // #nosec G304 G703 -- Files in the complete, verified DocTools installation.
		if err != nil {
			return err
		}
		if err := privateCopy(p.scratch, "styles/DocTools/"+filepath.Base(name), data); err != nil {
			return err
		}
	}
	return nil
}

func (p *proseRun) copyStyle(name string, entry fs.DirEntry, walkErr error) error {
	if walkErr != nil {
		return walkErr
	}
	if entry.IsDir() {
		return nil
	}
	if !regularPath(p.root, name) {
		return fs.ErrInvalid
	}
	data, err := p.root.ReadFile(name)
	if err != nil {
		return err
	}
	return privateCopy(p.scratch, name, data)
}

func (p *proseRun) lintVale(ctx context.Context) stageResult {
	if !p.ready || len(p.paths) == 0 {
		return skip("maintained prose or verified tools are unavailable")
	}
	for _, name := range p.paths {
		if strings.HasSuffix(name, ".rst") {
			return refusal(statusError, "reStructuredText requires the retained Docutils lane until its native format adapter is available", 1)
		}
	}
	return p.batchedTool(ctx, p.vale, []string{"--no-global", "--config=" + p.config, "--glob=*.{md,rst}", "--"}, p.paths)
}

func (p *proseRun) lintSTE(ctx context.Context) stageResult {
	if !p.ready || len(p.paths) == 0 {
		return skip("maintained prose or verified tools are unavailable")
	}
	markdown := []string{}
	for _, name := range p.paths {
		if strings.HasSuffix(name, ".md") {
			markdown = append(markdown, name)
		}
	}
	if len(markdown) == 0 {
		return skip("no maintained Markdown selected")
	}
	return p.batchedTool(ctx, p.ste, []string{laneLint, "--config", p.style, "--no-baseline", "--fail-over", "0", "--"}, markdown)
}

func (p *proseRun) batchedTool(ctx context.Context, binary string, prefix, names []string) stageResult {
	for start := 0; start < len(names); start += 200 {
		args := append([]string{}, prefix...)
		for _, name := range names[start:min(start+200, len(names))] {
			args = append(args, filepath.Join(p.dir, filepath.FromSlash(name)))
		}
		if result := runCommand(command(ctx, p.dir, binary, args...)); result.ExitCode != 0 {
			return result
		}
	}
	return pass()
}
