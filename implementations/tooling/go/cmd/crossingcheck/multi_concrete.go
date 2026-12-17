package main

func multiConcreteInitial() multiState {
	return multiState{Phase: termIdle, Cut: "p0", Decision: termNone, Gate: termUnresolved, Capability: termUnresolved}
}

func multiConcreteReset(s multiState) multiState {
	s.Phase = termIdle
	s.HasIntent = false
	s.Slot = 0
	s.Input = ""
	s.Body = ""
	s.Mode = ""
	s.Decision = termNone
	s.Gate = termUnresolved
	s.Capability = termUnresolved
	s.Changed = false
	return s
}

// The concrete multi authority derives candidate resolution and store claim
// matching independently. A retry never prepares a second logical result.
func multiConcreteNext(s multiState) ([]transition[multiState], error) {
	if s.Phase == termIdle {
		return multiConcreteEnvironment(s)
	}
	if !s.HasIntent || s.Slot < 0 || s.Slot > 1 {
		return nil, invalid("invalid concrete intent")
	}
	switch s.Phase {
	case termValidating:
		return multiConcreteValidating(s)
	case termResolvingCut:
		return multiConcreteResolvingCut(s)
	case termResolvingCapability:
		return multiConcreteResolvingCapability(s)
	case termGating:
		return multiConcreteGating(s)
	case termPreparingRecord:
		return multiConcretePreparingRecord(s)
	case termCommitting:
		return multiConcreteCommitting(s)
	case termDelivering:
		return multiConcreteDelivering(s)
	case termResponding:
		return multiConcreteResponding(s)
	default:
		return nil, invalid("invalid concrete multi-operation phase")
	}
}

func multiConcreteEnvironment(s multiState) ([]transition[multiState], error) {
	arcs := []transition[multiState]{{termRuntimeRestart, s}}
	if s.Cut == "p0" {
		t := s
		t.Cut = "p1"
		arcs = append(arcs, transition[multiState]{termPolicyCutAdvance, t})
	}
	end := s.Count
	if end < 2 {
		end++
	}
	for pos := range end {
		fresh := pos == s.Count
		key := string("ab"[pos])
		mode := termRetry
		bodies := []string{termOriginal, termChanged}
		if fresh {
			mode = termFresh
			bodies = bodies[:1]
		} else {
			status := "completed"
			switch s.Ledger[pos].Outcome {
			case termDeny, termUnsupported, termUnresolved:
				status = termFailed
			}
			arcs = append(arcs, transition[multiState]{"crossing.status." + status + "." + key, s})
		}
		for _, item := range []string{termPlain, termTransform, termDeclassify, termUnsupported, termForbidden, termUnresolved} {
			for _, body := range bodies {
				t := multiConcreteReset(s)
				t.Phase = termValidating
				t.HasIntent = true
				t.Slot = pos
				t.Input = item
				t.Body = body
				t.Mode = mode
				arcs = append(arcs, transition[multiState]{"crossing.request." + mode + "." + key, t})
			}
		}
	}
	return arcs, nil
}

func multiConcreteValidating(s multiState) ([]transition[multiState], error) {
	s.Phase = termResolvingCut
	return multiStep(termInternalValidate, s)
}

func multiConcreteResolvingCut(s multiState) ([]transition[multiState], error) {
	s.Phase = termResolvingCapability
	if s.Input == termUnresolved {
		s.Phase = termGating
	}
	return multiStep(termInternalResolvePolicyCut, s)
}

func multiConcreteResolvingCapability(s multiState) ([]transition[multiState], error) {
	s.Capability = termSupported
	if s.Input == termUnsupported {
		s.Capability = termUnsupported
	}
	s.Gate = termPermit
	if s.Input == termForbidden || s.Input == termDeclassify && s.Cut == "p0" {
		s.Gate = termDeny
	}
	s.Phase = termGating
	return multiStep(termInternalResolveCapability, s)
}

func multiConcreteGating(s multiState) ([]transition[multiState], error) {
	key := string("ab"[s.Slot])
	if s.Mode == termRetry {
		r := s.Ledger[s.Slot]
		policy := s.Cut
		if s.Input == termUnresolved {
			policy = ""
		}
		reset := multiConcreteReset(s)
		if s.Input != r.Input || s.Body != r.Body || policy != r.Policy || s.Head != r.Before && s.Head != r.After {
			return multiStep("crossing.replay.reject."+key, reset)
		}
		known := reset
		known.Known |= 1 << s.Slot
		return []transition[multiState]{{termCrossingResult + r.Outcome + "." + key, known}, {termCrossingOutcomeUnknown + key, reset}, {termRuntimeRestart, reset}}, nil
	}
	switch {
	case s.Input == termUnresolved:
		s.Decision = termUnresolved
	case s.Gate == termDeny:
		s.Decision = termDeny
	case s.Capability != termSupported:
		s.Decision = termUnsupported
	case s.Input == termTransform || s.Input == termDeclassify:
		s.Decision = s.Input
	default:
		s.Decision = termPermit
	}
	label := termPermit
	switch s.Decision {
	case termDeny, termUnsupported, termUnresolved:
		label = s.Decision
	}
	s.Phase = termPreparingRecord
	return multiStep(termCrossingDecision+label+"."+key, s)
}

func multiConcretePreparingRecord(s multiState) ([]transition[multiState], error) {
	key := string("ab"[s.Slot])
	if (s.Decision == termTransform || s.Decision == termDeclassify) && !s.Changed {
		s.Changed = true
		return multiStep(termCrossing+s.Decision+"."+key, s)
	}
	s.Phase = termCommitting
	return multiStep(termInternalPrepareRecord, s)
}

func multiConcreteCommitting(s multiState) ([]transition[multiState], error) {
	if s.Slot != s.Count || s.Mode != termFresh || s.Count >= 2 {
		return nil, invalid("invalid concrete fresh claim")
	}
	head := s.Head
	policy := s.Cut
	if s.Input == termUnresolved {
		policy = ""
	} else {
		head++
	}
	s.Ledger[s.Count] = ledgerEntry{s.Input, s.Body, policy, s.Head, head, s.Decision}
	s.Count++
	s.Head = head
	s.Phase = termDelivering
	switch s.Decision {
	case termDeny, termUnsupported, termUnresolved:
		s.Phase = termResponding
	}
	return multiStep(termInternalAtomicCommit, s)
}

func multiConcreteDelivering(s multiState) ([]transition[multiState], error) {
	key := string("ab"[s.Slot])
	s.Effects++
	s.Phase = termResponding
	return multiStep("crossing.delivery."+key, s)
}

func multiConcreteResponding(s multiState) ([]transition[multiState], error) {
	key := string("ab"[s.Slot])
	reset := multiConcreteReset(s)
	known := reset
	known.Known |= 1 << s.Slot
	return []transition[multiState]{{termCrossingResult + s.Decision + "." + key, known}, {termCrossingOutcomeUnknown + key, reset}, {termRuntimeRestart, reset}}, nil
}
