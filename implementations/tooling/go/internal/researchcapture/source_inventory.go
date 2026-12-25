package researchcapture

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/module"
	"golang.org/x/mod/sumdb/dirhash"
)

const (
	goSourceSumFile = "implementations/go/go.sum"
	toolingSumFile  = "implementations/tooling/go/go.sum"
)

const sourceInventoryFile = "source-inventory.json"

func (s evidenceStore) readSourceInventory(name, approvedSHA string) (document, []byte, error) {
	raw, err := s.file(name, documentLimit, true)
	if !digestPattern.MatchString(approvedSHA) || err != nil || digest(raw) != approvedSHA {
		return nil, nil, refusal("Go capture requires the approved source inventory and digest")
	}
	inventory, err := decodeDocument(raw, documentLimit)
	return inventory, raw, err
}

func (s evidenceStore) checkSourceInventory(ctx context.Context, inventory, state document, producerSHA, cache string, current bool) error {
	project, hasProject := inventory["project_files"].([]any)
	modules, hasModules := inventory["module_sources"].([]any)
	stateBytes, err := canonical(state, false)
	if err != nil || !validGoSourceState(state) || !hasProject || !hasModules ||
		!hasKeys(inventory, versionField, producerSHAField, "source_state_sha256", "project_files", "module_sources") ||
		inventory[versionField] != json.Number("1") || inventory[producerSHAField] != producerSHA ||
		inventory["source_state_sha256"] != digest(stateBytes) {
		return refusal("Go source inventory does not bind the producer and complete source state")
	}
	if len(project) != len(values(state["sources"])) || len(project)+len(modules) > sourceCount {
		return refusal("Go source inventory is incomplete or oversized")
	}
	pins, err := s.goSourcePins(ctx, state, current)
	if err != nil {
		return err
	}
	projectTuples := make([][3]string, 0, len(pins))
	total := 0
	for i, pin := range pins {
		row := object(project[i])
		if !hasKeys(row, pathField, sha256Field) || row[pathField] != pin.name || row[sha256Field] != pin.rawSHA {
			return refusal("Go source inventory differs from the approved project bytes")
		}
		projectTuples = append(projectTuples, [3]string{text(state["source_repository"]), pin.name, pin.sha})
		total += pin.size
	}
	moduleTuples, err := s.checkModuleSources(ctx, state, pins, modules, cache, sourceLimit-total)
	if err != nil {
		return err
	}
	body, err := canonical([2]any{projectTuples, moduleTuples}, false)
	if err != nil || digest(body) != state["implementation_digest"] {
		return refusal("Go implementation digest differs from the approved source inventory")
	}
	return nil
}

func (s evidenceStore) checkModuleSources(ctx context.Context, state document, pins []goSourcePin, rows []any, cache string, remaining int) ([][5]string, error) {
	if len(rows) == 0 {
		return [][5]string{}, nil
	}
	if !filepath.IsAbs(cache) {
		return nil, refusal("Go module sources require an absolute offline module cache")
	}
	root, err := os.OpenRoot(cache)
	if err != nil {
		return nil, refusal("Go offline module cache is unavailable")
	}
	defer func() { _ = root.Close() }()
	offline := evidenceStore{root: cache, repo: root, moduleFileLimit: s.moduleFileLimit}
	locks, err := s.sourceModuleLocks(ctx, state, pins)
	if err != nil {
		return nil, err
	}
	return offline.readModuleSources(locks, rows, remaining)
}

func (s evidenceStore) readModuleSources(locks map[[3]string]bool, rows []any, remaining int) ([][5]string, error) {
	tuples := make([][5]string, 0, len(rows))
	var previous [4]string
	verified := make(map[[3]string]*verifiedModuleArchive)
	defer func() {
		for _, archive := range verified {
			if archive != nil {
				_ = archive.reader.Close()
			}
		}
	}()
	for _, raw := range rows {
		admitted, err := s.admitModuleSource(locks, object(raw), previous, remaining)
		if err != nil {
			return nil, err
		}
		name, version, checksum, file := admitted.identity[0], admitted.identity[1], admitted.identity[2], admitted.identity[3]
		lock := [3]string{name, version, checksum}
		remaining -= len(admitted.data)
		directory, data := admitted.directory, admitted.data

		archive, checked := verified[lock]
		if !checked {
			archive, err = s.openModuleArchive(directory, name, version, checksum)
			if err != nil {
				return nil, err
			}
			verified[lock] = archive
		}
		if err := archive.check(file, data); err != nil {
			return nil, err
		}
		tuples = append(tuples, [5]string{name, version, checksum, file, admitted.sha})
		previous = admitted.identity
	}
	return tuples, nil
}

func (s evidenceStore) verifyCachedModule(directory, moduleVersion, expected string) error {
	var paths []string
	err := fs.WalkDir(s.repo.FS(), directory, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || !safePath(name) {
			return refusal("Go module cache contains an unreadable or unsafe entry")
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() || len(paths) >= sourceCount {
			return refusal("Go module cache exceeds its file limit or contains an unsafe entry")
		}
		paths = append(paths, moduleVersion+strings.TrimPrefix(name, directory))
		return nil
	})
	if err != nil {
		return err
	}
	remaining := int64(sourceLimit)
	actual, err := dirhash.Hash1(paths, func(name string) (io.ReadCloser, error) {
		data, readErr := s.file(directory+strings.TrimPrefix(name, moduleVersion), remaining, true)
		remaining -= int64(len(data))
		if readErr != nil {
			return nil, readErr
		}
		return io.NopCloser(bytes.NewReader(data)), nil
	})
	if err != nil || actual != expected {
		return refusal("Go module cache differs from its approved Go checksum")
	}
	return nil
}

func (s evidenceStore) sourceModuleLocks(ctx context.Context, state document, pins []goSourcePin) (map[[3]string]bool, error) {
	locks := make(map[[3]string]bool)
	for _, pin := range pins {
		if pin.name != goSourceSumFile && pin.name != toolingSumFile {
			continue
		}
		data, err := s.goSourceBytes(ctx, state, pin.name, false)
		if err != nil || digest(data) != pin.rawSHA {
			return nil, refusal("Go module lock differs from the approved project bytes")
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) == 3 && validModuleChecksum(fields[2]) {
				locks[[3]string{fields[0], fields[1], fields[2]}] = true
			}
		}
	}
	return locks, nil
}

func validModuleChecksum(value string) bool {
	body, ok := strings.CutPrefix(value, "h1:")
	sum, err := base64.StdEncoding.DecodeString(body)
	return ok && err == nil && len(sum) == 32
}

type moduleSourceInput struct {
	identity       [4]string
	directory, sha string
	data           []byte
}

func (s evidenceStore) admitModuleSource(locks map[[3]string]bool, row document, previous [4]string, remaining int) (moduleSourceInput, error) {
	name, version, checksum, file := text(row["module"]), text(row[versionField]), text(row["checksum"]), text(row[pathField])
	lock := [3]string{name, version, checksum}
	identity := [4]string{name, version, checksum, file}
	if !hasKeys(row, "module", versionField, "checksum", pathField, sha256Field) ||
		!locks[lock] || !safePath(file) || path.Clean(file) != file || file == "." ||
		slices.Compare(identity[:], previous[:]) <= 0 {
		return moduleSourceInput{}, refusal("Go module source is invalid, duplicate, or absent from the approved go.sum")
	}
	escapedName, nameErr := module.EscapePath(name)
	escapedVersion, versionErr := module.EscapeVersion(version)
	if nameErr != nil || versionErr != nil || module.Check(name, version) != nil {
		return moduleSourceInput{}, refusal("Go module source has an invalid module version")
	}
	directory := escapedName + "@" + escapedVersion
	data, err := s.file(path.Join(directory, file), s.moduleSourceLimit(), true)
	remaining -= len(data)
	sha := digest(data)
	if err != nil || remaining < 0 || sha != row[sha256Field] {
		return moduleSourceInput{}, refusal("Go module source differs from the approved bytes or exceeds the source budget")
	}
	return moduleSourceInput{identity: identity, directory: directory, sha: sha, data: data}, nil
}
