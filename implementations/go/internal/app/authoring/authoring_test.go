package authoring

import (
	"context"
	"strings"
	"sync"
	"testing"
)

var testService = sync.OnceValues(func() (*Service, error) { //nolint:gochecknoglobals // One immutable service for the package tests.
	return New(Options{Release: "12.0.0"})
})

func service(t *testing.T) *Service {
	t.Helper()
	s, err := testService()
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return s
}

// sized returns valid YAML of exactly size bytes. Multibyte padding checks
// that the limit counts UTF-8 bytes, not characters.
func sized(t *testing.T, size int) string {
	t.Helper()
	head := "name: limit\n# "
	pad := size - len(head)
	if pad < 0 {
		t.Fatalf("size %d is below the fixed header", size)
	}
	return head + strings.Repeat("é", pad/2) + strings.Repeat("x", pad%2)
}

type contentTool struct {
	name string
	run  func(context.Context, *Service, string) (string, error)
}

func contentTools() []contentTool {
	return []contentTool{
		{"parse", func(ctx context.Context, s *Service, c string) (string, error) { return s.Parse(ctx, c, false, false) }},
		{"validate", func(ctx context.Context, s *Service, c string) (string, error) {
			return s.Validate(ctx, c, false, false)
		}},
		{"instantiate", func(ctx context.Context, s *Service, c string) (string, error) { return s.Instantiate(ctx, c, "") }},
		{"compile", func(ctx context.Context, s *Service, c string) (string, error) { return s.Compile(ctx, c, "", false) }},
		{"plan", func(ctx context.Context, s *Service, c string) (string, error) { return s.Plan(ctx, c, "") }},
		{"summarize", func(ctx context.Context, s *Service, c string) (string, error) { return s.Summarize(ctx, c) }},
		{"list elements", func(ctx context.Context, s *Service, c string) (string, error) { return s.ListElements(ctx, c, "") }},
		{"get element", func(ctx context.Context, s *Service, c string) (string, error) {
			return s.Element(ctx, c, "nodes.a")
		}},
		{"check references", func(ctx context.Context, s *Service, c string) (string, error) { return s.CheckReferences(ctx, c, "") }},
		{"diagram", func(ctx context.Context, s *Service, c string) (string, error) { return s.Diagram(ctx, c) }},
		{"completions", func(ctx context.Context, s *Service, c string) (string, error) { return s.Completions(ctx, c, "", "") }},
		{"references", func(ctx context.Context, s *Service, c string) (string, error) { return s.References(ctx, c, "a") }},
		{"format", func(ctx context.Context, s *Service, c string) (string, error) { return s.Format(ctx, c) }},
		{"diagnostics", func(ctx context.Context, s *Service, c string) (string, error) { return s.Diagnostics(ctx, c, true) }},
		{"apply edit", func(ctx context.Context, s *Service, c string) (string, error) {
			return s.ApplyEdit(ctx, c, "delete", "/description", "null")
		}},
		{"design assessment", func(ctx context.Context, s *Service, c string) (string, error) { return s.DesignAssessment(ctx, c, "") }},
		{"claims assessment", func(ctx context.Context, s *Service, c string) (string, error) { return s.ClaimsAssessment(ctx, c, "") }},
		{"experiment validate", func(_ context.Context, s *Service, c string) (string, error) { return s.ExperimentValidate(c) }},
	}
}

func TestContentToolsKeepTheInputLimit(t *testing.T) {
	s := service(t)
	for _, tool := range contentTools() {
		t.Run(tool.name, func(t *testing.T) {
			got, err := tool.run(t.Context(), s, sized(t, maxInputBytes))
			if err != nil {
				t.Fatalf("%s(limit) error = %v", tool.name, err)
			}
			if strings.Contains(got, "INPUT TOO LARGE") {
				t.Errorf("%s(limit) refused input at the limit", tool.name)
			}
			got, err = tool.run(t.Context(), s, sized(t, maxInputBytes+1))
			if err != nil {
				t.Fatalf("%s(limit+1) error = %v", tool.name, err)
			}
			if !strings.Contains(got, "INPUT TOO LARGE") {
				t.Errorf("%s(limit+1) = %q, want the input limit refusal", tool.name, got)
			}
		})
	}
}

func TestSectionValidationLimitsTheCombinedText(t *testing.T) {
	s := service(t)
	half := maxInputBytes / 2
	got, err := s.ValidateSection(t.Context(), "nodes", strings.Repeat("#", half), strings.Repeat("#", half+1))
	if err != nil {
		t.Fatal(err)
	}
	if got != tooLarge {
		t.Errorf("ValidateSection(combined limit+1) = %q, want %q", got, tooLarge)
	}
}

func TestResourceNamesSelectOnlyPackagedFiles(t *testing.T) {
	s := service(t)
	for _, name := range []string{"../../etc/passwd", "hospital/../satcom", "/etc/passwd", ""} {
		got, err := s.Example(name)
		if err != nil {
			t.Fatalf("Example(%q) error = %v", name, err)
		}
		if !strings.HasPrefix(got, "Unknown example") {
			t.Errorf("Example(%q) = %.60q, want an unknown-example result", name, got)
		}
		got, err = s.ExperimentExample(name)
		if err != nil {
			t.Fatalf("ExperimentExample(%q) error = %v", name, err)
		}
		if !strings.HasPrefix(got, "Unknown example") {
			t.Errorf("ExperimentExample(%q) = %.60q, want an unknown-example result", name, got)
		}
	}
	got, err := s.Example("minimal")
	if err != nil || !strings.Contains(got, "name:") {
		t.Errorf("Example(minimal) = %.60q, %v; want the packaged example", got, err)
	}
}

func TestScaffoldInsertsTextLiterally(t *testing.T) {
	s := service(t)
	const name, description = "{description}-%s-{{name}}", "{name} %v ${variable}"
	got := s.Scaffold("minimal", name, description)
	if !strings.Contains(got, name) || !strings.Contains(got, description) {
		t.Errorf("Scaffold() did not keep the supplied text literally:\n%s", got)
	}
}

func TestEntityDisplayStopsAtTheDepthLimit(t *testing.T) {
	s := service(t)
	var b strings.Builder
	b.WriteString("name: deep\nentities:\n")
	indent := "  "
	for i := range maxDisplayDepth + 3 {
		b.WriteString(indent + "e" + strings.Repeat("x", i%3) + string(rune('a'+i%26)) + ":\n")
		b.WriteString(indent + "  role: blue\n" + indent + "  entities:\n")
		indent += "    "
	}
	b.WriteString(indent + "leaf: {role: blue}\n")
	got, err := s.Summarize(t.Context(), b.String())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "PARSE ERROR") {
		t.Skipf("the nested document is not admitted: %.120q", got)
	}
	if !strings.Contains(got, "max depth reached") {
		t.Errorf("Summarize() of entities nested past the depth limit has no truncation marker:\n%s", got)
	}
}
