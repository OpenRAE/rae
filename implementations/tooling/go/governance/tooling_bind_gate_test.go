package governance

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const (
	gateFixtureDigest = "1111111111111111111111111111111111111111111111111111111111111111"
	gateFixtureEntry  = `{"path":"bin/tool","sha256":"` + gateFixtureDigest + `","size":1,"executable":true}`
	gateFixtureTool   = `{"artifact_id":"tool","version":"1.0","artifact_class":"archive","policy_refs":["policy"],
"source":{"repository":"owner/tool","release":"v1.0","asset":"tool.tar.gz","locator_refs":["locator"]},
"platform":{"platform_id":"linux-amd64","profile_ids":["core"],"source_urls":["https://example.test/tool.tar.gz"],
"raw_manifest":[` + gateFixtureEntry + `],"installed_manifest":[` + gateFixtureEntry + `],"host_profile_ids":[],
"installed_tree":{"format":"tar.gz","manifest_sha256":"` + gateFixtureDigest + `","file_count":1,"directory_count":1,"symlink_count":0,"expanded_bytes":1}}}`
	gateFixtureDescriptor = `{"digest":"sha256:` + gateFixtureDigest + `","size":1}`
	gateFixtureImage      = `{"artifact_id":"image","version":"1.0","artifact_class":"oci-image","policy_refs":["policy"],
"source":{"repository":"owner/image","release":"v1.0","asset":"image","locator_refs":["locator"]},
"platform":{"platform_id":"linux-amd64","profile_ids":["core"],"source_urls":["https://example.test/image"],"raw_manifest":[` + gateFixtureEntry + `],
"installed_identity":{"implementation":"image","version":"1.0","abi":"none","target":"linux"},
"oci_graph":{"architecture":"amd64","os":"linux","variant":null,"index":` + gateFixtureDescriptor + `,"manifest":` + gateFixtureDescriptor + `,
"config":` + gateFixtureDescriptor + `,"layers":[` + gateFixtureDescriptor + `],"diff_ids":["sha256:` + gateFixtureDigest + `"]}}}`
)

// gateDocument decodes a selection document after one dotted change. A nil
// value deletes the member.
func gateDocument(t *testing.T, source, target string, value any) *mapping {
	t.Helper()
	var document map[string]any
	decoder := json.NewDecoder(strings.NewReader(source))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		t.Fatal(err)
	}
	if target != "" {
		names := strings.Split(target, ".")
		owner := document
		for _, name := range names[:len(names)-1] {
			child, ok := owner[name].(map[string]any)
			if !ok {
				t.Fatalf("fixture has no object at %s", name)
			}
			owner = child
		}
		if value == nil {
			delete(owner, names[len(names)-1])
		} else {
			owner[names[len(names)-1]] = value
		}
	}
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeJSON(data, 1<<20, true)
	if err != nil {
		t.Fatal(err)
	}
	result, ok := decoded.(*mapping)
	if !ok {
		t.Fatal("fixture is not an object")
	}
	return result
}

type gateRefusal struct {
	target string
	value  any
	want   error
}

func gateEntryWith(name string, value any) []any {
	entry := map[string]any{"path": "bin/tool", "sha256": gateFixtureDigest, "size": 1, "executable": true}
	entry[name] = value
	return []any{entry}
}

func gateTreeWith(name string, value any) map[string]any {
	tree := map[string]any{"format": "tar.gz", "manifest_sha256": gateFixtureDigest, "file_count": 1, "directory_count": 1, "symlink_count": 0, "expanded_bytes": 1}
	tree[name] = value
	return tree
}

func TestAcquisitionGateRefusesAnIncompleteToolSelection(t *testing.T) {
	runGateRefusals(t, gateFixtureTool, ArtifactRequest{ArtifactID: "tool", Version: "1.0", PlatformID: "linux-amd64", ProfileID: "core"}, []gateRefusal{
		{"source", nil, errGateResponse},
		{"platform", nil, errGateResponse},
		{"platform.raw_manifest", nil, errGateResponse},
		{"platform.source_urls", nil, errGateResponse},
		{"platform.source_urls", []any{}, errGateResponse},
		{"source.locator_refs", nil, errGateResponse},
		{"source.locator_refs", []any{"one", "two"}, errGateResponse},
		{"policy_refs", []any{}, errGateResponse},
		{"artifact_class", "", errGateResponse},
		{"version", nil, errGateResponse},
		{"artifact_id", "other", errGateResponse},
		{"platform.profile_ids", nil, errGateResponse},
		{"platform.profile_ids", []any{"other"}, errGateResponse},
		{"source.repository", "", errGateResponse},
		{"platform.installed_manifest", nil, errGateResponse},
		{"platform.installed_manifest", "text", errGateResponse},
		{"platform.installed_manifest", []any{}, errGateResponse},
		{"platform.installed_manifest", gateEntryWith("size", 0), errGateSize},
		{"platform.raw_manifest", []any{"text"}, errGateEntry},
		{"platform.raw_manifest", gateEntryWith("path", "../escape"), errGatePath},
		{"platform.raw_manifest", gateEntryWith("path", "/absolute"), errGatePath},
		{"platform.raw_manifest", gateEntryWith("sha256", "short"), errGateDigest},
		{"platform.raw_manifest", gateEntryWith("size", 0), errGateSize},
		{"platform.raw_manifest", gateEntryWith("executable", "yes"), errGateExecutable},
		{"platform.installed_tree", map[string]any{"format": "tar.gz"}, errGateInstalledTree},
		{"platform.installed_tree", gateTreeWith("format", "zip"), errGateInstalledTree},
		{"platform.installed_tree", gateTreeWith("manifest_sha256", "short"), errGateInstalledTree},
		{"platform.installed_tree", gateTreeWith("file_count", 0), errGateInstalledTree},
		{"platform.installed_tree", gateTreeWith("symlink_count", -1), errGateInstalledTree},
	})
}

func TestAcquisitionGateRefusesAnIncompleteImageSelection(t *testing.T) {
	short := map[string]any{"digest": "sha256:short", "size": 1}
	runGateRefusals(t, gateFixtureImage, ArtifactRequest{ArtifactID: "image", Version: "1.0", PlatformID: "linux-amd64", ProfileID: "core"}, []gateRefusal{
		{"platform.installed_identity", nil, errGateResponse},
		{"platform.installed_identity", "text", errGateIdentity},
		{"platform.installed_identity.abi", "", errGateIdentity},
		{"platform.oci_graph", "text", errGateResponse},
		{"platform.oci_graph.architecture", "", errGateResponse},
		{"platform.oci_graph.variant", "", errGateResponse},
		{"platform.oci_graph.index", short, errGateResponse},
		{"platform.oci_graph.config", map[string]any{"digest": "sha256:" + gateFixtureDigest, "size": 0}, errGateResponse},
		{"platform.oci_graph.layers", []any{}, errGateResponse},
		{"platform.oci_graph.layers", []any{short}, errGateResponse},
		{"platform.oci_graph.diff_ids", []any{}, errGateResponse},
		{"platform.oci_graph.diff_ids", []any{"sha256:short"}, errGateResponse},
	})
}

func runGateRefusals(t *testing.T, source string, request ArtifactRequest, refusals []gateRefusal) {
	t.Helper()
	if err := gateSelection(Selection{gateDocument(t, source, "", nil)}, request); err != nil {
		t.Fatalf("the complete selection is refused: %v", err)
	}
	for _, refusal := range refusals {
		selection := Selection{gateDocument(t, source, refusal.target, refusal.value)}
		if err := gateSelection(selection, request); !errors.Is(err, refusal.want) {
			t.Errorf("%s = %v: error %v, want %v", refusal.target, refusal.value, err, refusal.want)
		}
	}
}

const gateFixtureHost = `{"host_profile_id":"host","platform_id":"linux-amd64","bootstrap_payload_ids":["tool"]}`

func TestAcquisitionGateChecksEachHostPayload(t *testing.T) {
	host := gateDocument(t, gateFixtureHost, "", nil)
	complete := Selection{gateDocument(t, gateFixtureTool, "", nil)}
	if !gateHost(HostSelection{host, []Selection{complete}, gateFixtureDigest}, "host") {
		t.Fatal("the complete host selection is refused")
	}
	hosts := map[string]HostSelection{
		"no payload":        {host, nil, gateFixtureDigest},
		"other host":        {gateDocument(t, gateFixtureHost, "host_profile_id", "other"), []Selection{complete}, gateFixtureDigest},
		"no lock digest":    {host, []Selection{complete}, "short"},
		"repeated payload":  {gateDocument(t, gateFixtureHost, "bootstrap_payload_ids", []any{"tool", "tool"}), []Selection{complete, complete}, gateFixtureDigest},
		"undeclared":        {gateDocument(t, gateFixtureHost, "bootstrap_payload_ids", []any{"other"}), []Selection{complete}, gateFixtureDigest},
		"other platform":    {gateDocument(t, gateFixtureHost, "platform_id", "linux-arm64"), []Selection{complete}, gateFixtureDigest},
		"unreadable intent": {gateDocument(t, gateFixtureHost, "bootstrap_payload_ids", "tool"), []Selection{complete}, gateFixtureDigest},
	}
	for name, selection := range hosts {
		if gateHost(selection, "host") {
			t.Errorf("%s: the host selection is admitted", name)
		}
	}
	for _, change := range []gateRefusal{
		{target: "source"}, {target: "platform.source_urls", value: []any{}}, {target: "policy_refs", value: []any{}},
		{target: "platform.raw_manifest", value: gateEntryWith("path", "../escape")},
		{target: "platform.installed_manifest", value: gateEntryWith("sha256", "short")},
		{target: "platform.installed_manifest", value: []any{}},
		{target: "platform.host_profile_ids", value: []any{"other"}},
		{target: "source.release", value: ""},
	} {
		payload := Selection{gateDocument(t, gateFixtureTool, change.target, change.value)}
		if gateHost(HostSelection{host, []Selection{payload}, gateFixtureDigest}, "host") {
			t.Errorf("%s = %v: the host payload is admitted", change.target, change.value)
		}
	}
}
