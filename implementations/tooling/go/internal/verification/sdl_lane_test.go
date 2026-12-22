package verification

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// laneGoClient answers each Go operation of the SDL lanes from a recorded file.
// A file with the name fail-<operation> makes that operation fail.
const laneGoClient = `#!/bin/sh
cd "${0%/*}" || exit 1
reply() {
	[ ! -e "fail-$1" ] || exit 1
	[ ! -e "$1" ] || /bin/cat "$1"
	exit 0
}
case "$1 $2 $3" in
"mod download "*) reply download ;;
"mod verify "*) reply verify ;;
"list -m "*) reply modules ;;
"list -deps -test") [ "$4" = -f ] && reply dependencies; reply packages ;;
"test -c "*) reply compile ;;
"tool test2json "*) reply "events-${4##*/}" ;;
"build ./... "*) reply build ;;
"vet ./... "*) reply vet ;;
esac
exit 1
`

type laneFixture struct {
	runner

	client string
}

func (f laneFixture) record(t *testing.T, name string, values ...any) {
	t.Helper()
	var data []byte
	for _, value := range values {
		data = append(append(data, encodeSDLRuntimeInput(t, value)...), '\n')
	}
	write(t, f.client, name, string(data))
}

func (f laneFixture) recordEvents(t *testing.T, target sdlRuntimeTarget, terminal string) {
	t.Helper()
	events := []any{}
	for _, name := range target.tests {
		for _, action := range []string{"run", terminal} {
			events = append(events, map[string]string{"Action": action, "Package": sdlRuntimePath + "/" + target.pkg, "Test": name})
		}
	}
	f.record(t, "events-"+filepath.Base(target.pkg), events...)
}

func (f laneFixture) download(dir, commit string) sdlRuntimeDownload {
	return sdlRuntimeDownload{Path: sdlRuntimePath, Version: sdlRuntimeVersion, Sum: sdlRuntimeSum, GoModSum: sdlRuntimeModSum, Dir: dir, Origin: &sdlRuntimeOrigin{Hash: commit}}
}

func (f laneFixture) modules() (sdlRuntimeModule, sdlRuntimeModule) {
	return sdlRuntimeModule{Path: sdlRuntimeSDL, Dir: f.sdlModule(), Main: true}, sdlRuntimeModule{Path: sdlRuntimePath, Version: sdlRuntimeVersion, Dir: f.client}
}

// newLaneFixture uses the real checkout and its history. Only the Go client is a double.
func newLaneFixture(t *testing.T) laneFixture {
	t.Helper()
	checkout, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	f := laneFixture{dir: checkout, scratch: t.TempDir(), client: t.TempDir()}
	write(t, f.client, "go", laneGoClient)
	root, err := os.OpenRoot(f.client)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	if err := root.Chmod("go", 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", f.client+":/usr/bin:/bin")

	write(t, f.client, "source/runtime/control/testdata/case.json", "{}\n")
	f.record(t, "download", f.download(filepath.Join(f.client, "source"), sdlRuntimeCommit))
	sdl, runtime := f.modules()
	f.record(t, "modules", sdl, runtime)
	f.record(t, "packages", sdlRuntimePackage{ImportPath: sdlRuntimeSDL + "/sdl", Dir: filepath.Join(sdl.Dir, "sdl"), Module: &sdl})
	for _, target := range sdlRuntimeTargets() {
		f.recordEvents(t, target, "pass")
	}
	return f
}

func requireLanePassed(t *testing.T, got report, steps int) {
	t.Helper()
	if got.ExitCode != 0 || len(got.Stages) != steps {
		t.Fatalf("a complete lane was refused: %+v", got)
	}
}

func TestSDLRuntimeLaneRunsEachStep(t *testing.T) {
	f := newLaneFixture(t)
	lane := &sdlRuntimeRun{runner: f.runner}
	got := collect(t.Context(), laneSDLRuntime, inOrder(lane.steps()))
	requireLanePassed(t, got, 8)
	if pair := got.Stages[2].Pair; pair == nil || !objectID(pair.SourceSHA) || len(pair.Modules) != 2 {
		t.Fatalf("the lane did not identify its pair: %+v", pair)
	}
	if tests := got.Stages[6].Tests; len(tests) != 6 {
		t.Fatalf("the lane did not report each runtime test: %v", tests)
	}
	if _, err := os.Stat(filepath.Join(lane.private, "implementations/go/runtime/control/testdata/case.json")); err != nil {
		t.Fatalf("a runtime fixture was not copied: %v", err)
	}
	t.Run("staging", func(t *testing.T) { testStagingLane(t, f) })
	t.Run("refusals", func(t *testing.T) { testLaneRefusals(t, f, lane) })
}

// testLaneRefusals continues from a lane that passed, so each case has one cause.
func testLaneRefusals(t *testing.T, f laneFixture, lane *sdlRuntimeRun) {
	t.Helper()
	sdl, runtime := f.modules()
	replaced := runtime
	replaced.Replace = &sdlRuntimeModule{Path: "example.org/foreign"}
	target := sdlRuntimeTargets()[1]
	for _, test := range []struct {
		name   string
		run    func(context.Context) stageResult
		file   string
		change func()
	}{
		{"foreign commit", lane.pin, "download", func() { f.record(t, "download", f.download(f.client, strings.Repeat("0", 40))) }},
		{"malformed download", lane.pin, "download", func() { write(t, f.client, "download", "{") }},
		{"replacement", lane.resolution, "modules", func() { f.record(t, "modules", sdl, replaced) }},
		{"module selection failure", lane.resolution, "fail-modules", func() { write(t, f.client, "fail-modules", "") }},
		{"package selection failure", lane.resolution, "fail-packages", func() { write(t, f.client, "fail-packages", "") }},
		{"modified cache", lane.verifyCache, "fail-verify", func() { write(t, f.client, "fail-verify", "") }},
		{"compile failure", lane.compile, "fail-compile", func() { write(t, f.client, "fail-compile", "") }},
		{"skipped runtime test", lane.tests, "events-control", func() { f.recordEvents(t, target, "skip") }},
		{"runtime test process failure", lane.tests, "fail-events-control", func() { write(t, f.client, "fail-events-control", "") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			restore := keepLaneFile(t, f.client, test.file)
			test.change()
			if result := test.run(t.Context()); result.ExitCode == 0 {
				t.Fatal("the lane admitted the change")
			}
			restore()
			if result := test.run(t.Context()); result.ExitCode != 0 {
				t.Fatalf("the restored input was refused: %+v", result)
			}
		})
	}
	write(t, f.sdlModule(), "added.go", "package added\n")
	if result := lane.unchanged(t.Context()); result.ExitCode == 0 {
		t.Fatal("a changed SDL source was admitted")
	}
}

// keepLaneFile returns a function that restores a recorded file or its absence.
func keepLaneFile(t *testing.T, dir, name string) func() {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	data, readErr := root.ReadFile(name)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	return func() {
		if readErr != nil {
			err = root.Remove(name)
		} else {
			err = root.WriteFile(name, data, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestSDLRuntimeLaneRequiresTheFixtureHistory(t *testing.T) {
	root := t.TempDir()
	git(t, root, "init", "-q")
	lane := &sdlRuntimeRun{dir: root, scratch: t.TempDir()}
	if lane.fixtures(t.Context()).ExitCode == 0 || lane.stage(t.Context()).ExitCode == 0 {
		t.Fatal("a repository without the reviewed history was admitted")
	}
}

// testStagingLane uses the source that the runtime lane staged with the same first step.
func testStagingLane(t *testing.T, f laneFixture) {
	t.Helper()
	write(t, f.client, "dependencies", sdlRuntimeSDL+"\nexample.org/dependency\n")
	steps := f.sdlStagingSteps()[1:]
	requireLanePassed(t, collect(t.Context(), laneSDLStaging, steps), 3)
	for _, inventory := range []string{"", sdlRuntimeSDL + "\n" + sdlRuntimePath + "\n", "go.temporal.io/sdk\n"} {
		write(t, f.client, "dependencies", inventory)
		if f.checkSDLDependencies(t.Context()).ExitCode == 0 {
			t.Errorf("dependency inventory %q was admitted", inventory)
		}
	}
	for _, operation := range []string{"dependencies", "build", "vet"} {
		write(t, f.client, "fail-"+operation, "")
		i := slices.IndexFunc(steps, func(s step) bool { return s.name == operation })
		if steps[i].run(t.Context()).ExitCode == 0 {
			t.Errorf("a failed %s step was admitted", operation)
		}
	}
}
