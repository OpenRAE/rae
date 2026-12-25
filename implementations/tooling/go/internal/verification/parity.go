package verification

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

// The harness compares the SDL module with the golden corpus. It stays outside
// the released module, so this lane composes both in a private directory.
const (
	parityHarness  = toolingDir + "/internal/verification/testdata/parity"
	parityPackage  = "internal/parity"
	parityTimeout  = "20m"
	parityFailures = 50
)

func (r runner) parityModule() string { return filepath.Join(r.scratch, "module") }

func (r runner) paritySteps() []step {
	return []step{
		{"decoded-fixtures", r.scanDecodedFixtures},
		{"compose-harness", r.composeParity},
		{"corpus", r.parityCorpus},
		{"semantic-corpus", r.paritySemantics},
	}
}

func (r runner) composeParity(context.Context) stageResult {
	if _, err := r.root.Lstat(productDir + "/" + parityPackage); err == nil {
		return refusal(statusFailed, "the SDL module contains the migration harness", 1)
	}
	for _, part := range []struct{ source, target string }{
		{productDir, r.parityModule()},
		{parityHarness, filepath.Join(r.parityModule(), parityPackage)},
	} {
		if err := os.CopyFS(part.target, os.DirFS(filepath.Join(r.dir, part.source))); err != nil {
			return refusal(statusError, "the migration harness could not be composed", 1)
		}
	}
	return pass()
}

func (r runner) parityOracle() string { return filepath.Join(r.scratch, "semantic-oracle.json") }

func (r runner) parityCorpus(ctx context.Context) stageResult {
	if !filepath.IsAbs(os.Getenv("RAES_TEST_Z3")) {
		return refusal(statusError, "the corpus requires the admitted solver", 1)
	}
	return r.parityTests(ctx, "./"+parityPackage, ".", "RAES_SEMANTIC_ORACLE_OUTPUT="+r.parityOracle())
}

func (r runner) paritySemantics(ctx context.Context) stageResult {
	if info, err := os.Stat(r.parityOracle()); err != nil || !info.Mode().IsRegular() {
		return refusal(statusError, "the corpus did not supply its semantic recording", 1)
	}
	return r.parityTests(ctx, "./internal/sdl/authoring", "^TestSemanticCorpusReference$", "RAES_SEMANTIC_ORACLE="+r.parityOracle())
}

// parityTests runs one composed package. It refuses a skipped top-level test,
// because an absent comparison gives no evidence of agreement.
func (r runner) parityTests(ctx context.Context, pkg, selection string, env ...string) stageResult {
	cmd := command(ctx, r.parityModule(), "go", goTest, "-json", disableTestCache, "-timeout", parityTimeout, "-run", selection, pkg)
	cmd.Env = append(cmd.Env, env...)
	reader, writer := io.Pipe()
	cmd.Stdout = writer
	observed := make(chan parityObservation, 1)
	go func() { observed <- observeParity(reader) }()
	result := runCommand(cmd)
	_ = writer.Close()
	seen := <-observed
	result.Findings = seen.findings
	if result.ExitCode == 0 && (seen.err != nil || seen.passed == 0 || len(seen.findings) != 0) {
		return stageResult{Status: statusFailed, Reason: "the comparison is incomplete", ExitCode: 1, Findings: seen.findings}
	}
	return result
}

type parityObservation struct {
	passed   int
	findings []governance.Finding
	err      error
}

// observeParity reads the test events and names a bounded number of failures.
func observeParity(input io.Reader) parityObservation {
	var seen parityObservation
	decoder := json.NewDecoder(bufio.NewReader(input))
	for {
		var event struct {
			Action string `json:"Action"`
			Test   string `json:"Test"`
		}
		err := decoder.Decode(&event)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				seen.err = fmt.Errorf("test events: %w", err)
				_, _ = io.Copy(io.Discard, input)
			}
			return seen
		}
		if event.Test == "" {
			continue
		}
		switch event.Action {
		case eventPass:
			seen.passed++
		case eventFail, eventSkip:
			if len(seen.findings) < parityFailures {
				seen.findings = append(seen.findings, governance.Finding{RuleID: "parity-" + event.Action, Message: event.Test})
			}
		}
	}
}
