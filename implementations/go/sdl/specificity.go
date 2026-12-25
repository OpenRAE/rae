package sdl

// SpecificityRecord states how exactly the author fixed the value at one path.
// It carries no authored value and grants no realization authority.
type SpecificityRecord struct {
	Path, Classification, Provenance, Reason string
	Variables                                []string
}

// Specificity holds the classification records by path. Errors names each
// admitted open path that does not resolve to a field of the scenario.
type Specificity struct {
	Records map[string]SpecificityRecord
	Errors  []string
}

// AuthoringSpecificity classifies authored values as open, constrained or exact.
// A missing field has no record unless admittedOpenPaths names it. The caller
// lists only paths whose owning rule permits an open form.
func AuthoringSpecificity(scenario Scenario, admittedOpenPaths []string) (Specificity, error) {
	admitted, err := nativeScenario(scenario)
	if err != nil {
		return Specificity{}, err
	}
	records, refused, err := admitted.document.Specificity(admittedOpenPaths)
	if err != nil {
		return Specificity{}, invalidScenario()
	}
	result := Specificity{Records: make(map[string]SpecificityRecord, len(records)), Errors: refused}
	for path, record := range records {
		result.Records[path] = SpecificityRecord(record)
	}
	return result, nil
}
