package researchcapture

import (
	"bytes"
	"context"
	"io/fs"
	"maps"
	"path"
	"strings"
)

const snapshotReference = "@snapshot"

func normalizeAnalysis(input []byte, snapshot string) ([]byte, error) {
	analysis, err := decodeDocument(input, documentLimit)
	if err != nil {
		return nil, err
	}
	claim := object(analysis["claim"])
	artifacts, ok := claim["evidence_artifacts"].([]any)
	if !ok {
		return input, nil
	}
	for i, artifact := range artifacts {
		if artifact == snapshot {
			artifacts[i] = snapshotReference
		}
	}
	return canonical(analysis, true)
}

func (s evidenceStore) record(ctx context.Context, opts captureOptions) (string, error) {
	record, files, err := s.prepareRecord(ctx, opts)
	if err != nil {
		return "", err
	}
	if s.family.name == crossingFamily {
		prepared := map[string][]byte{}
		for name, raw := range files {
			prepared[path.Join(path.Dir(record.path), name)] = raw
		}
		if err = s.crossingArtifactFiles(record, opts, prepared); err != nil {
			return "", err
		}
		run, err := decodeDocument(files[runFile], documentLimit)
		if err != nil {
			return "", err
		}
		if _, err = s.compareReplay(ctx, record, opts, "source-bound", prepared, object(run[replayCommand])); err != nil {
			return "", err
		}
		if err = s.writeCrossingArtifacts(record, prepared); err != nil {
			return "", err
		}
	}
	if err := s.writeCapture(path.Dir(record.path), files); err != nil {
		return "", err
	}
	if err := s.writeRetention(record.path, record.revision, files[manifestFile]); err != nil {
		return "", err
	}
	return record.path, nil
}

func (s evidenceStore) prepareRecord(ctx context.Context, opts captureOptions) (captureRecord, map[string][]byte, error) {
	if s.family.name == crossingFamily {
		return s.prepareCrossingRecord(ctx, opts)
	}
	if (opts.snapshot == "") != (opts.analysis == "") {
		return captureRecord{}, nil, refusal("a fresh capture requires snapshot and analysis together")
	}
	if opts.snapshot == "" && (len(opts.artifacts) > 0 || opts.observation != "" || opts.sourceInventory != "" || opts.sourceInventorySHA != "") {
		return captureRecord{}, nil, refusal("replacement artifacts and Go observations require a fresh snapshot and analysis")
	}
	index, err := s.inventory(ctx, recordCommand)
	if err != nil {
		return captureRecord{}, nil, err
	}
	template, exists := index.records[opts.template]
	if !exists {
		return captureRecord{}, nil, refusal("capture template must be an indexed, admitted evidence manifest")
	}
	manifest, files, err := s.prepareCapture(ctx, template, opts)
	if err != nil {
		return captureRecord{}, nil, err
	}
	revision := text(manifest[revisionKey])
	target := path.Join(s.captureDir(revision), manifestFile)
	if err := index.requireRetention(target); err != nil {
		return captureRecord{}, nil, err
	}
	return captureRecord{path: target, revision: revision, digest: digest(files[manifestFile]), manifest: manifest}, files, nil
}

func (s evidenceStore) prepareCapture(ctx context.Context, template captureRecord, opts captureOptions) (document, map[string][]byte, error) {
	manifest := maps.Clone(template.manifest)
	snapshot, err := s.pinned(manifest, snapshotLabel)
	if err != nil {
		return nil, nil, err
	}
	analysis, err := s.pinned(manifest, analysisLabel)
	if err != nil {
		return nil, nil, err
	}
	files := map[string][]byte{snapshotFile: snapshot, analysisFile: analysis}
	if opts.snapshot != "" {
		if freshErr := s.freshCapture(ctx, template.path, manifest, files, opts); freshErr != nil {
			return nil, nil, freshErr
		}
	} else if manifest[crossingCaptureTextObservationRun] != nil {
		for name, field := range map[string]string{runFile: crossingCaptureTextObservationRun, sourceInventoryFile: crossingCaptureTextSourceInventory} {
			raw, readErr := s.file(path.Join(path.Dir(template.path), name), documentLimit, true)
			if readErr != nil || digest(raw) != manifest[field] {
				return nil, nil, refusal("Go capture provenance pin is stale")
			}
			files[name] = raw
		}
	}
	id, err := captureIdentity(manifest)
	if err != nil {
		return nil, nil, err
	}
	manifest[revisionKey] = id
	manifest[crossingCaptureTextSnapshotPath] = path.Join(s.captureDir(id), snapshotFile)
	manifest["analysis_path"] = path.Join(s.captureDir(id), analysisFile)
	files[manifestFile], err = canonical(manifest, true)
	return manifest, files, err
}

func (s evidenceStore) freshCapture(ctx context.Context, template string, manifest document, files map[string][]byte, opts captureOptions) error {
	snapshot, newSnapshot, err := s.json(opts.snapshot, documentLimit)
	if err != nil {
		return err
	}
	_, analysis, err := s.json(opts.analysis, documentLimit)
	if err != nil {
		return err
	}
	if artifactErr := s.replaceArtifacts(manifest, opts.artifacts); artifactErr != nil {
		return artifactErr
	}
	delete(manifest, crossingCaptureTextObservationRun)
	delete(manifest, crossingCaptureTextSourceInventory)
	files[snapshotFile], files[analysisFile] = newSnapshot, analysis
	state := object(snapshot[crossingCaptureTextSourceState])
	if state[profileField] == goProfile {
		if observationErr := s.attachGoObservation(ctx, template, manifest, state, files, opts); observationErr != nil {
			return observationErr
		}
	} else {
		if opts.observation != "" || opts.sourceInventory != "" || opts.sourceInventorySHA != "" {
			return refusal("Go observation provenance requires the Go source profile")
		}
		analysis, err = normalizeAnalysis(analysis, opts.snapshot)
		if err != nil {
			return err
		}
		files[analysisFile] = analysis
	}
	manifest[crossingCaptureTextSnapshotSHA256], manifest[crossingCaptureTextAnalysisSHA256] = digest(newSnapshot), digest(analysis)
	return nil
}

func (s evidenceStore) attachGoObservation(ctx context.Context, template string, manifest, state document, files map[string][]byte, opts captureOptions) error {
	if opts.observation == "" {
		return refusal("Go capture requires a fresh observation run record")
	}
	inventory, rawInventory, err := s.readSourceInventory(opts.sourceInventory, opts.sourceInventorySHA)
	if err != nil {
		return err
	}
	run, rawRun, err := s.json(opts.observation, documentLimit)
	if err != nil {
		return err
	}
	if opts.instrumentSHA != "" && run[crossingCaptureTextProducerSHA256] != opts.instrumentSHA {
		return refusal("Go observation does not bind the selected replay instrument")
	}
	manifest[crossingCaptureTextSourceInventory] = opts.sourceInventorySHA
	if err := s.checkObservation(run, template, manifest, state, files[snapshotFile], files[analysisFile]); err != nil {
		return err
	}
	if err := s.checkSourceInventory(ctx, inventory, state, text(run[crossingCaptureTextProducerSHA256]), opts.moduleCache, true); err != nil {
		return err
	}
	manifest[crossingCaptureTextObservationRun] = digest(rawRun)
	files[runFile], files[sourceInventoryFile] = rawRun, rawInventory
	return nil
}

func (s evidenceStore) replaceArtifacts(manifest document, replacements map[string]string) error {
	if len(replacements) == 0 {
		return nil
	}
	rows := values(manifest[crossingCaptureTextArtifacts])
	if len(rows) == 0 {
		return refusal("capture template has no artifact pins to replace")
	}
	result := make([]any, 0, len(rows))
	seen := map[string]bool{}
	matches := 0
	for _, row := range rows {
		item := object(row)
		id := text(item["artifact_id"])
		if id == "" || seen[id] {
			return refusal("a replacement artifact must name one unique template artifact")
		}
		seen[id] = true
		if name, replace := replacements[id]; replace {
			data, err := s.file(name, documentLimit, true)
			if err != nil {
				return refusal("replacement artifact path is unsafe, missing, or oversized")
			}
			item = maps.Clone(item)
			item[pathField], item[sha256Field] = name, digest(data)
			matches++
		}
		result = append(result, item)
	}
	if matches != len(replacements) {
		return refusal("a replacement artifact must name one unique template artifact")
	}
	manifest[crossingCaptureTextArtifacts] = result
	return nil
}

func (s evidenceStore) writeCapture(target string, files map[string][]byte) error {
	absent, err := s.requireAbsent(target)
	if err != nil {
		return err
	}
	if !absent {
		return s.matchCapture(target, files)
	}
	if mkdirErr := s.ensureDir(path.Dir(target)); mkdirErr != nil {
		return mkdirErr
	}
	stage, err := s.stage()
	if err != nil {
		return err
	}
	defer func() { _ = s.repo.RemoveAll(stage) }()
	if err := s.writeCaptureFiles(stage, files); err != nil {
		return err
	}
	if err := s.syncDir(stage); err != nil {
		return err
	}
	if err := s.repo.Rename(stage, target); err != nil {
		return err
	}
	if err := s.syncDir(path.Dir(target)); err != nil {
		return err
	}
	return s.syncDir(stageRoot)
}

func (s evidenceStore) matchCapture(target string, files map[string][]byte) error {
	count := 0
	err := fs.WalkDir(s.repo.FS(), target, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !captureEntryExpected(target, name, entry, files) {
			return refusal("an immutable capture identity already contains different bytes")
		}
		if entry.IsDir() {
			return nil
		}
		count++
		return nil
	})
	if err != nil || count != len(files) {
		return refusal("an immutable capture identity already contains different bytes")
	}
	for _, name := range sortedPaths(files) {
		data, err := s.file(path.Join(target, name), documentLimit, true)
		if err != nil || !bytes.Equal(data, files[name]) {
			return refusal("an immutable capture identity already contains different bytes")
		}
	}
	return nil
}

func (s evidenceStore) writeRetention(target, identity string, manifest []byte) error {
	name := path.Join(s.family.folder(), "capture-records", identity+".json")
	data, err := canonical(document{capturePath: target, captureSHA: digest(manifest)}, true)
	if err != nil {
		return err
	}
	absent, err := s.requireAbsent(name)
	if err != nil {
		return err
	}
	if absent {
		return s.exclusiveReceipt(name, data)
	}
	existing, err := s.file(name, receiptLimit, true)
	if err != nil || !bytes.Equal(existing, data) {
		return refusal("capture retention record differs from its immutable manifest")
	}
	return nil
}

func (s evidenceStore) writeCaptureFiles(stage string, files map[string][]byte) error {
	for _, name := range sortedPaths(files) {
		if !safePath(name) || path.Clean(name) != name {
			return refusal("unsafe capture file path")
		}
		if err := s.ensureDir(path.Dir(path.Join(stage, name))); err != nil {
			return err
		}
		if err := s.createSized(path.Join(stage, name), files[name]); err != nil {
			return err
		}
		if err := s.syncDir(path.Dir(path.Join(stage, name))); err != nil {
			return err
		}
	}
	return nil
}

func captureEntryExpected(target, name string, entry fs.DirEntry, files map[string][]byte) bool {
	if entry.Type()&fs.ModeSymlink != 0 {
		return false
	}
	if entry.IsDir() {
		if name == target {
			return true
		}
		relative := strings.TrimPrefix(name, target+"/") + "/"
		for file := range files {
			if strings.HasPrefix(file, relative) {
				return true
			}
		}
		return false
	}
	relative := strings.TrimPrefix(name, target+"/")
	_, ok := files[relative]
	return ok && entry.Type().IsRegular()
}
