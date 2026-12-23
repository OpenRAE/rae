package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

// serverVersion is the released version of this protocol server. It is not the
// version of the software.
const serverVersion = "1"

// jsonRPCVersion is the message version that each request and response carries.
const jsonRPCVersion = "2.0"

// maxIntegerDigits is the integer digit limit of the reference.
const maxIntegerDigits = 4300

// The JSON-RPC error codes that the server returns.
const (
	codeParse         = -32700
	codeInvalid       = -32600
	codeMethod        = -32601
	codeParams        = -32602
	codeUninitialized = -32002
)

// protocolVersions lists the accepted versions in release order. A client that
// asks for another version receives the last one.
var protocolVersions = []string{"2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25"} //nolint:gochecknoglobals // Immutable protocol table.

type phase int

const (
	phaseNew phase = iota
	phaseInitializing
	phaseReady
)

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type callResult struct {
	Content []textContent `json:"content"`
	IsError bool          `json:"isError"`
}

type session struct {
	server *Server
	phase  phase
}

func invalidParams() *rpcError  { return &rpcError{codeParams, "Invalid params"} }
func invalidRequest() *rpcError { return &rpcError{codeInvalid, "Invalid Request"} }

// Serve runs one MCP session on the streams until the client closes in or ctx
// ends. It answers each request in order before it reads the next frame. Only
// protocol messages go to out. An oversized frame ends the session.
func (s *Server) Serve(ctx context.Context, in io.ReadCloser, out io.Writer) error {
	// Closing the input is the only way to stop a blocked read.
	stop := context.AfterFunc(ctx, func() { _ = in.Close() }) // The session returns the context error.
	defer stop()
	reader := bufio.NewReader(in)
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	current := session{server: s}
	for {
		frame, oversized, err := readFrame(reader)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if answer := current.answer(ctx, frame, oversized); answer != nil {
			if writeErr := encoder.Encode(answer); writeErr != nil {
				return writeErr
			}
		}
		if oversized || errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// readFrame reads one line with its line end. It keeps at most one byte more
// than the frame limit, and it returns as soon as it has that byte.
func readFrame(reader *bufio.Reader) ([]byte, bool, error) {
	var frame []byte
	for {
		if _, err := reader.Peek(1); err != nil {
			return frame, false, err
		}
		part, _ := reader.Peek(min(reader.Buffered(), maxFrameBytes+1-len(frame)))
		end := bytes.IndexByte(part, '\n') + 1
		if end > 0 {
			part = part[:end]
		}
		frame = append(frame, part...)
		if _, err := reader.Discard(len(part)); err != nil {
			return frame, false, err
		}
		if len(frame) > maxFrameBytes {
			return frame, true, nil
		}
		if end > 0 {
			return frame, false, nil
		}
	}
}

// boundedIntegers reports whether each integer in valid JSON is within the
// digit limit of the reference. A number with a fraction or an exponent has no
// such limit.
func boundedIntegers(frame []byte) bool {
	digits, quoted, escaped := 0, false, false
	for i, b := range frame {
		switch {
		case quoted:
			quoted, escaped = escaped || b != '"', !escaped && b == '\\'
		case b == '"':
			quoted = true
		case b >= '0' && b <= '9':
			digits++
			continue
		case b == '.' || b == 'e' || b == 'E' || b == '+' || b == '-' && i > 0 && (frame[i-1] == 'e' || frame[i-1] == 'E'):
			// The digits of this number do not form an integer.
			digits = -len(frame)
			continue
		case digits > maxIntegerDigits:
			return false
		}
		digits = 0
	}
	return digits <= maxIntegerDigits
}

// answer returns the response to one frame, or nil for a notification or an
// empty frame.
func (s *session) answer(ctx context.Context, frame []byte, oversized bool) *response {
	if len(frame) == 0 {
		return nil
	}
	if oversized || !utf8.Valid(frame) || !json.Valid(frame) || !boundedIntegers(frame) {
		return &response{Version: jsonRPCVersion, ID: nullID(), Error: &rpcError{codeParse, "Parse error"}}
	}
	message, _ := members(frame)
	id, identified := message["id"]
	known := identifier(id)
	reply := &response{Version: jsonRPCVersion, ID: nullID()}
	if known {
		reply.ID = id
	}
	method, named := text(message["method"])
	version, _ := text(message["jsonrpc"])
	if version != jsonRPCVersion || !named || identified && !known {
		reply.Error = invalidRequest()
		return reply
	}
	params, valid := map[string]json.RawMessage{}, true
	if raw, present := message["params"]; present {
		params, valid = members(raw)
	}
	if !identified {
		if valid && method == "notifications/initialized" && s.phase == phaseInitializing {
			s.phase = phaseReady
		}
		return nil
	}
	if !valid {
		reply.Error = invalidParams()
		return reply
	}
	reply.Result, reply.Error = s.result(ctx, method, params)
	return reply
}

func (s *session) result(ctx context.Context, method string, params map[string]json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		return s.initialize(params)
	case "ping":
		return struct{}{}, nil
	case "tools/list", "tools/call":
	default:
		return nil, &rpcError{codeMethod, "Method not found"}
	}
	if s.phase != phaseReady {
		return nil, &rpcError{codeUninitialized, "Server not initialized"}
	}
	if method == "tools/list" {
		tools := make([]definition, len(s.server.tools))
		for i := range s.server.tools {
			tools[i] = s.server.tools[i].definition
		}
		return map[string]any{"tools": tools}, nil
	}
	return s.call(ctx, params)
}

func (s *session) initialize(params map[string]json.RawMessage) (any, *rpcError) {
	version, versioned := text(params["protocolVersion"])
	_, capable := members(params["capabilities"])
	_, informed := members(params["clientInfo"])
	if s.phase != phaseNew || !versioned || !capable || !informed {
		return nil, invalidParams()
	}
	s.phase = phaseInitializing
	if !slices.Contains(protocolVersions, version) {
		version = protocolVersions[len(protocolVersions)-1]
	}
	return map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
		"serverInfo":      map[string]any{"name": Name, "version": serverVersion},
		"instructions":    instructions,
	}, nil
}

func (s *session) call(ctx context.Context, params map[string]json.RawMessage) (any, *rpcError) {
	name, named := text(params["name"])
	raw, supplied := params["arguments"]
	if _, valid := members(raw); !named || supplied && !valid {
		return nil, invalidParams()
	}
	result := s.server.Call(ctx, name, raw)
	return callResult{Content: []textContent{{Type: "text", Text: result.Text}}, IsError: result.IsError}, nil
}

func nullID() json.RawMessage { return json.RawMessage("null") }

// identifier reports whether a raw value is a JSON string or integer.
func identifier(raw json.RawMessage) bool {
	if _, ok := text(raw); ok {
		return true
	}
	return len(raw) > 0 && strings.Trim(string(raw), "-0123456789") == ""
}

func text(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	var value string
	err := json.Unmarshal(raw, &value)
	return value, err == nil
}

// members returns the raw members of a JSON object. Member names are exact.
func members(raw json.RawMessage) (map[string]json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, false
	}
	var value map[string]json.RawMessage
	err := json.Unmarshal(trimmed, &value)
	return value, err == nil
}
