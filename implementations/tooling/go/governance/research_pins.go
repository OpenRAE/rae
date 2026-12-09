package governance

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

var researchReleaseRevision = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
var researchCaptureRevision = regexp.MustCompile(`^capture-[0-9a-f]{64}$`)

func researchRevision(value any) error {
	revision, typed := value.(string)
	if typed && researchCaptureRevision.MatchString(revision) {
		return nil
	}
	if !typed || !researchReleaseRevision.MatchString(revision) {
		return policyInputError("invalid evidence manifest revision: " + pythonRepr(value))
	}
	for part := range strings.SplitSeq(revision, ".") {
		if len(part) > 4300 {
			return policyInputError("evidence manifest revision exceeds the integer digit limit")
		}
	}
	return nil
}

func researchDigest(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func researchValueDigest(value any) string {
	data, err := publicationJSON(value)
	if err != nil {
		return ""
	}
	return researchDigest(data)
}

type researchBundleDocument struct {
	path  *string
	raw   []byte
	value *mapping
}

func researchDocumentBytes(repo *repository, manifest *mapping, manifestPath, label string) (researchBundleDocument, error) {
	name := scientificString(manifest, label+"_path")
	if _, exists := researchRegularPath(repo, name); name == "" || !exists {
		return researchBundleDocument{}, policyInputError(fmt.Sprintf("%s contains unsafe or missing %s_path", pythonRepr(manifestPath), label))
	}
	raw, err := researchBundleData(repo, name)
	if err != nil {
		return researchBundleDocument{}, err
	}
	return researchBundleDocument{path: &name, raw: raw}, nil
}

func researchDocumentParse(document researchBundleDocument) (researchBundleDocument, error) {
	value, err := researchBundleValue(document.raw, *document.path)
	document.value = value
	return document, err
}

func researchReadPinnedArtifact(repo *repository, name string, limit int64) ([]byte, error) {
	resolved, present := researchRegularPath(repo, name)
	if !present {
		return nil, policyInputError("missing or unsafe repository artifact " + pythonRepr(name))
	}
	return researchBytesWithin(repo, resolved, limit)
}
