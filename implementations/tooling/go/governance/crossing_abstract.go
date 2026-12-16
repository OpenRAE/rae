package governance

import "errors"

// crossingAbstract derives the single-operation SEM-230 rules independently
// from the gate/prepare/commit kernel. It contains no silent transitions.
func crossingAbstract(s crossingState) ([]crossingStep, error) {
	const (
		modelTextOffered = "offered"
	)

	const (
		modelTextDecided         = "decided"
		modelTextDeliveryPending = "delivery-pending"
		modelTextIdle            = "idle"
		modelTextTerminal        = "terminal"
	)
	switch s.phase {
	case modelTextIdle, modelTextTerminal:
		return crossingAbstractPhaseIdle(s)
	case modelTextOffered:
		return crossingAbstractPhaseOffered(s)
	case modelTextDecided:
		return crossingAbstractPhaseDecided(s)
	case modelTextDeliveryPending:
		return crossingAbstractPhaseDeliveryPending(s)

	default:
		return nil, errors.New("invalid abstract phase")
	}
}

// crossingMultiAbstract derives the bounded ledger semantics from SEM-230.
// It does not use concrete retry, gate, preparation, or commit decisions.
func crossingMultiAbstract(s crossingState) ([]crossingStep, error) {
	const (
		modelTextOffered = "offered"
	)

	const (
		modelTextDecided    = "decided"
		modelTextDelivering = "delivering"
		modelTextIdle       = "idle"
		modelTextResponding = "responding"
	)

	if s.phase == modelTextIdle {
		return crossingMultiAbstractIdle(s)
	}

	slot := s.intent.slot
	if slot < 0 || slot >= 2 {
		return nil, errors.New("invalid abstract identity")
	}
	key := string("ab"[slot])
	switch s.phase {
	case modelTextOffered:
		return crossingMultiAbstractPhaseOffered(s, slot, key)
	case modelTextDecided:
		return crossingMultiAbstractPhaseDecided(s, key)
	case modelTextDelivering:
		return crossingMultiAbstractPhaseDelivering(s, key)
	case modelTextResponding:
		return crossingMultiAbstractPhaseResponding(s, slot)

	default:
		return nil, errors.New("invalid abstract multi phase")
	}
}
func crossingAbstractPhaseIdle(s crossingState) ([]crossingStep, error) {
	const (
		modelTextOffered = "offered"
	)

	const (
		modelTextCrossingRequest = "crossing.request"
		modelTextFresh           = "fresh"
		modelTextLaterCut        = "later-cut"
		modelTextNone            = "none"
		modelTextSameCut         = "same-cut"
		modelTextUnresolved      = "unresolved"
	)

	out := []crossingStep{}
	add := func(label string, target crossingState) { out = append(out, crossingStep{label, target}) }

	if s.cut == "p0" {
		next := s
		next.cut = "p1"
		add("policy.cut.advance", next)
	}
	if s.count == 0 {
		for _, item := range crossingInputs {
			next := crossingState{phase: modelTextOffered, cut: s.cut, decision: modelTextNone, delivery: modelTextNone, gate: modelTextUnresolved, capability: modelTextUnresolved, hasIntent: true, intent: crossingIntent{item: item, cut: s.cut, mode: modelTextFresh}}
			add(modelTextCrossingRequest, next)
		}
	} else {
		next := crossingState{phase: modelTextOffered, cut: s.cut, decision: modelTextNone, delivery: modelTextNone, gate: modelTextUnresolved, capability: modelTextUnresolved, hasIntent: true, count: s.count, ledger: s.ledger}
		mode := modelTextLaterCut
		if s.ledger[0].policy == s.cut {
			mode = modelTextSameCut
		}
		next.intent = crossingIntent{item: s.intent.item, cut: s.ledger[0].policy, mode: mode}
		add(modelTextCrossingRequest, next)
	}
	return out, nil
}
func crossingAbstractPhaseOffered(s crossingState) ([]crossingStep, error) {
	const (
		modelTextUnsupported = "unsupported"
	)

	const (
		modelTextCrossingDecisionPermit = "crossing.decision.permit"
		modelTextDecided                = "decided"
		modelTextDelivered              = "delivered"
		modelTextDeny                   = "deny"
		modelTextLaterCut               = "later-cut"
		modelTextNone                   = "none"
		modelTextPending                = "pending"
		modelTextPermit                 = "permit"
		modelTextTerminal               = "terminal"
		modelTextWithheld               = "withheld"
	)

	out := []crossingStep{}
	add := func(label string, target crossingState) { out = append(out, crossingStep{label, target}) }

	if s.intent.mode == modelTextLaterCut {
		s.decision = s.ledger[0].outcome
		s.delivery = modelTextDelivered
		if s.decision == modelTextDeny || s.decision == modelTextUnsupported {
			s.delivery = modelTextWithheld
		}
		s.phase = modelTextTerminal
		add("crossing.replay.reject", s)
		return out, nil
	}
	decision, err := crossingAbstractInputDecision(s)
	if err != nil {
		return nil, err
	}

	s.decision = decision
	if decision == modelTextDeny || decision == modelTextUnsupported {
		s.phase = modelTextTerminal
		s.delivery = modelTextWithheld
		if s.count == 0 {
			s.count = 1
			s.ledger[0] = crossingEntry{policy: s.cut, outcome: decision}
		}
		add("crossing.decision."+decision, s)
	} else {
		s.phase = modelTextDecided
		if decision == modelTextPermit {
			s.delivery = modelTextPending
		} else {
			s.delivery = modelTextNone
		}
		add(modelTextCrossingDecisionPermit, s)
	}
	return out, nil
}
func crossingAbstractPhaseDecided(s crossingState) ([]crossingStep, error) {
	const (
		modelTextCrossingDelivery = "crossing.delivery"
		modelTextDeliveryPending  = "delivery-pending"
		modelTextNone             = "none"
		modelTextPending          = "pending"
	)

	out := []crossingStep{}
	add := func(label string, target crossingState) { out = append(out, crossingStep{label, target}) }

	if s.delivery == modelTextNone {
		s.delivery = modelTextPending
		add("crossing."+s.decision, s)
	} else {
		s.phase = modelTextDeliveryPending
		add(modelTextCrossingDelivery, s)
	}
	return out, nil
}
func crossingAbstractPhaseDeliveryPending(s crossingState) ([]crossingStep, error) {
	const (
		modelTextCrossingObservation = "crossing.observation"
		modelTextDelivered           = "delivered"
		modelTextTerminal            = "terminal"
	)

	out := []crossingStep{}
	add := func(label string, target crossingState) { out = append(out, crossingStep{label, target}) }

	s.phase = modelTextTerminal
	s.delivery = modelTextDelivered
	if s.count == 0 {
		s.count = 1
		s.ledger[0] = crossingEntry{policy: s.cut, outcome: s.decision}
	}
	add(modelTextCrossingObservation, s)
	return out, nil
}
func crossingMultiAbstractReset(s crossingState) crossingState {
	const (
		modelTextIdle = "idle"
		modelTextNone = "none"
	)

	s.phase = modelTextIdle
	s.intent = crossingIntent{}
	s.hasIntent = false
	s.decision = modelTextNone
	return s
}
func crossingMultiAbstractRespond(s crossingState, slot int, outcome string) []crossingStep {
	const (
		modelTextRuntimeRestart = "runtime.restart"
	)

	out := []crossingStep{}

	idle := crossingMultiAbstractReset(s)
	known := idle
	known.known |= 1 << slot
	key := string("ab"[slot])
	out = append(out, crossingStep{"crossing.result." + outcome + "." + key, known})
	out = append(out, crossingStep{"crossing.outcome.unknown." + key, idle})
	out = append(out, crossingStep{modelTextRuntimeRestart, idle})
	return out
}

func crossingMultiAbstractRecord(s crossingState, effect bool) (crossingState, error) {
	const (
		modelTextResponding = "responding"
		modelTextUnresolved = "unresolved"
	)

	if s.intent.slot != s.count || s.count >= 2 {
		return s, errors.New("invalid abstract fresh identity")
	}
	after := s.head
	policy := ""
	if s.decision != modelTextUnresolved {
		after++
		policy = s.cut
	}
	s.ledger[s.count] = crossingEntry{s.intent.item, s.intent.body, policy, s.decision, s.head, after}
	s.count++
	s.head = after
	if effect {
		s.effects++
	}
	s.phase = modelTextResponding
	return s, nil
}
func crossingMultiAbstractIdle(s crossingState) ([]crossingStep, error) {
	const (
		modelTextOffered        = "offered"
		modelTextRuntimeRestart = "runtime.restart"
		modelTextUnsupported    = "unsupported"
	)

	const (
		modelTextChanged    = "changed"
		modelTextCompleted  = "completed"
		modelTextDeny       = "deny"
		modelTextFailed     = "failed"
		modelTextFresh      = "fresh"
		modelTextOriginal   = "original"
		modelTextRetry      = "retry"
		modelTextUnresolved = "unresolved"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	add(modelTextRuntimeRestart, s)
	if s.cut == "p0" {
		next := s
		next.cut = "p1"
		add("policy.cut.advance", next)
	}
	if s.count < 2 {
		for _, item := range crossingMultiInputs {
			next := s
			next.phase = modelTextOffered
			next.hasIntent = true
			next.intent = crossingIntent{slot: s.count, item: item, body: modelTextOriginal, mode: modelTextFresh}
			add("crossing.request.fresh."+string("ab"[s.count]), next)
		}
	}
	for slot, entry := range s.ledger[:s.count] {
		status := modelTextCompleted
		if entry.outcome == modelTextDeny || entry.outcome == modelTextUnsupported || entry.outcome == modelTextUnresolved {
			status = modelTextFailed
		}
		key := string("ab"[slot])
		add("crossing.status."+status+"."+key, s)
		for _, item := range crossingMultiInputs {
			for _, body := range []string{modelTextOriginal, modelTextChanged} {
				next := s
				next.phase = modelTextOffered
				next.hasIntent = true
				next.intent = crossingIntent{slot: slot, item: item, body: body, mode: modelTextRetry}
				add("crossing.request.retry."+key, next)
			}
		}
	}
	return out, nil
}
func crossingMultiAbstractPhaseOffered(s crossingState, slot int, key string) ([]crossingStep, error) {
	const (
		modelTextUnsupported = "unsupported"
	)

	const (
		modelTextDecided    = "decided"
		modelTextDelivering = "delivering"
		modelTextDeny       = "deny"
		modelTextPermit     = "permit"
		modelTextRetry      = "retry"
		modelTextUnresolved = "unresolved"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	if s.intent.mode == modelTextRetry {
		return crossingMultiAbstractRetry(s, slot, key)
	}
	decision, err := crossingMultiAbstractInputDecision(s)
	if err != nil {
		return nil, err
	}
	s.decision = decision

	if s.decision == modelTextDeny || s.decision == modelTextUnsupported || s.decision == modelTextUnresolved {
		next, err := crossingMultiAbstractRecord(s, false)
		if err != nil {
			return nil, err
		}
		add("crossing.decision."+s.decision+"."+key, next)
	} else {
		s.phase = modelTextDecided
		if s.decision == modelTextPermit {
			s.phase = modelTextDelivering
		}
		add("crossing.decision.permit."+key, s)
	}
	return out, nil
}
func crossingMultiAbstractPhaseDecided(s crossingState, key string) ([]crossingStep, error) {
	const (
		modelTextDelivering = "delivering"
	)

	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	s.phase = modelTextDelivering
	add("crossing."+s.decision+"."+key, s)
	return out, nil
}
func crossingMultiAbstractPhaseDelivering(s crossingState, key string) ([]crossingStep, error) {
	out := []crossingStep{}
	add := func(label string, next crossingState) { out = append(out, crossingStep{label, next}) }

	next, err := crossingMultiAbstractRecord(s, true)
	if err != nil {
		return nil, err
	}
	add("crossing.delivery."+key, next)
	return out, nil
}
func crossingMultiAbstractPhaseResponding(s crossingState, slot int) ([]crossingStep, error) {
	out := []crossingStep{}
	out = append(out, crossingMultiAbstractRespond(s, slot, s.decision)...)
	return out, nil
}

func crossingAbstractInputDecision(s crossingState) (string, error) {
	const (
		plain       = "plain"
		permit      = "permit"
		transform   = "transform"
		declassify  = "declassify"
		deny        = "deny"
		unsupported = "unsupported"
		forbidden   = "forbidden"
	)
	if s.count > 0 {
		return s.ledger[0].outcome, nil
	}
	switch s.intent.item {
	case plain:
		return permit, nil
	case transform:
		return transform, nil
	case declassify:
		if s.cut == "p1" {
			return declassify, nil
		}
		return deny, nil
	case unsupported:
		return unsupported, nil
	case forbidden:
		return deny, nil
	default:
		return "", errors.New("invalid abstract input")
	}
}

func crossingMultiAbstractInputDecision(s crossingState) (string, error) {
	const (
		plain       = "plain"
		permit      = "permit"
		transform   = "transform"
		declassify  = "declassify"
		deny        = "deny"
		unsupported = "unsupported"
		forbidden   = "forbidden"
		unresolved  = "unresolved"
	)
	switch s.intent.item {
	case plain:
		return permit, nil
	case transform:
		return transform, nil
	case declassify:
		if s.cut == "p1" {
			return declassify, nil
		}
		return deny, nil
	case unsupported:
		return unsupported, nil
	case forbidden:
		return deny, nil
	case unresolved:
		return unresolved, nil
	default:
		return "", errors.New("invalid abstract multi input")
	}
}

func crossingMultiAbstractRetry(s crossingState, slot int, key string) ([]crossingStep, error) {
	entry := s.ledger[slot]
	if s.intent.item != entry.item || s.intent.body != entry.body || (entry.policy != "" && entry.policy != s.cut) || (s.head != entry.before && s.head != entry.after) {
		return []crossingStep{{"crossing.replay.reject." + key, crossingMultiAbstractReset(s)}}, nil
	}
	return crossingMultiAbstractRespond(s, slot, entry.outcome), nil
}
