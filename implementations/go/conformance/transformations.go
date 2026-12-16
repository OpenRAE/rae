package conformance

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

const (
	transformationProfile   = "artifact-transformations/v1"
	conceptBindingsContract = "external-concept-bindings-v1"
	transformationCases     = "artifact-transformations-v1/cases"
	caseByteLimit           = 32 << 10
	portableByteLimit       = 1 << 20
	canonicalizeProfile     = "canonicalize-portable-contract/v1"
	renameProfile           = "rename-sdl-declaration/v1"
	removeProfile           = "remove-sdl-declaration/v1"
)

// TransformationCase is the result of one checked-in transformation case.
// An empty status or digest is absent.
type TransformationCase struct {
	ID, Status, ReportDigest, Failure string
	Passed                            bool
}

// TransformationReport is the result of the transformation suite.
type TransformationReport struct {
	Profile string
	Passed  bool
	Cases   []TransformationCase
}

// transformationCase is a closed checked-in case descriptor.
type transformationCase struct {
	ID        string `json:"case_id"`
	Operation string `json:"operation"`
	Contract  string `json:"source_contract"`
	Source    string `json:"source_path"`
	Request   struct {
		Target *string `json:"target_address"`
		Name   *string `json:"new_local_name"`
	} `json:"request"`
	Policy struct {
		Losses []string `json:"allowed_loss_kinds"`
	} `json:"policy"`
	Expected struct {
		Status   string `json:"status"`
		Identity []struct {
			Before string `json:"before"`
			After  string `json:"after"`
		} `json:"identity_map"`
	} `json:"expected"`
}

var (
	caseIdentifier = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	sourcePath     = regexp.MustCompile(`^[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_.-]+)*$`)
)

func caseInvalid() error {
	return fault.New(fault.InvalidInput, "conformance-transformation-case-invalid", nil)
}

// CheckTransformations runs the checked-in artifact-transformation cases of
// a fixture tree in stable order against the production operations. A nil
// tree selects the embedded corpus. A failed case fails alone.
func (c *Checker) CheckTransformations(ctx context.Context, fixtures fs.FS) (TransformationReport, error) {
	if fixtures == nil {
		var err error
		if fixtures, _, err = fixtureTrees(Fixtures{}); err != nil {
			return TransformationReport{}, err
		}
	}
	parser, err := authoring.New(source.DefaultLimits())
	if err != nil {
		return TransformationReport{}, err
	}
	report := TransformationReport{Profile: transformationProfile, Cases: []TransformationCase{}}
	for _, name := range jsonFiles(fixtures, transformationCases) {
		report.Cases = append(report.Cases, c.transformationCase(ctx, parser, fixtures, name))
	}
	report.Passed = len(report.Cases) > 0 && !slices.ContainsFunc(report.Cases, func(item TransformationCase) bool { return !item.Passed })
	return report, nil
}

func (c *Checker) transformationCase(ctx context.Context, parser *authoring.Parser, fixtures fs.FS, name string) TransformationCase {
	stem := strings.TrimSuffix(path.Base(name), ".json")
	descriptor, err := loadTransformationCase(fixtures, name)
	if err != nil {
		return TransformationCase{ID: stem, Failure: "The transformation case could not be admitted."}
	}
	status, digest, identity, output, err := c.executeTransformation(ctx, parser, fixtures, descriptor)
	if err != nil {
		if _, classified := fault.CategoryOf(err); !classified {
			slog.ErrorContext(ctx, "artifact transformation conformance case failed", slog.String("failure_class", "foreign"))
		}
		return TransformationCase{ID: stem, Failure: "The transformation case could not run."}
	}
	expected := [][2]string{}
	for _, item := range descriptor.Expected.Identity {
		expected = append(expected, [2]string{item.Before, item.After})
	}
	result := TransformationCase{ID: descriptor.ID, Status: status, ReportDigest: digest}
	result.Passed = status == descriptor.Expected.Status && slices.Equal(identity, expected) && output == (status == statusSuccess)
	if !result.Passed {
		result.Failure = "The transformation result did not match the closed expected outcome."
	}
	return result
}

// loadTransformationCase reads one bounded closed case descriptor.
func loadTransformationCase(fixtures fs.FS, name string) (transformationCase, error) {
	raw, _, err := readBounded(fixtures, name, caseByteLimit)
	if err != nil {
		return transformationCase{}, err
	}
	if _, err := ingress.Parse(raw, ingress.Limits{MaxBytes: caseByteLimit, MaxDepth: 32}, ingress.Object); err != nil {
		return transformationCase{}, err
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	var descriptor transformationCase
	if decoder.Decode(&descriptor) != nil || !descriptor.valid() {
		return transformationCase{}, caseInvalid()
	}
	return descriptor, nil
}

// valid applies the closed descriptor rules and the operation shape.
func (d transformationCase) valid() bool {
	if !caseIdentifier.MatchString(d.ID) || len(d.ID) > 128 || !sourcePath.MatchString(d.Source) || len(d.Source) > 512 {
		return false
	}
	if !slices.Contains([]string{statusSuccess, "refused", "partial"}, d.Expected.Status) || !d.boundedRequest() {
		return false
	}
	for _, loss := range d.Policy.Losses {
		if loss != "declaration-removed" && loss != "semantic-omission" {
			return false
		}
	}
	sdlSource := d.Contract == "sdl-authoring-input/v1"
	if d.Operation == renameProfile {
		return sdlSource && d.Request.Target != nil && d.Request.Name != nil
	}
	if d.Operation == removeProfile {
		return sdlSource && d.Request.Target != nil && d.Request.Name == nil
	}
	return d.Operation == canonicalizeProfile && d.Contract == "external-concept-bindings/v1" && d.Request.Target == nil && d.Request.Name == nil
}

// boundedRequest requires a present request target or name to be nonempty
// and within its length limit.
func (d transformationCase) boundedRequest() bool {
	target, name := d.Request.Target, d.Request.Name
	return (target == nil || *target != "" && len(*target) <= 4096) && (name == nil || *name != "" && len(*name) <= 128)
}

// executeTransformation runs one case and returns the report status, its
// derivation digest, its identity map and whether an output exists.
func (c *Checker) executeTransformation(ctx context.Context, parser *authoring.Parser, fixtures fs.FS, d transformationCase) (string, string, [][2]string, bool, error) {
	if d.Operation == canonicalizeProfile {
		output, digest, err := c.canonicalize(fixtures, d.Source)
		if err != nil {
			return "", "", nil, false, err
		}
		return statusSuccess, digest, [][2]string{}, len(output) > 0, nil
	}
	sourceBytes, _, err := readBounded(fixtures, d.Source, int(source.DefaultLimits().MaxInputBytes))
	if err != nil {
		return "", "", nil, false, err
	}
	decoded, err := parser.DecodeContext(ctx, authoring.Request{Source: sourceBytes, Name: d.Source, FS: fixtures})
	if err != nil {
		return "", "", nil, false, err
	}
	document, _, err := parser.Validate(decoded)
	if err != nil {
		return "", "", nil, false, err
	}
	target := map[string]any{"target_address": *d.Request.Target}
	if d.Request.Name != nil {
		target["new_local_name"] = *d.Request.Name
	}
	raw, err := json.Marshal(map[string]any{"operation_profile": d.Operation, "request": target, "policy": map[string]any{"allowed_loss_kinds": list(d.Policy.Losses)}})
	if err != nil {
		return "", "", nil, false, err
	}
	output, reportBytes, err := parser.TransformContext(ctx, document, raw)
	if err != nil {
		return "", "", nil, false, err
	}
	var envelope struct {
		Report struct {
			Operation string `json:"operation_profile"`
			Status    string `json:"status"`
			Digest    string `json:"derivation_digest"`
			Identity  []struct {
				Before string `json:"before"`
				After  string `json:"after"`
			} `json:"identity_map"`
		} `json:"report"`
	}
	report := &envelope.Report
	if json.Unmarshal(reportBytes, &envelope) != nil || report.Operation != d.Operation {
		return "", "", nil, false, caseInvalid()
	}
	identity := [][2]string{}
	for _, item := range report.Identity {
		identity = append(identity, [2]string{item.Before, item.After})
	}
	return report.Status, report.Digest, identity, output != nil, nil
}

// canonicalize re-admits one portable contract. It returns the re-admitted
// output and the derivation digest of its canonical-identity report. An
// output whose canonical digest differs from the source digest is refused.
func (c *Checker) canonicalize(fixtures fs.FS, name string) ([]byte, string, error) {
	raw, _, err := readBounded(fixtures, name, portableByteLimit)
	if err != nil {
		return nil, "", err
	}
	if _, err = ingress.Parse(raw, ingress.Limits{MaxBytes: portableByteLimit, MaxDepth: 64}, ingress.Object); err != nil {
		return nil, "", err
	}
	if diagnostics := c.schemaGate(conceptBindingsContract, raw); len(diagnostics) > 0 {
		return nil, "", caseInvalid()
	}
	source, err := c.schemas.Defaulted(conceptBindingsContract, raw, payloadLimits())
	if err != nil {
		return nil, "", err
	}
	output, err := json.Marshal(source)
	if err != nil {
		return nil, "", err
	}
	sourceDigest, err := jcsDigest(source)
	if err != nil {
		return nil, "", err
	}
	if diagnostics := c.schemaGate(conceptBindingsContract, output); len(diagnostics) > 0 {
		return nil, "", caseInvalid()
	}
	targetDigest, err := c.defaultedDigest(conceptBindingsContract, output)
	if err != nil || targetDigest != sourceDigest {
		return nil, "", caseInvalid()
	}
	var identity struct {
		SchemaVersion string `json:"schema_version"`
		Profile       string `json:"profile"`
	}
	if err = json.Unmarshal(output, &identity); err != nil {
		return nil, "", caseInvalid()
	}
	profile := identity.SchemaVersion
	if profile == "" {
		profile = identity.Profile
	}
	if profile == "" {
		return nil, "", caseInvalid()
	}
	policyDigest, err := jcsDigest(map[string]any{"allowed_loss_kinds": []string{}})
	if err != nil {
		return nil, "", err
	}
	derivation, err := jcsDigest(map[string]any{"operation_profile": canonicalizeProfile, "policy_digest": policyDigest, "source_digest": sourceDigest, "source_profile": profile})
	return output, derivation, err
}
