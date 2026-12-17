package main

func multiAbstractInitial() multiState {
	return multiState{Phase: termIdle, Cut: "p0", Decision: termNone}
}

func multiAbstractRecord(s multiState, effect bool) (multiState, error) {
	if s.Slot != s.Count || s.Count >= 2 {
		return multiState{}, invalid("invalid fresh identity")
	}
	head := s.Head
	policy := s.Cut
	if s.Decision == termUnresolved {
		policy = ""
	} else {
		head++
	}
	s.Ledger[s.Count] = ledgerEntry{s.Input, s.Body, policy, s.Head, head, s.Decision}
	s.Count++
	s.Head = head
	if effect {
		s.Effects++
	}
	s.Phase = termResponding
	return s, nil
}

// The abstract multi authority uses the declared policy table and ledger rules.
// It has no dependency on concrete preparation, gating, or commit stages.
func multiAbstractNext(s multiState) ([]transition[multiState], error) {
	if s.Phase == termIdle {
		return multiAbstractEnvironment(s)
	}
	if !s.HasIntent || s.Slot < 0 || s.Slot > 1 {
		return nil, invalid("invalid abstract intent")
	}
	switch s.Phase {
	case termOffered:
		return multiAbstractOffered(s)
	case termDecided:
		return multiAbstractDecided(s)
	case termDelivering:
		return multiAbstractDelivering(s)
	case termResponding:
		return multiAbstractResponding(s)
	default:
		return nil, invalid("invalid abstract multi-operation phase")
	}
}

func multiAbstractEnvironment(s multiState) ([]transition[multiState], error) {
	inputs := []string{termPlain, termTransform, termDeclassify, termUnsupported, termForbidden, termUnresolved}

	arcs := []transition[multiState]{{termRuntimeRestart, s}}
	if s.Cut == "p0" {
		t := s
		t.Cut = "p1"
		arcs = append(arcs, transition[multiState]{termPolicyCutAdvance, t})
	}
	if s.Count < 2 {
		for _, item := range inputs {
			t := s
			t.Phase = termOffered
			t.HasIntent = true
			t.Slot = s.Count
			t.Input = item
			t.Body = termOriginal
			t.Mode = termFresh
			arcs = append(arcs, transition[multiState]{"crossing.request.fresh." + string("ab"[s.Count]), t})
		}
	}
	for slot := range s.Count {
		status := "completed"
		switch s.Ledger[slot].Outcome {
		case termDeny, termUnsupported, termUnresolved:
			status = termFailed
		}
		arcs = append(arcs, transition[multiState]{"crossing.status." + status + "." + string("ab"[slot]), s})
		for _, item := range inputs {
			for _, body := range []string{termOriginal, termChanged} {
				t := s
				t.Phase = termOffered
				t.HasIntent = true
				t.Slot = slot
				t.Input = item
				t.Body = body
				t.Mode = termRetry
				arcs = append(arcs, transition[multiState]{"crossing.request.retry." + string("ab"[slot]), t})
			}
		}
	}
	return arcs, nil
}

func multiAbstractOffered(s multiState) ([]transition[multiState], error) {
	key := string("ab"[s.Slot])
	if s.Mode == termRetry {
		r := s.Ledger[s.Slot]
		exact := s.Input == r.Input && s.Body == r.Body
		policy := r.Policy == "" || r.Policy == s.Cut
		history := s.Head == r.Before || s.Head == r.After
		t := s
		t.Phase = termIdle
		t.HasIntent = false
		t.Slot = 0
		t.Input = ""
		t.Body = ""
		t.Mode = ""
		if !exact || !policy || !history {
			return multiStep("crossing.replay.reject."+key, t)
		}
		known := t
		known.Known |= 1 << s.Slot
		return []transition[multiState]{{termCrossingResult + r.Outcome + "." + key, known}, {termCrossingOutcomeUnknown + key, t}, {termRuntimeRestart, t}}, nil
	}
	policy := map[string]map[string]string{"p0": {termPlain: termPermit, termTransform: termTransform, termDeclassify: termDeny, termUnsupported: termUnsupported, termForbidden: termDeny, termUnresolved: termUnresolved}, "p1": {termPlain: termPermit, termTransform: termTransform, termDeclassify: termDeclassify, termUnsupported: termUnsupported, termForbidden: termDeny, termUnresolved: termUnresolved}}
	s.Decision = policy[s.Cut][s.Input]
	switch s.Decision {
	case termDeny, termUnsupported, termUnresolved:
		t, err := multiAbstractRecord(s, false)
		if err != nil {
			return nil, err
		}
		return multiStep(termCrossingDecision+s.Decision+"."+key, t)
	}
	s.Phase = termDecided
	if s.Decision == termPermit {
		s.Phase = termDelivering
	}
	return multiStep("crossing.decision.permit."+key, s)
}

func multiAbstractDecided(s multiState) ([]transition[multiState], error) {
	key := string("ab"[s.Slot])
	s.Phase = termDelivering
	return multiStep(termCrossing+s.Decision+"."+key, s)
}

func multiAbstractDelivering(s multiState) ([]transition[multiState], error) {
	key := string("ab"[s.Slot])
	t, err := multiAbstractRecord(s, true)
	if err != nil {
		return nil, err
	}
	return multiStep("crossing.delivery."+key, t)
}

func multiAbstractResponding(s multiState) ([]transition[multiState], error) {
	key := string("ab"[s.Slot])
	outcome := s.Decision
	s.Phase = termIdle
	s.HasIntent = false
	s.Slot = 0
	s.Input = ""
	s.Body = ""
	s.Mode = ""
	s.Decision = termNone
	known := s
	known.Known |= 1 << int(key[0]-'a')
	return []transition[multiState]{{termCrossingResult + outcome + "." + key, known}, {termCrossingOutcomeUnknown + key, s}, {termRuntimeRestart, s}}, nil
}
