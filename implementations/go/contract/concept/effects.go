package concept

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const (
	pathAlignment           = "concept-authority/uco-alignment-v1.json"
	semanticProfileContract = "semantic-profile-v1"
)

// BindingEffect is one effect of an external knowledge binding on a native
// concept (SEM-217). The set is closed.
type BindingEffect string

// The effects of an external knowledge binding.
const (
	// Aligns states that a reviewed authority has the equivalent meaning.
	Aligns BindingEffect = "aligns"
	// Annotates adds context and changes no native meaning.
	Annotates BindingEffect = "annotates"
	// Constrains requires a governed surface to bind a declared family.
	Constrains BindingEffect = "constrains"
	// Refines states that native meaning narrows or diverges from a reviewed authority.
	Refines BindingEffect = "refines"
)

// BindingEffects is the resolved effect of one governed binding surface.
// Effects is in term order. A required profile binding has a Scope and no
// external authority. An alignment has an external authority and no Scope.
type BindingEffects struct {
	Surface, Scope, Family                    string
	Effects                                   []BindingEffect
	Provenance, Authority, AuthorityReference string
	ExternalTypes, Divergences                []string
	ReviewScope                               string
}

func (e BindingEffects) copy() BindingEffects {
	e.Effects = slices.Clone(e.Effects)
	e.ExternalTypes = slices.Clone(e.ExternalTypes)
	e.Divergences = slices.Clone(e.Divergences)
	return e
}

// decodeAlignment resolves the effects of the packaged UCO alignment. Each
// alignment must agree with the provenance of its concept family.
func (a *Authority) decodeAlignment(documents map[string][]byte) error {
	var wire struct {
		ReviewScope string `json:"review_scope"`
		Alignments  map[string]struct {
			Provenance string `json:"provenance"`
			Types      []struct {
				Class string `json:"uco_class"`
			} `json:"uco_types"`
			Divergences []string `json:"divergences"`
		} `json:"alignments"`
	}
	if err := decode(documents[pathAlignment], &wire); err != nil {
		return err
	}
	provenanceEffect := map[string]BindingEffect{"adopted": Aligns, "adapted": Refines}
	for _, id := range slices.Sorted(maps.Keys(wire.Alignments)) {
		alignment := wire.Alignments[id]
		family, known := a.families[id]
		effect, external := provenanceEffect[alignment.Provenance]
		if !known || !external || family.Provenance != alignment.Provenance {
			return damaged()
		}
		record := BindingEffects{
			Surface: "uco-alignment", Family: id, Effects: []BindingEffect{effect, Annotates},
			Provenance: family.Provenance, Authority: family.Authority, AuthorityReference: a.references[id],
			Divergences: alignment.Divergences, ReviewScope: wire.ReviewScope,
		}
		slices.Sort(record.Effects)
		for _, external := range alignment.Types {
			record.ExternalTypes = append(record.ExternalTypes, external.Class)
		}
		a.alignment = append(a.alignment, record)
	}
	return nil
}

// AlignmentEffects returns the effect of each packaged UCO alignment, in
// family order. An alignment always annotates its native family. An adopted
// family also aligns, and an adapted family also refines.
func (a *Authority) AlignmentEffects() []BindingEffects {
	records := slices.Clone(a.alignment)
	for i := range records {
		records[i] = records[i].copy()
	}
	return records
}

// RequiredBindingEffects returns the constraint that each required binding of
// one phase puts on its governed surface, in profile order. The phase is
// authoring, exchange, processing, or execution. It refuses a profile that is
// not an admitted semantic-profile-v1 document and an unknown phase with an
// InvalidInput fault.
func (*Authority) RequiredBindingEffects(profile validation.Value, phase string) ([]BindingEffects, error) {
	if profile.ContractID() != semanticProfileContract || !slices.Contains([]string{"authoring", "exchange", "processing", "execution"}, phase) {
		return nil, invalidInput()
	}
	var identity struct {
		ID string `json:"profile_id"`
	}
	var phases map[string]json.RawMessage
	var selected struct {
		Required []struct {
			Scope  string `json:"scope"`
			Family string `json:"family"`
		} `json:"required_bindings"`
	}
	if json.Unmarshal(profile.JSON(), &identity) != nil || json.Unmarshal(profile.JSON(), &phases) != nil || json.Unmarshal(phases[phase], &selected) != nil {
		return nil, invalidInput()
	}
	records := make([]BindingEffects, 0, len(selected.Required))
	for _, binding := range selected.Required {
		records = append(records, BindingEffects{
			Surface: "semantic-profile:" + identity.ID + ":" + phase, Scope: binding.Scope,
			Family: binding.Family, Effects: []BindingEffect{Constrains},
		})
	}
	return records, nil
}
