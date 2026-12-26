package sdl_test

import (
	"os"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const sdlFixtures = "contracts/fixtures/sdl/"

func parseFixture(file string, policy sdl.MigrationPolicy) error {
	options := sdl.DefaultParseOptions()
	options.MigrationPolicy = policy
	_, err := sdl.ParseFile(os.DirFS(repositoryRoot), file, options)
	return err
}

// The directory of a YAML fixture states its result.
func TestPublishedSDLFixturesKeepTheirResult(t *testing.T) {
	for _, file := range append(exampleFiles(t, sdlFixtures+"*/valid/*.yaml"), exampleFiles(t, sdlFixtures+"*/valid/migration/*.yaml")...) {
		if err := parseFixture(file, sdl.RejectMigration); err != nil {
			t.Errorf("%s: %v, want acceptance", strings.TrimPrefix(file, sdlFixtures), err)
		}
	}
	for _, file := range exampleFiles(t, sdlFixtures+"*/invalid/*.yaml") {
		if err := parseFixture(file, sdl.RejectMigration); err == nil {
			t.Errorf("%s: accepted, want refusal", strings.TrimPrefix(file, sdlFixtures))
		}
	}
}

func TestMigrationFixturesNeedAnExplicitPolicy(t *testing.T) {
	for _, file := range exampleFiles(t, sdlFixtures+"sdl-yaml-v1/migration/*.yaml") {
		if err := parseFixture(file, sdl.RejectMigration); err == nil {
			t.Errorf("%s: accepted without a migration policy", file)
		}
		if err := parseFixture(file, sdl.AcceptMigration); err != nil {
			t.Errorf("%s: %v, want acceptance with the migration policy", file, err)
		}
	}
}
