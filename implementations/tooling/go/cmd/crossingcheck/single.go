package main

import "context"

// Storage has no policy or successor behavior. Each authority initializes
// and changes its own fields; the codec omits fields absent from that carrier.
type singleState struct {
	Phase, Cut, Input, IntentCut, Replay, Decision, Delivery string
	Gate, Capability, Head                                   string
	Last                                                     [3]string
	HasIntent, HasLast                                       bool
}

func singleStep(label string, target singleState) ([]transition[singleState], error) {
	return []transition[singleState]{{label, target}}, nil
}

func singleModel(ctx context.Context, side string, limit int) (graph[singleState], error) {
	start, next, err := singleAuthority(side)
	if err != nil {
		return graph[singleState]{}, err
	}
	return enumerate(ctx, start, next, func(s singleState) string { return s.Input }, limit)
}

func singleAuthority(side string) (singleState, func(singleState) ([]transition[singleState], error), error) {
	switch side {
	case termAbstract:
		return abstractInitial(), abstractNext, nil
	case termConcrete:
		return concreteInitial(), concreteNext, nil
	default:
		return singleState{}, nil, invalid("unsupported model side")
	}
}

func validateSingle(g graph[singleState], side string) error {
	start, next, err := singleAuthority(side)
	if err != nil {
		return err
	}
	return closure(g, start, next)
}

func singleDocument(s singleState, side string) map[string]any {
	var intent, last any
	if s.HasIntent {
		intent = [4]string{termRequest0, s.Input, s.IntentCut, s.Replay}
	}
	if s.HasLast {
		last = s.Last
	}
	doc := map[string]any{termPhase: s.Phase, termCut: s.Cut, termIntent: intent, termDecision: s.Decision, "delivery": s.Delivery, "last": last}
	if side == termConcrete {
		doc[termGate], doc[termCapability], doc[termHead] = s.Gate, s.Capability, s.Head
	}
	return doc
}

func singleSidecar(g graph[singleState], side string) ([]byte, error) {
	states := make([]map[string]any, 0, len(g.States))
	for _, s := range g.States {
		states = append(states, singleDocument(s, side))
	}
	return encoded(map[string]any{"initial": 0, termStates: states, "semantic_edges": edgeRows(g.Edges)})
}
