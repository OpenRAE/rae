package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

const bundleMount = "/bundle"

func equalCaptureJSON(left, right any) bool {
	leftJSON, leftErr := canonical(left, false)
	rightJSON, rightErr := canonical(right, false)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

func (s evidenceStore) checkObservation(run document, template string, manifest, state document, snapshot, analysis []byte) error {
	if !hasKeys(run, "version", "family", "producer_sha256", "collected_at", "source_state_sha256", "source_inventory_sha256",
		"template_path", "template_sha256", "snapshot_sha256", "analysis_sha256", "artifacts", "replay") ||
		run["version"] != json.Number("1") || run["family"] != s.family.name ||
		run["source_inventory_sha256"] != manifest["source_inventory"] ||
		!digestPattern.MatchString(text(run["producer_sha256"])) || run["template_path"] != template {
		return refusal("Go observation run identity is invalid")
	}
	stateBytes, err := canonical(state, false)
	if err != nil || run["source_state_sha256"] != digest(stateBytes) ||
		run["snapshot_sha256"] != digest(snapshot) || run["analysis_sha256"] != digest(analysis) ||
		!equalCaptureJSON(run["artifacts"], manifest["artifacts"]) ||
		!validReplayReport(object(run["replay"])) {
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
	if reference, found := analysis["snapshot_path"]; found {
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
	actual, err := s.invokeInstrument(ctx, record.path, mode, opts)
	if err != nil {
		return nil, err
	}
	if !equalCaptureJSON(actual, expected) {
		return nil, refusal("research replay changed the recorded case results or findings")
	}
	return actual, nil
}

func (s evidenceStore) expectedReplay(ctx context.Context, record captureRecord, opts captureOptions, mode string) (document, error) {
	rawSnapshot, err := s.pinned(record.manifest, "snapshot")
	if err != nil {
		return nil, err
	}
	snapshot, err := decodeDocument(rawSnapshot, documentLimit)
	if err != nil {
		return nil, err
	}
	state := object(snapshot["source_state"])
	if state["profile"] != goProfile {
		if mode == "source-bound" {
			return nil, refusal("source-bound replay requires a Go capture")
		}
		return legacyReplay(s.family, snapshot)
	}
	analysis, err := s.pinned(record.manifest, "analysis")
	if err != nil {
		return nil, err
	}
	run, rawRun, err := s.json(path.Join(path.Dir(record.path), runFile), documentLimit)
	if err != nil || digest(rawRun) != record.manifest["observation_run"] || run["producer_sha256"] != opts.instrumentSHA {
		return nil, refusal("Go observation does not bind the selected replay instrument")
	}
	if observationErr := s.checkObservation(run, text(run["template_path"]), record.manifest, state, rawSnapshot, analysis); observationErr != nil {
		return nil, observationErr
	}
	if record.manifest["source_inventory"] != opts.sourceInventorySHA {
		return nil, refusal("Go capture requires the approved source inventory and digest")
	}
	inventory, _, err := s.readSourceInventory(path.Join(path.Dir(record.path), sourceInventoryFile), opts.sourceInventorySHA)
	if err != nil {
		return nil, err
	}
	if err := s.checkSourceInventory(ctx, inventory, state, opts.instrumentSHA, opts.moduleCache, mode == "source-bound"); err != nil {
		return nil, err
	}
	return object(run["replay"]), nil
}

func validReplayReport(report document) bool {
	if !hasKeys(report, "version", "cases", "findings") || report["version"] != json.Number("1") {
		return false
	}
	cases := object(report["cases"])
	if len(cases) == 0 {
		return false
	}
	for id, item := range cases {
		row := object(item)
		if id == "" || !hasKeys(row, "verdict", "measures", "claim_scope") ||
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
		if !hasKeys(row, "rule_id", "path", "message") || text(row["rule_id"]) == "" || text(row["message"]) == "" {
			return false
		}
	}
	return true
}

func legacyReplay(family family, snapshot document) (document, error) {
	cases := document{}
	var err error
	if family.name == "formal-semantic-validation" {
		err = legacyFormalCases(cases, snapshot)
	} else {
		err = legacyCoverageCases(cases, snapshot)
	}
	if err != nil {
		return nil, err
	}
	report := document{"version": json.Number("1"), "findings": []any{}, "cases": cases}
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

func admitLegacyFormalCase(cases document, row document) error {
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
	cases[id] = document{"verdict": verdict, "measures": measures, "claim_scope": scope}
	return nil
}

func (s evidenceStore) invokeInstrument(ctx context.Context, manifest, mode string, opts captureOptions) (document, error) {
	stage, err := os.MkdirTemp("", "raes-research-replay-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	producer, err := stageInstrument(stage, opts.instrument, opts.instrumentSHA)
	if err != nil {
		return nil, err
	}
	request, err := canonical(document{"version": 1, "family": s.family.name, "mode": mode, "bundle_root": bundleMount,
		"manifest_path": manifest, "source_roots": document{referenceRepo: bundleMount}}, false)
	if err != nil || len(request) > documentLimit {
		return nil, refusal("research replay request exceeds the verification bound")
	}
	child, err := runInstrument(ctx, replaySandbox(s.root, producer), request)
	if err != nil {
		return nil, err
	}
	report, err := decodeDocument(child, documentLimit)
	if err != nil || !validReplayReport(report) {
		return nil, refusal("research replay instrument returned an invalid result")
	}
	return report, nil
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

func replaySandbox(root, executable string) []string {
	args := []string{"--unshare-net", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--die-with-parent",
		"--new-session", "--clearenv", "--ro-bind", root, bundleMount, "--ro-bind", executable, "/instrument"}
	for _, directory := range []string{"/usr", "/bin", "/lib", "/lib64", "/etc/ld.so.cache"} {
		if _, err := os.Stat(directory); err == nil {
			args = append(args, "--ro-bind", directory, directory)
		}
	}
	return append(args, "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp", "--chdir", bundleMount,
		"--setenv", "LANG", "C.UTF-8", "--setenv", "HOME", "/tmp", "--setenv", "PATH", "/usr/bin", "/instrument")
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
	limited, cancel := context.WithTimeout(ctx, 600*time.Second)
	defer cancel()
	cmd := exec.CommandContext(limited, "/usr/bin/bwrap", args...) // #nosec G204 -- Fixed sandbox executable with a bound checkout and verified instrument.
	cmd.Env = []string{}
	cmd.Stdin = bytes.NewReader(request)
	output, diagnostic := limitedOutput{limit: documentLimit}, limitedOutput{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = &output, &diagnostic
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return nil, refusal("research replay instrument failed, timed out, or exceeded its output bound")
	}
	return output.data.Bytes(), nil
}
