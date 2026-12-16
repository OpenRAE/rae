package researchcapture

import (
	"encoding/json"
	"io/fs"
	"path"
	"strings"
)

func (s evidenceStore) replayInputPins(options captureOptions) (map[string]string, error) {
	if options.replayInputs == "" && options.replayInputsSHA == "" {
		return map[string]string{}, nil
	}
	if !digestPattern.MatchString(options.replayInputsSHA) {
		return nil, refusal("replay inputs require an independent inventory digest")
	}
	raw, err := s.file(options.replayInputs, documentLimit, true)
	if err != nil || digest(raw) != options.replayInputsSHA {
		return nil, refusal("replay input inventory does not match the approved identity")
	}
	inventory, err := decodeDocument(raw, documentLimit)
	rows, list := inventory["files"].([]any)
	if err != nil || !hasKeys(inventory, versionField, "files") || inventory[versionField] != json.Number("1") || !list || len(rows) > sourceCount {
		return nil, refusal("replay input inventory is invalid or oversized")
	}
	pins := make(map[string]string, len(rows))
	total := 0
	for _, value := range rows {
		row := object(value)
		name, sha := text(row[pathField]), text(row[sha256Field])
		if !hasKeys(row, pathField, sha256Field) || !approvedReplayInputFor(s.family.name, name) || !digestPattern.MatchString(sha) || pins[name] != "" {
			return nil, refusal("replay input path or identity is invalid or repeated")
		}
		size, err := s.replayInputSize(name, sha)
		total += size
		if err != nil {
			return nil, err
		}
		if total > sourceLimit {
			return nil, refusal("replay inputs exceed the input budget")
		}
		pins[name] = sha
	}
	return pins, nil
}

func approvedReplayInput(name string) bool {
	if !safePath(name) || path.Clean(name) != name {
		return false
	}
	for _, prefix := range []string{"contracts/", "specs/", "examples/", "docs/", "implementations/python/tests/", "implementations/python/packages/"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func (s evidenceStore) requireUnlinkedInput(name string) error {
	var current string
	for part := range strings.SplitSeq(name, "/") {
		current = path.Join(current, part)
		info, err := s.repo.Lstat(current)
		if err != nil || info.Mode()&fs.ModeSymlink != 0 {
			return refusal("replay input is missing or uses a symbolic link")
		}
	}
	return nil
}

func (s evidenceStore) replayInputSize(name, sha string) (int, error) {
	if err := s.requireUnlinkedInput(name); err != nil {
		return 0, err
	}
	data, err := s.file(name, s.replayInputReadLimit(name), true)
	if err != nil || digest(data) != sha {
		return 0, refusal("replay input differs from its approved bytes")
	}
	return len(data), nil
}

func approvedReplayInputFor(family, name string) bool {
	if approvedReplayInput(name) {
		return true
	}
	if family != crossingFamily || !safePath(name) || path.Clean(name) != name {
		return false
	}
	if name == ".ground-control.yaml" || name == "implementations/tooling/artifacts.lock.json" || name == "implementations/tooling/selector-bindings.json" || name == "implementations/tooling/admission-policy.json" || name == "implementations/tooling/profiles/development-profiles.json" {
		return true
	}
	for _, prefix := range []string{"implementations/go/", "implementations/tooling/go/", "implementations/tooling/schemas/", "profiles/", "tools/policy/"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}
func crossingReplayInputFile(name string) bool {
	return strings.HasSuffix(name, ".go") || strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, "/go.mod") || strings.HasSuffix(name, "/go.sum") || strings.HasSuffix(name, ".md")
}

// Crossing source material uses the model collector's file bound. Evidence
// artifacts and every other capture family retain the document bound.
func (s evidenceStore) replayInputReadLimit(name string) int64 {
	if s.family.name == crossingFamily && approvedSource(name) {
		return s.sourceFileReadLimit()
	}
	return documentLimit
}
