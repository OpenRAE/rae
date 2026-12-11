package verification

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"os/exec"
	"strconv"
	"strings"
	"unicode/utf8"
)

type change struct {
	Kind      string `json:"status"`
	Path      string `json:"path"`
	OldPath   string `json:"old_path,omitempty"`
	Untracked bool   `json:"untracked,omitempty"`
}

type selection struct {
	base    string
	changes []change
}

func (r runner) resolveBase(ctx context.Context) (string, bool) {
	ref := r.base
	if ref == "" {
		ref = "@{upstream}"
	}
	if strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, "\x00\r\n") {
		return "", false
	}
	data, result := captureCommand(command(ctx, r.dir, "git", "rev-parse", "--verify", "--end-of-options", ref+"^{commit}"))
	base := strings.TrimSpace(string(data))
	return base, result.ExitCode == 0 && objectID(base)
}

func objectID(value string) bool {
	return (len(value) == 40 || len(value) == 64) && strings.Trim(value, "0123456789abcdef") == ""
}

func (r runner) changes(ctx context.Context) (selection, bool) {
	base, ok := r.resolveBase(ctx)
	if !ok {
		return selection{}, false
	}
	difference := command(ctx, r.dir, "git", "diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", "--find-renames", base, "--")
	changes, err := readGitChanges(ctx, difference, parseChanges)
	if err != nil {
		return selection{base: base}, false
	}
	untracked := command(ctx, r.dir, "git", "ls-files", "--others", "--exclude-standard", "-z", "--")
	changes, err = readGitChanges(ctx, untracked, func(reader io.Reader) ([]change, error) {
		return appendUntracked(changes, reader)
	})
	return selection{base: base, changes: changes}, err == nil
}

func readGitChanges(ctx context.Context, cmd *exec.Cmd, parse func(io.Reader) ([]change, error)) ([]change, error) {
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if startErr := cmd.Start(); startErr != nil {
		_ = stdout.Close()
		return nil, startErr
	}
	stop := context.AfterFunc(ctx, func() { _ = stdout.Close() })
	defer stop()
	changes, err := parse(stdout)
	if err != nil {
		_ = stopProcessGroup(cmd)
	}
	wait := cmd.Wait()
	if err != nil {
		return nil, err
	}
	if wait != nil {
		return nil, wait
	}
	return changes, nil
}

func gitField(reader *bufio.Reader) (string, error) {
	token, err := reader.ReadString(0)
	if errors.Is(err, io.EOF) && token == "" {
		return "", io.EOF
	}
	if err != nil || !utf8.ValidString(token) {
		return "", errors.New("invalid or incomplete Git record")
	}
	return token[:len(token)-1], nil
}

func allowedPath(name string) bool {
	if name == "." || !fs.ValidPath(name) || strings.ContainsRune(name, 0) {
		return false
	}
	for component := range strings.SplitSeq(name, "/") {
		if component == ".git" || component == ".secrets" {
			return false
		}
	}
	return true
}

func parseChanges(input io.Reader) ([]change, error) {
	reader := bufio.NewReader(input)
	changes := []change{}
	for {
		status, err := gitField(reader)
		if errors.Is(err, io.EOF) {
			return changes, nil
		}
		if err != nil {
			return nil, err
		}
		fields, err := changeFields(reader, status)
		if err != nil {
			return nil, err
		}
		entry, err := parseChange(fields)
		if err != nil {
			return nil, err
		}
		changes = append(changes, entry)
	}
}

func changeFields(reader *bufio.Reader, status string) ([]string, error) {
	width := 1
	if strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C") {
		width = 2
	}
	fields := []string{status}
	for range width {
		path, err := gitField(reader)
		if err != nil {
			return nil, errors.New("incomplete Git change record")
		}
		fields = append(fields, path)
	}
	return fields, nil
}

func parseChange(fields []string) (change, error) {
	if len(fields) < 2 || !allowedPath(fields[1]) {
		return change{}, errors.New("missing or unsafe Git change path")
	}
	status := fields[0]
	if len(status) == 1 && strings.ContainsRune("ADMT", rune(status[0])) {
		return change{Kind: status, Path: fields[1]}, nil
	}
	if len(status) > 1 && len(status) <= 4 && (status[0] == 'R' || status[0] == 'C') && len(fields) >= 3 && allowedPath(fields[2]) {
		score, err := strconv.ParseUint(status[1:], 10, 8)
		if err == nil && score <= 100 {
			return change{Kind: status[:1], OldPath: fields[1], Path: fields[2]}, nil
		}
	}
	return change{}, errors.New("invalid Git change status")
}

func appendUntracked(changes []change, input io.Reader) ([]change, error) {
	reader := bufio.NewReader(input)
	seen := map[string]bool{}
	for _, entry := range changes {
		if entry.Kind != "D" {
			seen[entry.Path] = true
		}
	}
	for {
		path, err := gitField(reader)
		if errors.Is(err, io.EOF) {
			return changes, nil
		}
		if err != nil || !allowedPath(path) {
			return nil, errors.New("unsafe untracked path")
		}
		if !seen[path] {
			changes = append(changes, change{Kind: "A", Path: path, Untracked: true})
			seen[path] = true
		}
	}
}
