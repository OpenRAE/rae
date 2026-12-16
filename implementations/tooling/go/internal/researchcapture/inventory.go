package researchcapture

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

const (
	manifestFile = "manifest.json"
	snapshotFile = "snapshot.json"
	analysisFile = "analysis.json"
	runFile      = "observation-run.json"
	revisionKey  = "revision"
	capturePath  = "capture_path"
	captureSHA   = "capture_sha256"
	corpusLabel  = "corpus"
)

var (
	capturePattern = regexp.MustCompile(`^capture-[0-9a-f]{64}$`)
	digestPattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	commitPattern  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

type releaseNumber [3]string

func releaseRevision(value string) (releaseNumber, error) {
	const invalidManifestRevision = "invalid evidence manifest revision"
	var release releaseNumber
	parts := strings.Split(value, ".")
	if len(parts) != len(release) {
		return release, refusal(invalidManifestRevision)
	}
	for i, part := range parts {
		if part == "" {
			return release, refusal(invalidManifestRevision)
		}
		var digits strings.Builder
		for _, character := range part {
			number := decimalDigit(character)
			if number < 0 {
				return release, refusal(invalidManifestRevision)
			}
			digits.WriteByte("0123456789"[number])
			if digits.Len() > 4300 {
				return release, refusal("evidence manifest revision exceeds the integer digit limit")
			}
		}
		release[i] = strings.TrimLeft(digits.String(), "0")
		if release[i] == "" {
			release[i] = "0"
		}
	}
	return release, nil
}

func decimalDigit(character rune) int {
	if character >= '0' && character <= '9' {
		return int(character - '0')
	}
	for _, block := range unicode.Digit.R16 {
		if character >= rune(block.Lo) && character <= rune(block.Hi) && (character-rune(block.Lo))%rune(block.Stride) == 0 {
			return int((character-rune(block.Lo))/rune(block.Stride)) % 10
		}
	}
	if character < 0 {
		return -1
	}
	value := uint32(character)
	for _, block := range unicode.Digit.R32 {
		if value >= block.Lo && value <= block.Hi && (value-block.Lo)%block.Stride == 0 {
			return int(((value - block.Lo) / block.Stride) % 10)
		}
	}
	return -1
}

func compareRelease(left, right releaseNumber) int {
	for i, number := range left {
		if comparison := cmp.Compare(len(number), len(right[i])); comparison != 0 {
			return comparison
		}
		if comparison := cmp.Compare(number, right[i]); comparison != 0 {
			return comparison
		}
	}
	return 0
}

type captureRecord struct {
	path, digest, revision string
	number                 releaseNumber
	manifest               document
}

func (r captureRecord) captured() bool { return capturePattern.MatchString(r.revision) }

type evidenceInventory struct {
	records    map[string]captureRecord
	byRevision map[string]captureRecord
	unretained map[string]bool
}

func (s evidenceStore) inventory(ctx context.Context, action string) (*evidenceInventory, error) {
	if s.family.name == crossingFamily {
		return s.crossingInventory(ctx, action)
	}
	return s.publishedInventory(ctx, action)
}

func (s evidenceStore) publishedInventory(ctx context.Context, action string) (*evidenceInventory, error) {
	paths, err := s.indexPaths(action == recordCommand)
	if err != nil {
		return nil, err
	}
	index := &evidenceInventory{records: map[string]captureRecord{}, byRevision: map[string]captureRecord{}, unretained: map[string]bool{}}
	for _, name := range paths {
		record, loadErr := s.manifestRecord(name)
		if loadErr != nil {
			return nil, loadErr
		}
		if indexErr := index.add(record); indexErr != nil {
			return nil, indexErr
		}
	}
	history, err := s.history(index)
	if err != nil {
		return nil, err
	}
	for _, name := range paths {
		record := index.records[name]
		if !history[name] {
			if err := s.checkAddress(record); err != nil {
				return nil, err
			}
		}
		if err := s.checkPins(record); err != nil {
			return nil, err
		}
	}
	return index, s.retention(ctx, index)
}

func (s evidenceStore) indexPaths(allowEmptyCaptureDirs bool) ([]string, error) {
	filename := path.Join(s.family.folder(), "bundle-manifest.json")
	index, _, err := s.json(filename, documentLimit)
	if err != nil {
		return nil, err
	}
	if !hasKeys(index, "schema_version", "bundles_directory") || index["schema_version"] != s.family.schema {
		return nil, refusal("evidence index fields or schema version are invalid")
	}
	dir := text(index["bundles_directory"])
	entries, err := s.entries(dir, false)
	if err != nil {
		return nil, refusal("evidence index contains an unsafe or missing bundles_directory")
	}
	names := jsonPaths(dir, entries)
	captures, err := s.captureManifestPaths(path.Join(path.Dir(dir), "captures"), allowEmptyCaptureDirs)
	if err != nil {
		return nil, err
	}
	names = append(names, captures...)
	if len(names) == 0 {
		return nil, refusal("evidence index selects no evidence records")
	}
	slices.Sort(names)
	return names, nil
}

func (s evidenceStore) captureManifestPaths(dir string, allowEmpty bool) ([]string, error) {
	captures, err := s.entries(dir, true)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(captures))
	for _, item := range captures {
		if !item.IsDir() {
			return nil, refusal("unsafe or incomplete capture directory")
		}
		capture := path.Join(dir, item.Name())
		// The receipt and target checks still reject a missing retained or
		// requested capture even when it has no manifest.
		if allowEmpty && s.captureDirectoryIsEmpty(capture) {
			continue
		}
		paths = append(paths, path.Join(capture, manifestFile))
	}
	return paths, nil
}

func (s evidenceStore) captureDirectoryIsEmpty(dir string) bool {
	if _, err := s.repo.Lstat(path.Join(dir, manifestFile)); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	entries, err := s.entries(dir, false)
	return err == nil && len(entries) == 0
}

func jsonPaths(dir string, entries []fs.DirEntry) []string {
	var names []string
	for _, item := range entries {
		if strings.HasSuffix(item.Name(), ".json") {
			names = append(names, path.Join(dir, item.Name()))
		}
	}
	return names
}

func (s evidenceStore) manifestRecord(name string) (captureRecord, error) {
	manifest, raw, err := s.json(name, documentLimit)
	if err != nil {
		return captureRecord{}, refusal("cannot load evidence record " + name)
	}
	revision := text(manifest[revisionKey])
	record := captureRecord{path: name, digest: digest(raw), revision: revision, manifest: manifest}
	if !record.captured() {
		record.number, err = releaseRevision(revision)
	}
	return record, err
}

func (index *evidenceInventory) add(record captureRecord) error {
	if _, duplicate := index.records[record.path]; duplicate {
		return refusal("research evidence paths must be unique")
	}
	key := record.revision
	if !record.captured() {
		key = strings.Join(record.number[:], ".")
	}
	if _, duplicate := index.byRevision[key]; duplicate {
		return refusal("research evidence release revisions must be unique")
	}
	index.records[record.path] = record
	index.byRevision[key] = record
	if record.captured() {
		index.unretained[record.path] = true
	}
	return nil
}

func (s evidenceStore) history(index *evidenceInventory) (map[string]bool, error) {
	doc, raw, err := s.json(path.Join(s.family.folder(), "published-history.json"), historyLimit)
	if err != nil || digest(raw) != s.family.history {
		return nil, refusal("published research history pin is invalid")
	}
	paths := map[string]bool{}
	for _, item := range values(doc["records"]) {
		pin := object(item)
		record, found := index.byRevision[text(pin[revisionKey])]
		if !found {
			return nil, refusal("research evidence requires every supported published historical and current release")
		}
		if record.digest != text(pin[sha256Field]) {
			return nil, refusal("published research history manifest pin is stale")
		}
		paths[record.path] = true
	}
	return paths, nil
}

func captureIdentity(manifest map[string]any) (string, error) {
	pins := maps.Clone(manifest)
	for _, name := range []string{revisionKey, crossingCaptureTextSnapshotPath, "analysis_path"} {
		delete(pins, name)
	}
	body, err := canonical(pins, false)
	if err != nil {
		return "", err
	}
	return "capture-" + digest(body), nil
}

func (s evidenceStore) captureDir(identity string) string {
	return path.Join(s.family.folder(), "captures", identity)
}

func (s evidenceStore) checkAddress(record captureRecord) error {
	id, err := captureIdentity(record.manifest)
	if err != nil || !record.captured() || id != record.revision {
		return refusal("new research evidence must use a content-addressed capture identity")
	}
	dir := s.captureDir(id)
	if record.path != path.Join(dir, manifestFile) || record.manifest[crossingCaptureTextSnapshotPath] != path.Join(dir, snapshotFile) ||
		record.manifest["analysis_path"] != path.Join(dir, analysisFile) {
		return refusal("capture documents must stay in their unique capture directory")
	}
	entries, err := s.entries(dir, false)
	if err != nil {
		return err
	}
	expected := []string{manifestFile, snapshotFile, analysisFile}
	if (record.manifest[crossingCaptureTextObservationRun] != nil) != (record.manifest[crossingCaptureTextSourceInventory] != nil) {
		return refusal("Go capture requires both observation and source inventory pins")
	}
	if record.manifest[crossingCaptureTextObservationRun] != nil {
		expected = append(expected, runFile, sourceInventoryFile)
	}
	if len(entries) != len(expected) {
		return refusal("capture directory is incomplete or has unexpected files")
	}
	for _, item := range entries {
		if !item.Type().IsRegular() || !slices.Contains(expected, item.Name()) {
			return refusal("capture directory is incomplete or has unexpected files")
		}
	}
	return nil
}

func (s evidenceStore) retention(ctx context.Context, index *evidenceInventory) error {
	dir := path.Join(s.family.folder(), "capture-records")
	entries, err := s.entries(dir, true)
	if err != nil {
		return err
	}
	for _, name := range jsonPaths(dir, entries) {
		receipt, _, err := s.json(name, receiptLimit)
		if err != nil {
			return err
		}
		if !hasKeys(receipt, capturePath, captureSHA) {
			return refusal("capture retention record has invalid fields")
		}
		record, exists := index.records[text(receipt[capturePath])]
		if !exists || !record.captured() {
			return refusal("capture retention requires every recorded manifest")
		}
		if path.Base(name) != record.revision+".json" {
			return refusal("capture retention identity differs from its manifest")
		}
		if record.digest != text(receipt[captureSHA]) {
			return refusal("capture retention manifest pin is stale")
		}
		delete(index.unretained, record.path)
	}
	return s.retainedHistory(ctx, index)
}

func (index *evidenceInventory) requireRetention(recoverable string) error {
	for name := range index.unretained {
		if name != recoverable {
			return refusal("every capture requires an independent retention record")
		}
	}
	return nil
}

func (s evidenceStore) retainedHistory(ctx context.Context, index *evidenceInventory) error {
	if _, err := s.repo.Lstat(".git"); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	revision, err := s.git(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil || !commitPattern.MatchString(revision) {
		return refusal("capture retention history is unavailable")
	}
	receipts := path.Join(s.family.folder(), "capture-records")
	paths, err := s.gitBytes(ctx, "log", "--full-history", "--no-renames", "--diff-filter=A", "--name-only", "--format=", "-z", revision, "--", receipts)
	if err != nil {
		return refusal("capture retention history is unavailable")
	}
	for name := range strings.SplitSeq(string(paths), "\x00") {
		identity := strings.TrimSuffix(path.Base(name), ".json")
		if path.Dir(name) != receipts || !capturePattern.MatchString(identity) {
			continue
		}
		manifest := path.Join(s.captureDir(identity), manifestFile)
		if _, exists := index.records[manifest]; !exists || index.unretained[manifest] {
			return refusal("previously committed captures and their receipts must be retained")
		}
	}
	return nil
}

func (s evidenceStore) checkPins(record captureRecord) error {
	manifest := record.manifest
	for _, label := range []string{snapshotLabel, analysisLabel, "protocol", corpusLabel} {
		if _, exists := manifest[label+"_path"]; !exists && (label == corpusLabel && s.family.name != formalFamily) {
			continue
		}
		data, err := s.pinned(manifest, label)
		if err != nil {
			return err
		}
		if _, err := decodeDocument(data, documentLimit); err != nil {
			return err
		}
	}
	for _, raw := range values(manifest[crossingCaptureTextArtifacts]) {
		artifact := object(raw)
		if err := s.checkDigest(text(artifact[pathField]), text(artifact[sha256Field])); err != nil {
			return err
		}
	}
	if manifest[crossingCaptureTextObservationRun] != nil {
		return s.checkStoredObservation(record)
	}
	return nil
}

func (s evidenceStore) checkStoredObservation(record captureRecord) error {
	manifest := record.manifest
	dir := path.Dir(record.path)
	load := s.captureFileReader(nil)
	run, err := loadPinnedJSON(load, path.Join(dir, runFile), text(manifest[crossingCaptureTextObservationRun]))
	if err != nil {
		return err
	}
	snapshot, err := s.pinned(manifest, snapshotLabel)
	if err != nil {
		return err
	}
	doc, err := decodeDocument(snapshot, documentLimit)
	if err != nil {
		return err
	}
	analysis, err := s.pinned(manifest, analysisLabel)
	if err != nil {
		return err
	}
	inventory, _, err := s.readSourceInventory(path.Join(dir, sourceInventoryFile), text(manifest[crossingCaptureTextSourceInventory]))
	if err != nil {
		return err
	}
	state := object(doc[crossingCaptureTextSourceState])
	if !validGoSourceState(state) || inventory[crossingCaptureTextProducerSHA256] != run[crossingCaptureTextProducerSHA256] ||
		inventory[crossingCaptureTextSourceStateSHA256] != run[crossingCaptureTextSourceStateSHA256] {
		return refusal("Go capture provenance does not bind the recorded producer and sources")
	}
	return s.checkObservation(run, text(run[templatePathField]), manifest, state, snapshot, analysis)
}

func (s evidenceStore) pinned(manifest document, label string) ([]byte, error) {
	data, err := s.file(text(manifest[label+"_path"]), documentLimit, false)
	if err != nil {
		return nil, refusal("capture document path is unsafe or oversized")
	}
	if digest(data) != text(manifest[label+"_sha256"]) {
		return nil, refusal("capture document pin is stale")
	}
	return data, nil
}

func (s evidenceStore) checkDigest(name, expected string) error {
	data, err := s.file(name, documentLimit, true)
	if err != nil || digest(data) != expected {
		return refusal("capture artifact pin is stale or unsafe")
	}
	return nil
}

func (s evidenceStore) requireAbsent(name string) (bool, error) {
	_, err := s.repo.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return true, nil
	case err != nil:
		return false, err
	default:
		return false, nil
	}
}
