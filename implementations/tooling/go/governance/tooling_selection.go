package governance

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
)

// ArtifactRequest names one exact artifact selection.
type ArtifactRequest struct {
	ArtifactID string
	Version    string
	PlatformID string
	ProfileID  string
}

// LockedObject is one locked raw or installed object.
type LockedObject struct {
	Path       string
	SHA256     string
	Size       int64
	Executable bool
}

// LockedTree is the locked identity of a complete installed tree.
type LockedTree struct {
	Format         string
	ManifestSHA256 string
	FileCount      int64
	DirectoryCount int64
	SymlinkCount   int64
	ExpandedBytes  int64
}

// InstalledIdentity is the locked identity of a bootstrap payload.
type InstalledIdentity struct {
	Implementation string
	Version        string
	ABI            string
	Target         string
}

// Locator is one reviewed locator reference and its URL.
type Locator struct {
	Ref string
	URL string
}

// Selection is one artifact selection that passed the whole lock and
// admission validation and the semantic checks of its dependency closure.
// Only SelectArtifact and SelectHost make one.
type Selection struct{ document *mapping }

// HostProfile is a host profile that passed its schema.
type HostProfile struct {
	ID                       string
	PlatformID               string
	NativeFamily             string
	BaseImageIdentity        string
	BaseImageArtifactRef     string
	NativeRepositoryIdentity string
	ProofSupport             string
	TrustRootRefs            []string
	BootstrapPayloadIDs      []string
	RequiredCapabilityIDs    []string
	PrerequisitePackageIDs   []string
}

// HostSelection is one host profile and its exact bootstrap selections.
type HostSelection struct {
	host      *mapping
	artifacts []Selection
	digest    string
}

// keyVersion is the version field of a lock entry and an installed identity.
const keyVersion = "version"

const (
	errSelectionMatch  = selectionError("requested artifact version, platform, and profile must resolve to exactly one reviewed lock entry")
	errHostMatch       = selectionError("requested host profile must resolve to exactly one reviewed entry")
	errClosureEntry    = selectionError("selected artifact or dependency must resolve to exactly one lock entry")
	errClosurePlatform = selectionError("selected artifact platform must resolve to exactly one lock entry")
	errClosureProfile  = selectionError("selected artifact profile must resolve to exactly one entry")
)

// SelectArtifact returns the one lock entry for the exact artifact, version,
// normalized platform and profile.
func SelectArtifact(root string, request ArtifactRequest) (Selection, error) {
	r, err := openRepository(root)
	if err != nil {
		return Selection{}, err
	}
	defer func() { _ = r.root.Close() }()
	return selectArtifact(r, request)
}

func selectArtifact(r *repository, request ArtifactRequest) (Selection, error) {
	documents, err := selectedArtifactDocuments(r, []string{request.ArtifactID}, request.PlatformID, "", nil)
	if err != nil {
		return Selection{}, err
	}
	canonical := normalizeArtifactPlatform(request.PlatformID)
	matches := []Selection{}
	for _, value := range toolingList(documents[artifactLockPath].get("artifacts")) {
		artifact := object(value)
		if artifact.get("artifact_id") != request.ArtifactID || artifact.get("version") != request.Version {
			continue
		}
		for _, platformValue := range toolingList(artifact.get("platforms")) {
			platform := object(platformValue)
			name, ok := platform.get("platform_id").(string)
			if ok && normalizeArtifactPlatform(name) == canonical && slices.Contains(stringSet(platform.get("profile_ids")), request.ProfileID) {
				matches = append(matches, newSelection(artifact, platform, false))
			}
		}
	}
	if len(matches) != 1 {
		return Selection{}, errSelectionMatch
	}
	return matches[0], nil
}

func newSelection(artifact, platform *mapping, host bool) Selection {
	document := newMapping()
	for _, key := range []string{"artifact_id", "artifact_class", keyVersion} {
		document.set(key, artifact.get(key))
	}
	if host {
		document.set("support_level", lookup(artifact, "support_level", "blocking"))
	}
	document.set("policy_refs", artifact.get("policy_refs"))
	document.set("source", artifact.get("source"))
	document.set("platform", platform)
	return Selection{document: document}
}

// SelectHost returns one host profile and the exact selection of each of its
// bootstrap payloads.
func SelectHost(root, hostProfileID string) (HostSelection, error) {
	r, err := openRepository(root)
	if err != nil {
		return HostSelection{}, err
	}
	defer func() { _ = r.root.Close() }()
	return selectHost(r, hostProfileID)
}

func selectHost(r *repository, hostProfileID string) (HostSelection, error) {
	profiles, err := readToolingDocument(r, artifactProfilesPath)
	if err != nil {
		return HostSelection{}, err
	}
	host, err := uniqueHost(profiles, hostProfileID)
	if err != nil {
		return HostSelection{}, err
	}
	if validateErr := validateToolingRecord(r, host, artifactProfilesPath, "hostProfile"); validateErr != nil {
		return HostSelection{}, validateErr
	}
	payloads := stringSet(host.get("bootstrap_payload_ids"))
	platform := pythonStr(host.get("platform_id"))
	documents, err := selectedArtifactDocuments(r, payloads, platform, hostProfileID, profiles)
	if err != nil {
		return HostSelection{}, err
	}
	selection := HostSelection{host: host}
	for _, id := range payloads {
		payload, payloadErr := hostPayloadSelection(documents, id, platform, hostProfileID)
		if payloadErr != nil {
			return HostSelection{}, payloadErr
		}
		selection.artifacts = append(selection.artifacts, payload)
	}
	digest, err := hostPolicyDigest(host, documents)
	if err != nil {
		return HostSelection{}, err
	}
	selection.digest = digest
	return selection, nil
}

// uniqueHost returns the one host profile with the requested identifier.
func uniqueHost(profiles *mapping, hostProfileID string) (*mapping, error) {
	hosts := []*mapping{}
	for _, value := range toolingList(profiles.get("host_profiles")) {
		if host := object(value); host != nil && host.get("host_profile_id") == hostProfileID {
			hosts = append(hosts, host)
		}
	}
	if len(hosts) != 1 {
		return nil, errHostMatch
	}
	return hosts[0], nil
}

// hostPayloadSelection returns the one selection of a bootstrap payload on
// the host platform.
func hostPayloadSelection(documents toolingDocuments, id, platform, hostProfileID string) (Selection, error) {
	matches := []Selection{}
	for _, value := range toolingList(documents[artifactLockPath].get("artifacts")) {
		artifact := object(value)
		if artifact.get("artifact_id") != id {
			continue
		}
		for _, platformValue := range toolingList(artifact.get("platforms")) {
			candidate := object(platformValue)
			if hostPlatformMatches(candidate, platform, hostProfileID) {
				matches = append(matches, newSelection(artifact, candidate, true))
			}
		}
	}
	if len(matches) != 1 {
		return Selection{}, selectionError("host profile must resolve exactly one reviewed " + id + " payload")
	}
	return matches[0], nil
}

func hostPlatformMatches(platform *mapping, hostPlatform, hostProfileID string) bool {
	if platform == nil || normalizeArtifactPlatform(pythonStr(lookup(platform, "platform_id", ""))) != normalizeArtifactPlatform(hostPlatform) {
		return false
	}
	scoped := stringSet(platform.get("host_profile_ids"))
	return len(scoped) == 0 || slices.Contains(scoped, hostProfileID)
}

// selectedArtifactDocuments validates the whole lock and admission policy,
// then runs the semantic checks on the selected transitive dependency closure
// only. Repository configuration outside these authorities is not an input.
func selectedArtifactDocuments(r *repository, ids []string, platform, hostProfileID string, profiles *mapping) (toolingDocuments, error) {
	lock, err := validatedAuthority(r, artifactLockPath)
	if err != nil {
		return nil, err
	}
	admission, err := validatedAuthority(r, artifactAdmissionPath)
	if err != nil {
		return nil, err
	}
	if profiles == nil {
		if profiles, err = readToolingDocument(r, artifactProfilesPath); err != nil {
			return nil, err
		}
	}
	selected, err := selectedClosure(lock, ids, platform, hostProfileID)
	if err != nil {
		return nil, err
	}
	selectedProfiles, err := closureProfiles(r, profiles, selected)
	if err != nil {
		return nil, err
	}
	projected := mappingCopy(lock)
	rows := []any{}
	for _, id := range slices.Sorted(mapKeysOf(selected)) {
		rows = append(rows, selected[id])
	}
	projected.set("artifacts", rows)
	profileDocument := newMapping()
	profileDocument.set("profiles", selectedProfiles)
	documents := toolingDocuments{artifactLockPath: projected, artifactProfilesPath: profileDocument, artifactAdmissionPath: admission}
	if findings := lockArtifactFindings(r, documents); len(findings) > 0 {
		return nil, closureIntegrityError(findings)
	}
	return documents, nil
}

// validatedAuthority reads one authority and validates the whole document
// against its schema.
func validatedAuthority(r *repository, name string) (*mapping, error) {
	document, err := readToolingDocument(r, name)
	if err != nil {
		return nil, err
	}
	if err := validateToolingRecord(r, document, name, ""); err != nil {
		return nil, err
	}
	return document, nil
}

// selectedClosure walks the transitive dependency closure of the requested
// artifacts and returns each artifact projected onto its one platform.
func selectedClosure(lock *mapping, ids []string, platform, hostProfileID string) (map[string]*mapping, error) {
	selected := map[string]*mapping{}
	pending := slices.Clone(ids)
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if selected[id] != nil {
			continue
		}
		artifact, err := closureArtifact(lock, id, platform, hostProfileID)
		if err != nil {
			return nil, err
		}
		selected[id] = artifact
		platformRow := object(toolingList(artifact.get("platforms"))[0])
		pending = append(pending, stringSet(platformRow.get("dependencies"))...)
	}
	return selected, nil
}

// closureIntegrityError names the sorted, distinct rules of the findings.
func closureIntegrityError(findings []Finding) error {
	rules := []string{}
	for _, item := range findings {
		rules = append(rules, item.RuleID)
	}
	slices.Sort(rules)
	return selectionError("selected artifact integrity policy is invalid: " + strings.Join(slices.Compact(rules), ", "))
}

func mapKeysOf[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for key := range m {
			if !yield(key) {
				return
			}
		}
	}
}

func closureArtifact(lock *mapping, id, platform, hostProfileID string) (*mapping, error) {
	matches := []*mapping{}
	for _, value := range toolingList(lock.get("artifacts")) {
		if artifact := object(value); artifact.get("artifact_id") == id {
			matches = append(matches, artifact)
		}
	}
	if len(matches) != 1 {
		return nil, errClosureEntry
	}
	platforms := []any{}
	for _, value := range toolingList(matches[0].get("platforms")) {
		candidate := object(value)
		name, _ := candidate.get("platform_id").(string)
		if normalizeArtifactPlatform(name) != normalizeArtifactPlatform(platform) {
			continue
		}
		scoped := stringSet(candidate.get("host_profile_ids"))
		if hostProfileID == "" || len(scoped) == 0 || slices.Contains(scoped, hostProfileID) {
			platforms = append(platforms, candidate)
		}
	}
	if len(platforms) != 1 {
		return nil, errClosurePlatform
	}
	artifact := mappingCopy(matches[0])
	artifact.set("platforms", platforms)
	return artifact, nil
}

func closureProfiles(r *repository, profiles *mapping, selected map[string]*mapping) ([]any, error) {
	ids := []string{}
	for _, artifact := range selected {
		for _, platform := range toolingList(artifact.get("platforms")) {
			ids = append(ids, stringSet(object(platform).get("profile_ids"))...)
		}
	}
	slices.Sort(ids)
	result := []any{}
	for _, id := range slices.Compact(ids) {
		projected, err := closureProfile(r, profiles, id, selected)
		if err != nil {
			return nil, err
		}
		result = append(result, projected)
	}
	return result, nil
}

// closureProfile returns the one validated profile with the identifier,
// with its supported artifacts limited to the selected closure.
func closureProfile(r *repository, profiles *mapping, id string, selected map[string]*mapping) (*mapping, error) {
	matches := []*mapping{}
	for _, value := range toolingList(profiles.get("profiles")) {
		if profile := object(value); profile != nil && profile.get("profile_id") == id {
			matches = append(matches, profile)
		}
	}
	if len(matches) != 1 {
		return nil, errClosureProfile
	}
	if err := validateToolingRecord(r, matches[0], artifactProfilesPath, "artifactProfile"); err != nil {
		return nil, err
	}
	projected := mappingCopy(matches[0])
	supported := []any{}
	for _, artifact := range stringSet(matches[0].get("supported_artifact_ids")) {
		if selected[artifact] != nil {
			supported = append(supported, artifact)
		}
	}
	projected.set("supported_artifact_ids", supported)
	return projected, nil
}

// hostPolicyDigest hashes the host and its selected inputs in the default
// Python json.dumps form with sorted keys.
func hostPolicyDigest(host *mapping, documents toolingDocuments) (string, error) {
	inputs := newMapping()
	for _, name := range []string{artifactLockPath, artifactProfilesPath, artifactAdmissionPath} {
		inputs.set(name, documents[name])
	}
	value := newMapping()
	value.set("host", host)
	value.set("inputs", inputs)
	compact, err := asciiJSON(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(PythonSpacedJSON(compact))
	return hex.EncodeToString(sum[:]), nil
}

// asciiJSON writes the compact, sorted, ASCII-escaped Python form.
func asciiJSON(value any) ([]byte, error) {
	data, err := publicationJSON(value)
	if err != nil {
		return nil, err
	}
	return canonjson.Sorted(data, true)
}

// PythonSpacedJSON inserts Python's default ", " and ": " separators outside
// the strings of compact JSON, as json.dumps writes without separators.
func PythonSpacedJSON(compact []byte) []byte {
	out := make([]byte, 0, len(compact)+len(compact)/4)
	inString, escaped := false, false
	for _, b := range compact {
		out = append(out, b)
		switch {
		case escaped:
			escaped = false
		case inString && b == '\\':
			escaped = true
		case b == '"':
			inString = !inString
		case !inString && (b == ',' || b == ':'):
			out = append(out, ' ')
		}
	}
	return out
}

// ToolingPolicyDigest hashes every canonical policy authority and the retained
// Python resolution authorities, without hashing result records.
func ToolingPolicyDigest(root string) (string, error) {
	r, err := openRepository(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.root.Close() }()
	paths := append(slices.Clone(toolingPolicyPaths), licenseSnapshotPath)
	for _, name := range toolingPolicyPaths {
		paths = append(paths, toolingSchemas[name])
	}
	slices.Sort(paths)
	digest := sha256.New()
	for _, name := range paths {
		document, err := readToolingDocument(r, name)
		if err != nil {
			return "", err
		}
		encoded, err := asciiJSON(document)
		if err != nil {
			return "", err
		}
		writeFramed(digest, name, encoded)
	}
	for _, name := range []string{"implementations/python/pyproject.toml", "implementations/python/uv.lock",
		"implementations/tooling/python/pyproject.toml", "implementations/tooling/python/uv.lock", "implementations/tooling/python/build-constraints.txt"} {
		info, err := r.root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		payload, err := r.root.ReadFile(name)
		if err != nil {
			return "", err
		}
		writeFramed(digest, name, payload)
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func writeFramed(digest io.Writer, name string, payload []byte) {
	var length [8]byte
	binary.BigEndian.PutUint64(length[:], uint64(len(name)))
	_, _ = digest.Write(length[:])
	_, _ = digest.Write([]byte(name))
	binary.BigEndian.PutUint64(length[:], uint64(len(payload)))
	_, _ = digest.Write(length[:])
	_, _ = digest.Write(payload)
}

// MarshalJSON returns the reference selection bytes: compact, sorted keys and
// ASCII escapes.
func (s Selection) MarshalJSON() ([]byte, error) { return asciiJSON(s.document) }

// MarshalJSON returns the reference host selection bytes.
func (h HostSelection) MarshalJSON() ([]byte, error) {
	artifacts := make([]any, len(h.artifacts))
	for i, item := range h.artifacts {
		artifacts[i] = item.document
	}
	value := newMapping()
	value.set("host_profile", h.host)
	value.set("artifacts", artifacts)
	value.set("policy_sha256", h.digest)
	return asciiJSON(value)
}

func (s Selection) text(key string) string {
	value, _ := s.document.get(key).(string)
	return value
}

func (s Selection) platform() *mapping { return object(s.document.get("platform")) }

// ArtifactID returns the selected artifact identifier.
func (s Selection) ArtifactID() string { return s.text("artifact_id") }

// Class returns the artifact class.
func (s Selection) Class() string { return s.text("artifact_class") }

// Version returns the locked version.
func (s Selection) Version() string { return s.text("version") }

// SupportLevel returns the host support level, or the empty string for an
// artifact selection.
func (s Selection) SupportLevel() string { return s.text("support_level") }

// PlatformID returns the exact locked platform identifier.
func (s Selection) PlatformID() string {
	value, _ := s.platform().get("platform_id").(string)
	return value
}

// PolicyRefs returns the admission policy references in lock order.
func (s Selection) PolicyRefs() []string {
	values, _ := stringList(s.document.get("policy_refs"), false)
	return values
}

// Release returns the locked source release.
func (s Selection) Release() string {
	value, _ := object(s.document.get("source")).get("release").(string)
	return value
}

// Locators returns each ordered locator reference with its URL.
func (s Selection) Locators() []Locator {
	refs, _ := stringList(object(s.document.get("source")).get("locator_refs"), false)
	urls, _ := stringList(s.platform().get("source_urls"), false)
	result := []Locator{}
	for i := range min(len(refs), len(urls)) {
		result = append(result, Locator{Ref: refs[i], URL: urls[i]})
	}
	return result
}

// Raw returns the locked raw objects.
func (s Selection) Raw() []LockedObject { return lockedObjects(s.platform().get("raw_manifest")) }

// Installed returns the locked installed objects.
func (s Selection) Installed() []LockedObject {
	return lockedObjects(s.platform().get("installed_manifest"))
}

func lockedObjects(value any) []LockedObject {
	result := []LockedObject{}
	for _, item := range toolingList(value) {
		entry := object(item)
		path, _ := entry.get("path").(string)
		digest, _ := entry.get("sha256").(string)
		executable, _ := entry.get("executable").(bool)
		result = append(result, LockedObject{Path: path, SHA256: digest, Size: integerField(entry.get("size")), Executable: executable})
	}
	return result
}

func integerField(value any) int64 {
	number, _ := value.(json.Number)
	result, _ := strconv.ParseInt(string(number), 10, 64)
	return result
}

// Tree returns the locked complete-tree identity, if the platform has one.
func (s Selection) Tree() (LockedTree, bool) {
	tree := object(s.platform().get("installed_tree"))
	if tree == nil {
		return LockedTree{}, false
	}
	format, _ := tree.get("format").(string)
	manifest, _ := tree.get("manifest_sha256").(string)
	return LockedTree{Format: format, ManifestSHA256: manifest, FileCount: integerField(tree.get("file_count")),
		DirectoryCount: integerField(tree.get("directory_count")), SymlinkCount: integerField(tree.get("symlink_count")),
		ExpandedBytes: integerField(tree.get("expanded_bytes"))}, true
}

// Identity returns the locked installed identity, if the platform has one.
func (s Selection) Identity() (InstalledIdentity, bool) {
	identity := object(s.platform().get("installed_identity"))
	if identity == nil {
		return InstalledIdentity{}, false
	}
	text := func(key string) string {
		value, _ := identity.get(key).(string)
		return value
	}
	return InstalledIdentity{Implementation: text("implementation"), Version: text("version"), ABI: text("abi"), Target: text("target")}, true
}

// Profile returns the validated host profile.
func (h HostSelection) Profile() HostProfile {
	text := func(key string) string {
		value, _ := h.host.get(key).(string)
		return value
	}
	list := func(key string) []string {
		values, _ := stringList(h.host.get(key), false)
		return values
	}
	return HostProfile{ID: text("host_profile_id"), PlatformID: text("platform_id"), NativeFamily: text("native_family"),
		BaseImageIdentity: text("base_image_identity"), BaseImageArtifactRef: text("base_image_artifact_ref"),
		NativeRepositoryIdentity: text("native_repository_identity"), ProofSupport: text("proof_support"),
		TrustRootRefs: list("trust_root_refs"), BootstrapPayloadIDs: list("bootstrap_payload_ids"),
		RequiredCapabilityIDs: list("required_capability_ids"), PrerequisitePackageIDs: list("host_prerequisite_package_ids")}
}

// Artifacts returns the payload selections, sorted by artifact identifier.
func (h HostSelection) Artifacts() []Selection { return slices.Clone(h.artifacts) }

// PolicySHA256 returns the digest of the host and its selected inputs.
func (h HostSelection) PolicySHA256() string { return h.digest }
