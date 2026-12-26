package researchcapture

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type closureFixture struct{ root, proof, cache string }

func newClosureFixture(t *testing.T, rows string) closureFixture {
	t.Helper()
	f := closureFixture{root: t.TempDir(), proof: t.TempDir(), cache: t.TempDir()}
	for _, name := range []string{goSourceSumFile, "implementations/go/go.mod", "implementations/tooling/go/go.mod", "implementations/tooling/go/go.sum", "implementations/tooling/go/cmd/tool/main.go", "implementations/tooling/go/cmd/tool/data.txt"} {
		writeCaptureFile(t, f.root, name, []byte(name+"\n"))
	}
	rows = strings.NewReplacer("$ROOT", f.root, "$CACHE", f.cache).Replace(rows)
	writeCaptureFile(t, f.proof, crossingClosureFile, []byte(rows))
	writeCaptureFile(t, f.proof, "inputs.json", []byte(`{"compiler":"approved"}`))
	return f
}

func (f closureFixture) args() []string {
	return []string{"crossing", "closure", f.proof, f.cache}
}

const closureRows = `{"ImportPath":"example.org/tool","Dir":"$ROOT/implementations/tooling/go/cmd/tool","Module":{"Main":true,"Path":"example.org"},"GoFiles":["main.go"],"EmbedFiles":["data.txt"]}
{"ImportPath":"example.org/dep","Dir":"$CACHE/example.org/dep@v1.2.3/sub","Module":{"Path":"example.org/dep","Dir":"$CACHE/example.org/dep@v1.2.3"},"GoFiles":["dep.go"],"Imports":["a<b"]}
{"ImportPath":"fmt","Standard":true,"GoFiles":["print.go"]}
`

func TestCrossingClosureBindsTheBuildSources(t *testing.T) {
	t.Parallel()
	f := newClosureFixture(t, closureRows)
	captureSuccess(t, f.root, f.args()...)

	pins := map[string]string{}
	raw := readCaptureFile(t, f.proof, crossingClosureFile)
	if err := crossingClosurePins(t.Context(), raw, pins); err != nil {
		t.Fatal(err)
	}
	if len(pins) != 6 {
		t.Fatalf("project pins = %v", pins)
	}
	for name, got := range pins {
		if want := testFileDigest([]byte(name + "\n")); got != want {
			t.Errorf("%s digest = %s; want %s", name, got, want)
		}
	}
	record, err := crossingClosureBuildRecord(t.Context(), raw, nil)
	if err != nil || record["compiler"] != "approved" {
		t.Fatalf("build record = %v, %v", record, err)
	}
	if bytes.Count(raw, []byte("RAESBuildInputs")) != 1 || bytes.Count(raw, []byte("RAESProjectPins")) != 1 || !bytes.Contains(raw, []byte(`"a<b"`)) {
		t.Fatalf("bound closure = %s", raw)
	}
	want := "cache/download/example.org/dep/@v/v1.2.3.zip\x00example.org/dep@v1.2.3/sub/dep.go\x00"
	if got := string(readCaptureFile(t, f.proof, crossingCachePathsFile)); got != want {
		t.Fatalf("module cache paths = %q; want %q", got, want)
	}
}

func TestCrossingClosureRefusesForeignOrIncompleteSources(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string][2]string{
		"project source outside the checkout": {"$ROOT/implementations/tooling/go/cmd/tool", "/outside"},
		"escaping file name":                  {`"main.go"`, `"../../../../../../outside.go"`},
		"module outside the cache":            {`"Dir":"$CACHE/example.org/dep@v1.2.3"`, `"Dir":"/outside/dep@v1.2.3"`},
		"module without a version":            {`"Dir":"$CACHE/example.org/dep@v1.2.3"}`, `"Dir":"$CACHE/example.org/dep"}`},
		"missing source":                      {"main.go", "absent.go"},
		"damaged inventory":                   {`{"ImportPath":"fmt"`, `{"ImportPath":`},
	} {
		t.Run(name, func(t *testing.T) {
			f := newClosureFixture(t, strings.Replace(closureRows, edit[0], edit[1], 1))
			before := readCaptureFile(t, f.proof, crossingClosureFile)
			captureRefused(t, f.root, f.args()...)
			if !bytes.Equal(before, readCaptureFile(t, f.proof, crossingClosureFile)) {
				t.Error("a refusal changed the inventory")
			}
			if _, err := os.Stat(filepath.Join(f.proof, crossingCachePathsFile)); !os.IsNotExist(err) {
				t.Errorf("a refusal wrote the cache paths: %v", err)
			}
		})
	}
}
