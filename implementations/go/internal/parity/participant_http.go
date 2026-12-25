package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"time"

	contractCorpus "github.com/OpenRAE/rae/implementations/go/internal/contract/corpus"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/httpapi"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type participantHTTPRequest struct {
	Method             string            `json:"method"`
	Path               string            `json:"path"`
	Principal          string            `json:"principal"`
	Identity           string            `json:"identity"`
	Roles              []string          `json:"roles"`
	Verified           *bool             `json:"verified"`
	TargetBound        *bool             `json:"target_bound"`
	Headers            map[string]string `json:"headers"`
	JSON               json.RawMessage   `json:"json"`
	BodyFile           string            `json:"body_file"`
	ChunkSizes         []int             `json:"chunk_sizes"`
	Streamed           bool              `json:"streamed"`
	StreamComplete     *bool             `json:"stream_complete"`
	StreamDisconnected bool              `json:"stream_disconnected"`
	Limits             struct {
		MaxRequestBytes int `json:"max_request_bytes"`
	} `json:"limits"`
}

type participantFixtureAuthority struct{}

func (participantFixtureAuthority) Authorize(_ context.Context, identity control.Identity, action, target string) error {
	scoped, ok := identity.(interface{ AuthorizationScopes() []string })
	if !ok || identity.TargetRef() != target {
		return fault.New(fault.Authorization, "participant-fixture-role-forbidden", nil)
	}
	scopes := scoped.AuthorizationScopes()
	read := action == "operation" || action == "snapshot" || action == "audit" || action == "operational_apparatus_summary" || strings.HasPrefix(action, "get_")
	if slices.Contains(scopes, "role:operator") || slices.Contains(scopes, "role:backend") || read && slices.Contains(scopes, "role:auditor") {
		return nil
	}
	return fault.New(fault.Authorization, "participant-fixture-role-forbidden", nil)
}

type participantHTTPFixture struct{ plane control.ControlPlane }

func participantFixtureClock() time.Time {
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
}

// Share only immutable validation and declaration data. Each case opens its own
// target and runtime, matching the isolated Python HTTP reference fixture.
var participantFixtureManifest = sync.OnceValues(func() (binding.BackendManifestV2, error) { //nolint:gochecknoglobals // Published declaration is read-only.
	return stub.Manifest(stub.DefaultOptions())
})

var participantFixtureEnvelope = sync.OnceValues(func() (binding.RealizationEnvelopeV1, error) { //nolint:gochecknoglobals // Immutable compiled data or a synchronized process-level cache.
	var envelope binding.RealizationEnvelopeV1
	files, err := contractCorpus.Open()
	if err != nil {
		return envelope, err
	}
	raw, err := fs.ReadFile(files, "realization-envelopes/reference-emulation/in-process-v1.json")
	if err != nil {
		return envelope, err
	}
	err = json.Unmarshal(raw, &envelope)
	return envelope, err
})

func openParticipantFixture(ctx context.Context) (participantHTTPFixture, error) {
	return openParticipantFixtureWithStore(ctx, store.NewMemory())
}

func openParticipantFixtureWithStore(ctx context.Context, ledger provider.AtomicStore) (participantHTTPFixture, error) {
	return openParticipantFixtureWithCrossing(ctx, ledger, nil)
}

func openParticipantFixtureWithCrossing(ctx context.Context, ledger provider.AtomicStore, crossing control.CrossingResolver) (participantHTTPFixture, error) {
	if err := ctx.Err(); err != nil {
		return participantHTTPFixture{}, err
	}
	manifest, err := participantFixtureManifest()
	if err != nil {
		return participantHTTPFixture{}, err
	}
	envelope, err := participantFixtureEnvelope()
	if err != nil {
		return participantHTTPFixture{}, err
	}
	config := stub.Configuration{Clock: participantFixtureClock, Envelope: &envelope}
	provisioner, err := stub.NewProvisionerWithConfiguration(config)
	if err != nil {
		return participantHTTPFixture{}, err
	}
	orchestrator, err := stub.NewOrchestratorWithConfiguration(config)
	if err != nil {
		return participantHTTPFixture{}, err
	}
	evaluator, err := stub.NewEvaluatorWithConfiguration(config)
	if err != nil {
		return participantHTTPFixture{}, err
	}
	participant, err := stub.NewParticipantRuntimeWithConfiguration(config)
	if err != nil {
		return participantHTTPFixture{}, err
	}
	target, err := control.NewTarget(manifest, control.Components{
		Provisioner: provisioner, Orchestrator: orchestrator, Evaluator: evaluator, Participant: participant,
	})
	if err != nil {
		return participantHTTPFixture{}, err
	}
	supervision := control.DefaultSupervision()
	// Allow race-instrumented ledger commits and cleanup while corpus cases run concurrently.
	supervision.Commit, supervision.Drain = 15*time.Second, 15*time.Second
	plane, err := control.New(target, control.Options{ //nolint:contextcheck // This constructor owns startup and accepts no context parameter.
		Store: ledger, Clock: participantFixtureClock, Authority: participantFixtureAuthority{}, Supervision: supervision, CrossingPolicy: crossing, EnforceFinalSinkFlowControl: new(false),
	})
	if err != nil {
		return participantHTTPFixture{}, err
	}
	return participantHTTPFixture{plane: plane}, nil
}

func (input participantHTTPRequest) requestBody(files map[string][]byte) ([]byte, error) {
	if input.BodyFile == "" {
		return input.JSON, nil
	}
	raw, ok := files[input.BodyFile]
	if !ok {
		return nil, errors.New("participant HTTP body file is missing")
	}
	offset := 0
	for _, size := range input.ChunkSizes {
		if size < 0 || size > len(raw)-offset {
			return nil, errors.New("invalid participant HTTP chunk sizes")
		}
		offset += size
	}
	if offset != len(raw) {
		return nil, errors.New("participant HTTP chunk sizes do not cover the body")
	}
	return raw, nil
}

func participantHTTPRunner(_ string) Runner {
	return func(ctx context.Context, c Case) (json.RawMessage, error) {
		var input participantHTTPRequest
		if err := json.Unmarshal(c.Files["request.json"], &input); err != nil {
			return nil, err
		}
		raw, err := input.requestBody(c.Files)
		if err != nil {
			return nil, err
		}
		request, err := http.NewRequestWithContext(ctx, input.Method, input.Path, bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		if input.Streamed || len(input.ChunkSizes) > 0 {
			request.Body = &recordedBodyReader{body: raw, chunks: slices.Clone(input.ChunkSizes), interrupted: input.StreamDisconnected || input.StreamComplete != nil && !*input.StreamComplete}
			request.ContentLength = -1
		}
		for name, value := range input.Headers {
			request.Header.Set(name, value)
		}
		return replayParticipantHTTP(request, input)
	}
}

func replayParticipantHTTP(r *http.Request, input participantHTTPRequest) (result json.RawMessage, err error) {
	handler, err := openRecordedHTTP(r.Context(), input)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, handler.Close()) }()
	return serveRecordedHTTP(handler, r, input)
}

func openRecordedHTTP(ctx context.Context, input participantHTTPRequest) (*httpapi.Handler, error) {
	fixture, err := openParticipantFixture(ctx)
	if err != nil {
		return nil, err
	}
	security := httpapi.DefaultSecurity()
	security.TrustProxyIdentityHeaders = true
	security.TrustedIdentities = map[string]httpapi.Principal{
		"operator": {Identity: "operator", TargetName: fixtureTargetName, Roles: []httpapi.Role{httpapi.Backend, httpapi.Operator, httpapi.Auditor}},
		"auditor":  {Identity: "auditor", TargetName: fixtureTargetName, Roles: []httpapi.Role{httpapi.Auditor}},
	}
	if input.Principal == "recorded" {
		target := fixtureTargetName
		if input.TargetBound != nil && !*input.TargetBound {
			target = "other-target"
		}
		actor := input.Identity
		if actor == "" {
			actor = "recorded"
		}
		roles := make([]httpapi.Role, 0, len(input.Roles))
		for _, role := range input.Roles {
			roles = append(roles, httpapi.Role(role))
		}
		security.TrustedIdentities["recorded"] = httpapi.Principal{Identity: actor, TargetName: target, Roles: roles}
	}
	if input.Limits.MaxRequestBytes > 0 {
		security.MaxRequestBytes = int64(input.Limits.MaxRequestBytes)
	}
	handler, err := httpapi.New(fixture.plane, httpapi.Options{Security: &security, Version: recordedReleaseVersion})
	if err != nil {
		return nil, errors.Join(err, fixture.plane.Close())
	}
	return handler, nil
}

// serveOnce records one response and reports whether the handler started it.
func serveOnce(handler http.Handler, r *http.Request) (*httptest.ResponseRecorder, bool) {
	recorder := httptest.NewRecorder()
	tracker := &observedResponse{ResponseWriter: recorder}
	handler.ServeHTTP(tracker, r)
	return recorder, tracker.started
}

// serveClient answers a request as the recording client observes it. That
// client follows the redirect of a trailing slash.
func serveClient(handler http.Handler, r *http.Request) (*httptest.ResponseRecorder, bool, error) {
	recorder, started := serveOnce(handler, r)
	if recorder.Code != http.StatusTemporaryRedirect {
		return recorder, started, nil
	}
	next, err := redirected(r, recorder.Header().Get("Location"))
	if err != nil {
		return nil, false, err
	}
	recorder, started = serveOnce(handler, next)
	return recorder, started, nil
}

func serveRecordedHTTP(handler *httpapi.Handler, r *http.Request, input participantHTTPRequest) (json.RawMessage, error) {
	security := httpapi.DefaultSecurity()
	if input.Principal != "" && input.Principal != "anonymous" {
		r.Header.Set(security.IdentityHeader, input.Principal)
		if input.Verified == nil || *input.Verified {
			r.Header.Set(security.VerifiedHeader, "true")
		}
	}
	if input.Principal == "invalid" {
		r.Header.Set("Authorization", "Bearer invalid-token")
	}
	for name, value := range input.Headers {
		r.Header.Set(name, value)
	}
	recorder, started, err := serveClient(handler, r)
	if err != nil {
		return nil, err
	}
	if !started {
		return json.Marshal(map[string]any{"status_code": nil, "headers": map[string]string{}, "body": nil})
	}
	headers := map[string]string{}
	for _, name := range []string{"content-type", "retry-after", "x-raes-snapshot-revision"} {
		if value := recorder.Header().Get(name); value != "" {
			headers[name] = value
		}
	}
	content := recorder.Body.Bytes()
	if r.Method == http.MethodHead {
		content = nil // A client receives no body for this method.
	}
	body, err := recordedHTTPBody(content, recorder.Code >= 400)
	if err != nil {
		return nil, err
	}
	return json.Marshal(participantHTTPResponse{recorder.Code, headers, body})
}

// recordedHTTPBody applies the reference record projection. It keeps a JSON
// body without diagnostic wording. Other bytes record as null.
func recordedHTTPBody(raw []byte, diagnostic bool) (json.RawMessage, error) {
	if !json.Valid(raw) {
		return json.RawMessage(termNull), nil
	}
	value, err := decodeResult(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(machinePayload(value, diagnostic))
}

type participantHTTPResponse struct {
	Status  int               `json:"status_code"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`
}

type observedResponse struct {
	http.ResponseWriter

	started bool
}

func (w *observedResponse) WriteHeader(status int) {
	w.started = true
	w.ResponseWriter.WriteHeader(status)
}
func (w *observedResponse) Write(body []byte) (int, error) {
	w.started = true
	return w.ResponseWriter.Write(body)
}

type recordedBodyReader struct {
	body        []byte
	chunks      []int
	interrupted bool
}

func (b *recordedBodyReader) Read(out []byte) (int, error) {
	if len(b.body) == 0 {
		if b.interrupted {
			return 0, io.ErrUnexpectedEOF
		}
		return 0, io.EOF
	}
	maximum := len(b.body)
	for len(b.chunks) > 0 && b.chunks[0] == 0 {
		b.chunks = b.chunks[1:]
	}
	if len(b.chunks) > 0 {
		maximum = min(maximum, b.chunks[0])
	}
	count := copy(out, b.body[:maximum])
	b.body = b.body[count:]
	if len(b.chunks) > 0 {
		b.chunks[0] -= count
	}
	return count, nil
}
func (*recordedBodyReader) Close() error { return nil }
