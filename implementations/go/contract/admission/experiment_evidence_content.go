package admission

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/internal/base/urisafety"
)

type experimentEvidencePayload struct {
	data      []byte
	checksum  string
	documents map[string]any
}

func experimentEvidenceLimits() ingress.Limits {
	return ingress.Limits{MaxBytes: 64 << 20, MaxDepth: 64}
}

func (s *experimentEvidence) validateContent(requirement, record, artifact any) error {
	if err := evidenceContentMetadata(requirement, record, artifact); err != nil {
		return err
	}
	if err := evidenceLocators(record, artifact); err != nil {
		return err
	}
	for _, integrity := range stringsOf(at(requirement, "integrity_requirements")) {
		if !evidenceIntegrityProved(integrity, stringAt(artifact, "checksum", "algorithm")) {
			return invalid()
		}
	}
	contract := stringAt(requirement, "output_contract")
	if contract == termWholeFileV1 {
		return s.verifyFile(artifact)
	}
	content, err := s.evidencePayload(artifact)
	if err != nil {
		return err
	}
	if !strings.EqualFold(content.checksum, stringAt(artifact, "checksum", termValue)) {
		return invalid()
	}
	document, present := content.documents[contract]
	if !present {
		document, err = s.owner.evidenceOutput(content.data, stringAt(artifact, "media_type"), contract)
		if err != nil {
			return err
		}
		content.documents[contract] = document
	}
	for _, selector := range stringsOf(at(requirement, "field_selectors")) {
		if _, present := pointerAt(document, selector); !present {
			return invalid()
		}
	}
	return nil
}

// verifyFile streams the exact declared bytes and retains none of them. Bytes
// that another requirement already verified need no second read.
func (s *experimentEvidence) verifyFile(artifact any) error {
	identity, err := jsonDigest(artifact)
	if err != nil {
		return err
	}
	if s.verified[identity] || s.content[identity] != nil {
		return nil
	}
	size, ok := integer(at(artifact, "size_bytes"))
	if !ok {
		return invalid()
	}
	checksum, err := readArtifact(s.readers[stringAt(artifact, termArtifactID)], int64(size), stringAt(artifact, "checksum", "algorithm"), nil)
	if err != nil {
		return evidenceReadError(err)
	}
	if !strings.EqualFold(checksum, stringAt(artifact, "checksum", termValue)) {
		return invalid()
	}
	s.verified[identity] = true
	return nil
}
func (s *experimentEvidence) evidencePayload(artifact any) (*experimentEvidencePayload, error) {
	identity, err := jsonDigest(artifact)
	if err != nil {
		return nil, err
	}
	content := s.content[identity]
	if content == nil {
		size, ok := integer(at(artifact, "size_bytes"))
		if !ok || size < 0 || size > experimentEvidenceLimits().MaxBytes {
			return nil, invalid()
		}
		var data bytes.Buffer
		checksum, err := readArtifact(s.readers[stringAt(artifact, termArtifactID)], int64(size), stringAt(artifact, "checksum", "algorithm"), &data)
		if err != nil {
			return nil, evidenceReadError(err)
		}
		content = &experimentEvidencePayload{data: data.Bytes(), checksum: checksum, documents: map[string]any{}}
		s.content[identity] = content
	}
	return content, nil
}

func evidenceContentMetadata(requirement, record, artifact any) error {
	roles := set(at(requirement, "required_artifact_roles"))
	if len(roles) > 0 && !roles[stringAt(artifact, "role")] {
		return invalid()
	}
	if !set(at(requirement, "expected_media_types"))[stringAt(artifact, "media_type")] || !matchingFields(artifact, requirement, "sensitivity") || !matchingFields(artifact, record, "sensitivity") {
		return invalid()
	}
	return nil
}

// evidenceLocators checks the artifact locator and an optional record locator.
func evidenceLocators(record, artifact any) error {
	if err := evidenceLocator(stringAt(artifact, "uri")); err != nil || at(record, "raw_content", "content_uri") == nil {
		return err
	}
	return evidenceLocator(stringAt(record, "raw_content", "content_uri"))
}

func evidenceLocator(uri string) error {
	for _, character := range uri {
		if character < 32 || character == 127 {
			return invalid()
		}
	}
	scheme, _, found := strings.Cut(uri, ":")
	absolute := found && len(scheme) > 0 && strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", rune(scheme[0])) && strings.Trim(scheme, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+.-") == ""
	if !absolute {
		path, _, _ := strings.Cut(uri, "?")
		path, _, _ = strings.Cut(path, "#")
		if strings.HasPrefix(uri, "/") || strings.Contains(uri, "\\") {
			return invalid()
		}
		for part := range strings.SplitSeq(path, "/") {
			if part == ".." {
				return invalid()
			}
		}
		uri = "urn:raes-artifact:" + uri
	}
	if urisafety.Check(uri, urisafety.Options{ForbiddenSchemes: []string{"file"}, ForbidFragment: true}) != nil {
		return invalid()
	}
	return nil
}

// evidenceReadError reports a foreign reader failure without its detail.
func evidenceReadError(err error) error {
	if !errors.Is(err, errArtifactReader) {
		return err
	}
	slog.Error("experiment evidence reader failed", slog.String("failure_class", "foreign"))
	return fault.New(fault.Operational, "experiment-evidence-read-failed", nil)
}
func (e *Validator) evidenceOutput(data []byte, media, contract string) (any, error) {
	root := ingress.Object
	switch contract {
	case termExperimentEvidenceRecordV1:
		if media != mediaApplicationJSON {
			return nil, invalid()
		}
	case termParticipantBehaviorHistoryEventStreamV1:
		root = ingress.Array
	default:
		return nil, invalid()
	}
	var document any
	var err error
	switch {
	case media == mediaApplicationJSON:
		document, err = ingress.Parse(data, experimentEvidenceLimits(), root)
	case media == "application/jsonl" && root == ingress.Array:
		document, err = evidenceJSONLines(data)
	default:
		return nil, invalid()
	}
	if err != nil {
		return nil, invalid()
	}
	raw, err := json.Marshal(document)
	if err != nil || len(raw) > 64<<20 {
		return nil, invalid()
	}
	if err = e.low.CheckLocal(contract, raw, experimentEvidenceLimits()); err != nil {
		return nil, err
	}
	if err = e.checkModels(contract, raw, experimentEvidenceLimits()); err != nil {
		return nil, err
	}
	return document, nil
}
func evidenceJSONLines(data []byte) ([]any, error) {
	// splitlines drops one final line terminator; interior empty lines are refused.
	lines := evidenceSplitLines(data)

	if len(lines) == 0 {
		return nil, invalid()
	}
	result := make([]any, 0, len(lines))
	for _, line := range lines {
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if len(bytes.TrimSpace(line)) == 0 {
			return nil, invalid()
		}
		value, err := ingress.Parse(line, experimentEvidenceLimits(), ingress.Object)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, nil
}

func evidenceSplitLines(data []byte) [][]byte {
	lines := [][]byte{}
	for len(data) > 0 {
		index := bytes.IndexAny(data, "\r\n")
		if index < 0 {
			return append(lines, data)
		}
		lines = append(lines, data[:index])
		width := 1
		if data[index] == '\r' && index+1 < len(data) && data[index+1] == '\n' {
			width = 2
		}
		data = data[index+width:]
	}
	return lines
}

// evidenceIntegrityChecksums names the integrity modes that the evidence
// response contract can prove, with the checksum algorithm each requires.
// An empty algorithm accepts the artifact contract's own checksum.
var evidenceIntegrityChecksums = map[string]string{postureNone: "", "checksum": "", "sha256-digest": "sha256"} //nolint:gochecknoglobals // Fixed reference vocabulary.

// EvidenceIntegrityModes reports whether every mode has an implemented emitted-content proof path.
func EvidenceIntegrityModes(modes []string) bool {
	for _, mode := range modes {
		if _, known := evidenceIntegrityChecksums[mode]; !known {
			return false
		}
	}
	return true
}

func evidenceIntegrityProved(mode, algorithm string) bool {
	required, known := evidenceIntegrityChecksums[mode]
	return known && (required == "" || algorithm == required)
}
