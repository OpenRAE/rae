package governance

import (
	"bytes"
	"errors"
	"io"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
	"go.yaml.in/yaml/v3"
)

// yamlDocument returns syntax, leaving the reference's scalar, alias and
// duplicate-key policy to the owning surface. It accepts exactly one document.
func yamlDocument(data []byte) (*yaml.Node, error) {
	if !utf8.Valid(data) {
		return nil, errors.New("yaml source is not UTF-8")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var node yaml.Node
	if err := decoder.Decode(&node); err != nil {
		if errors.Is(err, io.EOF) {
			return &yaml.Node{}, nil
		}
		return nil, err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("expected a single YAML document")
	}
	return &node, nil
}

// markdownSyntax retains reference definitions, including unused definitions.
// It parses text only; directives are never rendered or executed here.
//
//nolint:ireturn // Goldmark owns the node and parser-context interfaces.
func markdownSyntax(source []byte) (ast.Node, parser.Context) {
	pc := parser.NewContext()
	markdown := goldmark.New(goldmark.WithExtensions(extension.DefinitionList, extension.TaskList), goldmark.WithParserOptions(parser.WithBlockParsers(util.Prioritized(fieldListParser{}, 99), util.Prioritized(fieldBodyParser{}, 100), util.Prioritized(colonFenceParser{}, 650))))
	// Keep source positions unchanged for consumers of AST text segments.
	source = maskDocumentMetadata(source)
	return markdown.Parser().Parse(text.NewReader(source), parser.WithContext(pc)), pc
}

func maskDocumentMetadata(source []byte) []byte {
	body := withoutDocumentMetadata(source)
	if len(body) == len(source) {
		return source
	}
	masked := bytes.Clone(source)
	for i := range len(source) - len(body) {
		if masked[i] != '\n' && masked[i] != '\r' {
			masked[i] = ' '
		}
	}
	return masked
}

type offlineSchemas struct{}

func (offlineSchemas) Load(string) (any, error) {
	return nil, errors.New("external schema retrieval forbidden")
}
