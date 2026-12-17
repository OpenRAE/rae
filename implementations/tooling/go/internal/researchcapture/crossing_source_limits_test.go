package researchcapture

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCrossingCompiledModuleSourcesUseTheirOwnBound(t *testing.T) {
	root := t.TempDir()
	const name, version = "example.org/large", "v1.0.0"
	checksum, entries := largeModuleArchive(t, root, name, version)
	store := openRetainedStore(t, root, testFormalFamily)
	module := &buildModule{Path: name, Version: version, Sum: checksum, Dir: filepath.Join(root, name+"@"+version)}
	file := filepath.Join(module.Dir, "generated.go")
	writeCaptureFile(t, module.Dir, "generated.go", []byte(entries["generated.go"]))
	builder := nativeBuildInputs{store: store, opts: captureOptions{moduleCache: root}, modules: map[[4]string]document{}}
	if err := builder.moduleInput(module, file); err == nil {
		t.Fatal("existing preparation admitted a source above its original bound")
	}
	store.moduleFileLimit = 16 << 20
	builder.store = store
	if err := builder.moduleInput(module, file); err != nil {
		t.Fatal("crossing rejected a bounded generated module source", err)
	}
	identity := [4]string{name, version, checksum, "generated.go"}
	rows := []any{builder.modules[identity]}
	locks := map[[3]string]bool{{name, version, checksum}: true}
	if _, err := store.readModuleSources(locks, rows, sourceLimit); err != nil {
		t.Fatal("crossing source did not authenticate against its module archive", err)
	}
	legacy := store
	legacy.moduleFileLimit = 0
	if _, err := legacy.readModuleSources(locks, rows, sourceLimit); err == nil {
		t.Fatal("existing inventory validation lost its original file bound")
	}
	if _, err := store.readModuleSources(locks, rows, len(entries["generated.go"])-1); err == nil {
		t.Fatal("crossing source exceeded the aggregate source budget")
	}
	if err := os.Truncate(file, (16<<20)+1); err != nil {
		t.Fatal(err)
	}
	builder.modules = map[[4]string]document{}
	if err := builder.moduleInput(module, file); err == nil {
		t.Fatal("crossing admitted a source above its fixed module-file bound")
	}
}
