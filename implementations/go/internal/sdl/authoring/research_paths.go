package authoring

import (
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/internal/base/jsonpointer"
)

type researchModelNode struct {
	schema  map[string]any
	pointer string
}

// ResearchModelPath checks a reference path against native construction schemas
// and model-name projections, independently of any reference expectation registry.
func (p *Parser) ResearchModelPath(path string) bool {
	if p == nil {
		return false
	}
	segments := strings.Split(path, ".")
	nodes := []researchModelNode{{p.schemas[authoringContract], "#"}}
	for i, segment := range segments {
		if segment == "$key" {
			return i == len(segments)-1 && i > 0 && segments[i-1] == "*"
		}
		nodes = p.researchPathMembers(nodes, segment)
		if len(nodes) == 0 {
			return false
		}
	}
	return true
}

func (p *Parser) researchPathMembers(nodes []researchModelNode, segment string) []researchModelNode {
	var next []researchModelNode
	visited := map[string]bool{}
	for len(nodes) > 0 {
		node := nodes[len(nodes)-1]
		nodes = nodes[:len(nodes)-1]
		if node.schema == nil || visited[node.pointer] {
			continue
		}
		visited[node.pointer] = true
		if ref := text(node.schema["$ref"]); strings.HasPrefix(ref, "#/") {
			nodes = append(nodes, researchModelNode{resolve(p.schemas[authoringContract], ref), ref})
		}
		for _, kind := range []string{"anyOf", "allOf", "oneOf"} {
			for i, branch := range array(node.schema[kind]) {
				nodes = append(nodes, researchModelNode{object(branch), node.pointer + "/" + kind + "/" + strconv.Itoa(i)})
			}
		}
		next = p.researchPathMember(next, node, segment)
	}
	return next
}

func (p *Parser) researchPathMember(next []researchModelNode, node researchModelNode, segment string) []researchModelNode {
	if segment == "*" {
		for _, field := range []string{"items", "additionalProperties"} {
			next = appendResearchModelNode(next, node.schema[field], node.pointer+"/"+field)
		}
		for pattern, value := range object(node.schema["patternProperties"]) {
			next = appendResearchModelNode(next, value, node.pointer+"/patternProperties/"+jsonpointer.EscapeToken(pattern))
		}
		return next
	}
	name := strings.TrimSuffix(segment, "[]")
	model, _ := p.lookupLayout(authoringContract, node.pointer)
	name = researchPathField(model, name)
	child := object(object(node.schema["properties"])[name])
	if child == nil {
		return next
	}
	member := researchModelNode{child, node.pointer + "/properties/" + jsonpointer.EscapeToken(name)}
	if strings.HasSuffix(segment, "[]") {
		return append(next, p.researchPathMembers([]researchModelNode{member}, "*")...)
	}
	return append(next, member)
}

func researchPathField(model layout, requested string) string {
	for field, alias := range model.ModelNames {
		if alias == requested {
			return field
		}
	}
	return requested
}

func appendResearchModelNode(nodes []researchModelNode, value any, pointer string) []researchModelNode {
	if value == true {
		return append(nodes, researchModelNode{map[string]any{}, pointer})
	}
	if schema := object(value); schema != nil {
		return append(nodes, researchModelNode{schema, pointer})
	}
	return nodes
}
