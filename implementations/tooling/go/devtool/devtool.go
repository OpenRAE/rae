// Package devtool installs the reviewed developer command-line tools and
// classifies their outcomes.
//
// Each tool comes from its exact lock selection through the maintained
// acquisition client and the verified installer. The carrier of each tool is
// fixed here, in code; a lock entry never selects an installer.
package devtool

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/tooling/go/acquire"
	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
	"github.com/OpenRAE/rae/implementations/tooling/go/install"
)

// toolCarrier names the fixed carrier and refusal label of one tool.
type toolCarrier struct {
	format archive.Format
	label  string
}

// Reviewed developer tool identifiers.
const (
	toolConftest   = "conftest"
	toolGitleaks   = "gitleaks"
	toolOSVScanner = "osv-scanner"
	toolVale       = "vale"
	toolHugo       = "hugo"
	toolDocTools   = "doc-tools"
	toolSTE        = "ste-cli"
	toolSolver     = "z3-analysis"
)

var carriers = map[string]toolCarrier{ //nolint:gochecknoglobals // Fixed carrier table; code, never a lock entry, selects each carrier.
	toolConftest:   {archive.TarGz, toolConftest},
	toolGitleaks:   {archive.TarGz, toolGitleaks},
	toolVale:       {archive.TarGz, "Vale"},
	toolOSVScanner: {archive.Direct, toolOSVScanner},
}

var requestedCarriers = map[string]toolCarrier{ //nolint:gochecknoglobals // These carriers are admitted only when explicitly requested.
	toolHugo:     {archive.TarGz, "Hugo"},
	toolDocTools: {archive.TarGz, "DocTools"},
	toolSTE:      {archive.TarGz, "ste-cli"},
	toolSolver:   {archive.Zip, "Z3"},
}

// policyError is an acquisition-gate refusal.
type policyError string

func (e policyError) Error() string          { return string(e) }
func (policyError) Category() fault.Category { return fault.Operational }

// hostPlatform returns this host's canonical platform identifier.
var hostPlatform = func() (string, error) { //nolint:gochecknoglobals // Test seam for the host platform; production never reassigns it.
	systems := map[string]string{"linux": "linux", "darwin": "macos"}
	machines := map[string]string{"amd64": "x86_64", "arm64": "arm64"}
	system, machine := systems[runtime.GOOS], machines[runtime.GOARCH]
	if system == "" || machine == "" {
		return "", policyError("development artifact policy does not support this host platform")
	}
	return system + "-" + machine, nil
}

// HostPlatform returns this host's canonical platform identifier.
func HostPlatform() (string, error) { return hostPlatform() }

// Tools returns the identifiers of the reviewed developer tools.
func Tools() []string { return []string{toolConftest, toolGitleaks, toolOSVScanner, toolVale} }

// Ensure returns the verified executable of one reviewed tool. An explicit
// local input is admitted by its locked identity and never falls back to the
// network.
func Ensure(ctx context.Context, root, artifactID, localInput string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	carrier, known := carriers[artifactID]
	if !known {
		carrier, known = requestedCarriers[artifactID]
	}
	if !known {
		return "", policyError("development artifact policy failed before acquisition: selection rejected")
	}
	platform, err := hostPlatform()
	if err != nil {
		return "", err
	}
	version, err := governance.LockedVersion(root, artifactID)
	if err != nil {
		return "", err
	}
	selection, err := governance.Bind(root, governance.ArtifactRequest{ArtifactID: artifactID, Version: version, PlatformID: platform, ProfileID: "public-" + platform})
	if err != nil {
		return "", err
	}
	locators, raw := selection.Locators(), selection.Raw()
	if len(locators) != 1 || len(raw) != 1 || artifactID != toolDocTools && artifactID != toolSolver && len(selection.Installed()) != 1 {
		return "", policyError(carrier.label + " lock selection must contain one source, raw asset, and installed binary")
	}
	fetch := func(ctx context.Context) ([]byte, error) {
		return acquire.Bytes(ctx, acquire.Request{ArtifactID: artifactID, URL: locators[0].URL, SHA256: raw[0].SHA256, Size: raw[0].Size, LocalInput: localInput, Budget: acquire.Generic})
	}
	legacy := filepath.Join(root, ".cache", "raes-sdl", "tooling", artifactID, version, artifactID)
	return install.Tool(ctx, root, selection, carrier.format, fetch, legacy)
}

// OSVOutcome classifies an OSV-Scanner exit status.
type OSVOutcome string

const (
	// OSVClean is a scan with no vulnerability.
	OSVClean OSVOutcome = "clean"
	// OSVFindings is a scan that reported vulnerabilities.
	OSVFindings OSVOutcome = "findings"
	// OSVError is a scanner or setup failure.
	OSVError OSVOutcome = "scanner-error"
)

// ClassifyOSV maps an OSV-Scanner exit status to its meaning.
func ClassifyOSV(code int) OSVOutcome {
	switch code {
	case 0:
		return OSVClean
	case 1:
		return OSVFindings
	default:
		return OSVError
	}
}

// ScanOSV scans one lockfile and writes the JSON report from standard output.
// It returns the scanner's exit status for the caller's policy.
func ScanOSV(ctx context.Context, binary, lockfile, report string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(report), 0o750); err != nil {
		return 0, policyError("osv-scanner report could not be written")
	}
	output, err := os.Create(report) // #nosec G304 -- The caller names the report it asked the scanner to write.
	if err != nil {
		return 0, policyError("osv-scanner report could not be written")
	}
	command := exec.CommandContext(ctx, binary, "scan", "source", "--lockfile", lockfile, "--format", "json") // #nosec G204 -- verified binary and fixed argv.
	command.Stdout, command.Stderr = output, os.Stderr
	runErr := command.Run()
	closeErr := output.Close()
	if runErr != nil {
		if exit, ok := errors.AsType[*exec.ExitError](runErr); ok && closeErr == nil {
			return exit.ExitCode(), nil
		}
		return 0, policyError("osv-scanner could not run or finish its report")
	}
	if closeErr != nil {
		return 0, policyError("osv-scanner could not run or finish its report")
	}
	return 0, nil
}
