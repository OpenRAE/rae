package verification

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Activation provisions these two files from the same reviewed revision as
// goverify. Candidate authorities are scan inputs, never executable policy.
func reviewedHookScanner(ctx context.Context, candidate string) (string, string, error) {
	binary := os.Getenv("RAES_HOOK_GITLEAKS_BINARY")
	config := os.Getenv("RAES_HOOK_GITLEAKS_CONFIG")
	if binary == "" {
		binary = hookSetting(ctx, candidate, "raes.hookGitleaksBinary")
	}
	if config == "" {
		config = hookSetting(ctx, candidate, "raes.hookGitleaksConfig")
	}
	for _, name := range []string{binary, config} {
		if !reviewedExternalFile(candidate, name) {
			return "", "", errors.New("unsafe reviewed scanner input")
		}
	}
	return binary, config, nil
}

func hookSetting(ctx context.Context, candidate, key string) string {
	data, result := captureCommand(command(ctx, candidate, "git", "config", "--local", "--no-includes", "--get", key))
	if result.ExitCode != 0 {
		return ""
	}
	return strings.TrimSuffix(string(data), "\n")
}

func reviewedExternalFile(candidate, name string) bool {
	if !filepath.IsAbs(name) || slices.Contains(strings.Split(filepath.ToSlash(name), "/"), ".secrets") {
		return false
	}
	relative, err := filepath.Rel(candidate, name)
	if err != nil || filepath.IsLocal(relative) {
		return false
	}
	current := string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(filepath.Clean(name), current), string(filepath.Separator))
	for i, part := range parts {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current) // #nosec G703 -- Walk the absolute external input one component at a time, refusing links before further access.
		if err != nil || info.Mode()&os.ModeSymlink != 0 || i < len(parts)-1 && !info.IsDir() || i == len(parts)-1 && !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}
