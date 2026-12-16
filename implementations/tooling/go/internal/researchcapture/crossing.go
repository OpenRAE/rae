package researchcapture

import (
	"context"
	"encoding/base64"
	"path"
	"strings"
	"time"
)

const crossingProtocol = "docs/research/participant-crossing/protocols/v1.json"
const crossingTransportLimit = 128 << 20

func (s evidenceStore) prepareCrossing(ctx context.Context, opts captureOptions) (string, error) {
	if opts.outputDir == "" || !safePath(opts.outputDir) || path.Clean(opts.outputDir) != opts.outputDir || len(opts.buildClosures) == 0 || opts.template != "" && opts.template != crossingProtocol {
		return "", usageError("crossing preparation requires a new output directory, pinned build closures, and its fixed protocol")
	}
	protocol, rawProtocol, err := s.json(crossingProtocol, documentLimit)
	if err != nil || protocol["schema_version"] != "participant-crossing-capture-protocol/v1" || protocol[crossingCaptureTextFamily] != crossingFamily {
		return "", refusal("crossing capture protocol is invalid")
	}
	state, inventory, err := s.prepareSourceState(ctx, opts)
	if err != nil {
		return "", err
	}
	stateBytes, inventoryBytes, err := crossingSourceDocuments(state, inventory)
	if err != nil {
		return "", err
	}
	report, artifacts, err := s.collectCrossingPrepared(ctx, opts, state, inventoryBytes, rawProtocol)
	if err != nil {
		return "", err
	}
	pins := document{}
	for name, raw := range artifacts {
		pins[name] = digest(raw)
	}
	at := s.now().UTC().Format(time.RFC3339Nano)
	snapshot, err := canonical(document{profileField: nativeSnapshotProfile, crossingCaptureTextSourceState: state, "captured_at": at, templatePathField: crossingProtocol, templateSHA256Field: digest(rawProtocol), replayCommand: report, "artifact_digests": pins}, true)
	if err != nil {
		return "", err
	}
	reportBytes, err := canonical(report, false)
	if err != nil {
		return "", err
	}
	analysis, err := canonical(document{profileField: nativeAnalysisProfile, crossingCaptureTextSnapshotPath: snapshotReference, templatePathField: crossingProtocol, templateSHA256Field: digest(rawProtocol), "report_sha256": digest(reportBytes)}, true)
	if err != nil {
		return "", err
	}
	rows, err := crossingArtifactRows(pins)
	if err != nil {
		return "", err
	}
	run, err := canonical(document{versionField: 1, crossingCaptureTextFamily: crossingFamily, crossingCaptureTextProducerSHA256: opts.instrumentSHA, "collected_at": at, crossingCaptureTextSourceStateSHA256: digest(stateBytes), crossingCaptureTextSourceInventorySHA256: digest(inventoryBytes), templatePathField: crossingProtocol, templateSHA256Field: digest(rawProtocol), crossingCaptureTextSnapshotSHA256: digest(snapshot), crossingCaptureTextAnalysisSHA256: digest(analysis), crossingCaptureTextArtifacts: rows, replayCommand: report}, true)
	if err != nil {
		return "", err
	}
	files := map[string][]byte{snapshotFile: snapshot, analysisFile: analysis, runFile: run, sourceInventoryFile: inventoryBytes}
	return s.writeCrossingPrepared(ctx, opts, files, artifacts)
}

func crossingCollectedArtifacts(raw any) (map[string][]byte, error) {
	source := object(raw)
	if len(source) == 0 || len(source) > 1024 {
		return nil, refusal("crossing artifact inventory is empty or oversized")
	}
	out := map[string][]byte{}
	total := 0
	groups := map[string]bool{}
	for name, value := range source {
		group, _, ok := strings.Cut(name, "/")
		if !ok || !crossingArtifactPath(name) {
			return nil, refusal("crossing artifact path is invalid")
		}
		encoded, ok := value.(string)
		if !ok || len(encoded) > ((documentLimit+2)/3)*4 {
			return nil, refusal("crossing artifact is invalid or oversized")
		}
		data, err := base64.StdEncoding.Strict().DecodeString(encoded)
		total += len(data)
		if err != nil || len(data) == 0 || len(data) > documentLimit || total > sourceLimit {
			return nil, refusal("crossing artifacts exceed their byte budget")
		}
		out[name] = data
		groups[group] = true
	}
	if len(groups) != 4 {
		return nil, refusal("crossing artifact groups are incomplete")
	}
	return out, nil
}
func crossingArtifactPath(name string) bool {
	if !safePath(name) || path.Clean(name) != name || len(name) > 256 {
		return false
	}
	group, rest, ok := strings.Cut(name, "/")
	if !ok || rest == "" {
		return false
	}
	switch group {
	case "machine", "corpus", "multi", "mapping":
	default:
		return false
	}
	for _, character := range name {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && !strings.ContainsRune("/._-", character) {
			return false
		}
	}
	return true
}
func crossingArtifactRows(pins document) ([]any, error) {
	if len(pins) == 0 || len(pins) > 1024 {
		return nil, refusal("crossing artifact inventory is empty or oversized")
	}
	raw, err := canonical(pins, false)
	if err != nil {
		return nil, err
	}
	identity := digest(raw)
	rows := []any{}
	for _, name := range sortedPaths(pins) {
		if !crossingArtifactPath(name) || !digestPattern.MatchString(text(pins[name])) {
			return nil, refusal("crossing artifact inventory is invalid")
		}
		rows = append(rows, document{"artifact_id": name, pathField: path.Join("docs/research/participant-crossing/artifacts", identity, name), sha256Field: pins[name]})
	}
	return rows, nil
}
func (s evidenceStore) prepareCrossingRecord(ctx context.Context, opts captureOptions) (captureRecord, map[string][]byte, error) {
	if opts.template != crossingProtocol || opts.instrument == "" || opts.observer == "" || opts.proof == "" {
		return captureRecord{}, nil, refusal("crossing capture requires its fixed protocol and independently pinned instruments")
	}
	index, err := s.inventory(ctx, recordCommand)
	if err != nil {
		return captureRecord{}, nil, err
	}
	if err = index.requireRetention(""); err != nil {
		return captureRecord{}, nil, err
	}
	snapshot, snapshotBytes, err := s.json(opts.snapshot, documentLimit)
	if err != nil {
		return captureRecord{}, nil, err
	}
	_, analysisBytes, err := s.json(opts.analysis, documentLimit)
	if err != nil {
		return captureRecord{}, nil, err
	}
	pins := object(snapshot["artifact_digests"])
	rows, err := crossingArtifactRows(pins)
	if err != nil {
		return captureRecord{}, nil, err
	}
	rawProtocol, err := s.file(crossingProtocol, documentLimit, true)
	if err != nil {
		return captureRecord{}, nil, err
	}
	manifest := document{"schema_version": "participant-crossing-capture/v1", crossingCaptureTextSnapshotSHA256: digest(snapshotBytes), crossingCaptureTextAnalysisSHA256: digest(analysisBytes), "protocol_path": crossingProtocol, "protocol_sha256": digest(rawProtocol), crossingCaptureTextArtifacts: rows}
	files := map[string][]byte{snapshotFile: snapshotBytes, analysisFile: analysisBytes}
	if err = s.attachGoObservation(ctx, crossingProtocol, manifest, object(snapshot[crossingCaptureTextSourceState]), files, opts); err != nil {
		return captureRecord{}, nil, err
	}
	revision, err := captureIdentity(manifest)
	if err != nil {
		return captureRecord{}, nil, err
	}
	manifest[revisionKey] = revision
	manifest[crossingCaptureTextSnapshotPath] = path.Join(s.captureDir(revision), snapshotFile)
	manifest["analysis_path"] = path.Join(s.captureDir(revision), analysisFile)
	files[manifestFile], err = canonical(manifest, true)
	if err != nil {
		return captureRecord{}, nil, err
	}
	return captureRecord{path: path.Join(s.captureDir(revision), manifestFile), revision: revision, digest: digest(files[manifestFile]), manifest: manifest}, files, nil
}
func (s evidenceStore) crossingArtifactFiles(record captureRecord, opts captureOptions, prepared map[string][]byte) error {
	rows := values(record.manifest[crossingCaptureTextArtifacts])
	if len(opts.artifacts) != len(rows) {
		return refusal("crossing capture requires every exact artifact replacement")
	}
	total := 0
	for _, value := range rows {
		row := object(value)
		id := text(row["artifact_id"])
		raw, err := s.file(opts.artifacts[id], documentLimit, true)
		total += len(raw)
		if err != nil || digest(raw) != row[sha256Field] || total > sourceLimit {
			return refusal("crossing artifact differs from its observation pin")
		}
		prepared[text(row[pathField])] = raw
	}
	return nil
}
func (s evidenceStore) crossingInventory(ctx context.Context, action string) (*evidenceInventory, error) {
	names, err := s.captureManifestPaths(path.Join(s.family.folder(), "captures"), action == recordCommand)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 && action != recordCommand {
		return nil, refusal("crossing inventory contains no retained captures")
	}
	index := &evidenceInventory{records: map[string]captureRecord{}, byRevision: map[string]captureRecord{}, unretained: map[string]bool{}}
	for _, name := range names {
		record, err := s.manifestRecord(name)
		if err != nil {
			return nil, err
		}
		if record.manifest["schema_version"] != "participant-crossing-capture/v1" {
			return nil, refusal("crossing capture schema is invalid")
		}
		if err = index.add(record); err != nil {
			return nil, err
		}
		if err = s.checkAddress(record); err != nil {
			return nil, err
		}
		if err = s.checkPins(record); err != nil {
			return nil, err
		}
	}
	return index, s.retention(ctx, index)
}

// Artifact bytes stay outside the capture directory, under their content identity.
func (s evidenceStore) writeCrossingArtifacts(record captureRecord, prepared map[string][]byte) error {
	grouped := map[string]map[string][]byte{}
	for _, value := range values(record.manifest[crossingCaptureTextArtifacts]) {
		row := object(value)
		name := text(row[pathField])
		id := text(row["artifact_id"])
		root := strings.TrimSuffix(name, "/"+id)
		if grouped[root] == nil {
			grouped[root] = map[string][]byte{}
		}
		grouped[root][id] = prepared[name]
	}
	for root, files := range grouped {
		if err := s.writeCapture(root, files); err != nil {
			return err
		}
	}
	return nil
}

func crossingSourceDocuments(state, inventory document) ([]byte, []byte, error) {
	stateBytes, err := canonical(state, false)
	if err != nil {
		return nil, nil, err
	}
	inventoryBytes, err := canonical(inventory, true)
	return stateBytes, inventoryBytes, err
}
func (s evidenceStore) collectCrossingPrepared(ctx context.Context, opts captureOptions, state document, inventoryBytes, rawProtocol []byte) (document, map[string][]byte, error) {
	// The bootstrap carrier only supplies source bytes to the generic sandbox.
	// It is never retained or represented as a historical observation.
	seed, err := canonical(document{profileField: nativeSnapshotProfile, crossingCaptureTextSourceState: state}, true)
	if err != nil {
		return nil, nil, err
	}
	emptyRun := []byte("{}\n")
	seedPath := path.Join(path.Dir(crossingProtocol), snapshotFile)
	seedFiles := map[string][]byte{seedPath: seed, path.Join(path.Dir(crossingProtocol), sourceInventoryFile): inventoryBytes, path.Join(path.Dir(crossingProtocol), runFile): emptyRun}
	manifest := document{crossingCaptureTextSnapshotPath: seedPath, crossingCaptureTextSnapshotSHA256: digest(seed), crossingCaptureTextSourceInventory: digest(inventoryBytes), crossingCaptureTextObservationRun: digest(emptyRun), crossingCaptureTextArtifacts: []any{}}
	bootstrap := captureRecord{path: crossingProtocol, digest: digest(rawProtocol), manifest: manifest}
	collected, err := s.invokeInstrumentPayload(ctx, bootstrap, "collect", opts, seedFiles)
	if err != nil {
		return nil, nil, err
	}
	if !hasKeys(collected, "report", crossingCaptureTextArtifacts) || !replayPassed(object(collected["report"])) {
		return nil, nil, refusal("crossing collection did not return admitted observations")
	}
	artifacts, err := crossingCollectedArtifacts(collected[crossingCaptureTextArtifacts])
	if err != nil {
		return nil, nil, err
	}
	return object(collected["report"]), artifacts, nil
}

func (s evidenceStore) writeCrossingPrepared(ctx context.Context, opts captureOptions, files, artifacts map[string][]byte) (string, error) {
	replacements := []string{}
	for _, name := range sortedPaths(artifacts) {
		local := path.Join(crossingCaptureTextArtifacts, name)
		files[local] = artifacts[name]
		replacements = append(replacements, name+"="+path.Join(opts.outputDir, local))
	}
	if err := s.writePrepared(ctx, opts.outputDir, files); err != nil {
		return "", err
	}
	result, err := canonical(document{"template": crossingProtocol, snapshotLabel: path.Join(opts.outputDir, snapshotFile), analysisLabel: path.Join(opts.outputDir, analysisFile), crossingCaptureTextObservationRun: path.Join(opts.outputDir, runFile), crossingCaptureTextSourceInventory: path.Join(opts.outputDir, sourceInventoryFile), crossingCaptureTextSourceInventorySHA256: digest(files[sourceInventoryFile]), "artifact_replacements": replacements}, false)
	return string(result), err
}
