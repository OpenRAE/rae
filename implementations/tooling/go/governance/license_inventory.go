package governance

import (
	"encoding/base64"
	"encoding/hex"
	"io/fs"
	"path"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"
)

const (
	licenseModulePath    = toolingRoot + "/release/sdl/sdl.mod"
	licenseModuleSumPath = toolingRoot + "/release/sdl/sdl.sum"
	licenseNoticeRoot    = toolingRoot + "/licenses/notices/go"

	licenseProduct         = "openrae-sdl"
	licenseStandardLibrary = "std"
	licenseWholeInventory  = "inventory"
	licenseWazuhModule     = "github.com/autonubil/go-wazuh"
	licenseScopeTool       = "tool"
	licenseKindData        = "data"
	licenseReconciliation  = "component-reconciliation"

	pythonExtension = ".py"
)

type licenseEvidence struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Kind   string `json:"kind"`
}

type licenseComponent struct {
	ID          string            `json:"component_id"`
	Name        string            `json:"name"`
	Version     string            `json:"version"`
	Kind        string            `json:"kind"`
	Scope       string            `json:"scope"`
	Expression  string            `json:"expression"`
	Selected    string            `json:"selected"`
	Obligations []string          `json:"obligations"`
	Boundary    string            `json:"execution_boundary"`
	Attribution string            `json:"attribution"`
	SHA256      string            `json:"sha256"`
	Native      bool              `json:"native"`
	Paths       []string          `json:"paths"`
	Outputs     []string          `json:"outputs"`
	Embedded    []string          `json:"native_inputs"`
	Notices     []licenseEvidence `json:"notices"`
	Provenance  []licenseEvidence `json:"provenance"`
}

type licenseEdge struct {
	Parent        string `json:"parent"`
	Child         string `json:"child"`
	Profile       string `json:"profile"`
	Configuration string `json:"configuration"`
	Relationship  string `json:"relationship"`
	Marker        string `json:"marker"`
	Extra         string `json:"extra"`
	Evidence      string `json:"evidence_sha256"`
}

type licenseRoot struct {
	Profile       string   `json:"profile"`
	Configuration string   `json:"configuration"`
	Components    []string `json:"components"`
}

type licenseFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Owner  string `json:"owner"`
}

// licenseInventory records each component that the repository uses or ships.
type licenseInventory struct {
	PolicySHA256   string             `json:"policy_sha256"`
	Profiles       []string           `json:"profiles"`
	Configurations []string           `json:"configurations"`
	Roots          []licenseRoot      `json:"roots"`
	Components     []licenseComponent `json:"components"`
	Edges          []licenseEdge      `json:"edges"`
	Files          []licenseFile      `json:"files"`
}

// licenseFinding reports a rule and a component. It never includes supplier text.
func licenseFinding(rule, component string) Finding {
	return finding("license-"+rule, "consumer license evidence failed validation", component)
}

// findings evaluates each consumer graph, the recorded evidence and the
// modules of the release module file.
func (i *licenseInventory) findings(r *repository, policy licensePolicy) []Finding {
	if !i.wellFormed() {
		return licenseAuthorityFinding()
	}
	findings := i.recordFindings(r)
	if i.PolicySHA256 != policy.sha256 {
		findings = append(findings, licenseFinding("policy-binding", licenseWholeInventory))
	}
	modules, err := readLicenseModules(r)
	if err != nil {
		findings = append(findings, licenseFinding(licenseReconciliation, licenseWholeInventory))
	}
	records := make(map[string]licenseComponent, len(i.Components))
	for _, record := range i.Components {
		records[record.ID] = record
	}
	for _, root := range i.Roots {
		if !slices.Contains(root.Components, licenseProduct) {
			findings = append(findings, licenseFinding("graph", licenseProduct))
		}
		reached := i.reachable(root, records)
		for _, record := range reached {
			findings = append(findings, consumerLicenseFindings(policy, record)...)
		}
		if err == nil {
			findings = append(findings, modules.findings(reached)...)
		}
	}
	return uniqueFindings(findings)
}

// recordFindings checks the evidence of each record and the digest of each
// owned file.
func (i *licenseInventory) recordFindings(r *repository) []Finding {
	findings := []Finding{}
	for _, record := range i.Components {
		findings = append(findings, i.evidenceFindings(r, record)...)
	}
	for _, file := range i.Files {
		if !licenseSourceMatches(r, file) {
			findings = append(findings, licenseFinding("source-digest", file.Owner))
		}
	}
	return findings
}

// licenseSourceMatches compares one owned source file with its record. A new
// release version alone does not change the digest.
func licenseSourceMatches(r *repository, file licenseFile) bool {
	if !regularRepoFile(r, file.Path) {
		return false
	}
	data, err := r.readLimit(file.Path, toolingAuthorityLimit)
	if err != nil {
		return false
	}
	digest, err := researchcapture.ReleaseSourceDigest(file.Path, data)
	return err == nil && digest == file.SHA256
}

// reachable walks one consumer graph, including embedded native code. The
// structure check has already resolved each identity.
func (i *licenseInventory) reachable(root licenseRoot, records map[string]licenseComponent) []licenseComponent {
	reached := []licenseComponent{}
	visited := map[string]bool{}
	pending := slices.Clone(root.Components)
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if visited[id] {
			continue
		}
		visited[id] = true
		reached = append(reached, records[id])
		pending = append(pending, records[id].Embedded...)
		for _, edge := range i.Edges {
			if edge.Parent == id && edge.Profile == root.Profile && edge.Configuration == root.Configuration {
				pending = append(pending, edge.Child)
			}
		}
	}
	return reached
}

// consumerLicenseFindings evaluates one shipped component. No inventory format
// carries native build evidence, so native code is refused.
func consumerLicenseFindings(policy licensePolicy, record licenseComponent) []Finding {
	findings := []Finding{}
	if record.Kind == licenseKindData {
		findings = append(findings, dataLicenseFindings(policy, record)...)
	} else {
		if _, err := policy.grants(record.Expression, record.Selected, record.Obligations); err != nil {
			findings = append(findings, licenseFinding("grant", record.ID))
		}
		if len(record.Notices) == 0 {
			findings = append(findings, licenseFinding("notice", record.ID))
		}
	}
	if record.Native {
		findings = append(findings, licenseFinding("native-provenance", record.ID))
	}
	if record.Scope == licenseScopeTool {
		findings = append(findings, licenseFinding("tool-leakage", record.ID))
	}
	return findings
}

// dataLicenseFindings evaluates shipped data. Data can carry supplier terms
// without an SPDX expression. A recorded expression must be approved.
func dataLicenseFindings(policy licensePolicy, record licenseComponent) []Finding {
	findings := []Finding{}
	// Certificate data needs the explicit authorization retained by Python.
	if strings.Contains(record.Expression, "CDLA-Permissive-2.0") || strings.Contains(record.Selected, "CDLA-Permissive-2.0") {
		findings = append(findings, licenseFinding("grant", record.ID))
	}
	if record.Expression != "" || record.Selected != "" {
		if _, err := policy.grants(record.Expression, record.Selected, record.Obligations); err != nil {
			findings = append(findings, licenseFinding("grant", record.ID))
		}
	}
	if record.Attribution == "" || len(record.Notices) == 0 {
		findings = append(findings, licenseFinding("attribution", record.ID))
	}
	if slices.ContainsFunc(record.Paths, executableLicensePath) {
		findings = append(findings, licenseFinding("executable-data", record.ID))
	}
	return findings
}

func executableLicensePath(name string) bool {
	return slices.Contains([]string{".go", ".s", pythonExtension, ".js", ".rs", ".so", ".dylib", ".dll", ".exe", ".pyd", ".a", ".sh"}, strings.ToLower(path.Ext(name)))
}

// evidenceFindings checks the recorded files of one component and the
// separation of a tool from the shipped files.
func (i *licenseInventory) evidenceFindings(r *repository, record licenseComponent) []Finding {
	findings := []Finding{}
	for _, evidence := range slices.Concat(record.Notices, record.Provenance) {
		if !licenseEvidenceMatches(r, evidence.Path, evidence.SHA256) {
			findings = append(findings, licenseFinding("evidence-digest", record.ID))
		}
	}
	if record.Scope != licenseScopeTool {
		return append(findings, supplierLicenseFindings(r, record)...)
	}
	if len(record.Outputs) > 0 || record.Boundary == "" {
		findings = append(findings, licenseFinding("tool-boundary", record.ID))
	}
	if !resolvedLicenseSelection(record) {
		findings = append(findings, licenseFinding("tool-grant-evidence", record.ID))
	}
	if i.ownsShippedFile(record) {
		findings = append(findings, licenseFinding("tool-leakage", record.ID))
	}
	return findings
}

// supplierLicenseFindings requires the stored notices of a shipped module in
// its record. Supplier metadata is a Python format without a Go reader, so a
// record that relies on it is refused.
func supplierLicenseFindings(r *repository, record licenseComponent) []Finding {
	metadata := slices.ContainsFunc(record.Provenance, func(evidence licenseEvidence) bool { return evidence.Kind == "supplier-metadata" })
	incomplete := slices.ContainsFunc(record.suppliers(), func(supplier string) bool { return !record.citesNotices(r, supplier) })
	if metadata || incomplete {
		return []Finding{licenseFinding("supplier-legal-evidence", record.ID)}
	}
	return nil
}

// suppliers returns the notice directories that the component needs. The
// product and data have no module directory. The go-wazuh module contains a
// port of the C zlib library, which has separate terms.
func (c licenseComponent) suppliers() []string {
	switch {
	case c.ID == licenseProduct || c.Kind == licenseKindData:
		return nil
	case c.Name == licenseWazuhModule:
		return []string{c.Name, "zlib"}
	default:
		return []string{c.Name}
	}
}

// citesNotices reports whether the supplier has stored notices and the record
// cites each of them. A nested directory belongs to a different module.
func (c licenseComponent) citesNotices(r *repository, supplier string) bool {
	if !portableLicensePath(supplier) {
		return false
	}
	directory := path.Join(licenseNoticeRoot, supplier)
	stored, err := fs.ReadDir(r.root.FS(), directory)
	if err != nil {
		return false
	}
	cited := map[string]bool{}
	for _, notice := range c.Notices {
		cited[notice.Path] = true
	}
	files := slices.DeleteFunc(stored, fs.DirEntry.IsDir)
	return len(files) > 0 && !slices.ContainsFunc(files, func(file fs.DirEntry) bool { return !cited[path.Join(directory, file.Name())] })
}

func resolvedLicenseSelection(record licenseComponent) bool {
	known, err := knownSPDXIdentifiers()
	if err != nil {
		return false
	}
	original, err := parseLicense(record.Expression)
	if err != nil || !original.recognized(known) {
		return false
	}
	selected, err := parseLicense(record.Selected)
	if err != nil {
		return false
	}
	_, err = selectedGrants(original, selected)
	return err == nil
}

func (i *licenseInventory) ownsShippedFile(record licenseComponent) bool {
	for _, owned := range slices.Concat(record.Outputs, record.Paths) {
		prefix := strings.TrimRight(owned, "/") + "/"
		if slices.ContainsFunc(i.Files, func(file licenseFile) bool { return file.Path == owned || strings.HasPrefix(file.Path, prefix) }) {
			return true
		}
	}
	return false
}

// licenseModule is the version and content digest of one shipped module.
type licenseModule struct{ version, sha256 string }

// licenseModules maps each shipped module path to its identity.
type licenseModules map[string]licenseModule

// readLicenseModules reads the module file and the sums of the release. A
// replaced or excluded module has no supplier identity, so it is refused.
func readLicenseModules(r *repository) (licenseModules, error) {
	data, err := r.readLimit(licenseModulePath, toolingAuthorityLimit)
	if err != nil {
		return nil, err
	}
	file, err := modfile.Parse(licenseModulePath, data, nil)
	if err != nil {
		return nil, err
	}
	if file.Go == nil || len(file.Replace) > 0 || len(file.Exclude) > 0 {
		return nil, errToolingShape
	}
	sums, err := r.readLimit(licenseModuleSumPath, toolingAuthorityLimit)
	if err != nil {
		return nil, err
	}
	modules := licenseModules{licenseStandardLibrary: {version: "go" + file.Go.Version}}
	for _, require := range file.Require {
		modules[require.Mod.Path] = licenseModule{version: require.Mod.Version}
	}
	for line := range strings.Lines(string(sums)) {
		fields := strings.Fields(line)
		if len(fields) != 3 {
			return nil, errToolingShape
		}
		module, required := modules[fields[0]]
		if !required || module.version != fields[1] {
			continue
		}
		module.sha256 = licenseModuleDigest(fields[2])
		modules[fields[0]] = module
	}
	return modules, nil
}

// licenseModuleDigest converts an h1 sum to the digest form of the inventory.
func licenseModuleDigest(sum string) string {
	encoded, ok := strings.CutPrefix(sum, "h1:")
	digest, err := base64.StdEncoding.DecodeString(encoded)
	if !ok || err != nil {
		return ""
	}
	return hex.EncodeToString(digest)
}

// findings compares the software records of one graph with the shipped
// modules. Only the product itself is not a module.
func (m licenseModules) findings(reached []licenseComponent) []Finding {
	findings := []Finding{}
	recorded := map[string]bool{}
	for _, record := range reached {
		if record.Kind == licenseKindData || record.ID == licenseProduct {
			continue
		}
		recorded[record.Name] = true
		module, shipped := m[record.Name]
		if !shipped || module.version != record.Version || record.Name != licenseStandardLibrary && module.sha256 != record.SHA256 {
			findings = append(findings, licenseFinding(licenseReconciliation, record.ID))
		}
	}
	for name := range m {
		if !recorded[name] {
			findings = append(findings, licenseFinding(licenseReconciliation, name))
		}
	}
	return findings
}

// licenseFindings evaluates the license authorities of the repository. An
// authority that cannot be read is one finding without supplier text.
func licenseFindings(r *repository) []Finding {
	policy, err := readLicensePolicy(r)
	if err != nil {
		return licenseAuthorityFinding()
	}
	document, err := readToolingDocument(r, licenseInventoryPath)
	if err != nil || validateToolingRecord(r, document, licenseInventoryPath, "") != nil {
		return licenseAuthorityFinding()
	}
	var inventory licenseInventory
	if _, err := decodeLicenseAuthority(r, licenseInventoryPath, &inventory, false); err != nil {
		return licenseAuthorityFinding()
	}
	return inventory.findings(r, policy)
}

func licenseAuthorityFinding() []Finding {
	return []Finding{finding("license-authority", "license authorities are invalid", "")}
}
