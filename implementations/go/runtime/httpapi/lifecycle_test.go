package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

type closeCountingPlane struct {
	control.ControlPlane

	closed atomic.Int32
}

func TestGovernedParticipantReadUsesMutationAdmission(t *testing.T) {
	for _, governed := range []bool{false, true} {
		idle := make(chan struct{})
		close(idle)
		effects := make(chan struct{}, 1)
		effects <- struct{}{}
		state := &handlerState{idle: idle, owner: control.OwnerDescription{ParticipantViewsGoverned: governed, Supervision: control.Supervision{Execution: time.Second}}, lanes: map[string]chan struct{}{"effect": effects, "read": make(chan struct{}, 1)}}
		selectedRoute := route{method: "GET", path: "/participants/p/status", family: "participant", lane: "read", public: true, run: func(routeContext, *http.Request, []byte) (any, string, int, error) {
			return map[string]bool{"ok": true}, "", 200, nil
		}}
		selected := state.executionRoute(selectedRoute)
		response := httptest.NewRecorder()
		state.serveRoute(response, httptest.NewRequestWithContext(t.Context(), "GET", selectedRoute.path, nil), nil, &selected, Principal{})
		want := 200
		if governed {
			want = 503
		}
		if response.Code != want {
			t.Fatalf("governed=%t: status=%d, want %d", governed, response.Code, want)
		}
	}
}

func (p *closeCountingPlane) Close() error { p.closed.Add(1); return nil }

func TestCancelledCallerKeepsCapacityUntilCallbackSettlesAndCloseDrains(t *testing.T) {
	started, release, settled := make(chan struct{}), make(chan struct{}), make(chan struct{})
	plane := &closeCountingPlane{}
	idle := make(chan struct{})
	close(idle)
	state := &handlerState{plane: plane, idle: idle, owner: control.OwnerDescription{Supervision: control.Supervision{Execution: time.Second, Drain: 20 * time.Millisecond}}, lanes: map[string]chan struct{}{"effect": make(chan struct{}, 1), "read": make(chan struct{}, 1)}}
	state.routes = []route{
		{path: "/effect", method: "POST", public: true, lane: "effect", run: func(routeContext, *http.Request, []byte) (any, string, int, error) {
			close(started)
			<-release
			close(settled)
			return map[string]bool{"ok": true}, "", 200, nil
		}},
		{path: "/read", method: "GET", public: true, lane: "read", run: func(routeContext, *http.Request, []byte) (any, string, int, error) {
			return map[string]bool{"ok": true}, "", 200, nil
		}},
	}
	handler := &Handler{state: state}
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		if err := handler.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/effect", nil).WithContext(ctx)
	response := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { handler.ServeHTTP(response, request); close(done) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("callback never started")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancelled caller did not return")
	}
	if response.Body.Len() != 0 {
		t.Fatal("cancelled request committed a response")
	}
	rejected := httptest.NewRecorder()
	handler.ServeHTTP(rejected, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/effect", nil))
	if rejected.Code != 503 || rejected.Header().Get("Retry-After") != "1" {
		t.Fatalf("capacity reused early: %d", rejected.Code)
	}
	read := httptest.NewRecorder()
	handler.ServeHTTP(read, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/read", nil))
	if read.Code != 200 {
		t.Fatalf("effect consumed independent read capacity: %d", read.Code)
	}
	if err := handler.Close(); err == nil || plane.closed.Load() != 0 {
		t.Fatal("Close destroyed a runtime with an unsettled callback")
	}
	close(release)
	select {
	case <-settled:
	case <-time.After(time.Second):
		t.Fatal("callback did not settle")
	}
	assertHandlerClosedOnce(t, handler, plane)
}

func assertHandlerClosedOnce(t *testing.T, handler *Handler, plane *closeCountingPlane) {
	t.Helper()
	if err := handler.Close(); err != nil {
		t.Fatal(err)
	}
	if err := handler.Close(); err != nil || plane.closed.Load() != 1 {
		t.Fatalf("Close was not idempotent: %v, %d", err, plane.closed.Load())
	}
}
