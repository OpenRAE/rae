package governance

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

const (
	machineX8664 = "x86-64"
	archARM64    = "arm64"
	// sourceSnapshotProfile is the profile of reviewed source snapshots.
	sourceSnapshotProfile = "source-snapshot"
)

type lockedRawObject struct {
	path, digest string
	size         json.Number
}
type sourceSelection struct {
	url string
	raw lockedRawObject
}

// selectSourceSnapshot selects one reviewed vocabulary snapshot through the
// general selector, then admits only a source-snapshot carrier.
func selectSourceSnapshot(r *repository, id, version string) (sourceSelection, error) {
	request := ArtifactRequest{ArtifactID: id, Version: version, PlatformID: "source-any", ProfileID: sourceSnapshotProfile}
	selection, err := selectArtifact(r, request)
	if errors.Is(err, errSchemaPattern) {
		return sourceSelection{}, err
	}
	if err != nil {
		return sourceSelection{}, errArtifactSelection
	}
	if gateErr := gateSelection(selection, request); gateErr != nil {
		return sourceSelection{}, gateErr
	}
	if selection.Class() != artifactClassSourceSnapshot {
		return sourceSelection{}, artifactPolicyError("native vocabulary acquisition requires a source-snapshot selection")
	}
	platform := selection.platform()
	if platform.get("installed_tree") != nil || platform.get("oci_graph") != nil || platform.get("installed_identity") != nil {
		return sourceSelection{}, artifactPolicyError("native vocabulary acquisition does not admit installation or OCI selections")
	}
	urls, valid := stringList(platform.get("source_urls"), true)
	raws := toolingList(platform.get("raw_manifest"))
	if !valid || len(urls) != 1 || len(raws) != 1 {
		return sourceSelection{}, errArtifactSelection
	}
	raw, err := lockedManifestObject(object(raws[0]))
	if err != nil {
		return sourceSelection{}, err
	}
	return sourceSelection{urls[0], raw}, nil
}

func normalizeArtifactPlatform(value string) string {
	value = strings.ReplaceAll(strings.ToLower(strings.TrimFunc(value, pythonWhitespace)), "_", "-")
	parts := []string{}
	for part := range strings.SplitSeq(value, "-") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	if slices.Contains([]string{"darwin", "mac", "osx"}, parts[0]) {
		parts[0] = "macos"
	}
	if len(parts) > 1 {
		arch := strings.Join(parts[1:], "-")
		switch arch {
		case "64-bit", "amd64", "x64", machineX8664:
			arch = machineX8664
		case "aarch64":
			arch = archARM64
		}
		parts = []string{parts[0], arch}
	}
	return strings.ReplaceAll(strings.Join(parts, "-"), machineX8664, "x86_64")
}

func lockedManifestObject(raw *mapping) (lockedRawObject, error) {
	path, pathOK := raw.get("path").(string)
	digest, digestOK := raw.get("sha256").(string)
	size, sizeOK := raw.get("size").(json.Number)
	bytes, err := hex.DecodeString(digest)
	if !pathOK || !portableRelativePath(path) || !digestOK || err != nil || len(bytes) != 32 || strings.ToLower(digest) != digest || !sizeOK || strings.HasPrefix(string(size), "-") || size == "0" {
		return lockedRawObject{}, errArtifactSelection
	}
	return lockedRawObject{path, digest, size}, nil
}
