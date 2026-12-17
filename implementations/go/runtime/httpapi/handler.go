// Package httpapi serves the authenticated runtime control-plane HTTP contract.
package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/release"
)

// Options supplies the host's HTTP security and optional P2 profile selection.
type Options struct {
	Security *Security
	Profile  profile.ID
	Version  string
}

// Handler owns one fixed HTTP route composition and the supplied runtime.
type Handler struct{ state *handlerState }

type handlerState struct {
	plane           control.ControlPlane
	service         control.ParticipantService
	security        Security
	owner           control.OwnerDescription
	version         string
	routes          []route
	mu              sync.Mutex
	active          int
	idle            chan struct{}
	closing, closed bool
	lanes           map[string]chan struct{}
	auditSerial     chan struct{}
}

type route struct {
	method, path       string
	run                routeFunc
	lane               string
	public, resolution bool
	family             string
}

// New validates and copies the host configuration without starting a listener.
func New(plane control.ControlPlane, options Options) (*Handler, error) {
	info, err := control.OwnerInfo(plane)
	if err != nil {
		return nil, err
	}
	if options.Profile != "" && (options.Profile != profile.P2 || info.Profile != profile.P1) {
		return nil, invalidConfig()
	}
	if !singleWorkerEnvironment() {
		return nil, invalidConfig()
	}
	config := DefaultSecurity()
	if options.Security != nil {
		config = *options.Security
	}
	config, err = freezeSecurity(config)
	if err != nil {
		return nil, err
	}
	service, err := control.ParticipantServiceFor(plane, nil)
	if err != nil {
		return nil, err
	}
	version := options.Version
	if version == "" {
		version = release.Version()
	}
	idle := make(chan struct{})
	close(idle)
	state := &handlerState{plane: plane, service: service, security: config, owner: info, version: version, idle: idle, auditSerial: make(chan struct{}, 1), lanes: map[string]chan struct{}{effectLane: make(chan struct{}, config.MaxPendingMutations), controlLane: make(chan struct{}, 4), readLane: make(chan struct{}, 8), authLane: make(chan struct{}, 4), auditLane: make(chan struct{}, config.MaxPendingRejectionAudits)}}
	state.routes = buildRoutes()
	if err := validateRouteDescription(state.routes); err != nil {
		return nil, err
	}
	return &Handler{state: state}, nil
}

func singleWorkerEnvironment() bool {
	for _, key := range []string{"WEB_CONCURRENCY", "UVICORN_WORKERS"} {
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			continue
		}
		count, err := strconv.Atoi(value)
		if err != nil || count != 1 {
			return false
		}
	}
	return true
}

// ServeHTTP handles one request through body admission, authentication and the
// fixed domain route. It never gives callers access to the private route table.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	defer func(ctx context.Context) {
		if recover() != nil {
			slog.ErrorContext(ctx, "control-plane request failed")
			writeError(w, 500, internalErrorDetail)
		}
	}(r.Context())
	if h == nil || h.state == nil {
		writeError(w, 500, internalErrorDetail)
		return
	}
	h.state.serveRequest(w, r)
}

func (s *handlerState) serveRequest(w http.ResponseWriter, r *http.Request) {
	raw, status := s.readBody(r)
	if status == -1 {
		return
	}
	if status != 0 {
		detail := "request too large"
		if status == 400 {
			detail = "invalid content-length"
		}
		s.audit(r.Context(), control.AdmissionAudit{Action: "http-request-rejected", Identity: anonymousIdentity, Reason: detail})
		writeError(w, status, detail)
		return
	}
	if r.URL.Path == "/openapi.json" && r.Method == http.MethodGet {
		s.serveOpenAPI(w)
		return
	}
	selected, allowed := s.match(r)
	if selected == nil {
		if len(allowed) == 0 && s.redirectSlash(w, r) {
			return
		}
		if len(allowed) > 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			writeError(w, 405, "Method Not Allowed")
		} else {
			writeError(w, 404, "Not Found")
		}
		return
	}
	principal, ok := s.admitRequest(w, r, selected)
	if !ok {
		return
	}
	execution := s.executionRoute(*selected)
	s.serveRoute(w, r, raw, &execution, principal)
}

func (s *handlerState) executionRoute(selected route) route {
	if s.owner.ParticipantViewsGoverned && selected.family == participantFamily && selected.method == http.MethodGet {
		selected.lane = effectLane
	}
	return selected
}

func (s *handlerState) serveRoute(w http.ResponseWriter, r *http.Request, raw []byte, selected *route, principal Principal) {
	if !s.acquire(selected.lane) {
		capacityError(w)
		return
	}
	budget := s.owner.Supervision.Execution + s.owner.Supervision.Admission + 4*s.owner.Supervision.Commit
	if selected.lane != effectLane {
		budget = min(budget, 10*time.Second)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), budget)
	defer cancel()
	request := r.Clone(ctx)
	f := routeContext{plane: s.plane, service: s.service, identity: requestIdentity{principal: principal, scopes: principalScopes(principal)}, governedViews: s.owner.ParticipantViewsGoverned}
	result := make(chan routeResponse, 1)
	go func() {
		defer s.release(selected.lane)
		response := routeResponse{}
		defer func() {
			if recover() != nil {
				response = routeResponse{status: 500}
				slog.ErrorContext(ctx, "control-plane request failed")
			}
			result <- response
		}()
		response.body, response.revision, response.status, response.err = selected.run(f, request, raw)
	}()
	select {
	case response := <-result:
		s.auditResponse(r.Context(), response)
		s.writeResponse(w, *selected, response)
	case <-ctx.Done():
		writeError(w, 503, unavailableDetail)
	case <-r.Context().Done():
		return
	}
}

func (s *handlerState) admitRequest(w http.ResponseWriter, r *http.Request, selected *route) (Principal, bool) {
	var principal Principal
	var status int
	if selected.public {
		return principal, true
	}
	{
		if !s.acquire(authLane) {
			capacityError(w)
			return principal, false
		}
		var reason string
		principal, status, reason = s.security.authenticate(r, s.owner.TargetName, r.Method == http.MethodGet, selected.resolution)
		s.release(authLane)
		if principal.Identity != "" {
			if _, err := control.OwnerInfo(s.plane); err != nil {
				writeError(w, 503, unavailableDetail)
				return principal, false
			}
		}
		if status != 200 {
			detail := forbiddenDetail
			actor := anonymousIdentity
			if status == 401 {
				detail = "unauthorized"
			} else if reason == forbiddenDetail && principal.Identity != "" {
				actor = principal.Identity
			}
			s.audit(r.Context(), control.AdmissionAudit{Action: r.Method, Identity: actor, Reason: reason})
			writeError(w, status, detail)
			return principal, false
		}
	}
	return principal, true
}

func (s *handlerState) auditResponse(ctx context.Context, response routeResponse) {
	if refusal, ok := response.body.(routeRefusal); ok {
		if refusal.audit.Action != "" {
			s.audit(ctx, refusal.audit)
		}
		return
	}
	action, reason := "", ""
	if response.status == 422 || response.status == 413 {
		action, reason = validationAuditAction, validationAuditReason
	} else if response.err != nil || response.status == 500 || response.status == 0 {
		action, reason = "http-internal-error", "internal-error"
	}
	if action != "" {
		s.audit(ctx, control.AdmissionAudit{Action: action, Identity: anonymousIdentity, Reason: reason})
	}
}

func (s *handlerState) redirectSlash(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path == "/" {
		return false
	}
	// Probe only the route inventory; do not copy credentials or the request origin.
	u := &url.URL{Path: r.URL.Path, RawQuery: r.URL.RawQuery, ForceQuery: r.URL.ForceQuery}
	redirect := &http.Request{Method: r.Method, URL: u}
	if strings.HasSuffix(u.Path, "/") {
		u.Path = strings.TrimRight(u.Path, "/")
	} else {
		u.Path += "/"
	}
	u.RawPath = ""
	selected, allowed := s.match(redirect)
	if selected == nil && len(allowed) == 0 && u.Path != "/openapi.json" {
		return false
	}
	// Keep the client origin when the server is behind a TLS-terminating proxy.
	w.Header().Set("Location", u.RequestURI())
	w.WriteHeader(http.StatusTemporaryRedirect)
	return true
}

type routeResponse struct {
	body     any
	revision string
	status   int
	err      error
}

type routeRefusal struct {
	detail string
	audit  control.AdmissionAudit
}

func (s *handlerState) readBody(r *http.Request) ([]byte, int) {
	if status := s.declaredBodyStatus(r); status != 0 {
		return nil, status
	}

	if r.ContentLength > s.security.MaxRequestBytes {
		return nil, 413
	}
	if r.Body == nil {
		return nil, 0
	}
	limit := s.security.MaxRequestBytes
	if limit < 1<<63-1 {
		limit++
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, limit))
	if err != nil {
		return nil, -1
	}
	if int64(len(raw)) > s.security.MaxRequestBytes {
		return nil, 413
	}
	return raw, 0
}

func (s *handlerState) declaredBodyStatus(r *http.Request) int {
	values := r.Header.Values("Content-Length")
	if len(values) > 1 {
		return 400
	}
	if len(values) == 1 {
		header := values[0]
		if header == "" {
			return 400
		}
		for _, char := range header {
			if char < '0' || char > '9' {
				return 400
			}
		}
		size, err := strconv.ParseInt(header, 10, 64)
		if err != nil || size > s.security.MaxRequestBytes {
			return 413
		}
	}

	return 0
}

func (s *handlerState) acquire(lane string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing || s.closed {
		return false
	}
	select {
	case s.lanes[lane] <- struct{}{}:
	default:
		return false
	}
	if s.active == 0 {
		s.idle = make(chan struct{})
	}
	s.active++
	return true
}
func (s *handlerState) release(lane string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	<-s.lanes[lane]
	s.active--
	if s.active == 0 {
		close(s.idle)
	}
}

func (s *handlerState) audit(ctx context.Context, event control.AdmissionAudit) {
	if !s.acquire(auditLane) {
		slog.WarnContext(ctx, "control-plane rejection audit dropped")
		return
	}
	budget := min(s.owner.Supervision.Execution+s.owner.Supervision.Admission+4*s.owner.Supervision.Commit, 10*time.Second)
	auditContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), budget)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer s.release(auditLane)
		select {
		case s.auditSerial <- struct{}{}:
		case <-auditContext.Done():
			slog.ErrorContext(ctx, "control-plane audit persistence failed")
			return
		}
		defer func() { <-s.auditSerial }()
		if control.RecordAdmissionAudit(auditContext, s.plane, event) != nil {
			slog.ErrorContext(ctx, "control-plane audit persistence failed")
		}
	}()
	select {
	case <-done:
	case <-auditContext.Done():
	case <-ctx.Done():
	}
}

// Close stops admission, drains admitted calls, and closes the runtime once.
// A drain failure retains the runtime so a later Close can complete safely.
func (h *Handler) Close() error {
	if h == nil || h.state == nil {
		return nil
	}
	s := h.state
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closing = true
	idle := s.idle
	s.mu.Unlock()
	timer := time.NewTimer(s.owner.Supervision.Drain)
	defer timer.Stop()
	select {
	case <-idle:
	case <-timer.C:
		return fault.New(fault.Operational, "http-drain-incomplete", nil)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	if err := s.plane.Close(); err != nil {
		return err
	}
	s.closed = true
	return nil
}

func (s *handlerState) match(r *http.Request) (*route, []string) {
	allowed := []string{}
	for index := range s.routes {
		candidate := &s.routes[index]
		values, ok := matchPath(candidate.path, r.URL.Path)
		if !ok {
			continue
		}
		if candidate.method != r.Method {
			allowed = append(allowed, candidate.method)
			continue
		}
		for key, value := range values {
			r.SetPathValue(key, value)
		}
		return candidate, nil
	}
	return nil, allowed
}
func matchPath(pattern, actual string) (map[string]string, bool) {
	expected := strings.Split(pattern, "/")
	seen := strings.Split(actual, "/")
	if len(expected) != len(seen) {
		return nil, false
	}
	values := map[string]string{}
	for index, part := range expected {
		value := seen[index]
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			if value == "" {
				return nil, false
			}
			values[part[1:len(part)-1]] = value
		} else if part != value {
			return nil, false
		}
	}
	return values, true
}
func capacityError(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	writeError(w, 503, "control-plane capacity unavailable")
}
func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}
func writeJSON(w http.ResponseWriter, status int, body any) {
	raw, err := json.Marshal(body)
	if err != nil {
		status = 500
		raw = []byte(`{"detail":"internal server error"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}
func (s *handlerState) writeResponse(w http.ResponseWriter, route route, response routeResponse) {
	if response.err != nil {
		response.status = 500
	}
	if response.status == 0 {
		response.status = 500
	}
	if route.path == "/health/ready" && response.err == nil {
		writeJSON(w, response.status, wireResponse(response.body))
		return
	}
	if response.status >= 400 {
		if refusal, ok := response.body.(routeRefusal); ok {
			writeError(w, response.status, refusal.detail)
			return
		}
		writeError(w, response.status, responseDetail(route, response.status))
		return
	}
	if response.revision != "" {
		w.Header().Set("X-Raes-Snapshot-Revision", response.revision)
	}
	if response.status == 204 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if bytes, ok := response.body.(octetBody); ok {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(response.status)
		_, _ = w.Write(bytes)
		return
	}
	writeJSON(w, response.status, wireResponse(response.body))
}

func responseDetail(route route, status int) string {
	if detail := familyResponseDetail(route.family, status); detail != "" {
		return detail
	}
	if status == 404 {
		return notFoundDetail(route)
	}
	if route.path == "/injects/deliver" && status == 403 {
		return "delivery forbidden"
	}
	if status == 400 && strings.HasSuffix(route.path, "/episodes/terminate") {
		return "invalid terminal_reason"
	}
	if status == 413 && (route.path == "/injects/deliver" || route.path == "/injects/trigger" || strings.HasSuffix(route.path, "/control-occurrences")) {
		return validationDetail
	}
	return commonResponseDetail(status)
}

func familyResponseDetail(family string, status int) string {
	switch family {
	case resolutionFamily:
		switch status {
		case 404:
			return "indeterminate operation not found"
		case 409:
			return "indeterminate resolution conflict"
		}
	case runtimeFamily:
		switch status {
		case 404:
			return "runtime execution not found"
		case 409:
			return "runtime execution conflict"
		case 503:
			return "runtime execution unavailable"
		}
	case supervisionFamily:
		switch status {
		case 404:
			return "operation not found"
		case 409:
			return "operation supervision conflict"
		case 503:
			return "operation supervision unavailable"
		}
	}
	return ""
}

func notFoundDetail(route route) string {
	switch {
	case route.family == "operation":
		return "operation not found"
	case strings.HasPrefix(route.path, "/participant-executions/"):
		return "participant execution not found"
	case strings.Contains(route.path, "/inject-"):
		return "inject record not found"
	case route.family == participantFamily:
		if strings.HasSuffix(route.path, "/history") {
			return "participant episode not found"
		}
		return "participant not found"
	default:
		return "not found"
	}
}

func commonResponseDetail(status int) string {
	switch status {
	case 400:
		return "invalid request"
	case 403:
		return forbiddenDetail
	case 404:
		return "not found"
	case 409:
		return "operation conflict"
	case 413:
		return "request too large"
	case 422:
		return validationDetail
	case 503:
		return unavailableDetail
	default:
		return internalErrorDetail
	}
}
