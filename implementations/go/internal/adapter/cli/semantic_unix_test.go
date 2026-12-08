//go:build unix

package cli

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestUnknownContractDoesNotOpenTheSource checks the selector before the
// source opens: a named pipe with no writer does not block the refusal.
func TestUnknownContractDoesNotOpenTheSource(t *testing.T) {
	host := newWorkspace(t, nil)
	if err := syscall.Mkfifo(filepath.Join(host.Dir, "pipe.yaml"), 0o600); err != nil {
		t.Skipf("named pipes are not available: %v", err)
	}
	done := make(chan outcome, 1)
	go func() {
		done <- run(t, host, []string{"semantic", "validate", "--output", "json", "--contract", "unknown/v1", "pipe.yaml"}, "")
	}()
	select {
	case got := <-done:
		if got.code != 2 || !strings.Contains(got.stdout, "cli.selector") {
			t.Fatalf("outcome = %+v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the command opened the source before it checked the contract selector")
	}
}
