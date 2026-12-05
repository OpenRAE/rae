package runtimestate

import (
	"strconv"
)

const informationRoot = "runtime.snapshot.information-state-history"

// informationRecord is the identity and lineage of one information-state
// history record.
type informationRecord struct {
	Participant  string   `json:"participant_address"`
	EventID      string   `json:"event_id"`
	StateRef     string   `json:"information_state_ref"`
	Predecessors []string `json:"predecessor_information_state_refs"`
	Supersedes   *string  `json:"supersedes_information_state_ref"`
}

// ContextCheck applies the contextual rules to one information-state record.
// It returns an error when the trusted context does not support the record.
type ContextCheck func(record []byte) error

// informationFindings checks record identity, uniqueness and lineage. A
// record also needs its trusted context: without a check, each record gets a
// finding that the context is required.
func informationFindings(s snapshot, check ContextCheck) []Finding {
	findings := []Finding{}
	seen := informationSeen{events: map[string]bool{}, states: map[string]bool{}}
	for _, participant := range s.Information.keys {
		if participant == "" {
			findings = append(findings, Finding{informationRoot, "Information-state history keys must be nonempty."})
			continue
		}
		prior := map[string]bool{}
		for index, raw := range s.Information.values[participant] {
			locator := informationRoot + "." + participant + "[" + strconv.Itoa(index) + "]"
			findings = append(findings, seen.recordFindings(locator, participant, raw, prior, check)...)
		}
	}
	return findings
}

// informationSeen holds the event IDs and state references of the records
// already checked across the snapshot.
type informationSeen struct{ events, states map[string]bool }

// recordFindings checks one record against its participant key, the records
// already seen and the participant's earlier records.
func (seen informationSeen) recordFindings(locator, participant string, raw []byte, prior map[string]bool, check ContextCheck) []Finding {
	var record informationRecord
	if decode(raw, &record) != nil {
		return []Finding{{locator, "The information-state history record failed contract validation."}}
	}
	findings := []Finding{}
	if record.Participant != participant {
		findings = append(findings, Finding{locator, "The information-state history key must equal the embedded participant address."})
	}
	if seen.events[record.EventID] {
		findings = append(findings, Finding{locator, "Information-state history event IDs must be unique."})
	}
	seen.events[record.EventID] = true
	if seen.states[record.StateRef] {
		findings = append(findings, Finding{locator, "Information-state references must be unique across snapshot history."})
	}
	seen.states[record.StateRef] = true
	findings = append(findings, lineageFindings(locator, record, prior)...)
	prior[record.StateRef] = true
	if check == nil {
		return append(findings, Finding{locator, "Participant information-state context is required."})
	}
	if check(raw) != nil {
		findings = append(findings, Finding{locator, "Information-state contextual validation failed."})
	}
	return findings
}

// lineageFindings requires the predecessor and superseded references to name
// earlier records of the same participant.
func lineageFindings(locator string, record informationRecord, prior map[string]bool) []Finding {
	findings := []Finding{}
	for _, predecessor := range record.Predecessors {
		if !prior[predecessor] {
			findings = append(findings, Finding{locator, "Predecessor references must resolve to earlier participant history records."})
			break
		}
	}
	if record.Supersedes != nil && !prior[*record.Supersedes] {
		findings = append(findings, Finding{locator, "The superseded reference must resolve to an earlier participant history record."})
	}
	return findings
}
