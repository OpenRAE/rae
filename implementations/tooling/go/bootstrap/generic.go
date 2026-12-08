package bootstrap

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/OpenRAE/rae/implementations/tooling/go/devtool"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

// genericProbe is the fixed version probe of one reviewed tool.
var genericProbes = map[string][]string{ //nolint:gochecknoglobals // Fixed probe table of the reviewed tools.
	"conftest":    {versionFlag},
	"gitleaks":    {"version"},
	"osv-scanner": {versionFlag},
	"vale":        {versionFlag},
}

// genericHosts maps a host platform to the host profile that selects its
// local generic-tool inputs.
var genericHosts = map[string]string{ //nolint:gochecknoglobals // Fixed host-profile table.
	platformLinuxX8664: "public-ubuntu-24.04-x86_64",
	"linux-arm64":      "public-linux-arm64",
	"macos-arm64":      "public-macos-arm64",
}

// Seams for tests.
var (
	ensureTool          = devtool.Ensure       //nolint:gochecknoglobals // Test seam for tool installation; production never reassigns it.
	genericHostPlatform = devtool.HostPlatform //nolint:gochecknoglobals // Test seam for the host platform; production never reassigns it.
)

// Qualification is the generic-tool result.
type Qualification struct {
	Outcome string       `json:"outcome"`
	Results []Capability `json:"results"`
}

// GenericTools installs each reviewed generic tool and runs it once with a
// private environment. A local input root supplies each raw object at
// archives/<artifact>/<raw path>.
func GenericTools(ctx context.Context, root, localInputRoot string) (Qualification, error) {
	inputs, err := genericInputs(root, localInputRoot)
	if err != nil {
		return Qualification{}, err
	}
	type selected struct{ id, executable, version string }
	tools := []selected{}
	for _, id := range devtool.Tools() {
		executable, ensureErr := ensureTool(ctx, root, id, inputs[id].path)
		if ensureErr != nil {
			return Qualification{}, ensureErr
		}
		tools = append(tools, selected{id, executable, inputs[id].version})
	}
	probe, err := os.MkdirTemp("", "raes-generic-tool-probe-")
	if err != nil {
		return Qualification{}, failure("bootstrap generic-tool probe directory could not be created")
	}
	defer func() { _ = os.RemoveAll(probe) }()
	environment := []string{"LC_ALL=C", "LANG=C", "PATH=/usr/bin:/bin", "XDG_CACHE_HOME=" + probe + "/cache",
		"XDG_CONFIG_HOME=" + probe + "/config", "XDG_DATA_HOME=" + probe + "/data"}
	results := []Capability{}
	passed := true
	for _, tool := range tools {
		run, cancel := context.WithTimeout(ctx, probeTimeout)
		command := exec.CommandContext(run, tool.executable, genericProbes[tool.id]...) // #nosec G204 -- verified tool and fixed arguments.
		command.Env = environment
		err := command.Run()
		timedOut := run.Err() != nil
		cancel()
		result := Capability{CapabilityID: tool.id, Outcome: outcomePassed, Version: tool.version}
		if _, exited := errors.AsType[*exec.ExitError](err); err != nil && exited && !timedOut {
			result = Capability{CapabilityID: tool.id, Outcome: outcomeFailed, ReasonCode: "native-client-exit"}
		} else if err != nil {
			result = Capability{CapabilityID: tool.id, Outcome: outcomeFailed, ReasonCode: reasonUnavailed}
		}
		passed = passed && result.Outcome == outcomePassed
		results = append(results, result)
	}
	outcome := outcomeFailed
	if passed && len(results) > 0 {
		outcome = outcomePassed
	}
	return Qualification{Outcome: outcome, Results: results}, nil
}

type genericInput struct{ path, version string }

// genericInputs returns each tool's locked version and, with a local input
// root, the exact local raw object selected by the host profile.
func genericInputs(root, localInputRoot string) (map[string]genericInput, error) {
	inputs := map[string]genericInput{}
	if localInputRoot == "" {
		return inputs, versionsOnly(root, inputs)
	}
	if !regularDirectory(localInputRoot) {
		return nil, refusal("generic-tool local input root must be a regular directory")
	}
	platform, err := genericHostPlatform()
	if err != nil {
		return nil, err
	}
	host, known := genericHosts[platform]
	if !known {
		return nil, failure("generic-tool local inputs do not support this host platform")
	}
	_, artifacts, err := hostSelection(root, host)
	if err != nil {
		return nil, err
	}
	for _, id := range devtool.Tools() {
		artifact, selected := artifacts[id]
		if !selected {
			return nil, failure(id + " is not selected by the reviewed host profile")
		}
		raws := artifact.Raw()
		if len(raws) != 1 {
			return nil, failure(id + " lock selection must contain one raw asset")
		}
		inputs[id] = genericInput{path: filepath.Join(localInputRoot, "archives", id, filepath.FromSlash(raws[0].Path)), version: artifact.Version()}
	}
	return inputs, nil
}

func versionsOnly(root string, inputs map[string]genericInput) error {
	for _, id := range devtool.Tools() {
		version, err := governance.LockedVersion(root, id)
		if err != nil {
			return err
		}
		inputs[id] = genericInput{version: version}
	}
	return nil
}
