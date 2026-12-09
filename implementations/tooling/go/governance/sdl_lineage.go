package governance

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
)

const (
	sdlLineageTool        = "sdl-lineage"
	lineageLedgerPath     = "contracts/provenance/sdl-lineage-ledger-v2.json"
	lineageLedgerContract = "sdl-lineage-ledger-v1"
	lineageCurrent        = "current"
)

type lineageLedger struct {
	Subjects  []lineageSubject  `json:"subjects"`
	Citations []lineageCitation `json:"citations"`
	Sources   []struct {
		ID      string `json:"source_id"`
		Capture *struct {
			Artifact string `json:"artifact"`
			SHA256   string `json:"sha256"`
		} `json:"archival_capture"`
	} `json:"sources"`
	ThirdParty []struct {
		Evidence []string          `json:"evidence_refs"`
		Notice   string            `json:"notice_artifact"`
		Scope    []lineageBoundary `json:"derivation_scope"`
	} `json:"third_party_dispositions"`
}

type lineageSubject struct {
	ID          string `json:"subject_id"`
	Disposition string `json:"disposition"`
	Authority   struct {
		Artifact string `json:"artifact"`
		Pointer  string `json:"pointer"`
		Contract string `json:"contract_id"`
	} `json:"authority"`
	Claims []struct {
		Boundaries []lineageBoundary `json:"raes_boundaries"`
		References []string          `json:"internal_authority_refs"`
	} `json:"claims"`
}

type lineageBoundary struct {
	Artifact string `json:"artifact"`
	Pointer  string `json:"symbol_or_pointer"`
}

type lineageCitation struct {
	ID       string  `json:"citation_id"`
	DOI      *string `json:"doi"`
	Title    string  `json:"title"`
	Year     int     `json:"year"`
	URL      string  `json:"canonical_url"`
	Evidence string  `json:"verification_evidence"`
}

func sdlLineageFinding(rule, message string) Finding {
	return finding("lineage-"+rule, message, lineageLedgerPath)
}

func checkSDLLineage(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	data, _, err := readLineageJSON(repo, lineageLedgerPath)
	if err != nil {
		return invalidLineageLedger(err.Error()), nil
	}
	observer, err := openResearchObserver(request.ObserverPath, request.ObserverSHA256)
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = observer.file.Close() }()
	refusal, err := observer.checkFixture(ctx, lineageLedgerContract, "valid", data)
	if err != nil {
		return Report{}, err
	}
	if refusal != nil {
		return invalidLineageLedger(refusal.message), nil
	}
	var ledger lineageLedger
	if decodeErr := json.Unmarshal(data, &ledger); decodeErr != nil {
		return Report{}, errors.New("invalid admitted lineage ledger projection")
	}
	catalogs, err := lineageCatalogSubjects(repo)
	if err != nil {
		return finish([]Finding{sdlLineageFinding("canonical-catalog-invalid", err.Error())}), nil
	}
	if familyErr := lineageFamilySubjects(ctx, observer, catalogs); familyErr != nil {
		return Report{}, familyErr
	}
	findings := lineageCurrentSubjects(ledger.Subjects, catalogs)
	findings = append(findings, lineageAuthorities(repo, ledger.Subjects)...)
	internal, err := lineageInternalPaths(repo, ledger)
	if err != nil {
		return Report{}, err
	}
	findings = append(findings, internal...)
	bibliography, years := lineageBibliography(ledger.Citations)
	findings = append(findings, bibliography...)
	prose, err := lineageProse(repo, years)
	if err != nil {
		return Report{}, err
	}
	return finish(append(findings, prose...)), ctx.Err()
}

func invalidLineageLedger(message string) Report {
	return finish([]Finding{sdlLineageFinding("ledger-invalid", "ledger validation failed: "+message)})
}

func readLineageJSON(repo *repository, name string) ([]byte, any, error) {
	resolved, exists := researchRegularPath(repo, name)
	if !exists {
		return nil, nil, policyInputError("missing or unsafe repository artifact " + pythonRepr(name))
	}
	data, err := researchBytes(repo, resolved)
	if err != nil {
		return nil, nil, err
	}
	source, err := researchUTF8(data)
	if err != nil {
		return nil, nil, err
	}
	value, err := decodeJSON([]byte(source), 0, false)
	switch {
	case err == nil:
	case err.Error() == researchIntegerLimitMessage:
		err = policyInputError(pythonRepr(name) + " contains an integer beyond the digit limit")
	default:
		if _, depth := errors.AsType[jsonDepthError](err); depth {
			err = policyInputError(pythonRepr(name) + " nests beyond the JSON decoder depth")
		}
	}
	return data, value, err
}

func lineageCatalogSubjects(repo *repository) (map[string]bool, error) {
	type catalog struct{ path, key, prefix, missing string }
	catalogs := []catalog{
		{"contracts/schemas/sdl/sdl-authoring-input-v1.json", researchPropertiesField, "sdl-field:", "authoring schema has no properties catalog"},
		{"contracts/concept-authority/concept-families-v1.json", "families", "concept-family:", "concept-family catalog has no families"},
		{"contracts/concept-authority/reference-models-v1.json", "models", "reference-model:", "reference-model catalog has no models"},
	}
	documents := make([]any, len(catalogs))
	for i, catalog := range catalogs {
		_, value, err := readLineageJSON(repo, catalog.path)
		if err != nil {
			return nil, err
		}
		documents[i] = value
	}
	subjects := map[string]bool{}
	for i, catalog := range catalogs {
		entries := object(object(documents[i]).get(catalog.key))
		if entries == nil {
			return nil, errors.New(catalog.missing)
		}
		for _, raw := range entries.keys {
			if name, ok := raw.(string); ok {
				subjects[catalog.prefix+name] = true
			}
		}
	}
	return subjects, nil
}

func lineageFamilySubjects(ctx context.Context, observer *researchObserver, subjects map[string]bool) error {
	result, refusal, err := observer.request(ctx, "runtime-families", struct{}{})
	if err != nil {
		return err
	}
	families, valid := researchRuntimeFamilies(result.get("runtime_families"))
	if refusal != nil || result.size() != 1 || !valid || len(families) == 0 {
		return errors.New("invalid runtime family observation")
	}
	for _, family := range families {
		subjects["runtime-family:"+family.collection] = true
	}
	return nil
}

func lineageCurrentSubjects(subjects []lineageSubject, expected map[string]bool) []Finding {
	actual := map[string]bool{}
	for _, subject := range subjects {
		if subject.Disposition == lineageCurrent {
			actual[subject.ID] = true
		}
	}
	var missing, unexpected []any
	for _, id := range slices.Sorted(maps.Keys(expected)) {
		if !actual[id] {
			missing = append(missing, id)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(actual)) {
		if !expected[id] {
			unexpected = append(unexpected, id)
		}
	}
	var findings []Finding
	if len(missing) > 0 {
		findings = append(findings, sdlLineageFinding("current-subjects-missing", "missing canonical subjects: "+pythonRepr(missing)))
	}
	if len(unexpected) > 0 {
		findings = append(findings, sdlLineageFinding("current-subjects-unexpected", "unexpected current subjects: "+pythonRepr(unexpected)))
	}
	return findings
}
