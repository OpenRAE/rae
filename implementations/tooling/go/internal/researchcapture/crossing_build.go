package researchcapture

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"path/filepath"
	"runtime/debug"
	"slices"
)

const crossingCoordinatorRole = "coordinator"

const crossingRuntimeModule = "github.com/OpenRAE/runtime/implementations/go"
const crossingRuntimeRepository = "OpenRAE/runtime"

func crossingBuildIdentities(ctx context.Context, tools map[string]string, state document, opts crossingOptions) (document, error) {
	opts, err := crossingSplitBuilds(ctx, opts)
	if err != nil {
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
	var runtime document
	if len(opts.runtimeSource.buildClosures) != 0 {
		runtime, err = crossingRuntimeBuildInputs(ctx, opts, approved)
		if err != nil {
			return nil, err
		}
		identities["runtime_compiler_inputs"] = runtime
	}
	for name, executable := range tools {
		identities[name], err = crossingToolBuild(executable, name, state, opts, closures, runtime)
		if err != nil {
			return nil, err
		}
	}
	identities["build_closure_sha256"] = append(closures, crossingClosureDigests(opts.runtimeSource)...)
	return identities, nil
}

func crossingToolBuild(executable, name string, state document, opts crossingOptions, closures []string, runtime document) (document, error) {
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
	if name == observerRole && runtime != nil {
		source[repositoryField], source[revisionKey] = crossingRuntimeRepository, runtime[revisionKey]
		source["build_closure_sha256"] = crossingClosureDigests(opts.runtimeSource)
		source["modules"] = runtime["modules"]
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

func crossingSplitBuilds(ctx context.Context, opts crossingOptions) (crossingOptions, error) {
	sdl := map[string]string{}
	runtime := make(map[string]string, len(opts.runtimeSource.buildClosures))
	maps.Copy(runtime, opts.runtimeSource.buildClosures)
	for name, sha := range opts.source.buildClosures {
		raw, err := readBuildClosure(name, sha)
		if err != nil {
			return opts, err
		}
		record, err := crossingClosureBuildRecord(ctx, raw, nil)
		if err != nil {
			return opts, err
		}
		switch record[repositoryField] {
		case referenceRepo:
			sdl[name] = sha
		case crossingRuntimeRepository:
			runtime[name] = sha
		default:
			return opts, refusal("crossing build closure has a foreign source repository")
		}
	}
	if len(sdl) == 0 || len(runtime) != 0 && opts.observer == "" {
		return opts, refusal("crossing requires SDL builds and an observer for runtime builds")
	}
	opts.source.buildClosures, opts.runtimeSource.buildClosures = sdl, runtime
	return opts, nil
}

func crossingRuntimeBuildInputs(ctx context.Context, opts crossingOptions, compiler document) (document, error) {
	record, err := crossingApprovedBuildRecord(ctx, opts.runtimeSource)
	if err != nil {
		return nil, err
	}
	if record[repositoryField] != crossingRuntimeRepository || !commitPattern.MatchString(text(record[revisionKey])) ||
		record["binary_sha256"] != opts.observerSHA || record["go_version"] != "go1.27.5" ||
		!digestPattern.MatchString(text(record["go_archive_sha256"])) || record["go_archive_sha256"] != compiler["go_archive_sha256"] ||
		!equalCaptureJSON(record["build_configuration"], compiler["build_configuration"]) {
		return nil, refusal("runtime crossing build has a different source, executable, or compiler identity")
	}
	pins, err := crossingApprovedProjectPins(ctx, opts.runtimeSource)
	if err != nil {
		return nil, err
	}
	if err = crossingRuntimeSourcePins(record, pins); err != nil {
		return nil, err
	}
	command := false
	for name, sha := range opts.runtimeSource.buildClosures {
		raw, readErr := readBuildClosure(name, sha)
		if readErr != nil {
			return nil, readErr
		}
		found, readErr := crossingRuntimeClosure(ctx, raw, pins, record)
		if readErr != nil {
			return nil, readErr
		}
		command = command || found
	}
	if !command {
		return nil, refusal("runtime crossing build closure lacks its observer command")
	}
	return record, nil
}

func crossingRuntimeSourcePins(record document, pins map[string]string) error {
	var rows []any
	for _, value := range append(slices.Clone(values(record["checkout_inputs"])), values(record["build_sources"])...) {
		row := object(value)
		if row[repositoryField] != crossingRuntimeRepository {
			continue
		}
		if row[revisionKey] != record[revisionKey] {
			return refusal("runtime crossing source has a different revision")
		}
		rows = append(rows, document{pathField: row[pathField], sha256Field: row[sha256Field]})
	}
	if err := crossingCheckProjectPins(document{"project_files": rows}, pins); err != nil {
		return err
	}
	for _, name := range []string{"implementations/go/go.mod", goSourceSumFile} {
		if pins[name] == "" {
			return refusal("runtime crossing closure lacks its module files")
		}
	}
	return nil
}

func crossingRuntimeClosure(ctx context.Context, raw []byte, pins map[string]string, record document) (bool, error) {
	command := false
	decoder := json.NewDecoder(bytes.NewReader(raw))
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		var pkg buildPackage
		err := decoder.Decode(&pkg)
		if errors.Is(err, io.EOF) {
			return command, nil
		}
		if err != nil {
			return false, refusal("invalid runtime crossing build closure")
		}
		if pkg.Standard {
			continue
		}
		if err = crossingRuntimePackagePins(pkg, pins, record); err != nil {
			return false, err
		}
		command = command || pkg.ImportPath == crossingRuntimeModule+"/internal/runtime/crossingobserve"
	}
}

func crossingRuntimePackagePins(pkg buildPackage, pins map[string]string, record document) error {
	if pkg.Module == nil || pkg.Module.Replace != nil || !filepath.IsAbs(pkg.Dir) || !filepath.IsAbs(pkg.Module.Dir) {
		return refusal("runtime crossing package lacks its source module")
	}
	if !pkg.Module.Main {
		for _, value := range values(record["modules"]) {
			row := object(value)
			if row[pathField] == pkg.Module.Path && row[versionField] == pkg.Module.Version && row["sum"] == pkg.Module.Sum && validModuleChecksum(pkg.Module.Sum) {
				return nil
			}
		}
		return refusal("runtime crossing dependency differs from the approved build")
	}
	if pkg.Module.Path != crossingRuntimeModule {
		return refusal("runtime crossing package has a foreign main module")
	}
	for _, name := range slices.Concat(pkg.GoFiles, pkg.CgoFiles, pkg.CFiles, pkg.CXXFiles, pkg.MFiles, pkg.HFiles, pkg.FFiles,
		pkg.SFiles, pkg.SwigFiles, pkg.SwigCXXFiles, pkg.SysoFiles, pkg.EmbedFiles) {
		relative, err := filepath.Rel(pkg.Module.Dir, filepath.Join(pkg.Dir, name))
		if err != nil || !safePath(name) || !filepath.IsLocal(name) || !filepath.IsLocal(relative) || pins["implementations/go/"+filepath.ToSlash(relative)] == "" {
			return refusal("runtime crossing package source is outside the approved build")
		}
	}
	return nil
}

func crossingExecutableSource(role string, source document) error {
	closures, ok := source["build_closure_sha256"].([]string)
	if source[repositoryField] != referenceRepo && (role != observerRole || source[repositoryField] != crossingRuntimeRepository) ||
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
		if source[repositoryField] == crossingRuntimeRepository {
			module = crossingRuntimeModule
		}
		command = module + "/internal/runtime/crossingobserve"
	}
	if err := crossingExecutableSource(role, source); err != nil {
		return nil, err
	}
	if info.Main.Path != module || info.Main.Replace != nil {
		return nil, refusal("crossing executable has a different main module identity")
	}
	if err := crossingExecutableDependencies(info, source); err != nil {
		return nil, err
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

func crossingExecutableDependencies(info *debug.BuildInfo, source document) error {
	if source[repositoryField] == crossingRuntimeRepository {
		modules := values(source["modules"])
		if len(modules) != len(info.Deps) {
			return refusal("crossing executable dependencies differ from the approved runtime build")
		}
		for i, dependency := range info.Deps {
			row := object(modules[i])
			if dependency.Replace != nil || row[pathField] != dependency.Path || row[versionField] != dependency.Version ||
				row["sum"] != dependency.Sum || !validModuleChecksum(dependency.Sum) {
				return refusal("crossing executable dependencies differ from the approved runtime build")
			}
		}
	}
	return nil
}
