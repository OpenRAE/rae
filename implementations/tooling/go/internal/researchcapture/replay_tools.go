package researchcapture

import (
	"os"
	"path/filepath"
	"strings"
)

// Only the trusted caller supplies these executable identities. Checked records
// never contribute paths, pins, mount names, or additional tool kinds.
func stageReplayTools(stage string, options captureOptions) (map[string]document, []string, error) {
	if options.observer == "" && options.observerSHA == "" && options.solver == "" && options.solverSHA == "" && options.proof == "" && options.proofSHA == "" {
		return nil, nil, nil
	}
	if options.observer == "" || options.observerSHA == "" {
		return nil, nil, refusal("native replay requires an approved observer and independent digest")
	}
	tools := map[string]document{}
	mounts := []string{"--dir", "/tools"}
	for _, spec := range []struct{ name, path, sha string }{
		{"observer", options.observer, options.observerSHA}, {"solver", options.solver, options.solverSHA}, {"proof", options.proof, options.proofSHA},
	} {
		if spec.path == "" && spec.sha == "" {
			continue
		}
		if spec.path == "" || spec.sha == "" {
			return nil, nil, refusal("replay " + spec.name + " requires an executable and independent digest")
		}
		dir := filepath.Join(stage, spec.name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			return nil, nil, err
		}
		program, err := stageInstrument(dir, spec.path, spec.sha)
		if err != nil {
			return nil, nil, refusal("replay " + spec.name + " does not match the approved executable identity")
		}
		name := "/tools/" + spec.name
		tools[spec.name] = document{pathField: name, sha256Field: spec.sha}
		mounts = append(mounts, readOnlyBindFlag, program, name)
	}
	return tools, mounts, nil
}

func crossingProofMounts(bundle string, options captureOptions) ([]string, error) {
	if options.proof == "" || options.proofSHA == "" || !filepath.IsAbs(options.proofCache) || !safePath(strings.TrimPrefix(options.proofCache, "/")) {
		return nil, refusal("crossing replay requires independently selected proof inputs and cache")
	}
	current := "/"
	for part := range strings.SplitSeq(strings.TrimPrefix(filepath.Clean(options.proofCache), "/"), "/") {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, refusal("proof cache path is missing or uses a symbolic link")
		}
	}
	source := filepath.Join(options.proofCache, "mcrl2")
	info, err := os.Lstat(source)
	if err != nil || !ownedPrivate(info, true) {
		return nil, refusal("qualified mCRL2 cache namespace is unavailable")
	}
	relative := ".cache/raes-sdl/tooling/installations/mcrl2"
	if err = os.MkdirAll(filepath.Join(bundle, relative), 0o700); err != nil {
		return nil, err
	}
	return []string{readOnlyBindFlag, source, filepath.Join(bundleMount, relative)}, nil
}
