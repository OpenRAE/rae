// Package bootstrap runs the host-profile and bootstrap-kit operations.
//
// Host profiles list bootstrap payloads and native prerequisites. This
// package reports prerequisites without running package managers, observes
// native clients through fixed probes, fetches exact payloads with the
// maintained client, installs the locked Go, CPython and uv clients into a
// kit, and prepares the optional development container.
package bootstrap

import (
	"os"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	// platformLinuxX8664 is the Linux x86-64 platform identifier.
	platformLinuxX8664 = "linux-x86_64"
	// versionFlag is the fixed version probe argument.
	versionFlag = "--version"
)

// refusal is an expected input refusal with a reference message.
// bootstrapPrefix starts every payload-specific bootstrap message.
const bootstrapPrefix = "bootstrap "

type refusal string

func (e refusal) Error() string          { return string(e) }
func (refusal) Category() fault.Category { return fault.InvalidInput }

// failure is an expected operational failure with a reference message.
type failure string

func (e failure) Error() string          { return string(e) }
func (failure) Category() fault.Category { return fault.Operational }

// hostSelection loads one host profile and indexes its payloads.
func hostSelection(root, hostProfileID string) (governance.HostSelection, map[string]governance.Selection, error) {
	selection, err := governance.BindHost(root, hostProfileID)
	if err != nil {
		return governance.HostSelection{}, nil, err
	}
	artifacts := map[string]governance.Selection{}
	for _, artifact := range selection.Artifacts() {
		artifacts[artifact.ArtifactID()] = artifact
	}
	return selection, artifacts, nil
}

// regularDirectory reports a directory that is not a symbolic link.
func regularDirectory(name string) bool {
	info, err := os.Lstat(name)
	return err == nil && info.IsDir()
}
