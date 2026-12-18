package cli

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"

	"github.com/spf13/pflag"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/internal/app/processing"
)

func backendFixturesSpec() spec {
	return spec{path: []string{groupConformance, "backend"}, summary: "Run the published backend conformance fixture suite for a profile.", define: func(flags *pflag.FlagSet) func(context.Context, call) int {
		profile := flags.String("profile", "orchestration-evaluation", "Backend profile id to validate.")
		fixtures := flags.String("fixtures-root", "", "Override the fixtures tree.")
		profiles := flags.String("profiles-root", "", "Override the backend profile tree.")
		format := flags.String("format", formatJSON, "Report format: json or text.")
		pathOption(flags, "fixtures-root", false)
		pathOption(flags, "profiles-root", false)
		annotate(flags, "format", "name", "output_format")
		choiceOption(flags, "format", false, formatJSON, "text")
		return func(ctx context.Context, c call) int {
			return c.backendFixtures(ctx, *profile, *fixtures, *profiles, *format)
		}
	}}
}

func (c call) backendFixtures(ctx context.Context, profile, fixturesPath, profilesPath, format string) (status int) {
	path := []string{groupConformance, "backend"}
	if message := c.choice(optionFormat, format); message != "" {
		return c.usage(message)
	}
	request, closeRoots := c.backendFixtureRequest(profile, fixturesPath, profilesPath)
	defer func() {
		if closeErr := closeRoots(); closeErr != nil {
			status = unexpected(ctx, path, closeErr)
		}
	}()

	report, err := processing.CheckBackendFixtures(ctx, request)
	if err != nil {
		if classified(err, fault.Operational) {
			c.errorf("error: the conformance fixture corpus could not be read")
			return 1
		}
		return unexpected(ctx, path, err)
	}
	if format == formatJSON {
		err = c.writeJSONBytes(report.JSON)
	} else {
		_, err = io.WriteString(c.streams.Out, report.Text+"\n")
	}
	if err != nil {
		return unexpected(ctx, path, err)
	}
	if !report.Passed {
		return 1
	}
	return 0
}

// A missing or unreadable override remains a filesystem failure for the owning
// corpus checker to classify as a missing profile, fixture set, or file.
type unavailableCorpus struct{ err error }

func (tree unavailableCorpus) Open(string) (fs.File, error) { return nil, tree.err }

func (c call) backendFixtureRequest(profile, fixturesPath, profilesPath string) (processing.BackendFixturesRequest, func() error) {
	var roots []*os.Root
	open := func(name string) fs.FS {
		if name == "" {
			return nil
		}
		root, err := os.OpenRoot(c.path(name))
		if err != nil {
			return unavailableCorpus{err}
		}
		roots = append(roots, root)
		return root.FS()
	}
	request := processing.BackendFixturesRequest{Release: c.host.Release, Profile: profile, Fixtures: open(fixturesPath), Profiles: open(profilesPath)}
	return request, func() error {
		var result error
		for _, root := range roots {
			result = errors.Join(result, root.Close())
		}
		return result
	}
}
