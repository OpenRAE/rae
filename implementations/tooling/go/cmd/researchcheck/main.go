// Command researchcheck runs native repository research instruments.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	var status int
	if len(os.Args) == 1 {
		status = runCaptureReplay(ctx, os.Stdin, os.Stdout, os.Stderr)
	} else {
		status = runContext(ctx, os.Args[1:], os.Stdout, os.Stderr)
	}
	stop()
	os.Exit(status)
}

func run(args []string, stdout, stderr io.Writer) int {
	return runContext(context.Background(), args, stdout, stderr)
}

func runContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	request, asJSON, err := researchFlags(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	report, err := governance.CheckResearch(ctx, request)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", request.Tool, err)
		return 1
	}
	if err := renderResearch(report, asJSON, request.Tool, stdout, stderr); err != nil {
		return 1
	}
	return report.ExitCode
}

func researchFlags(args []string, stderr io.Writer) (governance.ResearchRequest, bool, error) {
	flags := flag.NewFlagSet("researchcheck", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var request governance.ResearchRequest
	flags.StringVar(&request.Tool, "tool", "", "research instrument")
	flags.StringVar(&request.Root, "repo-root", ".", "repository root")
	flags.StringVar(&request.NotePath, "note-path", "", "repository-relative coverage note")
	flags.StringVar(&request.ObserverPath, "observer-path", "", "absolute path to the admitted Go observer")
	flags.StringVar(&request.ObserverSHA256, "observer-sha256", "", "SHA-256 of the admitted Go observer")
	flags.StringVar(&request.SolverPath, "solver-path", "", "absolute path to the admitted analysis solver")
	flags.StringVar(&request.SolverSHA256, "solver-sha256", "", "independent SHA-256 of the admitted analysis solver")
	flags.StringVar(&request.ProofToolPath, "proof-tool-path", "", "absolute path to the admitted proof adapter")
	flags.StringVar(&request.ProofToolSHA256, "proof-tool-sha256", "", "independent SHA-256 of the admitted proof adapter")
	report := flags.Bool("report", false, "print the read-only semantic coverage inventory")
	render := flags.Bool("render-publication", false, "print the read-only related-work publication block")
	asJSON := flags.Bool("json", false, "emit machine-readable findings")
	if err := flags.Parse(args); err != nil {
		return request, false, err
	}
	if request.Tool == "" || flags.NArg() != 0 || *report && *render {
		err := errors.New("--tool is required and positional arguments are unsupported")
		_, _ = fmt.Fprintln(stderr, "researchcheck:", err)
		return request, false, err
	}
	if *report {
		request.Mode = string(governance.Inventory)
	}
	if *render {
		request.Mode = "render-publication"
	}
	return request, *asJSON, nil
}

const relatedWorkTool = "related-work-comparison"
const dslEvaluationTool = "dsl-language-evaluation"
const lineageTool = "sdl-lineage"
const claimsTool = "behavioral-relation-claims"

func renderResearch(report governance.Report, asJSON bool, tool string, stdout, stderr io.Writer) error {
	if report.Text != "" {
		if report.ExitCode != 0 && (tool == "participant-crossing-models" || tool == "participant-crossing-multi-models") {
			stdout = stderr
		}
		_, err := fmt.Fprintln(stdout, report.Text)
		return err
	}
	if asJSON {
		switch tool {
		case relatedWorkTool, dslEvaluationTool, specificationCoverageTool:
			return encodeResearch(stdout, sortedResearchFindings(report.Findings, tool == relatedWorkTool))
		case lineageTool:
			return encodeResearch(stdout, lineageResearchFindings(report.Findings))
		case claimsTool:
			return encodeResearch(stdout, append([]governance.Finding{}, report.Findings...))
		}
		if len(report.Findings) != 0 {
			return encodeResearch(stdout, report.Findings)
		}
		return nil
	}
	output := stderr
	switch tool {
	case claimsTool, "scientific-scenario-completeness", lineageTool, relatedWorkTool, dslEvaluationTool, specificationCoverageTool:
		output = stdout
	}
	return printResearchFindings(output, report.Findings)
}

func printResearchFindings(output io.Writer, findings []governance.Finding) error {
	for _, row := range findings {
		path := ""
		if row.Path != nil && *row.Path != "" {
			path = *row.Path + ": "
		}
		if _, err := fmt.Fprintf(output, "[%s] %s%s\n", row.RuleID, path, row.Message); err != nil {
			return err
		}
	}
	return nil
}

func encodeResearch(output io.Writer, value any) error {
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}

func sortedResearchFindings(rows []governance.Finding, waivable bool) []map[string]any {
	findings := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		record := map[string]any{"rule_id": row.RuleID, "message": row.Message, "path": row.Path}
		if waivable {
			record["waivable"] = true
		}
		findings = append(findings, record)
	}
	return findings
}

type lineageFinding struct {
	governance.Finding

	Waivable bool `json:"waivable"`
}

func lineageResearchFindings(rows []governance.Finding) []lineageFinding {
	findings := make([]lineageFinding, 0, len(rows))
	for _, row := range rows {
		findings = append(findings, lineageFinding{Finding: row, Waivable: true})
	}
	return findings
}
