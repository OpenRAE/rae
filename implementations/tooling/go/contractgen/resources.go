package contractgen

import (
	"archive/zip"
	"bytes"
	"encoding/hex"
	"fmt"
	"io/fs"
)

// resourceRoot holds the generated archive of the MCP authoring resources.
const resourceRoot = "implementations/go/internal/app/resources/data/"

// authoringResources is the fixed allowlist of files that the authoring
// services serve. Go embedding cannot read outside its module, so the
// generator copies them and the check keeps the copy exact.
var authoringResources = []string{ //nolint:gochecknoglobals // A fixed allowlist; generation never changes it.
	"specs/agent-guidance/agent-guidance.yaml",
	"docs/explain/sdl/sections.md",
	"docs/explain/sdl/parser.md",
	"docs/explain/sdl/validation.md",
	"examples/scenarios/hospital-ransomware-surgery-day.sdl.yaml",
	"examples/scenarios/satcom-release-poisoning.sdl.yaml",
	"examples/scenarios/port-authority-surge-response.sdl.yaml",
	"examples/experiments/techvault-red-tactic-sweep.exp.yaml",
	"examples/experiments/techvault-smoke-run.exp.yaml",
	"examples/experiments/techvault-variation-selection.exp.yaml",
}

// Resources returns the generated pieces of the authoring resource archive,
// keyed by repository-relative path. A missing or non-regular source fails.
func Resources(source fs.FS) (map[string][]byte, error) {
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, name := range authoringResources {
		info, err := fs.Stat(source, name)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("authoring resource is not a regular file: %s", name)
		}
		data, err := fs.ReadFile(source, name)
		if err != nil {
			return nil, err
		}
		file, err := writer.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if _, err = file.Write(data); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	output := map[string][]byte{}
	const pieceSize = 131072
	archive := buffer.Bytes()
	for pos, n := 0, 0; pos < len(archive); pos, n = pos+pieceSize, n+1 {
		output[fmt.Sprintf("%s%04d", resourceRoot, n)] = []byte(hex.EncodeToString(archive[pos:min(pos+pieceSize, len(archive))]) + "\n")
	}
	return output, nil
}
