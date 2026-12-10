package install

import (
	"bytes"
	"context"
	"encoding/gob"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/OpenRAE/rae/implementations/go/base/clock"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const (
	qualificationOutput = "RAES_GO_QUALIFICATION_OUTPUT"
	workerRoot          = "RAES_GO_INSTALL_WORKER_ROOT"
	workerFixture       = "RAES_GO_INSTALL_WORKER_FIXTURE"
	workerBarrier       = "RAES_GO_INSTALL_WORKER_BARRIER"
	workerCount         = "RAES_GO_INSTALL_WORKER_FETCH"
	workerCrash         = "RAES_GO_INSTALL_WORKER_CRASH"
	workerHold          = "RAES_GO_INSTALL_WORKER_HOLD"
	workerNetwork       = "RAES_GO_INSTALL_WORKER_NETWORK"
	coldProcesses       = 32
	warmClients         = 100
)

type qualificationFixture struct {
	Tree       bool                      `json:"tree"`
	Raw        []byte                    `json:"raw"`
	Installed  []governance.LockedObject `json:"installed"`
	Descriptor *governance.LockedTree    `json:"descriptor"`
}

func newQualificationFixture(t *testing.T, tree bool) qualificationFixture {
	t.Helper()
	if tree {
		fixture := newTreeCase(t)
		return qualificationFixture{Tree: true, Raw: fixture.raw, Installed: fixture.selection.installed, Descriptor: fixture.selection.tree}
	}
	fixture := newToolCase(t)
	return qualificationFixture{Raw: fixture.carrier, Installed: fixture.selection.installed}
}

func (fixture qualificationFixture) selection() fakeSelection {
	return fakeSelection{artifact: "qualification", platform: "linux-x86_64", refs: []string{"artifact-integrity-v1"},
		raw:       []governance.LockedObject{{Path: "qualification.tar.gz", Size: int64(len(fixture.Raw)), SHA256: sum(fixture.Raw)}},
		installed: fixture.Installed, tree: fixture.Descriptor}
}

func (fixture qualificationFixture) ensure(ctx context.Context, root string, acquired func() error) (string, error) {
	selection := fixture.selection()
	if fixture.Tree {
		return Tree(ctx, root, selection, func(_ context.Context, target string) error {
			if err := acquired(); err != nil {
				return err
			}
			return os.WriteFile(target, fixture.Raw, 0o600)
		}, TreeLegacy{})
	}
	return Tool(ctx, root, selection, archive.TarGz, func(context.Context) ([]byte, error) {
		return fixture.Raw, acquired()
	}, "")
}

func (fixture qualificationFixture) installedBytes(installed string) ([]byte, error) {
	if fixture.Tree {
		installed = filepath.Join(installed, fixture.Installed[0].Path)
	}
	return os.ReadFile(installed) // #nosec G304 G703 -- Read the verified test installation.
}

func (fixture qualificationFixture) require(ctx context.Context, root string) (string, error) {
	if fixture.Tree {
		return RequireTree(ctx, root, fixture.selection())
	}
	return fixture.ensure(ctx, root, unexpectedAcquisition)
}

func unexpectedAcquisition() error { return errors.New("warm installation attempted acquisition") }

func noAcquisitionRecord() error { return nil }

func TestLocalInstallationQualification(t *testing.T) {
	qualifyInstallation(t, false)
}

func TestProofInputQualification(t *testing.T) {
	qualifyInstallation(t, true)
}

type qualificationRun struct {
	fixture     qualificationFixture
	fixturePath string
	warmRoot    string
	checkpoints []string
}

func qualifyInstallation(t *testing.T, tree bool) {
	t.Helper()
	output := os.Getenv(qualificationOutput)
	if output == "" {
		t.Skip("run explicitly with " + qualificationOutput)
	}
	fixture := newQualificationFixture(t, tree)
	run := qualificationRun{fixture: fixture, fixturePath: filepath.Join(t.TempDir(), "fixture.gob"),
		warmRoot: privateCheckout(t), checkpoints: qualificationCheckpoints(tree)}
	var fixtureBytes bytes.Buffer
	if err := gob.NewEncoder(&fixtureBytes).Encode(fixture); err != nil {
		t.Fatal(err)
	}
	writeQualificationFile(t, run.fixturePath, fixtureBytes.Bytes())

	cases := run.measureCases(t)
	report := run.report(cases)
	if tree {
		run.proofCases(t, cases, report)
	}
	if t.Failed() {
		return
	}
	payload, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeQualificationFile(t, output, append(payload, '\n'))
}

func qualificationCheckpoints(tree bool) []string {
	points := []string{"staged-written", "staged-durable"}
	if tree {
		points = append([]string{"raw-staged-durable", "raw-published"}, points...)
	}
	if renameNeedsWritableSource {
		points = append(points, "renamed-unsealed")
	}
	return append(points, "published", "parent-durable")
}

func (run qualificationRun) measureCases(t *testing.T) map[string]float64 {
	t.Helper()
	results := map[string]float64{}
	name := func(id string) string {
		if run.fixture.Tree {
			return "T05-" + id
		}
		return id
	}
	for _, spec := range []struct {
		id   string
		test func(*testing.T)
	}{
		{"cold-convergence", run.cold}, {"warm-validation", run.warm}, {"crash-recovery", run.crash},
		{"live-publisher-exclusion", run.liveExclusion}, {"bounded-lock-timeout", run.lockTimeout},
		{"quota-failure-recovery", run.quota},
	} {
		measureQualification(t, results, name(spec.id), spec.test)
	}
	if !run.fixture.Tree {
		measureQualification(t, results, "unsafe-lock-rejection", run.unsafeLock)
	}
	return results
}

func measureQualification(t *testing.T, cases map[string]float64, id string, run func(*testing.T)) {
	t.Helper()
	start := clock.System()
	if t.Run(id, run) {
		cases[id] = time.Since(start).Seconds()
	}
}

func (run qualificationRun) report(cases map[string]float64) map[string]any {
	schema, policy := "issue-1219-local-installation-qualification/v1", toolPolicy
	if run.fixture.Tree {
		schema, policy = "issue-1220-proof-input-qualification/v1", treePolicy
	}
	return map[string]any{"schema": schema, "installation_policy": policy, "platform": runtime.GOOS,
		"machine": runtime.GOARCH, "go": runtime.Version(), "filesystem": "not-classified",
		"cold_processes": coldProcesses, "warm_clients": warmClients, "crash_checkpoints": run.checkpoints,
		"passed_cases": qualificationNames(cases), "elapsed_seconds": cases}
}

func qualificationNames(cases map[string]float64) []string {
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func writeQualificationFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil { // #nosec G703 -- The test caller selects a report or fixture path.
		t.Fatal(err)
	}
}

func (run qualificationRun) worker(ctx context.Context, root string, additional ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInstallationQualificationWorker$") // #nosec G204 G702 -- Re-enter the running qualification test binary.
	cmd.Env = append([]string{workerRoot + "=" + root, workerFixture + "=" + run.fixturePath, "PATH=/usr/bin:/bin"}, additional...)
	return cmd
}

func TestInstallationQualificationWorker(t *testing.T) {
	root, fixturePath := os.Getenv(workerRoot), os.Getenv(workerFixture)
	if root == "" || fixturePath == "" {
		t.Skip("qualification worker")
	}
	probeQualificationNetwork(t)
	fixturePayload, err := os.ReadFile(fixturePath) // #nosec G304 G703 -- The parent test selects the temporary fixture.
	if err != nil {
		t.Fatal(err)
	}
	var fixture qualificationFixture
	if decodeErr := gob.NewDecoder(bytes.NewReader(fixturePayload)).Decode(&fixture); decodeErr != nil { // #nosec G709 -- Only the parent test's private fixture reaches this worker.
		t.Fatal(decodeErr)
	}
	workerPrepare(t)
	installed, err := fixture.ensure(t.Context(), root, workerAcquire)
	if err != nil {
		t.Fatal(err)
	}
	content, err := fixture.installedBytes(installed)
	if err != nil || sum(content) != fixture.Installed[0].SHA256 {
		t.Fatalf("worker observed unverified bytes: %v", err)
	}
	_, _ = fmt.Fprintln(os.Stdout, installed)
}

func workerPrepare(t *testing.T) {
	t.Helper()
	if barrier := os.Getenv(workerBarrier); barrier != "" {
		waitForQualificationFile(t.Context(), t, barrier)
	}
	if point := os.Getenv(workerCrash); point != "" {
		checkpoint = func(current, _ string) {
			if current == point {
				os.Exit(87)
			}
		}
	}
}

func workerAcquire() error {
	if ticket := os.Getenv(workerCount); ticket != "" {
		claim, err := os.OpenFile(ticket, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 G703 -- The parent test sets the ticket path.
		if err != nil {
			return err
		}
		if err := claim.Close(); err != nil {
			return err
		}
	}
	if hold := os.Getenv(workerHold); hold != "" {
		deadline := time.NewTimer(20 * time.Second)
		defer deadline.Stop()
		for {
			if _, err := os.Stat(hold); err == nil { // #nosec G703 -- The parent test sets the release path.
				return nil
			}
			select {
			case <-deadline.C:
				return errors.New("qualification publisher was not released")
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	return nil
}

func waitForQualificationFile(ctx context.Context, t *testing.T, path string) {
	t.Helper()
	bounded, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for {
		if _, err := os.Stat(path); err == nil { // #nosec G703 -- The parent test sets the synchronization path.
			return
		}
		select {
		case <-bounded.Done():
			t.Fatalf("qualification worker did not reach %s", filepath.Base(path))
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (run qualificationRun) cold(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	barrier, ticket := filepath.Join(t.TempDir(), "start"), filepath.Join(t.TempDir(), "acquired")
	results := make(chan string, coldProcesses)
	var workers sync.WaitGroup
	for range coldProcesses {
		workers.Go(func() {
			result, err := run.worker(ctx, run.warmRoot, workerBarrier+"="+barrier, workerCount+"="+ticket).CombinedOutput()
			if err != nil {
				t.Errorf("cold installation worker: %v: %s", err, result)
				return
			}
			results <- string(result)
		})
	}
	writeQualificationFile(t, barrier, nil)
	workers.Wait()
	close(results)
	target, err := run.fixture.require(ctx, run.warmRoot)
	if err != nil {
		t.Fatal(err)
	}
	waitForQualificationFile(ctx, t, ticket)
	for result := range results {
		if !strings.HasPrefix(result, target+"\n") {
			t.Errorf("cold installation worker did not converge: %q", result)
		}
	}
}

func (run qualificationRun) warm(t *testing.T) {
	t.Helper()
	target, err := run.fixture.require(t.Context(), run.warmRoot)
	if err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for range warmClients {
		workers.Go(func() {
			got, err := run.fixture.require(t.Context(), run.warmRoot)
			if err != nil || got != target {
				t.Errorf("warm client diverged: %q, %v", got, err)
			}
		})
	}
	workers.Wait()
}

func (run qualificationRun) crash(t *testing.T) {
	t.Helper()
	for _, point := range run.checkpoints {
		t.Run(point, func(t *testing.T) {
			root := privateCheckout(t)
			bounded, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			result, err := run.worker(bounded, root, workerCrash+"="+point).CombinedOutput()
			exit, ok := errors.AsType[*exec.ExitError](err)
			if !ok || exit.ExitCode() != 87 {
				t.Fatalf("worker did not crash at %s: %v: %s", point, err, result)
			}
			installed, err := run.fixture.ensure(t.Context(), root, noAcquisitionRecord)
			if err != nil {
				t.Fatal(err)
			}
			content, err := run.fixture.installedBytes(installed)
			if err != nil || sum(content) != run.fixture.Installed[0].SHA256 {
				t.Fatalf("recovered installation differs from its pin: %v", err)
			}
		})
	}
}

func (run qualificationRun) liveExclusion(t *testing.T) {
	t.Helper()
	root := privateCheckout(t)
	directory := t.TempDir()
	reached, release := filepath.Join(directory, "acquired"), filepath.Join(directory, "release")
	bounded, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- run.worker(bounded, root, workerCount+"="+reached, workerHold+"="+release).Run() }()
	waitForQualificationFile(bounded, t, reached)
	competitor := run.worker(bounded, root, workerCount+"="+reached)
	if err := competitor.Start(); err != nil {
		t.Fatal(err)
	}
	other := make(chan error, 1)
	go func() { other <- competitor.Wait() }()
	select {
	case err := <-other:
		t.Fatalf("competing publisher escaped the live lock: %v", err)
	case <-time.After(150 * time.Millisecond):
	}
	writeQualificationFile(t, release, nil)
	if err := errors.Join(<-finished, <-other); err != nil {
		t.Fatal(err)
	}
}

func (run qualificationRun) lockTimeout(t *testing.T) {
	t.Helper()
	root := privateCheckout(t)
	layout := run.layout(t, root)
	timeout := &toolLockTimeout
	if run.fixture.Tree {
		timeout = &treeLockTimeout
	}
	previous := *timeout
	*timeout = 100 * time.Millisecond
	defer func() { *timeout = previous }()
	err := withLock(layout.identityLock, 5*time.Second, func() error {
		_, err := run.fixture.ensure(t.Context(), root, unexpectedAcquisition)
		return err
	})
	if !errors.Is(err, errLockTimeout) {
		t.Fatalf("competing installation did not hit the lock bound: %v", err)
	}
}

func (run qualificationRun) layout(t *testing.T, root string) toolLayout {
	t.Helper()
	var layout toolLayout
	err := guarded(t.Context(), root, func(installRoot string) error {
		selection := run.fixture.selection()
		if run.fixture.Tree {
			plan, err := planTree(installRoot, selection)
			if err == nil {
				layout, err = plan.prepareLayout(t.Context(), installRoot)
			}
			return err
		}
		target, err := toolTarget(installRoot, selection)
		if err == nil {
			layout, err = prepareToolLayout(t.Context(), installRoot, selection, target)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return layout
}

func (run qualificationRun) quota(t *testing.T) {
	t.Helper()
	root := privateCheckout(t)
	layout := run.layout(t, root)
	staged := ""
	err := func() error {
		previous := stageFileWriter
		defer func() { stageFileWriter = previous }()
		stageFileWriter = func(file *os.File) io.Writer {
			staged = file.Name()
			return quotaStageWriter{file: file}
		}
		_, err := run.fixture.ensure(t.Context(), root, noAcquisitionRecord)
		return err
	}()
	if !errors.Is(err, errStorage) {
		t.Fatalf("quota failure classification: %v", err)
	}
	parent := filepath.Dir(layout.target)
	rel, err := filepath.Rel(parent, staged)
	if err != nil || !strings.HasPrefix(rel, ".stage-"+filepath.Base(layout.target)+"-") {
		t.Fatalf("quota failure did not reach a private staged write: %q: %v", staged, err)
	}
	leftovers, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range leftovers {
		if strings.HasPrefix(entry.Name(), ".stage-") {
			t.Fatalf("quota failure left staging data: %s", entry.Name())
		}
	}
	if present(layout.target) {
		t.Fatal("quota failure exposed an installed target")
	}
	installed, err := run.fixture.ensure(t.Context(), root, noAcquisitionRecord)
	if err != nil {
		t.Fatal(err)
	}
	data, err := run.fixture.installedBytes(installed)
	if err != nil || sum(data) != executableEntry(run.fixture.selection()).SHA256 {
		t.Fatalf("quota recovery did not install the pinned bytes: %v", err)
	}
}

type quotaStageWriter struct{ file *os.File }

func (w quotaStageWriter) Write(data []byte) (int, error) {
	written, err := w.file.Write(data[:min(len(data), 1)])
	if err != nil {
		return written, err
	}
	return written, unix.ENOSPC
}

func (run qualificationRun) unsafeLock(t *testing.T) {
	t.Helper()
	root := privateCheckout(t)
	layout := run.layout(t, root)
	target := filepath.Join(t.TempDir(), "target")
	writeQualificationFile(t, target, []byte("unchanged"))
	if err := os.Symlink(target, layout.identityLock); err != nil {
		t.Fatal(err)
	}
	if _, err := run.fixture.ensure(t.Context(), root, unexpectedAcquisition); !errors.Is(err, errUnsafeLock) {
		t.Fatalf("unsafe lock was not refused: %v", err)
	}
	data, err := os.ReadFile(target) // #nosec G304 -- The parent created this temporary test file.
	if err != nil || string(data) != "unchanged" {
		t.Fatal("a hostile lock changed its target")
	}
}
