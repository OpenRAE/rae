// Package release builds native release artifacts and admits their authenticated
// evidence. It has no publication operation or publication credential.
package release

import "github.com/OpenRAE/rae/implementations/go/base/fault"

const (
	versionKey      = "version"
	valueKey        = "value"
	sourceRole      = "source"
	indexSchema     = "raes-go-release-evidence/v1"
	passedStatus    = "passed"
	buildOperation  = "build"
	gitMetadataName = ".git"
	nameKey         = "name"

	indexFilename     = "release-evidence-index.json"
	inventoryFilename = "build-inventory.json"
	goModFilename     = "go.mod"
	goSumFilename     = "go.sum"
	sbomSuffix        = ".cdx.json"
	linuxAMD64Role    = "linux-amd64"
	githubURLPrefix   = "https://github.com/"

	indexUnsupportedCode       = "admission-index-unsupported"
	archiveInvalidCode         = "admission-archive-invalid"
	evidenceDigestMismatchCode = "admission-evidence-digest-mismatch"
	toolchainUnavailableCode   = "release-toolchain-unavailable"
	outputUnavailableCode      = "release-output-unavailable"
	profileInvalidCode         = "release-profile-invalid"
	pathUnsafeCode             = "release-path-unsafe"
	publicationOutputCode      = "admission-publication-output-unsafe"
	licenseUnavailableCode     = "release-license-unavailable"
	sbomForeignSubjectCode     = "admission-sbom-foreign-subject"
	smokeFailedCode            = "release-smoke-failed"
	runIdentityMismatchCode    = "admission-run-identity-mismatch"
	evidenceLimit              = 4 * 1024 * 1024
	verifierLimit              = 1024 * 1024
	artifactLimit              = 512 * 1024 * 1024
)

type releaseError struct{ Code string }

func (e *releaseError) Error() string { return "release evidence refused [" + e.Code + "]" }
func (e *releaseError) Category() fault.Category {
	if e.Code == "verifier-unavailable" || e.Code == outputUnavailableCode {
		return fault.Operational
	}
	return fault.EvidenceIntegrity
}
func refuse(code string) error { return &releaseError{Code: code} }

type releaseIdentity struct {
	Repository  string `json:"repository"`
	SourceSHA   string `json:"source_sha"`
	WorkflowRef string `json:"workflow_ref"`
	WorkflowSHA string `json:"workflow_sha"`
	RunID       string `json:"run_id"`
	RunAttempt  string `json:"run_attempt"`
	Tag         string `json:"tag"`
	ReleaseID   string `json:"release_id,omitempty"`
}
type producer struct {
	Issuer      string `json:"issuer"`
	Repository  string `json:"repository"`
	WorkflowRef string `json:"workflow_ref"`
}
type target struct {
	OS   string `json:"goos"`
	Arch string `json:"goarch"`
}
type releaseProfile struct {
	Schema     string     `json:"schema_version"`
	Repository string     `json:"repository"`
	ModulePath string     `json:"module_path"`
	ModuleDir  string     `json:"module_dir"`
	TagPrefix  string     `json:"tag_prefix"`
	Binary     string     `json:"binary"`
	Targets    []target   `json:"targets"`
	Producers  []producer `json:"producers"`
}
type asset struct {
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
}
type subject struct {
	Role       string `json:"role"`
	File       asset  `json:"file"`
	Executable *asset `json:"executable,omitempty"`
}
type releaseIndex struct {
	Schema   string            `json:"schema_version"`
	Release  releaseIdentity   `json:"release"`
	Policy   map[string]string `json:"policy"`
	Subjects []subject         `json:"subjects"`
	Evidence []asset           `json:"evidence"`
}
type buildInventory struct {
	Schema      string            `json:"schema_version"`
	Release     releaseIdentity   `json:"release"`
	Policy      map[string]string `json:"policy"`
	Subjects    []subject         `json:"subjects"`
	Smokes      map[string]string `json:"smokes"`
	BuildInputs map[string]any    `json:"build_inputs"`
}
