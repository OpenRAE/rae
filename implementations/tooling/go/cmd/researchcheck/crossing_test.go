package main

import (
	"bytes"
	"testing"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

func TestCrossingModelRefusalKeepsReferenceOutputChannels(t *testing.T) {
	for _, tool := range []string{"participant-crossing-models", "participant-crossing-multi-models"} {
		var stdout, stderr bytes.Buffer
		report := governance.Report{Text: "participant-crossing model export failed validation", ExitCode: 1}
		if err := renderResearch(report, false, tool, &stdout, &stderr); err != nil {
			t.Fatal(err)
		}
		if stdout.Len() != 0 || stderr.String() != report.Text+"\n" {
			t.Fatal("model refusal changed its reference output channel")
		}
	}
	for _, tool := range []string{"participant-crossing-machine-check", "participant-crossing-counterexample-corpus"} {
		var stdout, stderr bytes.Buffer
		report := governance.Report{Text: "crossing corpus: evidence admission failed", ExitCode: 1}
		if err := renderResearch(report, false, tool, &stdout, &stderr); err != nil {
			t.Fatal(err)
		}
		if stderr.Len() != 0 || stdout.String() != report.Text+"\n" {
			t.Fatal("native check refusal changed its reference output channel")
		}
	}
}
