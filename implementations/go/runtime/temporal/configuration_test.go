package temporal

import (
	"crypto/tls"
	"strings"
	"testing"
	"time"
)

func TestOperationQueueCharacterLimit(t *testing.T) {
	reference, err := decodeOperation(readPythonVectors(t).Starts[0].Payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"effect", "control"} {
		t.Run(field, func(t *testing.T) {
			cfg := DefaultConfiguration()
			ref := reference
			queue, wire := &cfg.EffectQueue, &ref.EffectQueue
			if field == "control" {
				queue, wire = &cfg.ControlQueue, &ref.ControlQueue
			}
			*queue = strings.Repeat("é", 128)
			*wire = *queue
			if cfg.Validate() != nil || ref.validate() != nil {
				t.Fatal("128-character queue was refused")
			}
			*queue += "é"
			*wire = *queue
			if cfg.Validate() == nil || ref.validate() == nil {
				t.Fatal("129-character queue was admitted")
			}
		})
	}
}

func TestTemporalConfiguration(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Configuration)
	}{
		{"empty worker", func(config *Configuration) { config.WorkerIdentity = "" }},
		{"shared queue", func(config *Configuration) { config.ControlQueue = config.EffectQueue }},
		{"fractional budget", func(config *Configuration) { config.RPCBudget = time.Microsecond }},
		{"excessive budget", func(config *Configuration) { config.RPCBudget = (maxWorkerMilliseconds + 1) * time.Millisecond }},
		{"line break", func(config *Configuration) { config.ControlQueue = "new\nqueue" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			config := DefaultConfiguration()
			test.change(&config)
			if config.Validate() == nil {
				t.Fatal("accepted invalid settings")
			}
		})
	}
	t.Run("foreign namespace", func(t *testing.T) {
		config := DefaultConfiguration()
		client := &temporalClient{sdk: &recordingClient{}, namespace: "another-namespace"}
		if _, err := New(client, config); err == nil {
			t.Fatal("admitted a client in a different namespace")
		}
	})
	if _, err := Dial(t.Context(), ClientOptions{Endpoint: "example.invalid:7233"}); err == nil {
		t.Fatal("admitted plaintext outside the loopback fixture")
	}
	if _, err := Dial(t.Context(), ClientOptions{Endpoint: "127.0.0.1:7233", TLS: &tls.Config{InsecureSkipVerify: true}}); err == nil { //nolint:gosec // This case verifies rejection of disabled certificate checks.
		t.Fatal("admitted an insecure TLS configuration")
	}
}

func TestTemporalReferenceValidation(t *testing.T) {
	vectors := readPythonVectors(t)
	payload := string(vectors.Starts[0].Payload)
	for _, test := range []struct{ name, from, to string }{
		{"case variant", `"control_queue"`, `"Control_Queue"`},
		{"duplicate", `"worker_id":`, `"worker_id":"worker-1","worker_id":`},
		{"null", `"operation_id": "operation-1"`, `"operation_id":null`},
		{"digest", `sha256:`, `sha384:`},
		{"unknown field", `"operation_id"`, `"unknown"`},
		{"version", operationVersion, "raes-engine-operation/v2"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if !strings.Contains(payload, test.from) {
				t.Fatal("fixture did not contain the replaced field")
			}
			if _, err := decodeOperation([]byte(strings.Replace(payload, test.from, test.to, 1))); err == nil {
				t.Fatal("accepted malformed operation reference")
			}
		})
	}
}
