package authoring

import (
	"bytes"
	"testing"
)

func TestTransformationRejectsInvalidRequestAndLossPolicyWithoutChangingSource(t *testing.T) {
	parser := operationParser(t)
	source := operationDocument(t, parser, "name: example\nnodes: {host: {type: compute}}\n")
	document, _, err := parser.Validate(source)
	if err != nil {
		t.Fatal(err)
	}
	before := document.JSON()
	const rename = `"operation_profile":"rename-sdl-declaration/v1"`
	const remove = `"operation_profile":"remove-sdl-declaration/v1"`
	const target = `"request":{"target_address":"nodes.host"}`
	const renameTarget = `"request":{"target_address":"nodes.host","new_local_name":"next"}`
	for _, test := range []struct{ name, request string }{
		{"wrong request carrier", `{` + rename + `,"request":[]}`},
		{"unknown operation", `{"operation_profile":"unregistered/v1",` + target + `}`},
		{"rename missing name", `{` + rename + `,` + target + `}`},
		{"invalid local name", `{` + rename + `,"request":{"target_address":"nodes.host","new_local_name":"Upper"}}`},
		{"empty local name", `{` + rename + `,"request":{"target_address":"nodes.host","new_local_name":""}}`},
		{"unchosen policy field", `{` + remove + `,` + target + `,"policy":{"extra":true}}`},
		{"unsorted loss kinds", `{` + remove + `,` + target + `,"policy":{"allowed_loss_kinds":["semantic-omission","declaration-removed"]}}`},
		{"duplicate loss kind", `{` + remove + `,` + target + `,"policy":{"allowed_loss_kinds":["declaration-removed","declaration-removed"]}}`},
		{"unknown loss kind", `{` + remove + `,` + target + `,"policy":{"allowed_loss_kinds":["other"]}}`},
		{"loss on rename", `{` + rename + `,` + renameTarget + `,"policy":{"allowed_loss_kinds":["declaration-removed"]}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, report, err := parser.Transform(document, []byte(test.request))
			if err == nil || result != nil || report != nil {
				t.Fatalf("invalid request reached transformation: %v", err)
			}
			if !bytes.Equal(document.JSON(), before) {
				t.Fatal("invalid request changed the source")
			}
		})
	}
	if result, report, err := parser.Transform(source, []byte(`{`+rename+`,`+renameTarget+`}`)); err == nil || result != nil || report != nil {
		t.Fatalf("unvalidated source reached transformation: %v", err)
	}
}
