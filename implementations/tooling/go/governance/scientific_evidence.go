package governance

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
)

const (
	scientificConcernLabel   = "concern "
	scientificWitnessInvalid = "scientific-completeness-witness-invalid"
)

type scientificObservationKey struct {
	contract string
	kind     string
	digest   [sha256.Size]byte
}

type scientificEvidenceCheck struct {
	repo     *repository
	observer *researchObserver
	checked  map[scientificObservationKey]string
}

func scientificEvidence(ctx context.Context, repo *repository, observer *researchObserver, concerns []*mapping) ([]Finding, error) {
	check := scientificEvidenceCheck{repo: repo, observer: observer, checked: map[scientificObservationKey]string{}}
	var findings []Finding
	for _, concern := range concerns {
		id := pythonRepr(scientificString(concern, scientificConcernID))
		evidence, _ := scientificRows(concern.get("evidence"))
		for _, record := range evidence {
			path := scientificString(record, researchPathField)
			if !repo.file(path) {
				findings = append(findings, finding("scientific-completeness-evidence-missing", scientificConcernLabel+id+" evidence path is missing or escapes the repository", path))
			}
		}
		witnesses, err := check.witnesses(ctx, id, object(concern.get("satisfiability_witness_refs")))
		if err != nil {
			return nil, err
		}
		findings = append(findings, witnesses...)
	}
	return findings, nil
}

func (check scientificEvidenceCheck) witnesses(ctx context.Context, id string, refs *mapping) ([]Finding, error) {
	if refs == nil {
		return nil, nil
	}
	var findings []Finding
	for _, raw := range refs.keys {
		contract, _ := raw.(string)
		path := scientificString(refs, contract)
		result, err := check.witness(ctx, id, contract, path)
		if err != nil {
			return nil, err
		}
		if result.RuleID != "" {
			findings = append(findings, result)
		}
	}
	return findings, nil
}

func (check scientificEvidenceCheck) witness(ctx context.Context, id, contract, path string) (Finding, error) {
	resolved, present := scientificWitnessPath(check.repo, path)
	if !present {
		return finding("scientific-completeness-witness-missing", scientificConcernLabel+id+" satisfiability witness is missing or escapes the repository", path), nil
	}
	document, err := researchText(check.repo, resolved)
	if err == nil {
		_, err = decodeJSON([]byte(document), 0, false)
	}
	if err != nil {
		return scientificWitnessInputFailure(id, contract, path, err), nil
	}
	kind := filepath.Base(filepath.Dir(resolved))
	refusal, err := check.validate(ctx, contract, kind, []byte(document))
	if err != nil {
		return Finding{}, err
	}
	if refusal != "" {
		message := fmt.Sprintf("concern %s witness does not conform to %s: %s", id, pythonRepr(contract), refusal)
		return finding("scientific-completeness-witness-nonconforming", message, path), nil
	}
	return Finding{}, nil
}

func (check scientificEvidenceCheck) validate(ctx context.Context, contract, kind string, document []byte) (string, error) {
	// This local validation has no runtime context. Each concern still gets
	// its own finding when several concerns pin the same fixture bytes.
	key := scientificObservationKey{contract: contract, kind: kind, digest: sha256.Sum256(document)}
	if message, found := check.checked[key]; found {
		return message, nil
	}
	refusal, err := check.observer.checkFixture(ctx, contract, kind, document)
	if err != nil {
		return "", err
	}
	var message string
	if refusal != nil {
		message = refusal.message
	}
	check.checked[key] = message
	return message, nil
}

func scientificWitnessPath(repo *repository, path string) (string, bool) {
	resolved, err := researchPath(repo, path)
	return resolved, err == nil && repo.file(resolved)
}

func scientificWitnessInputFailure(id, contract, path string, err error) Finding {
	prefix := scientificConcernLabel + id + " witness for " + pythonRepr(contract) + " is not "
	if _, depth := errors.AsType[jsonDepthError](err); depth || errors.Is(err, errNotUTF8) ||
		err.Error() == researchIntegerLimitMessage {
		return finding(scientificWitnessInvalid, prefix+"UTF-8 JSON within the decoder limits", path)
	}
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, errUnsafePath) {
		return finding("scientific-completeness-witness-missing", scientificConcernLabel+id+" satisfiability witness is missing or escapes the repository", path)
	}
	return finding(scientificWitnessInvalid, prefix+"valid JSON: "+err.Error(), path)
}

func scientificPublication(repo *repository, concerns []*mapping) []Finding {
	paths, err := scientificPublishedPaths(repo)
	if err != nil {
		message := strings.Replace(err.Error(), researchIntegerLimitMessage, "schema publication JSON contains an integer beyond the digit limit", 1)
		return []Finding{finding("scientific-completeness-manifest-invalid", "cannot validate contract evidence against publication manifest: "+message, "")}
	}
	var findings []Finding
	for _, concern := range concerns {
		id := pythonRepr(scientificString(concern, scientificConcernID))
		evidence, _ := scientificRows(concern.get("evidence"))
		for _, record := range evidence {
			contract := scientificString(record, "contract_id")
			path := scientificString(record, researchPathField)
			if contract != "" && paths[contract] != path {
				var published any
				if expected, ok := paths[contract]; ok {
					published = expected
				}
				message := fmt.Sprintf("concern %s contract %s must cite its published schema path %s", id, pythonRepr(contract), pythonRepr(published))
				findings = append(findings, finding("scientific-completeness-contract-evidence-mismatch", message, path))
			}
		}
	}
	return findings
}

func scientificPublishedPaths(repo *repository) (map[string]string, error) {
	catalog, err := readPublicationCatalog(repo, func(name string) (string, error) { return researchText(repo, name) })
	if err != nil {
		return nil, err
	}
	paths := map[string]string{}
	if !catalog.has("schemas") {
		return paths, nil
	}
	items, valid := catalog.get("schemas").([]any)
	if !valid {
		return nil, errors.New("schema publication catalog schemas must be a list")
	}
	for _, item := range items {
		entry := object(item)
		if contract, ok := entry.get("contract_id").(string); ok {
			paths[contract] = scientificString(entry, "schema_path")
		}
	}
	return paths, nil
}
