package admission

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/base/value"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/capture"
)

// evidenceBackend is the original backend manifest and its parsed capture offers.
type evidenceBackend struct {
	manifest any
	digest   string
	offers   *capture.Offers
}

// loadEvidenceBackend projects a supplied manifest. A zero value means that the
// caller has no backend manifest; whole-file proof then fails.
func (e *Validator) loadEvidenceBackend(source validation.Value) (*evidenceBackend, error) {
	if source.ContractID() == "" {
		return nil, nil //nolint:nilnil // Absence is valid for structured evidence.
	}
	manifest, err := e.experimentValue(source, termBackendManifestV2)
	if err != nil {
		return nil, err
	}
	digest, err := jsonDigest(manifest)
	if err != nil {
		return nil, err
	}
	observation, err := json.Marshal(at(manifest, "capabilities", termObservation))
	if err != nil {
		return nil, invalid()
	}
	offers, err := capture.ParseOffers(observation, value.Plan().MaxOperations)
	if err != nil {
		return nil, err
	}
	return &evidenceBackend{manifest, digest, offers}, nil
}

// evidenceCollection requires complete collection of the admitted period with
// the original run configuration. Retained bytes cannot prove either fact.
func evidenceCollection(run any, source evidenceRequirement, record any) error {
	coverage := at(record, "collection_coverage")
	if stringAt(coverage, "status") != "complete" {
		return invalid()
	}
	window, err := evidenceRecordWindow(source, record)
	if err != nil {
		return err
	}
	start, end, err := evidenceWindowBounds(run, window)
	if err != nil {
		return err
	}
	started, err := evidenceTime(coverage, "started_at")
	if err != nil {
		return err
	}
	ended, err := evidenceTime(coverage, "ended_at")
	if err != nil {
		return err
	}
	if start == nil || end == nil || started == nil || ended == nil || started.After(*start) || ended.Before(*end) {
		return invalid()
	}
	configuration, err := jsonDigest(map[string]any{planeApparatus: at(run, "apparatus_context"), "parameter_set": at(run, "parameter_set")})
	if err != nil {
		return err
	}
	return require(stringAt(coverage, "configuration_digest") == configuration)
}

// fileOffer requires one original backend offer for the emitted media type. A
// declared alternative that the backend did not offer cannot satisfy it.
func (s *experimentEvidence) fileOffer(source evidenceRequirement, artifact any) error {
	if s.backend == nil {
		return invalid()
	}
	component := at(s.run, "apparatus_context", termComponents, kindBackend)
	if err := manifestComponent(component, s.backend.manifest, kindBackend+manifestV2Suffix, s.backend.digest); err != nil {
		return err
	}
	terms := source.terms
	terms.MediaTypes = []string{stringAt(artifact, "media_type")}
	failures, err := s.backend.offers.Failures(terms)
	if err != nil {
		return err
	}
	return require(len(failures) == 0)
}
