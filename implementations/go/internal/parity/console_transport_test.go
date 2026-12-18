package parity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
)

func TestCorpusConsoleRecoversAfterMalformedWorkerOutput(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("the worker fixture requires sh")
	}
	if err := stopCorpusConsole(); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), "sh", "-c", "read request; printf 'invalid-json\\n'")
	worker, openErr := openCorpusConsole(command)
	if openErr != nil {
		t.Fatal(openErr)
	}
	consoleWorker.Lock()
	consoleWorker.worker = worker
	consoleWorker.Unlock()
	t.Cleanup(func() {
		if closeErr := stopCorpusConsole(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	if _, malformedErr := runCorpusConsole(t.Context(), t.TempDir(), []string{"--version"}, nil); malformedErr == nil {
		t.Fatal("malformed worker output was accepted")
	}
	response, err := runCorpusConsole(t.Context(), t.TempDir(), []string{"--version"}, nil)
	if err != nil || response.Code != 0 || response.PID <= 0 {
		t.Fatalf("worker did not recover: response=%+v error=%v", response, err)
	}
}

func TestCorpusConsoleCancelsAndReapsAnUnresponsiveWorker(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("the worker fixture requires sh")
	}
	if err := stopCorpusConsole(); err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(t.Context(), "sh", "-c", "read request; read another")
	worker, openErr := openCorpusConsole(command)
	if openErr != nil {
		t.Fatal(openErr)
	}
	consoleWorker.Lock()
	consoleWorker.worker = worker
	consoleWorker.Unlock()
	t.Cleanup(func() {
		if closeErr := stopCorpusConsole(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	written := make(chan struct{})
	worker.encoder = json.NewEncoder(&cancellationWriter{next: worker.input, cancel: cancel, written: written})
	defer cancel()
	_, err := runCorpusConsole(ctx, t.TempDir(), []string{"--version"}, nil)
	<-written
	if !errors.Is(err, context.Canceled) || worker.command.ProcessState == nil {
		t.Fatalf("worker cancellation did not reap the process: %v", err)
	}
}

type cancellationWriter struct {
	once    sync.Once
	next    io.Writer
	cancel  context.CancelFunc
	written chan struct{}
}

func (w *cancellationWriter) Write(raw []byte) (int, error) {
	n, err := w.next.Write(raw)
	w.once.Do(func() { w.cancel(); close(w.written) })
	return n, err
}

func TestCorpusConsoleRejectsAnUnavailableExecutable(t *testing.T) {
	command := exec.CommandContext(t.Context(), filepath.Join(t.TempDir(), "absent")) //nolint:gosec // This deliberately absent executable is in the test-owned directory.
	if _, err := openCorpusConsole(command); err == nil {
		t.Fatal("an unavailable worker executable was accepted")
	}
}
