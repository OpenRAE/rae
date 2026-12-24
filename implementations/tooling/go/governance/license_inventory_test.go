package governance

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"testing"
)

const (
	licenseFixtureMod = "module example.com/product\n\ngo 1.27.5\n\nrequire example.com/a v1.2.3\n\nrequire example.com/b v0.1.0 // indirect\n"
	licenseZeroDigest = "0000000000000000000000000000000000000000000000000000000000000000"
	licenseOnesDigest = "0101010101010101010101010101010101010101010101010101010101010101"
)

// licenseFixtureSums returns the module sums that match the recorded digests.
func licenseFixtureSums(t *testing.T) string {
	t.Helper()
	sum := func(digest string) string {
		data, err := hex.DecodeString(digest)
		if err != nil {
			t.Fatal(err)
		}
		return "h1:" + base64.StdEncoding.EncodeToString(data)
	}
	zero, ones := sum(licenseZeroDigest), sum(licenseOnesDigest)
	return fmt.Sprintf("example.com/a v1.2.3 %s\nexample.com/a v1.2.3/go.mod %s\nexample.com/b v0.1.0 %s\n", zero, ones, ones)
}

func licenseTestNotice(id string) string {
	if id == licenseProduct {
		return "LICENSE"
	}
	return licenseNoticeRoot + "/" + id + "/LICENSE"
}

func licenseTestComponent(id, version, digest string) licenseComponent {
	return licenseComponent{ID: id, Name: id, Version: version, Kind: "software", Scope: "consumer", Expression: "MIT", Selected: "MIT",
		Obligations: []string{"MIT"}, SHA256: digest, Notices: []licenseEvidence{{Path: licenseTestNotice(id), SHA256: licenseDigest([]byte("terms\n")), Kind: "supplier-license"}}}
}

func licenseTestInventory() *licenseInventory {
	return &licenseInventory{
		PolicySHA256: "policy", Profiles: []string{"linux"}, Configurations: []string{"base"},
		Roots: []licenseRoot{{Profile: "linux", Configuration: "base", Components: []string{licenseProduct}}},
		Components: []licenseComponent{
			licenseTestComponent(licenseProduct, "source", licenseZeroDigest),
			licenseTestComponent("std", "go1.27.5", licenseZeroDigest),
			licenseTestComponent("example.com/a", "v1.2.3", licenseZeroDigest),
			licenseTestComponent("example.com/b", "v0.1.0", licenseOnesDigest),
		},
		Edges: []licenseEdge{
			{Parent: licenseProduct, Child: "std", Profile: "linux", Configuration: "base"},
			{Parent: licenseProduct, Child: "example.com/a", Profile: "linux", Configuration: "base"},
			{Parent: "example.com/a", Child: "example.com/b", Profile: "linux", Configuration: "base"},
			{Parent: "example.com/b", Child: "example.com/a", Profile: "linux", Configuration: "base"},
		},
		Files: []licenseFile{{Path: "source.go", SHA256: licenseDigest([]byte("package product\n")), Owner: licenseProduct}},
	}
}

func evaluateLicenseFixture(t *testing.T, inventory *licenseInventory, files map[string]string) []string {
	t.Helper()
	root := t.TempDir()
	contents := map[string]string{"LICENSE": "terms\n", "source.go": "package product\n", licenseModulePath: licenseFixtureMod, licenseModuleSumPath: licenseFixtureSums(t)}
	for _, id := range []string{"std", "x", "example.com/a", "example.com/b", "example.com/c"} {
		contents[licenseTestNotice(id)] = "terms\n"
	}
	maps.Copy(contents, files)
	for name, data := range contents {
		testWrite(t, root, name, []byte(data))
	}
	r, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.root.Close() })
	policy := licensePolicy{allowed: licenseSet([]string{"MIT", "Apache-2.0"}), prohibited: []string{"GPL-*"}, sha256: "policy"}
	got := []string{}
	for _, item := range inventory.findings(r, policy) {
		got = append(got, item.RuleID+" "+findingPath(item))
	}
	return got
}

func TestLicenseInventoryAcceptsCompleteGraph(t *testing.T) {
	t.Parallel()
	if got := evaluateLicenseFixture(t, licenseTestInventory(), nil); len(got) != 0 {
		t.Fatalf("findings = %v, want none", got)
	}
}

func TestLicenseInventoryRefusals(t *testing.T) {
	t.Parallel()
	edit := func(index int, change func(*licenseComponent)) func(*licenseInventory) {
		return func(i *licenseInventory) { change(&i.Components[index]) }
	}
	for _, tc := range []struct {
		name   string
		mutate func(*licenseInventory)
		files  map[string]string
		want   string
	}{
		{"copyleft two edges from the product", edit(3, func(c *licenseComponent) {
			c.Expression, c.Selected, c.Obligations = "GPL-2.0-only", "GPL-2.0-only", []string{"GPL-2.0-only"}
		}), nil, "license-grant example.com/b"},
		{"missing notice", edit(2, func(c *licenseComponent) { c.Notices = nil }), nil, "license-notice example.com/a"},
		{"changed notice", func(*licenseInventory) {}, map[string]string{licenseTestNotice("example.com/a"): "other\n"}, "license-evidence-digest example.com/a"},
		{"changed owned file", func(*licenseInventory) {}, map[string]string{"source.go": "package other\n"}, "license-source-digest openrae-sdl"},
		{"tool in the consumer graph", edit(2, func(c *licenseComponent) { c.Scope, c.Boundary = "tool", "CI" }), nil, "license-tool-leakage example.com/a"},
		{"native code without evidence", edit(2, func(c *licenseComponent) { c.Native = true }), nil, "license-native-provenance example.com/a"},
		{"dangling edge", func(i *licenseInventory) { i.Edges[1].Child = "absent" }, nil, "license-authority "},
		{"no roots", func(i *licenseInventory) { i.Roots = nil }, nil, "license-authority "},
		{"other policy", func(i *licenseInventory) { i.PolicySHA256 = "other" }, nil, "license-policy-binding inventory"},
		{"module without a record", func(i *licenseInventory) { i.Components = i.Components[:3]; i.Edges = i.Edges[:2] }, nil, "license-component-reconciliation example.com/b"},
		{"record outside the graph", func(i *licenseInventory) { i.Edges = i.Edges[:2] }, nil, "license-component-reconciliation example.com/b"},
		{"other module version", edit(2, func(c *licenseComponent) { c.Version = "v1.2.4" }), nil, "license-component-reconciliation example.com/a"},
		{"other module digest", edit(2, func(c *licenseComponent) { c.SHA256 = licenseOnesDigest }), nil, "license-component-reconciliation example.com/a"},
		{"record without a module", func(i *licenseInventory) {
			i.Components = append(i.Components, licenseTestComponent("example.com/c", "v1.0.0", licenseZeroDigest))
			i.Edges = append(i.Edges, licenseEdge{Parent: licenseProduct, Child: "example.com/c", Profile: "linux", Configuration: "base"})
		}, nil, "license-component-reconciliation example.com/c"},
		{"other standard library", edit(1, func(c *licenseComponent) { c.Version = "go1.27.4" }), nil, "license-component-reconciliation std"},
		{"module replacement", func(*licenseInventory) {}, map[string]string{licenseModulePath: licenseFixtureMod + "\nreplace example.com/a => ../a\n"}, "license-component-reconciliation inventory"},
		{"missing module sum", func(*licenseInventory) {}, map[string]string{licenseModuleSumPath: ""}, "license-component-reconciliation example.com/a"},
		{"unparsed module file", func(*licenseInventory) {}, map[string]string{licenseModulePath: "not a module file"}, "license-component-reconciliation inventory"},
		{"duplicate component", func(i *licenseInventory) { i.Components = append(i.Components, i.Components[2]) }, nil, "license-authority "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inventory := licenseTestInventory()
			tc.mutate(inventory)
			if got := evaluateLicenseFixture(t, inventory, tc.files); !slices.Contains(got, tc.want) {
				t.Fatalf("findings = %v, want %s", got, tc.want)
			}
		})
	}
}

func TestLicenseInventoryDataAndTools(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		component licenseComponent
		reached   bool
		want      []string
	}{
		{"attributed data", licenseComponent{ID: "data", Name: "data", Kind: "data", Scope: "consumer", Attribution: "Supplier", Paths: []string{"data.json"}, Notices: licenseTestComponent("x", "", "").Notices}, true, []string{}},
		{"certificate terms need explicit authorization", licenseComponent{ID: "data", Name: "data", Kind: "data", Scope: "consumer", Expression: "CDLA-Permissive-2.0 OR MIT", Selected: "MIT", Obligations: []string{"MIT"}, Attribution: "Supplier", Paths: []string{"data.json"}, Notices: licenseTestComponent("x", "", "").Notices}, true, []string{"license-grant data"}},
		{"data without attribution", licenseComponent{ID: "data", Name: "data", Kind: "data", Scope: "consumer", Notices: licenseTestComponent("x", "", "").Notices}, true, []string{"license-attribution data"}},
		{"executable data", licenseComponent{ID: "data", Name: "data", Kind: "data", Scope: "consumer", Attribution: "Supplier", Paths: []string{"payload.go"}, Notices: licenseTestComponent("x", "", "").Notices}, true, []string{"license-executable-data data"}},
		{"separate copyleft tool", licenseComponent{ID: "tool", Name: "tool", Kind: "software", Scope: "tool", Boundary: "CI", Expression: "GPL-2.0-only", Selected: "GPL-2.0-only"}, false, []string{}},
		{"tool without a boundary", licenseComponent{ID: "tool", Name: "tool", Kind: "software", Scope: "tool", Expression: "MIT", Selected: "MIT"}, false, []string{"license-tool-boundary tool"}},
		{"tool with an output", licenseComponent{ID: "tool", Name: "tool", Kind: "software", Scope: "tool", Boundary: "CI", Expression: "MIT", Selected: "MIT", Outputs: []string{"generated"}}, false, []string{"license-tool-boundary tool"}},
		{"tool that owns a shipped file", licenseComponent{ID: "tool", Name: "tool", Kind: "software", Scope: "tool", Boundary: "CI", Expression: "MIT", Selected: "MIT", Paths: []string{"source.go"}}, false, []string{"license-tool-leakage tool"}},
		{"tool with unresolved terms", licenseComponent{ID: "tool", Name: "tool", Kind: "software", Scope: "tool", Boundary: "CI"}, false, []string{"license-tool-grant-evidence tool"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inventory := licenseTestInventory()
			inventory.Components = append(inventory.Components, tc.component)
			if tc.reached {
				inventory.Edges = append(inventory.Edges, licenseEdge{Parent: licenseProduct, Child: tc.component.ID, Profile: "linux", Configuration: "base"})
			}
			if got := evaluateLicenseFixture(t, inventory, nil); !slices.Equal(got, tc.want) {
				t.Fatalf("findings = %v, want %v", got, tc.want)
			}
		})
	}
}
