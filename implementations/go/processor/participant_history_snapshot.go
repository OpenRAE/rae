package processor

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/base/pyrepr"
)

const (
	actionContractPrefix      = "participant.action-contract."
	observationBoundaryPrefix = "participant.observation-boundary."
	behaviorPrefix            = "participant.behavior."
)

// snapshotHistory is the part of a runtime snapshot that the behavior
// history check reads. Objects keep their member order.
type snapshotHistory struct {
	entries  []snapshotHistoryEntry
	behavior []snapshotHistoryGroup
	episodes map[string]json.RawMessage
}

type snapshotHistoryEntry struct {
	key, address string
	payload      map[string]any
}

type snapshotHistoryGroup struct {
	participant string
	events      []json.RawMessage
}

// snapshotReferences are the participant facts that snapshot entries carry.
type snapshotReferences struct {
	actions               map[string]participantAction
	boundaries            map[string]participantBoundary
	actionAddresses       map[string]bool
	boundaryAddresses     map[string]bool
	participantActions    map[string]map[string]bool
	participantBoundaries map[string]map[string]bool
}

// ParticipantSnapshotHistoryViolations checks the participant behavior
// histories of a runtime snapshot that passed its schema gate. Action
// contracts, observation boundaries and participant bindings come from the
// snapshot entries. Each finding's Address is its snapshot location.
func ParticipantSnapshotHistoryViolations(snapshot []byte) ([]diagnostic.Diagnostic, error) {
	history, err := parseSnapshotHistory(snapshot)
	if err != nil {
		return nil, err
	}
	references, err := history.references()
	if err != nil {
		return nil, err
	}
	findings := []diagnostic.Diagnostic{}
	all := map[string][]json.RawMessage{}
	for _, group := range history.behavior {
		all[group.participant] = group.events
		root := participantHistoryLocator + "." + group.participant
		if len(group.events) > 0 && (references.participantActions[group.participant] == nil || references.participantBoundaries[group.participant] == nil) {
			findings = append(findings, snapshotFinding(root, "participant behavior history requires a participant.behavior snapshot entry with action_contract_addresses and observation_boundary_addresses"))
		}
		groupFindings, groupErr := references.groupViolations(group, history.episodes[group.participant])
		if groupErr != nil {
			return nil, groupErr
		}
		for _, finding := range groupFindings {
			findings = append(findings, snapshotFinding(relocate(root, finding.Pointer), finding.Message))
		}
	}
	joint, err := jointHistoryViolations(all)
	if err != nil {
		return nil, err
	}
	for _, finding := range joint {
		findings = append(findings, snapshotFinding(participantHistoryLocator+"."+finding.Pointer, finding.Message))
	}
	return findings, nil
}

func snapshotFinding(address, message string) diagnostic.Diagnostic {
	return participantFinding("participant.behavior-history-violation", address, "", message)
}

// relocate moves a history finding below its participant root.
func relocate(root, pointer string) string {
	if suffix, ok := strings.CutPrefix(pointer, participantHistoryLocator); ok {
		return root + suffix
	}
	return root + "." + pointer
}

func parseSnapshotHistory(data []byte) (snapshotHistory, error) {
	var document struct {
		Entries  json.RawMessage            `json:"entries"`
		Behavior json.RawMessage            `json:"participant_behavior_history"`
		Episodes map[string]json.RawMessage `json:"participant_episode_history"`
	}
	if participantDecode(data, &document) != nil {
		return snapshotHistory{}, participantContractInput()
	}
	result := snapshotHistory{episodes: document.Episodes}
	entries, err := orderedMembers(document.Entries)
	if err != nil {
		return snapshotHistory{}, err
	}
	for _, member := range entries {
		var entry struct {
			Address string         `json:"address"`
			Payload map[string]any `json:"payload"`
		}
		if participantDecode(member.value, &entry) != nil {
			return snapshotHistory{}, participantContractInput()
		}
		result.entries = append(result.entries, snapshotHistoryEntry{key: member.key, address: entry.Address, payload: entry.Payload})
	}
	groups, err := orderedMembers(document.Behavior)
	if err != nil {
		return snapshotHistory{}, err
	}
	for _, member := range groups {
		var events []json.RawMessage
		if participantDecode(member.value, &events) != nil {
			return snapshotHistory{}, participantContractInput()
		}
		result.behavior = append(result.behavior, snapshotHistoryGroup{participant: member.key, events: events})
	}
	return result, nil
}

type orderedMember struct {
	key   string
	value json.RawMessage
}

// orderedMembers returns the members of a JSON object in order. An absent
// object has no members.
func orderedMembers(data json.RawMessage) ([]orderedMember, error) {
	if len(data) == 0 || string(data) == termNull {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, participantContractInput()
	}
	members := []orderedMember{}
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return nil, participantContractInput()
		}
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return nil, participantContractInput()
		}
		members = append(members, orderedMember{key: key, value: value})
	}
	return members, nil
}

// references reads action contracts, observation boundaries and behavior
// bindings from the entries. An entry is known by its key and its address.
func (h snapshotHistory) references() (snapshotReferences, error) {
	result := snapshotReferences{
		actions: map[string]participantAction{}, boundaries: map[string]participantBoundary{},
		actionAddresses: map[string]bool{}, boundaryAddresses: map[string]bool{},
		participantActions: map[string]map[string]bool{}, participantBoundaries: map[string]map[string]bool{},
	}
	for _, entry := range h.entries {
		for _, candidate := range unique([]string{entry.key, entry.address}) {
			if err := result.add(candidate, entry.payload); err != nil {
				return snapshotReferences{}, err
			}
		}
	}
	return result, nil
}

// add records the participant fact that one entry address names.
func (r snapshotReferences) add(candidate string, payload map[string]any) error {
	if strings.HasPrefix(candidate, actionContractPrefix) {
		action, err := snapshotAction(payload)
		if err != nil {
			return err
		}
		r.actionAddresses[candidate] = true
		r.actions[candidate] = action
	}
	if strings.HasPrefix(candidate, observationBoundaryPrefix) {
		boundary, err := snapshotBoundary(payload)
		if err != nil {
			return err
		}
		r.boundaryAddresses[candidate] = true
		r.boundaries[candidate] = boundary
	}
	if strings.HasPrefix(candidate, behaviorPrefix) {
		r.participantActions[candidate] = addressSet(payload["action_contract_addresses"])
		r.participantBoundaries[candidate] = addressSet(payload["observation_boundary_addresses"])
	}
	return nil
}

func unique(values []string) []string {
	result := []string{}
	for _, value := range values {
		if !slices.Contains(result, value) {
			result = append(result, value)
		}
	}
	return result
}

// addressSet returns the nonempty strings of a list member.
func addressSet(value any) map[string]bool {
	result := map[string]bool{}
	items, _ := pyrepr.Items(value)
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			result[text] = true
		}
	}
	return result
}

// groupViolations checks one participant history with its scoped facts.
func (r snapshotReferences) groupViolations(group snapshotHistoryGroup, episodes json.RawMessage) ([]diagnostic.Diagnostic, error) {
	boundaryScope := r.boundaryAddresses
	boundaries := r.participantBoundaries[group.participant]
	if boundaries == nil {
		boundaries = referencedBoundaries(group.events)
	} else {
		boundaryScope = boundaries
	}
	actionScope := r.actionAddresses
	if bound := r.participantActions[group.participant]; bound != nil {
		actionScope = bound
	}
	authority := participantHistoryAuthority{actions: r.actions, boundaries: map[string]participantBoundary{}, actionScope: actionScope, boundaryScope: boundaryScope}
	for _, address := range sortedParticipantKeys(boundaries) {
		if boundary, ok := r.boundaries[address]; ok {
			authority.boundaries[address] = boundary
			authority.boundaryOrder = append(authority.boundaryOrder, address)
		}
	}
	analysis := newParticipantHistoryAnalysis(authority)
	if len(episodes) > 0 && string(episodes) != termNull {
		var err error
		if analysis.episodes, err = parseParticipantEpisodeRaw(episodes); err != nil {
			return nil, err
		}
	}
	analysis.normalize(group.events, group.participant, true)
	if len(analysis.findings) > 0 || analysis.violations.err != nil {
		return analysis.result()
	}
	return analysis.checks()
}

// referencedBoundaries returns the observation boundaries that the events
// name.
func referencedBoundaries(events []json.RawMessage) map[string]bool {
	result := map[string]bool{}
	for _, raw := range events {
		var event struct {
			Boundary any `json:"observation_boundary_address"`
		}
		if participantDecode(raw, &event) == nil {
			if text, ok := event.Boundary.(string); ok && text != "" {
				result[text] = true
			}
		}
	}
	return result
}

// jointHistoryViolations checks realized order across the valid histories.
func jointHistoryViolations(histories map[string][]json.RawMessage) ([]diagnostic.Diagnostic, error) {
	analysis := newParticipantHistoryAnalysis(participantHistoryAuthority{})
	for _, key := range sortedParticipantKeys(histories) {
		group := newParticipantHistoryAnalysis(participantHistoryAuthority{})
		group.normalize(histories[key], "", false)
		if len(group.findings) > 0 || group.violations.err != nil {
			continue
		}
		analysis.events = append(analysis.events, group.events...)
	}
	analysis.jointViolations()
	return analysis.result()
}

// ParticipantHistoryViolations checks one participant behavior history
// without compiled facts: event shape, action instances, joint order and
// outcome grounding. Each finding's Pointer is its history location.
func ParticipantHistoryViolations(history []byte) ([]diagnostic.Diagnostic, error) {
	var events []json.RawMessage
	if participantDecode(history, &events) != nil || events == nil {
		return nil, participantContractInput()
	}
	analysis := newParticipantHistoryAnalysis(participantHistoryAuthority{})
	analysis.normalize(events, "", false)
	if len(analysis.findings) > 0 || analysis.violations.err != nil {
		return analysis.result()
	}
	return analysis.checks()
}

// CheckParticipantHistoryEvent reports whether one participant behavior
// history event is an object with valid event values.
func CheckParticipantHistoryEvent(event []byte) error {
	if !participantHistoryMapping(event) {
		return participantContractInput()
	}
	_, err := parseParticipantHistoryEvent(event)
	return err
}
