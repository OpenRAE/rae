// Package capture matches one required capture to the offers of a backend
// observation capability. Planning admission and final evidence proof use the
// same match (issue #2167).
package capture

import (
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const (
	redacted    = "redacted"
	notRequired = "not-required"
	// offerWork is the fixed cost of the comparison of one offer.
	offerWork = 20
)

// Dimensions are the governed terms of one required capture. An empty term or
// list makes no demand. A nil RedactionPolicy requires an offer without one.
type Dimensions struct {
	OutputContract, CaptureKind, Sensitivity, Disclosure, ExportPolicy                      string
	FieldSelectors, ArtifactRoles, MediaTypes, SourceClasses, SourceRefs, Scopes, ScopeRefs []string
	ChannelKinds, ChannelRefs, WindowKinds, IntegrityModes, RetentionPolicyRefs             []string
	RedactionPolicy                                                                         *string
}

// SpecDimensions returns the terms of each requirement of a capture spec. The
// key is the requirement's map key.
func SpecDimensions(spec binding.ExperimentCaptureSpecV1) (map[string]Dimensions, error) {
	windows, err := windowKinds(field(spec.CaptureWindows))
	if err != nil {
		return nil, err
	}
	result := map[string]Dimensions{}
	for name, requirement := range field(spec.CaptureRequirements) {
		kinds, err := referencedWindows(field(requirement.WindowRefs), windows)
		if err != nil {
			return nil, err
		}
		redaction, err := optionalText(field(requirement.RedactionPolicy))
		if err != nil {
			return nil, err
		}
		retention, err := optionalText(field(requirement.RetentionPolicy))
		if err != nil {
			return nil, err
		}
		policies := []string{}
		if retention != nil {
			policies = append(policies, *retention)
		}
		disclosure := "full"
		if redaction != nil || field(requirement.Sensitivity) == redacted {
			disclosure = redacted
		}
		result[name] = Dimensions{
			OutputContract: field(requirement.OutputContract), FieldSelectors: list(field(requirement.FieldSelectors)),
			ArtifactRoles: list(field(requirement.RequiredArtifactRoles)), MediaTypes: list(field(requirement.ExpectedMediaTypes)),
			CaptureKind: field(requirement.CaptureKind), SourceClasses: []string{}, SourceRefs: []string{}, Scopes: []string{field(requirement.CaptureScope)}, ScopeRefs: []string{},
			ChannelKinds: []string{}, ChannelRefs: []string{field(field(requirement.ChannelRef).RefId)}, WindowKinds: kinds,
			IntegrityModes: guarantees(field(requirement.IntegrityRequirements)), Sensitivity: field(requirement.Sensitivity), Disclosure: disclosure,
			RetentionPolicyRefs: policies, ExportPolicy: notRequired, RedactionPolicy: redaction,
		}
	}
	return result, nil
}

func referencedWindows(refs []string, windows map[string]string) ([]string, error) {
	kinds := []string{}
	for _, ref := range refs {
		kind, present := windows[ref]
		if !present {
			return nil, invalid()
		}
		kinds = append(kinds, kind)
	}
	slices.Sort(kinds)
	return slices.Compact(kinds), nil
}

func windowKinds(input []json.RawMessage) (map[string]string, error) {
	result := map[string]string{}
	for _, raw := range input {
		var window struct {
			ID   string `json:"window_id"`
			Kind string `json:"window_kind"`
		}
		if json.Unmarshal(raw, &window) != nil || window.ID == "" || result[window.ID] != "" {
			return nil, invalid()
		}
		result[window.ID] = window.Kind
	}
	return result, nil
}

func optionalText(raw json.RawMessage) (*string, error) {
	if len(raw) == 0 {
		return nil, nil //nolint:nilnil // Absence is a valid nullable capture policy.
	}
	var result *string
	if json.Unmarshal(raw, &result) != nil {
		return nil, invalid()
	}
	return result, nil
}

// guarantees removes the explicit "none" mode, which makes no integrity demand.
func guarantees(modes []string) []string {
	return slices.DeleteFunc(list(slices.Clone(modes)), func(mode string) bool { return mode == "none" })
}

func list(input []string) []string {
	if input == nil {
		return []string{}
	}
	return input
}

//nolint:ireturn // Each generated instantiation returns its concrete transport type without a runtime interface.
func field[T any](source binding.Field[T]) T { result, _ := source.Value(); return result }

func invalid() error { return fault.New(fault.InvalidInput, "capture-invalid", nil) }

type offer struct {
	ID                  string   `json:"offer_id"`
	OutputContract      string   `json:"output_contract"`
	FieldSelectors      []string `json:"field_selectors"`
	ArtifactRoles       []string `json:"artifact_roles"`
	MediaTypes          []string `json:"media_types"`
	CaptureKind         string   `json:"capture_kind"`
	SourceClasses       []string `json:"source_classes"`
	SourceRefs          []string `json:"source_refs"`
	Scopes              []string `json:"scopes"`
	ScopeRefs           []string `json:"scope_refs"`
	ChannelKinds        []string `json:"channel_kinds"`
	ChannelRefs         []string `json:"channel_refs"`
	WindowKinds         []string `json:"window_kinds"`
	IntegrityModes      []string `json:"integrity_modes"`
	Sensitivity         string   `json:"sensitivity"`
	Availability        string   `json:"availability"`
	Fidelity            string   `json:"fidelity"`
	Disclosure          string   `json:"disclosure"`
	RetentionPolicyRefs []string `json:"retention_policy_refs"`
	ExportPolicy        string   `json:"export_policy"`
	RedactionPolicy     *string  `json:"redaction_policy"`

	sets map[string]map[string]bool
}

// Offers are the closed capture offers of one observation capability. The work
// limit covers preparation and each later match. Offers is not safe for
// concurrent use.
type Offers struct {
	offers    []offer
	remaining int
}

// ParseOffers reads the offers of an observation capability document. An
// absent document has no offers. The budget limits the total match work.
func ParseOffers(observation json.RawMessage, budget int) (*Offers, error) {
	var document struct {
		Offers []offer `json:"capture_offers"`
	}
	if len(observation) > 0 && json.Unmarshal(observation, &document) != nil {
		return nil, invalid()
	}
	result := &Offers{offers: document.Offers, remaining: budget}
	for index := range result.offers {
		entry := &result.offers[index]
		entry.sets = map[string]map[string]bool{}
		for _, source := range []struct {
			name   string
			values []string
		}{{"field_selectors", entry.FieldSelectors}, {"artifact_roles", entry.ArtifactRoles}, {"media_types", entry.MediaTypes}, {"source_classes", entry.SourceClasses}, {"source_refs", entry.SourceRefs}, {"scopes", entry.Scopes}, {"scope_refs", entry.ScopeRefs}, {"channel_kinds", entry.ChannelKinds}, {"channel_refs", entry.ChannelRefs}, {"window_kinds", entry.WindowKinds}, {"integrity_modes", entry.IntegrityModes}, {"retention_policy_refs", entry.RetentionPolicyRefs}} {
			if err := result.spend(len(source.values)); err != nil {
				return nil, err
			}
			members := map[string]bool{}
			for _, value := range source.values {
				members[value] = true
			}
			entry.sets[source.name] = members
		}
	}
	return result, nil
}

func (o *Offers) spend(count int) error {
	if count > o.remaining {
		return invalid()
	}
	o.remaining -= count
	return nil
}

// Failures returns the sorted unmet terms of the closest single offer. An empty
// result means that one offer covers every term. Separate offers never combine.
func (o *Offers) Failures(required Dimensions) ([]string, error) {
	if len(o.offers) == 0 {
		return []string{"offer-missing"}, nil
	}
	bestID := ""
	var best []string
	for index := range o.offers {
		candidate := &o.offers[index]
		if err := o.spend(offerWork); err != nil {
			return nil, err
		}
		failed, err := o.compare(candidate, required)
		if err != nil {
			return nil, err
		}
		if best == nil || len(failed) < len(best) || len(failed) == len(best) && (slices.Compare(failed, best) < 0 || slices.Equal(failed, best) && candidate.ID < bestID) {
			best, bestID = failed, candidate.ID
		}
		if len(best) == 0 {
			break
		}
	}
	return best, nil
}

type comparison int

const (
	subset      comparison = iota // Each term must be offered; "*" offers all.
	exactSubset                   // Each term must be offered; "*" is a literal.
	overlap                       // One offered term is sufficient.
	pointers                      // As subset; the root pointer "" offers all.
)

func (o *Offers) compare(candidate *offer, required Dimensions) ([]string, error) {
	failed := []string{}
	add := func(condition bool, failure string) {
		if condition {
			failed = append(failed, failure)
		}
	}
	add(required.OutputContract != "" && required.OutputContract != candidate.OutputContract, "output-contract-mismatch")
	add(required.CaptureKind != "" && required.CaptureKind != candidate.CaptureKind, "capture-kind-mismatch")
	add(required.Sensitivity != "" && candidate.Sensitivity != "*" && required.Sensitivity != candidate.Sensitivity, "sensitivity-mismatch")
	add(candidate.Availability != "available", "availability-insufficient")
	add(candidate.Fidelity != "complete", "fidelity-insufficient")
	add(required.Disclosure != candidate.Disclosure, "disclosure-insufficient")
	add(required.ExportPolicy != notRequired && required.ExportPolicy != candidate.ExportPolicy, "export-policy-mismatch")
	redactionEqual := required.RedactionPolicy == nil && candidate.RedactionPolicy == nil || required.RedactionPolicy != nil && candidate.RedactionPolicy != nil && *required.RedactionPolicy == *candidate.RedactionPolicy
	add(!redactionEqual, "redaction-policy-mismatch")
	for _, dimension := range []struct {
		name, failure string
		comparison    comparison
		required      []string
	}{
		{"field_selectors", "field-selector-missing", pointers, required.FieldSelectors}, {"artifact_roles", "artifact-role-mismatch", subset, required.ArtifactRoles}, {"media_types", "media-type-mismatch", overlap, required.MediaTypes}, {"source_classes", "source-class-mismatch", subset, required.SourceClasses}, {"source_refs", "source-ref-mismatch", subset, required.SourceRefs}, {"scopes", "scope-mismatch", subset, required.Scopes}, {"scope_refs", "scope-ref-mismatch", exactSubset, required.ScopeRefs}, {"channel_kinds", "channel-mismatch", subset, required.ChannelKinds}, {"channel_refs", "channel-ref-mismatch", subset, required.ChannelRefs}, {"window_kinds", "window-mismatch", subset, required.WindowKinds}, {"integrity_modes", "integrity-mismatch", subset, required.IntegrityModes}, {"retention_policy_refs", "retention-mismatch", subset, required.RetentionPolicyRefs},
	} {
		if err := o.spend(len(dimension.required)); err != nil {
			return nil, err
		}
		add(!supported(dimension.required, candidate.sets[dimension.name], dimension.comparison), dimension.failure)
	}
	slices.Sort(failed)
	return failed, nil
}

func supported(required []string, offered map[string]bool, compare comparison) bool {
	if len(required) == 0 || compare == subset && offered["*"] || compare == pointers && offered[""] {
		return true
	}
	missing := func(term string) bool { return !offered[term] }
	if compare == overlap {
		return slices.ContainsFunc(required, func(term string) bool { return offered[term] })
	}
	return !slices.ContainsFunc(required, missing)
}
