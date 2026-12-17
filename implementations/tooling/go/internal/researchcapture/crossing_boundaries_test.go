package researchcapture

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCrossingReplayInputsRequireExactApprovedBytes(t *testing.T) {
	root := t.TempDir()
	store := openRetainedStore(t, root, testFormalFamily)
	const name = "implementations/go/internal/runtime/crossingobserve/testdata/observation.json"
	raw := []byte(`{"synthetic":true}`)
	writeCaptureFile(t, root, name, raw)
	opts := crossingOptions{observations: name, observationsSHA: digest(raw)}
	got, err := store.crossingObservationInput(t.Context(), "", "", opts)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatal("approved replay bytes refused", err)
	}
	opts.observationsSHA = strings.Repeat("a", 64)
	if _, err := store.crossingObservationInput(t.Context(), "", "", opts); err == nil {
		t.Fatal("rebound replay bytes admitted")
	}
	writeCaptureFile(t, root, name, []byte("invalid"))
	opts.observationsSHA = digest([]byte("invalid"))
	if _, err := store.crossingObservationInput(t.Context(), "", "", opts); err == nil {
		t.Fatal("malformed replay JSON admitted")
	}
	opts.observations = "implementations/go/missing.json"
	if _, err := store.crossingObservationInput(t.Context(), "", "", opts); err == nil {
		t.Fatal("absent replay bytes admitted")
	}
}

func TestCrossingBuildApprovalsRejectMalformedAndOversizedRecords(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, raw := range []string{"{", "}", `{"RAESProjectPins":{"../outside":"bad"}}`} {
		if crossingClosurePins(t.Context(), []byte(raw), map[string]string{}) == nil {
			t.Fatal("malformed source approval accepted", raw)
		}
	}
	if crossingClosurePins(ctx, []byte(`{}`), map[string]string{}) == nil {
		t.Fatal("cancelled source approval continued")
	}
	if _, err := crossingClosureBuildRecord(ctx, []byte(`{}`), nil); err == nil {
		t.Fatal("cancelled compiler approval continued")
	}
	if _, err := crossingClosureBuildRecord(t.Context(), []byte(`{}`), document{"invalid": make(chan int)}); err == nil {
		t.Fatal("unencodable prior approval accepted")
	}
	for _, raw := range []string{"{", `{"RAESBuildInputs":false}`, `{"RAESBuildInputs":{"compiler":"` + strings.Repeat("x", documentLimit) + `"}}`} {
		if _, err := crossingClosureBuildRecord(t.Context(), []byte(raw), nil); err == nil {
			t.Fatal("invalid compiler approval accepted")
		}
	}
	if _, err := crossingBuildRecordBytes(document{"invalid": make(chan int)}); err == nil {
		t.Fatal("unencodable compiler record accepted")
	}
}

func TestCrossingBuildApprovalFilesRequireCompleteRecords(t *testing.T) {
	pins := map[string]string{}
	for i := 0; i <= sourceCount; i++ {
		pins[fmt.Sprintf("implementations/go/input-%05d.go", i)] = strings.Repeat("a", 64)
	}
	if crossingMergeProjectPins(map[string]string{}, pins) == nil {
		t.Fatal("source-count budget ignored")
	}
	for _, raw := range [][]byte{nil, []byte("{")} {
		file := filepath.Join(t.TempDir(), "closure.json")
		writeCaptureFile(t, filepath.Dir(file), filepath.Base(file), raw)
		opts := captureOptions{buildClosures: map[string]string{file: digest(raw)}}
		if _, err := crossingApprovedBuildRecord(t.Context(), opts); err == nil {
			t.Fatal("missing compiler approval accepted")
		}
		if len(raw) > 0 {
			if _, err := crossingApprovedProjectPins(t.Context(), opts); err == nil {
				t.Fatal("invalid project approval accepted")
			}
		}
	}
	opts := captureOptions{buildClosures: map[string]string{filepath.Join(t.TempDir(), "missing"): strings.Repeat("a", 64)}}
	if _, err := crossingApprovedProjectPins(t.Context(), opts); err == nil {
		t.Fatal("absent source approval accepted")
	}
	if _, err := crossingApprovedBuildRecord(t.Context(), opts); err == nil {
		t.Fatal("absent compiler approval accepted")
	}
}

func TestCrossingExecutableStagingRejectsMissingInputsAndCollisions(t *testing.T) {
	stage := t.TempDir()
	if err := os.Mkdir(filepath.Join(stage, crossingModelRole), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := stageCrossingExecutables(stage, crossingOptions{}); err == nil {
		t.Fatal("existing executable stage reused")
	}
	if _, err := stageCrossingExecutables(t.TempDir(), crossingOptions{model: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("missing executable staged")
	}
	if _, err := crossingBuildIdentities(t.Context(), nil, nil, crossingOptions{}); err == nil {
		t.Fatal("build identity without compiler approval admitted")
	}
	if checkCrossingObservationOptions(crossingOptions{observations: "unbound"}) == nil {
		t.Fatal("observation without native observer admitted")
	}
}

func TestCrossingStagesRejectIncompleteInventoriesAndCollidingOutputs(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	for _, report := range []document{{"version": 2}, {"version": 1, "files": document{}}} {
		if _, err := readCrossingStage(dir, report, 10, 10); err == nil {
			t.Fatal("incomplete stage report accepted")
		}
	}
	report := document{"version": 1, "files": document{"expected": "sha256:" + strings.Repeat("a", 64)}}
	if _, err := readCrossingStage(filepath.Join(dir, "missing"), report, 10, 10); err == nil {
		t.Fatal("absent stage root accepted")
	}
	if checkCrossingStageInventory(root, map[string][]byte{"expected": nil}) == nil {
		t.Fatal("missing output inventory accepted")
	}
	if _, err := crossingStage(t.Context(), dir, "", "", dir, "generate", ""); err == nil {
		t.Fatal("stage output collision accepted")
	}
	if _, err := crossingCoverage(crossingOptions{coverage: "relative"}); err == nil {
		t.Fatal("relative coverage root accepted")
	}
	if _, err := crossingCoverage(crossingOptions{coverage: dir}); err == nil {
		t.Fatal("existing coverage output reused")
	}
	store := openRetainedStore(t, dir, testFormalFamily)
	if err := stageCrossingSource(t.Context(), store, dir, nil); err == nil {
		t.Fatal("existing source staging reused")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	pins := map[string]string{"contracts/missing.json": strings.Repeat("a", 64)}
	if err := stageCrossingSource(ctx, store, filepath.Join(dir, "cancelled"), pins); err == nil {
		t.Fatal("cancelled source staging continued")
	}
	if err := stageCrossingSource(t.Context(), store, filepath.Join(dir, "absent"), pins); err == nil {
		t.Fatal("missing source staged")
	}
	for _, raw := range []string{"invalid", `{}`, `{"equivalent":null,"formula":null}`} {
		if _, err := crossingDecision([]byte(raw)); err == nil {
			t.Fatal("malformed native decision accepted")
		}
	}
}

func TestCrossingExportRejectsUnencodableAndOversizedMetadata(t *testing.T) {
	for _, inventory := range []document{{"invalid": make(chan int)}, {}} {
		opts := crossingOptions{export: filepath.Join(t.TempDir(), "candidate")}
		generation := document{}
		if len(inventory) == 0 {
			generation["oversized"] = strings.Repeat("x", documentLimit)
		}
		if _, err := exportCrossing(t.Context(), opts, crossingCapture{state: document{}, inventory: inventory, generation: generation, admission: document{}}); err == nil {
			t.Fatal("invalid metadata became an immutable candidate")
		}
		if _, err := os.Stat(opts.export); !os.IsNotExist(err) {
			t.Fatal("failed export published a partial candidate", err)
		}
	}
}
