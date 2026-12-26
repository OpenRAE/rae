package sdl

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/google/go-cmp/cmp"
)

const renameSource = "name: rename\nnodes:\n  old: {type: compute, resources: {ram: 1 gib, cpu: 1}}\n"

type migrationVector struct {
	Name        string          `json:"name"`
	Source      string          `json:"source"`
	SourceBytes []byte          `json:"source_bytes"`
	Context     json.RawMessage `json:"context"`
	Output      json.RawMessage `json:"output"`
	Result      struct {
		Report   json.RawMessage `json:"report"`
		Bindings json.RawMessage `json:"binding_documents"`
	} `json:"result"`
}

func migrationVectors(t *testing.T) []migrationVector {
	t.Helper()
	raw, err := os.ReadFile("../internal/sdl/authoring/testdata/migrations.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	expanded, err := io.ReadAll(io.LimitReader(reader, 32<<20))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []migrationVector `json:"cases"`
	}
	if err = json.Unmarshal(expanded, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("no migration case")
	}
	return fixture.Cases
}

func assertDocument(t *testing.T, label string, actual any, expected json.RawMessage) {
	t.Helper()
	encoded, err := json.Marshal(actual)
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err = json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(expected, &want); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("%s differs (-want +got):\n%s", label, diff)
	}
}

func TestMigratePublishesTheNativeResult(t *testing.T) {
	for _, vector := range migrationVectors(t) {
		t.Run(vector.Name, vector.run)
	}
}

func (vector migrationVector) run(t *testing.T) {
	source := vector.SourceBytes
	if source == nil {
		source = []byte(vector.Source)
	}
	result, err := Migrate(source, vector.Context, DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	assertDocument(t, "report", result.Report, vector.Result.Report)
	assertDocument(t, "bindings", result.Bindings, vector.Result.Bindings)
	if refused := string(vector.Output) == "null"; refused != (result.Scenario == nil) {
		t.Fatalf("refused = %t, scenario = %v", refused, result.Scenario)
	}
	if result.Scenario == nil {
		return
	}
	model, err := ModelBytes(result.Scenario)
	if err != nil {
		t.Fatal(err)
	}
	assertDocument(t, "output", json.RawMessage(model), vector.Output)
	assertClassificationDigest(t, source, vector.Result.Report)
}

func assertClassificationDigest(t *testing.T, source []byte, raw json.RawMessage) {
	t.Helper()
	var report struct {
		Operation string `json:"operation_profile"`
		Digest    string `json:"source_digest"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.Operation != "externalize-sdl-classifications/v1" {
		return
	}
	identity, err := LegacyClassificationDigest(source, DefaultLimits())
	if err != nil || identity != report.Digest {
		t.Fatalf("digest = %q, %v, want %q", identity, err, report.Digest)
	}
}

func TestMigrateRefusesAnInvalidRequest(t *testing.T) {
	if _, err := Migrate([]byte("name: old\n"), nil, ParseOptions{}); err == nil {
		t.Error("the zero options were accepted")
	}
	if _, err := Migrate([]byte("name: old\n"), []byte(`{"operation_profile":"unknown/v1"}`), DefaultParseOptions()); err == nil {
		t.Error("an unknown profile was accepted")
	}
	if identity, err := LegacyClassificationDigest([]byte("[]\n"), DefaultLimits()); err == nil || identity != "" {
		t.Errorf("a source without a mapping has digest %q", identity)
	}
	if identity, err := LegacyClassificationDigest([]byte("name: old\n"), Limits{}); err == nil || identity != "" {
		t.Errorf("zero limits have digest %q", identity)
	}
}

func TestTransformRenamesOnlyAnExactDeclaration(t *testing.T) {
	scenario, err := Parse([]byte(renameSource), DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	request := func(address string) []byte {
		return []byte(`{"operation_profile":"rename-sdl-declaration/v1","request":{"target_address":"` + address + `","new_local_name":"new"},"policy":{"allowed_loss_kinds":[]}}`)
	}
	result, err := Transform(t.Context(), scenario, request("nodes.old"))
	if err != nil || result.Scenario == nil {
		t.Fatalf("rename = %v, %v", result.Scenario, err)
	}
	rendered, err := RenderSource(t.Context(), result.Scenario)
	if err != nil || !bytes.Contains(rendered, []byte("new:")) || bytes.Contains(rendered, []byte("old:")) {
		t.Fatalf("rendered = %s, %v", rendered, err)
	}
	refused, err := Transform(t.Context(), scenario, request("nodes.absent"))
	if err != nil || refused.Scenario != nil {
		t.Fatalf("absent target = %v, %v", refused.Scenario, err)
	}
	encoded, err := json.Marshal(refused.Report)
	if err != nil || !bytes.Contains(encoded, []byte(`"status":"refused"`)) {
		t.Fatalf("report = %s, %v", encoded, err)
	}
	if _, err = Transform(t.Context(), nil, request("nodes.old")); err == nil {
		t.Error("a nil scenario was accepted")
	}
	if _, err = Transform(t.Context(), scenario, []byte(`{}`)); err == nil {
		t.Error("an empty request was accepted")
	}
}
