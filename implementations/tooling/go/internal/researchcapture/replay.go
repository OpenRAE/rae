package researchcapture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

const bundleMount = "/bundle"
const validationPassed = "passed"
const readOnlyBindFlag = "--ro-bind"
const setEnvFlag = "--setenv"

func equalCaptureJSON(left, right any) bool {
	leftJSON, leftErr := canonical(left, false)
	rightJSON, rightErr := canonical(right, false)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func (s evidenceStore) checkObservation(run document, template string, manifest, state document, snapshot, analysis []byte) error {
	if !hasKeys(run, versionField, crossingCaptureTextFamily, crossingCaptureTextProducerSHA256, "collected_at", crossingCaptureTextSourceStateSHA256, crossingCaptureTextSourceInventorySHA256,
		templatePathField, "template_sha256", crossingCaptureTextSnapshotSHA256, crossingCaptureTextAnalysisSHA256, crossingCaptureTextArtifacts, replayCommand) ||
		run[versionField] != json.Number("1") || run[crossingCaptureTextFamily] != s.family.name ||
		run[crossingCaptureTextSourceInventorySHA256] != manifest[crossingCaptureTextSourceInventory] ||
		!digestPattern.MatchString(text(run[crossingCaptureTextProducerSHA256])) || run[templatePathField] != template {
		return refusal("Go observation run identity is invalid")
	}
	stateBytes, err := canonical(state, false)
	if err != nil || run[crossingCaptureTextSourceStateSHA256] != digest(stateBytes) ||
		run[crossingCaptureTextSnapshotSHA256] != digest(snapshot) || run[crossingCaptureTextAnalysisSHA256] != digest(analysis) ||
		!equalCaptureJSON(run[crossingCaptureTextArtifacts], manifest[crossingCaptureTextArtifacts]) ||
		!validReplayReport(object(run[replayCommand])) {
		return refusal("Go observation run pins differ from the prepared capture")
	}
	snapshotDoc, err := decodeDocument(snapshot, documentLimit)
	if err != nil || text(run["collected_at"]) != text(snapshotDoc["captured_at"]) {
		return refusal("Go observation time does not match the snapshot")
	}
	if _, dateErr := captureDate(text(run["collected_at"]), s.now()); dateErr != nil {
		return dateErr
	}
	analysisDoc, err := decodeDocument(analysis, documentLimit)
	if err != nil || referencesPreparedSnapshot(analysisDoc) {
		return refusal("Go observation analysis must use the immutable snapshot reference")
	}
	return s.checkDigest(template, text(run["template_sha256"]))
}

func referencesPreparedSnapshot(analysis document) bool {
	if reference, found := analysis[crossingCaptureTextSnapshotPath]; found {
		return reference != snapshotReference
	}
	for _, value := range values(object(analysis["claim"])["evidence_artifacts"]) {
		name := text(value)
		if name != snapshotReference && strings.HasSuffix(path.Base(name), snapshotFile) {
			return true
		}
	}
	return false
}

func (s evidenceStore) replay(ctx context.Context, index *evidenceInventory, opts captureOptions, out io.Writer) error {
	profile, err := sourceProfile(opts.sourceProfile)
	if err != nil {
		return err
	}
	record, err := s.selectCapture(ctx, index, profile, opts.sourceInventorySHA, false)
	if err != nil {
		return err
	}
	result, err := s.replayRecord(ctx, record, opts, "recorded")
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(result)
}

func (s evidenceStore) replayRecord(ctx context.Context, record captureRecord, opts captureOptions, mode string) (document, error) {
	if opts.instrument == "" || !digestPattern.MatchString(opts.instrumentSHA) {
		return nil, refusal("replay requires an approved local instrument and digest")
	}
	expected, err := s.expectedReplay(ctx, record, opts, mode)
	if err != nil {
		return nil, err
	}
	return s.compareReplay(ctx, record, opts, mode, nil, expected)
}

func (s evidenceStore) compareReplay(ctx context.Context, record captureRecord, opts captureOptions, mode string, prepared map[string][]byte, expected document) (document, error) {
	actual, err := s.invokeInstrument(ctx, record, mode, opts, prepared)
	if err != nil {
		return nil, err
	}
	if !equalCaptureJSON(actual, expected) {
		return nil, refusal("research replay changed the recorded case results or findings")
	}
	return actual, nil
}

func (s evidenceStore) expectedReplay(ctx context.Context, record captureRecord, opts captureOptions, mode string) (document, error) {
	rawSnapshot, err := s.pinned(record.manifest, snapshotLabel)
	if err != nil {
		return nil, err
	}
	snapshot, err := decodeDocument(rawSnapshot, documentLimit)
	if err != nil {
		return nil, err
	}
	state := object(snapshot[crossingCaptureTextSourceState])
	if state[profileField] != goProfile {
		if mode == "source-bound" {
			return nil, refusal("source-bound replay requires a Go capture")
		}
		return legacyReplay(s.family, snapshot)
	}
	analysis, err := s.pinned(record.manifest, analysisLabel)
	if err != nil {
		return nil, err
	}
	run, rawRun, err := s.json(path.Join(path.Dir(record.path), runFile), documentLimit)
	if err != nil || digest(rawRun) != record.manifest[crossingCaptureTextObservationRun] || run[crossingCaptureTextProducerSHA256] != opts.instrumentSHA {
		return nil, refusal("Go observation does not bind the selected replay instrument")
	}
	if observationErr := s.checkObservation(run, text(run[templatePathField]), record.manifest, state, rawSnapshot, analysis); observationErr != nil {
		return nil, observationErr
	}
	if record.manifest[crossingCaptureTextSourceInventory] != opts.sourceInventorySHA {
		return nil, refusal("Go capture requires the approved source inventory and digest")
	}
	inventory, _, err := s.readSourceInventory(path.Join(path.Dir(record.path), sourceInventoryFile), opts.sourceInventorySHA)
	if err != nil {
		return nil, err
	}
	if err := s.checkSourceInventory(ctx, inventory, state, opts.instrumentSHA, opts.moduleCache, mode == "source-bound"); err != nil {
		return nil, err
	}
	return object(run[replayCommand]), nil
}

func validReplayReport(report document) bool {
	if !hasKeys(report, versionField, "cases", "findings") || report[versionField] != json.Number("1") {
		return false
	}
	cases := object(report["cases"])
	if len(cases) == 0 {
		return false
	}
	for id, item := range cases {
		row := object(item)
		if id == "" || !hasKeys(row, "verdict", "validation", "measures", "claim_scope") ||
			(row["validation"] != validationPassed && row["validation"] != "failed") ||
			text(row["verdict"]) == "" || text(row["claim_scope"]) == "" || object(row["measures"]) == nil {
			return false
		}
	}
	findings, ok := report["findings"].([]any)
	if !ok {
		return false
	}
	for _, finding := range findings {
		row := object(finding)
		if !hasKeys(row, "rule_id", pathField, "message") || text(row["rule_id"]) == "" || text(row["message"]) == "" {
			return false
		}
	}
	return true
}

func legacyReplay(family family, snapshot document) (document, error) {
	cases := document{}
	var err error
	if family.name == formalFamily {
		err = legacyFormalCases(cases, snapshot)
	} else {
		err = legacyCoverageCases(cases, snapshot)
	}
	if err != nil {
		return nil, err
	}
	report := document{versionField: json.Number("1"), "findings": []any{}, "cases": cases}
	if !validReplayReport(report) {
		return nil, refusal("recorded research case results are invalid")
	}
	return report, nil
}

func legacyFormalCases(cases, snapshot document) error {
	for _, raw := range values(snapshot["observations"]) {
		if err := admitLegacyFormalCase(cases, object(raw)); err != nil {
			return err
		}
	}
	for _, raw := range values(snapshot["participant_observations"]) {
		row := object(raw)
		if err := addLegacyCase(cases, text(row["obligation_id"]), text(row["positive_outcome"]), "participant-obligation",
			document{"negative_outcome": row["negative_outcome"]}); err != nil {
			return err
		}
	}
	return nil
}

func legacyCoverageCases(cases, snapshot document) error {
	for _, raw := range values(snapshot["concept_results"]) {
		row := object(raw)
		if err := addLegacyCase(cases, text(row["concept_id"]), text(row["classification"]), "concept-coverage",
			document{"completeness_disposition": row["completeness_disposition"], "stage_results": row["stage_results"]}); err != nil {
			return err
		}
	}
	return nil
}

func admitLegacyFormalCase(cases, row document) error {
	if row["replayable"] != true {
		return nil
	}
	measures := document{"result_digest": row["result_digest"], "diagnostic_kind": row["diagnostic_kind"],
		"evidence_digest": row["evidence_digest"], "evidence_profile": row["evidence_profile"]}
	return addLegacyCase(cases, text(row["case_id"]), text(row["actual_outcome"]), "formal-semantic-case", measures)
}

func addLegacyCase(cases document, id, verdict, scope string, measures document) error {
	if id == "" || cases[id] != nil || verdict == "" {
		return refusal("recorded research cases have invalid or duplicate results")
	}
	cases[id] = document{"verdict": verdict, "validation": validationPassed, "measures": measures, "claim_scope": scope}
	return nil
}

func (s evidenceStore) invokeInstrument(ctx context.Context, record captureRecord, mode string, opts captureOptions, prepared map[string][]byte) (document, error) {
	report, err := s.invokeInstrumentPayload(ctx, record, mode, opts, prepared)
	if err != nil {
		return nil, err
	}
	if !validReplayReport(report) {
		return nil, refusal("research replay instrument returned an invalid result")
	}
	return report, nil
}
func (s evidenceStore) invokeInstrumentPayload(ctx context.Context, record captureRecord, mode string, opts captureOptions, prepared map[string][]byte) (document, error) {
	stage, err := os.MkdirTemp("", "raes-research-replay-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	producer, err := stageInstrument(stage, opts.instrument, opts.instrumentSHA)
	if err != nil {
		return nil, err
	}
	tools, toolMounts, err := stageReplayTools(stage, opts)
	if err != nil {
		return nil, err
	}
	bundle := filepath.Join(stage, "bundle")
	inputs, err := s.replayInputPins(opts)
	if err != nil {
		return nil, err
	}
	if stageErr := s.stageReplayBundle(ctx, bundle, record, prepared, inputs); stageErr != nil {
		return nil, stageErr
	}
	envelope := document{versionField: 1, crossingCaptureTextFamily: s.family.name, "mode": mode, "bundle_root": bundleMount,
		"manifest_path": record.path, "source_roots": document{referenceRepo: bundleMount}}
	if len(tools) != 0 {
		envelope[versionField], envelope["tools"] = 2, tools
	}
	request, err := canonical(envelope, false)
	if err != nil || len(request) > documentLimit {
		return nil, refusal("research replay request exceeds the verification bound")
	}
	if s.family.name == crossingFamily {
		proofMounts, mountErr := crossingProofMounts(bundle, opts)
		if mountErr != nil {
			return nil, mountErr
		}
		toolMounts = append(toolMounts, proofMounts...)
	}
	return s.runReplayInstrument(ctx, replaySandbox(bundle, producer, toolMounts...), request)
}

func (s evidenceStore) runReplayInstrument(ctx context.Context, command []string, request []byte) (document, error) {
	var err error
	var child []byte
	if s.family.name == crossingFamily {
		child, err = runInstrumentBounded(ctx, command, request, 2400, crossingTransportLimit)
	} else {
		child, err = runInstrument(ctx, command, request)
	}
	if err != nil {
		return nil, err
	}
	limit := documentLimit
	if s.family.name == crossingFamily {
		limit = crossingTransportLimit
	}
	report, err := decodeDocument(child, limit)
	if err != nil {
		return nil, refusal("research replay instrument returned an invalid result")
	}
	return report, nil
}

func (s evidenceStore) replaySourcePins(record captureRecord, prepared map[string][]byte) (document, map[string]string, error) {
	load := s.captureFileReader(prepared)
	snapshot, err := loadPinnedJSON(load, text(record.manifest[crossingCaptureTextSnapshotPath]), text(record.manifest[crossingCaptureTextSnapshotSHA256]))
	if err != nil {
		return nil, nil, err
	}
	state := object(snapshot[crossingCaptureTextSourceState])
	if state[profileField] != goProfile {
		return state, nil, nil
	}
	name := path.Join(path.Dir(record.path), sourceInventoryFile)
	inventory, err := loadPinnedJSON(load, name, text(record.manifest[crossingCaptureTextSourceInventory]))
	if err != nil {
		return nil, nil, err
	}
	pins := make(map[string]string)
	for _, raw := range values(inventory["project_files"]) {
		row := object(raw)
		name := text(row[pathField])
		if !approvedSource(name) {
			return nil, nil, refusal("replay source path is outside the approved source directories")
		}
		pins[name] = text(row[sha256Field])
	}
	return state, pins, nil
}

func loadPinnedJSON(load func(string) ([]byte, error), name, sha string) (document, error) {
	data, err := load(name)
	if err != nil || digest(data) != sha {
		return nil, refusal("capture document pin is stale or unsafe")
	}
	return decodeDocument(data, documentLimit)
}

func (s evidenceStore) stageReplayBundle(ctx context.Context, destination string, record captureRecord, prepared map[string][]byte, inputs ...map[string]string) error {
	pins, err := s.evidencePins(record)
	if err != nil {
		return err
	}
	state, sourcePins, err := s.replaySourcePins(record, prepared)
	if err != nil {
		return err
	}
	maps.Copy(pins, sourcePins)
	for _, additional := range inputs {
		for name, sha := range additional {
			if prior, exists := pins[name]; exists && prior != sha {
				return refusal("replay input conflicts with an evidence or source pin")
			}
			pins[name] = sha
		}
	}
	if mkdirErr := os.Mkdir(destination, 0o700); mkdirErr != nil {
		return mkdirErr
	}
	bundle, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer func() { _ = bundle.Close() }()
	load := s.captureFileReader(prepared)
	_, err = copyPinnedFiles(bundle, pins, func(name string) ([]byte, error) {
		if _, source := sourcePins[name]; source {
			return s.goSourceBytes(ctx, state, name, false)
		}
		return load(name)
	})
	return err
}

func stageInstrument(stage, executable, expected string) (string, error) {
	if !filepath.IsAbs(executable) || !safePath(strings.TrimPrefix(executable, "/")) {
		return "", refusal("research replay instrument path is unsafe")
	}
	input, err := os.OpenFile(executable, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- An explicit approved local executable is opened and its exact bytes are hashed.
	if err != nil {
		return "", refusal("the approved research instrument is unavailable")
	}
	defer func() { _ = input.Close() }()
	info, err := input.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 || info.Size() > sourceLimit {
		return "", refusal("the approved research instrument is unavailable or oversized")
	}
	data, err := io.ReadAll(io.LimitReader(input, sourceLimit+1))
	if err != nil || len(data) > sourceLimit || digest(data) != expected {
		return "", refusal("research replay instrument digest differs from the approved identity")
	}
	name := filepath.Join(stage, "producer")
	return name, os.WriteFile(name, data, 0o500) // #nosec G306 -- The private, digest-verified executable needs owner execute permission.
}

func replaySandbox(root, executable string, toolMounts ...string) []string {
	args := []string{"--unshare-net", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--die-with-parent",
		"--new-session", "--clearenv", readOnlyBindFlag, root, bundleMount, readOnlyBindFlag, executable, "/instrument"}
	args = append(args, toolMounts...)
	for _, directory := range []string{"/usr", "/bin", "/lib", "/lib64", "/etc/ld.so.cache"} {
		if _, err := os.Stat(directory); err == nil {
			args = append(args, readOnlyBindFlag, directory, directory)
		}
	}
	args = append(args, "--dev", "/dev", "--proc", "/proc")
	if len(toolMounts) > 0 {
		args = append(args, "--size", "134217728", "--tmpfs", "/tmp")
	} else {
		args = append(args, "--dir", "/tmp")
	}
	return append(args, "--remount-ro", "/", "--chdir", bundleMount,
		setEnvFlag, "LANG", "C.UTF-8", setEnvFlag, "HOME", "/tmp", setEnvFlag, "PATH", "/usr/bin", "/instrument")
}

type limitedOutput struct {
	data  bytes.Buffer
	limit int
}

func (w *limitedOutput) Write(value []byte) (int, error) {
	if len(value) > w.limit-w.data.Len() {
		return 0, errors.New("research replay output exceeded the verification bound")
	}
	return w.data.Write(value)
}

func runInstrument(ctx context.Context, args []string, request []byte) ([]byte, error) {
	return runInstrumentBounded(ctx, args, request, 600, documentLimit)
}
func runInstrumentBounded(ctx context.Context, args []string, request []byte, seconds, outputLimit int) ([]byte, error) {
	limited, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	limits := []string{"--as=4294967296", fmt.Sprintf("--cpu=%d", seconds), "--nproc=4096", "--nofile=256", "--fsize=67108864", "--core=0", "--", "/usr/bin/bwrap"}
	cmd := exec.CommandContext(limited, "/usr/bin/prlimit", append(limits, args...)...) // #nosec G204 -- Fixed sandbox and resource limits with a staged bundle and instrument.
	cmd.Env = []string{}
	cmd.Stdin = bytes.NewReader(request)
	output, diagnostic := limitedOutput{limit: outputLimit}, limitedOutput{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = &output, &diagnostic
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return nil, instrumentFailure(diagnostic.data.String())
	}
	return output.data.Bytes(), nil
}

func instrumentFailure(diagnostic string) error {
	const prefix = "researchcheck: capture replay failed: "
	if strings.HasPrefix(diagnostic, prefix) && strings.HasSuffix(diagnostic, "\n") {
		code := strings.TrimSuffix(strings.TrimPrefix(diagnostic, prefix), "\n")
		if candidate := fault.New(fault.Operational, code, nil); !errors.Is(candidate, fault.ErrDefinition) {
			return refusal("research replay instrument failed: " + code)
		}
	}
	return refusal("research replay instrument failed, timed out, or exceeded its output bound")
}
