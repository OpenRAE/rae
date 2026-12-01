package runtimestate

import (
	"math/big"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
)

// closureReasons returns the terminal reasons that a closure signal may
// map to.
func closureReasons(signal string) []string {
	return map[string][]string{"rl_termination": {statusCompleted}, "rl_truncation": {statusTruncated, statusTimedOut}}[signal]
}

type closureRecord struct {
	ParticipantAddress, EpisodeID, Reason string
	Sequence                              *big.Int
}

// parseClosureRecord reads one free-form closure record with the reference
// conversions and checks its governed signal mapping.
func parseClosureRecord(value any) (closureRecord, bool) {
	fields, ok := value.(map[string]any)
	if !ok {
		return closureRecord{}, false
	}
	for _, key := range []string{fieldParticipantAddress, fieldEpisodeID, fieldSequenceNumber, "source_signal", "mapped_terminal_reason", "deriving_authority", "evidence_refs", "derived_at"} {
		if _, present := fields[key]; !present {
			return closureRecord{}, false
		}
	}
	sequence, ok := nonNegativeInteger(fields[fieldSequenceNumber])
	if !ok || !nonEmptyTextList(fields["evidence_refs"]) {
		return closureRecord{}, false
	}
	record := closureRecord{ParticipantAddress: pyrepr.Str(fields[fieldParticipantAddress]), EpisodeID: pyrepr.Str(fields[fieldEpisodeID]), Reason: pyrepr.Str(fields["mapped_terminal_reason"]), Sequence: sequence}
	signal := pyrepr.Str(fields["source_signal"])
	if closureReasons(signal) == nil || !slices.Contains(episodeReasons(), record.Reason) {
		return closureRecord{}, false
	}
	for _, key := range []string{fieldParticipantAddress, fieldEpisodeID, "deriving_authority", "derived_at"} {
		if pyrepr.Str(fields[key]) == "" {
			return closureRecord{}, false
		}
	}
	if pyrepr.Str(valueOr(fields, "record_schema_version", "participant-episode-closure-record/v1")) == "" || !slices.Contains(closureReasons(signal), record.Reason) {
		return closureRecord{}, false
	}
	return record, true
}

// nonEmptyTextList reports whether a value is a nonempty list of nonempty
// strings.
func nonEmptyTextList(value any) bool {
	refs, isList := value.([]any)
	if !isList || len(refs) == 0 {
		return false
	}
	for _, ref := range refs {
		if !nonEmpty(ref) {
			return false
		}
	}
	return true
}

// closureFindings requires each closure record to close over a realized
// terminal event of the same episode generation, with the same reason.
func closureFindings(s snapshot) []Finding {
	terminals := terminalReasons(s)
	findings := []Finding{}
	for _, address := range s.ClosureRecords.keys {
		if address == "" {
			findings = append(findings, Finding{"runtime.snapshot.participant-episode-closure-records", "Participant episode closure record keys must be nonempty."})
			continue
		}
		for index, value := range s.ClosureRecords.values[address] {
			locator := address + "[" + strconv.Itoa(index) + "]"
			findings = append(findings, closureRecordFindings(locator, address, value, terminals[address])...)
		}
	}
	return findings
}

// terminalReasons maps each participant's episode generations to their
// realized terminal reasons.
func terminalReasons(s snapshot) map[string]map[[2]string]string {
	terminals := map[string]map[[2]string]string{}
	for _, address := range s.EpisodeHistory.keys {
		if address == "" {
			continue
		}
		reasons := map[[2]string]string{}
		for _, raw := range s.EpisodeHistory.values[address] {
			event, err := parseEpisodeEvent(raw)
			if err == nil && event.ParticipantAddress == address && episodeEventReason(event.EventType) != "" && event.TerminalReason != "" {
				reasons[[2]string{event.EpisodeID, event.Sequence.String()}] = event.TerminalReason
			}
		}
		terminals[address] = reasons
	}
	return terminals
}

// closureRecordFindings checks one closure record against its participant's
// realized terminal reasons.
func closureRecordFindings(locator, address string, value any, terminals map[[2]string]string) []Finding {
	record, ok := parseClosureRecord(value)
	if !ok {
		return []Finding{{locator, "The participant episode closure record is invalid."}}
	}
	if record.ParticipantAddress != address {
		return []Finding{{locator, "The participant episode closure record key does not match its participant address."}}
	}
	realized, found := terminals[[2]string{record.EpisodeID, record.Sequence.String()}]
	if !found {
		return []Finding{{locator, "The participant episode closure record has no realized terminal event."}}
	}
	if record.Reason != realized {
		return []Finding{{locator, "The participant episode closure record reason does not match the realized terminal reason."}}
	}
	return nil
}
