package release

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"path/filepath"
	"time"
)

type protocolReply struct {
	Version string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   json.RawMessage `json:"error"`
}

func smokeMCP(ctx context.Context, binary, version string) error {
	child, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// Candidate code gets a private filesystem and process namespace. Only the
	// extracted executable crosses into it, through a read-only bind mount.
	cmd := exec.CommandContext(child, "/usr/bin/bwrap", smokeSandbox(binary)...) // #nosec G204 G702 -- Fixed distribution sandbox and closed argument vector; no candidate-selected program or mounts.
	cmd.Dir = filepath.Dir(binary)
	cmd.Env = []string{"PATH=/nonexistent", "LANG=C", "LC_ALL=C", "HOME=" + filepath.Dir(binary)}
	configureProcessGroup(cmd)
	defer func() { _ = stopProcessGroup(cmd) }()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return refuse(smokeFailedCode)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return refuse(smokeFailedCode)
	}
	diagnostics := &boundedOutput{limit: verifierLimit, cancel: cancel}
	cmd.Stderr = diagnostics
	if checkErr := cmd.Start(); checkErr != nil {
		return refuse(smokeFailedCode)
	}
	waited := false
	defer func() {
		_ = stdin.Close()
		if !waited {
			cancel()
			_ = cmd.Wait()
		}
	}()
	limited := &io.LimitedReader{R: stdout, N: verifierLimit + 1}
	decoder := json.NewDecoder(limited)
	if exchangeErr := exchangeMCP(stdin, limited, decoder, version); exchangeErr != nil {
		return exchangeErr
	}

	if checkErr := stdin.Close(); checkErr != nil {
		return refuse(smokeFailedCode)
	}
	remaining, err := io.ReadAll(decoder.Buffered())
	if err != nil {
		return refuse(smokeFailedCode)
	}
	tail, err := io.ReadAll(limited)
	if err != nil || limited.N <= 0 || len(bytes.TrimSpace(append(remaining, tail...))) > 0 {
		return refuse(smokeFailedCode)
	}
	err = cmd.Wait()
	waited = true
	if err != nil || diagnostics.Len() > 0 || diagnostics.overflow {
		return refuse(smokeFailedCode)
	}
	return nil
}

func smokeSandbox(binary string) []string {
	const scratch = "/tmp"
	const candidate = "/candidate/raes-mcp"
	const setenv = "--setenv"
	return []string{
		"--unshare-all", "--unshare-user", "--disable-userns", "--die-with-parent", "--new-session", "--clearenv", "--cap-drop", "ALL",
		"--ro-bind", binary, candidate, "--proc", "/proc", "--dev", "/dev", "--tmpfs", scratch, "--chdir", scratch,
		setenv, "PATH", "/nonexistent", setenv, "HOME", scratch, setenv, "TMPDIR", scratch,
		setenv, "LANG", "C", setenv, "LC_ALL", "C", "--", candidate,
	}
}

func exchangeMCP(stdin io.Writer, limited *io.LimitedReader, decoder *json.Decoder, version string) error {
	encoder := json.NewEncoder(stdin)
	requests := []string{`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"release-smoke","version":"1"}}}`, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"sdl_overview","arguments":{}}}`, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"raes_reference_manifests","arguments":{}}}`}
	for i, request := range requests {
		if _, checkErr := io.WriteString(stdin, request+"\n"); checkErr != nil {
			return refuse(smokeFailedCode)
		}
		var reply protocolReply
		if checkErr := decoder.Decode(&reply); checkErr != nil || reply.Version != "2.0" || reply.ID != i+1 || len(reply.Error) > 0 && string(reply.Error) != "null" || limited.N <= 0 {
			return refuse(smokeFailedCode)
		}
		if checkErr := checkSmokeReply(i, reply.Result, version); checkErr != nil {
			return checkErr
		}
		if i == 0 {
			if checkErr := encoder.Encode(map[string]string{"jsonrpc": "2.0", "method": "notifications/initialized"}); checkErr != nil {
				return refuse(smokeFailedCode)
			}
		}
	}
	return nil
}

// checkSmokeReply checks one reply. The initialization reply has the version of
// the MCP server. The reference manifests have the version of the release.
func checkSmokeReply(step int, data []byte, version string) error {
	switch step {
	case 0:
		return checkSmokeServer(data)
	case 1:
		return checkSmokeTools(data)
	}
	text, err := smokeToolText(data)
	if err != nil || step == 2 {
		return err
	}
	return checkSmokeRelease(text, version)
}

func checkSmokeServer(data []byte) error {
	var response struct {
		ServerInfo struct {
			Version string `json:"version"`
		} `json:"serverInfo"`
	}
	if json.Unmarshal(data, &response) != nil || response.ServerInfo.Version == "" {
		return refuse(smokeFailedCode)
	}
	return nil
}

func checkSmokeTools(data []byte) error {
	var response struct {
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if json.Unmarshal(data, &response) != nil {
		return refuse(smokeFailedCode)
	}
	for _, tool := range response.Tools {
		if tool.Name == "sdl_overview" {
			return nil
		}
	}
	return refuse(smokeFailedCode)
}

func smokeToolText(data []byte) (string, error) {
	var response struct {
		IsError bool `json:"isError"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(data, &response) != nil || response.IsError || len(response.Content) == 0 || response.Content[0].Type != "text" || response.Content[0].Text == "" {
		return "", refuse(smokeFailedCode)
	}
	return response.Content[0].Text, nil
}

func checkSmokeRelease(text, version string) error {
	var manifests struct {
		Processor struct {
			Identity struct {
				Version string `json:"version"`
			} `json:"identity"`
		} `json:"processor"`
	}
	if json.Unmarshal([]byte(text), &manifests) != nil || manifests.Processor.Identity.Version != version {
		return refuse("release-smoke-version-mismatch")
	}
	return nil
}
