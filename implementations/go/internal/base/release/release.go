// Package release holds the OpenRAE release version of the Go implementation.
package release

// version is the OpenRAE release. Release Please updates it.
const version = "0.15.0" // x-release-please-version

// buildVersion is set only by the native release build's linker arguments.
var buildVersion string //nolint:gochecknoglobals // Standard Go linker version seam; the Python release default stays unchanged until cutover.

// Version returns the OpenRAE release version.
func Version() string {
	if buildVersion != "" {
		return buildVersion
	}
	return version
}
