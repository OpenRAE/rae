package governance

type researchRuntimeFamily struct {
	collection string
	identity   string
	children   []researchRuntimeFamily
}

func researchRuntimeFamilies(value any) ([]researchRuntimeFamily, bool) {
	rows, valid := scientificRows(value)
	if !valid {
		return nil, false
	}
	families := make([]researchRuntimeFamily, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		collection := scientificString(row, "collection")
		identity := scientificString(row, "identity")
		if row.size() != 3 || collection == "" || identity == "" || seen[collection] {
			return nil, false
		}
		children, valid := researchRuntimeFamilies(row.get("children"))
		if !valid {
			return nil, false
		}
		seen[collection] = true
		families = append(families, researchRuntimeFamily{collection: collection, identity: identity, children: children})
	}
	return families, true
}
