package researchcapture

import (
	"os"
	"path/filepath"
)

// Only the trusted caller supplies these executable identities. Checked records
// never contribute paths, pins, mount names, or additional tool kinds.
func stageReplayTools(stage string, options captureOptions) (map[string]document, []string, error) {
	if options.observer == "" && options.observerSHA == "" && options.solver == "" && options.solverSHA == "" {
		return nil, nil, nil
	}
	if options.observer == "" || options.observerSHA == "" {
		return nil, nil, refusal("native replay requires an approved observer and independent digest")
	}
	tools := map[string]document{}
	mounts := []string{"--dir", "/tools"}
	for _, spec := range []struct{ name, path, sha string }{
		{observerRole, options.observer, options.observerSHA}, {"solver", options.solver, options.solverSHA},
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
