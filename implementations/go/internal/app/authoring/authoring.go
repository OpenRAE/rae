// Package authoring provides the services of the MCP authoring tools. Each
// service returns the text of its tool. Adapters bind arguments only.
//
// A service returns an error only for an unexpected failure. Invalid input is
// a normal tool result.
package authoring

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/app/resources"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/authoring"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/language"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// maxInputBytes bounds the text of each SDL authoring, inspection and
// operation request. 64 KiB holds the largest bundled example with headroom.
const maxInputBytes = 64 << 10

// Options supplies application inputs that are not SDL semantics.
type Options struct {
	// Release is the apparatus version that the reference manifests report.
	Release string
}

// Service holds immutable owners. It is safe for concurrent requests.
type Service struct {
	options   Options
	resources fs.FS
	parser    *authoring.Parser
	language  *language.Service
	manifest  binding.BackendManifestV2
	surface   string
	// completeness is the packaged intended-use catalog, read once.
	completeness completenessCatalog
}

// New loads the packaged owners and resources once.
func New(options Options) (*Service, error) {
	files, err := resources.Open()
	if err != nil {
		return nil, err
	}
	parser, err := authoring.New(source.DefaultLimits())
	if err != nil {
		return nil, err
	}
	editor, err := language.New(parser)
	if err != nil {
		return nil, err
	}
	manifest, err := stub.ManifestWithVersion(stub.DefaultOptions(), options.Release)
	if err != nil {
		return nil, err
	}
	surface, err := surfaceText()
	if err != nil {
		return nil, err
	}
	completeness, err := loadCompleteness()
	if err != nil {
		return nil, err
	}
	return &Service{options: options, resources: files, parser: parser, language: editor, manifest: manifest, surface: surface, completeness: completeness}, nil
}

// jsonText writes a value as the reference tools do: sorted keys, two-space
// indentation and ASCII escapes.
func jsonText(value any) (string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sorted, err := canonjson.Sorted(raw, true)
	if err != nil {
		return "", err
	}
	var indented bytes.Buffer
	if err = json.Indent(&indented, sorted, "", "  "); err != nil {
		return "", err
	}
	return indented.String(), nil
}

// utf8Size counts text as UTF-8 with each invalid sequence replaced, as the
// reference does before it compares a size with a limit.
func utf8Size(values ...string) int {
	size := 0
	for _, value := range values {
		for len(value) > 0 {
			r, width := utf8.DecodeRuneInString(value)
			if r == utf8.RuneError && width == 1 {
				size += len(string(utf8.RuneError))
			} else {
				size += width
			}
			value = value[width:]
		}
	}
	return size
}

// stageDiagnostic is one free-text finding of a tool stage.
type stageDiagnostic struct {
	Stage    string `json:"stage"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

func textDiagnostics(stage string, messages ...string) []any {
	result := make([]any, 0, len(messages))
	for _, message := range messages {
		result = append(result, stageDiagnostic{Stage: stage, Severity: termError, Message: message})
	}
	return result
}

func invalidStage(stage string, diagnostics []any) map[string]any {
	return map[string]any{termStatus: termInvalid, termStage: stage, termDiagnostics: diagnostics}
}

// sizeRefusal returns the JSON refusal of an oversized request, or "".
func sizeRefusal(values ...string) (string, error) {
	if utf8Size(values...) <= maxInputBytes {
		return "", nil
	}
	return jsonText(invalidStage("input", textDiagnostics("input", "INPUT TOO LARGE - limit is 65536 bytes.")))
}

const tooLarge = "INPUT TOO LARGE — limit is 65536 bytes."

func asIngress(err error, target **ingress.Error) bool { return errors.As(err, target) }

// unmarshal decodes JSON and keeps numbers exact.
func unmarshal(raw []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(target)
}

// pyText renders a decoded scalar as the reference text formatting does.
func pyText(value any) string {
	switch typed := value.(type) {
	case nil:
		return "None"
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case string:
		return typed
	case json.Number:
		return typed.String()
	default:
		raw, err := json.Marshal(typed)
		if err != nil {
			// Decoded JSON values always encode; keep a readable fallback.
			return fmt.Sprint(typed)
		}
		return string(raw)
	}
}

// errGuidanceShape reports a damaged packaged resource.
var errGuidanceShape = errors.New("authoring resource has an invalid shape")
