package verification

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCommandEnvironmentDropsUnlistedVariables(t *testing.T) {
	t.Setenv("GOVERIFY_TEST_UNLISTED", "fixture-value")
	t.Setenv("RAES_TEST_Z3", "/fixture/tool")
	t.Setenv("RAES_GO_TEMPORAL_INTEGRATION", "1")
	t.Setenv("RAES_TEST_TEMPORAL_ADDRESS", "127.0.0.1:7233")
	image := "docker.io/library/ubuntu@sha256:" + strings.Repeat("a", 64)
	t.Setenv("RAES_GO_TEST_SANDBOX_IMAGE", image)
	cmd := command(t.Context(), t.TempDir(), "sh", "-c",
		"test -z \"$GOVERIFY_TEST_UNLISTED\" && test \"$RAES_TEST_Z3\" = /fixture/tool && test \"$RAES_GO_TEST_SANDBOX_IMAGE\" = \"$1\" && test \"$RAES_GO_TEMPORAL_INTEGRATION\" = 1 && test \"$RAES_TEST_TEMPORAL_ADDRESS\" = 127.0.0.1:7233", "sh", image)
	if result := runCommand(cmd); result.ExitCode != 0 {
		t.Fatalf("unexpected environment: %+v", result)
	}
}

func TestCancellationStopsDescendantHoldingGitOutput(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := command(ctx, t.TempDir(), "sh", "-c", "sleep 5 & printf 'ready\\n'; wait")
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := readGitChanges(ctx, cmd, func(source io.Reader) ([]change, error) {
			reader := bufio.NewReader(source)
			line, err := reader.ReadString('\n')
			if err != nil || strings.TrimSpace(line) != "ready" {
				return nil, errors.New("child did not start")
			}
			close(started)
			_, err = io.Copy(io.Discard, reader)
			return nil, err
		})
		done <- err
	}()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("command stopped before cancellation: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("command did not start")
	}
	cancel()
	select {
	case err := <-done:
		if err == nil || errors.Is(err, os.ErrNotExist) {
			t.Errorf("cancelled command returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a descendant still owns the cancelled command's output pipe")
	}
}
