package command

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/command/authoring"
)

func shellCompletion(ctx context.Context, install bool, streams authoring.Streams) int {
	shell := strings.ToLower(strings.TrimSuffix(filepath.Base(os.Getenv("SHELL")), ".exe"))
	if shell == "." && os.Getenv("PSModulePath") != "" {
		shell = pwshShell
	}
	script := completionScript(shell)
	if script == "" {
		if _, err := fmt.Fprintf(streams.Err, "Shell %s is not supported.\n", shell); err != nil {
			return outputFailure()
		}
		return 1
	}
	if !install {
		if _, err := fmt.Fprintln(streams.Out, script); err != nil {
			return outputFailure()
		}
		return 0
	}
	path, err := installCompletion(ctx, shell, script)
	if err != nil {
		if _, writeErr := fmt.Fprintln(streams.Err, "Could not install shell completion."); writeErr != nil {
			return outputFailure()
		}
		return 1
	}
	if _, err = fmt.Fprintf(streams.Out, "%s completion installed in %s\nCompletion will take effect once you restart the terminal\n", shell, path); err != nil {
		return outputFailure()
	}
	return 0
}

func completionScript(shell string) string {
	switch shell {
	case "bash":
		return `_raes_completion() {
    local candidate
    COMPREPLY=()
    while IFS= read -r candidate; do COMPREPLY+=("$candidate"); done < <(
        env _RAES_COMPLETE=complete_bash raes "${COMP_WORDS[@]:1:COMP_CWORD}"
    )
}
complete -o default -F _raes_completion raes`
	case "zsh":
		return `#compdef raes
_raes_completion() {
    local -a candidates
    candidates=("${(@f)$(env _RAES_COMPLETE=complete_zsh raes "${words[2,CURRENT]}")}")
    if (( ${#candidates} )); then compadd -- "${candidates[@]}"; else _files; fi
}
compdef _raes_completion raes`
	case "fish":
		return `complete --command raes --arguments '(env _RAES_COMPLETE=complete_fish raes (commandline -opc)[2..-1] (commandline -ct))'`
	case powershellShell, pwshShell:
		return `Register-ArgumentCompleter -Native -CommandName raes -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)
    $words = @($commandAst.CommandElements | Select-Object -Skip 1 | ForEach-Object { $_.Value })
    if (-not $wordToComplete) { $words += '' }
    $previous = $env:_RAES_COMPLETE
    try {
        $env:_RAES_COMPLETE = 'complete_powershell'
        & raes @words | ForEach-Object {
            [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
        }
    } finally { $env:_RAES_COMPLETE = $previous }
}`
	default:
		return ""
	}
}

func installCompletion(ctx context.Context, shell, script string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	var path, rc, line string
	switch shell {
	case "bash":
		path = filepath.Join(home, ".bash_completions", "raes.sh")
		rc = filepath.Join(home, ".bashrc")
		line = "source '" + strings.ReplaceAll(path, "'", "'\\''") + "'"
	case "zsh":
		path = filepath.Join(home, ".zfunc", "_raes")
		rc = filepath.Join(home, ".zshrc")
		line = "fpath+=~/.zfunc; autoload -Uz compinit; compinit"
	case "fish":
		path = filepath.Join(home, ".config", "fish", "completions", "raes.fish")
	case powershellShell, pwshShell:
		// Query the shell's own profile path. No execution-policy change is
		// needed to write a completion registration to the user's profile.
		raw, queryErr := powershellProfile(ctx, shell)
		if queryErr != nil {
			return "", queryErr
		}
		path = strings.TrimSpace(string(raw))
		if !filepath.IsAbs(path) {
			return "", errors.New("invalid shell profile path")
		}
		return path, appendConfiguration(path, script)
	default:
		return "", errors.New("unsupported shell")
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // Normal shell configuration directories are user-readable.
		return "", err
	}
	if err = os.WriteFile(path, []byte(script+"\n"), 0o644); err != nil { //nolint:gosec // This completion script contains no secrets and uses normal shell-file permissions.
		return "", err
	}
	if rc != "" {
		err = appendConfiguration(rc, line)
	}
	return path, err
}

func appendConfiguration(path, line string) error {
	raw, err := os.ReadFile(path) //nolint:gosec // Explicit installation reads the operator's selected shell configuration.
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if strings.Contains(string(raw), line) {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644) //nolint:gosec // Explicit installation appends to this user-owned shell configuration; it contains no secrets.
	if err != nil {
		return err
	}
	_, writeErr := fmt.Fprintf(f, "\n%s\n", line)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func powershellProfile(ctx context.Context, shell string) ([]byte, error) {
	args := []string{"-NoProfile", "-NonInteractive", "-Command", "[Console]::Write($PROFILE)"}
	switch shell {
	case powershellShell, pwshShell:
		executable, err := exec.LookPath(shell)
		if err != nil {
			return nil, err
		}
		return exec.CommandContext(ctx, executable, args...).Output() //nolint:gosec // The operator-selected shell is restricted above and resolved once to an absolute executable.
	default:
		return nil, errors.New("unsupported shell")
	}
}
