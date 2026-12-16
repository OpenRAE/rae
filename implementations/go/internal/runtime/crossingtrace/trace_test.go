package crossingtrace

import (
	"context"
	"strings"
	"sync"
	"testing"
)

func TestCrossingTraceIsolatesRequestsAndAssignsCallCoordinates(t *testing.T) {
	root, recorder := Start(t.Context())
	first, second := Begin(root), Begin(root)
	Record(context.Background(), Event{Phase: "crossing.request"})
	Record(first, Event{Ordinal: 99, Call: 99, Phase: "crossing.request"})
	Record(second, Event{Phase: "crossing.request"})
	Record(first, Event{Phase: "internal.validate"})
	events, complete := recorder.Finish()
	if !complete || len(events) != 3 || events[0].Ordinal != 0 || events[1].Ordinal != 1 || events[2].Ordinal != 2 || events[0].Call != 1 || events[1].Call != 2 || events[2].Call != 1 {
		t.Fatalf("invalid request correlation: %+v, %v", events, complete)
	}
	events[0].Phase = "changed"
	again, ok := recorder.Finish()
	if !ok || again[0].Phase != "crossing.request" {
		t.Fatal("reader changed retained trace")
	}
	Record(first, Event{Phase: "crossing.delivery"})
	_, ok = recorder.Finish()
	if ok {
		t.Fatal("late event retained a complete verdict")
	}
}

func TestCrossingTraceRefusesIncompleteAndUnsafeEvents(t *testing.T) {
	cases := []struct {
		name  string
		event Event
		begin bool
	}{
		{"missing call", Event{Phase: "crossing.request"}, false},
		{"unknown phase", Event{Phase: "secret request text"}, true},
		{"unknown decision", Event{Phase: "crossing.request", Decision: "private error"}, true},
		{"negative revision", Event{Phase: "crossing.request", Revision: -1}, true},
		{"long cut", Event{Phase: "crossing.request", Cut: strings.Repeat("a", 513)}, true},
		{"nonascii cut", Event{Phase: "crossing.request", Cut: "policy:é"}, true},
		{"control byte", Event{Phase: "crossing.request", Cut: "policy:\n"}, true},
	}
	for _, row := range cases {
		t.Run(row.name, func(t *testing.T) {
			ctx, recorder := Start(t.Context())
			if row.begin {
				ctx = Begin(ctx)
			}
			Record(ctx, row.event)
			events, ok := recorder.Finish()
			if ok || len(events) != 0 {
				t.Fatal("unsafe or uncorrelated evidence was accepted")
			}
		})
	}
}

func TestCrossingTraceEnforcesCountAndByteBudgets(t *testing.T) {
	for _, row := range []struct {
		name, cut string
		accepted  int
	}{
		{"count", "", 4096},
		{"bytes", strings.Repeat("a", 512), (1 << 20) / (72 + len("crossing.request") + 512)},
	} {
		t.Run(row.name, func(t *testing.T) {
			ctx, r := Start(t.Context())
			ctx = Begin(ctx)
			for range row.accepted {
				Record(ctx, Event{Phase: "crossing.request", Cut: row.cut})
			}
			events, ok := r.Finish()
			if !ok || len(events) != row.accepted {
				t.Fatal("boundary was refused")
			}
			ctx, r = Start(t.Context())
			ctx = Begin(ctx)
			for range row.accepted + 1 {
				Record(ctx, Event{Phase: "crossing.request", Cut: row.cut})
			}
			events, ok = r.Finish()
			if ok || len(events) != row.accepted {
				t.Fatal("overflow admitted or retained an extra event")
			}
		})
	}
}

func TestCrossingTraceConcurrentWritersHaveUniqueOrderedOrdinals(t *testing.T) {
	ctx, r := Start(t.Context())
	var wg sync.WaitGroup
	for range 16 {
		child := Begin(ctx)
		wg.Go(func() {
			for range 64 {
				Record(child, Event{Phase: "internal.validate"})
			}
		})
	}
	wg.Wait()
	events, ok := r.Finish()
	if !ok || len(events) != 1024 {
		t.Fatal("concurrent trace is incomplete")
	}
	calls := map[uint64]int{}
	for i, event := range events {
		if event.Ordinal != uint64(i) {
			t.Fatal("nonlinear append order")
		}
		calls[event.Call]++
	}
	if len(calls) != 16 {
		t.Fatal("calls were mixed")
	}
	for _, n := range calls {
		if n != 64 {
			t.Fatal("missing call events")
		}
	}
}

func TestCrossingTraceCopiesRetainedStrings(t *testing.T) {
	ctx, r := Start(t.Context())
	ctx = Begin(ctx)
	source := strings.Repeat("x", 1<<20)
	Record(ctx, Event{Phase: "crossing.request", Cut: source[:32]})
	events, ok := r.Finish()
	if !ok || len(events) != 1 || events[0].Cut != source[:32] {
		t.Fatal("bounded cut was not retained")
	}
}

func BenchmarkCrossingTrace(b *testing.B) {
	b.Run("disabled", func(b *testing.B) {
		ctx := context.Background()
		b.ReportAllocs()
		for b.Loop() {
			Record(ctx, Event{Phase: "internal.validate"})
		}
	})
	b.Run("enabled", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ctx, r := Start(context.Background())
			ctx = Begin(ctx)
			Record(ctx, Event{Phase: "internal.validate"})
			r.Finish()
		}
	})
}
