package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// workspace is the contained directory of one operator-supplied source.
type workspace struct {
	files fs.FS
	name  string
	root  *os.Root
}

func (w workspace) close() { _ = w.root.Close() }

// files opens the directory of an operator-supplied source as a contained
// filesystem, as the reference bounds local imports to the root's directory.
// A source-derived path or symlink cannot leave that directory. The caller
// closes the workspace.
func (c call) files(name string) (workspace, error) {
	absolute, err := filepath.Abs(c.path(name))
	if err != nil {
		return workspace{}, err
	}
	root, err := os.OpenRoot(filepath.Dir(absolute))
	if err != nil {
		return workspace{}, fault.New(fault.Operational, "workspace-unreadable", err)
	}
	return workspace{files: root.FS(), name: filepath.Base(absolute), root: root}, nil
}

// writeJSON writes a value as the reference does: sorted keys, two-space
// indentation, ASCII escapes and a final newline.
func (c call) writeJSON(value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return c.writeJSONBytes(raw)
}

func (c call) writeJSONBytes(raw []byte) error {
	sorted, err := canonjson.Sorted(raw, true)
	if err != nil {
		return err
	}
	var indented bytes.Buffer
	if err = json.Indent(&indented, sorted, "", "  "); err != nil {
		return err
	}
	indented.WriteByte('\n')
	_, err = c.streams.Out.Write(indented.Bytes())
	return err
}

// failureName returns the value-free name of a failure: its stable code, or
// its fault category.
func failureName(err error) string {
	var coded interface{ Code() string }
	if errors.As(err, &coded) && coded.Code() != "" {
		return coded.Code()
	}
	if category, known := fault.CategoryOf(err); known {
		return category.String()
	}
	return "error"
}

// classified reports whether err is an expected refusal of the given
// categories.
func classified(err error, categories ...fault.Category) bool {
	category, known := fault.CategoryOf(err)
	return known && slices.Contains(categories, category)
}

// compileDetail renders a stable, value-free description of an SDL refusal:
// diagnostic codes and positions for a parse failure, counts for validation
// and instantiation failures, and the failure kind otherwise. It never
// renders a message, a source snippet or an authored value.
func compileDetail(err error) string {
	if classified(err, fault.Operational) {
		return "an SDL module import could not be fetched or cached (" + failureName(err) + ")"
	}
	var findings diagnostic.Error
	if !errors.As(err, &findings) {
		return "SDL compilation failed (" + failureName(err) + ")"
	}
	rows := findings.Diagnostics()
	var markers []string
	for _, row := range rows {
		if row.Stage == "parse" && row.Range != nil && len(markers) < 10 {
			markers = append(markers, fmt.Sprintf("%s@%d:%d", row.Code, row.Range.StartLine, row.Range.StartColumn))
		}
	}
	switch {
	case len(markers) > 0:
		return "SDL parse failed [" + strings.Join(markers, ", ") + "]"
	case len(rows) > 0 && strings.Contains(rows[0].Stage, "instantiat"):
		return counted(len(rows), "SDL instantiation error")
	case len(rows) > 0 && strings.Contains(rows[0].Stage, "validat"):
		return counted(len(rows), "SDL validation error")
	default:
		return "SDL compilation failed (" + failureName(err) + ")"
	}
}

func counted(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", count, noun)
}

// output writes the text output of a leaf. A failed write is an unexpected
// failure, so the host never receives success after lost output.
func (c call) output(ctx context.Context, leaf, text string) int {
	if _, err := io.WriteString(c.streams.Out, text); err != nil {
		return unexpected(ctx, []string{leaf}, err)
	}
	return 0
}
