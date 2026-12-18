package arch

import (
	"encoding/json"
	"io/fs"
	"testing"
	"testing/fstest"
)

const apiFixturePath = "implementations/architecture-api/example-01.json"

type snapshotReadCounter struct {
	fs.FS

	opens map[string]int
}

func (c snapshotReadCounter) Open(name string) (fs.File, error) {
	c.opens[name]++
	return c.FS.Open(name)
}

func TestSharedSnapshotsAreReadOnceAndKeepIndependentPackageLists(t *testing.T) {
	const name = "implementations/architecture-api/shared.json"
	repo := snapshotReadCounter{
		FS:    fstest.MapFS{name: {Data: []byte(`["shared declaration"]`)}},
		opens: map[string]int{},
	}
	m := &Model{Packages: []Package{
		{Dir: "first", APIFiles: map[string][]string{"linux": {name, name}}},
		{Dir: "second", APIFiles: map[string][]string{"linux": {name}}},
	}}
	if err := m.loadAPIFiles(repo); err != nil {
		t.Fatal(err)
	}
	if got := repo.opens[name]; got != 1 {
		t.Errorf("shared snapshot opens = %d, want 1", got)
	}
	if got := len(m.Packages[0].API["linux"]); got != 2 {
		t.Fatalf("first package declarations = %d, want 2", got)
	}
	m.Packages[0].API["linux"][0] = "changed"
	if got := m.Packages[1].API["linux"][0]; got != "shared declaration" {
		t.Errorf("second package declaration = %q, want the original declaration", got)
	}
}

func TestAPIFileSnapshotsRetainExactComparison(t *testing.T) {
	m := &Model{Packages: []Package{{Dir: "example", APIFiles: map[string][]string{"linux": {apiFixturePath}}}}}
	repo := fstest.MapFS{apiFixturePath: {Data: []byte(`["package example","type example.Value constraints[] string"]`)}}
	if err := m.loadAPIFiles(repo); err != nil {
		t.Fatal(err)
	}
	actual := API{"example": {"linux": {"package example", "type example.Value constraints[] string"}}}
	if findings := m.CheckAPI(actual); len(findings) != 0 {
		t.Fatal(findings)
	}
	actual["example"]["linux"][1] = "type example.Value constraints[] int"
	if len(m.CheckAPI(actual)) != 1 {
		t.Fatal("changed declarations escaped comparison")
	}
	// The same data is accepted through the strict model loader.
	model := validModel()
	model.Packages[0].API = nil
	model.Packages[0].APIFiles = map[string][]string{"linux": {apiFixturePath}}
	raw, err := json.Marshal(model)
	if err != nil {
		t.Fatal(err)
	}
	repo["model.json"] = &fstest.MapFile{Data: raw}
	loaded, err := Load(repo, "model.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Packages[0].API["linux"]) != 2 {
		t.Fatal("snapshot was not expanded")
	}
}

func TestAPIFileSnapshotsRefuseUnsafeAndMalformedInput(t *testing.T) {
	for _, test := range []struct{ name, path, content string }{
		{"traversal", "implementations/architecture-api/../private.json", `["package x"]`},
		{"absolute", "/implementations/architecture-api/x.json", `["package x"]`},
		{"outside", "docs/x.json", `["package x"]`},
		{"wrong extension", "implementations/architecture-api/x.txt", `["package x"]`},
		{"missing", apiFixturePath, ""},
		{"malformed", apiFixturePath, "["},
		{"wrong root", apiFixturePath, `{}`},
		{"null", apiFixturePath, `null`},
		{"empty", apiFixturePath, `[]`},
		{"wrong member", apiFixturePath, `[12]`},
		{"trailing", apiFixturePath, `["package x"] []`},
	} {
		t.Run(test.name, func(t *testing.T) {
			repo := fstest.MapFS{}
			if test.content != "" {
				repo[test.path] = &fstest.MapFile{Data: []byte(test.content)}
			}
			if _, err := readAPIFile(repo, test.path); err == nil {
				t.Fatal("accepted invalid snapshot")
			}
		})
	}
}

func TestAPIFileSnapshotsRefuseAmbiguousDeclarations(t *testing.T) {
	for _, pkg := range []Package{
		{API: map[string][]string{}, APIFiles: map[string][]string{"linux": {apiFixturePath}}},
		{APIFiles: map[string][]string{"linux": {}}},
	} {
		m := &Model{Packages: []Package{pkg}}
		if err := m.loadAPIFiles(fstest.MapFS{}); err == nil {
			t.Fatal("accepted ambiguous snapshot declaration")
		}
	}
}

func TestSharedAPIFragmentsPreserveExactClosuresAndDuplicates(t *testing.T) {
	const sharedPath = "implementations/architecture-api/shared.json"
	const firstPath = "implementations/architecture-api/first.json"
	const secondPath = "implementations/architecture-api/second.json"
	repo := fstest.MapFS{
		sharedPath: {Data: []byte(`["type common.Value constraints[] string"]`)},
		firstPath:  {Data: []byte(`["package first"]`)},
		secondPath: {Data: []byte(`["package second"]`)},
	}
	model := &Model{Packages: []Package{
		{Dir: "first", APIFiles: map[string][]string{"linux": {sharedPath, firstPath}}},
		{Dir: "second", APIFiles: map[string][]string{"linux": {secondPath, sharedPath}}},
	}}
	actual := API{
		"first":  {"linux": {"package first", "type common.Value constraints[] string"}},
		"second": {"linux": {"package second", "type common.Value constraints[] string"}},
	}
	if err := model.loadAPIFiles(repo); err != nil {
		t.Fatal(err)
	}
	if findings := model.CheckAPI(actual); len(findings) != 0 {
		t.Fatal("shared fragments changed the exact API", findings)
	}
	actual["first"]["linux"][1] = "type common.Value constraints[] int"
	if len(model.CheckAPI(actual)) != 1 {
		t.Fatal("shared storage hid a declaration change")
	}
	actual["first"]["linux"][1] = "type common.Value constraints[] string"
	for index := range model.Packages {
		model.Packages[index].API = nil
	}
	model.Packages[0].APIFiles["linux"] = append(model.Packages[0].APIFiles["linux"], sharedPath)
	if err := model.loadAPIFiles(repo); err != nil {
		t.Fatal(err)
	}
	if len(model.CheckAPI(actual)) != 1 {
		t.Fatal("shared storage erased a duplicate declaration")
	}
}
