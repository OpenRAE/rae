// Package release supplies the version of the runtime executable.
package release

import "runtime/debug"

// version is set by the runtime release build with -ldflags -X.
var version string

// Version reports the executable release, or an honest unversioned sentinel.
func Version() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "0.0.0+unknown"
}
