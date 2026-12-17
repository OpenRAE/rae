package main

import "github.com/OpenRAE/rae/implementations/tooling/go/governance"

func toolIdentity(root string) (map[string]any, error) {
	selected, err := governance.Bind(root, governance.ArtifactRequest{ArtifactID: "mcrl2", Version: "202607.0", PlatformID: "linux-x86_64", ProfileID: "model-check-linux-x86_64"})
	if err != nil {
		return nil, err
	}
	raw, installed := selected.Raw(), selected.Installed()
	tree, ok := selected.Tree()
	if !ok || len(raw) != 1 || len(installed) != 1 || installed[0].Path != "usr/bin/ltscompare" || !installed[0].Executable {
		return nil, invalid("invalid model checker selection")
	}
	file := func(v governance.LockedObject) map[string]any {
		return map[string]any{"path": v.Path, "sha256": v.SHA256, "size": v.Size, "executable": v.Executable}
	}
	return map[string]any{"artifact_id": "mcrl2", termVersion: "202607.0", "raw": file(raw[0]), "installed_tree": map[string]any{"format": tree.Format, "manifest_sha256": tree.ManifestSHA256, "file_count": tree.FileCount, "directory_count": tree.DirectoryCount, "symlink_count": tree.SymlinkCount, "expanded_bytes": tree.ExpandedBytes}, "executable": file(installed[0]), "modes": modes(), "hiding": []string{termInternal}, "cpu_seconds": 30, "wall_seconds": 45, "address_space_bytes": 2147483648, "file_bytes": 1048576}, nil
}
