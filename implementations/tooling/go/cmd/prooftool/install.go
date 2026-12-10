package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/OpenRAE/rae/implementations/tooling/go/acquire"
	"github.com/OpenRAE/rae/implementations/tooling/go/archive"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
	"github.com/OpenRAE/rae/implementations/tooling/go/install"
)

const (
	isabelleID      = "isabelle"
	isabelleVersion = "2025-2"
	isabelleHome    = "Isabelle" + isabelleVersion
	mcrl2ID         = "mcrl2"
)

type toolSelection struct {
	id, version, profile, executable string
	format                           archive.Format
}

func isabelleSelection() toolSelection {
	return toolSelection{id: isabelleID, version: isabelleVersion, profile: "proof-linux-x86_64",
		executable: isabelleHome + "/bin/isabelle", format: archive.TarGz}
}

func mcrl2Selection() toolSelection {
	return toolSelection{id: mcrl2ID, version: "202607.0", profile: "model-check-linux-x86_64",
		executable: "usr/bin/ltscompare", format: archive.Deb}
}

func supportedHost() bool {
	return runtime.GOOS == "linux" && runtime.GOARCH == "amd64"
}

func bindTool(root string, tool toolSelection, requireTree bool) (governance.Selection, error) {
	bound, err := governance.Bind(root, governance.ArtifactRequest{
		ArtifactID: tool.id, Version: tool.version, PlatformID: platform, ProfileID: tool.profile,
	})
	if err != nil {
		return bound, err
	}
	files, raw, locators := bound.Installed(), bound.Raw(), bound.Locators()
	tree, hasTree := bound.Tree()
	if len(files) != 1 || files[0].Path != tool.executable || !files[0].Executable ||
		len(raw) != 1 || len(locators) == 0 || requireTree && !hasTree ||
		hasTree && tree.Format != string(tool.format) {
		return bound, refusal("proof tool selection must contain one raw archive, its executable, and its installed tree")
	}
	return bound, nil
}

func acquireRequest(tool toolSelection, selection governance.Selection, local, locator string) (acquire.Request, error) {
	locators := selection.Locators()
	if locator == "" {
		locator = locators[0].Ref
	}
	index := slices.IndexFunc(locators, func(entry governance.Locator) bool { return locator == entry.Ref })
	if index < 0 {
		return acquire.Request{}, refusal("the selected Isabelle locator is not approved by the reviewed lock")
	}
	raw := selection.Raw()[0]
	name := tool.id
	if name == isabelleID {
		name = "Isabelle"
	}
	return acquire.Request{ArtifactID: name, URL: locators[index].URL, SHA256: raw.SHA256, Size: raw.Size,
		LocalInput: local, Budget: acquire.Large}, nil
}

func acquireInstallation(ctx context.Context, root string, tool toolSelection, local, locator string) error {
	if !supportedHost() {
		return unsupportedToolHost(tool)
	}
	selection, err := bindTool(root, tool, true)
	if err != nil {
		return err
	}
	request, err := acquireRequest(tool, selection, local, locator)
	if err != nil {
		return err
	}
	fetch := func(ctx context.Context, destination string) error {
		return acquire.File(ctx, request, destination)
	}
	_, err = install.Tree(ctx, root, selection, fetch, legacyTree(root, tool))
	return err
}

func legacyTree(root string, tool toolSelection) install.TreeLegacy {
	if tool.id != isabelleID {
		return install.TreeLegacy{}
	}
	cache := filepath.Join(root, ".cache", "raes-sdl", "tooling")
	return install.TreeLegacy{
		RawCarrier: filepath.Join(cache, "archives", isabelleHome+"_linux.tar.gz"),
		Derived: []string{
			filepath.Join(cache, isabelleID, isabelleHome),
			filepath.Join(cache, isabelleID, isabelleHome+".archive.sha256"),
		},
	}
}

func unsupportedToolHost(tool toolSelection) error {
	if tool.id == isabelleID {
		return refusal("the pinned Isabelle proof tool supports Linux x86_64 only")
	}
	return refusal("unsupported model-check host")
}

func requireInstallation(ctx context.Context, root string, tool toolSelection) (string, error) {
	if !supportedHost() {
		return "", unsupportedToolHost(tool)
	}
	selection, err := bindTool(root, tool, true)
	if err != nil {
		return "", err
	}
	tree, err := install.RequireTree(ctx, root, selection)
	if err != nil {
		if tool.id != isabelleID {
			return "", err
		}
		if err.Error() == "tool-installation: installation-missing" {
			return "", refusal("pinned Isabelle is not acquired; run the acquire command first")
		}
		return "", refusal("pinned Isabelle installation is invalid (" + err.Error() + ")")
	}
	if tool.id == isabelleID {
		return filepath.Join(tree, isabelleHome), nil
	}
	return tree, nil
}

func describeIsabelle(ctx context.Context, root, local string) (map[string]any, error) {
	tool := isabelleSelection()
	selection, err := bindTool(root, tool, false)
	if err != nil {
		return nil, err
	}
	request, err := acquireRequest(tool, selection, local, "")
	if err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp("", "raes-isabelle-describe-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	file, err := os.CreateTemp(stage, "archive-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	if acquireErr := acquire.File(ctx, request, file.Name()); acquireErr != nil {
		return nil, acquireErr
	}
	entries, err := archive.Tree(ctx, tool.format, file, archive.Ceiling, nil)
	if err != nil {
		return nil, err
	}
	descriptor, err := archive.Describe(entries, tool.format)
	if err != nil {
		return nil, err
	}
	if descriptor.Files == 0 || descriptor.Directories == 0 || descriptor.Bytes == 0 {
		return nil, errors.New("invalid installed tree")
	}
	return map[string]any{"format": descriptor.Format, "manifest_sha256": descriptor.ManifestSHA256,
		"file_count": descriptor.Files, "directory_count": descriptor.Directories,
		"symlink_count": descriptor.Symlinks, "expanded_bytes": descriptor.Bytes}, nil
}
