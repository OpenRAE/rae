package researchcapture

import (
	"os"
	"path/filepath"
)

// Coverage is a separate private output. It cannot supply comparison inputs or
// influence admission. An explicit CLI path is required; no host environment is copied.
func crossingCoverage(opts crossingOptions) (string, error) {
	if opts.coverage == "" {
		return "", nil
	}
	if !filepath.IsAbs(opts.coverage) {
		return "", usageError("crossing coverage output requires an absolute new directory")
	}
	if err := os.Mkdir(opts.coverage, 0700); err != nil {
		return "", refusal("crossing coverage output is unavailable")
	}
	for _, owner := range []string{"tooling", "product"} {
		if err := os.Mkdir(filepath.Join(opts.coverage, owner), 0700); err != nil {
			return "", err
		}
	}
	return opts.coverage, nil
}
func crossingSandbox(source, executable, input, output, coverage string) []string {
	mounts := []string{}
	if output != "" {
		mounts = append(mounts, "--bind", output, "/output")
	}
	if input != "" {
		mounts = append(mounts, readOnlyBindFlag, input, "/inputs")
	}
	if coverage != "" {
		mounts = append(mounts, "--bind", coverage, "/coverage")
	}
	args := replaySandbox(source, executable, mounts...)
	if coverage != "" {
		args = append(args[:len(args)-1], setEnvFlag, "GOCOVERDIR", "/coverage", "/instrument")
	}
	return args
}

func crossingCoverageFor(opts crossingOptions, owner string) string {
	if opts.coverage == "" {
		return ""
	}
	return filepath.Join(opts.coverage, owner)
}
