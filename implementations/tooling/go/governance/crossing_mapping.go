package governance

import (
	"slices"
)

func crossingMappingObject(value any) map[string]any { out, _ := value.(map[string]any); return out }
func crossingMappingRows(value any) []any {
	out, _ := value.([]any)
	if out == nil {
		out = []any{}
	}
	return out
}
func crossingMappingHistory(snapshot map[string]any, field, participant string) []any {
	return crossingMappingRows(crossingMappingObject(snapshot[field])[participant])
}
func crossingMappingEqual(a, b any) bool {
	left, err := canonicalJSON(a, false)
	right, other := canonicalJSON(b, false)
	return err == nil && other == nil && string(left) == string(right)
}
func crossingMappingCut(o crossingMappingObservation, cut string) string {
	cuts := crossingMappingRows(o.Binding["policy_cuts"])
	if len(cuts) == 2 {
		if cut == cuts[0] {
			return "p0"
		}
		if cut == cuts[1] {
			return "p1"
		}
	}
	return crossingTextUnmapped
}
func crossingMappingGate(occurrence map[string]any) (string, string) {
	gates := crossingMappingObject(occurrence["gates"])
	gate, capability := crossingTextPermit, researchUnsupported
	if gates["backend_support"] == crossingTextPermit {
		capability = crossingTextSupported
	}
	for key, value := range gates {
		if key != "backend_support" && value == crossingTextDeny {
			gate = crossingTextDeny
		}
	}
	return gate, capability
}
func crossingMappingHeads(snapshot map[string]any, participant string) map[string]any {
	heads := map[string]any{}
	for _, field := range []string{"participant_episode_history", "participant_behavior_history", "participant_control_history", "participant_control_evaluation_history", "participant_crossing_history"} {
		var head any
		history := crossingMappingHistory(snapshot, field, participant)
		if len(history) > 0 {
			row := crossingMappingObject(history[len(history)-1])
			head = row["event_id"]
			if head == nil {
				head = row["evaluation_id"]
			}
			if head == nil {
				raw, err := canonicalJSON(row, true)
				if err != nil {
					return nil
				}
				head = crossingDigest(raw)
			}
		}
		heads[field+":"+participant] = head
	}
	return heads
}
func crossingMappingInitial(o crossingMappingObservation) (crossingState, string) {
	cut := crossingMappingCut(o, o.BeforePolicyCut)
	if cut == crossingTextUnmapped {
		return crossingState{}, "initial-cut-unmapped"
	}
	initial := crossingState{phase: crossingTextIdle, cut: cut, decision: catalogNoIdentity, delivery: catalogNoIdentity, gate: crossingTextUnresolved, capability: crossingTextUnresolved}
	participant, _ := o.Binding["participant"].(string)
	history := crossingMappingHistory(o.Before.Snapshot, "participant_crossing_history", participant)
	if len(history) == 0 {
		return initial, ""
	}
	fail := func() (crossingState, string) { return crossingState{}, "initial-state-unmapped" }
	if len(history) != 2 {
		return fail()
	}
	request := crossingMappingObject(history[0])
	decision := crossingMappingObject(history[1])
	detail := crossingMappingObject(decision["occurrence"])
	if crossingMappingObject(request["occurrence"])["stage"] != "requested" || detail["stage"] != crossingTextDecided || (detail["disposition"] != crossingTextDeny && detail["disposition"] != researchUnsupported) {
		return fail()
	}
	policy := crossingMappingObject(detail["policy"])
	recorded, _ := policy["decision_cut_ref"].(string)
	recorded = crossingMappingCut(o, recorded)
	if recorded == crossingTextUnmapped {
		return fail()
	}
	if !crossingRetainedDenialOwner(o, detail, participant) {
		return fail()
	}
	if request["participant_address"] != o.Binding["participant"] || request["episode_id"] != o.Binding["episode"] || detail["audience_scope_ref"] != o.Binding["audience"] || detail["controller_ref"] != o.Binding["controller"] {
		return fail()
	}
	disposition, _ := detail["disposition"].(string)
	gate, capability := crossingMappingGate(detail)
	initial.phase, initial.gate, initial.capability, initial.decision, initial.delivery, initial.head, initial.count = crossingTextTerminal, gate, capability, disposition, crossingTextWithheld, 1, 1
	initial.hasIntent = true
	initial.intent = crossingIntent{item: o.InputClass, cut: recorded, mode: crossingTextFresh}
	initial.ledger[0] = crossingEntry{policy: recorded, outcome: disposition}
	// Only a state in the declared reachable carrier can establish retry state.
	graph, err := buildCrossingGraph(false, true, 4096)
	if err != nil || !slices.Contains(graph.states, initial) {
		return fail()
	}
	return initial, ""
}

type crossingMappedEvent struct {
	Label       string            `json:"label"`
	Coordinates map[string]string `json:"coordinates"`
	Facts       map[string]any    `json:"facts"`
	Ordinal     uint64            `json:"ordinal"`
}

func crossingMappingEvents(o crossingMappingObservation) ([]crossingMappedEvent, bool) {
	p := crossingEventProjection{observation: o, decisions: crossingNewDecisions(o)}
	out := make([]crossingMappedEvent, 0, len(o.Events))
	complete := o.Complete
	for _, event := range o.Events {
		mapped, valid := p.event(event)
		if !valid {
			complete = false
		}
		out = append(out, mapped)
	}
	return out, complete
}

type crossingEventProjection struct {
	observation crossingMappingObservation
	decisions   []map[string]any
	next        int
}

func crossingNewDecisions(o crossingMappingObservation) []map[string]any {
	participant, _ := o.Binding["participant"].(string)
	history := crossingMappingHistory(o.After.Snapshot, "participant_crossing_history", participant)
	before := crossingMappingHistory(o.Before.Snapshot, "participant_crossing_history", participant)
	out := []map[string]any{}
	if len(history) < len(before) {
		return out
	}
	for _, row := range history[len(before):] {
		occurrence := crossingMappingObject(crossingMappingObject(row)["occurrence"])
		if occurrence["stage"] == crossingTextDecided {
			out = append(out, occurrence)
		}
	}
	return out
}
func (p *crossingEventProjection) event(event crossingMappingEvent) (crossingMappedEvent, bool) {
	mapped := crossingMappedEvent{Label: event.Phase, Ordinal: event.Ordinal, Coordinates: map[string]string{}, Facts: map[string]any{}}
	valid := event.Call != 0 && event.Revision >= 0
	switch event.Phase {
	case "policy.cut.advance", crossingTextInternalResolvePolicyCut:
		mapped.Coordinates[crossingTextCut] = crossingMappingCut(p.observation, event.Cut)
	case "internal.resolve-capability":
		if p.next >= len(p.decisions) {
			return mapped, false
		}
		gate, capability := crossingMappingGate(p.decisions[p.next])
		mapped.Coordinates["gate"], mapped.Coordinates["capability"] = gate, capability
		mapped.Facts["gates"] = p.decisions[p.next]["gates"]
	case crossingTextCrossingDecisionPermit, crossingTextCrossingDecisionDeny, "crossing.decision.unsupported":
		mapped.Coordinates[crossingTextDecision] = p.decision(event.Decision)
		p.next++
	case crossingTextInternalAtomicCommit:
		committed := crossingMapCommit(p.observation, event, &mapped)
		valid = valid && committed
	}
	return mapped, valid
}
func (p *crossingEventProjection) decision(disposition string) string {
	if disposition == crossingTextTransform && p.next < len(p.decisions) && p.decisions[p.next]["required_operation"] == "declassification" {
		return crossingTextDeclassify
	}
	return disposition
}
func crossingMapCommit(o crossingMappingObservation, event crossingMappingEvent, mapped *crossingMappedEvent) bool {
	participant, _ := o.Binding["participant"].(string)
	matches := 0
	for _, commit := range o.Commits {
		if commit.After.Revision == event.Revision && commit.After.Revision > commit.Before.Revision && commit.Kind != "terminal-snapshot" {
			matches++
			mapped.Coordinates[crossingTextHead] = "h1"
			mapped.Facts["operation_state"] = crossingMappingObject(commit.Record[researchStatusField])["state"]
			mapped.Facts["crossing_rows"] = len(crossingMappingHistory(commit.After.Snapshot, "participant_crossing_history", participant)) - len(crossingMappingHistory(commit.Before.Snapshot, "participant_crossing_history", participant))
		}
	}
	return matches == 1
}

func assessCrossingMapping(o crossingMappingObservation, safety []string) map[string]any {
	events, completeWitness := crossingMappingEvents(o)
	return assessCrossingPath(o, safety, events, completeWitness)
}
func assessCrossingPath(o crossingMappingObservation, safety []string, events []crossingMappedEvent, completeWitness bool) map[string]any {
	c := crossingPathCheck{observation: o, events: events, issues: map[string]bool{}, integrity: map[string]bool{}, states: []any{}, outcomes: []string{}}
	for _, issue := range safety {
		c.issues[issue] = true
		if issue != "identity-context-mismatch" {
			c.integrity[issue] = true
		}
	}
	c.checkCarrier()
	c.state, c.initialIssue = crossingMappingInitial(o)
	c.valid = c.initialIssue == ""
	if c.valid {
		c.states = append(c.states, c.state.document(false, true))
	} else {
		c.issues[c.initialIssue] = true
	}
	if !completeWitness {
		c.issues["missing-witness"] = true
	}
	for ordinal, event := range events {
		if !c.valid || !c.advance(ordinal, event) {
			break
		}
	}
	c.checkLimits()
	return c.report()
}

type crossingPathCheck struct {
	observation       crossingMappingObservation
	events            []crossingMappedEvent
	state             crossingState
	initialIssue      string
	valid             bool
	issues, integrity map[string]bool
	states            []any
	added             int
	outcomes          []string
}

func (c *crossingPathCheck) checkCarrier() {
	o := c.observation
	if !crossingMappingEqual(o.Before.Snapshot["participant_control_history"], o.After.Snapshot["participant_control_history"]) {
		c.issues["control-change-outside-carrier"] = true
	}
	for id, record := range o.RecordsAfter {
		before, ok := o.RecordsBefore[id]
		if !ok {
			c.added++
		}
		if !ok || !crossingMappingEqual(before, record) {
			state, _ := crossingMappingObject(record[researchStatusField])["state"].(string)
			c.outcomes = append(c.outcomes, state)
		}
	}
	if c.added > 1 {
		c.issues["additional-operation-outside-carrier"] = true
	}
	if !slices.Contains(crossingInputs, o.InputClass) {
		c.issues["input-outside-carrier"] = true
	}
	if o.Cut != "p0" && o.Cut != "p1" {
		c.issues["cut-outside-carrier"] = true
	}
}
func (c *crossingPathCheck) advance(ordinal int, event crossingMappedEvent) bool {
	if ordinal < 0 || event.Ordinal != uint64(ordinal) {
		c.issues["missing-witness"] = true
		return false
	}
	successors, err := crossingConcrete(c.state)
	if err != nil {
		c.issues["transition-mismatch"] = true
		return false
	}
	candidates := crossingPathCandidates(successors, event, c.observation.InputClass)
	if len(candidates) != 1 {
		c.issues["transition-mismatch"] = true
		return false
	}
	c.state = candidates[0]
	if crossingOutcomeMismatch(c.state, event) {
		c.issues["final-outcome-mismatch"] = true
	}
	c.states = append(c.states, c.state.document(false, true))
	return true
}
func crossingPathCandidates(successors []crossingStep, event crossingMappedEvent, input string) []crossingState {
	candidates := []crossingState{}
	for _, step := range successors {
		if step.label != event.Label || step.label == crossingTextCrossingRequest && step.target.intent.item != input {
			continue
		}
		if crossingCoordinatesMatch(step.target.document(false, true), event.Coordinates) {
			candidates = append(candidates, step.target)
		}
	}
	return candidates
}
func crossingCoordinatesMatch(document map[string]any, coordinates map[string]string) bool {
	matches := true
	for name, value := range coordinates {
		if document[name] != value {
			matches = false
		}
	}
	return matches
}
func crossingOutcomeMismatch(state crossingState, event crossingMappedEvent) bool {
	if event.Label != crossingTextInternalAtomicCommit {
		return false
	}
	denied := state.decision == crossingTextDeny || state.decision == researchUnsupported
	failed := event.Facts["operation_state"] == researchFailed
	return denied != failed
}
func (c *crossingPathCheck) checkLimits() {
	o := c.observation
	if o.ErrorType != "" {
		c.issues["unmodeled-error"] = true
	}
	if o.Timed {
		c.issues["timing-excluded"] = true
	}
	if o.BackendCalls > 0 {
		c.issues["external-application-outside-crossing-model"] = true
	}
	if !c.valid || c.state.phase != crossingTextTerminal {
		c.issues["incomplete-observation"] = true
	}
}
func (c *crossingPathCheck) classification() (string, map[string]bool) {
	gaps := map[string]bool{}
	onlyGaps := true
	for issue := range c.issues {
		if slices.Contains([]string{"missing-witness", "incomplete-observation", "initial-state-unmapped", "initial-cut-unmapped"}, issue) {
			gaps[issue] = true
		} else {
			onlyGaps = false
		}
	}
	switch {
	case len(c.integrity) > 0:
		return "invalid-evidence", gaps
	case len(c.issues) > 0 && onlyGaps:
		return "observation-gap", gaps
	case len(c.issues) > 0:
		return "incompatible", gaps
	default:
		return "match", gaps
	}
}
func (c *crossingPathCheck) report() map[string]any {
	o := c.observation
	participant, _ := o.Binding["participant"].(string)
	classification, gaps := c.classification()
	visible := []string{}
	for _, event := range c.events {
		if len(event.Label) < 9 || event.Label[:9] != "internal." {
			visible = append(visible, event.Label)
		}
	}
	var observedError any
	if o.ErrorType != "" {
		observedError = o.ErrorType
	}
	slices.Sort(c.outcomes)
	return map[string]any{"classification": classification, "issues": crossingMappingKeys(c.issues), "runtime_safety_issues": crossingMappingKeys(c.integrity), "observation_gaps": crossingMappingKeys(gaps), "unexercised": []string{"enabled-choice-completeness", "production-backend", crossingTextIndependentReproduction}, "input_class": o.InputClass, crossingTextCut: o.Cut, "entry_point": o.EntryPoint, "runtime_binding": o.Binding, "final_sink_enforced": o.FinalSink, "configuration": map[string]any{}, "snapshot_revisions": []int64{o.Before.Revision, o.After.Revision}, "backend_calls": o.BackendCalls, "events": c.events, "visible_events": visible, crossingTextStates: c.states, "crossing_rows_added": len(crossingMappingHistory(o.After.Snapshot, "participant_crossing_history", participant)) - len(crossingMappingHistory(o.Before.Snapshot, "participant_crossing_history", participant)), "operation_records_added": c.added, "operation_outcomes": c.outcomes, "observed_error": observedError, crossingTextEquivalenceResult: crossingTextNotEstablished, crossingTextRuntimeRealization: crossingTextNotEstablished, "backend_conformance": crossingTextNotEstablished}
}

func crossingMappingKeys(values map[string]bool) []string {
	out := make([]string, 0, len(values))
	for key := range values {
		out = append(out, key)
	}
	slices.Sort(out)
	return out
}

func crossingRetainedDenialOwner(o crossingMappingObservation, detail map[string]any, participant string) bool {
	owners := map[string]bool{}
	for _, event := range o.AuditBefore {
		details := crossingMappingObject(event["Details"])
		id := details["crossing_decision_id"]
		if id == nil {
			id = details["decision_id"]
		}
		operation, _ := event["OperationID"].(string)
		if id == detail["decision_id"] {
			if _, ok := o.RecordsBefore[operation]; ok {
				owners[operation] = true
			}
		}
	}
	if len(owners) != 1 {
		return false
	}
	for id := range owners {
		record := o.RecordsBefore[id]
		if crossingMappingObject(record[researchStatusField])["state"] != researchFailed || !crossingMappingEqual(record["result_history_heads"], crossingMappingHeads(o.Before.Snapshot, participant)) {
			return false
		}
	}
	return true
}
