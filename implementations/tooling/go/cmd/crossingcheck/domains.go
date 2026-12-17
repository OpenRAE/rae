package main

import "slices"

type modelParameters struct {
	domains map[string]any
	visible []string
}

func readModelParameters(doc map[string]any) (modelParameters, error) {
	parameters, ok := doc["parameters"].(map[string]any)
	if !ok {
		return modelParameters{}, invalid("invalid-profile-parameters")
	}
	domains, ok := parameters["domains"].(map[string]any)
	if !ok {
		return modelParameters{}, invalid("invalid-profile-domains")
	}
	labels, ok := parameters["visible_labels"].([]any)
	if !ok {
		return modelParameters{}, invalid("invalid-profile-labels")
	}
	visible := make([]string, 0, len(labels))
	for _, label := range labels {
		text, valid := label.(string)
		if !valid {
			return modelParameters{}, invalid("invalid-profile-labels")
		}
		visible = append(visible, text)
	}
	return modelParameters{domains, visible}, nil
}
func (p modelParameters) contains(domain, value string) bool {
	values, ok := p.domains[domain].([]any)
	return ok && slices.Contains(values, any(value))
}
func checkMultiDomains(g graph[multiState], side string, p modelParameters) error {
	for _, s := range g.States {
		if !p.contains(side+"_phase", s.Phase) || !p.contains("policy_cut", s.Cut) || !p.contains("decision", s.Decision) || s.Head < 0 || s.Head > 2 || s.Effects < 0 || s.Effects > 2 || s.Count < 0 || s.Count > 2 || s.Known < 0 || s.Known >= 1<<s.Count {
			return invalid("model-state-outside-declared-domain")
		}
		if side == termConcrete && (!p.contains("gate", s.Gate) || !p.contains("capability", s.Capability)) {
			return invalid("model-gate-outside-declared-domain")
		}
		if err := checkMultiIntent(s, p); err != nil {
			return err
		}
		for _, r := range s.Ledger[:s.Count] {
			if err := checkLedgerEntry(r, p); err != nil {
				return err
			}
		}
	}
	return nil
}
func checkMultiIntent(s multiState, p modelParameters) error {
	if s.HasIntent && (s.Slot < 0 || s.Slot > 1 || !p.contains("input_class", s.Input) || !p.contains("request_body", s.Body) || !p.contains("replay", s.Mode)) {
		return invalid("model-intent-outside-declared-domain")
	}
	return nil
}
func checkLedgerEntry(r ledgerEntry, p modelParameters) error {
	if !p.contains("input_class", r.Input) || r.Body != "original" || !p.contains("decision", r.Outcome) || r.Outcome == termNone || r.Before < 0 || r.After < r.Before || r.After > 2 {
		return invalid("model-ledger-outside-declared-domain")
	}
	unresolved := r.Outcome == termUnresolved
	progress := 1
	if unresolved {
		progress = 0
	}
	if r.After-r.Before != progress || (r.Policy == "") != unresolved || r.Policy != "" && !p.contains("policy_cut", r.Policy) {
		return invalid("model-ledger-outside-declared-domain")
	}
	return nil
}
