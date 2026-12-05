package evidence

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// Disposition is the outcome of one verification fact.
type Disposition string

// The verification dispositions.
const (
	Verified    Disposition = "verified"
	Failed      Disposition = "failed"
	Unsupported Disposition = "unsupported"
)

func (d Disposition) valid() bool { return d == Verified || d == Failed || d == Unsupported }

// Binding is the digest-pinned producer and validator identity that a case
// admits.
type Binding struct {
	ProducerID, ProducerVersion, ProducerDigest    string
	ValidatorID, ValidatorVersion, ValidatorDigest string
}

// Validate checks the identity text and the digest pins.
func (b Binding) Validate() error {
	return firstError(
		requireText(b.ProducerID), requireText(b.ProducerVersion), requireText(b.ValidatorID), requireText(b.ValidatorVersion),
		requireDigest(b.ProducerDigest), requireDigest(b.ValidatorDigest),
	)
}

func (b Binding) fields() map[string]any {
	return map[string]any{
		"producer_id": b.ProducerID, "producer_version": b.ProducerVersion, "producer_digest": b.ProducerDigest,
		"validator_id": b.ValidatorID, "validator_version": b.ValidatorVersion, "validator_digest": b.ValidatorDigest,
	}
}

// RecordIdentity is the provenance of one verified fact: the record and the
// binding that produced and checked it.
type RecordIdentity struct {
	RecordID, RecordVersion, RecordDigest string
	Binding                               Binding
}

var pin = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// invalid is the refusal of a case, record or evidence value.
func invalid() error { return fault.New(fault.InvalidInput, "conformance-evidence-invalid", nil) }

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// blank reports whether text has only whitespace in the reference sense,
// which also counts the information separators U+001C to U+001F.
func blank(text string) bool {
	return strings.TrimFunc(text, func(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }) == ""
}

func requireText(text string) error {
	if blank(text) {
		return invalid()
	}
	return nil
}

func requireDigest(text string) error {
	if !pin.MatchString(text) {
		return invalid()
	}
	return nil
}

// requireUnique checks that each entry is nonblank and unique.
func requireUnique(values []string) error {
	for index, value := range values {
		if blank(value) || slices.Contains(values[:index], value) {
			return invalid()
		}
	}
	return nil
}

// requireEntries checks unique nonblank entries and at least one entry.
func requireEntries(values []string) error {
	if len(values) == 0 {
		return invalid()
	}
	return requireUnique(values)
}

func newDiagnostic(code, address, message string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{Code: code, Domain: "conformance", Address: address, Message: message, Severity: "error"}
}

// uniqueRefs keeps the first occurrence of each reference, in order.
func uniqueRefs(groups ...[]string) []string {
	result := []string{}
	for _, group := range groups {
		for _, ref := range group {
			if !slices.Contains(result, ref) {
				result = append(result, ref)
			}
		}
	}
	return result
}

// list returns an empty list for nil, so that JSON writes [].
func list(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// bind sets the verification binding of each record identity.
func bind(identities []RecordIdentity, binding Binding) {
	for index := range identities {
		identities[index].Binding = binding
	}
}
