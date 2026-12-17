package researchcapture

import (
	"context"
	"debug/buildinfo"
	"slices"
)

func crossingBuildIdentities(ctx context.Context, tools map[string]string, state document, opts crossingOptions) (document, error) {
	approved, err := crossingApprovedBuildRecord(ctx, opts.source)
	if err != nil {
		return nil, err
	}
	identities := document{"approved_compiler_inputs": approved}
	for name, executable := range tools {
		info, err := buildinfo.ReadFile(executable)
		if err != nil || info.GoVersion != "go1.27.5" {
			return nil, refusal("crossing executable lacks the locked Go compiler identity")
		}
		command := "github.com/OpenRAE/rae/implementations/tooling/go/cmd/" + map[string]string{crossingModelRole: "crossingcheck", crossingValidationRole: "crossingcheck", crossingProofRole: "prooftool"}[name]
		if name == observerRole {
			command = "github.com/OpenRAE/rae/implementations/go/internal/runtime/crossingobserve"
		}
		if info.Path != command {
			return nil, refusal("crossing executable has a different command identity")
		}
		settings := document{}
		for _, setting := range info.Settings {
			settings[setting.Key] = setting.Value
		}
		if settings["vcs.revision"] != state["base_revision"] || settings["GOOS"] != "linux" || settings["GOARCH"] != "amd64" {
			return nil, refusal("crossing executable has a different source or platform identity")
		}
		identities[name] = document{"go_version": info.GoVersion, "command": info.Path, "main_module": info.Main, "dependencies": info.Deps, "settings": settings}
	}
	closures := []string{}
	for _, sha := range opts.source.buildClosures {
		closures = append(closures, sha)
	}
	slices.Sort(closures)
	identities["build_closure_sha256"] = closures
	return identities, nil
}
