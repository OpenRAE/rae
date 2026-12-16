package researchcapture

import (
	"context"
	"errors"
	"maps"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const candidateInventoryFile = "capture-inventory.json"

type candidateFile struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func (s evidenceStore) recordCandidate(ctx context.Context, opts captureOptions) (string, error) {
	record, files, err := s.prepareRecord(ctx, opts)
	if err != nil {
		return "", err
	}
	run, err := decodeDocument(files[runFile], documentLimit)
	if err != nil {
		return "", err
	}
	prepared := make(map[string][]byte, len(files)+1)
	for name, data := range files {
		prepared[path.Join(path.Dir(record.path), name)] = data
	}
	if s.family.name == crossingFamily {
		if err = s.crossingArtifactFiles(record, opts, prepared); err != nil {
			return "", err
		}
	}
	if _, replayErr := s.compareReplay(ctx, record, opts, "source-bound", prepared, object(run[replayCommand])); replayErr != nil {
		return "", replayErr
	}
	receipt := path.Join(s.family.folder(), "capture-records", record.revision+".json")
	prepared[receipt], err = canonical(document{capturePath: record.path, captureSHA: record.digest}, true)
	if err != nil {
		return "", err
	}
	if err := s.exportCandidate(ctx, record, receipt, prepared, opts); err != nil {
		return "", err
	}
	return record.path, nil
}

func (s evidenceStore) exportCandidate(ctx context.Context, record captureRecord, receipt string, prepared map[string][]byte, opts captureOptions) error {
	destination := opts.exportDir
	revision, err := s.git(ctx, "rev-parse", "--verify", "HEAD")
	if err != nil || !commitPattern.MatchString(revision) {
		return refusal("candidate checkout revision is unavailable")
	}
	pins, err := s.evidencePins(record)
	if err != nil {
		return err
	}
	pins[receipt] = digest(prepared[receipt])
	if err = s.exportReplayInputs(opts, record, prepared, pins); err != nil {
		return err
	}

	state, project, err := s.replaySourcePins(record, prepared)
	if err != nil {
		return err
	}
	if state["checkout_state"] == checkoutModified {
		maps.Copy(pins, project)
	}
	stage, err := os.MkdirTemp(filepath.Dir(destination), ".research-capture-")
	if err != nil {
		return refusal("candidate export staging directory could not be created")
	}
	defer func() { _ = os.RemoveAll(stage) }()
	export, err := os.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer func() { _ = export.Close() }()

	files, err := copyPinnedFiles(export, pins, s.captureFileReader(prepared))
	if err != nil {
		return err
	}
	inventory, err := canonical(document{"repository": referenceRepo, "revision": revision,
		"capture_path": record.path, "files": files}, true)
	if err != nil {
		return err
	}
	if err := writeCandidateFile(export, candidateInventoryFile, inventory); err != nil {
		return err
	}
	if err := publishCandidateDirectory(stage, destination); err != nil {
		return refusal("candidate export directory could not be published")
	}
	return nil
}

func (s evidenceStore) evidencePins(record captureRecord) (map[string]string, error) {
	pins := map[string]string{
		record.path: record.digest,
	}
	if record.manifest[crossingCaptureTextObservationRun] != nil {
		pins[path.Join(path.Dir(record.path), runFile)] = text(record.manifest[crossingCaptureTextObservationRun])
		pins[path.Join(path.Dir(record.path), sourceInventoryFile)] = text(record.manifest[crossingCaptureTextSourceInventory])
	}
	for _, field := range []string{snapshotLabel, analysisLabel, "protocol", corpusLabel} {
		if name := text(record.manifest[field+"_path"]); name != "" {
			pins[name] = text(record.manifest[field+"_sha256"])
		}
	}
	for _, raw := range values(record.manifest[crossingCaptureTextArtifacts]) {
		artifact := object(raw)
		pins[text(artifact[pathField])] = text(artifact[sha256Field])
	}
	for name := range pins {
		if !strings.HasPrefix(name, s.family.folder()+"/") {
			return nil, refusal("replay evidence path is outside the research family")
		}
	}
	return pins, nil
}

func (s evidenceStore) captureFileReader(prepared map[string][]byte) func(string) ([]byte, error) {
	return func(name string) ([]byte, error) {
		if data, ok := prepared[name]; ok {
			return data, nil
		}
		return s.file(name, s.replayInputReadLimit(name), true)
	}
}

func copyPinnedFiles(export *os.Root, pins map[string]string, load func(string) ([]byte, error)) ([]candidateFile, error) {
	if len(pins) > sourceCount {
		return nil, refusal("candidate export exceeds the file count limit")
	}
	files := make([]candidateFile, 0, len(pins))
	total := 0
	for _, name := range sortedPaths(pins) {
		if !safePath(name) || path.Clean(name) != name {
			return nil, refusal("candidate export path is unsafe")
		}
		data, err := load(name)
		if err != nil || digest(data) != pins[name] {
			return nil, refusal("candidate file differs from its capture pin")
		}
		total += len(data)
		if total > sourceLimit {
			return nil, refusal("candidate export exceeds the byte limit")
		}
		if err := writeCandidateFile(export, name, data); err != nil {
			return nil, err
		}
		files = append(files, candidateFile{Path: name, Bytes: len(data), SHA256: pins[name]})
	}
	return files, nil
}

func writeCandidateFile(export *os.Root, name string, data []byte) error {
	if err := export.MkdirAll(filepath.FromSlash(path.Dir(name)), 0o700); err != nil {
		return err
	}
	file, err := export.OpenFile(filepath.FromSlash(name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	return errors.Join(err, file.Close())
}

func (s evidenceStore) exportReplayInputs(opts captureOptions, record captureRecord, prepared map[string][]byte, pins map[string]string) error {
	if opts.replayInputs == "" {
		return nil
	}
	{
		inputs, err := s.replayInputPins(opts)
		if err != nil {
			return err
		}
		maps.Copy(pins, inputs)
		raw, err := s.file(opts.replayInputs, documentLimit, true)
		if err != nil || digest(raw) != opts.replayInputsSHA {
			return refusal("replay input inventory changed before export")
		}
		sidecar := path.Join(path.Dir(record.path), "replay-inputs.json")
		prepared[sidecar] = raw
		pins[sidecar] = opts.replayInputsSHA
	}

	return nil
}
