package release

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
)

var moduleVersion = regexp.MustCompile(`^v(0|1)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func releaseVersion(tag string, p releaseProfile) (string, error) {
	version, ok := strings.CutPrefix(tag, p.TagPrefix)
	if !ok || len(version) > 128 || !moduleVersion.MatchString(version) {
		return "", refuse("admission-release-tag-malformed")
	}
	return version[1:], nil
}

func expectedNames(p releaseProfile, tag string) (map[string]string, error) {
	version, err := releaseVersion(tag, p)
	if err != nil {
		return nil, err
	}
	names := map[string]string{sourceRole: "rae-" + version + "-source.tar.gz"}
	for _, target := range p.Targets {
		key := target.OS + "-" + target.Arch
		if _, exists := names[key]; exists {
			return nil, refuse(profileInvalidCode)
		}
		names[key] = p.Binary + "-" + version + "-" + key + ".tar.gz"
	}
	return names, nil
}

func requiredEvidence(names map[string]string) map[string]bool {
	want := map[string]bool{inventoryFilename: true}
	for _, name := range names {
		want[name+".cdx.json"] = true
	}
	return want
}

func validateIndex(index releaseIndex, p releaseProfile) error {
	if index.Schema != indexSchema {
		return refuse(indexUnsupportedCode)
	}
	names, err := expectedNames(p, index.Release.Tag)
	if err != nil {
		return err
	}
	if err = validateSubjects(index.Subjects, names, p); err != nil {
		return err
	}
	return validateEvidenceDeclarations(index.Evidence, names)
}

func validateSubjects(subjects []subject, names map[string]string, p releaseProfile) error {
	if len(subjects) != len(names) {
		return refuse("admission-subject-cardinality")
	}
	seen := map[string]bool{}
	for _, record := range subjects {
		if seen[record.Role] || names[record.Role] == "" {
			return refuse("admission-subject-cardinality")
		}
		seen[record.Role] = true
		if err := validateSubject(record, names[record.Role], p); err != nil {
			return err
		}
	}
	return nil
}

func validateSubject(record subject, name string, p releaseProfile) error {
	if !validAsset(record.File) {
		return refuse(indexUnsupportedCode)
	}
	if record.File.Filename != name {
		return refuse("admission-subject-version-mismatch")
	}
	if record.Role != sourceRole && (record.Executable == nil || !validAsset(*record.Executable) || record.Executable.Filename != p.Binary) {
		return refuse(indexUnsupportedCode)
	}
	if record.Role == sourceRole && record.Executable != nil {
		return refuse(indexUnsupportedCode)
	}
	return nil
}

func validateEvidenceDeclarations(records []asset, names map[string]string) error {
	seen := map[string]bool{}

	for _, record := range records {
		if !validAsset(record) || seen[record.Filename] || record.Filename == indexFilename {
			return refuse(indexUnsupportedCode)
		}
		seen[record.Filename] = true
	}
	for name := range requiredEvidence(names) {
		if !seen[name] {
			return refuse("admission-required-evidence-missing")
		}
	}
	if len(seen) != len(requiredEvidence(names)) {
		return refuse("admission-unexpected-evidence")
	}
	return nil
}

func validAsset(record asset) bool {
	return safeName(record.Filename) && record.Size >= 0 && record.Size <= artifactLimit && digestPattern.MatchString(record.SHA256)
}

func exactDirectory(root *os.Root, want map[string]bool, code string) error {
	file, err := root.Open(".")
	if err != nil {
		return refuse(code)
	}
	defer func() { _ = file.Close() }()
	entries, err := file.ReadDir(-1)
	if err != nil {
		return refuse(code)
	}
	for _, entry := range entries {
		if !want[entry.Name()] || !entry.Type().IsRegular() {
			return refuse(code)
		}
	}
	return nil
}

func matchAsset(root *os.Root, record asset, missing, mismatch string) error {
	actual, err := fileIdentity(root, record.Filename)
	if err != nil {
		return refuse(missing)
	}
	if actual != record {
		return refuse(mismatch)
	}
	return nil
}

func verifyAdmission(ctx context.Context, opts options, index releaseIndex, expected releaseIdentity, p releaseProfile, policy map[string]string, attestations map[string]producer) ([]asset, error) {
	if index.Schema != indexSchema {
		return nil, refuse(indexUnsupportedCode)
	}
	if index.Release != expected {
		return nil, refuse(runIdentityMismatchCode)
	}
	if !maps.Equal(index.Policy, policy) {
		return nil, refuse("admission-policy-hash-mismatch")
	}
	if checkErr := validateIndex(index, p); checkErr != nil {
		return nil, checkErr
	}
	dist, err := openDirectory(opts.dist)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dist.Close() }()
	evidence, err := openDirectory(opts.evidence)
	if err != nil {
		return nil, err
	}
	defer func() { _ = evidence.Close() }()
	assets := []asset{}
	if checkErr := verifyDistributions(ctx, dist, index.Subjects, p); checkErr != nil {
		return nil, checkErr
	}
	for _, record := range index.Subjects {
		assets = append(assets, record.File)
	}
	if checkErr := verifyEvidence(evidence, index); checkErr != nil {
		return nil, checkErr
	}
	assets = append(assets, index.Evidence...)
	indexAsset, err := fileIdentity(evidence, indexFilename)
	if err != nil {
		return nil, refuse("admission-evidence-missing")
	}
	assets = append(assets, indexAsset)
	if checkErr := recheckIndex(evidence, index, indexAsset); checkErr != nil {
		return nil, checkErr
	}
	if err = verifyProducers(ctx, assets, p.Producers, attestations); err != nil {
		return nil, err
	}

	if opts.command == "verify-sdl" {
		if checkErr := verifySDLRelease(ctx, opts, index, p, dist, evidence); checkErr != nil {
			return nil, checkErr
		}
	}
	slices.SortFunc(assets, func(a, b asset) int { return strings.Compare(a.Filename, b.Filename) })
	return assets, nil
}

func verifyDistributions(ctx context.Context, dist *os.Root, subjects []subject, p releaseProfile) error {
	want := map[string]bool{}
	for _, record := range subjects {
		want[record.File.Filename] = true
	}
	if checkErr := exactDirectory(dist, want, "admission-unexpected-distribution"); checkErr != nil {
		return checkErr
	}
	for _, record := range subjects {
		if checkErr := matchAsset(dist, record.File, "admission-subject-missing", "admission-subject-digest-mismatch"); checkErr != nil {
			return checkErr
		}
		if record.Executable != nil {
			if checkErr := verifyArchive(ctx, dist, record, p.Binary); checkErr != nil {
				return checkErr
			}
		}
	}
	return nil
}

func verifyProducers(ctx context.Context, assets []asset, approved []producer, attestations map[string]producer) error {
	for _, record := range assets {
		if checkErr := ctx.Err(); checkErr != nil {
			return checkErr
		}
		identity, ok := attestations[record.SHA256]
		if !ok {
			return refuse("admission-attestation-missing")
		}
		if !slices.Contains(approved, identity) {
			return refuse("admission-attestation-foreign-producer")
		}
	}
	return nil
}

func verifyArchive(ctx context.Context, root *os.Root, record subject, binary string) error {
	file, err := openRegular(root, record.File.Filename)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	digest := sha256.New()
	limited := &io.LimitedReader{R: file, N: artifactLimit + 1}
	entries, err := archive.Tree(ctx, archive.TarGz, io.TeeReader(limited, digest), archive.Limits{Files: 3, Bytes: artifactLimit}, nil)
	if err != nil || len(entries) != 3 {
		return refuse(archiveInvalidCode)
	}
	if hex.EncodeToString(digest.Sum(nil)) != record.File.SHA256 || artifactLimit+1-limited.N != record.File.Size {
		return refuse("admission-subject-digest-mismatch")
	}
	return verifyArchiveEntries(entries, record, binary)
}

func verifyArchiveEntries(entries []archive.Entry, record subject, binary string) error {
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.Kind != archive.Regular || entry.Path != binary && entry.Path != licenseFilename && entry.Path != noticesFilename {
			return refuse(archiveInvalidCode)
		}
		seen[entry.Path] = true
		if entry.Path == binary && (entry.SHA256 != record.Executable.SHA256 || entry.Size != record.Executable.Size || !entry.Executable) {
			return refuse("admission-executable-digest-mismatch")
		}
	}
	if !seen[binary] || !seen[licenseFilename] || !seen[noticesFilename] {
		return refuse(archiveInvalidCode)
	}
	return nil
}

func verifyEvidence(root *os.Root, index releaseIndex) error {
	want := map[string]bool{indexFilename: true}
	for _, record := range index.Evidence {
		want[record.Filename] = true
	}
	if checkErr := exactDirectory(root, want, "admission-unexpected-evidence"); checkErr != nil {
		return checkErr
	}
	for _, record := range index.Evidence {
		if err := verifyEvidenceRecord(root, record, index); err != nil {
			return err
		}
	}
	return nil
}

func verifyEvidenceRecord(root *os.Root, record asset, index releaseIndex) error {
	if checkErr := matchAsset(root, record, "admission-evidence-missing", evidenceDigestMismatchCode); checkErr != nil {
		return checkErr
	}
	data, err := readDocument(root, record.Filename, "admission-evidence-oversized", "admission-evidence-unparsable")
	if err != nil {
		return err
	}
	if digestBytes(data) != record.SHA256 || int64(len(data)) != record.Size {
		return refuse(evidenceDigestMismatchCode)
	}
	if record.Filename == inventoryFilename {
		if checkErr := verifyInventory(data, index); checkErr != nil {
			return checkErr
		}
		return nil
	}
	if checkErr := verifySBOM(data, record.Filename, index.Subjects); checkErr != nil {
		return checkErr
	}
	return nil
}

func recheckIndex(root *os.Root, index releaseIndex, record asset) error {
	data, err := readDocument(root, indexFilename, "admission-evidence-oversized", "evidence-index-unparsable")
	if err != nil {
		return err
	}
	if digestBytes(data) != record.SHA256 || int64(len(data)) != record.Size {
		return refuse(evidenceDigestMismatchCode)
	}
	var current releaseIndex
	if err = decodeDocument(data, &current); err != nil {
		return err
	}
	want, err := json.Marshal(index)
	if err != nil {
		return err
	}
	got, err := json.Marshal(current)
	if err != nil {
		return err
	}
	if !bytes.Equal(got, want) {
		return refuse(evidenceDigestMismatchCode)
	}
	return nil
}

func subjectsEqual(a, b []subject) bool {
	return slices.EqualFunc(a, b, func(a, b subject) bool {
		return a.Role == b.Role && a.File == b.File && (a.Executable == nil && b.Executable == nil || a.Executable != nil && b.Executable != nil && *a.Executable == *b.Executable)
	})
}

func verifyInventory(data []byte, index releaseIndex) error {
	var inventory buildInventory
	if json.Unmarshal(data, &inventory) != nil || inventory.Schema != "raes-go-build-inventory/v1" || !subjectsEqual(inventory.Subjects, index.Subjects) || inventory.Release != index.Release || !maps.Equal(inventory.Policy, index.Policy) {
		return refuse("admission-inventory-subject-mismatch")
	}
	for _, name := range []string{"source-rebuild", "mcp-initialize", "mcp-tools"} {
		if inventory.Smokes[name] != passedStatus {
			return refuse("admission-inventory-subject-mismatch")
		}
	}
	return nil
}

func verifySBOM(data []byte, filename string, subjects []subject) error {
	var doc struct {
		Format   string `json:"bomFormat"`
		Spec     string `json:"specVersion"`
		Metadata struct {
			Component struct {
				Name   string `json:"name"`
				Hashes []struct {
					Algorithm string `json:"alg"`
					Content   string `json:"content"`
				} `json:"hashes"`
			} `json:"component"`
		} `json:"metadata"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return refuse("admission-sbom-foreign-subject")
	}
	for _, record := range subjects {
		if filename == record.File.Filename+".cdx.json" {
			for _, hash := range doc.Metadata.Component.Hashes {
				if hash.Algorithm == "SHA-256" && hash.Content == record.File.SHA256 && doc.Format == "CycloneDX" && doc.Spec == "1.6" && doc.Metadata.Component.Name == record.File.Filename {
					return nil
				}
			}
		}
	}
	return refuse("admission-sbom-foreign-subject")
}

// Verify the source independently before an isolated build can run.
func verifySDLRelease(ctx context.Context, opts options, index releaseIndex, p releaseProfile, dist, evidence *os.Root) error {
	names, err := expectedNames(p, index.Release.Tag)
	if err != nil {
		return err
	}
	source, err := readRegularBytes(dist, names[sourceRole], artifactLimit)
	if err != nil {
		return err
	}
	opts.sourceSHA, opts.tag = index.Release.SourceSHA, index.Release.Tag
	if err = verifySDLSource(ctx, opts, source, true); err != nil {
		return err
	}
	workspace, err := os.MkdirTemp("", "rae-sdl-admission-*")
	if err != nil {
		return refuse(outputUnavailableCode)
	}
	defer func() { _ = os.RemoveAll(workspace) }()
	rebuilt, err := createOutput(filepath.Join(workspace, "dist"))
	if err != nil {
		return err
	}
	defer func() { _ = rebuilt.Close() }()
	opts.command = buildSDLOperation
	result, err := constructArtifacts(ctx, opts, index.Release, p, rebuilt, workspace)
	if err != nil {
		return err
	}
	if (result.subjects == nil) != (index.Subjects == nil) || !subjectsEqual(result.subjects, index.Subjects) {
		return refuse(sdlInventoryMismatch)
	}
	return verifySDLRebuiltSBOM(result, index.Release.Tag, p, evidence)
}

func verifySDLRebuiltSBOM(result buildResult, tag string, p releaseProfile, evidence *os.Root) error {
	version, err := releaseVersion(tag, p)
	if err != nil {
		return err
	}
	for _, record := range result.subjects {
		info := result.info
		if record.Role == sourceRole {
			info, err = sourceModuleInfo(info, result.mod, result.sum)
			if err != nil {
				return err
			}
		}
		expected, err := renderSBOM(record, version, info, result.mod, result.sum, result.graph)
		if err != nil {
			return err
		}
		actual, err := readRegularBytes(evidence, record.File.Filename+".cdx.json", evidenceLimit)
		if err != nil || !bytes.Equal(actual, append(expected, '\n')) {
			return refuse("admission-sbom-foreign-subject")
		}
	}
	return nil
}
