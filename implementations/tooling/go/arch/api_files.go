package arch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
)

// Expand repository-owned snapshots before the existing exact checks.
func (m *Model) loadAPIFiles(repo fs.FS) error {
	cache := map[string][]string{}
	for index := range m.Packages {
		pkg := &m.Packages[index]
		if len(pkg.APIFiles) == 0 {
			continue
		}
		api, err := packageAPIFiles(repo, pkg, cache)
		if err != nil {
			return err
		}
		pkg.API = api
	}
	return nil
}

func readAPIFile(repo fs.FS, path string) ([]string, error) {
	if !fs.ValidPath(path) || !strings.HasPrefix(path, "implementations/architecture-api/") || !strings.HasSuffix(path, ".json") {
		return nil, errors.New("unsafe API snapshot path")
	}
	file, err := repo.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	var declarations []string
	decoder := json.NewDecoder(file)
	if err = decoder.Decode(&declarations); err != nil {
		return nil, err
	}
	if _, err = decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("data follows API snapshot")
	}
	if len(declarations) == 0 {
		return nil, errors.New("empty API snapshot")
	}
	return declarations, nil
}

func packageAPIFiles(repo fs.FS, pkg *Package, cache map[string][]string) (map[string][]string, error) {
	if pkg.API != nil {
		return nil, errors.New("package declares both api and api_files")
	}
	api := map[string][]string{}
	for config, paths := range pkg.APIFiles {
		if len(paths) == 0 {
			return nil, errors.New("empty API snapshot file list")
		}
		parts := make([][]string, 0, len(paths))
		count := 0
		for _, path := range paths {
			rows, found := cache[path]
			if !found {
				var err error
				rows, err = readAPIFile(repo, path)
				if err != nil {
					return nil, fmt.Errorf("API snapshot: %w", err)
				}
				cache[path] = rows
			}
			parts = append(parts, rows)
			count += len(rows)
		}
		declarations := make([]string, 0, count)
		for _, rows := range parts {
			declarations = append(declarations, rows...)
		}
		// Fragment order is storage detail; repeated rows remain visible.
		slices.Sort(declarations)
		api[config] = declarations
	}
	return api, nil
}
