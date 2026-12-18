package httpapi

import (
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func TestCancellationBodyAcceptsThePublishedOptionalFields(t *testing.T) {
	var command binding.WorkflowCancellationRequestV1
	if !portableBody([]byte(`{"reason":"rr"}`), "workflow-cancellation-request-v1", &command) {
		t.Fatal("valid optional cancellation reason was refused")
	}
}
