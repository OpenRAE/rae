package governance

import (
	"errors"

	"go.yaml.in/yaml/v3"
)

// workflowYAMLDepth bounds the closed workflow loader. The reference loader
// stops at the interpreter recursion limit, which its extra composition frame
// reaches before the ordinary repository loader does.
const workflowYAMLDepth = 327

var errWorkflowYAML = errors.New("closed workflow YAML refused")

// closedWorkflowYAML parses one workflow with the closed reference profile:
// SafeLoader construction without aliases or duplicate effective keys.
func closedWorkflowYAML(data []byte) (any, error) {
	node, err := yamlDocument(data)
	if err != nil {
		return nil, err
	}
	if err := rejectYAMLAliases(node, 0); err != nil {
		return nil, err
	}
	if err := closedYAMLNodes(node, 0); err != nil {
		return nil, err
	}
	return constructYAML(node, map[*yaml.Node]any{}, 0)
}

// closedYAMLNodes refuses aliases and duplicate keys before construction.
// Merge pairs are flattened first, so an override of a merged key is a
// duplicate, as in the reference.
func closedYAMLNodes(node *yaml.Node, depth int) error {
	if depth > workflowYAMLDepth {
		return errWorkflowYAML
	}
	switch node.Kind {
	case yaml.AliasNode:
		return errWorkflowYAML
	case yaml.DocumentNode, yaml.SequenceNode:
		for _, child := range node.Content {
			if err := closedYAMLNodes(child, depth+1); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		return closedYAMLMapping(node, depth)
	case yaml.ScalarNode:
		return nil
	}
	return nil
}

// rejectYAMLAliases refuses an alias anywhere in the original node tree,
// before merge flattening can dereference one, as the reference composer does.
func rejectYAMLAliases(node *yaml.Node, depth int) error {
	if depth > workflowYAMLDepth || node.Kind == yaml.AliasNode {
		return errWorkflowYAML
	}
	for _, child := range node.Content {
		if err := rejectYAMLAliases(child, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func closedYAMLMapping(node *yaml.Node, depth int) error {
	for _, child := range node.Content {
		if child.Kind == yaml.AliasNode {
			return errWorkflowYAML
		}
	}
	if err := flattenYAMLMap(node); err != nil {
		return err
	}
	seen := map[any]bool{}
	for i := 0; i < len(node.Content); i += 2 {
		if err := closedYAMLNodes(node.Content[i], depth+1); err != nil {
			return err
		}
		key, err := constructYAMLKey(node.Content[i], map[*yaml.Node]any{}, depth+1)
		if err != nil {
			return err
		}
		index := yamlKey(key)
		if seen[index] {
			return errWorkflowYAML
		}
		seen[index] = true
		if err := closedYAMLNodes(node.Content[i+1], depth+1); err != nil {
			return err
		}
	}
	return nil
}
