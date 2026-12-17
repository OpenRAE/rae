package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestParticipantRuntimeStatusMapsEachRefusalCategory(t *testing.T) {
	for category, want := range map[fault.Category]int{
		fault.Authorization: http.StatusForbidden, fault.NotFound: http.StatusNotFound,
		fault.Conflict: http.StatusConflict, fault.InvalidInput: http.StatusTeapot, fault.Operational: http.StatusServiceUnavailable,
	} {
		if status, err := participantRuntimeStatus(fault.New(category, "test", nil), http.StatusTeapot); err != nil || status != want {
			t.Fatalf("%s = %d, %v, want %d", category, status, err, want)
		}
	}
	for _, err := range []error{errors.New("foreign")} {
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

func TestExecutionControlCoercesReferenceIntegers(t *testing.T) {
	for _, field := range []string{"expected_generation", "timeout_seconds"} {
		for _, row := range []struct{ raw, want string }{
			{"1.0", "1"}, {"5e0", "5"}, {"true", "1"}, {`"5"`, "5"}, {`"+05.00"`, "5"}, {`" 1_000 "`, "1000"},
			{"9223372036854775808", "9223372036854775808"},
		} {
			t.Run(field+"/"+row.raw, func(t *testing.T) {
				assertExecutionInteger(t, field, row.raw, row.want)
			})
		}
	}
}

func TestExecutionControlRejectsInvalidIntegers(t *testing.T) {
	for _, field := range []string{"expected_generation", "timeout_seconds"} {
		for _, raw := range []string{`-1`, `1.5`, `"1.5"`, `"1e0"`, `"1__0"`, `"1_0.0"`, `[]`, `{}`} {
			body := fmt.Sprintf(`{"action":"pause","expected_generation":%s}`, raw)
			if field == "timeout_seconds" {
				body = fmt.Sprintf(`{"action":"pause","expected_generation":0,"timeout_seconds":%s}`, raw)
			}
			if _, status, err := executionControlRequest("scope", []byte(body)); err != nil || status != http.StatusUnprocessableEntity {
				t.Errorf("%s %s: status=%d error=%v", field, raw, status, err)
			}
		}
	}
}

func TestExecutionControlEnforcesIntegerMinimumsAndPresence(t *testing.T) {
	for _, raw := range []string{`0`, `false`, `"0"`, `0.0`} {
		body := fmt.Sprintf(`{"action":"pause","expected_generation":0,"timeout_seconds":%s}`, raw)
		if _, status, err := executionControlRequest("scope", []byte(body)); err != nil || status != http.StatusUnprocessableEntity {
			t.Errorf("timeout %s: status=%d error=%v", raw, status, err)
		}
	}
	for _, body := range []string{`{"action":"pause"}`, `{"action":"pause","expected_generation":null}`} {
		if _, status, err := executionControlRequest("scope", []byte(body)); err != nil || status != http.StatusUnprocessableEntity {
			t.Errorf("%s: status=%d error=%v", body, status, err)
		}
	}
}

func assertExecutionInteger(t *testing.T, field, raw, want string) {
	t.Helper()
	body := fmt.Sprintf(`{"action":"pause","expected_generation":0,%q:%s}`, field, raw)
	if field == "expected_generation" {
		body = fmt.Sprintf(`{"action":"pause","expected_generation":%s}`, raw)
	}
	request, status, err := executionControlRequest("scope", []byte(body))
	if err != nil || status != http.StatusOK {
		t.Fatalf("status=%d error=%v", status, err)
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]json.RawMessage
	if err = json.Unmarshal(encoded, &result); err != nil {
		t.Fatal(err)
	}
	if string(result[field]) != want {
		t.Fatalf("%s=%s, want %s", field, result[field], want)
	}
}
