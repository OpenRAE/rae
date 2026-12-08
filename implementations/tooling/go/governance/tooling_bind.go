package governance

import (
	"errors"
	"math/big"
	"regexp"
	"slices"
)

// The acquisition gate's refusals. A consumer checks a selection again before
// any cache access, transfer, installation or execution.
const (
	gatePrefix           = "development artifact policy failed before acquisition: "
	errGateRejected      = artifactPolicyError(gatePrefix + "selection rejected")
	errGateResponse      = artifactPolicyError(gatePrefix + "invalid selection response")
	errGateHostResponse  = artifactPolicyError(gatePrefix + "invalid host selection response")
	errGateEntry         = artifactPolicyError(gatePrefix + "invalid manifest entry")
	errGatePath          = artifactPolicyError(gatePrefix + "invalid manifest path")
	errGateDigest        = artifactPolicyError(gatePrefix + "invalid manifest digest")
	errGateSize          = artifactPolicyError(gatePrefix + "invalid manifest size")
	errGateExecutable    = artifactPolicyError(gatePrefix + "invalid executable intent")
	errGateIdentity      = artifactPolicyError(gatePrefix + "invalid installed identity")
	errGateInstalledTree = artifactPolicyError(gatePrefix + "invalid installed tree")
)

var (
	sha256Pattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	ociDigestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	treeCountFloors  = []treeCountFloor{{"file_count", 1}, {"directory_count", 1}, {"symlink_count", 0}, {"expanded_bytes", 1}} //nolint:gochecknoglobals // Fixed reference tree count floors.
)

// treeCountFloor is the least admitted value of one installed tree count.
type treeCountFloor struct {
	key     string
	minimum int64
}

// Bind returns an exact selection for a consumer. It adds the acquisition
// gate's checks to SelectArtifact: the exact platform string, closed manifest
// entries and one installed shape.
func Bind(root string, request ArtifactRequest) (Selection, error) {
	selection, err := SelectArtifact(root, request)
	if err != nil {
		if _, refused := errors.AsType[selectionError](err); refused {
			return Selection{}, errGateRejected
		}
		return Selection{}, err
	}
	if err := gateSelection(selection, request); err != nil {
		return Selection{}, err
	}
	return selection, nil
}

func gateSelection(selection Selection, request ArtifactRequest) error {
	document := selection.document
	source, platform := object(document.get("source")), object(document.get("platform"))
	if source == nil || platform == nil {
		return errGateResponse
	}
	fields, ok := gateResponseFields(document, source, platform)
	if !ok {
		return errGateResponse
	}
	if err := gateEntries(fields.raws); err != nil {
		return err
	}
	installedShape, err := gateInstalledShape(fields.class, platform)
	if err != nil {
		return err
	}
	if !document.has("artifact_id") || !document.has("version") || !platform.has("platform_id") || !source.has("repository") || !source.has("release") {
		return errGateResponse
	}
	if err := gateTree(platform.get("installed_tree")); err != nil {
		return err
	}
	if !gateSelectionMatches(fields, document, source, platform, request) || !installedShape {
		return errGateResponse
	}
	return nil
}

// gateFields holds the typed response fields that the gate checks.
type gateFields struct {
	raws     []any
	urls     []string
	policies []string
	class    string
}

// gateResponseFields reads the closed response fields and their types.
func gateResponseFields(document, source, platform *mapping) (gateFields, bool) {
	for _, key := range []string{"raw_manifest", "source_urls"} {
		if !platform.has(key) {
			return gateFields{}, false
		}
	}
	if !source.has("locator_refs") || !document.has("policy_refs") || !document.has("artifact_class") {
		return gateFields{}, false
	}
	raws, rawList := platform.get("raw_manifest").([]any)
	urls, urlsValid := stringList(platform.get("source_urls"), true)
	refs, refsValid := stringList(source.get("locator_refs"), true)
	policies, policiesValid := stringList(document.get("policy_refs"), true)
	class, classText := document.get("artifact_class").(string)
	if !rawList || !urlsValid || !refsValid || len(refs) != len(urls) || !policiesValid || !classText || class == "" {
		return gateFields{}, false
	}
	return gateFields{raws: raws, urls: urls, policies: policies, class: class}, true
}

// gateInstalledShape checks the installed identity of an OCI image, or the
// installed manifest of another class, and reports whether it has a shape.
func gateInstalledShape(class string, platform *mapping) (bool, error) {
	if class == artifactClassOCIImage {
		if !platform.has("installed_identity") {
			return false, errGateResponse
		}
		if err := gateIdentity(platform.get("installed_identity")); err != nil {
			return false, err
		}
		if err := gateOCIGraph(platform.get("oci_graph")); err != nil {
			return false, err
		}
		return true, nil
	}
	if !platform.has("installed_manifest") {
		return false, errGateResponse
	}
	installed, ok := platform.get("installed_manifest").([]any)
	if !ok {
		return false, errGateResponse
	}
	if err := gateEntries(installed); err != nil {
		return false, err
	}
	return len(installed) > 0, nil
}

// gateSelectionMatches reports whether the response names the requested
// identity and profile and has every required value.
func gateSelectionMatches(fields gateFields, document, source, platform *mapping, request ArtifactRequest) bool {
	if !source.has("asset") || !platform.has("profile_ids") {
		return false
	}
	profiles, profileList := platform.get("profile_ids").([]any)
	identity := document.get("artifact_id") == request.ArtifactID && document.get("version") == request.Version &&
		platform.get("platform_id") == request.PlatformID
	scalars := []any{platform.get("platform_id"), source.get("repository"), source.get("release"), source.get("asset"), fields.class}
	return identity && profileList && slices.ContainsFunc(profiles, func(v any) bool { return v == request.ProfileID }) &&
		len(fields.urls) > 0 && len(fields.raws) > 0 && len(fields.policies) > 0 && nonEmptyTexts(scalars)
}

func nonEmptyTexts(values []any) bool {
	for _, value := range values {
		if text, ok := value.(string); !ok || text == "" {
			return false
		}
	}
	return true
}

func gateEntries(values []any) error {
	for _, value := range values {
		entry := object(value)
		if entry == nil {
			return errGateEntry
		}
		if path, ok := entry.get("path").(string); !ok || !portableRelativePath(path) {
			return errGatePath
		}
		if digest, ok := entry.get("sha256").(string); !ok || !sha256Pattern.MatchString(digest) {
			return errGateDigest
		}
		if size, ok := pythonInteger(entry.get("size"), false); !ok || size.Sign() < 1 {
			return errGateSize
		}
		if _, ok := lookup(entry, "executable", false).(bool); !ok {
			return errGateExecutable
		}
	}
	return nil
}

func gateIdentity(value any) error {
	identity := object(value)
	if identity == nil {
		return errGateIdentity
	}
	for _, key := range []string{"implementation", keyVersion, "abi", "target"} {
		if text, ok := identity.get(key).(string); !ok || text == "" {
			return errGateIdentity
		}
	}
	return nil
}

func gateTree(value any) error {
	if value == nil {
		return nil
	}
	tree := object(value)
	if tree == nil || tree.size() != len(treeCountFloors)+2 || !tree.has("format") || !tree.has("manifest_sha256") {
		return errGateInstalledTree
	}
	if format := tree.get("format"); format != "tar.gz" && format != "deb" {
		return errGateInstalledTree
	}
	if digest, ok := tree.get("manifest_sha256").(string); !ok || !sha256Pattern.MatchString(digest) {
		return errGateInstalledTree
	}
	for _, floor := range treeCountFloors {
		count, ok := pythonInteger(tree.get(floor.key), false)
		if !tree.has(floor.key) || !ok || count.Cmp(big.NewInt(floor.minimum)) < 0 {
			return errGateInstalledTree
		}
	}
	return nil
}

func gateOCIGraph(value any) error {
	if value == nil {
		return nil
	}
	graph := object(value)
	if graph == nil {
		return errGateResponse
	}
	architecture, archText := graph.get("architecture").(string)
	system, systemText := graph.get("os").(string)
	variant := graph.get("variant")
	variantText, variantIsText := variant.(string)
	if !archText || architecture == "" || !systemText || system == "" || variant != nil && (!variantIsText || variantText == "") {
		return errGateResponse
	}
	for _, name := range []string{"index", "manifest", "config"} {
		if !ociDescriptor(graph.get(name)) {
			return errGateResponse
		}
	}
	layers, ok := graph.get("layers").([]any)
	if !ok || len(layers) == 0 || slices.ContainsFunc(layers, func(layer any) bool { return !ociDescriptor(layer) }) {
		return errGateResponse
	}
	diffs, ok := graph.get("diff_ids").([]any)
	if !ok || len(diffs) == 0 || slices.ContainsFunc(diffs, func(item any) bool { return !ociDigest(item) }) {
		return errGateResponse
	}
	return nil
}

func ociDigest(value any) bool {
	text, ok := value.(string)
	return ok && ociDigestPattern.MatchString(text)
}

func ociDescriptor(value any) bool {
	descriptor := object(value)
	size, ok := pythonInteger(descriptor.get("size"), false)
	return descriptor != nil && ociDigest(descriptor.get("digest")) && ok && size.Sign() >= 1
}

// BindHost returns a host selection for a consumer, with the acquisition
// gate's closed response checks.
func BindHost(root, hostProfileID string) (HostSelection, error) {
	selection, err := SelectHost(root, hostProfileID)
	if err != nil {
		if _, refused := errors.AsType[selectionError](err); refused {
			return HostSelection{}, errGateRejected
		}
		return HostSelection{}, err
	}
	if !gateHost(selection, hostProfileID) {
		return HostSelection{}, errGateHostResponse
	}
	return selection, nil
}

func gateHost(selection HostSelection, hostProfileID string) bool {
	host := selection.host
	if host.get("host_profile_id") != hostProfileID || len(selection.artifacts) == 0 || !sha256Pattern.MatchString(selection.digest) {
		return false
	}
	expected, valid := stringList(host.get("bootstrap_payload_ids"), true)
	selected := []string{}
	for _, artifact := range selection.artifacts {
		selected = append(selected, artifact.ArtifactID())
	}
	sortedExpected, sortedSelected := slices.Sorted(slices.Values(expected)), slices.Sorted(slices.Values(selected))
	if !valid || slices.Contains(selected, "") || !slices.Equal(sortedExpected, sortedSelected) || len(slices.Compact(sortedSelected)) != len(selected) {
		return false
	}
	for _, artifact := range selection.artifacts {
		if !gateHostArtifact(artifact, host, hostProfileID) {
			return false
		}
	}
	return true
}

func gateHostArtifact(artifact Selection, host *mapping, hostProfileID string) bool {
	document := artifact.document
	source, platform := object(document.get("source")), object(document.get("platform"))
	if source == nil || platform == nil {
		return false
	}
	raws, rawList := platform.get("raw_manifest").([]any)
	installed, installedList := lookup(platform, "installed_manifest", []any{}).([]any)
	urls, urlsValid := stringList(platform.get("source_urls"), true)
	scoped, scopedValid := stringList(lookup(platform, "host_profile_ids", []any{}), true)
	policies, policiesValid := stringList(document.get("policy_refs"), true)
	if !rawList || !installedList || !urlsValid || len(urls) == 0 || !scopedValid || !policiesValid || len(policies) == 0 {
		return false
	}
	if gateEntries(raws) != nil || gateEntries(installed) != nil {
		return false
	}
	identity := object(platform.get("installed_identity"))
	installedShape := len(installed) > 0 || identity != nil && publicationEqual(identity.get("version"), document.get("version"))
	scalars := []any{document.get("artifact_id"), document.get("artifact_class"), document.get("version"),
		source.get("repository"), source.get("release"), platform.get("platform_id")}
	return publicationEqual(platform.get("platform_id"), host.get("platform_id")) &&
		(len(scoped) == 0 || slices.Contains(scoped, hostProfileID)) && len(raws) > 0 && installedShape && nonEmptyTexts(scalars)
}

// LockedVersion returns the version of the one lock entry for an artifact,
// after the whole lock passes its schema. Consumers bind that exact version.
func LockedVersion(root, artifactID string) (string, error) {
	versions, err := LockedVersions(root, artifactID)
	if err != nil {
		return "", err
	}
	if len(versions) != 1 {
		return "", errGateRejected
	}
	return versions[0], nil
}

// LockedVersions returns the versions of every lock entry for an artifact, in
// lock order, after the whole lock passes its schema. A schema pattern outside
// the supported profile keeps its configuration error.
func LockedVersions(root, artifactID string) ([]string, error) {
	r, err := openRepository(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.root.Close() }()
	lock, err := readToolingDocument(r, artifactLockPath)
	if err != nil {
		return nil, errGateRejected
	}
	if err := validateToolingRecord(r, lock, artifactLockPath, ""); err != nil {
		if errors.Is(err, errSchemaPattern) {
			return nil, err
		}
		return nil, errGateRejected
	}
	versions := []string{}
	for _, value := range toolingList(lock.get("artifacts")) {
		artifact := object(value)
		if version, ok := artifact.get("version").(string); ok && artifact.get("artifact_id") == artifactID {
			versions = append(versions, version)
		}
	}
	return versions, nil
}

// ContainerHostProfiles returns the host profiles that name a development
// base image on the normalized platform, from the bounded profiles authority.
func ContainerHostProfiles(root, platformID string) ([]string, error) {
	r, err := openRepository(root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.root.Close() }()
	profiles, err := readToolingDocument(r, artifactProfilesPath)
	if err != nil {
		return nil, err
	}
	matches := []string{}
	for _, value := range toolingList(profiles.get("host_profiles")) {
		host := object(value)
		if _, named := host.get("base_image_artifact_ref").(string); !named {
			continue
		}
		if normalizeArtifactPlatform(pythonStr(lookup(host, "platform_id", ""))) == normalizeArtifactPlatform(platformID) {
			matches = append(matches, pythonStr(host.get("host_profile_id")))
		}
	}
	return matches, nil
}
