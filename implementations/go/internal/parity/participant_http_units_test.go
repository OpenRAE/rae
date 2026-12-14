package parity

import (
	"errors"
	"net/http"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestParticipantHTTPBodyChunksCoverTheBodyFile(t *testing.T) {
	files := map[string][]byte{"body.json": []byte("abcdef")}
	valid := participantHTTPRequest{BodyFile: "body.json", ChunkSizes: []int{2, 4}}
	if body, err := valid.requestBody(files); err != nil || string(body) != "abcdef" {
		t.Fatalf("body = %q, %v", body, err)
	}
	for name, request := range map[string]participantHTTPRequest{
		"missing file":   {BodyFile: "absent.json"},
		"negative chunk": {BodyFile: "body.json", ChunkSizes: []int{-1}},
		"long chunk":     {BodyFile: "body.json", ChunkSizes: []int{7}},
		"short chunks":   {BodyFile: "body.json", ChunkSizes: []int{2}},
	} {
		if _, err := request.requestBody(files); err == nil {
			t.Fatalf("%s: the body was read", name)
		}
	}
}

func TestParticipantRuntimeStatusMapsEachRefusalCategory(t *testing.T) {
	for category, want := range map[fault.Category]int{
		fault.Authorization: http.StatusForbidden, fault.NotFound: http.StatusNotFound,
		fault.Conflict: http.StatusConflict, fault.InvalidInput: http.StatusTeapot,
	} {
		if status, err := participantRuntimeStatus(fault.New(category, "test", nil), http.StatusTeapot); err != nil || status != want {
			t.Fatalf("%s = %d, %v, want %d", category, status, err, want)
		}
	}
	for _, err := range []error{errors.New("foreign"), fault.New(fault.Operational, "test", nil)} {
		if _, statusErr := participantRuntimeStatus(err, http.StatusTeapot); statusErr == nil {
			t.Fatalf("%v has a status", err)
		}
	}
}

func TestExecutionControlRequestAppliesTheReferenceBodyModel(t *testing.T) {
	request, status, err := executionControlRequest("scope", []byte(`{"action":"pause","expected_generation":0,"timeout_seconds":5}`))
	if err != nil || status != http.StatusOK {
		t.Fatalf("status = %d, %v", status, err)
	}
	if timeout, present := request.TimeoutSeconds.Value(); !present || timeout.String() != "5" {
		t.Fatalf("timeout = %v", timeout)
	}
	for _, body := range []string{
		`{"action":"pause","expected_generation":0,"other":1}`,
		`{"action":"pause","expected_generation":0} {}`,
		`{"action":"absent","expected_generation":0}`,
		`{"action":"pause","expected_generation":-1}`,
		`{"action":"pause","expected_generation":0,"timeout_seconds":0}`,
	} {
		if _, status, err = executionControlRequest("scope", []byte(body)); err != nil || status != http.StatusUnprocessableEntity {
			t.Fatalf("%s = %d, %v", body, status, err)
		}
	}
}
