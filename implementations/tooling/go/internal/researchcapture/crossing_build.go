package researchcapture

import (
	"context"
	"debug/buildinfo"
	"runtime/debug"
	"slices"
)

const crossingCoordinatorRole = "coordinator"

func crossingBuildIdentities(ctx context.Context, tools map[string]string, state document, opts crossingOptions) (document, error) {
	if err := crossingLocalBuilds(ctx, opts.source); err != nil {
		return nil, err
	}
	approved, err := crossingApprovedBuildRecord(ctx, opts.source)
	if err != nil {
		return nil, err
	}
	if approved[repositoryField] != referenceRepo || approved[revisionKey] != state["base_revision"] || approved["binary_sha256"] != opts.proofSHA {
		return nil, refusal("crossing compiler inputs have a different SDL source or executable identity")
	}
	identities := document{"approved_compiler_inputs": approved}
	closures := crossingClosureDigests(opts.source)
	for name, executable := range tools {
		identities[name], err = crossingToolBuild(executable, name, state, opts, closures)
		if err != nil {
			return nil, err
		}
	}
	identities["build_closure_sha256"] = closures
	return identities, nil
}

func crossingToolBuild(executable, name string, state document, opts crossingOptions, closures []string) (document, error) {
	info, err := buildinfo.ReadFile(executable)
	if err != nil {
		return nil, refusal("crossing executable lacks the locked Go compiler identity")
	}
	source := document{repositoryField: referenceRepo, revisionKey: state["base_revision"], "build_closure_sha256": closures,
		"executable_sha256": map[string]string{crossingModelRole: opts.modelSHA, crossingValidationRole: opts.validatorSHA, crossingProofRole: opts.proofSHA, observerRole: opts.observerSHA}[name]}
	if name == crossingCoordinatorRole {
		source["executable_sha256"], err = crossingCoordinatorSHA()
		if err != nil {
			return nil, err
		}
	}
	return crossingExecutableBuild(info, name, source)
}

func crossingClosureDigests(opts captureOptions) []string {
	closures := make([]string, 0, len(opts.buildClosures))
	for _, sha := range opts.buildClosures {
		closures = append(closures, sha)
	}
	slices.Sort(closures)
	return closures
}

// crossingLocalBuilds refuses a build closure that does not name this repository.
func crossingLocalBuilds(ctx context.Context, opts captureOptions) error {
	if len(opts.buildClosures) == 0 {
		return refusal("crossing requires approved SDL builds")
	}
	for name, sha := range opts.buildClosures {
		raw, err := readBuildClosure(name, sha)
		if err != nil {
			return err
		}
		record, err := crossingClosureBuildRecord(ctx, raw, nil)
		if err != nil {
			return err
		}
		if record[repositoryField] != referenceRepo {
			return refusal("crossing build closure has a foreign source repository")
		}
	}
	return nil
}

func crossingExecutableSource(source document) error {
	closures, ok := source["build_closure_sha256"].([]string)
	if source[repositoryField] != referenceRepo ||
		!commitPattern.MatchString(text(source[revisionKey])) || !digestPattern.MatchString(text(source["executable_sha256"])) || !ok || len(closures) == 0 {
		return refusal("crossing executable source identity is incomplete or foreign")
	}
	for i, sha := range closures {
		if !digestPattern.MatchString(sha) || i > 0 && closures[i-1] >= sha {
			return refusal("crossing executable build closures are invalid or duplicate")
		}
	}
	return nil
}

func crossingExecutableBuild(info *debug.BuildInfo, role string, source document) (document, error) {
	if info.GoVersion != "go1.27.5" {
		return nil, refusal("crossing executable lacks the locked Go compiler identity")
	}
	command := "github.com/OpenRAE/rae/implementations/tooling/go/cmd/" + map[string]string{crossingCoordinatorRole: "researchcapture", crossingModelRole: "crossingcheck", crossingValidationRole: "crossingcheck", crossingProofRole: "prooftool"}[role]
	module := "github.com/OpenRAE/rae/implementations/tooling/go"
	if role == observerRole {
		module = "github.com/OpenRAE/rae/implementations/go"
		command = module + "/internal/runtime/crossingobserve"
	}
	if err := crossingExecutableSource(source); err != nil {
		return nil, err
	}
	if info.Main.Path != module || info.Main.Replace != nil {
		return nil, refusal("crossing executable has a different main module identity")
	}
	if info.Path != command {
		return nil, refusal("crossing executable has a different command identity")
	}
	settings := document{}
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	if settings["vcs.revision"] != source[revisionKey] || settings["GOOS"] != "linux" || settings["GOARCH"] != "amd64" {
		return nil, refusal("crossing executable has a different source or platform identity")
	}
	return document{"source": source, "go_version": info.GoVersion, "command": info.Path, "main_module": info.Main, "dependencies": info.Deps, "settings": settings}, nil
}
