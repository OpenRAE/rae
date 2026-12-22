package admission

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/corpus"
)

type fullReferenceCase struct {
	Name            string `json:"name"`
	InputPath       string `json:"input_path"`
	GoldenSource    string `json:"structural_source"`
	GoldenSurface   string `json:"structural_surface"`
	Contract        string `json:"contract_id"`
	InputDigest     string `json:"input_sha256"`
	Structural      bool   `json:"structural_admitted"`
	PublishedSchema *bool  `json:"published_schema_admitted"`
	Full            bool   `json:"full_admitted"`
	Owner           string `json:"owner"`
	Check           string `json:"reference_check"`
	Failure         string `json:"failure_class"`
}

// The maintainer chose distinct structural and full reference results. Every
// original fixture still enters the complete production validator. Contextual
// cases use fixed independently supplied owners; payloads cannot mint them.
func TestFullValidationGoldenCorpus(t *testing.T) {
	var recording struct {
		Specification       string                        `json:"specification"`
		Cases               []fullReferenceCase           `json:"cases"`
		CaseFiles           []string                      `json:"case_files"`
		OwnerSources        map[string]string             `json:"owner_sources"`
		FixtureInventory    []string                      `json:"fixture_inventory"`
		NoncontractFixtures map[string]string             `json:"noncontract_fixtures"`
		NativeOwnerFixtures map[string]nativeOwnerFixture `json:"native_owner_fixtures"`
	}
	readFullReferenceJSON(t, "testdata/full-admission-verdicts.json", &recording)
	if recording.Specification != "raes-full-admission-parity/v2" {
		t.Fatal("unknown full reference specification")
	}

	if len(recording.Cases) != 0 || len(recording.CaseFiles) != 2 {
		t.Fatal("unexpected reference shard inventory")
	}
	for index, path := range recording.CaseFiles {
		if path != fmt.Sprintf("full-admission-cases-%02d.json", index+1) {
			t.Fatal("unsafe reference shard path")
		}
		var cases []fullReferenceCase
		readFullReferenceJSON(t, "testdata/"+path, &cases)
		recording.Cases = append(recording.Cases, cases...)
	}
	// Every contract fixture has one row; one more row keeps the selector regression.
	if len(recording.Cases) != len(recording.FixtureInventory)+1 {
		t.Fatal("reference shard inventory changed")
	}

	checkFullReferenceOwners(t, recording.OwnerSources)
	e := boundTestOwner(t)
	owners := loadFullReferenceOwners(t)
	source, err := corpus.Open()
	if err != nil {
		t.Fatal(err)
	}
	checkCompleteFixtureInventory(t, source, recording.Cases, recording.FixtureInventory, recording.NoncontractFixtures, recording.NativeOwnerFixtures)
	for _, c := range recording.Cases {
		t.Run(c.Name, func(t *testing.T) { checkFullReferenceCase(t, e, source, owners, c) })
	}
}
func checkFullReferenceCase(t *testing.T, e *Validator, source fs.FS, owners fullReferenceOwners, c fullReferenceCase) {
	t.Helper()
	path := c.InputPath
	checkRetainedStructuralResult(t, c)
	raw, err := fs.ReadFile(source, path)
	if err != nil {
		t.Fatal(err)
	}
	if digest.SHA256(raw) != c.InputDigest {
		t.Fatal("full reference input differs from original golden bytes")
	}
	limits := ingress.Limits{MaxBytes: 8 * 1048576, MaxDepth: 64}
	if c.PublishedSchema == nil {
		t.Fatal("missing independent schema result")
	}
	if structuralErr := e.low.CheckSchema(c.Contract, raw, limits); (structuralErr == nil) != *c.PublishedSchema {
		t.Fatalf("published schema result differs from Python: %v", structuralErr)
	}
	if (c.GoldenSurface == "schema validate" || c.GoldenSurface == "published-schema reference") && c.Structural != *c.PublishedSchema {
		t.Fatal("original schema result changed")
	}

	// The reference fixture loader seals derived fields before admission.
	raw, err = SealFixture(e, c.Contract, fullReferenceFixtureKind(c.InputPath), raw, limits)
	if err != nil {
		t.Fatal(err)
	}
	context := fullReferenceContext(t, e, owners, c.Owner)
	got, err := e.Validate(c.Contract, raw, limits, context)
	if (err == nil) != c.Full {
		t.Fatalf("full=%v reference=%v owner=%s check=%s failure=%s: %v", err == nil, c.Full, c.Owner, c.Check, c.Failure, err)
	}
	// Authoring factorials have a separate, reference-defined preparation step.
	if err == nil && c.Contract != termExperimentAuthoringInputV1 && !bytes.Equal(got.JSON(), raw) {
		t.Fatal("model comparison changed admitted bytes")
	}
	if err != nil && (got.ContractID() != "" || len(got.JSON()) != 0) {
		t.Fatal("refusal returned admitted data")
	}
}

// fullReferenceFixtureKind returns the fixture kind directory nearest the file.
func fullReferenceFixtureKind(path string) string {
	parts := strings.Split(path, "/")
	for index := len(parts) - 2; index >= 0; index-- {
		switch parts[index] {
		case fixtureKindValid, fixtureKindContextInvalid, "invalid":
			return parts[index]
		}
	}
	return ""
}

func readFullReferenceJSON(t *testing.T, path string, value any) {
	t.Helper()
	raw, err := fs.ReadFile(os.DirFS("."), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, value); err != nil {
		t.Fatal(err)
	}
}

func checkFullReferenceOwners(t *testing.T, sources map[string]string) {
	t.Helper()
	if len(sources) != 8 {
		t.Fatal("full reference owners changed")
	}
	for path, expected := range sources {
		if filepath.Base(path) != path {
			t.Fatal("unsafe reference owner path")
		}
		raw, err := fs.ReadFile(os.DirFS("testdata"), path)
		if err != nil {
			t.Fatal(err)
		}
		if digest.SHA256(raw) != expected {
			t.Fatal("reference owner differs from recorded inputs:", path)
		}
	}
}

// tools/parity_full_admission.py --check compares each structural result with its
// original recording. The migration harness owns that check until #1872.
func checkRetainedStructuralResult(t *testing.T, c fullReferenceCase) {
	t.Helper()
	switch c.GoldenSurface {
	case "published-schema reference":
		if c.GoldenSource != "" {
			t.Fatal("new schema reference misidentified as original golden")
		}
	case "schema validate", "contract-admission CLI":
		if !strings.HasPrefix(c.GoldenSource, "cases/") || !fs.ValidPath(c.GoldenSource) {
			t.Fatal("unsafe original result path")
		}
	default:
		t.Fatal("unknown original result surface")
	}
}
