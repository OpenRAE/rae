// Package mcp provides the raes-mcp server: the authoring tools over the
// Model Context Protocol on stdio. This package owns the released session
// rules, binds tool arguments, calls one authoring service per tool and shapes
// each result. Tool input is text only: the server reads no files and starts no
// processes.
package mcp

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/app/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/base/logrecord"
)

// Name is the server identity that clients see.
const Name = "raes"

// maxFrameBytes bounds one inbound JSON-RPC frame with its line end. A tool
// input holds at most 64 KiB of text, and JSON escaping can make each byte six
// bytes long. A larger tool input below the bound still reaches the tool, which
// refuses it as too large.
const maxFrameBytes = 1_000_000

// internalError is the fixed result of an unexpected tool failure (ADR-116).
const internalError = "the tool failed with an internal error; the server log records the failure"

// instructionsFile holds the server instructions. The file ends with a
// newline; the reference text does not.
//
//go:embed instructions.txt
var instructionsFile string

// instructions is the reference instruction text that clients see.
var instructions = strings.TrimSuffix(instructionsFile, "\n") //nolint:gochecknoglobals // Immutable embedded text.

// toolsJSON holds the published tool definitions: names, descriptions and
// input schemas.
//
//go:embed tools.json
var toolsJSON []byte

// Options supplies the release version and the log destination. A nil
// Logger selects slog.Default.
type Options struct {
	Release string
	Logger  *slog.Logger
}

// Result is the outcome of one tool call: its text and whether it is an error.
type Result struct {
	Text    string
	IsError bool
}

type definition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type tool struct {
	definition

	properties []property
	call       handler
}

// Server holds the immutable tool registry. It is safe for concurrent calls.
type Server struct {
	service *authoring.Service
	tools   []tool
	byName  map[string]*tool
	logger  *slog.Logger
}

// New loads the authoring service and the tool registry.
func New(options Options) (*Server, error) {
	service, err := authoring.New(authoring.Options{Release: options.Release})
	if err != nil {
		return nil, err
	}
	logger := options.Logger
	if logger == nil {
		logger = slog.Default()
	}
	tools, err := loadTools()
	if err != nil {
		return nil, err
	}
	server := &Server{service: service, tools: tools, byName: make(map[string]*tool, len(tools)), logger: logger}
	for i := range server.tools {
		server.byName[server.tools[i].Name] = &server.tools[i]
	}
	return server, nil
}

func loadTools() ([]tool, error) {
	var definitions []definition
	if err := json.Unmarshal(toolsJSON, &definitions); err != nil {
		return nil, err
	}
	calls := handlers()
	tools := make([]tool, 0, len(definitions))
	for _, item := range definitions {
		call, ok := calls[item.Name]
		if !ok {
			return nil, fmt.Errorf("mcp: tool %s has no service", item.Name)
		}
		properties, err := schemaProperties(item.InputSchema)
		if err != nil {
			return nil, err
		}
		tools = append(tools, tool{definition: item, properties: properties, call: call})
	}
	if len(tools) != len(calls) {
		return nil, errors.New("mcp: a service has no tool definition")
	}
	return tools, nil
}

// schemaProperties reads the declared properties in schema order.
func schemaProperties(schema json.RawMessage) ([]property, error) {
	var shape struct {
		Properties json.RawMessage `json:"properties"`
		Required   []string        `json:"required"`
	}
	if err := json.Unmarshal(schema, &shape); err != nil {
		return nil, err
	}
	required := map[string]bool{}
	for _, name := range shape.Required {
		required[name] = true
	}
	decoder := json.NewDecoder(bytes.NewReader(shape.Properties))
	if _, err := decoder.Token(); err != nil {
		return nil, err
	}
	var properties []property
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name, _ := token.(string)
		var declared struct {
			Type    string `json:"type"`
			Default any    `json:"default"`
		}
		if err = decoder.Decode(&declared); err != nil {
			return nil, err
		}
		properties = append(properties, property{name: name, kind: declared.Type, fallback: declared.Default, required: required[name]})
	}
	return properties, nil
}

// Call runs one tool. An unknown tool and refused arguments are error
// results. An unexpected failure is logged once, value-free, and returns the
// fixed internal error text.
func (s *Server) Call(ctx context.Context, name string, raw json.RawMessage) (result Result) {
	entry, ok := s.byName[name]
	if !ok {
		return Result{Text: "Unknown tool: " + name, IsError: true}
	}
	bound, codes := bind(entry.properties, raw)
	if bound == nil {
		return Result{Text: argumentError(name, entry.properties, codes), IsError: true}
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			result = s.unexpected(ctx, name, fmt.Errorf("panic: %T", recovered))
		}
	}()
	text, err := entry.call(ctx, s.service, bound)
	if err != nil {
		return s.unexpected(ctx, name, err)
	}
	return Result{Text: text}
}

func (s *Server) unexpected(ctx context.Context, name string, err error) Result {
	s.logger.ErrorContext(ctx, "MCP tool stopped after an unexpected error", slog.String("tool", name), slog.String("failure", logrecord.Describe(err)))
	return Result{Text: internalError, IsError: true}
}
