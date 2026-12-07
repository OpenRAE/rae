// Package processing provides the processor services of the raes command:
// backend-manifest input, the processor manifest, plan inspection, the
// reconciliation report, analysis and the processor conformance suite.
//
// Each service returns typed results and classified errors. It renders no
// command output.
package processing

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

// MaxManifestBytes bounds a supplied backend manifest. A manifest is small;
// the bound applies before the manifest is decoded.
const MaxManifestBytes = 1 << 20

// manifestDepth is the nesting bound of backend-manifest-v2 admission.
const manifestDepth = 128

const manifestContract = "backend-manifest-v2"

// ManifestError is a refused backend manifest. Its text is value-free.
type ManifestError struct{ reason string }

func (e *ManifestError) Error() string { return e.reason }

// Category reports a refused manifest as invalid input.
func (e *ManifestError) Category() fault.Category { return fault.InvalidInput }

func manifestRefusal(reason string) error { return &ManifestError{reason: reason} }

var contractOwner = sync.OnceValues(admission.New) //nolint:gochecknoglobals // The packaged validator is immutable and loaded once.

// LoadManifest admits a supplied backend-manifest-v2. A refusal is a
// *ManifestError that names the failure kind, never a rejected value.
func LoadManifest(data []byte) (binding.BackendManifestV2, error) {
	var manifest binding.BackendManifestV2
	if len(data) > MaxManifestBytes {
		return manifest, manifestRefusal("manifest exceeds the " + strconv.Itoa(MaxManifestBytes) + "-byte limit")
	}
	if !utf8.Valid(data) {
		return manifest, manifestRefusal("manifest must be UTF-8 encoded JSON")
	}
	if err := manifestSyntax(data); err != nil {
		return manifest, err
	}
	owner, err := contractOwner()
	if err != nil {
		return manifest, err
	}
	if owner.CheckPortable(manifestContract, data, ingress.Limits{MaxBytes: MaxManifestBytes, MaxDepth: manifestDepth}) != nil {
		return manifest, manifestRefusal("manifest is not a valid backend-manifest-v2")
	}
	// Admission includes the capability model checks, so a decoding failure
	// here is an internal fault, not a refused manifest.
	if err = json.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	if envelope, present := manifest.RealizationEnvelope.Value(); present && len(envelope) > 0 && !bytes.Equal(envelope, []byte("null")) {
		return manifest, manifestRefusal("manifest declares a realization envelope the plan CLI cannot resolve; supply an envelope-free manifest or omit --manifest")
	}
	return manifest, nil
}

// manifestSyntax applies the decoder rules of the reference: text that starts
// with a byte order mark is not JSON, and the decoder limits are distinct
// from malformed JSON.
func manifestSyntax(data []byte) error {
	if bytes.HasPrefix(data, []byte("\xef\xbb\xbf")) {
		return manifestRefusal("manifest is not valid JSON: unexpected byte order mark")
	}
	_, err := ingress.Parse(data, ingress.Limits{MaxBytes: MaxManifestBytes}, ingress.Object)
	var parse *ingress.Error
	if !errors.As(err, &parse) {
		return err
	}
	switch parse.Code {
	case ingress.InvalidRoot:
		return manifestRefusal("manifest must be a JSON object")
	case ingress.TooDeep, ingress.IntegerTooLong:
		return manifestRefusal("manifest is not valid JSON: the document exceeds the decoder limits")
	default:
		return manifestRefusal("manifest is not valid JSON: " + parse.Code)
	}
}

// DefaultManifest returns the reference dry-run target: the stub backend
// manifest. It is a planning target, not evidence that a backend ran.
func DefaultManifest(release string) (binding.BackendManifestV2, error) {
	return stub.ManifestWithVersion(stub.DefaultOptions(), release)
}

// Manifest returns the reference processor manifest of the release.
func Manifest(release string) (binding.ProcessorManifestV2, error) {
	return processor.Manifest(release, nil)
}
