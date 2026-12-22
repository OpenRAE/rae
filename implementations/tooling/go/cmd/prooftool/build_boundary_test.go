package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProofBuildInventoryRefusesUnboundFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	module := filepath.Join(root, "module")
	if err := os.Mkdir(module, 0o700); err != nil {
		t.Fatal(err)
	}
	source := "main.go"
	body := []byte("package main\n")
	if err := os.WriteFile(filepath.Join(module, source), body, 0o600); err != nil {
		t.Fatal(err)
	}
	record := buildInputRecord{Revision: strings.Repeat("a", 40)}
	mainModule := listedModule{Path: "github.com/OpenRAE/rae/implementations/tooling/go", Dir: module, Main: true}
	for _, test := range []struct {
		name, want string
		pkg        buildPackage
	}{
		{"missing module", "no verified source module", buildPackage{Dir: module, GoFiles: []string{source}}},
		{"unlinked module", "was not linked", buildPackage{Module: &listedModule{Dir: module, Path: "example.com/unlinked"}, Dir: module, GoFiles: []string{source}}},
		{"unsafe filename", "unsafe or excessive", buildPackage{Module: &mainModule, Dir: module, GoFiles: []string{"../outside.go"}}},
		{"outside module", "escapes its source module", buildPackage{Module: &mainModule, Dir: root, GoFiles: []string{source}}},
		{"absent file", "no such file", buildPackage{Module: &mainModule, Dir: module, GoFiles: []string{"missing.go"}}},
		{"directory", "proof source file is unavailable", buildPackage{Module: &listedModule{Path: mainModule.Path, Dir: root, Main: true}, Dir: root, GoFiles: []string{"module"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw, err := json.Marshal(test.pkg)
			if err != nil {
				t.Fatal(err)
			}
			_, err = decodeBuildSources(strings.NewReader(string(raw)), record)
			expectProofBoundaryError(t, err, test.want)
		})
	}
	_, decodeErr := decodeBuildSources(strings.NewReader("{"), record)
	expectProofBoundaryError(t, decodeErr, "unexpected EOF")

	pkg := buildPackage{Module: &mainModule, Dir: module, GoFiles: []string{source}}
	pins := map[string]materialPin{}
	if err := appendPackagePins(pins, pkg, record); err != nil {
		t.Fatal(err)
	}
	if len(pins) != 1 {
		t.Fatalf("source inventory included %d files, want one", len(pins))
	}
	if err := os.WriteFile(filepath.Join(module, source), []byte("package changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pinErr := appendPackagePins(pins, pkg, record)
	expectProofBoundaryError(t, pinErr, "proof build source changed during collection")
	_, digestErr := digestReader(strings.NewReader(string(body)), int64(len(body)-1))
	expectProofBoundaryError(t, digestErr, "proof source exceeds verification bounds")
}

func TestProofBuildHandoffRejectsInvalidInputsBeforeReplay(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	file := filepath.Join(root, "inputs.json")
	ctx := t.Context()
	_, missingErr := validateBuildHandoff(ctx, root, nil, nil, file, strings.Repeat("0", 64))
	expectProofBoundaryError(t, missingErr, "no such file")
	for _, raw := range []string{
		"{", `{"version":2}`,
		`{"version":1,"repository":"OpenRAE/rae","build_sources":[]}`,
		`{"version":1,"repository":"OpenRAE/rae","build_sources":[{"path":"main.go"}],"go_archive_sha256":"invalid"}`,
	} {
		if err := os.WriteFile(file, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := validateBuildHandoff(ctx, root, nil, nil, file, bytesDigest([]byte(raw)))
		expectProofBoundaryError(t, err, "invalid Go proof build input record")
	}
	raw, encodeErr := json.Marshal(buildInputRecord{Version: 1, Repository: proofRepository,
		Toolchain: strings.Repeat("a", 64), Sources: []materialPin{{Path: "main.go"}}})
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	_, revisionErr := validateBuildHandoff(ctx, root, nil, nil, file, bytesDigest(raw))
	expectProofBoundaryError(t, revisionErr, "proof checkout revision is unavailable")
}

func TestProofReplayRecordUsesExclusiveOutput(t *testing.T) {
	t.Parallel()

	name := filepath.Join(t.TempDir(), "proof.json")
	input := buildInputRecord{Version: 1, Repository: proofRepository, Revision: strings.Repeat("a", 40)}
	result := map[string]any{"result": "kernel-checked"}
	if err := saveProofRecord(name, input, result); err != nil {
		t.Fatal(err)
	}
	if err := saveProofRecord(name, input, map[string]any{"result": "replacement"}); !os.IsExist(err) {
		t.Fatalf("existing proof record was not protected: %v", err)
	}
	body, err := os.ReadFile(name) // #nosec G304 -- Read the record in this test's temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct {
		Build  buildInputRecord  `json:"build"`
		Result map[string]string `json:"result"`
	}
	if err := json.Unmarshal(body, &recorded); err != nil {
		t.Fatal(err)
	}
	if recorded.Build.Revision != input.Revision || recorded.Result["result"] != "kernel-checked" {
		t.Fatalf("proof record lost the original build or replay result: %+v", recorded)
	}
}

func expectProofBoundaryError(t *testing.T, err error, want string) {
	t.Helper()

	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("operation returned %v; want refusal containing %q", err, want)
	}
}
