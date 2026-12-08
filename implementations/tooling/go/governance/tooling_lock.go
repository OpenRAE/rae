package governance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

// Implementation-owned complete-tree installation bounds.
const (
	maxTreeMembers       = 262_144
	maxTreeExpandedBytes = 16 * 1024 * 1024 * 1024
	maxTreeRawBytes      = 2 * 1024 * 1024 * 1024
	maxScannedFileBytes  = 2 * 1024 * 1024
)

// Artifact classes that the lock checks name.
const (
	artifactClassSourceSnapshot = "source-snapshot"
	artifactClassOCIImage       = "oci-image"
)

var forbiddenExecutableKeys = []string{"argv", "command", "commands", "exec", "hook", "hooks", "install_command", "post_install", "pre_install", "script", "shell"} //nolint:gochecknoglobals // Fixed reference vocabulary.

// proofHostClosure maps a reviewed native family to its proof packages.
var proofHostClosure = map[string][]string{"ubuntu-apt": {"bubblewrap", "fontconfig", "fonts-dejavu-core", "libc-bin"}} //nolint:gochecknoglobals // Fixed reference vocabulary.

// lockScan carries the authorities and the state that one lock walk builds.
type lockScan struct {
	r          *repository
	profiles   map[string]*mapping
	policies   map[string]*mapping
	denied     []string
	identities map[[3]string]bool
	graph      map[string][]string
}

func lockFinding(rule, message string) Finding { return finding(rule, message, artifactLockPath) }

// toolingList returns value as a list, or an empty list.
func toolingList(value any) []any {
	items, _ := value.([]any)
	return items
}

// lookup returns the value of key, or fallback when key is absent.
func lookup(m *mapping, key string, fallback any) any {
	if m.has(key) {
		return m.get(key)
	}
	return fallback
}

// pythonInteger returns an integer value. A boolean is an integer only when
// allowBool is set, as Python's isinstance(value, int) admits bool.
func pythonInteger(value any, allowBool bool) (*big.Int, bool) {
	switch v := value.(type) {
	case bool:
		if !allowBool {
			return nil, false
		}
		if v {
			return big.NewInt(1), true
		}
		return big.NewInt(0), true
	case json.Number:
		if strings.ContainsAny(string(v), ".eE") {
			return nil, false
		}
		integer, ok := new(big.Int).SetString(string(v), 10)
		return integer, ok
	default:
		return nil, false
	}
}

func lockArtifactFindings(r *repository, documents toolingDocuments) []Finding {
	lock := documents[artifactLockPath]
	if lock == nil {
		return nil
	}
	profiles, findings := toolingProfiles(documents[artifactProfilesPath])
	policies, policyFindings := toolingPolicies(documents[artifactAdmissionPath])
	findings = slices.Concat(forbiddenKeyFindings(lock, artifactLockPath), findings, policyFindings,
		forbiddenKeyFindings(documents[artifactAdmissionPath], artifactAdmissionPath))
	scan := &lockScan{r: r, profiles: profiles, policies: policies, denied: stringSet(documents[artifactAdmissionPath].get("denied_digests")),
		identities: map[[3]string]bool{}, graph: map[string][]string{}}
	known := map[string]bool{}
	artifacts := map[string]*mapping{}
	for _, value := range toolingList(lock.get("artifacts")) {
		artifact := object(value)
		id, ok := artifact.get("artifact_id").(string)
		if !ok {
			continue
		}
		if known[id] {
			findings = append(findings, lockFinding("tooling-artifact-duplicate", "duplicate artifact id"))
		}
		known[id] = true
		artifacts[id] = artifact
		if _, exists := scan.graph[id]; !exists {
			scan.graph[id] = nil
		}
		findings = append(findings, artifactMetadataFindings(id, artifact)...)
		findings = append(findings, artifactPolicyFindings(id, artifact, policies)...)
		findings = append(findings, scan.artifactPlatformFindings(id, artifact)...)
	}
	findings = append(findings, dependencyGraphFindings(known, scan.graph, profiles)...)
	return append(findings, hostProfileFindings(documents[artifactProfilesPath], artifacts)...)
}

func toolingProfiles(document *mapping) (map[string]*mapping, []Finding) {
	profiles := map[string]*mapping{}
	findings := []Finding{}
	for _, value := range toolingList(document.get("profiles")) {
		profile := object(value)
		id, ok := profile.get("profile_id").(string)
		if !ok {
			continue
		}
		if profiles[id] != nil {
			findings = append(findings, finding("tooling-profile-duplicate", "duplicate development profile", artifactProfilesPath))
		}
		profiles[id] = profile
		platform := object(profile.get("platform"))
		canonical, ok := platform.get("canonical_id").(string)
		if !ok {
			continue
		}
		for _, alias := range stringSet(platform.get("aliases")) {
			if normalizeArtifactPlatform(alias) != normalizeArtifactPlatform(canonical) {
				findings = append(findings, finding("tooling-profile-alias", id+" contains an alias for another platform", artifactProfilesPath))
				break
			}
		}
	}
	return profiles, findings
}

func toolingPolicies(document *mapping) (map[string]*mapping, []Finding) {
	policies := map[string]*mapping{}
	findings := []Finding{}
	for _, value := range toolingList(document.get("policies")) {
		policy := object(value)
		id, ok := policy.get("policy_id").(string)
		if !ok {
			continue
		}
		if policies[id] != nil {
			findings = append(findings, finding("tooling-policy-duplicate", "duplicate admission policy id", artifactAdmissionPath))
		}
		policies[id] = policy
	}
	return policies, findings
}

func mutableSelector(value any) bool {
	text, ok := value.(string)
	if !ok {
		return false
	}
	text = strings.ToLower(text)
	return strings.HasPrefix(text, "refs/heads/") || slices.Contains([]string{"dev", "head", "latest", "main", "master", "nightly", "stable"}, text)
}

func artifactMetadataFindings(id string, artifact *mapping) []Finding {
	findings := []Finding{}
	source := object(artifact.get("source"))
	if mutableSelector(artifact.get("version")) {
		findings = append(findings, lockFinding("tooling-mutable-selector", id+" uses a mutable version"))
	}
	if mutableSelector(source.get("release")) {
		findings = append(findings, lockFinding("tooling-mutable-selector", id+" uses a mutable release selector"))
	}
	if repository, ok := source.get("repository").(string); ok && secretArtifactLocator(repository) {
		findings = append(findings, lockFinding("tooling-secret-bearing-locator", id+" source locator contains credentials, secret interpolation, or a secret query key"))
	}
	status := object(artifact.get("authenticity")).get("status")
	if status != "verified" && status != "absent-reviewed" {
		findings = append(findings, lockFinding("tooling-authenticity-unreviewed", id+" authenticity is not reviewed"))
	}
	return findings
}

const graphEvidence = "oci-platform-graph-digests"

func artifactPolicyFindings(id string, artifact *mapping, policies map[string]*mapping) []Finding {
	subjects := []string{"artifact"}
	evidence := []string{"raw-sha256", "exact-size", "installed-sha256"}
	for _, platform := range toolingList(artifact.get("platforms")) {
		if object(object(platform).get("installed_identity")) != nil {
			evidence[2] = "installed-runtime-identity"
			break
		}
	}
	switch artifact.get("artifact_class") {
	case artifactClassSourceSnapshot:
		subjects = []string{artifactClassSourceSnapshot}
		evidence = append(evidence, "checked-in-byte-sha256", "incumbent-source-digest")
	case artifactClassOCIImage:
		subjects = []string{artifactClassOCIImage}
		evidence = []string{"oci-index-digest", "reviewed-consumer-reference"}
		if declaresGraph(artifact) {
			evidence = append(evidence, graphEvidence)
		}
	}
	if object(artifact.get("authenticity")).get("status") == "absent-reviewed" {
		evidence = append(evidence, "absent-signature-review")
	}
	return policyJoinFindings(stringSet(artifact.get("policy_refs")), subjects, evidence, policies, id+" artifact")
}

// policyJoinFindings validates the active subject and evidence joins. Every
// referenced policy must accept all of the supplied evidence.
func policyJoinFindings(refs, subjects, evidence []string, policies map[string]*mapping, context string) []Finding {
	findings := []Finding{}
	joinedSubjects := map[string]bool{}
	joinedEvidence := map[string]bool{}
	for _, ref := range refs {
		policy := policies[ref]
		if policy == nil || policy.get("status") != "active" {
			findings = append(findings, lockFinding("tooling-policy-reference", context+" references a missing or inactive admission policy"))
			continue
		}
		subject, subjectText := policy.get("subject").(string)
		accepted := stringSet(policy.get("accepted_evidence"))
		if subjectText {
			joinedSubjects[subject] = true
		}
		for _, item := range accepted {
			joinedEvidence[item] = true
		}
		if !subjectText || !slices.Contains(subjects, subject) {
			findings = append(findings, lockFinding("tooling-policy-subject", context+" admission policy has an incompatible subject"))
		}
		if !subsetOf(evidence, accepted) {
			findings = append(findings, lockFinding("tooling-policy-evidence", context+" does not supply evidence accepted by its admission policy"))
		}
	}
	return append(findings, joinCoverageFindings(subjects, evidence, joinedSubjects, joinedEvidence, context)...)
}

// joinCoverageFindings requires the joined policies to cover every declared
// subject and every supplied evidence item.
func joinCoverageFindings(subjects, evidence []string, joinedSubjects, joinedEvidence map[string]bool, context string) []Finding {
	findings := []Finding{}
	for _, subject := range subjects {
		if !joinedSubjects[subject] {
			findings = append(findings, lockFinding("tooling-policy-subject", context+" lacks an active admission policy for every declared subject"))
			break
		}
	}
	for _, item := range evidence {
		if !joinedEvidence[item] {
			findings = append(findings, lockFinding("tooling-policy-evidence", context+" supplies evidence not admitted by its referenced policies"))
			break
		}
	}
	return findings
}

func subsetOf(items, set []string) bool {
	for _, item := range items {
		if !slices.Contains(set, item) {
			return false
		}
	}
	return true
}

func (s *lockScan) artifactPlatformFindings(id string, artifact *mapping) []Finding {
	platforms := toolingList(artifact.get("platforms"))
	findings := artifactGraphFindings(id, platforms)
	for _, value := range platforms {
		platform := object(value)
		platformID, ok := platform.get("platform_id").(string)
		if !ok {
			continue
		}
		distribution, _ := platform.get("distribution_id").(string)
		identity := [3]string{id, normalizeArtifactPlatform(platformID), distribution}
		if s.identities[identity] {
			findings = append(findings, lockFinding("tooling-artifact-identity-duplicate", "duplicate canonical artifact/platform/distribution identity for "+id))
		}
		s.identities[identity] = true
		s.graph[id] = append(s.graph[id], stringSet(platform.get("dependencies"))...)
		findings = append(findings, s.platformFindings(id, artifact, platform, platformID)...)
	}
	return findings
}

func (s *lockScan) platformFindings(id string, artifact, platform *mapping, platformID string) []Finding {
	findings := []Finding{}
	for _, value := range toolingList(platform.get("source_urls")) {
		if locator, ok := value.(string); ok && secretArtifactLocator(locator) {
			findings = append(findings, lockFinding("tooling-secret-bearing-locator", id+" source URL contains credentials, secret interpolation, or a secret query key"))
		}
	}
	source := object(artifact.get("source"))
	if len(toolingList(source.get("locator_refs"))) != len(toolingList(platform.get("source_urls"))) {
		findings = append(findings, lockFinding("tooling-locator-arity", id+" source URLs must correspond one-to-one with its ordered locator references"))
	}
	canonical := normalizeArtifactPlatform(platformID)
	locators := stringSet(source.get("locator_refs"))
	for _, profileID := range stringSet(platform.get("profile_ids")) {
		findings = append(findings, profileLinkFindings(id, canonical, locators, profileID, s.profiles)...)
	}
	findings = append(findings, s.manifestFindings(id, artifact, platform)...)
	return append(findings, platformGraphFindings(id, artifact, platform, s.policies, s.denied)...)
}

func profileLinkFindings(id, canonical string, locators []string, profileID string, profiles map[string]*mapping) []Finding {
	profile := profiles[profileID]
	if profile == nil {
		return []Finding{lockFinding("tooling-profile-missing", id+" names an unknown profile")}
	}
	findings := []Finding{}
	platformID, ok := object(profile.get("platform")).get("canonical_id").(string)
	if !ok || normalizeArtifactPlatform(platformID) != canonical {
		findings = append(findings, lockFinding("tooling-profile-platform", id+" profile platform does not match"))
	}
	if !slices.Contains(stringSet(profile.get("supported_artifact_ids")), id) {
		findings = append(findings, lockFinding("tooling-profile-support", id+" is not admitted by its profile"))
	}
	admitted := []string{}
	for _, value := range toolingList(profile.get("locator_classes")) {
		if name, ok := object(value).get("locator_id").(string); ok {
			admitted = append(admitted, name)
		}
	}
	if !subsetOf(locators, admitted) {
		findings = append(findings, lockFinding("tooling-locator-profile", id+" source locator is not admitted by "+profileID))
	}
	return findings
}

func (s *lockScan) manifestFindings(id string, artifact, platform *mapping) []Finding {
	findings := []Finding{}
	class := artifact.get("artifact_class")
	for _, name := range []string{"raw_manifest", "installed_manifest"} {
		snapshot := class == artifactClassSourceSnapshot && name == "installed_manifest"
		for _, value := range toolingList(platform.get(name)) {
			findings = append(findings, s.manifestEntryFindings(id, object(value), snapshot)...)
		}
	}
	findings = append(findings, installedTreeFindings(id, class, platform)...)
	return append(findings, installedIdentityFindings(id, artifact, platform)...)
}

// manifestEntryFindings checks the path and digest of one manifest entry, and
// the checked-in bytes of a source snapshot entry.
func (s *lockScan) manifestEntryFindings(id string, entry *mapping, snapshot bool) []Finding {
	findings := []Finding{}
	digest, digestText := entry.get("sha256").(string)
	path, pathText := entry.get("path").(string)
	if pathText && !portableRelativePath(path) {
		findings = append(findings, lockFinding("tooling-manifest-path", id+" manifest path is not a normalized portable relative path"))
	}
	if digestText && slices.Contains(s.denied, digest) {
		findings = append(findings, lockFinding("tooling-digest-denied", id+" uses a denied digest"))
	}
	if snapshot {
		findings = append(findings, s.snapshotFindings(entry.get("path"), entry.get("sha256"), entry.get("size"))...)
	}
	return findings
}

// installedIdentityFindings checks a declared installed identity against the
// locked version and requires its target.
func installedIdentityFindings(id string, artifact, platform *mapping) []Finding {
	identity := object(platform.get("installed_identity"))
	if identity.size() == 0 {
		return nil
	}
	findings := []Finding{}
	if !publicationEqual(identity.get("version"), artifact.get("version")) {
		findings = append(findings, lockFinding("tooling-installed-identity-version", id+" installed identity differs from its locked version"))
	}
	if target, ok := identity.get("target").(string); !ok || target == "" {
		findings = append(findings, lockFinding("tooling-installed-identity-target", id+" lacks an installed target"))
	}
	return findings
}

// portableRelativePath reports whether a manifest path is normalized,
// relative and portable.
func portableRelativePath(value string) bool {
	if value == "" || strings.HasPrefix(value, "/") || strings.Contains(value, `\`) || manifestDrivePrefix(value) {
		return false
	}
	for part := range strings.SplitSeq(value, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func (s *lockScan) snapshotFindings(pathValue, digest, sizeValue any) []Finding {
	path, ok := pathValue.(string)
	size, sized := pythonInteger(sizeValue, true)
	if !ok || !sized {
		return nil
	}
	info, err := noLinkInfo(s.r, path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxScannedFileBytes {
		return []Finding{finding("tooling-source-snapshot-missing", "locked source snapshot is missing", path)}
	}
	data, err := s.r.readLimit(path, maxScannedFileBytes)
	if err != nil {
		return []Finding{finding("tooling-source-snapshot-missing", "locked source snapshot cannot be read", path)}
	}
	sum := sha256.Sum256(data)
	if big.NewInt(int64(len(data))).Cmp(size) != 0 || digest != hex.EncodeToString(sum[:]) {
		return []Finding{finding("tooling-source-snapshot-drift", "locked source snapshot bytes differ", path)}
	}
	return nil
}

func installedTreeFindings(id string, class any, platform *mapping) []Finding {
	tree := object(platform.get("installed_tree"))
	switch {
	case class != "native-tool":
		if platform.get("installed_tree") != nil {
			return []Finding{lockFinding("tooling-installed-tree-class", id+" declares an installed tree outside the native-tool class")}
		}
	case tree.size() == 0:
		return []Finding{lockFinding("tooling-installed-tree-required", id+" native-tool installation lacks a reviewed complete installed-tree identity")}
	case !installedTreeWithinBounds(tree, platform):
		return []Finding{lockFinding("tooling-installed-tree-bounds", id+" installed tree exceeds the implementation-owned tree installation bounds")}
	}
	return nil
}

func installedTreeWithinBounds(tree, platform *mapping) bool {
	values := []*big.Int{}
	for _, name := range []string{"file_count", "directory_count", "symlink_count", "expanded_bytes"} {
		value, ok := pythonInteger(tree.get(name), false)
		if !ok {
			return false
		}
		values = append(values, value)
	}
	raws := toolingList(platform.get("raw_manifest"))
	sizes := []*big.Int{}
	for _, raw := range raws {
		value, ok := pythonInteger(object(raw).get("size"), false)
		if !ok {
			return false
		}
		sizes = append(sizes, value)
	}
	members := new(big.Int).Add(values[0], values[1])
	members.Add(members, values[2])
	return members.Cmp(big.NewInt(maxTreeMembers)) <= 0 && values[3].Cmp(big.NewInt(maxTreeExpandedBytes)) <= 0 &&
		len(sizes) == 1 && sizes[0].Cmp(big.NewInt(maxTreeRawBytes)) <= 0
}

func dependencyGraphFindings(known map[string]bool, graph map[string][]string, profiles map[string]*mapping) []Finding {
	findings := []Finding{}
	for id, profile := range profiles {
		unknown := 0
		for _, artifact := range stringSet(profile.get("supported_artifact_ids")) {
			if !known[artifact] {
				unknown++
			}
		}
		if unknown > 0 {
			findings = append(findings, finding("tooling-profile-artifact", id+" admits "+strconv.Itoa(unknown)+" unknown artifacts", artifactProfilesPath))
		}
	}
	for id, dependencies := range graph {
		for _, dependency := range dependencies {
			if !known[dependency] {
				findings = append(findings, lockFinding("tooling-dependency-missing", id+" depends on unknown artifact "+dependency))
			}
		}
	}
	if dependencyCycle(known, graph) {
		findings = append(findings, lockFinding("tooling-dependency-cycle", "artifact dependency graph contains a cycle"))
	}
	return findings
}

// dependencyCycle runs an iterative depth-first search over known artifacts.
func dependencyCycle(known map[string]bool, graph map[string][]string) bool {
	visiting, visited := map[string]bool{}, map[string]bool{}
	roots := []string{}
	for id := range known {
		roots = append(roots, id)
	}
	slices.Sort(roots)
	for _, root := range roots {
		if visited[root] {
			continue
		}
		if cycleFrom(root, known, graph, visiting, visited) {
			return true
		}
	}
	return false
}

// cycleFrom searches depth-first from one root and reports whether it
// reaches an artifact that is still on the search path.
func cycleFrom(root string, known map[string]bool, graph map[string][]string, visiting, visited map[string]bool) bool {
	type frame struct {
		id   string
		next int
	}
	visiting[root] = true
	stack := []frame{{root, 0}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		dependencies := graph[top.id]
		advanced := false
		for top.next < len(dependencies) {
			dependency := dependencies[top.next]
			top.next++
			if !known[dependency] || visited[dependency] {
				continue
			}
			if visiting[dependency] {
				return true
			}
			visiting[dependency] = true
			stack = append(stack, frame{dependency, 0})
			advanced = true
			break
		}
		if !advanced {
			visiting[top.id] = false
			visited[top.id] = true
			stack = stack[:len(stack)-1]
		}
	}
	return false
}

func hostProfileFindings(document *mapping, artifacts map[string]*mapping) []Finding {
	findings := []Finding{}
	hosts := map[string]bool{}
	for _, value := range toolingList(document.get("host_profiles")) {
		host := object(value)
		id, ok := host.get("host_profile_id").(string)
		if !ok {
			continue
		}
		if hosts[id] {
			findings = append(findings, finding("tooling-host-profile-duplicate", "duplicate host profile", artifactProfilesPath))
		}
		hosts[id] = true
		findings = append(findings, hostFindings(id, host, artifacts)...)
	}
	return append(findings, forbiddenKeyFindings(document, artifactProfilesPath)...)
}

func hostFindings(id string, host *mapping, artifacts map[string]*mapping) []Finding {
	findings := []Finding{}
	payloads := stringSet(host.get("bootstrap_payload_ids"))
	present := []string{}
	for _, payload := range payloads {
		if artifacts[payload] != nil {
			present = append(present, payload)
		}
	}
	if len(present) != len(payloads) {
		findings = append(findings, finding("tooling-host-artifact", id+" references unknown bootstrap payloads", artifactProfilesPath))
	}
	platformValue := host.get("platform_id")
	platformText := pythonStr(platformValue)
	if !runnerFamilyMatches(host, platformText) {
		findings = append(findings, finding("tooling-host-runner-family", id+" hosted-runner family does not match its canonical platform", artifactProfilesPath))
	}
	for _, artifactID := range present {
		if !hostPayloadQualified(id, artifacts[artifactID], platformText) {
			findings = append(findings, finding("tooling-host-artifact-platform", id+" has no qualified "+artifactID+" payload for its platform", artifactProfilesPath))
		}
	}
	if host.get("proof_support") != "linux-x86_64-required" {
		return findings
	}
	if platformValue != platformLinuxX8664 {
		findings = append(findings, finding("tooling-host-proof-platform", "native proof support is limited to Linux x86_64", artifactProfilesPath))
	}
	if !subsetOf([]string{"bubblewrap", "fontconfig", "fonts", "locale-c-utf-8"}, stringSet(host.get("required_capability_ids"))) {
		findings = append(findings, finding("tooling-host-proof-capability", "proof host omits required isolation capabilities", artifactProfilesPath))
	}
	closure, known := proofHostClosure[pythonStr(host.get("native_family"))]
	if !known || !subsetOf(closure, stringSet(host.get("host_prerequisite_package_ids"))) {
		findings = append(findings, finding("tooling-host-proof-closure", id+" native prerequisites omit the Bubblewrap, fontconfig, font, or locale providers", artifactProfilesPath))
	}
	return findings
}

func runnerFamilyMatches(host *mapping, platform string) bool {
	family := pythonStr(lookup(host, "base_image_identity", ""))
	if !strings.HasPrefix(family, "github-hosted-runner:") {
		return true
	}
	parts := strings.Split(family, ":")
	arch, prefix := "ARM64", "macos"
	if strings.HasSuffix(platform, "x86_64") {
		arch = "X64"
	}
	if strings.HasPrefix(platform, "linux-") {
		prefix = "ubuntu"
	}
	return len(parts) == 3 && strings.HasPrefix(parts[1], prefix) && parts[2] == arch &&
		host.get("native_repository_identity") == "github-hosted-runner-package-set:"+parts[1]+":"+parts[2]
}

func hostPayloadQualified(hostID string, artifact *mapping, platform string) bool {
	for _, value := range toolingList(artifact.get("platforms")) {
		candidate := object(value)
		if candidate.size() == 0 || normalizeArtifactPlatform(pythonStr(lookup(candidate, "platform_id", ""))) != normalizeArtifactPlatform(platform) {
			continue
		}
		scoped := stringSet(candidate.get("host_profile_ids"))
		if len(scoped) == 0 || slices.Contains(scoped, hostID) {
			return true
		}
	}
	return false
}

// forbiddenKeyStep is one pending value, or one forbidden key to report, in
// the depth-first walk of forbiddenKeyFindings.
type forbiddenKeyStep struct {
	key   bool
	value any
	path  string
}

// forbiddenKeyFindings walks a document depth-first and reports each
// executable key at the path of the object that contains it.
func forbiddenKeyFindings(value any, path string) []Finding {
	findings := []Finding{}
	pending := []forbiddenKeyStep{{false, value, path}}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if current.key {
			findings = append(findings, finding("tooling-executable-field", "declarative policy contains forbidden executable field "+pythonRepr(current.value), current.path))
			continue
		}
		steps := forbiddenKeySteps(current)
		slices.Reverse(steps)
		pending = append(pending, steps...)
	}
	return findings
}

// forbiddenKeySteps returns the forbidden keys and the children of one value
// in document order.
func forbiddenKeySteps(current forbiddenKeyStep) []forbiddenKeyStep {
	steps := []forbiddenKeyStep{}
	switch v := current.value.(type) {
	case *mapping:
		if v == nil {
			return nil
		}
		for _, key := range v.keys {
			if name, ok := key.(string); ok && slices.Contains(forbiddenExecutableKeys, strings.ToLower(name)) {
				steps = append(steps, forbiddenKeyStep{true, name, current.path})
			}
			steps = append(steps, forbiddenKeyStep{false, v.get(key), current.path + "." + pythonStr(key)})
		}
	case []any:
		for i, child := range v {
			steps = append(steps, forbiddenKeyStep{false, child, current.path + "[" + strconv.Itoa(i) + "]"})
		}
	}
	return steps
}
