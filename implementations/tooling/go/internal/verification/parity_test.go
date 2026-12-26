package verification

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParityEventsRequireEachTestToPass(t *testing.T) {
	const pass = `{"Action":"pass","Test":"TestCorpus"}` + "\n"
	seen := observeParity(strings.NewReader(`{"Action":"start"}` + "\n" + pass))
	if seen.passed != 1 || len(seen.findings) != 0 || seen.err != nil {
		t.Fatalf("complete events = %+v", seen)
	}
	for _, action := range []string{"fail", "skip"} {
		seen = observeParity(strings.NewReader(pass + `{"Action":"` + action + `","Test":"TestCorpus/one"}` + "\n"))
		if len(seen.findings) != 1 || seen.findings[0].Message != "TestCorpus/one" {
			t.Fatalf("a %s event is absent: %+v", action, seen)
		}
	}
	if seen = observeParity(strings.NewReader(pass + "{")); seen.err == nil {
		t.Fatal("damaged events were admitted")
	}
	if seen = observeParity(strings.NewReader(strings.Repeat(`{"Action":"fail","Test":"T"}`+"\n", 2*parityFailures))); len(seen.findings) != parityFailures {
		t.Fatalf("%d failures were retained", len(seen.findings))
	}
}

func TestParityCompositionKeepsTheHarnessOutsideTheModule(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, productDir+"/go.mod", "module example.com/product\n")
	write(t, dir, parityHarness+"/corpus.go", "package parity\n")
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	r := runner{root: root, dir: dir, scratch: t.TempDir()}
	if got := r.composeParity(t.Context()); got.ExitCode != 0 {
		t.Fatalf("composition failed: %+v", got)
	}
	for _, name := range []string{"go.mod", parityPackage + "/corpus.go"} {
		if _, err := os.Stat(filepath.Join(r.parityModule(), name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("RAES_TEST_Z3", "")
	if got := r.parityCorpus(t.Context()); got.ExitCode == 0 {
		t.Fatal("a missing solver was admitted")
	}
	if got := r.paritySemantics(t.Context()); got.ExitCode == 0 {
		t.Fatal("a missing semantic recording was admitted")
	}
	write(t, dir, productDir+"/"+parityPackage+"/corpus.go", "package parity\n")
	r.scratch = t.TempDir()
	if got := r.composeParity(t.Context()); got.ExitCode == 0 {
		t.Fatal("a harness in the SDL module was admitted")
	}
}
