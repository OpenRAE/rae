package verification

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// laneGoClient answers each Go operation of the SDL lane from a recorded file.
// A file with the name fail-<operation> makes that operation fail.
const laneGoClient = `#!/bin/sh
cd "${0%/*}" || exit 1
reply() {
	[ ! -e "fail-$1" ] || exit 1
	[ ! -e "$1" ] || /bin/cat "$1"
	exit 0
}
case "$1 $2 $3" in
"list -deps -test") reply dependencies ;;
"build ./... "*) reply build ;;
"vet ./... "*) reply vet ;;
esac
exit 1
`

// TestSDLStagingLane uses the real checkout and its history. Only the Go client is a double.
func TestSDLStagingLane(t *testing.T) {
	const module = "github.com/OpenRAE/rae/implementations/go"
	checkout, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	client := t.TempDir()
	write(t, client, "go", laneGoClient)
	if err := os.Chmod(filepath.Join(client, "go"), 0o700); err != nil { // #nosec G302 -- The private fixture command must be owner-executable.
		t.Fatal(err)
	}
	t.Setenv("PATH", client+":/usr/bin:/bin")
	write(t, client, "dependencies", module+"\nexample.org/dependency\n")

	r := runner{dir: checkout, scratch: t.TempDir()}
	steps := r.sdlStagingSteps()
	if got := collect(t.Context(), laneSDLStaging, steps); got.ExitCode != 0 || len(got.Stages) != 4 {
		t.Fatalf("a complete lane was refused: %+v", got)
	}
	for _, inventory := range []string{"", module + "\ngithub.com/OpenRAE/runtime/implementations/go\n", "go.temporal.io/sdk\n"} {
		write(t, client, "dependencies", inventory)
		if r.checkSDLDependencies(t.Context()).ExitCode == 0 {
			t.Errorf("dependency inventory %q was admitted", inventory)
		}
	}
	for _, operation := range []string{"dependencies", "build", "vet"} {
		write(t, client, "fail-"+operation, "")
		i := slices.IndexFunc(steps, func(s step) bool { return s.name == operation })
		if steps[i].run(t.Context()).ExitCode == 0 {
			t.Errorf("a failed %s step was admitted", operation)
		}
	}
}
