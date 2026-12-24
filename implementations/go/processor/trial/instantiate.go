package trial

import (
	"bytes"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

type selectionProvenance struct {
	Point  string          `json:"variation_point_id"`
	Digest string          `json:"record_digest"`
	Record selectionRecord `json:"record"`
}
type bindingProvenance struct {
	ID     string          `json:"binding_id"`
	Digest string          `json:"record_digest"`
	Record json.RawMessage `json:"record"`
}
type instantiationProvenance struct {
	FamilyID     string                `json:"scenario_family_id"`
	FamilyDigest string                `json:"scenario_family_digest"`
	PlanID       string                `json:"plan_id"`
	PlanDigest   string                `json:"plan_digest"`
	EntryID      string                `json:"plan_entry_id"`
	EntryDigest  string                `json:"entry_digest"`
	RunID        string                `json:"run_id"`
	Coordinate   coordinate            `json:"coordinate"`
	Selections   []selectionProvenance `json:"selections"`
	Bindings     []bindingProvenance   `json:"bindings"`
}

// sealedPlan is one admitted plan that a batch owns. Batch calls only read it.
type sealedPlan struct {
	owner    *admission.Validator
	document trialPlan
}

// planInstantiator holds the plan-wide facts of one admitted plan and family.
type planInstantiator struct {
	sealedPlan

	family       sdl.Scenario
	name, digest string
}

// NewBatchInstantiator admits a complete plan and its family one time. The
// returned function instantiates one entry and is safe for concurrent calls.
// A later change to the plan by the caller does not change a result.
func NewBatchInstantiator(plan binding.AdmittedTrialPlanV1, family sdl.Scenario) (func(entryID string) (sdl.InstantiatedScenario, error), error) {
	sealed, err := sealPlan(plan)
	if err != nil {
		return nil, err
	}
	batch, err := newPlanInstantiator(sealed, family)
	if err != nil {
		return nil, err
	}
	return batch.instantiate, nil
}

// InstantiateEntry consumes recorded outcomes only after whole-plan admission.
//
//nolint:ireturn // The native SDL owner issues the opaque concrete scenario.
func InstantiateEntry(plan binding.AdmittedTrialPlanV1, entryID string, family sdl.Scenario) (sdl.InstantiatedScenario, error) {
	instantiate, err := NewBatchInstantiator(plan, family)
	if err != nil {
		return nil, err
	}
	return instantiate(entryID)
}

func sealPlan(plan binding.AdmittedTrialPlanV1) (sealedPlan, error) {
	admitted, err := admitPlan(plan)
	if err != nil {
		return sealedPlan{}, err
	}
	owner, err := trialOwner()
	if err != nil {
		return sealedPlan{}, err
	}
	raw, err := admission.TrialPlanProjection(owner, admitted, trialIngress())
	if err != nil {
		return sealedPlan{}, err
	}
	sealed := sealedPlan{owner: owner}
	if decode(raw, &sealed.document) != nil {
		return sealedPlan{}, trialInvalid()
	}
	return sealed, nil
}

func (p sealedPlan) entry(id string) (trialEntry, error) {
	entry, present := p.document.Entries[id]
	if !present {
		return trialEntry{}, fault.New(fault.NotFound, "trial-entry-not-found", nil)
	}
	return entry, nil
}

func newPlanInstantiator(sealed sealedPlan, family sdl.Scenario) (planInstantiator, error) {
	var refs inputReferences
	if decode(sealed.document.Refs, &refs) != nil {
		return planInstantiator{}, trialInvalid()
	}
	name, digest, err := instantiationFamily(refs.Family, sealed.document.Parallelism, family)
	if err != nil {
		return planInstantiator{}, err
	}
	return planInstantiator{sealedPlan: sealed, family: family, name: name, digest: digest}, nil
}

//nolint:ireturn // The native SDL owner issues the opaque concrete scenario.
func (p planInstantiator) instantiate(entryID string) (sdl.InstantiatedScenario, error) {
	entry, err := p.entry(entryID)
	if err != nil {
		return nil, err
	}
	document, owner, family := p.document, p.owner, p.family
	provenance := instantiationProvenance{FamilyID: p.name, FamilyDigest: p.digest, PlanID: document.ID, PlanDigest: document.Digest, EntryID: entry.ID, EntryDigest: entry.Digest, RunID: entry.RunID, Coordinate: entry.Coordinate, Selections: []selectionProvenance{}, Bindings: []bindingProvenance{}}
	outcomes, err := recordEntryProvenance(owner, family, entry, &provenance)
	if err != nil {
		return nil, err
	}
	selected, err := fragmentDocument(owner, outcomes)
	if err != nil {
		return nil, err
	}
	trial, err := fragmentDocument(owner, provenance)
	if err != nil {
		return nil, err
	}
	return sdl.Select(family, selected, trial)
}

func instantiationFamily(ref reference, parallelism json.RawMessage, family sdl.Scenario) (string, string, error) {
	digest, err := sdl.CanonicalDigest(family)
	if err != nil {
		return "", "", err
	}
	raw, err := sdl.DocumentBytes(family)
	if err != nil {
		return "", "", err
	}
	var metadata struct {
		Name        string          `json:"name"`
		Parallelism json.RawMessage `json:"trial_parallelism"`
	}
	if decode(raw, &metadata) != nil {
		return "", "", trialInvalid()
	}
	if ref.ID != metadata.Name || text(ref.Digest) != digest {
		return "", "", trialInvalid()
	}
	same, err := sameParallelism(parallelism, metadata.Parallelism)
	if err != nil {
		return "", "", err
	}
	if !same {
		return "", "", trialInvalid()
	}
	return metadata.Name, digest, nil
}

// sameParallelism compares two authored values. An absent value equals null.
func sameParallelism(plan, family json.RawMessage) (bool, error) {
	if isNull(plan) || isNull(family) {
		return isNull(plan) == isNull(family), nil
	}
	left, err := canonical(plan)
	if err != nil {
		return false, err
	}
	right, err := canonical(family)
	return bytes.Equal(left, right), err
}

func recordEntryProvenance(owner *admission.Validator, family sdl.Scenario, entry trialEntry, provenance *instantiationProvenance) (map[string]selectionOutcome, error) {
	outcomes := map[string]selectionOutcome{}
	for _, selection := range entry.Selections {
		if err := validateEntryTreatment(owner, family, selection); err != nil {
			return nil, err
		}
		d, checkErr := hash(selection)
		if checkErr != nil {
			return nil, checkErr
		}
		provenance.Selections = append(provenance.Selections, selectionProvenance{selection.Point, d, selection})
		outcomes[selection.Point] = selection.Outcome
	}
	for _, raw := range entry.Bindings {
		var b struct {
			Descriptor descriptor `json:"descriptor"`
		}
		if decode(raw, &b) != nil {
			return nil, trialInvalid()
		}
		d, checkErr := hash(raw)
		if checkErr != nil {
			return nil, checkErr
		}
		provenance.Bindings = append(provenance.Bindings, bindingProvenance{b.Descriptor.ID, d, raw})
	}
	return outcomes, nil
}

func validateEntryTreatment(owner *admission.Validator, family sdl.Scenario, selection selectionRecord) error {
	if !isNull(selection.Treatment) {
		fragment, checkErr := fragmentDocument(owner, selection.Treatment)
		if checkErr != nil {
			return checkErr
		}
		if checkErr = sdl.ValidateTreatment(family, fragment); checkErr != nil {
			return checkErr
		}
	}
	return nil
}
