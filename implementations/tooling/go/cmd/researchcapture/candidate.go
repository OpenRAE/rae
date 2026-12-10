package main

import (
	"context"
	"errors"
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
	target, err := s.record(ctx, opts)
	if err != nil {
		return "", err
	}
	index, err := s.inventory(verifyCommand)
	if err != nil {
		return "", err
	}
	if err := index.requireRetention(""); err != nil {
		return "", err
	}
	record, found := index.records[target]
	if !found || !record.captured() {
		return "", refusal("recorded candidate is missing from the capture inventory")
	}
	if _, err := s.replayRecord(ctx, record, opts, "source-bound"); err != nil {
		return "", err
	}
	if err := s.exportCandidate(ctx, record, opts.exportDir); err != nil {
		return "", err
	}
	return target, nil
}

func (s evidenceStore) exportCandidate(ctx context.Context, record captureRecord, destination string) error {
	revision, err := s.git(ctx, "rev-parse", "--verify", "HEAD")
	if err != nil || !commitPattern.MatchString(revision) {
		return refusal("candidate checkout revision is unavailable")
	}
	pins, err := s.candidatePins(record)
	if err != nil {
		return err
	}
	if mkdirErr := os.Mkdir(destination, 0o700); mkdirErr != nil {
		return refusal("candidate export directory could not be created")
	}
	export, err := os.OpenRoot(destination)
	if err != nil {
		return err
	}
	defer func() { _ = export.Close() }()

	files, err := s.exportCandidateFiles(export, pins)
	if err != nil {
		return err
	}
	inventory, err := canonical(document{"repository": referenceRepo, "revision": revision,
		"capture_path": record.path, "files": files}, true)
	if err != nil {
		return err
	}
	return writeCandidateFile(export, candidateInventoryFile, inventory)
}

func (s evidenceStore) candidatePins(record captureRecord) (map[string]string, error) {
	receipt := path.Join(s.family.folder(), "capture-records", record.revision+".json")
	receiptBytes, err := canonical(document{capturePath: record.path, captureSHA: record.digest}, true)
	if err != nil {
		return nil, err
	}
	pins := map[string]string{
		record.path: record.digest,
		receipt:     digest(receiptBytes),
		path.Join(path.Dir(record.path), runFile):             text(record.manifest["observation_run"]),
		path.Join(path.Dir(record.path), sourceInventoryFile): text(record.manifest["source_inventory"]),
	}
	for _, field := range []string{"snapshot", "analysis", "protocol", corpusLabel} {
		if name := text(record.manifest[field+"_path"]); name != "" {
			pins[name] = text(record.manifest[field+"_sha256"])
		}
	}
	for _, raw := range values(record.manifest["artifacts"]) {
		artifact := object(raw)
		pins[text(artifact["path"])] = text(artifact["sha256"])
	}
	for name := range pins {
		if !strings.HasPrefix(name, s.family.folder()+"/") {
			return nil, refusal("candidate evidence path is outside the research family")
		}
	}
	return pins, s.addCandidateSourcePins(record, pins)
}

func (s evidenceStore) addCandidateSourcePins(record captureRecord, pins map[string]string) error {
	snapshot, err := s.pinned(record.manifest, "snapshot")
	if err != nil {
		return err
	}
	doc, err := decodeDocument(snapshot, documentLimit)
	if err != nil {
		return err
	}
	if object(doc["source_state"])["checkout_state"] != "modified" {
		return nil
	}
	inventory, _, err := s.readSourceInventory(path.Join(path.Dir(record.path), sourceInventoryFile), text(record.manifest["source_inventory"]))
	if err != nil {
		return err
	}
	for _, raw := range values(inventory["project_files"]) {
		row := object(raw)
		name := text(row["path"])
		if !approvedSource(name) {
			return refusal("candidate source path is outside the approved source directories")
		}
		pins[name] = text(row["sha256"])
	}
	return nil
}

func (s evidenceStore) exportCandidateFiles(export *os.Root, pins map[string]string) ([]candidateFile, error) {
	if len(pins) > sourceCount {
		return nil, refusal("candidate export exceeds the file count limit")
	}
	files := make([]candidateFile, 0, len(pins))
	total := 0
	for _, name := range sortedPaths(pins) {
		if !safePath(name) || path.Clean(name) != name {
			return nil, refusal("candidate export path is unsafe")
		}
		data, err := s.file(name, documentLimit, true)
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
