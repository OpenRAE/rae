package governance

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

type repoSizeReference struct {
	Name, Policy string
	Files        map[string]string
	Changed      []string
	Findings     []Finding
}

func TestRepoPolicySizeReference(t *testing.T) {
	for _, tc := range readReference[[]repoSizeReference](t, "repo-size-reference") {
		t.Run(tc.Name, func(t *testing.T) { checkRepoSizeReference(t, tc) })
	}
}

func checkRepoSizeReference(t *testing.T, tc repoSizeReference) {
	t.Helper()

	root := seedRepositoryReference(t, repositoryReference{Files: tc.Files})
	r, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.root.Close() }()
	value, err := yamlValue([]byte(tc.Policy), true)
	if err != nil {
		t.Fatal(err)
	}
	findings := repoSize(r, object(value), tc.Changed)
	if diff := cmp.Diff(tc.Findings, findings); diff != "" {
		t.Fatalf("findings (-source +native):\n%s", diff)
	}
}
