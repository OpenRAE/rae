package release

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"runtime/debug"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

func buildSettings(info *debug.BuildInfo, role string) error {
	settings := map[string]string{}
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	if settings["CGO_ENABLED"] != "0" || settings["GOOS"]+"-"+settings["GOARCH"] != role || !strings.HasPrefix(info.GoVersion, "go1.") {
		return refuse("release-build-settings-invalid")
	}
	return nil
}

func lockedModules(info *debug.BuildInfo, modData, sumData []byte) ([]*debug.Module, error) {
	mod, err := modfile.Parse(goModFilename, modData, nil)
	if err != nil || mod.Module == nil || mod.Module.Mod.Path != info.Main.Path || len(mod.Replace) > 0 {
		return nil, refuse("runtime-dependency-unlocked")
	}
	versions := map[string]string{}
	for _, entry := range mod.Require {
		versions[entry.Mod.Path] = entry.Mod.Version
	}
	sums := map[string]string{}
	for line := range strings.SplitSeq(string(sumData), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 {
			sums[fields[0]+" "+fields[1]] = fields[2]
		}
	}
	modules := slices.Clone(info.Deps)
	slices.SortFunc(modules, func(a, b *debug.Module) int { return strings.Compare(a.Path, b.Path) })
	seen := map[string]bool{}
	for _, dependency := range modules {
		if dependency.Replace != nil || seen[dependency.Path] || dependency.Version == "" || versions[dependency.Path] != dependency.Version {
			return nil, refuse("runtime-dependency-unlocked")
		}
		seen[dependency.Path] = true
		if !moduleSum(dependency.Sum) || sums[dependency.Path+" "+dependency.Version] != dependency.Sum {
			return nil, refuse("runtime-dependency-version-mismatch")
		}
	}
	return modules, nil
}

func moduleSum(value string) bool {
	raw, ok := strings.CutPrefix(value, "h1:")
	if !ok {
		return false
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	return err == nil && len(data) == 32
}

func modulePURL(name, version string) string {
	return "pkg:golang/" + strings.ReplaceAll(url.PathEscape(name), "%2F", "/") + "@" + url.PathEscape(version)
}

func renderSBOM(record subject, version string, info *debug.BuildInfo, modData, sumData []byte, graph []string) ([]byte, error) {
	if !digestPattern.MatchString(record.File.SHA256) {
		return nil, refuse("evidence-subject-digest-invalid")
	}
	if record.Role != sourceRole {
		if checkErr := buildSettings(info, record.Role); checkErr != nil {
			return nil, checkErr
		}
	}
	modules, err := lockedModules(info, modData, sumData)
	if err != nil {
		return nil, err
	}
	rootRef := modulePURL(info.Main.Path, "v"+version) + "?subject=" + url.QueryEscape(record.File.Filename)
	components := []map[string]any{}
	refs := map[string]string{}
	for _, dependency := range modules {
		ref := modulePURL(dependency.Path, dependency.Version)
		refs[dependency.Path] = ref
		components = append(components, map[string]any{"type": "library", "bom-ref": ref, nameKey: dependency.Path, versionKey: dependency.Version, "purl": ref, "scope": "required", "properties": []map[string]string{{nameKey: "raes:go-module-sum", valueKey: dependency.Sum}}})
	}
	children := []string{}
	for _, ref := range refs {
		children = append(children, ref)
	}
	slices.Sort(children)
	dependencies := []map[string]any{{"ref": rootRef, "dependsOn": children}}
	edges := moduleEdges(graph, refs)
	for _, module := range modules {
		dependencies = append(dependencies, map[string]any{"ref": refs[module.Path], "dependsOn": edges[module.Path]})
	}
	doc := map[string]any{"bomFormat": "CycloneDX", "specVersion": "1.6", versionKey: 1, "metadata": map[string]any{"component": map[string]any{"type": "application", "bom-ref": rootRef, nameKey: record.File.Filename, versionKey: version, "hashes": []map[string]string{{"alg": "SHA-256", "content": record.File.SHA256}}, "properties": []map[string]string{{nameKey: "raes:subject-role", valueKey: record.Role}, {nameKey: "raes:go-version", valueKey: info.GoVersion}}}}, "components": components, "dependencies": dependencies}
	return json.MarshalIndent(doc, "", "  ")
}

func moduleEdges(graph []string, refs map[string]string) map[string][]string {
	edges := map[string][]string{}
	for name := range refs {
		edges[name] = []string{}
	}
	for _, line := range graph {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		parent, _, _ := strings.Cut(fields[0], "@")
		child, _, _ := strings.Cut(fields[1], "@")
		if refs[parent] != "" && refs[child] != "" && !slices.Contains(edges[parent], refs[child]) {
			edges[parent] = append(edges[parent], refs[child])
		}
	}
	for name := range edges {
		slices.Sort(edges[name])
	}
	return edges
}

func checkSDLDependencies(info *debug.BuildInfo, mod, sum []byte, graph []string) error {
	if _, err := lockedModules(info, mod, sum); err != nil {
		return err
	}
	for _, dependency := range info.Deps {
		if runtimeModule(dependency.Path) {
			return refuse(sdlInventoryMismatch)
		}
	}
	for _, edge := range graph {
		for node := range strings.FieldsSeq(edge) {
			name, _, _ := strings.Cut(node, "@")
			if runtimeModule(name) {
				return refuse(sdlInventoryMismatch)
			}
		}
	}
	return nil
}

func checkSDLResolution(data []byte, root string, modData, sumData []byte) error {
	mod, err := modfile.Parse(goModFilename, modData, nil)
	if err != nil || mod.Module == nil {
		return refuse(sdlInventoryMismatch)
	}
	sums := map[string]string{}
	for line := range strings.SplitSeq(string(sumData), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 3 {
			sums[fields[0]+" "+fields[1]] = fields[2]
		}
	}
	required := map[string]bool{}
	for _, req := range mod.Require {
		required[req.Mod.Path] = true
	}
	seen, err := readSDLResolution(data, root, mod.Module.Mod.Path, sums, required)
	if err != nil {
		return err
	}
	for _, req := range mod.Require {
		if seen[req.Mod.Path] != req.Mod.Version {
			return refuse(sdlInventoryMismatch)
		}
	}
	return nil
}

type sdlResolvedModule struct {
	Path    string          `json:"Path"`
	Version string          `json:"Version"`
	Dir     string          `json:"Dir"`
	Sum     string          `json:"Sum"`
	Main    bool            `json:"Main"`
	Replace json.RawMessage `json:"Replace"`
	Error   json.RawMessage `json:"Error"`
}

func (selected sdlResolvedModule) check(root, modulePath string, sums map[string]string, required map[string]bool) error {
	if selected.Path == "" || len(selected.Replace) != 0 || len(selected.Error) != 0 || runtimeModule(selected.Path) {
		return refuse(sdlInventoryMismatch)
	}
	if selected.Main {
		if selected.Path != modulePath || selected.Dir != root || selected.Version != "" {
			return refuse(sdlInventoryMismatch)
		}
	} else if want := sums[selected.Path+" "+selected.Version]; want != selected.Sum || want == "" && required[selected.Path] {
		// A pruned module has no sum because it supplies no packages.
		return refuse(sdlInventoryMismatch)
	}
	return nil
}

func readSDLResolution(data []byte, root, modulePath string, sums map[string]string, required map[string]bool) (map[string]string, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	main := 0
	seen := map[string]string{}
	for decoder.More() {
		var selected sdlResolvedModule
		if decoder.Decode(&selected) != nil || seen[selected.Path] != "" {
			return nil, refuse(sdlInventoryMismatch)
		}
		if err := selected.check(root, modulePath, sums, required); err != nil {
			return nil, err
		}
		seen[selected.Path] = selected.Version
		if selected.Main {
			seen[selected.Path] = "main"
		}
		if selected.Main {
			main++
		}
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) || main != 1 {
		return nil, refuse(sdlInventoryMismatch)
	}
	return seen, nil
}
