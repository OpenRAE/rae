package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/OpenRAE/rae/implementations/tooling/go/devtool"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	hygieneFileLimit  = outputLimit
	hygieneTotalLimit = 512 * 1024 * 1024
	hygienePathLimit  = 100000
)

type hygieneRun struct {
	runner

	options  options
	tree     string
	paths    []string
	added    map[string]bool
	scan     string
	ready    bool
	maxBytes int
	hook     bool
}

var ensureDevelopmentTool = devtool.Ensure //nolint:gochecknoglobals // Test seam for the verified installer; production retains the admitted implementation.

func runHygiene(ctx context.Context, lane string, opts options) report {
	if gitScopeOverride() || slices.Contains(strings.Split(filepath.ToSlash(opts.root), "/"), ".secrets") {
		return initializationFailure(lane, "repository overrides or secret paths are not supported")
	}
	dir, err := filepath.Abs(opts.root)
	if err != nil {
		return initializationFailure(lane, "repository path is invalid")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return initializationFailure(lane, "repository root could not be opened")
	}
	defer func() { _ = root.Close() }()
	private, err := os.MkdirTemp("", "goverify-hygiene-")
	if err != nil {
		return initializationFailure(lane, "private hygiene directory could not be created")
	}
	defer func() { _ = os.RemoveAll(private) }()
	baseRunner := runner{root: root, dir: dir, base: opts.base}
	state := &hygieneRun{runner: baseRunner, options: opts, scan: filepath.Join(private, "scan"), hook: lane == laneCommitHook}
	return collect(ctx, lane, []step{
		{"hygiene-selection", func(ctx context.Context) stageResult { return state.selectPaths(ctx, lane) }},
		{laneHygiene, state.inspect},
		{"gitleaks", state.secrets},
	})
}

func (h *hygieneRun) selectPaths(ctx context.Context, lane string) stageResult {
	if selectionModes(h.options) > 1 {
		return refusal(statusError, "select exactly one hygiene input mode", 1)
	}
	if lane == laneCommitHook || h.options.staged || h.options.indexTree != "" {
		if result := h.selectIndex(ctx); result.ExitCode != 0 {
			return result
		}
	} else if result := h.selectWorktree(ctx); result.ExitCode != 0 {
		return result
	}
	if len(h.paths) > hygienePathLimit {
		return refusal(statusError, "hygiene file count exceeds the limit", 1)
	}
	for _, name := range h.paths {
		if !allowedPath(name) || !utf8.ValidString(name) {
			return refusal(statusError, "hygiene selection contains an unsafe path", 1)
		}
	}
	h.paths = slices.DeleteFunc(h.paths, func(name string) bool { return strings.HasPrefix(name, "research/") })
	slices.Sort(h.paths)
	h.paths = slices.Compact(h.paths)
	if h.tree == "" {
		if result := h.selectAdded(ctx, "--cached"); result.ExitCode != 0 {
			return result
		}
	}
	h.ready = true
	return pass()
}

func selectionModes(opts options) int {
	count := 0
	for _, selected := range []bool{opts.staged, opts.all, opts.indexTree != "", opts.base != "", len(opts.paths) > 0} {
		if selected {
			count++
		}
	}
	return count
}

func (h *hygieneRun) selectIndex(ctx context.Context) stageResult {
	tree := h.options.indexTree
	if tree == "" {
		data, result := captureCommand(command(ctx, h.dir, "git", "write-tree"))
		if result.ExitCode != 0 {
			return refusal(statusError, "commit index could not be snapshotted", 1)
		}
		tree = strings.TrimSpace(string(data))
	}
	if !objectID(tree) {
		return refusal(statusError, "invalid index tree identity", 1)
	}
	data, result := captureCommand(command(ctx, h.dir, "git", "cat-file", "-t", tree))
	if result.ExitCode != 0 || string(data) != "tree\n" {
		return refusal(statusError, "index snapshot is not a Git tree", 1)
	}
	h.tree = tree
	base, ok := (runner{dir: h.dir, base: gitHead}).resolveBase(ctx)
	if !ok {
		data, result = captureCommand(command(ctx, h.dir, "git", "hash-object", "-t", "tree", "--stdin"))
		base = strings.TrimSpace(string(data))
		if result.ExitCode != 0 || !objectID(base) {
			return refusal(statusError, "empty comparison tree is unavailable", 1)
		}
	}
	h.paths, result = h.gitPaths(ctx, "diff", "--name-only", "--no-renames", "--no-ext-diff", "--no-textconv", "--diff-filter=d", "-z", base, tree, "--")
	if result.ExitCode != 0 {
		return result
	}
	return h.selectAdded(ctx, base, tree)
}

func (h *hygieneRun) selectAdded(ctx context.Context, revisions ...string) stageResult {
	args := append([]string{"diff", "--name-only", "--no-renames", "--diff-filter=A", "-z"}, revisions...)
	added, result := h.gitPaths(ctx, append(args, "--")...)
	if result.ExitCode != 0 {
		return result
	}
	h.added = map[string]bool{}
	for _, name := range added {
		h.added[name] = true
	}
	return pass()
}

func (h *hygieneRun) selectWorktree(ctx context.Context) stageResult {
	if len(h.options.paths) > 0 {
		h.paths = h.options.paths
		return pass()
	}
	if h.options.all {
		paths, result := h.gitPaths(ctx, "ls-files", "--cached", "--others", "--exclude-standard", "-z", "--")
		h.paths = paths
		return result
	}
	if h.base == "" {
		h.base = gitHead
	}
	selected, ok := h.changes(ctx)
	if !ok {
		return refusal(statusError, "hygiene change selection is unavailable", 1)
	}
	for _, entry := range selected.changes {
		if entry.Kind != "D" {
			h.paths = append(h.paths, entry.Path)
		}
	}
	return pass()
}

func (h *hygieneRun) gitPaths(ctx context.Context, args ...string) ([]string, stageResult) {
	data, result := captureCommand(command(ctx, h.dir, "git", args...))
	if result.ExitCode != 0 {
		return nil, result
	}
	if len(data) == 0 {
		return nil, pass()
	}
	if data[len(data)-1] != 0 || !utf8.Valid(data) {
		return nil, refusal(statusError, "malformed hygiene path listing", 1)
	}
	paths := strings.Split(string(data[:len(data)-1]), "\x00")
	if len(paths) > hygienePathLimit {
		return nil, refusal(statusError, "hygiene file count exceeds the limit", 1)
	}
	return paths, pass()
}

func (h *hygieneRun) read(ctx context.Context, name string) ([]byte, error) {
	if !allowedPath(name) {
		return nil, errors.New("unsafe hygiene path")
	}
	if h.tree != "" {
		return h.readBlob(ctx, name)
	}
	if !regularPath(h.root, name) {
		return nil, errors.New("hygiene input is not a regular file")
	}
	file, err := h.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > hygieneFileLimit {
		return nil, errors.New("hygiene input is not a bounded regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, hygieneFileLimit+1))
	if err != nil || len(data) > hygieneFileLimit {
		return nil, errors.New("hygiene input exceeds the limit")
	}
	return data, nil
}

func regularPath(root *os.Root, name string) bool {
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := root.Lstat(strings.Join(parts[:i+1], "/"))
		if err != nil || info.Mode()&os.ModeSymlink != 0 || i < len(parts)-1 && !info.IsDir() {
			return false
		}
		if i == len(parts)-1 && !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func (h *hygieneRun) readBlob(ctx context.Context, name string) ([]byte, error) {
	data, result := captureCommand(command(ctx, h.dir, "git", "ls-tree", "-z", h.tree, "--", ":(literal)"+name))
	header, listed, ok := bytes.Cut(data, []byte{'\t'})
	fields := strings.Fields(string(header))
	if result.ExitCode != 0 || !ok || string(listed) != name+"\x00" || len(fields) != 3 ||
		(fields[0] != "100644" && fields[0] != "100755") || fields[1] != "blob" || !objectID(fields[2]) {
		return nil, errors.New("index input is not a regular blob")
	}
	data, result = captureCommand(command(ctx, h.dir, "git", "cat-file", "blob", fields[2]))
	if result.ExitCode != 0 {
		return nil, errors.New("index blob is unavailable or exceeds the limit")
	}
	return data, nil
}

func (h *hygieneRun) inspect(ctx context.Context) stageResult {
	if !h.ready {
		return skip("hygiene selection failed")
	}
	if len(h.paths) == 0 {
		return skip("no files selected")
	}

	if err := os.Mkdir(h.scan, 0o700); err != nil {
		return refusal(statusError, "private scan directory could not be created", 1)
	}
	result := pass()
	total := 0
	limit := h.maxBytes
	if limit == 0 {
		limit = hygieneTotalLimit
	}
	for _, name := range h.paths {
		data, err := h.read(ctx, name)
		total += len(data)
		if err != nil || total > limit || ctx.Err() != nil {
			h.ready = false
			return refusal(statusError, "selected hygiene input is unsafe, unreadable, or exceeds its limit", 1)
		}
		result.Findings = append(result.Findings, hygieneFindings(name, data, h.added[name])...)
		if err := privateCopy(h.scan, name, data); err != nil {
			h.ready = false
			return refusal(statusError, "private scan input could not be written", 1)
		}
	}
	if len(result.Findings) > 0 {
		result.Status, result.ExitCode = statusFailed, 1
	}
	return result
}

func privateCopy(dir, name string, data []byte) error {
	target := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o600) // #nosec G703 -- Validated relative paths are copied into a new private directory with no external writers or links.
}

func (h *hygieneRun) secrets(ctx context.Context) stageResult {
	if !h.ready {
		return skip("hygiene selection or snapshot failed")
	}
	if len(h.paths) == 0 {
		return skip("no files selected")
	}
	if h.hook {
		binary, configPath, err := reviewedHookScanner(ctx, h.dir)
		if err != nil {
			return refusal(statusError, "commit hook requires reviewed scanner and configuration outside the candidate checkout", 1)
		}
		return runCommand(command(ctx, h.dir, binary, "dir", "--config", configPath, "--no-banner", "--redact", "--log-level", "warn", h.scan))
	}
	config, err := h.read(ctx, ".gitleaks.toml")
	if err != nil {
		return refusal(statusError, "Gitleaks configuration is unavailable", 1)
	}
	configPath := filepath.Join(filepath.Dir(h.scan), "gitleaks.toml")
	if writeErr := os.WriteFile(configPath, config, 0o600); writeErr != nil {
		return refusal(statusError, "private Gitleaks configuration could not be written", 1)
	}
	binary, err := ensureDevelopmentTool(ctx, h.dir, "gitleaks", "")
	if err != nil {
		return refusal(statusError, "locked Gitleaks is unavailable", 1)
	}
	return runCommand(command(ctx, h.dir, binary, "dir", "--config", configPath, "--no-banner", "--redact", "--log-level", "warn", h.scan))
}

const (
	supplierNoticeRoot = "implementations/tooling/licenses/notices/"
	conflictRule       = "merge-conflict"
	conflictMessage    = "selected file contains a merge conflict marker"
)

func hygieneFindings(name string, data []byte, added bool) []governance.Finding {
	var findings []governance.Finding
	add := func(rule, message string) {
		findings = append(findings, governance.Finding{RuleID: rule, Message: message, Path: &name})
	}
	findings = append(findings, hygieneTextFindings(name, data)...)
	switch strings.ToLower(path.Ext(name)) {
	case ".json":
		if !jsonSyntax(data) {
			add("json-syntax", "selected file has invalid JSON syntax")
		}
	case ".yaml", ".yml":
		if !yamlSyntax(data) {
			add("yaml-syntax", "selected file has invalid YAML syntax")
		}
	}
	if added && !metadataSizeExempt(name) && len(data) > addedSizeLimit(name) {
		add("added-large-file", "added file exceeds its exact size limit")
	}
	if !strings.HasPrefix(name, "implementations/python/tests/") && privateKeyMarker(data) {
		add("private-key", "selected file contains a private key marker")
	}
	return findings
}

func addedSizeLimit(name string) int {
	const kibibyte = 1024
	switch {
	case name == "contracts/schemas/satisfiability/scenario-satisfiability-evidence-v2.json",
		name == "contracts/schemas/sdl/instantiated-scenario-snapshot-v2.json":
		return 750 * kibibyte
	case name == "implementations/tooling/license-inventory.json",
		strings.HasPrefix(name, "implementations/tooling/licenses/") && path.Ext(name) == ".json":
		return 2048 * kibibyte
	default:
		return 500 * kibibyte
	}
}

func metadataSizeExempt(name string) bool {
	return strings.HasPrefix(name, "implementations/architecture-api/") || name == modelPath ||
		name == "implementations/go/runtime/httpapi/openapi.json"
}

// supplierNotice reports a license text that must keep the exact bytes of its
// supplier, because the license inventory binds the digest. The two listed
// notices are authored in this repository.
func supplierNotice(name string) bool {
	return strings.HasPrefix(name, supplierNoticeRoot) &&
		name != supplierNoticeRoot+"option-ext/NOTICE" && name != supplierNoticeRoot+"webpki-root-certs/NOTICE"
}

func hygieneTextFindings(name string, data []byte) []governance.Finding {
	sample := data[:min(8192, len(data))]
	if bytes.ContainsRune(sample, 0) || !utf8.Valid(sample) {
		return nil
	}
	type textCheck struct {
		rule, message string
		invalid       func([]byte) bool
	}
	checks := []textCheck{
		{"trailing-whitespace", "selected file has trailing whitespace", trailingSpace},
		{"end-of-file", "selected file needs one final newline", badFinalNewline},
		{conflictRule, conflictMessage, conflictMarker},
	}
	if supplierNotice(name) {
		checks = []textCheck{{conflictRule, conflictMessage, conflictBoundary}}
	}
	var findings []governance.Finding
	for _, check := range checks {
		if check.invalid(data) {
			findings = append(findings, governance.Finding{RuleID: check.rule, Message: check.message, Path: &name})
		}
	}
	return findings
}

func trailingSpace(data []byte) bool {
	for line := range bytes.Lines(data) {
		if withoutLF, found := bytes.CutSuffix(line, []byte{'\n'}); found {
			line = bytes.TrimSuffix(withoutLF, []byte{'\r'})
		}
		if len(bytes.TrimRight(line, " \t\r\v\f")) != len(line) {
			return true
		}
	}
	return false
}

func jsonSyntax(data []byte) bool {
	if !utf8.Valid(data) || !json.Valid(data) {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	depth := 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return true
		}
		if err != nil {
			return false
		}
		var valid bool
		depth, valid = jsonTokenDepth(token, depth)
		if !valid {
			return false
		}
	}
}

func jsonTokenDepth(token any, depth int) (int, bool) {
	switch value := token.(type) {
	case json.Number:
		literal := strings.TrimPrefix(string(value), "-")
		return depth, strings.ContainsAny(literal, ".eE") || len(literal) <= 4300
	case json.Delim:
		if value == '[' || value == '{' {
			return depth + 1, depth < 512
		}
		return depth - 1, true
	default:
		return depth, true
	}
}

func badFinalNewline(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	trimmed := bytes.TrimRight(data, "\r\n")
	if len(trimmed) == 0 {
		return true
	}
	ending := data[len(trimmed):]
	return !bytes.Equal(ending, []byte{'\n'}) && !bytes.Equal(ending, []byte{'\r'}) && !bytes.Equal(ending, []byte{'\r', '\n'})
}

func conflictMarker(data []byte) bool {
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if bytes.HasPrefix(line, []byte("======= ")) || bytes.Equal(bytes.TrimSuffix(line, []byte{'\r'}), []byte("=======")) {
			return true
		}
	}
	return conflictBoundary(data)
}

// conflictBoundary finds the two markers that enclose each conflict. A line of
// seven equal signs alone also underlines a heading in supplier metadata.
func conflictBoundary(data []byte) bool {
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if bytes.HasPrefix(line, []byte("<<<<<<< ")) || bytes.HasPrefix(line, []byte(">>>>>>> ")) {
			return true
		}
	}
	return false
}

func yamlSyntax(data []byte) bool {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	for {
		var node yaml.Node
		err := decoder.Decode(&node)
		if errors.Is(err, io.EOF) {
			return true
		}
		if err != nil {
			return false
		}
	}
}

func privateKeyMarker(data []byte) bool {
	// Split syntax markers so this source does not itself contain a key marker.
	for _, suffix := range []string{
		"RSA PRIVATE KEY", "DSA PRIVATE KEY", "EC PRIVATE KEY", "OPENSSH PRIVATE KEY",
		"PRIVATE KEY", "SSH2 ENCRYPTED PRIVATE KEY", "PGP PRIVATE KEY BLOCK",
		"ENCRYPTED PRIVATE KEY", "OpenVPN Static key V1",
	} {
		if bytes.Contains(data, []byte("BEGIN "+suffix)) {
			return true
		}
	}
	return bytes.Contains(data, []byte("PuTTY-User-"+"Key-File-2"))
}
