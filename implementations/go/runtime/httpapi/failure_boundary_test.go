package httpapi

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
)

func TestHandlerFailuresKeepInternalValuesOutOfResponses(t *testing.T) {
	const private = "private-failure-marker"
	for _, row := range []struct {
		name string
		run  routeFunc
	}{
		{"panic", func(routeContext, *http.Request, []byte) (any, string, int, error) { panic(private) }},
		{"error", func(routeContext, *http.Request, []byte) (any, string, int, error) {
			return nil, "", 200, errors.New(private)
		}},
		{"unencodable", func(routeContext, *http.Request, []byte) (any, string, int, error) {
			return make(chan int), "", 200, nil
		}},
		{"missing status", func(routeContext, *http.Request, []byte) (any, string, int, error) {
			return map[string]string{"private": private}, "", 0, nil
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			handler := failureTestHandler(t, row.run)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/probe", nil))
			if response.Code != 500 || response.Body.String() != "{\"detail\":\"internal server error\"}" || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("internal failure response: status=%d body=%q headers=%v", response.Code, response.Body.String(), response.Header())
			}
		})
	}
}

func failureTestHandler(t *testing.T, run routeFunc) *Handler {
	t.Helper()
	idle := make(chan struct{})
	close(idle)
	handler := &Handler{state: &handlerState{
		plane: &closeCountingPlane{}, idle: idle, security: DefaultSecurity(),
		owner:  control.OwnerDescription{Supervision: control.Supervision{Execution: time.Second, Drain: time.Second}},
		lanes:  map[string]chan struct{}{readLane: make(chan struct{}, 1)},
		routes: []route{{method: http.MethodGet, path: "/probe", lane: readLane, public: true, run: run}},
	}}
	t.Cleanup(func() {
		if err := handler.Close(); err != nil {
			t.Error(err)
		}
	})
	return handler
}

func TestHandlerBinaryResponsesKeepRevisionAndMediaType(t *testing.T) {
	handler := failureTestHandler(t, func(routeContext, *http.Request, []byte) (any, string, int, error) {
		return octetBody("archive bytes"), "7", 200, nil
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/probe", nil))
	if response.Code != 200 || response.Body.String() != "archive bytes" || response.Header().Get("Content-Type") != "application/octet-stream" || response.Header().Get("X-Raes-Snapshot-Revision") != "7" {
		t.Fatalf("binary response: status=%d headers=%v body=%q", response.Code, response.Header(), response.Body.String())
	}
}

func TestZeroValueHandlerFailsClosed(t *testing.T) {
	for _, handler := range []*Handler{nil, {}} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
		if response.Code != 500 || handler.Close() != nil {
			t.Fatalf("zero handler: status=%d", response.Code)
		}
	}
}

type retryClosePlane struct {
	control.ControlPlane

	calls int
}

func (p *retryClosePlane) Close() error {
	p.calls++
	if p.calls == 1 {
		return errors.New("synthetic close failure")
	}
	return nil
}

func TestHandlerRetainsClosingStateUntilRuntimeCloseSucceeds(t *testing.T) {
	plane := &retryClosePlane{}
	handler := failureTestHandler(t, func(routeContext, *http.Request, []byte) (any, string, int, error) {
		t.Error("closed handler invoked its endpoint")
		return nil, "", 204, nil
	})
	handler.state.plane = plane
	if err := handler.Close(); err == nil || plane.calls != 1 {
		t.Fatal("runtime close failure was hidden")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/probe", nil))
	if response.Code != 503 || response.Header().Get("Retry-After") != "1" {
		t.Fatalf("closing admission: status=%d headers=%v", response.Code, response.Header())
	}
	if err := handler.Close(); err != nil || plane.calls != 2 {
		t.Fatalf("close retry: calls=%d error=%v", plane.calls, err)
	}
}

type unreadableBody struct{}

func (unreadableBody) Read([]byte) (int, error) { return 0, errors.New("disconnected body") }

func TestBodyFailureAndMalformedLengthsNeverReachTheEndpoint(t *testing.T) {
	var calls atomic.Int32
	handler := framingHandler(&calls)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/probe", nil)
	request.Body = io.NopCloser(unreadableBody{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Body.Len() != 0 || calls.Load() != 0 {
		t.Fatal("a failed body read reached the endpoint or wrote a response")
	}
	for _, row := range []struct {
		value  string
		status int
	}{{"", 400}, {"-1", 400}, {"+1", 400}, {"999999999999999999999", 413}} {
		request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/probe", nil)
		request.Header["Content-Length"] = []string{row.value}
		response = httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != row.status || calls.Load() != 0 {
			t.Fatalf("length %q: status=%d calls=%d", row.value, response.Code, calls.Load())
		}
	}
}

func TestWorkerEnvironmentRequiresOneProcess(t *testing.T) {
	for _, row := range []struct {
		web, uvicorn string
		want         bool
	}{{"", "", true}, {" 1 ", "1", true}, {"2", "", false}, {"invalid", "", false}, {"1", "0", false}} {
		t.Setenv("WEB_CONCURRENCY", row.web)
		t.Setenv("UVICORN_WORKERS", row.uvicorn)
		if got := singleWorkerEnvironment(); got != row.want {
			t.Fatalf("worker counts %q/%q: admitted=%t", row.web, row.uvicorn, got)
		}
	}
}

func TestBodyComparisonsRejectInvalidAndUnencodableValues(t *testing.T) {
	for _, raw := range [][]byte{{0xff}, []byte("{} {}"), []byte("{"), []byte("null trailing")} {
		var body any
		if decodeBody(raw, &body) || sameJSON(raw, map[string]string{}) || portableBody(raw, "workflow-cancellation-request-v1", &body) {
			t.Fatalf("invalid request body was admitted: %q", raw)
		}
	}
	if sameJSON([]byte("{}"), make(chan int)) || portableCarrier("workflow-cancellation-request-v1", make(chan int)) {
		t.Fatal("unencodable carrier was treated as a valid request")
	}
	if sameJSON([]byte("1e9999"), 1) || !sameJSON([]byte("{\"b\":2,\"a\":1}"), map[string]int{"a": 1, "b": 2}) {
		t.Fatal("canonical comparison lost its finite-number and field-order rules")
	}
	var body struct{ Name string }
	if decodeBody([]byte(`{"Name":"accepted","unknown":true}`), &body) {
		t.Fatal("typed transport accepted an unknown member")
	}
}

func TestSupervisionErrorsPreserveTheirPublicCategories(t *testing.T) {
	for _, row := range []struct {
		category fault.Category
		status   int
	}{
		{fault.Authorization, 404}, {fault.NotFound, 404}, {fault.Operational, 503},
		{fault.InvalidInput, 409}, {fault.Conflict, 409}, {fault.EvidenceIntegrity, 409},
	} {
		_, _, status, err := supervisionResult(nil, fault.New(row.category, "synthetic-refusal", nil))
		if status != row.status || err != nil {
			t.Fatalf("category %v: status=%d error=%v", row.category, status, err)
		}
	}
	private := errors.New("private-supervision-marker")
	_, _, status, err := supervisionResult(nil, private)
	if status != 500 || !errors.Is(err, private) {
		t.Fatal("unclassified supervision failure lost its server-side error")
	}
}

func TestAuthenticationCapacityRefusesBeforeCallingTheEndpoint(t *testing.T) {
	handler := failureTestHandler(t, func(routeContext, *http.Request, []byte) (any, string, int, error) {
		t.Error("authentication saturation dispatched the endpoint")
		return nil, "", 204, nil
	})
	handler.state.routes[0].public = false
	handler.state.lanes[authLane] = make(chan struct{}, 1)
	if !handler.state.acquire(authLane) {
		t.Fatal("could not occupy authentication admission")
	}
	defer handler.state.release(authLane)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/probe", nil))
	if response.Code != 503 || response.Header().Get("Retry-After") != "1" {
		t.Fatalf("authentication saturation: status=%d headers=%v", response.Code, response.Header())
	}
}

func TestHandlerDeadlineRetainsCapacityUntilTheCallbackSettles(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	handler := failureTestHandler(t, func(routeContext, *http.Request, []byte) (any, string, int, error) {
		close(entered)
		<-release
		return nil, "", 204, nil
	})
	handler.state.owner.Supervision.Execution = time.Millisecond
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/probe", nil))
	<-entered
	if response.Code != 503 {
		t.Fatalf("expired request: status=%d", response.Code)
	}
	again := httptest.NewRecorder()
	handler.ServeHTTP(again, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/probe", nil))
	if again.Code != 503 || again.Header().Get("Retry-After") != "1" {
		t.Fatal("expired callback released capacity before it settled")
	}
	close(release)
}

type panickingBody struct{}

func (panickingBody) Read([]byte) (int, error) { panic("private body-reader failure") }

func TestBodyReaderPanicIsRedactedAndNilBodyRemainsEmpty(t *testing.T) {
	var calls atomic.Int32
	handler := framingHandler(&calls)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/probe", nil)
	request.Body = io.NopCloser(panickingBody{})
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 500 || response.Body.String() != "{\"detail\":\"internal server error\"}" || calls.Load() != 0 {
		t.Fatalf("reader panic: status=%d body=%q calls=%d", response.Code, response.Body.String(), calls.Load())
	}
	request = httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/probe", nil)
	request.Body = nil
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != 200 || calls.Load() != 1 {
		t.Fatalf("nil body: status=%d calls=%d", response.Code, calls.Load())
	}
}
