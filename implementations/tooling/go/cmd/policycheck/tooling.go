package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const toolingTool = "tooling-artifact-policy"

// cliOptions holds the command options that are not request fields.
type cliOptions struct {
	asJSON    bool
	selection toolingSelection
}

// toolingSelection holds the reference selection modes of the tooling check.
type toolingSelection struct {
	artifact, version, platform, profile, host string
}

func (s toolingSelection) any() bool {
	return s.artifact != "" || s.version != "" || s.platform != "" || s.profile != "" || s.host != ""
}

func (s toolingSelection) artifactMode() bool {
	return s.artifact != "" || s.version != "" || s.platform != "" || s.profile != ""
}

func selectionFlags(flags *flag.FlagSet, selection *toolingSelection) {
	flags.StringVar(&selection.artifact, "select-artifact", "", "select one exact locked artifact")
	flags.StringVar(&selection.version, "version", "", "locked artifact version")
	flags.StringVar(&selection.platform, "platform-id", "", "artifact platform")
	flags.StringVar(&selection.profile, "profile-id", "", "artifact profile")
	flags.StringVar(&selection.host, "select-host-profile", "", "select one host profile and its payloads")
}

// runTooling keeps the reference command's modes, output and exit codes:
// silent success, findings with status 1, refusals with status 1 and usage
// errors with status 2.
func runTooling(request governance.Request, options cliOptions, stdout, stderr io.Writer) int {
	selection := options.selection
	if selection.host != "" && selection.artifactMode() {
		_, _ = fmt.Fprintln(stderr, "host and artifact selection modes cannot be combined")
		return 2
	}
	if selection.host != "" {
		return printSelection(governance.SelectHost(request.Root, selection.host))(stdout, stderr)
	}
	if selection.artifactMode() {
		if selection.artifact == "" || selection.version == "" || selection.platform == "" || selection.profile == "" {
			_, _ = fmt.Fprintln(stderr, "artifact selection requires artifact, version, platform, and profile")
			return 2
		}
		root := request.Root
		request := governance.ArtifactRequest{ArtifactID: selection.artifact, Version: selection.version, PlatformID: selection.platform, ProfileID: selection.profile}
		return printSelection(governance.SelectArtifact(root, request))(stdout, stderr)
	}
	report, err := governance.Check(context.Background(), request)
	if err != nil {
		return reportError(err, stderr)
	}
	if len(report.Findings) == 0 {
		return 0
	}
	return writeFindings(report.Findings, options.asJSON, stdout, stderr)
}

// writeFindings writes findings as JSON to stdout or as text lines to stderr
// and returns status 1.
func writeFindings(findings []governance.Finding, asJSON bool, stdout, stderr io.Writer) int {
	if asJSON {
		data, err := findingsJSON(findings)
		if err != nil {
			return reportError(err, stderr)
		}
		_, _ = stdout.Write(data)
		return 1
	}
	for _, item := range findings {
		path := ""
		if item.Path != nil && *item.Path != "" {
			path = *item.Path + ": "
		}
		_, _ = fmt.Fprintf(stderr, "[%s] %s%s\n", item.RuleID, path, item.Message)
	}
	return 1
}

func printSelection[T json.Marshaler](selection T, err error) func(io.Writer, io.Writer) int {
	return func(stdout, stderr io.Writer) int {
		if err != nil {
			return reportError(err, stderr)
		}
		data, err := selection.MarshalJSON()
		if err != nil {
			return reportError(err, stderr)
		}
		_, _ = stdout.Write(append(data, '\n'))
		return 0
	}
}

func reportError(err error, stderr io.Writer) int {
	if category, known := fault.CategoryOf(err); known && category == fault.InvalidInput {
		_, _ = fmt.Fprintln(stderr, err)
		return 1
	}
	if _, known := fault.CategoryOf(err); known {
		_, _ = fmt.Fprintln(stderr, "policycheck:", err)
		return 1
	}
	_, _ = fmt.Fprintln(stderr, "policycheck: policy could not be evaluated")
	return 70
}

// findingsJSON writes the reference array: two-space indent, sorted keys and
// ASCII escapes.
func findingsJSON(findings []governance.Finding) ([]byte, error) {
	compact, err := json.Marshal(findings)
	if err != nil {
		return nil, err
	}
	sorted, err := canonjson.Sorted(compact, true)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, sorted, "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}
