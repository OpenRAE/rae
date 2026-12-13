package language

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
)

func TestImportedDefinitionsWriteTheirModuleSource(t *testing.T) {
	local, err := json.Marshal(Definition{Name: "web", Path: "main.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	var record map[string]any
	if err = json.Unmarshal(local, &record); err != nil || record["path"] != "main.yaml" || record["module_id"] != nil {
		t.Fatalf("local = %s, %v", local, err)
	}
	imported, err := json.Marshal(Definition{Name: "web", Path: "main.yaml", Imported: &authoring.DeclarationSource{Path: "lib.yaml", ModuleID: "example/lib", ContentDigest: "sha256:x", Source: "registry", Namespace: []string{"lib"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(imported, &record); err != nil || record["path"] != "lib.yaml" || record["module_id"] != "example/lib" || record["source"] != "registry" {
		t.Fatalf("imported = %s, %v", imported, err)
	}
}
