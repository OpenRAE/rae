package governance

import (
	"encoding/json"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// shippedLicenseExpressions records the reviewed terms of each shipped module.
// The stored supplier notices are the evidence for each expression.
func shippedLicenseExpressions() map[string][]string {
	bsd, mit, apache := []string{"BSD-3-Clause"}, []string{"MIT"}, []string{"Apache-2.0"}
	return map[string][]string{
		licenseStandardLibrary:                     bsd,
		licenseWazuhModule:                         {"Apache-2.0", "Zlib"},
		"github.com/goccy/go-yaml":                 mit,
		"github.com/google/go-cmp":                 bsd,
		"github.com/google/jsonschema-go":          mit,
		"github.com/gowebpki/jcs":                  apache,
		"github.com/klauspost/cpuid/v2":            mit,
		"github.com/knqyf263/go-rpm-version":       mit,
		"github.com/modelcontextprotocol/go-sdk":   {"Apache-2.0", "MIT"},
		"github.com/santhosh-tekuri/jsonschema/v6": apache,
		"github.com/segmentio/asm":                 mit,
		"github.com/segmentio/encoding":            mit,
		"github.com/spf13/pflag":                   bsd,
		"github.com/yosida95/uritemplate/v3":       bsd,
		"github.com/zeebo/blake3":                  {"CC0-1.0"},
		"go.yaml.in/yaml/v3":                       {"Apache-2.0", "MIT"},
		"golang.org/x/oauth2":                      bsd,
		"golang.org/x/sync":                        bsd,
		"golang.org/x/sys":                         bsd,
		"golang.org/x/text":                        bsd,
		"golang.org/x/time":                        bsd,
	}
}

// loadLicenseFile copies one checkout file into the fixture.
func loadLicenseFile(t *testing.T, fixture *toolingFixture, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(checkoutRoot, name)) // #nosec G304 -- Fixture paths are fixed tooling authorities in the trusted checkout.
	if err != nil {
		t.Fatal(err)
	}
	fixture.files[name] = data
	return data
}

// supplierNotices records each stored notice file of one supplier.
func supplierNotices(t *testing.T, fixture *toolingFixture, supplier string) []licenseEvidence {
	t.Helper()
	directory := toolingRoot + "/licenses/notices/go/" + supplier
	entries, err := os.ReadDir(filepath.Join(checkoutRoot, directory))
	if err != nil {
		t.Fatal(err)
	}
	records := []licenseEvidence{}
	for _, entry := range entries {
		if !entry.IsDir() {
			name := path.Join(directory, entry.Name())
			records = append(records, licenseEvidence{Path: name, SHA256: licenseDigest(loadLicenseFile(t, fixture, name)), Kind: "supplier-license"})
		}
	}
	return records
}

// shippedLicenseRecord returns one inventory record in the schema form.
func shippedLicenseRecord(name string, module licenseModule, grants []string, notices []licenseEvidence) map[string]any {
	digest := module.sha256
	if digest == "" {
		digest = licenseZeroDigest
	}
	expression := strings.Join(grants, " AND ")
	return map[string]any{"component_id": name, "name": name, "version": module.version, "kind": "software", "origin": name, "scope": "consumer", "rationale": "Reviewed supplier notices.",
		"expression": expression, "selected": expression, "obligations": grants, "execution_boundary": "", "attribution": "", "sha256": digest, "native": false,
		"paths": []any{}, "native_inputs": []any{}, "outputs": []any{}, "notices": notices, "provenance": []any{}}
}

// shippedLicenseFixture adds the release module files, the stored notices and
// one inventory in the activated form to the policy fixture.
func shippedLicenseFixture(t *testing.T) *toolingFixture {
	t.Helper()
	const product, profile = licenseProduct, "linux-x86_64"
	fixture := licenseFixture(t)
	for _, name := range []string{toolingSchemas[licenseInventoryPath], licenseModulePath, licenseModuleSumPath} {
		loadLicenseFile(t, fixture, name)
	}
	modules, err := readLicenseModules(openLicenseCheckout(t))
	if err != nil {
		t.Fatal(err)
	}
	own := []licenseEvidence{{Path: "LICENSE", SHA256: licenseDigest(loadLicenseFile(t, fixture, "LICENSE")), Kind: "repository-license"}}
	components := []any{shippedLicenseRecord(product, licenseModule{version: "source"}, []string{"MIT"}, own)}
	edges := []any{}
	expressions := shippedLicenseExpressions()
	for name, module := range modules {
		grants, reviewed := expressions[name]
		if !reviewed {
			t.Fatalf("%s has no reviewed license expression", name)
		}
		notices := supplierNotices(t, fixture, name)
		if slices.Contains(grants, "Zlib") {
			notices = append(notices, supplierNotices(t, fixture, "zlib")...)
		}
		components = append(components, shippedLicenseRecord(name, module, grants, notices))
		edges = append(edges, map[string]any{"parent": product, "child": name, "profile": profile, "configuration": "base", "relationship": "module", "marker": "", "extra": "", "evidence_sha256": licenseZeroDigest})
	}
	data, err := json.Marshal(map[string]any{"schema_version": "raes-license-inventory/v1", "policy_sha256": licenseDigest(fixture.files[licensePolicyPath]), "profiles": []any{profile}, "configurations": []any{"base"},
		"roots": []any{map[string]any{"profile": profile, "configuration": "base", "components": []any{product}}}, "components": components, "edges": edges, "files": []any{}, "delivery": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	fixture.files[licenseInventoryPath] = data
	return fixture
}

// TestLicenseInventoryOfTheRepository evaluates the recorded inventory, and
// compares its module records with the reviewed terms.
func TestLicenseInventoryOfTheRepository(t *testing.T) {
	t.Parallel()
	r := openLicenseCheckout(t)
	if got := licenseFindings(r); len(got) != 0 {
		t.Fatalf("findings = %v, want none", got)
	}
	var recorded licenseInventory
	readCheckoutJSON(t, licenseInventoryPath, &recorded)
	shipped, err := os.ReadFile(filepath.Join(checkoutRoot, "THIRD_PARTY_NOTICES.md"))
	if err != nil {
		t.Fatal(err)
	}
	expressions := shippedLicenseExpressions()
	for _, record := range recorded.Components {
		if record.Scope != "consumer" || record.ID == licenseProduct {
			continue
		}
		if want := strings.Join(expressions[record.Name], " AND "); want == "" || record.Expression != want || record.Selected != want {
			t.Errorf("%s has the terms %q and %q, want %q", record.ID, record.Expression, record.Selected, want)
		}
		if !strings.Contains(string(shipped), "- `"+record.Name+"` "+record.Version+": ") {
			t.Errorf("the shipped notices omit %s %s", record.Name, record.Version)
		}
		for _, notice := range record.Notices {
			requireShippedNotice(t, string(shipped), notice.Path)
		}
	}
}

func requireShippedNotice(t *testing.T, shipped, path string) {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(checkoutRoot, path)) // #nosec G304 -- A notice that the checkout records.
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(shipped, noticeText(string(text))) {
		t.Errorf("the shipped notices omit the text of %s", path)
	}
}

// noticeText removes the space at line ends, which the shipped file cannot hold.
func noticeText(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t\r")
	}
	return strings.Join(lines, "\n")
}

// TestToolingPolicyEvaluatesTheLicenseInventory requires the license rules in
// the repository policy check.
func TestToolingPolicyEvaluatesTheLicenseInventory(t *testing.T) {
	t.Parallel()
	fixture := newToolingFixture(t)
	fixture.edit(t, licenseInventoryPath, func(d map[string]any) { d["policy_sha256"] = licenseZeroDigest })
	findings := goToolingFindings(t, fixture.write(t))
	if len(findings) != 1 || findings[0].RuleID != "license-policy-binding" {
		t.Fatalf("findings = %v, want only the policy binding", findings)
	}
}

// TestLicenseFileDigestPermitsOnlyVersionChange covers the source files whose
// version literal Release Please updates.
func TestLicenseFileDigestPermitsOnlyVersionChange(t *testing.T) {
	t.Parallel()
	const name = "implementations/go/internal/base/release/release.go"
	source := func(version, tail string) []byte {
		return []byte("package release\n\nconst version = \"" + version + "\" // x-release-please-version\n" + tail)
	}
	for _, tc := range []struct {
		name    string
		current []byte
		valid   bool
	}{
		{"same bytes", source("1.0.0", ""), true},
		{"other version", source("1.1.0", ""), true},
		{"other code", source("1.0.0", "var changed bool\n"), false},
		{"no marker", []byte("package release\n"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := shippedLicenseFixture(t)
			fixture.files[name] = tc.current
			recorded := licenseDigest(source("release-managed", ""))
			fixture.edit(t, licenseInventoryPath, func(d map[string]any) {
				d["files"] = []any{map[string]any{"path": name, "sha256": recorded, "owner": licenseProduct}}
			})
			got := checkLicenseFixture(t, fixture)
			if slices.Contains(got, "license-source-digest "+licenseProduct) == tc.valid {
				t.Fatalf("findings = %v, want valid = %v", got, tc.valid)
			}
		})
	}
}

func fixtureComponent(document map[string]any, id string) map[string]any {
	for _, component := range fixtureList(document["components"]) {
		if record := fixtureMap(component); record["component_id"] == id {
			return record
		}
	}
	return nil
}

// checkLicenseFixture evaluates one fixture and returns its rules and paths.
func checkLicenseFixture(t *testing.T, fixture *toolingFixture) []string {
	t.Helper()
	root := t.TempDir()
	for name, data := range fixture.files {
		testWrite(t, root, name, data)
	}
	r, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.root.Close() })
	got := []string{}
	for _, item := range licenseFindings(r) {
		got = append(got, item.RuleID+" "+findingPath(item))
	}
	return got
}

func openLicenseCheckout(t *testing.T) *repository {
	t.Helper()
	r, err := openRepository(checkoutRoot)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.root.Close() })
	return r
}

func TestLicenseCheckOfShippedModules(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		mutate func(*testing.T, *toolingFixture)
		want   []string
	}{
		{"reviewed modules", func(*testing.T, *toolingFixture) {}, []string{}},
		{"changed policy bytes", func(_ *testing.T, f *toolingFixture) {
			f.files[licensePolicyPath] = append(f.files[licensePolicyPath], '\n')
		}, []string{"license-policy-binding inventory"}},
		{"module update without a review", func(_ *testing.T, f *toolingFixture) {
			f.files[licenseModulePath] = append(f.files[licenseModulePath], "\nrequire example.com/new v1.0.0\n"...)
		}, []string{"license-component-reconciliation example.com/new"}},
		{"unknown inventory field", func(t *testing.T, f *toolingFixture) {
			t.Helper()
			f.edit(t, licenseInventoryPath, func(d map[string]any) { d["waiver"] = true })
		}, []string{"license-authority "}},
		{"missing inventory", func(_ *testing.T, f *toolingFixture) { delete(f.files, licenseInventoryPath) }, []string{"license-authority "}},
		{"missing policy", func(_ *testing.T, f *toolingFixture) { delete(f.files, licensePolicyPath) }, []string{"license-authority "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := shippedLicenseFixture(t)
			tc.mutate(t, fixture)
			got := checkLicenseFixture(t, fixture)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("findings = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestLicenseCheckRefusesInvalidInventories covers each inventory state that
// the Python reader or evaluator also refuses.
func TestLicenseCheckRefusesInvalidInventories(t *testing.T) {
	t.Parallel()
	const authority = "license-authority "
	first := func(d map[string]any, field string) map[string]any { return fixtureMap(fixtureList(d[field])[0]) }
	extend := func(d map[string]any, field string, value any) { d[field] = append(fixtureList(d[field]), value) }
	varied := func(record map[string]any, field string, value any) map[string]any {
		changed := maps.Clone(record)
		changed[field] = value
		return changed
	}
	license := func(f *toolingFixture) []licenseEvidence {
		return []licenseEvidence{{Path: "LICENSE", SHA256: licenseDigest(f.files["LICENSE"]), Kind: "repository-license"}}
	}
	for _, tc := range []struct {
		name   string
		change func(*toolingFixture, map[string]any)
		want   string
	}{
		{"duplicate edge", func(_ *toolingFixture, d map[string]any) { extend(d, "edges", first(d, "edges")) }, authority},
		{"dangling unreachable edge", func(_ *toolingFixture, d map[string]any) {
			extend(d, "edges", varied(first(d, "edges"), "parent", "absent"))
		}, authority},
		{"edge of an unknown profile", func(_ *toolingFixture, d map[string]any) {
			extend(d, "edges", varied(first(d, "edges"), "profile", "other"))
		}, authority},
		{"profile without a root", func(_ *toolingFixture, d map[string]any) { extend(d, "profiles", "other") }, authority},
		{"root of an unknown profile", func(_ *toolingFixture, d map[string]any) { first(d, "roots")["profile"] = "other" }, authority},
		{"duplicate root", func(_ *toolingFixture, d map[string]any) { extend(d, "roots", first(d, "roots")) }, authority},
		{"dangling root", func(_ *toolingFixture, d map[string]any) { extend(first(d, "roots"), "components", "absent") }, authority},
		{"dangling native input", func(_ *toolingFixture, d map[string]any) { first(d, "components")["native_inputs"] = []any{"absent"} }, authority},
		{"unsafe component path", func(_ *toolingFixture, d map[string]any) { first(d, "components")["paths"] = []any{"../outside"} }, authority},
		{"unsafe output path", func(_ *toolingFixture, d map[string]any) { first(d, "components")["outputs"] = []any{"/outside"} }, authority},
		{"unknown file owner", func(f *toolingFixture, d map[string]any) {
			extend(d, "files", map[string]any{"path": "LICENSE", "sha256": licenseDigest(f.files["LICENSE"]), "owner": "absent"})
		}, authority},
		{"duplicate file", func(f *toolingFixture, d map[string]any) {
			file := map[string]any{"path": "LICENSE", "sha256": licenseDigest(f.files["LICENSE"]), "owner": licenseProduct}
			d["files"] = []any{file, file}
		}, authority},
		{"duplicate component", func(_ *toolingFixture, d map[string]any) { extend(d, "components", first(d, "components")) }, authority},
		{"duplicate module identity", func(_ *toolingFixture, d map[string]any) {
			extend(d, "components", varied(first(d, "components"), "component_id", "second"))
		}, authority},
		{"copyleft native input", func(f *toolingFixture, d map[string]any) {
			extend(d, "components", shippedLicenseRecord("embedded", licenseModule{version: "1"}, []string{"GPL-2.0-only"}, license(f)))
			first(d, "components")["native_inputs"] = []any{"embedded"}
		}, "license-grant embedded"},
		{"additional software root", func(f *toolingFixture, d map[string]any) {
			extend(d, "components", shippedLicenseRecord("extra", licenseModule{version: "source"}, []string{"MIT"}, license(f)))
			extend(first(d, "roots"), "components", "extra")
		}, "license-component-reconciliation extra"},
		{"root without the product", func(_ *toolingFixture, d map[string]any) {
			first(d, "roots")["components"] = []any{licenseStandardLibrary}
		}, "license-graph " + licenseProduct},
		{"unknown tool license", func(_ *toolingFixture, d map[string]any) {
			tool := shippedLicenseRecord("tool", licenseModule{version: "1"}, []string{"MadeUpLicense"}, []licenseEvidence{})
			tool["scope"], tool["execution_boundary"] = "tool", "CI"
			extend(d, "components", tool)
		}, "license-tool-grant-evidence tool"},
		{"unknown tool license exception", func(_ *toolingFixture, d map[string]any) {
			tool := shippedLicenseRecord("tool", licenseModule{version: "1"}, []string{"GPL-2.0-only WITH made-up-exception"}, []licenseEvidence{})
			tool["scope"], tool["execution_boundary"] = "tool", "CI"
			extend(d, "components", tool)
		}, "license-tool-grant-evidence tool"},
		{"supplier metadata without a reader", func(f *toolingFixture, d map[string]any) {
			first(d, "components")["provenance"] = []licenseEvidence{{Path: "LICENSE", SHA256: licenseDigest(f.files["LICENSE"]), Kind: "supplier-metadata"}}
		}, "license-supplier-legal-evidence " + licenseProduct},
		{"module that cites only the repository license", func(f *toolingFixture, d map[string]any) {
			const module = "github.com/spf13/pflag"
			delete(f.files, licenseNoticeRoot+"/"+module+"/LICENSE")
			fixtureComponent(d, module)["notices"] = license(f)
		}, "license-supplier-legal-evidence github.com/spf13/pflag"},
		{"embedded supplier without its notice", func(_ *toolingFixture, d map[string]any) {
			record := fixtureComponent(d, licenseWazuhModule)
			record["notices"] = slices.DeleteFunc(fixtureList(record["notices"]), func(notice any) bool {
				name, ok := fixtureMap(notice)["path"].(string)
				return ok && strings.Contains(name, "/zlib/")
			})
		}, "license-supplier-legal-evidence " + licenseWazuhModule},
		{"unrecorded supplier notice", func(f *toolingFixture, _ map[string]any) {
			f.files[toolingRoot+"/licenses/notices/go/github.com/spf13/pflag/NOTICE"] = []byte("Additional terms\n")
		}, "license-supplier-legal-evidence github.com/spf13/pflag"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fixture := shippedLicenseFixture(t)
			fixture.edit(t, licenseInventoryPath, func(d map[string]any) { tc.change(fixture, d) })
			if got := checkLicenseFixture(t, fixture); !slices.Contains(got, tc.want) {
				t.Fatalf("findings = %v, want %s", got, tc.want)
			}
		})
	}
}

func TestLicenseToolTermsUseKnownIdentifiers(t *testing.T) {
	t.Parallel()
	for expression, want := range map[string]bool{
		"MIT": true, "MPL-2.0": true, "CC-BY-3.0": true, "LicenseRef-Supplier-Terms": true, "GPL-2.0-only WITH Classpath-exception-2.0": true,
		"MadeUpLicense": false, "GPL-MadeUp": false, "LicenseRef-": false, "MIT AND MadeUpLicense": false,
	} {
		if got := resolvedLicenseSelection(licenseComponent{Expression: expression, Selected: expression}); got != want {
			t.Errorf("%s resolved = %v, want %v", expression, got, want)
		}
	}
}
