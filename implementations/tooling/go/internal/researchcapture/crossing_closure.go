package researchcapture

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	crossingClosureFile    = "crossing-tooling-closure.json"
	crossingCachePathsFile = "crossing-cache-paths.nul"
	closureLimit           = 64 << 20
)

// crossingPackage is one package of the go-list inventory and its source files.
type crossingPackage struct {
	row     document
	main    bool
	sources []string
}

// bindCrossingClosure adds the digest of each project source and the approved
// compiler inputs to the go-list inventory of a build. It also names each file
// of the module cache that a later offline build needs. It checks the complete
// inventory before it writes a file.
func (s evidenceStore) bindCrossingClosure(ctx context.Context, proof, cache string) error {
	directory, err := os.OpenRoot(proof)
	if err != nil {
		return refusal("the build directory is unavailable")
	}
	defer func() { _ = directory.Close() }()
	builds := evidenceStore{root: proof, repo: directory, moduleFileLimit: s.moduleFileLimit}
	inputs, _, err := builds.json("inputs.json", documentLimit)
	if err != nil {
		return err
	}
	raw, err := builds.file(crossingClosureFile, closureLimit, false)
	if err != nil {
		return err
	}
	packages, cached, err := s.crossingPackages(ctx, raw, cache)
	if err != nil {
		return err
	}
	bound, err := s.crossingBoundRows(ctx, packages, inputs)
	if err != nil {
		return err
	}
	if err = directory.WriteFile(crossingCachePathsFile, []byte(strings.Join(cached, "\x00")+"\x00"), 0o600); err != nil {
		return err
	}
	return directory.WriteFile(crossingClosureFile, bound, 0o600)
}

// crossingPackages reads the inventory and returns the sorted cache paths.
func (s evidenceStore) crossingPackages(ctx context.Context, raw []byte, cache string) ([]crossingPackage, []string, error) {
	var packages []crossingPackage
	var cached []string
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		var row document
		if err := decoder.Decode(&row); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return nil, nil, refusal("invalid crossing build inventory")
		}
		item, archive, err := s.crossingPackage(row, cache)
		if err != nil {
			return nil, nil, err
		}
		if archive != "" {
			cached = append(append(cached, item.sources...), archive)
		}
		packages = append(packages, item)
	}
	slices.Sort(cached)
	return packages, slices.Compact(cached), nil
}

// crossingPackage reads one package. A dependency also names its module archive.
// A standard library package has no module, and the toolchain supplies its files.
func (s evidenceStore) crossingPackage(row document, cache string) (crossingPackage, string, error) {
	module := object(row["Module"])
	item := crossingPackage{row: row, main: module["Main"] == true}
	if module == nil {
		return item, "", nil
	}
	if item.main {
		sources, err := crossingPackageSources(row, s.root)
		item.sources = sources
		return item, "", err
	}
	sources, err := crossingPackageSources(row, cache)
	if err != nil {
		return item, "", err
	}
	item.sources = sources
	archive, err := crossingModuleArchive(module, cache)
	return item, archive, err
}

// crossingPackageSources returns each build file of a package relative to base.
func crossingPackageSources(row document, base string) ([]string, error) {
	var sources []string
	for _, field := range []string{"GoFiles", "CgoFiles", "CFiles", "CXXFiles", "MFiles", "HFiles", "FFiles", "SFiles", "SwigFiles", "SwigCXXFiles", "SysoFiles", "EmbedFiles"} {
		for _, name := range values(row[field]) {
			source, err := crossingRelative(base, filepath.Join(text(row["Dir"]), text(name)))
			if err != nil {
				return nil, err
			}
			sources = append(sources, source)
		}
	}
	return sources, nil
}

func crossingModuleArchive(module document, cache string) (string, error) {
	name, err := crossingRelative(cache, text(module["Dir"]))
	if err != nil {
		return "", err
	}
	at := strings.LastIndexByte(name, '@')
	if at <= 0 || at == len(name)-1 {
		return "", refusal("a build module has no version")
	}
	return "cache/download/" + name[:at] + "/@v/" + name[at+1:] + ".zip", nil
}

func crossingRelative(base, name string) (string, error) {
	relative, err := filepath.Rel(base, name)
	if err != nil || relative == "." || !filepath.IsLocal(relative) {
		return "", refusal("a build source is outside its root")
	}
	return filepath.ToSlash(relative), nil
}

func (s evidenceStore) crossingBoundRows(ctx context.Context, packages []crossingPackage, inputs document) ([]byte, error) {
	digests := map[string]string{}
	var bound bytes.Buffer
	encoder := json.NewEncoder(&bound)
	encoder.SetEscapeHTML(false)
	for index, item := range packages {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if item.main {
			pins, err := s.crossingPins(digests, item.sources)
			if err != nil {
				return nil, err
			}
			item.row["RAESProjectPins"] = pins
		}
		if index == 0 {
			item.row["RAESBuildInputs"] = inputs
		}
		if err := encoder.Encode(item.row); err != nil {
			return nil, err
		}
	}
	return bound.Bytes(), nil
}

// crossingPins returns the digest of each source and of both module files.
func (s evidenceStore) crossingPins(digests map[string]string, sources []string) (document, error) {
	pins := document{}
	for _, name := range append([]string{"implementations/go/go.mod", goSourceSumFile, "implementations/tooling/go/go.mod", toolingSumFile}, sources...) {
		sum, err := s.crossingSourceDigest(digests, name)
		if err != nil {
			return nil, err
		}
		pins[name] = sum
	}
	return pins, nil
}

func (s evidenceStore) crossingSourceDigest(digests map[string]string, name string) (string, error) {
	if known := digests[name]; known != "" {
		return known, nil
	}
	raw, err := s.file(name, s.moduleFileLimit, false)
	if err != nil {
		return "", err
	}
	digests[name] = digest(raw)
	return digests[name], nil
}
