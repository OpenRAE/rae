package control

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
)

type participantTraceRequest struct {
	Method    string          `json:"method"`
	Path      string          `json:"path"`
	Principal string          `json:"principal"`
	Body      json.RawMessage `json:"json"`
}

func TestRuntimeParticipantEpisodeReferenceTrace(t *testing.T) {
	var expected referenceResponses
	readOperationReference(t, "http-trace/participant-episodes/"+referenceTrace, &expected)
	requests := participantTraceRequests(t)
	if len(requests) == 0 || len(requests) != len(expected.Responses) {
		t.Fatalf("participant trace has %d requests and %d responses", len(requests), len(expected.Responses))
	}
	owner, store := emptyOwner(t)
	seedReferenceSnapshot(t, owner, store)
	participantRuntime, err := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: referenceClock})
	if err != nil {
		t.Fatal(err)
	}
	owner.target.components.Participant = participantRuntime
	service, err := ParticipantServiceFor(owner, nil)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(participantTraceHandler(owner, service))
	t.Cleanup(server.Close)
	for i, request := range requests {
		t.Run(request.Method+" "+request.Path, func(t *testing.T) {
			checkParticipantTraceResponse(t, server, request, expected.Responses[i])
		})
	}
}

func participantTraceRequests(t *testing.T) []participantTraceRequest {
	t.Helper()
	const inputHash = "aff0af4b29ee12cf8179d78389f312657e3cc0f4c0e428235f304990d891989f"
	compressed, err := os.ReadFile("../../internal/parity/testdata/inputs/" + inputHash)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := reader.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	raw, err := io.ReadAll(reader)
	if err != nil || digest.SHA256(raw) != "sha256:"+inputHash {
		t.Fatalf("read participant trace input: digest or decompression failed: %v", err)
	}
	var trace struct {
		Requests []participantTraceRequest `json:"requests"`
	}
	if err := json.Unmarshal(raw, &trace); err != nil {
		t.Fatal(err)
	}
	return trace.Requests
}

func checkParticipantTraceResponse(t *testing.T, server *httptest.Server, call participantTraceRequest, expected referenceResponse) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), call.Method, server.URL+call.Path, bytes.NewReader(call.Body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Test-Principal", call.Principal)
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			t.Error(err)
		}
	}()
	var body json.RawMessage
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != expected.StatusCode {
		t.Fatalf("status %d, want %d (body %s)", response.StatusCode, expected.StatusCode, body)
	}
	for _, header := range []string{"content-type", "x-raes-snapshot-revision"} {
		if got := response.Header.Get(header); got != expected.Headers[header] {
			t.Errorf("header %s = %q, want %q", header, got, expected.Headers[header])
		}
	}
	if call.Method == http.MethodPost {
		var receipt struct {
			ID string `json:"operation_id"`
		}
		if err := json.Unmarshal(body, &receipt); err != nil || receipt.ID == "" {
			t.Fatalf("invalid operation receipt %s: %v", body, err)
		}
		checkReferenceOperation(t, "episode receipt", receipt.ID, body, expected.Body)
	} else if !sameCarrier(body, expected.Body) {
		t.Errorf("response differs from the reference\ngot  %s\nwant %s", body, expected.Body)
	}
}

// participantTraceHandler wires the fixture's HTTP requests to the public Go runtime API.
func participantTraceHandler(plane ControlPlane, service ParticipantService) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /participants/{participant}/episodes/{action}", serveParticipantTrace(func(r *http.Request, identity Identity) (any, string, error) {
		input, err := participantTraceInput(r)
		if err != nil {
			return nil, "", err
		}
		command, err := ParticipantCommand(input)
		if err != nil {
			return nil, "", err
		}
		receipt, err := plane.Submit(r.Context(), identity, Request{Command: command})
		return receipt, "", err
	}))
	mux.HandleFunc("GET /participants/{participant}/status", serveParticipantTrace(func(r *http.Request, identity Identity) (any, string, error) {
		view, revision, err := service.ReadStatus(r.Context(), identity, r.PathValue("participant"), ParticipantViewScope{})
		return view, strconv.FormatInt(revision, 10), err
	}))
	mux.HandleFunc("GET /participants/{participant}/episodes/{episode}/history", serveParticipantTrace(func(r *http.Request, identity Identity) (any, string, error) {
		view, revision, err := service.ReadHistory(r.Context(), identity, r.PathValue("participant"), r.PathValue("episode"), ParticipantViewScope{})
		return view, strconv.FormatInt(revision, 10), err
	}))
	mux.HandleFunc("GET /participants/{participant}/context", serveParticipantTrace(func(r *http.Request, identity Identity) (any, string, error) {
		query := r.URL.Query()
		view, revision, err := service.ReadContext(r.Context(), identity, r.PathValue("participant"), ParticipantContextRequest{
			ViewRef: query.Get("view_ref"), EpisodeID: query.Get("episode_id"),
			DerivationBasisRef: query.Get("derivation_basis_ref"), PayloadRef: query.Get("payload_ref"),
		}, ParticipantViewScope{})
		return view, strconv.FormatInt(revision, 10), err
	}))
	mux.HandleFunc("GET /snapshot", serveParticipantTrace(func(r *http.Request, identity Identity) (any, string, error) {
		snapshot, err := plane.Snapshot(r.Context(), identity)
		return snapshot.Snapshot, strconv.FormatInt(snapshot.Revision, 10), err
	}))
	return mux
}

func serveParticipantTrace(call func(*http.Request, Identity) (any, string, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		principal := r.Header.Get("X-Test-Principal")
		if principal != "operator" {
			http.Error(w, "unexpected trace principal", http.StatusUnauthorized)
			return
		}
		operator := referenceOperator{startupIdentity(principal)}
		var identity Identity = operator
		if r.Method == http.MethodGet && r.PathValue("participant") == "participant.parity" {
			identity = admissionBoundaryIdentity{startupIdentity: operator.startupIdentity,
				scopes: append(operator.AuthorizationScopes(), "participant-control:participant.parity:operator")}
		}
		body, revision, err := call(r, identity)
		status := http.StatusOK
		if err != nil {
			category, _ := fault.CategoryOf(err)
			if category != fault.InvalidInput {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			status, body = http.StatusUnprocessableEntity, struct{}{}
		} else if revision != "" {
			w.Header().Set("X-Raes-Snapshot-Revision", revision)
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(encoded)
	}
}

func participantTraceInput(r *http.Request) (ParticipantCommandInput, error) {
	participant := r.PathValue("participant")
	var body struct {
		EpisodeID      *string `json:"episode_id"`
		Reason         string  `json:"reason"`
		Detail         string  `json:"detail"`
		TerminalReason string  `json:"terminal_reason"`
	}
	// The Python HTTP models supply these values when the request omits them.
	if r.PathValue("action") == "reset" {
		body.Reason = "reset by operator"
	} else {
		body.Reason = "restarted by operator"
	}
	body.Detail, body.TerminalReason = "terminated by operator", "interrupted"
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return ParticipantCommandInput{}, err
	}
	var input ParticipantCommandInput
	switch r.PathValue("action") {
	case "initialize":
		input.Initialize = &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant, EpisodeID: body.EpisodeID}
	case "reset":
		input.Reset = &runtimecontract.EpisodeResetRequest{ParticipantAddress: participant, EpisodeID: body.EpisodeID, Reason: body.Reason}
	case "terminate":
		input.Terminate = &runtimecontract.EpisodeTerminateRequest{ParticipantAddress: participant, TerminalReason: body.TerminalReason, Detail: body.Detail}
	case "restart":
		input.Restart = &runtimecontract.EpisodeRestartRequest{ParticipantAddress: participant, EpisodeID: body.EpisodeID, Reason: body.Reason}
	}
	return input, nil
}
