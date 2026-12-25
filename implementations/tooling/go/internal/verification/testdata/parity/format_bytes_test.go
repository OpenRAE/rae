package parity

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
)

type formatOracle struct {
	Name     string `json:"name"`
	Accepted bool   `json:"accepted"`
	Content  string `json:"content"`
}

// CI records exact bytes with the unchanged Python formatter. The ordinary
// corpus stores decoded stdout; this check retains byte-level compatibility.
func TestFormatterBytes(t *testing.T) {
	path := os.Getenv("RAES_FORMAT_BYTE_ORACLE")
	if path == "" {
		t.Skip("CI supplies the independent Python byte oracle")
	}
	rows := loadFormatOracle(t, path)
	byName := formatterCases(t)
	if os.Getenv("CI") == "true" && len(rows) != len(byName) {
		t.Fatal("CI byte oracle does not cover every formatter case")
	}
	if len(rows) == 0 {
		t.Fatal("empty formatter oracle")
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.Name] {
			t.Fatal("duplicate formatter oracle case")
		}
		seen[row.Name] = true
		t.Run(row.Name, func(t *testing.T) {
			c, present := byName[row.Name]
			if !present {
				t.Fatal("byte oracle has no corpus case")
			}
			checkFormatBytes(t, c, row)
		})
	}
}
func checkFormatBytes(t *testing.T, c Case, want formatOracle) {
	t.Helper()
	c.Args = formatterOutputArgs(c.Args)
	err := executeCase(t.Context(), c, func(_ string, code int, stdout []byte, _ map[string]any) error {
		if (code == 0) != want.Accepted {
			t.Fatalf("accepted=%v, want %v (status %d)", code == 0, want.Accepted, code)
		}
		if code == 0 {
			if diff := cmp.Diff(want.Content, string(stdout)); diff != "" {
				t.Errorf("formatter bytes (-want +got):\n%s", diff)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// formatterOutputArgs removes --check and --write before the option end. The
// oracle records the formatter bytes of the source whatever the mode is; the
// ordinary corpus checks the status and output of each mode.
func formatterOutputArgs(args []string) []string {
	result := make([]string, 0, len(args))
	options := true
	for _, arg := range args {
		if arg == "--" {
			options = false
		}
		if options && (arg == "--check" || arg == "--write") {
			continue
		}
		result = append(result, arg)
	}
	return result
}

func loadFormatOracle(t *testing.T, path string) []formatOracle {
	t.Helper()
	//nolint:gosec // The CI/test command supplies this local oracle path; SDL cannot set it.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows []formatOracle
	if err = json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}
func formatterCases(t *testing.T) map[string]Case {
	t.Helper()
	cases, err := loadTestCases()
	if err != nil {
		t.Fatal(err)
	}
	result := map[string]Case{}
	for _, c := range cases {
		if c.Key() == "cli sdl format" {
			result[c.Name] = c
		}
	}
	return result
}
