package governance

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	containerDockerfilePath = ".devcontainer/Dockerfile"
	devcontainerConfigPath  = ".devcontainer/devcontainer.json"
	devcontainerConfigLimit = 64 * 1024
	devcontainerSetup       = "/usr/bin/python3 -m tools.devcontainer_setup"
	devcontainerRemotePath  = "${containerWorkspaceFolder}/implementations/tooling/python/.venv/bin:${containerEnv:PATH}"
	ruleContainerShape      = "tooling-container-config-shape"
	ruleContainerUser       = "tooling-container-user"
	ruleContainerRuntime    = "tooling-container-unsafe-runtime"
	devcontainerBuildKey    = "build"
	rootUser                = "root"
)

var (
	containerOCIPlatforms = map[string]string{platformLinuxX8664: "linux/amd64"} //nolint:gochecknoglobals // Fixed reference platform vocabulary.
	hexDigestPattern      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	volumeSourcePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*(?:\$\{devcontainerId\}[a-z0-9_.-]*)?$`)
	extensionIDPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*\.[A-Za-z0-9][A-Za-z0-9-]*$`)
	// Python's $ also matches before a final newline; \n?\z keeps that.
	unsafeSettingPattern = regexp.MustCompile(`(?i)^terminal\.integrated\.|(?:^|\.)env(?:File)?(?:\.|\n?\z)|command|shell|args\n?\z|automationProfile`)
	devcontainerKeys     = []string{"name", devcontainerBuildKey, "remoteUser", "containerUser", "updateRemoteUserUID", "mounts", "updateContentCommand", "remoteEnv", "hostRequirements", "customizations"} //nolint:gochecknoglobals // Fixed reference key vocabulary.
	devcontainerRequired = []string{devcontainerBuildKey, "remoteUser", "containerUser", "updateContentCommand", "remoteEnv"}                                                                                //nolint:gochecknoglobals // Fixed reference key vocabulary.
	devcontainerUnsafe   = []string{"initializeCommand", "privileged", "runArgs", "capAdd", "securityOpt", "init", "overrideCommand", "workspaceMount"}                                                      //nolint:gochecknoglobals // Fixed reference key vocabulary.
)

// toolingText reads one bounded regular file as Python text, without
// following a link at any path component.
func toolingText(r *repository, name string) (string, bool) {
	info, err := noLinkInfo(r, name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxScannedFileBytes {
		return "", false
	}
	data, err := r.readLimit(name, maxScannedFileBytes)
	if err != nil || !utf8.Valid(data) {
		return "", false
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n"), true
}

// selectorFindings checks the literal projections of reviewed tool versions.
func selectorFindings(r *repository, documents toolingDocuments) []Finding {
	lock, bindings := documents[artifactLockPath], documents[selectorBindingsPath]
	if lock == nil || bindings == nil {
		return nil
	}
	versions := lockedVersions(lock)
	findings := []Finding{}
	seen := map[string]bool{}
	for _, value := range toolingList(bindings.get("bindings")) {
		binding := object(value)
		if id, ok := binding.get("binding_id").(string); ok {
			if seen[id] {
				findings = append(findings, finding("tooling-selector-binding-duplicate", "duplicate selector binding", selectorBindingsPath))
			}
			seen[id] = true
		}
		findings = append(findings, bindingFindings(r, binding, versions)...)
	}
	return findings
}

// lockedVersions maps each locked artifact to its version.
func lockedVersions(lock *mapping) map[string]string {
	versions := map[string]string{}
	for _, value := range toolingList(lock.get("artifacts")) {
		artifact := object(value)
		id, idText := artifact.get("artifact_id").(string)
		version, versionText := artifact.get(keyVersion).(string)
		if idText && versionText {
			versions[id] = version
		}
	}
	return versions
}

// bindingFindings checks that each consumer of one binding contains the
// locked selector.
func bindingFindings(r *repository, binding *mapping, versions map[string]string) []Finding {
	artifactID, _ := binding.get("artifact_id").(string)
	selector, known := versions[artifactID]
	if !known {
		return []Finding{finding("tooling-selector-authority", "selector binding names an unknown artifact", selectorBindingsPath)}
	}
	findings := []Finding{}
	for _, consumerValue := range toolingList(binding.get("consumers")) {
		consumer := object(consumerValue)
		path, pathText := consumer.get("path").(string)
		template, templateText := consumer.get("template").(string)
		if !pathText || !templateText {
			continue
		}
		text, ok := toolingText(r, path)
		if !ok || !strings.Contains(text, strings.ReplaceAll(template, "{selector}", selector)) {
			findings = append(findings, finding("tooling-selector-drift", "consumer selector differs from lock authority", path))
		}
	}
	return findings
}

// containerFindings checks the locked image projection and the non-root boundary.
func containerFindings(r *repository, documents toolingDocuments) []Finding {
	hosts := []*mapping{}
	for _, value := range toolingList(documents[artifactProfilesPath].get("host_profiles")) {
		host := object(value)
		if _, ok := host.get("base_image_artifact_ref").(string); ok {
			hosts = append(hosts, host)
		}
	}
	dockerfile, found := toolingText(r, containerDockerfilePath)
	if len(hosts) != 1 || !found {
		if len(hosts) == 0 && !found {
			return nil
		}
		return []Finding{finding("tooling-container-profile", "one reviewed container profile and Dockerfile are required", artifactProfilesPath)}
	}
	host := hosts[0]
	platform := normalizeArtifactPlatform(pythonStr(lookup(host, "platform_id", "")))
	repository, digest, locked := lockedPlatformManifest(documents, host.get("base_image_artifact_ref"), platform)
	_, supported := containerOCIPlatforms[platform]
	if !locked || !supported || !strings.HasPrefix(pythonStr(lookup(host, "base_image_identity", "")), repository+":") {
		return []Finding{finding("tooling-container-profile", "container base must bind a supported locked platform", artifactProfilesPath)}
	}
	return append(containerBaseFindings(dockerfile, platform, repository+"@sha256:"+digest), containerUserFindings(r, dockerfile)...)
}

func lockedPlatformManifest(documents toolingDocuments, ref any, platform string) (string, string, bool) {
	for _, value := range toolingList(documents[artifactLockPath].get("artifacts")) {
		artifact := object(value)
		if !publicationEqual(artifact.get("artifact_id"), ref) || artifact.get("artifact_class") != artifactClassOCIImage {
			continue
		}
		repository, ok := object(artifact.get("source")).get("asset").(string)
		digests := []any{}
		for _, platformValue := range toolingList(artifact.get("platforms")) {
			candidate := object(platformValue)
			if normalizeArtifactPlatform(pythonStr(lookup(candidate, "platform_id", ""))) != platform {
				continue
			}
			for _, entry := range toolingList(candidate.get("raw_manifest")) {
				digests = append(digests, object(entry).get("sha256"))
			}
		}
		if ok && len(digests) == 1 && hexDigestPattern.MatchString(pythonStr(digests[0])) {
			return repository, pythonStr(digests[0]), true
		}
	}
	return "", "", false
}

// dockerfileInstructions returns the whitespace tokens of each line whose
// stripped, upper-cased text starts with the instruction.
func dockerfileInstructions(dockerfile, instruction string) [][]string {
	result := [][]string{}
	for _, line := range pythonLines(dockerfile, false) {
		if strings.HasPrefix(strings.ToUpper(strings.TrimFunc(line, pythonWhitespace)), instruction+" ") {
			result = append(result, strings.FieldsFunc(line, pythonWhitespace))
		}
	}
	return result
}

func containerBaseFindings(dockerfile, platform, reference string) []Finding {
	findings := []Finding{}
	stages := dockerfileInstructions(dockerfile, "FROM")
	drift := len(stages) == 0
	wrongPlatform := false
	for _, tokens := range stages {
		drift = drift || len(tokens) < 3 || tokens[2] != reference
		wrongPlatform = wrongPlatform || len(tokens) < 2 || tokens[1] != "--platform="+containerOCIPlatforms[platform]
	}
	if drift {
		findings = append(findings, finding("tooling-container-base-drift", "every base must use the locked digest", containerDockerfilePath))
	}
	if wrongPlatform {
		findings = append(findings, finding("tooling-container-platform", "base platform must match the selected manifest", containerDockerfilePath))
	}
	return findings
}

func containerUserFindings(r *repository, dockerfile string) []Finding {
	document, failure := loadDevcontainer(r)
	if document == nil {
		return []Finding{failure}
	}
	findings := []Finding{}
	userValue := document.get("containerUser")
	user, userText := userValue.(string)
	users := dockerfileInstructions(dockerfile, "USER")
	if !userText || slices.Contains([]string{"", rootUser, "0"}, user) || len(users) == 0 || !slices.Equal(users[len(users)-1][1:], []string{user}) {
		findings = append(findings, finding(ruleContainerUser, "the final image must run as the non-root development user", containerDockerfilePath))
	}
	if !strings.Contains(dockerfile, "UV_PYTHON_DOWNLOADS=never") {
		findings = append(findings, finding("tooling-container-unsafe-build", "uv must use the verified interpreter", containerDockerfilePath))
	}
	return append(findings, devcontainerFindings(document, pythonStr(userValue))...)
}

func loadDevcontainer(r *repository) (*mapping, Finding) {
	if !regularRepoFile(r, devcontainerConfigPath) {
		return nil, finding(ruleContainerShape, "dev-container configuration could not be read safely", devcontainerConfigPath)
	}
	data, err := r.readLimit(devcontainerConfigPath, devcontainerConfigLimit)
	var value any
	if err == nil {
		value, err = decodeJSON(data, devcontainerConfigLimit, true)
	}
	if err != nil {
		return nil, finding(ruleContainerShape, "dev-container configuration could not be parsed safely", devcontainerConfigPath)
	}
	return object(value), Finding{}
}

// devcontainerFindings returns every departure from the closed reviewed shape.
func devcontainerFindings(document *mapping, user string) []Finding {
	keys := []string{}
	for _, key := range document.keys {
		name, _ := key.(string)
		keys = append(keys, name)
	}
	mounts := lookup(document, "mounts", []any{})
	_, mountList := mounts.([]any)
	mountsAdmitted := true
	for _, mount := range toolingList(mounts) {
		mountsAdmitted = mountsAdmitted && mountAdmitted(mount, "/home/"+user+"/.cache")
	}
	updateUID := lookup(document, "updateRemoteUserUID", true)
	remote := newMapping()
	remote.set("PATH", devcontainerRemotePath)
	checks := []struct {
		admitted      bool
		rule, message string
	}{
		{!intersects(keys, devcontainerUnsafe), ruleContainerRuntime, "dev-container requests host execution, extra capabilities, or a host mount"},
		{subsetOf(keys, devcontainerKeys) && subsetOf(devcontainerRequired, keys), ruleContainerShape, "dev-container configuration departs from its reviewed key set"},
		{buildAdmitted(document.get("build")), ruleContainerShape, "dev-container build must select the reviewed image definition without extra inputs"},
		{document.get("updateContentCommand") == devcontainerSetup, ruleContainerShape, "dev-container setup must run only the reviewed repository setup command"},
		{publicationEqual(document.get("remoteEnv"), remote), ruleContainerShape, "dev-container environment may only put the locked tool environment on PATH"},
		{updateUID == true, ruleContainerShape, "dev-container must keep the development user aligned with the checkout owner"},
		{!document.has("customizations") || customizationsAdmitted(document.get("customizations")), ruleContainerShape, "dev-container editor customizations may not configure commands, shells, or environment"},
		{mountList, ruleContainerShape, "dev-container mounts must be a list"},
		{mountsAdmitted, ruleContainerRuntime, "dev-container mounts anything other than a named development cache volume"},
		{document.get("remoteUser") == user && document.get("containerUser") == user, ruleContainerUser, "dev-container must run as the reviewed non-root development user"},
	}
	findings := []Finding{}
	for _, check := range checks {
		if !check.admitted {
			findings = append(findings, finding(check.rule, check.message, devcontainerConfigPath))
		}
	}
	return findings
}

func intersects(left, right []string) bool {
	return slices.ContainsFunc(left, func(item string) bool { return slices.Contains(right, item) })
}

func buildAdmitted(value any) bool {
	build := object(value)
	if build == nil {
		return false
	}
	keys := []string{}
	for _, key := range build.keys {
		name, _ := key.(string)
		keys = append(keys, name)
	}
	return subsetOf(keys, []string{"dockerfile", "context"}) && build.get("dockerfile") == "Dockerfile" && lookup(build, "context", ".") == "."
}

func mountAdmitted(value any, cacheRoot string) bool {
	mount, ok := value.(string)
	if !ok {
		return false
	}
	parts := map[string]string{}
	for part := range strings.SplitSeq(mount, ",") {
		key, item, _ := strings.Cut(part, "=")
		parts[key] = item
	}
	if len(parts) != 3 || parts["type"] != "volume" {
		return false
	}
	_, hasSource := parts["source"]
	_, hasTarget := parts["target"]
	return hasSource && hasTarget && volumeSourcePattern.MatchString(parts["source"]) &&
		(parts["target"] == cacheRoot || strings.HasPrefix(parts["target"], cacheRoot+"/"))
}

func settingScalar(value any) bool {
	switch value.(type) {
	case string, bool, json.Number, float64:
		return true
	default:
		return false
	}
}

func settingAdmitted(value any, nested bool) bool {
	if settingScalar(value) {
		return true
	}
	if items, ok := value.([]any); ok {
		return !slices.ContainsFunc(items, func(item any) bool { return !settingScalar(item) })
	}
	settings := object(value)
	if nested || settings == nil {
		return false
	}
	for _, key := range settings.keys {
		name, _ := key.(string)
		if unsafeSettingPattern.MatchString(name) || !settingAdmitted(settings.get(key), true) {
			return false
		}
	}
	return true
}

func customizationsAdmitted(value any) bool {
	customizations := object(value)
	if customizations == nil || customizations.size() != 1 || !customizations.has("vscode") {
		return false
	}
	vscode := object(customizations.get("vscode"))
	if vscode == nil || !textKeysWithin(vscode, "extensions", "settings") {
		return false
	}
	return extensionsAdmitted(vscode) && editorSettingsAdmitted(vscode)
}

// extensionsAdmitted reports whether every editor extension is a plain
// publisher-qualified identifier.
func extensionsAdmitted(vscode *mapping) bool {
	extensions, ok := lookup(vscode, "extensions", []any{}).([]any)
	if !ok {
		return false
	}
	for _, item := range extensions {
		name, text := item.(string)
		if !text || !extensionIDPattern.MatchString(name) {
			return false
		}
	}
	return true
}

// editorSettingsAdmitted reports whether the editor settings configure no
// commands, shells, or environment.
func editorSettingsAdmitted(vscode *mapping) bool {
	settings := object(lookup(vscode, "settings", newMapping()))
	if settings == nil {
		return false
	}
	for _, key := range settings.keys {
		name, _ := key.(string)
		if unsafeSettingPattern.MatchString(name) || !settingAdmitted(settings.get(key), false) {
			return false
		}
	}
	return true
}
