package release

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/mod/module"
)

func noticeName(name string) bool {
	upper := strings.ToUpper(name)
	return strings.HasPrefix(upper, "LICENSE") || strings.HasPrefix(upper, "COPYING") || strings.HasPrefix(upper, "NOTICE") || upper == "COPYRIGHT" || upper == "AUTHORS" || upper == "PATENTS"
}

func moduleNotices(directory, label string) ([]byte, error) {
	root, err := openDirectory(directory)
	if err != nil {
		return nil, refuse("release-license-unavailable")
	}
	defer func() { _ = root.Close() }()
	file, err := root.Open(".")
	if err != nil {
		return nil, refuse("release-license-unavailable")
	}
	defer func() { _ = file.Close() }()
	entries, err := file.ReadDir(16385)
	if err != nil && !errors.Is(err, io.EOF) || len(entries) > 16384 {
		return nil, refuse("release-license-unavailable")
	}
	names, err := noticeFiles(entries)
	if err != nil {
		return nil, err
	}
	var output bytes.Buffer
	_, _ = output.WriteString("\n\n## " + label + "\n")
	for _, name := range names {
		data, err := readRegularBytes(root, name, evidenceLimit)
		if err != nil || !utf8.Valid(data) {
			return nil, refuse("release-license-unavailable")
		}
		if output.Len()+len(data)+len(name)+16 > evidenceLimit {
			return nil, refuse("release-license-unavailable")
		}
		_, _ = output.WriteString("\n### " + name + "\n\n")
		_, _ = output.Write(data)
		_ = output.WriteByte('\n')
	}
	return output.Bytes(), nil
}

func compiledNotices(ctx context.Context, moduleRoot string, info *debug.BuildInfo, original []byte) ([]byte, error) {
	data, err := goCommand(ctx, moduleRoot, "env", "-json", "GOROOT", "GOMODCACHE")
	if err != nil {
		return nil, err
	}
	var locations struct {
		GoRoot      string `json:"GOROOT"`
		ModuleCache string `json:"GOMODCACHE"`
	}
	if json.Unmarshal(data, &locations) != nil || !filepath.IsAbs(locations.GoRoot) || !filepath.IsAbs(locations.ModuleCache) {
		return nil, refuse("release-license-unavailable")
	}
	standard, err := moduleNotices(locations.GoRoot, "Go standard library "+info.GoVersion)
	if err != nil {
		return nil, err
	}
	output := append(append([]byte{}, original...), standard...)
	modules := slices.Clone(info.Deps)
	slices.SortFunc(modules, func(a, b *debug.Module) int { return strings.Compare(a.Path, b.Path) })
	for _, dependency := range modules {
		modulePath, err := module.EscapePath(dependency.Path)
		if err != nil {
			return nil, refuse("release-license-unavailable")
		}
		version, err := module.EscapeVersion(dependency.Version)
		if err != nil {
			return nil, refuse("release-license-unavailable")
		}
		document, err := moduleNotices(filepath.Join(locations.ModuleCache, modulePath+"@"+version), dependency.Path+"@"+dependency.Version)
		if err != nil {
			return nil, err
		}
		if len(output)+len(document) > evidenceLimit {
			return nil, refuse("release-license-unavailable")
		}
		output = append(output, document...)
	}
	return output, nil
}

func noticeFiles(entries []os.DirEntry) ([]string, error) {
	names := []string{}
	hasLicense := false
	for _, entry := range entries {
		if noticeName(entry.Name()) {
			names = append(names, entry.Name())
			upper := strings.ToUpper(entry.Name())
			hasLicense = hasLicense || strings.HasPrefix(upper, "LICENSE") || strings.HasPrefix(upper, "COPYING")
		}
	}
	if !hasLicense {
		return nil, refuse("release-license-missing")
	}
	slices.Sort(names)
	return names, nil
}
