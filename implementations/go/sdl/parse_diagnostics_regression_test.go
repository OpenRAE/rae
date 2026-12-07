package sdl_test

import (
	"errors"
	"testing"
	"testing/fstest"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

// TestRegressionEveryParseEntryPointReportsSourceDiagnostics keeps the three public
// parse entry points alike: a refused source carries its value-free parse
// diagnostics, with positions (issue #2083).
func TestRegressionEveryParseEntryPointReportsSourceDiagnostics(t *testing.T) {
	source := []byte("name: [x\n")
	files := fstest.MapFS{"bad.yaml": &fstest.MapFile{Data: source}}
	options := sdl.DefaultParseOptions()
	entries := map[string]func() error{
		"bytes": func() error { _, err := sdl.ParseWithContext(t.Context(), source, options); return err },
		"file":  func() error { _, err := sdl.ParseFileWithContext(t.Context(), files, "bad.yaml", options); return err },
		"context": func() error {
			_, err := sdl.ParseSourceWithContext(t.Context(), sdl.SourceContext{Root: "bad.yaml", FS: files}, options)
			return err
		},
	}
	for name, parse := range entries {
		t.Run(name, func(t *testing.T) {
			var findings diagnostic.Error
			if err := parse(); !errors.As(err, &findings) {
				t.Fatalf("error %T carries no diagnostics", err)
			}
			rows := findings.Diagnostics()
			if len(rows) == 0 || rows[0].Stage != "parse" || rows[0].Range == nil || rows[0].Range.StartLine < 1 {
				t.Fatalf("diagnostics = %+v", rows)
			}
		})
	}
}
