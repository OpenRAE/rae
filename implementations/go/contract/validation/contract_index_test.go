package validation

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

func TestContractInventoryQueryDoesNotGrantAdmission(t *testing.T) {
	v, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.contracts) != 158 {
		t.Fatal("publication inventory changed")
	}
	for id := range v.contracts {
		if !v.HasContract(id) {
			t.Error("published contract omitted", id)
		}
	}
	for _, owner := range []*Validator{nil, {}, v} {
		if owner.HasContract("") || owner.HasContract("unknown-contract-v1") {
			t.Fatal("unknown contract reported as published")
		}
	}
	if (&Validator{}).HasContract("sdl-authoring-input-v1") {
		t.Fatal("uncompiled validator reported a publication")
	}
}

func TestSchemaReturnsAFreshPublishedSchema(t *testing.T) {
	v, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := v.Schema("backend-profile-v1")
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]any
	if err = json.Unmarshal(first, &schema); err != nil || schema["title"] == nil {
		t.Fatalf("Schema() = invalid published schema: %v", err)
	}
	first[0] = 'x'
	second, err := v.Schema("backend-profile-v1")
	if err != nil || second[0] != '{' {
		t.Fatal("Schema() shares its buffer with an earlier result")
	}
	if bytes.HasSuffix(second, []byte{'\n'}) {
		t.Error("Schema() keeps the encoder newline")
	}
	// This published schema holds HTML-sensitive characters in its text.
	sensitive, err := v.Schema("backend-manifest-v2")
	if err != nil {
		t.Fatal(err)
	}
	text := string(sensitive)
	if !strings.ContainsAny(text, "<>&") || strings.Contains(text, `\u003c`) || strings.Contains(text, `\u003e`) || strings.Contains(text, `\u0026`) {
		t.Error("Schema() escapes HTML-sensitive characters")
	}
	for _, owner := range []*Validator{nil, {}, v} {
		_, err = owner.Schema("unknown-contract-v1")
		if category, known := fault.CategoryOf(err); !known || category != fault.NotFound {
			t.Errorf("Schema(unknown) error = %v, want NotFound", err)
		}
	}
}
