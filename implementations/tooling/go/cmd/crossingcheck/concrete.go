package main

func concreteInitial() singleState {
	return singleState{Phase: termIdle, Cut: "p0", Gate: termUnresolved, Capability: termUnresolved, Decision: termNone, Delivery: termNone, Head: "h0"}
}

// concreteNext derives the API-423/RUN-319 kernel from validation, policy,
// capability, preparation and atomic commit. It never calls abstract rules.
func concreteNext(s singleState) ([]transition[singleState], error) {
	switch s.Phase {
	case termIdle, termTerminal:
		return concreteIdle(s)
	case termValidating:
		return concreteValidating(s)
	case termResolvingCut:
		return concreteResolvingCut(s)
	case termResolvingCapability:
		return concreteResolvingCapability(s)
	case termGating:
		return concreteGating(s)
	case termPreparingRecord:
		return concretePreparingRecord(s)
	case termCommitting:
		return concreteCommitting(s)
	case termDeliveryPending:
		return concreteDeliveryPending(s)
	default:
		return nil, invalid("invalid concrete phase")
	}
}

func concreteIdle(s singleState) ([]transition[singleState], error) {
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
	for _, item := range inputs {
		t := concreteInitial()
		t.Phase = termValidating
		t.Cut = s.Cut
		t.Head = s.Head
		t.HasLast = s.HasLast
		t.Last = s.Last
		t.HasIntent = true
		t.Input = item
		t.IntentCut = s.Cut
		t.Replay = termFresh
		if s.HasLast {
			t.IntentCut = s.Last[1]
			t.Replay = "same-cut"
			if s.Cut != s.Last[1] {
				t.Replay = termLaterCut
			}
		}
		arcs = append(arcs, transition[singleState]{termCrossingRequest, t})
	}
	return arcs, nil
}

func concreteValidating(s singleState) ([]transition[singleState], error) {
	s.Phase = termResolvingCut
	return singleStep(termInternalValidate, s)
}

func concreteResolvingCut(s singleState) ([]transition[singleState], error) {
	if s.IntentCut != s.Cut {
		s.Phase = termTerminal
		s.Decision = s.Last[2]
		s.Delivery = termDelivered
		if s.Decision == termDeny || s.Decision == termUnsupported {
			s.Delivery = termWithheld
		}
		return singleStep(termCrossingReplayReject, s)
	}
	s.Phase = termResolvingCapability
	return singleStep(termInternalResolvePolicyCut, s)
}

func concreteResolvingCapability(s singleState) ([]transition[singleState], error) {
	s.Capability = termSupported
	if s.Input == termUnsupported {
		s.Capability = termUnsupported
	}
	s.Gate = termPermit
	if s.Input == termForbidden || s.Input == termDeclassify && s.Cut == "p0" {
		s.Gate = termDeny
	}
	s.Phase = termGating
	return singleStep(termInternalResolveCapability, s)
}

func concreteGating(s singleState) ([]transition[singleState], error) {
	switch {
	case s.Gate == termDeny:
		s.Decision = termDeny
	case s.Capability != termSupported:
		s.Decision = termUnsupported
	case s.Input == termTransform || s.Input == termDeclassify:
		s.Decision = s.Input
	default:
		s.Decision = termPermit
	}
	label := termCrossingDecisionPermit
	s.Phase = termPreparingRecord
	s.Delivery = termNone
	switch s.Decision {
	case termDeny, termUnsupported:
		label = termCrossingDecision + s.Decision
		s.Delivery = termWithheld
		if s.HasLast {
			s.Phase = termTerminal
		}
	case termPermit:
		s.Delivery = termPending
	}
	return singleStep(label, s)
}

func concretePreparingRecord(s singleState) ([]transition[singleState], error) {
	if (s.Decision == termTransform || s.Decision == termDeclassify) && s.Delivery == termNone {
		s.Delivery = termPending
		return singleStep(termCrossing+s.Decision, s)
	}
	s.Phase = termCommitting
	return singleStep(termInternalPrepareRecord, s)
}

func concreteCommitting(s singleState) ([]transition[singleState], error) {
	if !s.HasLast {
		s.HasLast = true
		s.Head = "h1"
		s.Last = [3]string{termRequest0, s.Cut, s.Decision}
		if s.Decision == termDeny || s.Decision == termUnsupported {
			s.Phase = termTerminal
		}
		return singleStep(termInternalAtomicCommit, s)
	}
	s.Phase = termDeliveryPending
	return singleStep(termCrossingDelivery, s)
}

func concreteDeliveryPending(s singleState) ([]transition[singleState], error) {
	s.Phase = termTerminal
	s.Delivery = termDelivered
	return singleStep(termCrossingObservation, s)
}
