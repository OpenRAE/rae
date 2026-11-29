package authoring

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
)

// The editor tables hold the reference editor metadata: the completion and
// navigation domain of each reference field, the field offers of each section
// and the scenario field order. The reference language service defines them.
//
//go:embed editor_tables.json
var editorTableSource []byte

type editorTables struct {
	// FieldTargets maps a section and a field to its domain.
	FieldTargets map[string]map[string]string `json:"field_targets"`
	// VariationTargets maps a variation field and its target slot to a domain.
	VariationTargets map[string]map[string]string `json:"variation_targets"`
	// SectionFields lists the field completions of each section, in offer order.
	SectionFields map[string][]string `json:"section_fields"`
	// TopLevelKeys lists the scenario fields in model order.
	TopLevelKeys []string `json:"top_level_keys"`
	// Sections lists the scenario section fields in model order.
	Sections []string `json:"sections"`
}

var errEditorTables = errors.New("authoring editor tables are invalid")

// loadEditorTables decodes the packaged tables strictly.
func loadEditorTables() (editorTables, error) {
	var tables editorTables
	decoder := json.NewDecoder(bytes.NewReader(editorTableSource))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&tables); err != nil {
		return editorTables{}, errEditorTables
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) || len(tables.FieldTargets) == 0 || len(tables.Sections) == 0 || len(tables.TopLevelKeys) == 0 {
		return editorTables{}, errEditorTables
	}
	return tables, nil
}
