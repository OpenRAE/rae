// Package release holds the RAES release version of the Go implementation.
package release

// version is the RAES release. Release Please updates it.
const version = "12.0.0" // x-release-please-version

// Version returns the RAES release version.
func Version() string { return version }
