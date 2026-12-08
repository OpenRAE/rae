package governance

import (
	"errors"
	"testing"
)

// TestSchemaPatternErrorReachesSelectionCallers checks that a lock schema
// pattern outside the supported profile stays a configuration error through
// each acquisition adapter.
func TestSchemaPatternErrorReachesSelectionCallers(t *testing.T) {
	fixture := newToolingFixture(t)
	fixture.edit(t, toolingSchemas[artifactLockPath], func(schema map[string]any) { schema["pattern"] = "(?<=x)" })
	var source struct{ id, version string }
	fixture.edit(t, artifactLockPath, func(lock map[string]any) {
		for _, value := range fixtureList(lock["artifacts"]) {
			if artifact := fixtureMap(value); artifact["artifact_class"] == "source-snapshot" && source.id == "" {
				source.id, source.version = fixtureText(artifact["artifact_id"]), fixtureText(artifact["version"])
			}
		}
	})
	root := fixture.write(t)
	if _, err := LockedVersion(root, "go"); !errors.Is(err, errSchemaPattern) {
		t.Errorf("LockedVersion() error = %v, want the schema pattern error", err)
	}
	if _, err := LockedVersions(root, "go"); !errors.Is(err, errSchemaPattern) {
		t.Errorf("LockedVersions() error = %v, want the schema pattern error", err)
	}
	r, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.root.Close() }()
	if _, err := selectSourceSnapshot(r, source.id, source.version); !errors.Is(err, errSchemaPattern) {
		t.Errorf("selectSourceSnapshot() error = %v, want the schema pattern error", err)
	}
}
