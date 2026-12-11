package parity

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
)

var participantReceiptID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func participantHTTPComparison(raw json.RawMessage) (json.RawMessage, error) {
	var response participantHTTPResponse
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, err
	}
	if response.Status != http.StatusOK {
		return raw, nil
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(response.Body, &body); err != nil {
		return nil, err
	}
	var operationID string
	if err := json.Unmarshal(body["operation_id"], &operationID); err != nil || !participantReceiptID.MatchString(operationID) {
		return nil, errors.New("participant HTTP receipt operation ID is not a version 4 UUID")
	}
	delete(body, "operation_id")
	projected, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	response.Body = projected
	return json.Marshal(response)
}
