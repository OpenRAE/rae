package parity

import (
	"fmt"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	status := m.Run()
	if err := stopCorpusConsole(); err != nil {
		fmt.Fprintln(os.Stderr, "corpus console shutdown failed")
		status = 1
	}
	os.Exit(status)
}
