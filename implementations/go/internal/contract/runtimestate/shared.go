package runtimestate

import (
	"slices"
	"strconv"
)

const (
	sharedRecordsRoot = "runtime.snapshot.shared-state-records"
	sharedHistoryRoot = "runtime.snapshot.shared-state-history"
	metadataRoot      = "runtime.snapshot.metadata"
	behaviorRoot      = "runtime.snapshot.participant-behavior-history"
)

// reservedMetadataKeys returns the snapshot field names that metadata must
// not shadow, sorted.
func reservedMetadataKeys() []string {
	return []string{
		"information_state_history", "participant_behavior_history", "participant_episode_history", "participant_episode_results",
		"participant_outcome_history", "shared_state_history", "shared_state_records",
	}
}

// sharedFindings checks reserved metadata keys, each shared-state record
// and history record, and the shared-state references of behavior events.
func sharedFindings(s snapshot) []Finding {
	findings := []Finding{}
	for _, key := range reservedMetadataKeys() {
		if _, present := s.Metadata[key]; present {
			findings = append(findings, Finding{metadataRoot + "." + key, "Snapshot metadata must not contain a participant runtime field."})
		}
	}
	known := map[string]bool{}
	findings = append(findings, sharedRecordsFindings(s, known)...)
	for _, participant := range s.BehaviorHistory.keys {
		for index, event := range s.BehaviorHistory.values[participant] {
			refs, _ := event["shared_state_refs"].([]any)
			for _, ref := range refs {
				if name, ok := nonEmptyText(ref); ok && !known[name] {
					findings = append(findings, Finding{behaviorRoot + "." + participant + "[" + strconv.Itoa(index) + "].shared_state_refs", "A behavior shared-state reference does not resolve to a shared-state record."})
				}
			}
		}
	}
	return findings
}

// sharedRecordsFindings checks the shared-state records and history and
// adds each known state name.
func sharedRecordsFindings(s snapshot, known map[string]bool) []Finding {
	findings := []Finding{}
	for _, key := range s.SharedRecords.keys {
		if key == "" {
			findings = append(findings, Finding{sharedRecordsRoot, "Shared state record keys must be nonempty."})
			continue
		}
		record := s.SharedRecords.values[key]
		findings = append(findings, sharedRecordFindings(sharedRecordsRoot+"."+key, key, record)...)
		addKnown(known, key, record)
	}
	for _, key := range s.SharedHistory.keys {
		if key == "" {
			findings = append(findings, Finding{sharedHistoryRoot, "Shared state history keys must be nonempty."})
			continue
		}
		known[key] = true
		for index, record := range s.SharedHistory.values[key] {
			findings = append(findings, sharedRecordFindings(sharedHistoryRoot+"."+key+"["+strconv.Itoa(index)+"]", key, record)...)
			addKnown(known, key, record)
		}
	}
	return findings
}

func addKnown(known map[string]bool, key string, record map[string]any) {
	known[key] = true
	if name, ok := record["state_address"].(string); ok && name != "" {
		known[name] = true
	}
}

// nonEmpty reports whether a value is a nonempty string.
func nonEmpty(value any) bool {
	_, ok := nonEmptyText(value)
	return ok
}

// nonEmptyText returns a value that is a nonempty string.
func nonEmptyText(value any) (string, bool) {
	text, ok := value.(string)
	return text, ok && text != ""
}

func sharedRecordFindings(locator, expected string, record map[string]any) []Finding {
	for _, field := range []string{"state_address", "state_scope", "state_kind", "ordering_basis", "conflict_policy", "provenance"} {
		if !nonEmpty(record[field]) {
			return []Finding{{locator, "The shared state record is missing a required field."}}
		}
	}
	findings := []Finding{}
	address := record["state_address"]
	if address != expected {
		findings = append(findings, Finding{locator, "The shared state record key does not match its state address."})
	}
	if !nonEmpty(record["revision"]) && !nonEmpty(record["digest"]) {
		findings = append(findings, Finding{locator, "The shared state record needs a revision or digest."})
	}
	accesses, ok := valueOr(record, "accesses", []any{}).([]any)
	if !ok {
		return append(findings, Finding{locator, "Shared state record accesses must be a list."})
	}
	for index, value := range accesses {
		accessLocator := locator + ".accesses[" + strconv.Itoa(index) + "]"
		access, ok := value.(map[string]any)
		if !ok {
			findings = append(findings, Finding{accessLocator, "A shared state access must be a mapping."})
			continue
		}
		findings = append(findings, sharedAccessFindings(accessLocator, address, access)...)
	}
	return findings
}

func sharedAccessFindings(locator string, address any, access map[string]any) []Finding {
	findings := []Finding{}
	if !nonEmpty(access["state_address"]) {
		findings = append(findings, Finding{locator, "The shared state access needs a nonempty state address."})
	} else if access["state_address"] != address {
		findings = append(findings, Finding{locator, "The shared state access address does not match the record state address."})
	}
	kind, _ := access["access_kind"].(string)
	if !slices.Contains([]string{"read", "write", "read_write"}, kind) {
		return append(findings, Finding{locator, "The shared state access kind is not supported."})
	}
	if kind != "write" && !nonEmpty(access["read_revision"]) && !nonEmpty(access["read_digest"]) {
		findings = append(findings, Finding{locator, "A shared state read access needs a read revision or read digest."})
	}
	if kind != "read" && !nonEmpty(access["write_revision"]) && !nonEmpty(access["write_digest"]) {
		findings = append(findings, Finding{locator, "A shared state write access needs a write revision or write digest."})
	}
	return findings
}

// rule is one condition of a record and the finding it gives when broken.
type rule struct {
	broken  bool
	message string
}

// ruleFindings returns a finding for each broken rule, in rule order.
func ruleFindings(locator string, rules ...rule) []Finding {
	findings := []Finding{}
	for _, item := range rules {
		if item.broken {
			findings = append(findings, Finding{locator, item.message})
		}
	}
	return findings
}

// brokenMessages returns the message of each broken rule, in rule order, or
// nil when no rule is broken.
func brokenMessages(rules ...rule) []string {
	var messages []string
	for _, item := range rules {
		if item.broken {
			messages = append(messages, item.message)
		}
	}
	return messages
}
