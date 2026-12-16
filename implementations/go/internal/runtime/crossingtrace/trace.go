// Package crossingtrace records bounded synthetic crossing observations.
// Only runtime-owned code can install this request-scoped evidence apparatus.
package crossingtrace

import (
	"context"
	"slices"
	"strings"
	"sync"
)

// Event contains only allowlisted phase and cut metadata. Ordinal and Call
// are assigned by the recorder, independent of values supplied by the caller.
type Event struct {
	Ordinal  uint64
	Call     uint64
	Phase    string
	Cut      string
	Revision int64
	Decision string
}

// Recorder owns a bounded event buffer. Its zero value accepts no events.
// Callers must settle their runtime's work before obtaining final evidence.
type Recorder struct {
	mu      sync.Mutex
	events  []Event
	bytes   int
	next    uint64
	invalid bool
	sealed  bool
	active  bool
}

type contextKey struct{}
type call struct {
	recorder *Recorder
	number   uint64
}

// Start installs a private observation session on a synthetic request context.
func Start(ctx context.Context) (context.Context, *Recorder) {
	recorder := &Recorder{active: true}
	return context.WithValue(ctx, contextKey{}, call{recorder: recorder}), recorder
}

// Begin assigns a distinct call number within the current observation session.
func Begin(ctx context.Context) context.Context {
	current, ok := ctx.Value(contextKey{}).(call)
	if !ok {
		return ctx
	}
	r := current.recorder
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sealed || !r.active {
		r.invalid = true
		return ctx
	}
	r.next++
	return context.WithValue(ctx, contextKey{}, call{recorder: r, number: r.next})
}

// Record appends a value-only observation. Failed collection never changes
// authorization, store contents, or a runtime result.
func Record(ctx context.Context, event Event) {
	current, ok := ctx.Value(contextKey{}).(call)
	if !ok {
		return
	}
	r := current.recorder
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.invalid {
		return
	}
	size := 72 + len(event.Phase) + len(event.Cut) + len(event.Decision)
	if !r.active || r.sealed || current.number == 0 || !valid(event) || len(r.events) >= 4096 || size > (1<<20)-r.bytes {
		r.invalid = true
		return
	}
	event.Ordinal = uint64(len(r.events))
	event.Call = current.number
	event.Cut = strings.Clone(event.Cut)
	event.Phase = strings.Clone(event.Phase)
	event.Decision = strings.Clone(event.Decision)
	r.events = append(r.events, event)
	r.bytes += size
}

// Finish seals the recorder and returns detached events and completeness.
// Any subsequent attempted record invalidates later completeness checks.
func (r *Recorder) Finish() ([]Event, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sealed = true
	return slices.Clone(r.events), r.active && !r.invalid
}

func valid(event Event) bool {
	if event.Revision < 0 || len(event.Cut) > 512 {
		return false
	}
	for i := range len(event.Cut) {
		if event.Cut[i] < 33 || event.Cut[i] > 126 {
			return false
		}
	}
	switch event.Decision {
	case "", "none", "permit", "deny", "transform", "declassify", "unsupported", "unresolved":
	default:
		return false
	}
	switch event.Phase {
	case "crossing.request", "internal.validate", "internal.resolve-policy-cut", "internal.resolve-capability", "internal.prepare-record", "internal.atomic-commit", "crossing.decision.permit", "crossing.decision.deny", "crossing.decision.unsupported", "crossing.decision.unresolved", "crossing.transform", "crossing.declassify", "crossing.delivery", "crossing.observation", "crossing.replay.reject", "policy.cut.advance", "runtime.state-cut.changed":
		return true
	default:
		return false
	}
}

// Enabled reports whether this context carries the private observation apparatus.
// It performs no store access and does not expose the recorder or its key.
func Enabled(ctx context.Context) bool {
	current, ok := ctx.Value(contextKey{}).(call)
	return ok && current.recorder != nil
}

// Invalidate marks the observation incomplete without changing runtime behavior.
func Invalidate(ctx context.Context) {
	current, ok := ctx.Value(contextKey{}).(call)
	if !ok || current.recorder == nil {
		return
	}
	current.recorder.mu.Lock()
	defer current.recorder.mu.Unlock()
	current.recorder.invalid = true
}
