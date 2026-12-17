package arch

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func TestArchitectureMetadataAcceptsRepositoryGrowth(t *testing.T) {
	t.Run("snapshot file", testSnapshotFileGrowth)
	t.Run("aggregate and file count", testSnapshotCollectionGrowth)
	t.Run("model", testModelGrowth)
	t.Run("declaration", testDeclarationGrowth)
	t.Run("JSON depth", testMetadataJSONDepthGrowth)
}

func testSnapshotFileGrowth(t *testing.T) {
	content := `["package example"]` + strings.Repeat(" ", 512001)
	repo := fstest.MapFS{apiFixturePath: {Data: []byte(content)}}
	m := &Model{Packages: []Package{{Dir: "example", APIFiles: map[string][]string{"linux": {apiFixturePath}}}}}
	if err := m.loadAPIFiles(repo); err != nil {
		t.Fatal("valid snapshot was refused because of its size", err)
	}
	if got := m.Packages[0].API["linux"]; len(got) != 1 || got[0] != "package example" {
		t.Fatalf("snapshot = %v, want the declared package", got)
	}
}

func testSnapshotCollectionGrowth(t *testing.T) {
	repo := fstest.MapFS{}
	paths := make([]string, 70)
	content := []byte(`["package example"]` + strings.Repeat(" ", 499000))
	for i := range paths {
		paths[i] = fmt.Sprintf("implementations/architecture-api/example-%d.json", i)
		repo[paths[i]] = &fstest.MapFile{Data: content}
	}
	m := &Model{Packages: []Package{{Dir: "example", APIFiles: map[string][]string{"linux": paths}}}}
	if err := m.loadAPIFiles(repo); err != nil {
		t.Fatal("valid snapshot collection was refused because of its size", err)
	}
	if got := len(m.Packages[0].API["linux"]); got != len(paths) {
		t.Fatalf("declaration count = %d, want %d", got, len(paths))
	}
}

func testModelGrowth(t *testing.T) {
	content := `{"schema":"raes-go-architecture/v2"}` + strings.Repeat(" ", 4*1024*1024)
	if _, err := Load(fstest.MapFS{"model.json": {Data: []byte(content)}}, "model.json"); err != nil {
		t.Fatal("valid model was refused because of its size", err)
	}
}

func testDeclarationGrowth(t *testing.T) {
	m, repo := typedConsumerFixture("package example; type Value struct {}" + strings.Repeat(" ", 65537))
	if err := newConsumerTypes(m, repo).checkPackages(); err != nil {
		t.Fatal("valid consumer declaration was refused because of its size", err)
	}
}

func testMetadataJSONDepthGrowth(t *testing.T) {
	content := strings.Repeat("[", 129) + "0" + strings.Repeat("]", 129)
	if err := uniqueJSON(json.NewDecoder(strings.NewReader(content))); err != nil {
		t.Fatal("valid metadata JSON was refused because of its depth", err)
	}
}
