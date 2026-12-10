package main

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	fontCommand   = "/usr/bin/fc-list"
	localeCommand = "/usr/bin/locale"
)

func executable(name string) bool {
	info, err := os.Stat(name)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}

func fontconfigAvailable(paths []string, listing string) bool {
	for _, directory := range paths {
		info, err := os.Stat(directory)
		if err != nil || !info.IsDir() {
			return false
		}
	}
	return executable(listing)
}

func hostProbe(ctx context.Context, path string, args ...string) []byte {
	if !executable(path) {
		return nil
	}
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, path, args...) // #nosec G204 -- Only fixed host probes and arguments call this function.
	cmd.Env = []string{"LANG=C", "LC_ALL=C", "PATH=/usr/bin:/bin"}
	stream, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return nil
	}
	output, readErr := readLimited(stream, modelLimit)
	if readErr != nil {
		_ = cmd.Process.Kill()
	}
	if err := cmd.Wait(); err != nil || readErr != nil {
		return nil
	}
	return output
}

func hasFonts(ctx context.Context, listing string) bool {
	return len(bytes.Trim(hostProbe(ctx, listing, "--format=%{file}\\n"), " \t\n\r\v\f")) > 0
}

func hasLocale(ctx context.Context, listing string) bool {
	list := string(hostProbe(ctx, listing, "-a"))
	for line := range strings.SplitSeq(list, "\n") {
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "c.utf8", "c.utf-8":
			return true
		}
	}
	return false
}

func requireHostRuntime(ctx context.Context, sandbox string) error {
	switch {
	case !executable(sandbox):
		return refusal("bubblewrap is required to enforce offline proof replay")
	case !fontconfigAvailable(fontRuntimePaths(), fontCommand) || !hasFonts(ctx, fontCommand):
		return refusal("fontconfig runtime is required for offline proof replay")
	case !hasLocale(ctx, localeCommand):
		return refusal("C.UTF-8 locale is required for offline proof replay")
	default:
		return nil
	}
}

func fontRuntimePaths() []string { return []string{"/etc/fonts", "/usr/share/fonts"} }

func proofHostPreflight(ctx context.Context, root string, stdout io.Writer) (int, error) {
	status, report := classifyHost(ctx, root)
	return status, writeJSON(stdout, report)
}

func classifyHost(ctx context.Context, root string) (int, map[string]any) {
	fontconfig := fontconfigAvailable(fontRuntimePaths(), fontCommand)
	_, installed := requireInstallation(ctx, root, isabelleSelection())
	checks := []struct {
		name string
		pass bool
	}{
		{"bubblewrap", executable(bubblewrap)}, {"fontconfig", fontconfig},
		{"fonts", fontconfig && hasFonts(ctx, fontCommand)}, {"locale-c-utf-8", hasLocale(ctx, localeCommand)},
		{"isabelle-installation", installed == nil},
	}
	missing := make([]string, 0, len(checks))
	for _, check := range checks {
		if !check.pass {
			missing = append(missing, check.name)
		}
	}
	status, outcome := 0, "passed"
	if len(missing) > 0 {
		status, outcome = 1, "failed"
	}
	return status, map[string]any{"outcome": outcome, "missing": missing, platformBoundary: platform}
}

func qualifyIsabelleClosure(ctx context.Context, root string, out io.Writer) error {
	selected, err := bindTool(root, isabelleSelection(), true)
	if err != nil {
		return err
	}
	start := time.Now() //nolint:forbidigo // Measure the host operation with monotonic time only.
	if _, requireErr := requireInstallation(ctx, root, isabelleSelection()); requireErr != nil {
		return requireErr
	}
	seconds := time.Since(start).Seconds()
	status, preflight := classifyHost(ctx, root)
	if status != 0 {
		return refusal("real proof closure preflight failed")
	}
	policy, err := governance.ToolingPolicyDigest(root)
	if err != nil {
		return err
	}
	raw := selected.Raw()[0]
	installed, _ := selected.Tree()
	return writeJSON(out, map[string]any{"raw_sha256": raw.SHA256, "raw_size": raw.Size,
		"installed_tree": map[string]any{"format": installed.Format, "manifest_sha256": installed.ManifestSHA256,
			"file_count": installed.FileCount, "directory_count": installed.DirectoryCount, "symlink_count": installed.SymlinkCount,
			"expanded_bytes": installed.ExpandedBytes},
		"tooling_policy_sha256": policy, "full_tree_verification_seconds": seconds, "preflight": preflight})
}
