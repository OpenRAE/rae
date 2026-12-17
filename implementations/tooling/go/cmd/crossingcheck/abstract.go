package main

func abstractInitial() singleState {
	return singleState{Phase: termIdle, Cut: "p0", Decision: termNone, Delivery: termNone}
}

// abstractNext is derived from the SEM-230 abstract rules. It never uses
// concrete phases, policy helpers, or an abstraction of a concrete state.
func abstractNext(s singleState) ([]transition[singleState], error) {
	switch s.Phase {
	case termIdle, termTerminal:
		return abstractIdle(s)
	case termOffered:
		return abstractOffered(s)
	case termDecided:
		return abstractDecided(s)
	case termDeliveryPending:
		return abstractDeliveryPending(s)
	default:
		return nil, invalid("invalid abstract phase")
	}
}

func abstractIdle(s singleState) ([]transition[singleState], error) {
	arcs := []transition[singleState]{}
	if s.Cut == "p0" {
		t := s
		t.Cut = "p1"
		arcs = append(arcs, transition[singleState]{termPolicyCutAdvance, t})
	}
	inputs := []string{termPlain, termTransform, termDeclassify, termUnsupported, termForbidden}
	if s.HasLast {
		inputs = []string{s.Input}
	}
	for _, input := range inputs {
		t := abstractInitial()
		t.Phase = termOffered
		t.Cut = s.Cut
		t.Input = input
		t.HasIntent = true
		t.IntentCut = s.Cut
		t.Replay = termFresh
		if s.HasLast {
			t.HasLast = true
			t.Last = s.Last
			t.IntentCut = s.Last[1]
			t.Replay = "same-cut"
			if s.Last[1] != s.Cut {
				t.Replay = termLaterCut
			}
		}
		arcs = append(arcs, transition[singleState]{termCrossingRequest, t})
	}
	return arcs, nil
}

func abstractOffered(s singleState) ([]transition[singleState], error) {
	if s.Replay == termLaterCut {
		s.Phase = termTerminal
		s.Decision = s.Last[2]
		s.Delivery = termDelivered
		if s.Decision == termDeny || s.Decision == termUnsupported {
			s.Delivery = termWithheld
		}
		return singleStep(termCrossingReplayReject, s)
	}
	policy := map[string]map[string]string{"p0": {termPlain: termPermit, termTransform: termTransform, termDeclassify: termDeny, termUnsupported: termUnsupported, termForbidden: termDeny}, "p1": {termPlain: termPermit, termTransform: termTransform, termDeclassify: termDeclassify, termUnsupported: termUnsupported, termForbidden: termDeny}}
	s.Decision = policy[s.Cut][s.Input]
	if s.HasLast {
		s.Decision = s.Last[2]
	}
	if s.Decision == termDeny || s.Decision == termUnsupported {
		s.Phase = termTerminal
		s.Delivery = termWithheld
		if !s.HasLast {
			s.HasLast = true
			s.Last = [3]string{termRequest0, s.Cut, s.Decision}
		}
		return singleStep(termCrossingDecision+s.Decision, s)
	}
	s.Phase = termDecided
	s.Delivery = termNone
	if s.Decision == termPermit {
		s.Delivery = termPending
	}
	return singleStep(termCrossingDecisionPermit, s)
}

func abstractDecided(s singleState) ([]transition[singleState], error) {
	if s.Delivery == termNone {
		s.Delivery = termPending
		return singleStep(termCrossing+s.Decision, s)
	}
	s.Phase = termDeliveryPending
	return singleStep(termCrossingDelivery, s)
}

func abstractDeliveryPending(s singleState) ([]transition[singleState], error) {
	s.Phase = termTerminal
	s.Delivery = termDelivered
	if !s.HasLast {
		s.HasLast = true
		s.Last = [3]string{termRequest0, s.Cut, s.Decision}
	}
	return singleStep(termCrossingObservation, s)
}
