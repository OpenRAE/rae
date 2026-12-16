package conformance

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/corpus"
)

const (
	backendProfileContract = "backend-profile-v1"
	profileByteLimit       = 1 << 20
	profileDepthLimit      = 64
	fixtureDepthLimit      = 1000
	kindValid              = "valid"
	kindInvalid            = "invalid"
)

var profileGrammar = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

// Fixtures selects one backend profile and the trees that hold the profiles
// and the conformance fixtures. A nil tree selects the embedded contract
// corpus. A host adapter roots each override tree, for example with
// os.OpenRoot, so that no reference escapes it.
type Fixtures struct {
	Profile  string
	Fixtures fs.FS
	Profiles fs.FS
}

// fixtureUnreadable is the failure of a fixture file that cannot be read.
func fixtureUnreadable() error {
	return fault.New(fault.Operational, "conformance-fixture-unreadable", nil)
}

// CheckFixtures runs the fixture corpus for one backend profile. A profile
// that cannot be loaded gives a report diagnostic. A fixture file that cannot
// be read fails the whole run with an Operational fault, so a broken corpus
// produces no report. A required contract without a published schema fails
// the run too.
func (c *Checker) CheckFixtures(selection Fixtures) (Report, error) {
	fixtures, profiles, err := fixtureTrees(selection)
	if err != nil {
		return Report{}, err
	}
	profile, diagnostics := c.loadProfile(profiles, selection.Profile)
	required := slices.Clone(profile.contracts)
	slices.Sort(required)
	required = slices.Compact(required)
	cases := []Case{}
	for _, contract := range required {
		root := fixtureContractRoot(fixtures, contract)
		valid := jsonFiles(fixtures, path.Join(root, kindValid))
		if len(valid) == 0 {
			diagnostics = append(diagnostics, newDiagnostic(CodeFixtureMissing, contract, "The valid fixture directory is missing."))
		}
		invalid := jsonFiles(fixtures, path.Join(root, kindInvalid))
		for _, group := range []struct {
			kind  string
			files []string
		}{{kindValid, valid}, {kindInvalid, invalid}} {
			for _, name := range group.files {
				item, err := c.fixtureCase(fixtures, contract, name, group.kind == kindValid)
				if err != nil {
					return Report{}, err
				}
				cases = append(cases, item)
			}
		}
	}
	return c.fixtureReport(selection.Profile, profile, cases, diagnostics, required)
}

// fixtureTrees returns the selected trees or the embedded corpus trees.
func fixtureTrees(selection Fixtures) (fs.FS, fs.FS, error) {
	fixtures, profiles := selection.Fixtures, selection.Profiles
	if fixtures != nil && profiles != nil {
		return fixtures, profiles, nil
	}
	packaged, err := corpus.Open()
	if err != nil {
		return nil, nil, err
	}
	if fixtures == nil {
		if fixtures, err = fs.Sub(packaged, "fixtures"); err != nil {
			return nil, nil, err
		}
	}
	if profiles == nil {
		if profiles, err = fs.Sub(packaged, "profiles/backend"); err != nil {
			return nil, nil, err
		}
	}
	return fixtures, profiles, nil
}

// backendProfile is a loaded profile and its evidence.
type backendProfile struct {
	contracts       []string
	version, digest string
}

// profileInvalid is the fixed reason for a profile that fails closed-world
// validation.
const profileInvalid = "profile artifact failed closed-world validation"

// loadProfile reads and checks one published backend profile. The file name
// must match the profile ID of the payload. A failure gives a diagnostic
// with a fixed reason, never the file content.
func (c *Checker) loadProfile(profiles fs.FS, id string) (backendProfile, []diagnostic.Diagnostic) {
	failed := func(reason string) (backendProfile, []diagnostic.Diagnostic) {
		return backendProfile{}, []diagnostic.Diagnostic{newDiagnostic(CodeProfileLoadFailed, id, "The published backend profile could not be loaded: "+reason+".")}
	}
	if !profileGrammar.MatchString(id) {
		return failed("the profile ID is not valid")
	}
	data, _, err := readBounded(profiles, id+".json", profileByteLimit)
	if errors.Is(err, fs.ErrNotExist) {
		return failed("profile artifact not found")
	}
	if err != nil {
		return failed("profile artifact could not be read")
	}
	limits := ingress.Limits{MaxBytes: profileByteLimit, MaxDepth: profileDepthLimit}
	if _, err = ingress.Parse(data, limits, ingress.Object); err != nil {
		return failed("profile artifact is not valid JSON")
	}
	if c.admission.CheckPortable(backendProfileContract, data, limits) != nil {
		return failed(profileInvalid)
	}
	defaulted, err := c.schemas.Defaulted(backendProfileContract, data, limits)
	if err != nil {
		return failed(profileInvalid)
	}
	var payload struct {
		Profile   string   `json:"profile"`
		Version   string   `json:"schema_version"`
		Contracts []string `json:"required_contracts"`
	}
	raw, err := json.Marshal(defaulted)
	if err != nil || json.Unmarshal(raw, &payload) != nil {
		return failed(profileInvalid)
	}
	if payload.Profile != id {
		return failed("the payload profile ID does not match the requested profile ID")
	}
	profileDigest, err := jcsDigest(defaulted)
	if err != nil {
		return failed("profile artifact could not be identified")
	}
	return backendProfile{contracts: payload.Contracts, version: payload.Version, digest: profileDigest}, nil
}

// fixtureContractRoot returns the first directory, in path order, that has
// the contract ID as its name. Without one, it returns the contract ID.
func fixtureContractRoot(fixtures fs.FS, contract string) string {
	var matches []string
	_ = fs.WalkDir(fixtures, ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && entry.IsDir() && path.Base(name) == contract {
			matches = append(matches, name)
		}
		return nil
	})
	slices.Sort(matches)
	if len(matches) > 0 {
		return matches[0]
	}
	return contract
}

// jsonFiles returns the names that end in ".json" in a directory, sorted. A
// missing directory has none.
func jsonFiles(fixtures fs.FS, directory string) []string {
	entries, err := fs.ReadDir(fixtures, directory)
	if err != nil {
		return nil
	}
	var names []string
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".json") {
			names = append(names, path.Join(directory, entry.Name()))
		}
	}
	slices.Sort(names)
	return names
}

// fixtureCase checks one fixture file. Content that is not JSON is a
// rejected payload, like any other invalid payload.
func (c *Checker) fixtureCase(fixtures fs.FS, contract, name string, valid bool) (Case, error) {
	raw, rawDigest, err := readBounded(fixtures, name, contractPayloadByteLimit)
	if err != nil {
		return Case{}, fixtureUnreadable()
	}
	kind := kindInvalid
	if valid {
		kind = kindValid
	}
	var diagnostics []diagnostic.Diagnostic
	if !decodable(raw) {
		diagnostics = []diagnostic.Diagnostic{newDiagnostic(CodeSchemaInvalid, contract, "The fixture is not valid JSON.")}
	} else {
		sealed, err := admission.SealFixture(c.admission, contract, kind, raw, payloadLimits())
		if err != nil {
			sealed = raw
		}
		diagnostics = c.fixtureDiagnostics(contract, sealed)
	}
	stem := strings.TrimSuffix(path.Base(name), ".json")
	passed := len(diagnostics) == 0
	if !valid {
		passed = len(diagnostics) > 0
	}
	return Case{
		Name: stem, Contract: contract, Valid: valid, Passed: passed, Diagnostics: diagnostics, ProbeDigest: rawDigest,
		EvidenceRefs: []string{"fixture:" + contract + ":" + kind + ":" + stem + ":" + rawDigest},
	}, nil
}

// decodable reports whether a fixture is one bounded JSON object or array.
func decodable(raw []byte) bool {
	limits := ingress.Limits{MaxBytes: contractPayloadByteLimit, MaxDepth: fixtureDepthLimit}
	if _, err := ingress.Parse(raw, limits, ingress.Object); err == nil {
		return true
	}
	_, err := ingress.Parse(raw, limits, ingress.Array)
	return err == nil
}

// fixtureDiagnostics runs the schema gate, then the context requirement,
// then the semantic phase of the contract.
func (c *Checker) fixtureDiagnostics(contract string, data []byte) []diagnostic.Diagnostic {
	if diagnostics := c.schemaGate(contract, data); len(diagnostics) > 0 {
		return diagnostics
	}
	if slices.Contains(contextRequiredContracts(), contract) {
		return []diagnostic.Diagnostic{newDiagnostic(CodeSemanticContext, "#", "Full conformance requires trusted semantic context; fixture validation is structural only.")}
	}
	return c.semanticDiagnostics(contract, data)
}

func (c *Checker) fixtureReport(id string, profile backendProfile, cases []Case, diagnostics []diagnostic.Diagnostic, required []string) (Report, error) {
	digests, err := c.contractDigests(required)
	if err != nil {
		return Report{}, err
	}
	versions := map[string]string{}
	for _, contract := range required {
		schema, schemaErr := c.schemas.Schema(contract)
		if schemaErr != nil {
			return Report{}, schemaErr
		}
		var title struct {
			Title *string `json:"title"`
		}
		versions[contract] = contract
		if json.Unmarshal(schema, &title) == nil && title.Title != nil {
			versions[contract] = *title.Title
		}
	}
	refs := make([]string, 0, len(cases))
	probeDigests := make([]string, 0, len(cases))
	for _, item := range cases {
		refs = append(refs, item.ref())
		probeDigests = append(probeDigests, item.ProbeDigest)
	}
	setDigest, err := jcsDigest(probeDigests)
	if err != nil {
		return Report{}, err
	}
	return Report{
		Profile: id, Passed: len(diagnostics) == 0 && allPassed(cases), Cases: cases, Diagnostics: diagnostics,
		Claim:            boundedClaim(id, cases, claimScope{left: "conformance-fixture-suite:" + id}),
		ContractVersions: versions, ContractDigests: digests, RequiredCaseRefs: refs, ToolVersion: c.version,
		ProfileVersion: profile.version, ProfileDigest: profile.digest,
		Provenance: map[string]any{"fixture_origin": "unknown", "fixture_set_digest": setDigest},
	}, nil
}
