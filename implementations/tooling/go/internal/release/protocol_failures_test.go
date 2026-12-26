package release

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestNativeSmokeRefusesInvalidProtocolReplies(t *testing.T) {
	for _, test := range []struct {
		name string
		step int
		data string
		code string
	}{
		{"server-version-type", 0, `{"serverInfo":{"version":1}}`, "release-smoke-failed"},
		{"server-version-missing", 0, `{"serverInfo":{}}`, "release-smoke-failed"},
		{"tools-type", 1, `{"tools":true}`, "release-smoke-failed"},
		{"tools-missing", 1, `{"tools":[{"name":"other"}]}`, "release-smoke-failed"},
		{"tool-error", 2, `{"isError":true,"content":[{"type":"text","text":"error"}]}`, "release-smoke-failed"},
		{"tool-empty", 2, `{"content":[{"type":"text","text":""}]}`, "release-smoke-failed"},
		{"release-error", 3, `{"isError":true,"content":[{"type":"text","text":"error"}]}`, "release-smoke-failed"},
		{"release-prose", 3, `{"content":[{"type":"text","text":"0.1.0"}]}`, "release-smoke-version-mismatch"},
		{"release-missing", 3, `{"content":[{"type":"text","text":"{}"}]}`, "release-smoke-version-mismatch"},
		{"release-value", 3, `{"content":[{"type":"text","text":"{\"processor\":{\"identity\":{\"version\":\"0.2.0\"}}}"}]}`, "release-smoke-version-mismatch"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := checkSmokeReply(test.step, []byte(test.data), "0.1.0"); failureCode(err) != test.code {
				t.Fatalf("invalid reply accepted: %v", err)
			}
		})
	}
}

type secondWriteFailure struct{ calls int }

func (w *secondWriteFailure) Write(data []byte) (int, error) {
	w.calls++
	if w.calls == 2 {
		return 0, io.ErrClosedPipe
	}
	return len(data), nil
}

func TestNativeSmokeExchangeRefusesBrokenStreamsAndRPC(t *testing.T) {
	valid := `{"jsonrpc":"2.0","id":1,"result":{"serverInfo":{"version":"1"}}}`
	for _, test := range []struct {
		name, reply string
		writer      io.Writer
	}{
		{"request-write", valid, failedReleaseWriter{}},
		{"notification-write", valid, &secondWriteFailure{}},
		{"invalid-json", "invalid", io.Discard},
		{"foreign-id", strings.Replace(valid, `"id":1`, `"id":2`, 1), io.Discard},
		{"version", strings.Replace(valid, `"version":"1"`, `"version":""`, 1), io.Discard},
	} {
		t.Run(test.name, func(t *testing.T) {
			limited := &io.LimitedReader{R: strings.NewReader(test.reply), N: verifierLimit}
			if err := exchangeMCP(test.writer, limited, json.NewDecoder(limited), "0.1.0"); err == nil {
				t.Fatal("broken MCP exchange accepted")
			}
		})
	}
}
