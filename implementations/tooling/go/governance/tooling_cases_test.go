package governance

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// toolingCase is one repository state. Rules lists rule identifiers that the
// check must report; an empty list means a clean state.
type toolingCase struct {
	name   string
	mutate func(*testing.T, *toolingFixture)
	rules  []string
	noGit  bool
}

func lockEdit(change func(map[string]any)) func(*testing.T, *toolingFixture) {
	return func(t *testing.T, f *toolingFixture) {
		t.Helper()
		f.edit(t, artifactLockPath, change)
	}
}

func profilesEdit(change func(map[string]any)) func(*testing.T, *toolingFixture) {
	return func(t *testing.T, f *toolingFixture) {
		t.Helper()
		f.edit(t, artifactProfilesPath, change)
	}
}

func admissionEdit(change func(map[string]any)) func(*testing.T, *toolingFixture) {
	return func(t *testing.T, f *toolingFixture) {
		t.Helper()
		f.edit(t, artifactAdmissionPath, change)
	}
}

func fileSet(name, content string) func(*testing.T, *toolingFixture) {
	return func(_ *testing.T, f *toolingFixture) { f.files[name] = []byte(content) }
}

func fileDelete(name string) func(*testing.T, *toolingFixture) {
	return func(_ *testing.T, f *toolingFixture) { delete(f.files, name) }
}

func fileReplace(name, old, replacement string) func(*testing.T, *toolingFixture) {
	return func(t *testing.T, f *toolingFixture) {
		t.Helper()
		text := string(f.files[name])
		if !strings.Contains(text, old) {
			t.Fatalf("%s lacks %q", name, old)
		}
		f.files[name] = []byte(strings.Replace(text, old, replacement, 1))
	}
}

func devcontainerEdit(change func(map[string]any)) func(*testing.T, *toolingFixture) {
	return func(t *testing.T, f *toolingFixture) {
		t.Helper()
		f.edit(t, devcontainerConfigPath, change)
	}
}

const caseWorkflow = ".github/workflows/zz-case.yml"

func workflowCase(body string) func(*testing.T, *toolingFixture) {
	return fileSet(caseWorkflow, body)
}

const pinnedCheckout = "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1"

// graphArtifactID names a recorded image artifact with a complete graph. The
// lock holds no such artifact.
const graphArtifactID = "postgresql-runtime-test"

// withGraphArtifact adds the recorded image to the lock and to its profile.
func withGraphArtifact(t *testing.T, f *toolingFixture) {
	t.Helper()
	data, err := os.ReadFile("testdata/oci-graph-artifact.json")
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var artifact map[string]any
	if err := decoder.Decode(&artifact); err != nil {
		t.Fatal(err)
	}
	f.edit(t, artifactLockPath, func(d map[string]any) { d["artifacts"] = append(fixtureList(d["artifacts"]), artifact) })
	f.edit(t, artifactProfilesPath, func(d map[string]any) {
		profile := linuxProfileEntry(d)
		profile["supported_artifact_ids"] = append(fixtureList(profile["supported_artifact_ids"]), graphArtifactID)
	})
	rebindLockEvidence(t, f)
}

// rebindLockEvidence records the digest of the changed lock in the license
// inventory.
func rebindLockEvidence(t *testing.T, f *toolingFixture) {
	t.Helper()
	digest := licenseDigest(f.files[artifactLockPath])
	f.edit(t, licenseInventoryPath, func(d map[string]any) {
		for _, component := range fixtureList(d["components"]) {
			for _, evidence := range fixtureList(fixtureMap(component)["provenance"]) {
				if record := fixtureMap(evidence); record["path"] == artifactLockPath {
					record["sha256"] = digest
				}
			}
		}
	})
}

func graphEdit(change func(map[string]any)) func(*testing.T, *toolingFixture) {
	return func(t *testing.T, f *toolingFixture) {
		t.Helper()
		withGraphArtifact(t, f)
		f.edit(t, artifactLockPath, change)
	}
}

func ociPlatform(document map[string]any) map[string]any {
	return firstPlatform(lockArtifact(document, graphArtifactID))
}

func ociGraph(document map[string]any) map[string]any {
	return fixtureMap(ociPlatform(document)["oci_graph"])
}

func toolingCases() []toolingCase {
	return slices.Concat(documentCases(), lockCases(), ociCases(), hostCases(), workflowCases(), containerCases(), selectorCases())
}

func documentCases() []toolingCase {
	return []toolingCase{
		{name: "clean"},
		{name: "schema file missing", mutate: fileDelete(toolingSchemas[artifactAdmissionPath]), rules: []string{"tooling-json-file"}},
		{name: "license policy missing", mutate: fileDelete(licensePolicyPath), rules: []string{"tooling-json-file"}},
		{name: "license inventory malformed", mutate: fileSet(licenseInventoryPath, "{"), rules: []string{"tooling-json-parse"}},
		{name: "duplicate key", mutate: fileSet(artifactAdmissionPath, `{"policies": [], "policies": []}`), rules: []string{"tooling-json-parse"}},
		{name: "not an object", mutate: fileSet(selectorBindingsPath, `[]`), rules: []string{"tooling-json-parse"}},
		{name: "remote schema reference", mutate: func(t *testing.T, f *toolingFixture) {
			t.Helper()
			f.edit(t, toolingSchemas[selectorBindingsPath], func(d map[string]any) { d["$ref"] = "https://example.invalid/schema" })
		}, rules: []string{"tooling-schema-reference"}},
		{name: "malformed schema", mutate: func(t *testing.T, f *toolingFixture) {
			t.Helper()
			f.edit(t, toolingSchemas[selectorBindingsPath], func(d map[string]any) { d["type"] = json.Number("5") })
		}, rules: []string{"tooling-schema"}},
		{name: "schema type error", mutate: lockEdit(func(d map[string]any) { lockArtifact(d, "gitleaks")["version"] = json.Number("8") }), rules: []string{"tooling-schema"}},
		{name: "version path traversal", mutate: lockEdit(func(d map[string]any) { lockArtifact(d, "gitleaks")["version"] = "8.30.1/../../../escape" }), rules: []string{"tooling-schema"}},
		{name: "schema root error", mutate: lockEdit(func(d map[string]any) { delete(d, "lock_revision") }), rules: []string{"tooling-schema"}},
		{name: "not a git checkout", noGit: true, rules: []string{"tooling-git-scan"}},
	}
}

func lockCases() []toolingCase {
	return []toolingCase{
		{name: "executable field", mutate: lockEdit(func(d map[string]any) { firstPlatform(lockArtifact(d, "gitleaks"))["Install_Command"] = "x" }), rules: []string{"tooling-executable-field"}},
		{name: "executable field in admission", mutate: admissionEdit(func(d map[string]any) { d["hooks"] = []any{} }), rules: []string{"tooling-executable-field"}},
		{name: "duplicate artifact", mutate: lockEdit(func(d map[string]any) { d["artifacts"] = append(fixtureList(d["artifacts"]), lockArtifact(d, "vale")) }), rules: []string{"tooling-artifact-duplicate"}},
		{name: "mutable version", mutate: lockEdit(func(d map[string]any) { lockArtifact(d, "vale")["version"] = "latest" }), rules: []string{"tooling-mutable-selector"}},
		{name: "mutable release", mutate: lockEdit(func(d map[string]any) {
			fixtureMap(lockArtifact(d, "vale")["source"])["release"] = "refs/heads/main"
		}), rules: []string{"tooling-mutable-selector"}},
		{name: "secret repository", mutate: lockEdit(func(d map[string]any) {
			fixtureMap(lockArtifact(d, "vale")["source"])["repository"] = "https://user:pass@example.invalid/vale"
		}), rules: []string{"tooling-secret-bearing-locator"}},
		{name: "secret source url", mutate: lockEdit(func(d map[string]any) {
			firstPlatform(lockArtifact(d, "vale"))["source_urls"] = []any{"https://example.invalid/vale.tar.gz?X-Amz-Signature=1&Token=2"}
		}), rules: []string{"tooling-secret-bearing-locator"}},
		{name: "interpolated source url", mutate: lockEdit(func(d map[string]any) {
			firstPlatform(lockArtifact(d, "vale"))["source_urls"] = []any{"https://example.invalid/${{ secrets.X }}"}
		}), rules: []string{"tooling-secret-bearing-locator"}},
		{name: "unreviewed authenticity", mutate: lockEdit(func(d map[string]any) {
			fixtureMap(lockArtifact(d, "vale")["authenticity"])["status"] = "pending"
		}), rules: []string{"tooling-authenticity-unreviewed"}},
		{name: "missing policy", mutate: lockEdit(func(d map[string]any) { lockArtifact(d, "vale")["policy_refs"] = []any{"absent-policy"} }), rules: []string{"tooling-policy-reference"}},
		{name: "inactive policy", mutate: admissionEdit(func(d map[string]any) {
			fixtureMap(fixtureList(d["policies"])[0])["status"] = "retired"
		}), rules: []string{"tooling-policy-reference"}},
		{name: "incompatible subject", mutate: admissionEdit(func(d map[string]any) {
			fixtureMap(fixtureList(d["policies"])[0])["subject"] = "action"
		}), rules: []string{"tooling-policy-subject"}},
		{name: "insufficient evidence", mutate: admissionEdit(func(d map[string]any) {
			fixtureMap(fixtureList(d["policies"])[0])["accepted_evidence"] = []any{"raw-sha256"}
		}), rules: []string{"tooling-policy-evidence"}},
		{name: "duplicate policy", mutate: admissionEdit(func(d map[string]any) {
			d["policies"] = append(fixtureList(d["policies"]), fixtureList(d["policies"])[0])
		}), rules: []string{"tooling-policy-duplicate"}},
		{name: "duplicate platform identity", mutate: lockEdit(func(d map[string]any) {
			artifact := lockArtifact(d, "vale")
			copied := map[string]any{}
			maps.Copy(copied, firstPlatform(artifact))
			copied["platform_id"] = "Linux_AMD64"
			artifact["platforms"] = append(fixtureList(artifact["platforms"]), copied)
		}), rules: []string{"tooling-artifact-identity-duplicate"}},
		{name: "locator arity", mutate: lockEdit(func(d map[string]any) {
			platform := firstPlatform(lockArtifact(d, "vale"))
			platform["source_urls"] = append(fixtureList(platform["source_urls"]), "https://example.invalid/mirror")
		}), rules: []string{"tooling-locator-arity"}},
		{name: "unknown profile", mutate: lockEdit(func(d map[string]any) {
			firstPlatform(lockArtifact(d, "vale"))["profile_ids"] = []any{"absent-profile"}
		}), rules: []string{"tooling-profile-missing"}},
		{name: "profile platform", mutate: lockEdit(func(d map[string]any) {
			firstPlatform(lockArtifact(d, "vale"))["profile_ids"] = []any{"public-macos-arm64"}
		}), rules: []string{"tooling-profile-platform"}},
		{name: "profile support", mutate: profilesEdit(func(d map[string]any) {
			profile := linuxProfileEntry(d)
			ids := []any{}
			for _, id := range fixtureList(profile["supported_artifact_ids"]) {
				if id != "vale" {
					ids = append(ids, id)
				}
			}
			profile["supported_artifact_ids"] = ids
		}), rules: []string{"tooling-profile-support"}},
		{name: "locator profile", mutate: lockEdit(func(d map[string]any) {
			fixtureMap(lockArtifact(d, "vale")["source"])["locator_refs"] = []any{"unreviewed-mirror"}
		}), rules: []string{"tooling-locator-profile"}},
		{name: "manifest path", mutate: lockEdit(func(d map[string]any) {
			fixtureMap(fixtureList(firstPlatform(lockArtifact(d, "vale"))["installed_manifest"])[0])["path"] = "bin//vale"
		}), rules: []string{"tooling-manifest-path"}},
		{name: "denied digest", mutate: func(t *testing.T, f *toolingFixture) {
			t.Helper()
			digest := ""
			f.edit(t, artifactLockPath, func(d map[string]any) {
				digest = fixtureText(fixtureMap(fixtureList(firstPlatform(lockArtifact(d, "vale"))["raw_manifest"])[0])["sha256"])
			})
			f.edit(t, artifactAdmissionPath, func(d map[string]any) { d["denied_digests"] = []any{digest} })
		}, rules: []string{"tooling-digest-denied"}},
		{name: "snapshot missing", mutate: fileDelete("contracts/concept-authority/atlas-tactics-source-v1.json"), rules: []string{"tooling-source-snapshot-missing"}},
		{name: "snapshot drift", mutate: func(_ *testing.T, f *toolingFixture) {
			name := "contracts/concept-authority/atlas-tactics-source-v1.json"
			f.files[name] = append([]byte("#"), f.files[name][1:]...)
		}, rules: []string{"tooling-source-snapshot-drift"}},
		{name: "tree outside native class", mutate: lockEdit(func(d map[string]any) {
			firstPlatform(lockArtifact(d, "vale"))["installed_tree"] = firstPlatform(lockArtifact(d, "mcrl2"))["installed_tree"]
		}), rules: []string{"tooling-installed-tree-class"}},
		{name: "tree required", mutate: lockEdit(func(d map[string]any) { delete(firstPlatform(lockArtifact(d, "mcrl2")), "installed_tree") }), rules: []string{"tooling-installed-tree-required"}},
		{name: "tree bounds", mutate: lockEdit(func(d map[string]any) {
			fixtureMap(firstPlatform(lockArtifact(d, "mcrl2"))["installed_tree"])["file_count"] = json.Number("262144")
		}), rules: []string{"tooling-installed-tree-bounds"}},
		{name: "identity version", mutate: lockEdit(func(d map[string]any) {
			fixtureMap(firstPlatform(lockArtifact(d, "go"))["installed_identity"])["version"] = "1.0.0"
		}), rules: []string{"tooling-installed-identity-version"}},
		{name: "identity target", mutate: lockEdit(func(d map[string]any) {
			fixtureMap(firstPlatform(lockArtifact(d, "go"))["installed_identity"])["target"] = ""
		}), rules: []string{"tooling-installed-identity-target"}},
		{name: "unknown supported artifact", mutate: profilesEdit(func(d map[string]any) {
			profile := linuxProfileEntry(d)
			profile["supported_artifact_ids"] = append(fixtureList(profile["supported_artifact_ids"]), "absent-a", "absent-b")
		}), rules: []string{"tooling-profile-artifact"}},
		{name: "missing dependency", mutate: lockEdit(func(d map[string]any) { firstPlatform(lockArtifact(d, "vale"))["dependencies"] = []any{"absent-tool"} }), rules: []string{"tooling-dependency-missing"}},
		{name: "dependency cycle", mutate: lockEdit(func(d map[string]any) {
			firstPlatform(lockArtifact(d, "vale"))["dependencies"] = []any{"gitleaks"}
			firstPlatform(lockArtifact(d, "gitleaks"))["dependencies"] = []any{"conftest"}
			firstPlatform(lockArtifact(d, "conftest"))["dependencies"] = []any{"vale"}
		}), rules: []string{"tooling-dependency-cycle"}},
		{name: "duplicate profile", mutate: profilesEdit(func(d map[string]any) {
			d["profiles"] = append(fixtureList(d["profiles"]), fixtureList(d["profiles"])[0])
		}), rules: []string{"tooling-profile-duplicate"}},
		{name: "profile alias", mutate: profilesEdit(func(d map[string]any) {
			platform := fixtureMap(linuxProfileEntry(d)["platform"])
			platform["aliases"] = append(fixtureList(platform["aliases"]), "darwin-arm64")
		}), rules: []string{"tooling-profile-alias"}},
	}
}

func ociCases() []toolingCase {
	return []toolingCase{
		{name: "graph admitted", mutate: withGraphArtifact},
		{name: "graph missing", mutate: graphEdit(func(d map[string]any) { delete(ociPlatform(d), "oci_graph") }), rules: []string{"tooling-oci-graph-missing"}},
		{name: "graph unpoliced", mutate: graphEdit(func(d map[string]any) {
			firstPlatform(lockArtifact(d, "devcontainer-base-image"))["oci_graph"] = ociGraph(d)
		}), rules: []string{"tooling-oci-graph-unpoliced"}},
		{name: "graph index identity", mutate: graphEdit(func(d map[string]any) {
			fixtureMap(ociGraph(d)["index"])["digest"] = "sha256:" + strings.Repeat("a", 64)
		}), rules: []string{"tooling-oci-index-identity"}},
		{name: "graph layer arity", mutate: graphEdit(func(d map[string]any) {
			graph := ociGraph(d)
			graph["diff_ids"] = fixtureList(graph["diff_ids"])[1:]
		}), rules: []string{"tooling-oci-layer-arity"}},
		{name: "graph layer duplicate", mutate: graphEdit(func(d map[string]any) {
			layers := fixtureList(ociGraph(d)["layers"])
			layers[1] = layers[0]
		}), rules: []string{"tooling-oci-layer-duplicate"}},
		{name: "graph platform", mutate: graphEdit(func(d map[string]any) { ociGraph(d)["architecture"] = "arm64" }), rules: []string{"tooling-oci-platform-mismatch"}},
		{name: "graph denied digest", mutate: func(t *testing.T, f *toolingFixture) {
			t.Helper()
			withGraphArtifact(t, f)
			digest := ""
			f.edit(t, artifactLockPath, func(d map[string]any) {
				digest = strings.TrimPrefix(fixtureText(fixtureMap(ociGraph(d)["config"])["digest"]), "sha256:")
			})
			f.edit(t, artifactAdmissionPath, func(d map[string]any) { d["denied_digests"] = []any{digest} })
		}, rules: []string{"tooling-digest-denied"}},
		{name: "graph manifest duplicate", mutate: graphEdit(func(d map[string]any) {
			artifact := lockArtifact(d, graphArtifactID)
			copied := map[string]any{}
			maps.Copy(copied, firstPlatform(artifact))
			copied["platform_id"] = "linux-arm64"
			copied["profile_ids"] = []any{"public-linux-arm64"}
			artifact["platforms"] = append(fixtureList(artifact["platforms"]), copied)
		}), rules: []string{"tooling-oci-manifest-duplicate"}},
	}
}

func hostCases() []toolingCase {
	return []toolingCase{
		{name: "duplicate host", mutate: profilesEdit(func(d map[string]any) {
			d["host_profiles"] = append(fixtureList(d["host_profiles"]), fixtureList(d["host_profiles"])[0])
		}), rules: []string{"tooling-host-profile-duplicate"}},
		{name: "unknown host payload", mutate: profilesEdit(func(d map[string]any) {
			host := hostProfile(d, "public-linux-arm64")
			host["bootstrap_payload_ids"] = append(fixtureList(host["bootstrap_payload_ids"]), "absent-payload")
		}), rules: []string{"tooling-host-artifact"}},
		{name: "runner family", mutate: profilesEdit(func(d map[string]any) {
			hostProfile(d, "public-linux-arm64")["base_image_identity"] = "github-hosted-runner:ubuntu24:X64"
		}), rules: []string{"tooling-host-runner-family"}},
		{name: "host payload platform", mutate: profilesEdit(func(d map[string]any) {
			host := hostProfile(d, "public-linux-arm64")
			host["bootstrap_payload_ids"] = append(fixtureList(host["bootstrap_payload_ids"]), "mcrl2")
		}), rules: []string{"tooling-host-artifact-platform"}},
		{name: "proof platform", mutate: profilesEdit(func(d map[string]any) {
			hostProfile(d, "public-linux-arm64")["proof_support"] = "linux-x86_64-required"
		}), rules: []string{"tooling-host-proof-platform", "tooling-host-proof-capability", "tooling-host-proof-closure"}},
		{name: "proof closure", mutate: profilesEdit(func(d map[string]any) {
			host := hostProfile(d, "proof-ubuntu-22.04-x86_64")
			host["host_prerequisite_package_ids"] = []any{"git"}
		}), rules: []string{"tooling-host-proof-closure"}},
		{name: "proof capability", mutate: profilesEdit(func(d map[string]any) {
			hostProfile(d, "proof-ubuntu-22.04-x86_64")["required_capability_ids"] = []any{"git"}
		}), rules: []string{"tooling-host-proof-capability"}},
	}
}

func workflowCases() []toolingCase {
	header := "name: case\non:\n  pull_request:\npermissions:\n  contents: read\njobs:\n"
	return []toolingCase{
		{name: "workflow syntax", mutate: workflowCase("on: [\n"), rules: []string{ruleActionScan}},
		{name: "workflow not mapping", mutate: workflowCase("- one\n"), rules: []string{ruleActionScan}},
		{name: "workflow alias", mutate: workflowCase("a: &x 1\nb: *x\n"), rules: []string{ruleActionScan}},
		{name: "workflow alias in merge sequence", mutate: workflowCase("base: &b {x: 1}\njob:\n  <<: [*b]\n"), rules: []string{ruleActionScan}},
		{name: "workflow duplicate key", mutate: workflowCase("a: 1\na: 2\n"), rules: []string{ruleActionScan}},
		{name: "workflow on and true collide", mutate: workflowCase("on: push\ntrue: push\n"), rules: []string{ruleActionScan}},
		{name: "workflow bad timestamp", mutate: workflowCase("a: 2024-13-45\n"), rules: []string{ruleActionScan}},
		{name: "workflow merge override", mutate: workflowCase("a:\n  <<: {b: 1}\n  b: 2\n"), rules: []string{ruleActionScan}},
		{name: "workflow permissions", mutate: workflowCase("on: push\njobs:\n  a:\n    runs-on: x\n    steps: []\n"), rules: []string{ruleActionPerms}},
		{name: "job permission level", mutate: workflowCase(header + "  a:\n    permissions:\n      contents: admin\n    steps: []\n"), rules: []string{ruleActionPerms}},
		{name: "PR write permission", mutate: workflowCase(header + "  a:\n    permissions:\n      contents: write\n    steps: []\n"), rules: []string{ruleActionPerms}},
		{name: "protected main job", mutate: workflowCase(header + "  a:\n    if: ${{ github.ref ==   'refs/heads/main' }}\n    permissions:\n      contents: write\n    steps: []\n")},
		{name: "PR credential", mutate: workflowCase(header + "  a:\n    env:\n      T: ${{ SECRETS.TOKEN }}\n    steps: []\n"), rules: []string{ruleActionCreds}},
		{name: "retired secret scan", mutate: fileSet(".github/workflows/secret-scan.yml", header+"  ggshield:\n    permissions:\n      contents: read\n    steps:\n      - uses: docker://gitguardian/ggshield@sha256:"+strings.Repeat("a", 64)+"\n        env:\n          KEY: ${{ secrets.GITGUARDIAN_API_KEY }}\n"), rules: []string{ruleActionCreds}},
		{name: "workflow credential env", mutate: workflowCase(header[:len(header)-6] + "env:\n  T: ${{ secrets.X }}\njobs:\n  a:\n    steps: []\n"), rules: []string{ruleActionCreds}},
		{name: "secret word boundary", mutate: workflowCase(header + "  a:\n    env:\n      T: ${{ mysecrets.TOKEN }}\n    steps: []\n")},
		{name: "merge group write permission", mutate: workflowCase("on: merge_group\npermissions: {}\njobs:\n  a:\n    permissions:\n      contents: write\n    steps: []\n"), rules: []string{ruleActionPerms}},
		{name: "merge group credential", mutate: workflowCase("on: merge_group\npermissions: {}\njobs:\n  a:\n    steps:\n      - run: \"true\"\n        env:\n          T: ${{ secrets.TOKEN }}\n"), rules: []string{ruleActionCreds}},
		{name: "target main job", mutate: workflowCase("on: pull_request_target\npermissions: {}\njobs:\n  a:\n    if: github.ref == 'refs/heads/main'\n    permissions:\n      contents: write\n    env:\n      T: ${{ secrets.TOKEN }}\n    steps: []\n"), rules: []string{ruleActionPerms, ruleActionCreds}},
		{name: "index secret", mutate: workflowCase(header + "  a:\n    env:\n      T: ${{ secrets['TOKEN'] }}\n    steps: []\n"), rules: []string{ruleActionCreds}},
		{name: "all secrets", mutate: workflowCase(header + "  a:\n    env:\n      T: ${{ toJSON(secrets) }}\n    steps: []\n"), rules: []string{ruleActionCreds}},
		{name: "inherit secrets", mutate: workflowCase("on: push\npermissions: {}\njobs:\n  a:\n    uses: ./.github/workflows/zz-case.yml\n    secrets: inherit\n"), rules: []string{ruleActionCreds, "tooling-reusable-workflow"}},
		{name: "persisted checkout", mutate: workflowCase(header + "  a:\n    steps:\n      - uses: " + pinnedCheckout + "\n"), rules: []string{ruleActionCreds}},
		{name: "persisted checkout zero", mutate: workflowCase(header + "  a:\n    steps:\n      - uses: " + pinnedCheckout + "\n        with:\n          persist-credentials: 0\n"), rules: []string{ruleActionCreds}},
		{name: "unpinned action", mutate: workflowCase(header + "  a:\n    steps:\n      - uses: actions/cache@v4\n"), rules: []string{ruleActionPin}},
		{name: "unpinned docker", mutate: workflowCase(header + "  a:\n    steps:\n      - uses: docker://alpine:3\n"), rules: []string{ruleActionPin}},
		{name: "unpinned container", mutate: workflowCase(header + "  a:\n    container: alpine:3\n    services:\n      db:\n        image: postgres@sha256:" + strings.Repeat("a", 64) + "\n    steps: []\n"), rules: []string{ruleActionPin}},
		{name: "reusable contract", mutate: workflowCase("on:\n  workflow_call:\n    inputs:\n      x:\n        required: true\npermissions: {}\njobs:\n  a:\n    uses: ./.github/workflows/zz-case.yml\n    with:\n      y: 1\n"), rules: []string{"tooling-reusable-workflow"}},
		{name: "setup go", mutate: workflowCase(header + "  a:\n    steps:\n      - uses: actions/setup-go@0123456789012345678901234567890123456789\n"), rules: []string{"tooling-go-acquisition"}},
		{name: "go install version", mutate: workflowCase(header + "  a:\n    steps:\n      - run: echo; go -C tools install example.invalid/x@v1\n"), rules: []string{"tooling-go-acquisition"}},
		{name: "go word boundary", mutate: workflowCase(header + "  a:\n    steps:\n      - run: ergo install example.invalid/x@v1\n")},
		{name: "workflow jobs sequence", mutate: workflowCase("on: push\npermissions: {}\njobs: [a]\n")},
		{name: "workflow jobs null", mutate: workflowCase("on: pull_request\njobs:\n"), rules: []string{ruleActionPerms}},
		{name: "workflow jobs absent", mutate: workflowCase("on: push\n"), rules: []string{ruleActionPerms}},
		{name: "yaml 1.1 on key", mutate: workflowCase("'on': pull_request\npermissions: {}\njobs:\n  a:\n    permissions:\n      contents: write\n    steps: []\n"), rules: []string{ruleActionPerms}},
	}
}

func containerCases() []toolingCase {
	return []toolingCase{
		{name: "dockerfile missing", mutate: fileDelete(containerDockerfilePath), rules: []string{"tooling-container-profile"}},
		{name: "container base drift", mutate: fileReplace(containerDockerfilePath, "@sha256:a6", "@sha256:b6"), rules: []string{"tooling-container-base-drift"}},
		{name: "container platform", mutate: fileReplace(containerDockerfilePath, "--platform=linux/amd64", "--platform=linux/arm64"), rules: []string{"tooling-container-platform"}},
		{name: "container user", mutate: func(_ *testing.T, f *toolingFixture) {
			f.files[containerDockerfilePath] = append(f.files[containerDockerfilePath], []byte("\nuser root\n")...)
		}, rules: []string{ruleContainerUser}},
		{name: "unsafe build", mutate: fileReplace(containerDockerfilePath, "GOTOOLCHAIN=local", "GOTOOLCHAIN=auto"), rules: []string{"tooling-container-unsafe-build"}},
		{name: "container profile binding", mutate: profilesEdit(func(d map[string]any) {
			hostProfile(d, "container-ubuntu-24.04-x86_64")["base_image_identity"] = "docker.io/library/debian:12"
		}), rules: []string{"tooling-container-profile"}},
		{name: "devcontainer unsafe runtime", mutate: devcontainerEdit(func(d map[string]any) { d["privileged"] = true }), rules: []string{ruleContainerRuntime, ruleContainerShape}},
		{name: "devcontainer missing key", mutate: devcontainerEdit(func(d map[string]any) { delete(d, "containerUser") }), rules: []string{ruleContainerShape}},
		{name: "devcontainer environment", mutate: devcontainerEdit(func(d map[string]any) { d["remoteEnv"] = map[string]any{"PATH": "/tmp"} }), rules: []string{ruleContainerRuntime, ruleContainerShape}},
		{name: "devcontainer build", mutate: devcontainerEdit(func(d map[string]any) { fixtureMap(d["build"])["args"] = map[string]any{} }), rules: []string{ruleContainerShape}},
		{name: "devcontainer command", mutate: devcontainerEdit(func(d map[string]any) { d["updateContentCommand"] = "make" }), rules: []string{ruleContainerShape}},
		{name: "devcontainer uid", mutate: devcontainerEdit(func(d map[string]any) { d["updateRemoteUserUID"] = json.Number("1") }), rules: []string{ruleContainerShape}},
		{name: "devcontainer settings", mutate: devcontainerEdit(func(d map[string]any) {
			fixtureMap(fixtureMap(fixtureMap(d["customizations"])["vscode"])["settings"])["terminal.integrated.env.linux"] = map[string]any{}
		}), rules: []string{ruleContainerShape}},
		{name: "devcontainer settings newline", mutate: devcontainerEdit(func(d map[string]any) {
			fixtureMap(fixtureMap(fixtureMap(d["customizations"])["vscode"])["settings"])["x.args\n"] = "1"
		}), rules: []string{ruleContainerShape}},
		{name: "devcontainer mounts", mutate: devcontainerEdit(func(d map[string]any) { d["mounts"] = "source=x,target=/home/raes/.cache,type=volume" }), rules: []string{ruleContainerShape}},
		{name: "devcontainer host mount", mutate: devcontainerEdit(func(d map[string]any) { d["mounts"] = []any{"source=/,target=/host,type=bind"} }), rules: []string{ruleContainerRuntime}},
		{name: "devcontainer user", mutate: devcontainerEdit(func(d map[string]any) { d["remoteUser"] = "root" }), rules: []string{ruleContainerUser}},
		{name: "devcontainer unparsable", mutate: fileSet(devcontainerConfigPath, "{"), rules: []string{ruleContainerShape}},
	}
}

func selectorCases() []toolingCase {
	return []toolingCase{
		{name: "selector drift", mutate: fileReplace("implementations/go/go.mod", "go 1.27.5", "go 1.27.4"), rules: []string{"tooling-selector-drift"}},
		{name: "selector unknown artifact", mutate: func(t *testing.T, f *toolingFixture) {
			t.Helper()
			f.edit(t, selectorBindingsPath, func(d map[string]any) {
				fixtureMap(fixtureList(d["bindings"])[0])["artifact_id"] = "absent-artifact"
			})
		}, rules: []string{"tooling-selector-authority"}},
		{name: "selector duplicate", mutate: func(t *testing.T, f *toolingFixture) {
			t.Helper()
			f.edit(t, selectorBindingsPath, func(d map[string]any) {
				d["bindings"] = append(fixtureList(d["bindings"]), fixtureList(d["bindings"])[0])
			})
		}, rules: []string{"tooling-selector-binding-duplicate"}},
	}
}
