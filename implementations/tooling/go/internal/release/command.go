package release

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/tooling/go/governance"
)

const profilePath = "implementations/tooling/release/profile.json"
const nativeWorkflow = ".github/workflows/go-release.yml"
const licenseFilename = "LICENSE"
const noticesFilename = "THIRD_PARTY_NOTICES.md"
const buildSDLOperation = "build-sdl"
const stageSDLOperation = "stage-sdl"
const productModuleDir = "implementations/go"
const productPathPrefix = productModuleDir + "/"
const productGoModPath = "implementations/go/go.mod"
const productGoSumPath = "implementations/go/go.sum"

type options struct{ command, repo, candidate, dist, evidence, tag, sourceSHA, sink, releaseID string }

// Run executes a native release operation. Refusals emit no usable standard
// output; unexpected failures retain the tooling command's status 70 boundary.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return run(ctx, args, stdout, stderr, operate)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer, operation func(context.Context, options) (string, error)) int {
	opts, err := parseOptions(args, stderr)
	if err != nil {
		return 2
	}
	if checkErr := ctx.Err(); checkErr != nil {
		_, _ = fmt.Fprintln(stderr, "release operation cancelled")
		return 1
	}
	status, err := operation(ctx, opts)
	if err != nil {
		if _, known := fault.CategoryOf(err); known || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			_, _ = fmt.Fprintln(stderr, err)
			return 1
		}
		_, _ = fmt.Fprintln(stderr, "release operation failed unexpectedly")
		return 70
	}
	if _, checkErr := fmt.Fprintln(stdout, status); checkErr != nil {
		return 1
	}
	return 0
}

func parseOptions(args []string, stderr io.Writer) (options, error) {
	opts := options{}
	if len(args) == 0 || args[0] != buildOperation && args[0] != "verify" && args[0] != stageSDLOperation && args[0] != buildSDLOperation && args[0] != "verify-sdl" {
		_, _ = fmt.Fprintln(stderr, "usage: releaseevidence build|verify|stage-sdl|build-sdl|verify-sdl [options]")
		return opts, errors.New("invalid command")
	}
	opts.command = args[0]
	flags := flag.NewFlagSet("releaseevidence", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&opts.repo, "repo-root", ".", "trusted verifier and policy checkout")
	flags.StringVar(&opts.candidate, "candidate-root", "", "candidate Git object checkout (build and SDL verification)")
	flags.StringVar(&opts.dist, "distribution-dir", "", "exact distribution directory")
	flags.StringVar(&opts.evidence, "evidence-dir", "", "exact evidence directory")
	flags.StringVar(&opts.tag, "release-tag", "", "independent Go module tag")
	flags.StringVar(&opts.sourceSHA, "source-sha", "", "exact candidate source commit")
	flags.StringVar(&opts.releaseID, "release-id", "", "bound GitHub Release ID; absent for dry runs")
	flags.StringVar(&opts.sink, "emit-subjects", "", "new atomic publication handoff path")
	if checkErr := flags.Parse(args[1:]); checkErr != nil {
		return opts, checkErr
	}
	if flags.NArg() != 0 || opts.dist == "" || opts.sourceSHA == "" || opts.command != stageSDLOperation && (opts.evidence == "" || opts.tag == "") {
		_, _ = fmt.Fprintln(stderr, "release operation requires source, tag, distribution and evidence paths")
		return opts, errors.New("missing options")
	}
	if opts.candidate == "" {
		opts.candidate = opts.repo
	}
	return opts, nil
}

var sourcePattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
var numberPattern = regexp.MustCompile(`^[1-9][0-9]*$`)

func identityFromEnvironment(read func(string) string, sourceSHA, tag string) (releaseIdentity, error) {
	identity := releaseIdentity{Repository: read("GITHUB_REPOSITORY"), SourceSHA: sourceSHA, WorkflowRef: read("GITHUB_WORKFLOW_REF"), WorkflowSHA: read("GITHUB_WORKFLOW_SHA"), RunID: read("GITHUB_RUN_ID"), RunAttempt: read("GITHUB_RUN_ATTEMPT"), Tag: tag}
	if identity.Repository == "" || identity.WorkflowRef == "" || !sourcePattern.MatchString(identity.SourceSHA) || !sourcePattern.MatchString(identity.WorkflowSHA) || !numberPattern.MatchString(identity.RunID) || !numberPattern.MatchString(identity.RunAttempt) {
		return releaseIdentity{}, refuse("release-identity-incomplete")
	}
	return identity, nil
}

func loadProfile(root *os.Root) (releaseProfile, error) {
	data, err := readDocument(root, profilePath, profileInvalidCode, profileInvalidCode)
	if err != nil {
		return releaseProfile{}, err
	}
	var profile releaseProfile
	if json.Unmarshal(data, &profile) != nil || profile.Schema != "raes-go-release-profile/v1" || profile.Repository != "OpenRAE/sdl" || profile.ModulePath != "github.com/OpenRAE/rae/implementations/go" || profile.ModuleDir != productModuleDir || profile.TagPrefix != productPathPrefix || profile.Binary != "raes-mcp" || len(profile.Targets) != 1 || profile.Targets[0] != (target{OS: "linux", Arch: "amd64"}) || len(profile.Producers) == 0 {
		return releaseProfile{}, refuse(profileInvalidCode)
	}
	for _, producer := range profile.Producers {
		if producer.Issuer != "https://token.actions.githubusercontent.com" || producer.Repository != profile.Repository || producer.WorkflowRef != profile.Repository+"/"+nativeWorkflow+"@refs/heads/main" && producer.WorkflowRef != profile.Repository+"/"+nativeWorkflow+"@refs/heads/go-cutover" {
			return releaseProfile{}, refuse(profileInvalidCode)
		}
	}
	return profile, nil
}

func policyIdentity(root *os.Root, repo string) (map[string]string, error) {
	profile, err := fileIdentity(root, profilePath)
	if err != nil {
		return nil, err
	}
	tooling, err := governance.ToolingPolicyDigest(repo)
	if err != nil {
		return nil, refuse("release-policy-unavailable")
	}
	policy := map[string]string{"release_profile_sha256": profile.SHA256, "tooling_policy_sha256": tooling}
	hashes, err := sdlPolicyHashes(root)
	if err != nil {
		return nil, refuse("release-policy-unavailable")
	}
	maps.Copy(policy, hashes)
	return policy, nil
}

func operate(ctx context.Context, opts options) (string, error) {
	if opts.command == stageSDLOperation {
		return operateSDLStage(ctx, opts)
	}
	identity, err := identityFromEnvironment(os.Getenv, opts.sourceSHA, opts.tag)
	if err != nil {
		return "", err
	}
	identity.ReleaseID = opts.releaseID
	if opts.releaseID != "" && !numberPattern.MatchString(opts.releaseID) {
		return "", refuse("release-identity-incomplete")
	}
	root, err := openDirectory(opts.repo)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	profile, err := loadProfile(root)
	if err != nil {
		return "", err
	}
	if identity.Repository != profile.Repository {
		return "", refuse(runIdentityMismatchCode)
	}
	if _, checkErr := releaseVersion(identity.Tag, profile); checkErr != nil {
		return "", checkErr
	}
	policy, err := policyIdentity(root, opts.repo)
	if err != nil {
		return "", err
	}
	return operateRelease(ctx, opts, identity, profile, policy)
}

func operateRelease(ctx context.Context, opts options, identity releaseIdentity, profile releaseProfile, policy map[string]string) (string, error) {
	if opts.command == buildOperation || opts.command == buildSDLOperation {
		if opts.sink != "" {
			return "", refuse(publicationOutputCode)
		}
		if checkErr := buildRelease(ctx, opts, identity, profile, policy); checkErr != nil {
			return "", checkErr
		}
		return "release artifacts built and smoke-tested", nil
	}
	if checkErr := verifyRelease(ctx, opts, identity, profile, policy); checkErr != nil {
		return "", checkErr
	}
	return "release evidence admitted", nil
}

func operateSDLStage(ctx context.Context, opts options) (string, error) {
	if opts.sink != "" || opts.releaseID != "" {
		return "", refuse(publicationOutputCode)
	}
	if err := stageSDLSource(ctx, opts); err != nil {
		return "", err
	}
	return "SDL source admitted", nil
}

func verifyRelease(ctx context.Context, opts options, identity releaseIdentity, profile releaseProfile, policy map[string]string) error {
	// This fixed client belongs to the hosted runner, outside the candidate.
	return verifyReleaseUsing(ctx, opts, identity, profile, policy, func(ctx context.Context, args []string) ([]byte, error) {
		return runVerifierProcess(ctx, "/usr/bin/gh", args)
	})
}

func verifyReleaseUsing(ctx context.Context, opts options, identity releaseIdentity, profile releaseProfile, policy map[string]string, runner func(context.Context, []string) ([]byte, error)) error {
	evidence, err := openDirectory(opts.evidence)
	if err != nil {
		return err
	}
	defer func() { _ = evidence.Close() }()
	data, err := readDocument(evidence, indexFilename, "admission-evidence-oversized", "evidence-index-unparsable")
	if err != nil {
		return err
	}
	var index releaseIndex
	if checkErr := decodeDocument(data, &index); checkErr != nil {
		return checkErr
	}
	if checkErr := validateIndex(index, profile); checkErr != nil {
		return checkErr
	}
	if opts.sink != "" {
		if _, checkErr := os.Lstat(opts.sink); !errors.Is(checkErr, os.ErrNotExist) {
			return refuse(outputUnavailableCode)
		}
	}
	assets := []asset{}
	paths := map[string]string{}
	for _, record := range index.Subjects {
		assets = append(assets, record.File)
		paths[record.File.Filename] = filepath.Join(opts.dist, record.File.Filename)
	}
	for _, record := range index.Evidence {
		assets = append(assets, record)
		paths[record.Filename] = filepath.Join(opts.evidence, record.Filename)
	}
	indexAsset, err := fileIdentity(evidence, indexFilename)
	if err != nil {
		return err
	}
	assets = append(assets, indexAsset)
	paths[indexFilename] = filepath.Join(opts.evidence, indexFilename)
	workflow := profile.Repository + "/" + nativeWorkflow
	attestations, err := collectAttestations(ctx, assets, paths, identity, workflow, runner)
	if err != nil {
		return err
	}
	admitted, err := verifyAdmission(ctx, opts, index, identity, profile, policy, attestations)
	if err != nil {
		return err
	}
	if opts.sink != "" {
		return writeHandoff(opts.sink, admitted)
	}
	return nil
}
