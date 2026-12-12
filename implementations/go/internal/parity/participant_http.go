package parity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

const participantPath = "/participants/{participant_address}"
const participantOperationPath = "/operations/{operation_id}"
const cancellationDispatchRoute = "POST " + participantOperationPath + "/participant-cancellation/dispatch"
const stubTargetRef = "target:stub"
const referenceRequestBytes = 1_000_000
const operatorPrincipal = "operator"
const auditorPrincipal = "auditor"

func participantHTTPRoutes() map[string]participantHTTPRoute {
	return map[string]participantHTTPRoute{
		"GET " + participantPath + "/status":                            participantStatus,
		"GET " + participantPath + "/context":                           participantContext,
		"GET " + participantPath + "/episodes/{episode_id}/history":     participantHistory,
		"POST " + participantPath + "/control-occurrences":              participantControl,
		"POST " + participantPath + "/episodes/initialize":              participantEpisode,
		"POST " + participantPath + "/episodes/reset":                   participantEpisode,
		"POST " + participantPath + "/episodes/restart":                 participantEpisode,
		"POST " + participantPath + "/episodes/terminate":               participantEpisode,
		"POST /injects/deliver":                                         participantInjectSubmit,
		"GET " + participantOperationPath + "/inject-delivery":          injectRead(control.ControlPlane.InjectDelivery),
		"GET " + participantOperationPath + "/participant-cancellation": participantCancellationRead,
		cancellationDispatchRoute:                                       participantCancellationDispatch,
	}
}

type participantHTTPRequest struct {
	Method      string            `json:"method"`
	Path        string            `json:"path"`
	Principal   string            `json:"principal"`
	Identity    string            `json:"identity"`
	Roles       []string          `json:"roles"`
	Verified    *bool             `json:"verified"`
	TargetBound *bool             `json:"target_bound"`
	Headers     map[string]string `json:"headers"`
	JSON        json.RawMessage   `json:"json"`
	BodyFile    string            `json:"body_file"`
	ChunkSizes  []int             `json:"chunk_sizes"`
	Limits      struct {
		MaxRequestBytes int `json:"max_request_bytes"`
	} `json:"limits"`
}

type participantHTTPIdentity struct {
	actor, target string
	scopes        []string
}

func (id participantHTTPIdentity) ActorRef() string              { return id.actor }
func (id participantHTTPIdentity) TargetRef() string             { return id.target }
func (id participantHTTPIdentity) AuthorizationScopes() []string { return id.scopes }

func (id participantHTTPIdentity) ScopeRef() string {
	if len(id.scopes) == 0 {
		return ""
	}
	return id.scopes[0]
}

func (input participantHTTPRequest) trustedIdentity() (participantHTTPIdentity, bool) {
	actor, roles := input.Identity, input.Roles
	switch input.Principal {
	case operatorPrincipal:
		actor, roles = operatorPrincipal, []string{auditorPrincipal, "backend", operatorPrincipal}
	case auditorPrincipal:
		actor, roles = auditorPrincipal, []string{auditorPrincipal}
	case "recorded":
		if actor == "" {
			actor = "recorded"
		}
	default:
		return participantHTTPIdentity{}, false
	}
	if input.Verified != nil && !*input.Verified {
		return participantHTTPIdentity{}, false
	}
	target := stubTargetRef
	if input.TargetBound != nil && !*input.TargetBound {
		target = "target:other-target"
	}
	scopes := make([]string, 0, len(roles))
	for _, role := range roles {
		scopes = append(scopes, "role:"+role)
	}
	return participantHTTPIdentity{actor: actor, target: target, scopes: scopes}, true
}

func (id participantHTTPIdentity) allows(target string, read bool) bool {
	return id.target == target && (slices.Contains(id.scopes, "role:backend") ||
		slices.Contains(id.scopes, "role:operator") || read && slices.Contains(id.scopes, "role:auditor"))
}

type participantFixtureAuthority struct{}

func (participantFixtureAuthority) Authorize(_ context.Context, identity control.Identity, action, target string) error {
	id, ok := identity.(participantHTTPIdentity)
	read := action == "operation" || action == "get_participant_execution_state" || action == "get_participant_status_view" ||
		action == "get_participant_history_view" || action == "get_participant_context_view"
	if !ok || !id.allows(target, read) {
		return fault.New(fault.Authorization, "participant-fixture-role-forbidden", nil)
	}
	return nil
}

type participantHTTPFixture struct {
	plane    control.ControlPlane
	service  control.ParticipantService
	identity participantHTTPIdentity
}

type participantHTTPRoute func(participantHTTPFixture, *http.Request, []byte) (any, string, int, error)

func participantFixtureClock() time.Time {
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
}

// Share only immutable validation and declaration data. Each case opens its own
// target and runtime, matching the isolated Python HTTP reference fixture.
var participantFixtureManifest = sync.OnceValues(func() (binding.BackendManifestV2, error) { //nolint:gochecknoglobals // Published declaration is read-only.
	return stub.Manifest(stub.DefaultOptions())
})

var participantFixtureValidator = sync.OnceValues(admission.New) //nolint:gochecknoglobals // The validator is immutable.

func openParticipantFixture(identity participantHTTPIdentity) (participantHTTPFixture, error) {
	manifest, err := participantFixtureManifest()
	if err != nil {
		return participantHTTPFixture{}, err
	}
	config := stub.Configuration{Clock: participantFixtureClock}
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
	plane, err := control.New(target, control.Options{
		Store: store.NewMemory(), Clock: participantFixtureClock, Authority: participantFixtureAuthority{}, Supervision: supervision,
	})
	if err != nil {
		return participantHTTPFixture{}, err
	}
	service, err := control.ParticipantServiceFor(plane, nil)
	if err != nil {
		return participantHTTPFixture{}, errors.Join(err, plane.Close())
	}
	return participantHTTPFixture{plane: plane, service: service, identity: identity}, nil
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

func participantHTTPRunner(pattern string, route participantHTTPRoute) Runner {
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
		for name, value := range input.Headers {
			request.Header.Set(name, value)
		}
		return replayParticipantHTTP(request, input, pattern, route, raw)
	}
}

func replayParticipantHTTP(r *http.Request, input participantHTTPRequest, pattern string, route participantHTTPRoute, raw []byte) (json.RawMessage, error) {
	recorder := httptest.NewRecorder()
	var replayErr error
	var octets octetBody
	mux := http.NewServeMux()
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		body, revision, status, err := dispatchParticipantHTTP(r, input, route, raw) //nolint:contextcheck // Owner construction has no context parameter. Runtime calls use r.Context().
		if err != nil {
			replayErr = err
			return
		}
		octets, replayErr = writeParticipantHTTP(w, body, revision, status)
	})
	mux.ServeHTTP(recorder, r)
	if replayErr != nil {
		return nil, replayErr
	}
	headers := make(map[string]string)
	for _, name := range []string{"content-type", "retry-after", "x-raes-snapshot-revision"} {
		if value := recorder.Header().Get(name); value != "" {
			headers[name] = value
		}
	}
	content := recorder.Body.Bytes()
	if octets != nil {
		content = octets
	}
	body, err := recordedHTTPBody(content)
	if err != nil {
		return nil, err
	}
	return json.Marshal(participantHTTPResponse{recorder.Code, headers, body})
}

// writeParticipantHTTP writes the route result. A refusal has an empty
// object body. It returns binary content to the replay. It does not serve it.
func writeParticipantHTTP(w http.ResponseWriter, body any, revision string, status int) (octetBody, error) {
	if status != http.StatusOK {
		body = struct{}{}
	}
	if content, ok := body.(octetBody); ok {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(status)
		return content, nil
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	w.Header().Set("Content-Type", "application/json")
	if revision != "" {
		w.Header().Set("X-Raes-Snapshot-Revision", revision)
	}
	w.WriteHeader(status)
	_, err = w.Write(encoded)
	return nil, err
}

// recordedHTTPBody applies the reference record projection. It keeps a JSON
// body without diagnostic wording. Other bytes record as null.
func recordedHTTPBody(raw []byte) (json.RawMessage, error) {
	if !json.Valid(raw) {
		return json.RawMessage(termNull), nil
	}
	value, err := decodeResult(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(machinePayload(value, false))
}

// octetBody is a binary response body.
type octetBody []byte

type participantHTTPResponse struct {
	Status  int               `json:"status_code"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`
}

func dispatchParticipantHTTP(r *http.Request, input participantHTTPRequest, route participantHTTPRoute, raw []byte) (body any, revision string, status int, err error) {
	limit := input.Limits.MaxRequestBytes
	if limit == 0 {
		limit = referenceRequestBytes
	}
	declared, _ := strconv.ParseInt(r.Header.Get("Content-Length"), 10, 64)
	if len(raw) > limit || declared > int64(limit) {
		return nil, "", http.StatusRequestEntityTooLarge, nil
	}
	identity, verified := input.trustedIdentity()
	if !verified {
		return nil, "", http.StatusUnauthorized, nil
	}
	read := r.Method == http.MethodGet
	if !identity.allows(stubTargetRef, read) {
		return nil, "", http.StatusForbidden, nil
	}
	if r.Pattern == cancellationDispatchRoute && !slices.Contains(identity.scopes, "role:operator") {
		return nil, "", http.StatusForbidden, nil
	}
	if participant := r.PathValue("participant_address"); read && participant != "" {
		// In the reference fixture administrative reads are uncrossed. Supply the
		// corresponding explicit Go grant only to this trusted read identity.
		identity.scopes = append(identity.scopes, "participant-control:"+participant+":reader")
	}
	fixture, err := openParticipantFixture(identity)
	if err != nil {
		return nil, "", 0, err
	}
	defer func() { err = errors.Join(err, fixture.plane.Close()) }()
	return route(fixture, r, raw)
}

func participantRuntimeStatus(err error, invalid int) (int, error) {
	if err == nil {
		return http.StatusOK, nil
	}
	category, classified := fault.CategoryOf(err)
	if !classified {
		return 0, fmt.Errorf("participant fixture runtime: %w", err)
	}
	switch category {
	case fault.Authorization:
		return http.StatusForbidden, nil
	case fault.NotFound:
		return http.StatusNotFound, nil
	case fault.Conflict:
		return http.StatusConflict, nil
	case fault.InvalidInput:
		return invalid, nil
	case fault.Operational, fault.EvidenceIntegrity:
	}
	return 0, fmt.Errorf("participant fixture runtime: %w", err)
}

func participantReadResult[T any](view *T, revision int64, err error) (any, string, int, error) {
	status, err := participantRuntimeStatus(err, http.StatusUnprocessableEntity)
	if status != http.StatusOK {
		return nil, "", status, err
	}
	if view == nil {
		return nil, "", http.StatusNotFound, nil
	}
	return view, strconv.FormatInt(revision, 10), http.StatusOK, nil
}

func participantStatus(f participantHTTPFixture, r *http.Request, _ []byte) (any, string, int, error) {
	participant := r.PathValue("participant_address")
	if !address.Valid(participant) {
		return nil, "", http.StatusNotFound, nil
	}
	return participantReadResult(f.service.ReadStatus(r.Context(), f.identity, participant, control.ParticipantViewScope{}))
}

func participantHistory(f participantHTTPFixture, r *http.Request, _ []byte) (any, string, int, error) {
	participant := r.PathValue("participant_address")
	if !address.Valid(participant) {
		return nil, "", http.StatusNotFound, nil
	}
	return participantReadResult(f.service.ReadHistory(r.Context(), f.identity, participant, r.PathValue("episode_id"), control.ParticipantViewScope{}))
}

func participantContext(f participantHTTPFixture, r *http.Request, _ []byte) (any, string, int, error) {
	query := r.URL.Query()
	if !query.Has("view_ref") {
		return nil, "", http.StatusUnprocessableEntity, nil
	}
	participant := r.PathValue("participant_address")
	if !address.Valid(participant) {
		return nil, "", http.StatusNotFound, nil
	}
	request := control.ParticipantContextRequest{
		ViewRef: query.Get("view_ref"), EpisodeID: query.Get("episode_id"),
		DerivationBasisRef: query.Get("derivation_basis_ref"), PayloadRef: query.Get("payload_ref"),
	}
	return participantReadResult(f.service.ReadContext(r.Context(), f.identity, participant, request, control.ParticipantViewScope{}))
}
