package governance

import (
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	licensePathBytes = 1024
	licensePathDepth = 64
)

// wellFormed reports whether the paths, the identities and the graph
// references of the inventory are complete and unambiguous.
func (i *licenseInventory) wellFormed() bool {
	identities, valid := i.identities()
	return valid && i.validRoots(identities) && i.validEdges(identities) && i.validFiles(identities)
}

// identities returns the component identities. Each component must also have a
// unique name, version and scope.
func (i *licenseInventory) identities() (map[string]bool, bool) {
	type module struct{ name, version, scope string }
	identities, modules := map[string]bool{}, map[module]bool{}
	for _, record := range i.Components {
		if !record.portable() {
			return nil, false
		}
		identities[record.ID] = true
		modules[module{record.Name, record.Version, record.Scope}] = true
	}
	if len(identities) != len(i.Components) || len(modules) != len(i.Components) {
		return nil, false
	}
	resolved := !slices.ContainsFunc(i.Components, func(record licenseComponent) bool { return !containsAll(identities, record.Embedded) })
	return identities, resolved
}

func (c licenseComponent) portable() bool {
	names := slices.Concat(c.Paths, c.Outputs)
	for _, evidence := range slices.Concat(c.Notices, c.Provenance) {
		names = append(names, evidence.Path)
	}
	return !slices.ContainsFunc(names, func(name string) bool { return !portableLicensePath(name) })
}

// validRoots requires exactly one root for each profile and configuration.
func (i *licenseInventory) validRoots(identities map[string]bool) bool {
	profiles, configurations := licenseSet(i.Profiles), licenseSet(i.Configurations)
	type target struct{ profile, configuration string }
	seen := map[target]bool{}
	for _, root := range i.Roots {
		key := target{root.Profile, root.Configuration}
		if seen[key] || !profiles[root.Profile] || !configurations[root.Configuration] || len(root.Components) == 0 || !containsAll(identities, root.Components) {
			return false
		}
		seen[key] = true
	}
	return len(seen) > 0 && len(seen) == len(i.Profiles)*len(i.Configurations)
}

func (i *licenseInventory) validEdges(identities map[string]bool) bool {
	profiles, configurations := licenseSet(i.Profiles), licenseSet(i.Configurations)
	seen := map[licenseEdge]bool{}
	for _, edge := range i.Edges {
		if seen[edge] || !identities[edge.Parent] || !identities[edge.Child] || !profiles[edge.Profile] || !configurations[edge.Configuration] {
			return false
		}
		seen[edge] = true
	}
	return true
}

func (i *licenseInventory) validFiles(identities map[string]bool) bool {
	seen := map[string]bool{}
	for _, file := range i.Files {
		if seen[file.Path] || !portableLicensePath(file.Path) || !identities[file.Owner] {
			return false
		}
		seen[file.Path] = true
	}
	return true
}

func containsAll(set map[string]bool, values []string) bool {
	return !slices.ContainsFunc(values, func(value string) bool { return !set[value] })
}

// portableLicensePath applies the bounds of an archive member path.
func portableLicensePath(name string) bool {
	return portableRelativePath(name) && utf8.ValidString(name) && !strings.Contains(name, "\x00") &&
		len(name) <= licensePathBytes && strings.Count(name, "/") < licensePathDepth
}
