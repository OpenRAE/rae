package parity

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/OpenRAE/rae/implementations/go/internal/adapter/cli"
	"github.com/OpenRAE/rae/implementations/go/internal/adapter/mcp"
	"github.com/OpenRAE/rae/implementations/go/internal/sdl/source"
)

// recordedReleaseVersion is the release version of the frozen recording.
// Version selection is an application input, not adapter behavior.
const recordedReleaseVersion = "0.15.0"

// commandRunner runs a recorded raes leaf call through the production leaf
// adapter in a private working directory. It then applies the recorder's
// projection to standard output and the generated files.
func commandRunner() Runner {
	return func(ctx context.Context, c Case) (json.RawMessage, error) {
		var result map[string]any
		err := executeCase(ctx, c, func(dir string, code int, stdout []byte, generated map[string]any) error {
			projected, err := projectStdout(c, code, stdout)
			if err != nil {
				return err
			}
			if err = collectGenerated(c, dir, generated); err != nil {
				return err
			}
			result = map[string]any{"exit_code": code, "stdout": projected}
			if len(generated) > 0 {
				result["generated_files"] = generated
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return json.Marshal(result)
	}
}

// executeCase materializes the case, runs its setup and its leaf, and passes
// the working directory, the exit status, standard output and the setup's
// generated files to inspect before it removes the directory.
func executeCase(ctx context.Context, c Case, inspect func(dir string, code int, stdout []byte, generated map[string]any) error) error {
	work, err := os.MkdirTemp("", "rae-command-parity-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()
	dir := filepath.Join(work, "case")
	if err = materialize(dir, c.Files); err != nil {
		return err
	}
	host := cli.Host{Dir: dir, Release: recordedReleaseVersion, Cache: filepath.Join(work, "cache"), Solver: func() (string, error) {
		if path := os.Getenv("RAES_TEST_Z3"); path != "" {
			return path, nil
		}
		return "", errors.New("RAES_TEST_Z3 is not set")
	}}
	leaves := cli.Leaves(host)
	generated := map[string]any{}
	if err = runSetup(ctx, leaves, c.Files); err != nil {
		return err
	}
	// Runtime and conformance corpus leaves retain direct executable coverage.
	// Authoring replays share one process and use its production root dispatcher.
	if len(c.Args) > 0 && (c.Args[0] == runtimeCommand || c.Args[0] == "conformance") {
		code, stdout, runErr := runComposedConsole(ctx, dir, c.Args, c.Files["stdin.bin"])
		if runErr != nil {
			return runErr
		}
		return inspect(dir, code, stdout, generated)
	}
	result, err := runCorpusConsole(ctx, dir, c.Args, c.Files["stdin.bin"])
	if err != nil {
		return err
	}
	return inspect(dir, result.Code, result.Stdout, generated)
}

// runLeaf finds the leaf whose path prefixes args and runs it.
func runLeaf(ctx context.Context, leaves []cli.Leaf, args []string, stdin []byte) (int, []byte, error) {
	for _, leaf := range leaves {
		if len(args) >= len(leaf.Path) && slices.Equal(args[:len(leaf.Path)], leaf.Path) {
			var out, errOut bytes.Buffer
			code := leaf.Run(ctx, args[len(leaf.Path):], cli.Streams{In: bytes.NewReader(stdin), Out: &out, Err: &errOut})
			return code, out.Bytes(), nil
		}
	}
	return 0, nil, errors.New("command runner: no leaf for the arguments")
}

// materialize writes the case files and the key files that the case recipes
// derive.
func materialize(dir string, files map[string][]byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	written := maps.Clone(files)
	if raw, present := files["input-recipes.json"]; present {
		keys, err := keyRecipes(raw)
		if err != nil {
			return err
		}
		maps.Copy(written, keys)
	}
	for name, content := range written {
		if !fs.ValidPath(name) {
			return fs.ErrInvalid
		}
		target := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(target, content, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func keyRecipes(raw []byte) (map[string][]byte, error) {
	var recipes map[string]struct {
		Kind string `json:"kind"`
		Seed string `json:"seed_id"`
	}
	if err := json.Unmarshal(raw, &recipes); err != nil {
		return nil, err
	}
	keys := map[string][]byte{}
	for name, recipe := range recipes {
		switch recipe.Kind {
		case "invalid-key":
			keys[name] = []byte("not a private key\n")
		case "public-test-ed25519":
			seed := sha256.Sum256([]byte(recipe.Seed))
			encoded, err := x509.MarshalPKCS8PrivateKey(ed25519.NewKeyFromSeed(seed[:]))
			if err != nil {
				return nil, err
			}
			keys[name] = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: encoded})
		default:
			return nil, fs.ErrInvalid
		}
	}
	return keys, nil
}

// runSetup runs the recorded preparation commands, which resolve lockfiles.
func runSetup(ctx context.Context, leaves []cli.Leaf, files map[string][]byte) error {
	raw, present := files["setup.json"]
	if !present {
		return nil
	}
	var setup struct {
		Commands [][]string `json:"commands"`
	}
	if err := json.Unmarshal(raw, &setup); err != nil {
		return err
	}
	for _, args := range setup.Commands {
		if len(args) < 3 || args[0] != "sdl" || args[1] != termResolve {
			return fs.ErrInvalid
		}
		// A refused setup resolve writes no lockfile; the recorded command
		// then observes its absence. The workspace inventory records what
		// each command wrote.
		if _, _, err := runLeaf(ctx, leaves, args, nil); err != nil {
			return err
		}
	}
	return nil
}

// collectGenerated inventories each JSON file in the case workspace that the
// setup and the command created or changed, whatever the exit status, as the
// recorder does.
func collectGenerated(c Case, dir string, generated map[string]any) error {
	return filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".json") {
			return err
		}
		relative, err := filepath.Rel(dir, name)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		raw, err := os.ReadFile(name) //nolint:gosec // The walk stays below the private case directory.
		if err != nil {
			return err
		}
		if original, present := c.Files[relative]; present && bytes.Equal(original, raw) {
			return nil
		}
		var payload any
		if err = json.Unmarshal(raw, &payload); err != nil {
			return err
		}
		generated[relative] = payload
		return nil
	})
}

// optionValue returns the last value of a long option in args.
func optionValue(args []string, name string) string {
	value := ""
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			break
		}
		if args[i] == name && i+1 < len(args) {
			value = args[i+1]
			i++
		} else if after, ok := strings.CutPrefix(args[i], name+"="); ok {
			value = after
		}
	}
	return value
}

// The registry keys that the projections select.
const (
	keySDLFormat      = "cli sdl format"
	keySDLResolve     = "cli sdl resolve"
	keySDLVerify      = "cli sdl verify-imports"
	keySDLPublish     = "cli sdl publish"
	keyConformance    = "cli conformance processor"
	keySatisfiability = "cli processor satisfiability"
	keyExploitPath    = "cli processor exploit-path"
)

// projectStdout applies the recorder's projection of each command's
// standard output. Text output has no machine-readable value.
func projectStdout(c Case, code int, stdout []byte) (any, error) {
	if slices.Contains(commandGroupKeys, c.Key()) {
		return groupStdout(c, stdout), nil
	}
	if len(bytes.TrimSpace(stdout)) == 0 || textOutput(c, code) {
		return nil, nil //nolint:nilnil // The recorder keeps no value for text output.
	}
	if c.Key() == keySDLFormat {
		options := source.DefaultOptions()
		options.KeyScope = "data"
		document, err := source.Decode(stdout, options)
		if err != nil {
			return nil, err
		}
		return document.Value(), nil
	}
	decoder := json.NewDecoder(bytes.NewReader(stdout))
	decoder.UseNumber()
	var document any
	if err := decoder.Decode(&document); err != nil {
		return nil, err
	}
	return projectJSON(c.Key(), document), nil
}

// textOutput reports a command form whose standard output is text.
func textOutput(c Case, code int) bool {
	switch {
	case c.Key() == keySDLFormat:
		return code != 0 || slices.Contains(c.Args, "--write") || slices.Contains(c.Args, "--check")
	case c.Key() == keySDLResolve, c.Key() == keySDLVerify:
		return true
	case strings.HasPrefix(c.Key(), "cli semantic "):
		return optionValue(c.Args, "--output") != termJSON
	case c.Key() == keyConformance, c.Key() == "cli conformance backend":
		return optionValue(c.Args, flagFormat) == termText
	default:
		return false
	}
}

// projectJSON removes the free text that the recorder drops.
func projectJSON(key string, document any) any {
	record, _ := document.(map[string]any)
	switch key {
	case keySatisfiability, keyExploitPath:
		if record != nil {
			stripAnalysisMessages(record)
		}
		return document
	case keyConformance:
		if record != nil {
			withoutMessages(record)
			for _, item := range anyList(record["cases"]) {
				if entry, ok := item.(map[string]any); ok {
					withoutMessages(entry)
				}
			}
		}
		return document
	case "cli processor manifest", keySDLPublish:
		return document
	default:
		return machinePayload(document, false)
	}
}

// formatEnvelope is the recorded result of a command: its exit status and
// its projected standard output.
func formatEnvelope(code int, stdout any) (json.RawMessage, error) {
	return json.Marshal(map[string]any{"exit_code": code, "stdout": stdout})
}

func stripAnalysisMessages(document map[string]any) {
	// The reference recorder removes human text only at the evidence's diagnostics field.
	for _, row := range anyList(document[termDiagnostics]) {
		if diagnostic, ok := row.(map[string]any); ok {
			delete(diagnostic, "message")
		}
	}
}

var mcpServer = sync.OnceValues(func() (*mcp.Server, error) { //nolint:gochecknoglobals // The adapter is immutable and loaded once.
	return mcp.New(mcp.Options{Release: recordedReleaseVersion})
})

// mcpRunner calls a recorded tool through the production MCP adapter.
func mcpRunner(name string) Runner {
	return func(ctx context.Context, c Case) (json.RawMessage, error) {
		server, err := mcpServer()
		if err != nil {
			return nil, err
		}
		result := server.Call(ctx, name, c.Files["arguments.json"])
		if result.IsError {
			// The recorder keeps only the error flag of an error result.
			return json.Marshal(map[string]any{termIsError: true})
		}
		text := machineText(result.Text)
		return json.Marshal(map[string]any{"content": []any{map[string]any{"type": termText, termText: text}}, termIsError: false, "structured_content": nil})
	}
}

// machineText mirrors the recorder: JSON text is projected, YAML text keeps a
// mapping or sequence, and other text has no machine-readable value. The
// recorder used YAML 1.1, so plain boolean words resolve to booleans.
func machineText(text string) any {
	var decoded any
	if json.Unmarshal([]byte(text), &decoded) == nil {
		return machinePayload(decoded, false)
	}
	var value any
	if yaml.Unmarshal([]byte(text), &value) != nil {
		return nil
	}
	switch value.(type) {
	case map[string]any, []any:
		return yaml11(value)
	default:
		return nil
	}
}

// yaml11 applies the YAML 1.1 boolean words that YAML 1.2 reads as text.
func yaml11(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, item := range typed {
			typed[key] = yaml11(item)
		}
	case []any:
		for i, item := range typed {
			typed[i] = yaml11(item)
		}
	case string:
		switch typed {
		case "yes", "Yes", "YES", "on", "On", "ON", "y", "Y":
			return true
		case "no", "No", "NO", "off", "Off", "OFF", "n", "N":
			return false
		}
	}
	return value
}

// mcpToolNames are the recorded tools of the raes-mcp server.
var mcpToolNames = []string{ //nolint:gochecknoglobals // Immutable recorded inventory.
	"raes_agent_guidance", "raes_intended_use_profiles", "raes_reference_manifests", "raes_tool_surface",
	"experiment_get_example", "experiment_scaffold", "experiment_validate",
	"sdl_apply_edit", "sdl_check_references", "sdl_claims_assessment", "sdl_compile", "sdl_completions",
	"sdl_design_assessment", "sdl_diagnostics", "sdl_diagram", "sdl_format", "sdl_get_element", "sdl_get_example",
	"sdl_instantiate", "sdl_list_elements", "sdl_overview", "sdl_parse", "sdl_parser_reference", "sdl_plan",
	"sdl_references", "sdl_scaffold", "sdl_section_reference", "sdl_summarize", "sdl_validate",
	"sdl_validate_section", "sdl_validation_reference",
}
