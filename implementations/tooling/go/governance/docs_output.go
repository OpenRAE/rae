package governance

import (
	"path"
	"path/filepath"
	"strings"
)

func publicOutputPath(r *repository, selection string) (string, error) {
	absolute, err := documentPath(r.absolute, selection)
	if err != nil {
		return "", err
	}
	if !containedDocumentPath(r.absolute, absolute) {
		return "", errUnsafePath
	}
	return filepath.Rel(r.absolute, absolute)
}

func publicSourceRoutes(root string, sources []string) ([]string, []string) {
	routes, docnames := []string{}, []string{}
	for _, source := range sources {
		relative := strings.TrimPrefix(source, root+"/")
		name := strings.TrimSuffix(relative, path.Ext(relative))
		docnames = append(docnames, name)
		routes = append(routes, name+".html")
	}
	return uniqueStrings(routes), uniqueStrings(docnames)
}

func publicBoundedOutputText(r *repository, name string, limit int64, message string) (string, error) {
	if !r.file(name) {
		return "", policyInputError(message)
	}
	resolved, err := r.resolve(name)
	if err != nil {
		return "", err
	}
	info, err := r.root.Stat(resolved)
	if err != nil {
		return "", err
	}
	if info.Size() > limit {
		return "", policyInputError(message)
	}
	return r.text(name)
}

func documentPath(base, name string) (string, error) {
	if !filepath.IsAbs(name) {
		name = base + string(filepath.Separator) + name
	}
	absolute, err := absoluteReferencePath(name)
	if err != nil {
		return "", err
	}
	return repositoryDirectory(absolute)
}

func containedDocumentPath(root, name string) bool {
	return name == root || strings.HasPrefix(name, strings.TrimRight(root, string(filepath.Separator))+string(filepath.Separator))
}
