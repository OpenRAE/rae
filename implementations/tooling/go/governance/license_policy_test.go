package governance

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// licenseFixture copies the policy authorities and the alias evidence.
func licenseFixture(t *testing.T) *toolingFixture {
	t.Helper()
	paths := []string{licensePolicyPath, toolingSchemas[licensePolicyPath], licenseSnapshotPath}
	var policy struct {
		Aliases []struct{ Evidence string } `json:"aliases"`
	}
	readCheckoutJSON(t, licensePolicyPath, &policy)
	for _, alias := range policy.Aliases {
		paths = append(paths, alias.Evidence)
	}
	fixture := &toolingFixture{files: map[string][]byte{}}
	for _, name := range paths {
		data, err := os.ReadFile(filepath.Join(checkoutRoot, name)) // #nosec G304 -- Fixture paths come from the trusted checkout's own policy.
		if err != nil {
			t.Fatal(err)
		}
		fixture.files[name] = data
	}
	return fixture
}

func loadLicenseFixture(t *testing.T, fixture *toolingFixture) (licensePolicy, error) {
	t.Helper()
	root := t.TempDir()
	for name, data := range fixture.files {
		testWrite(t, root, name, data)
	}
	r, err := openRepository(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.root.Close() })
	return readLicensePolicy(r)
}

func TestLicensePolicyLoadsReviewedAuthority(t *testing.T) {
	t.Parallel()
	policy, err := loadLicenseFixture(t, licenseFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, grant := range []string{"MIT", "Apache-2.0", "CC0-1.0", "BSD-3-Clause", "Zlib"} {
		if !policy.allowed[grant] {
			t.Errorf("%s is not an allowed grant", grant)
		}
	}
}

func TestLicensePolicyRefusesDrift(t *testing.T) {
	t.Parallel()
	for name, mutate := range map[string]func(*testing.T, *toolingFixture){
		"extra allowed grant": func(t *testing.T, f *toolingFixture) {
			t.Helper()
			f.edit(t, licensePolicyPath, func(d map[string]any) { d["allowed_spdx"] = append(fixtureList(d["allowed_spdx"]), "GPL-2.0-only") })
		},
		"missing allowed grant": func(t *testing.T, f *toolingFixture) {
			t.Helper()
			f.edit(t, licensePolicyPath, func(d map[string]any) { d["allowed_spdx"] = fixtureList(d["allowed_spdx"])[1:] })
		},
		"changed snapshot bytes": func(_ *testing.T, f *toolingFixture) {
			f.files[licenseSnapshotPath] = append(f.files[licenseSnapshotPath], '\n')
		},
		"missing snapshot": func(_ *testing.T, f *toolingFixture) { delete(f.files, licenseSnapshotPath) },
		"changed alias evidence": func(t *testing.T, f *toolingFixture) {
			t.Helper()
			var policy licensePolicyDocument
			if err := json.Unmarshal(f.files[licensePolicyPath], &policy); err != nil {
				t.Fatal(err)
			}
			f.files[policy.Aliases[0].Evidence] = []byte("changed\n")
		},
		"alias to an unlisted grant": func(t *testing.T, f *toolingFixture) {
			t.Helper()
			f.edit(t, licensePolicyPath, func(d map[string]any) { fixtureMap(fixtureList(d["aliases"])[0])["to"] = "GPL-2.0-only" })
		},
		"duplicate alias": func(t *testing.T, f *toolingFixture) {
			t.Helper()
			f.edit(t, licensePolicyPath, func(d map[string]any) {
				aliases := fixtureList(d["aliases"])
				d["aliases"] = append(aliases, aliases[0])
			})
		},
		"unknown policy field": func(t *testing.T, f *toolingFixture) {
			t.Helper()
			f.edit(t, licensePolicyPath, func(d map[string]any) { d["waiver"] = true })
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fixture := licenseFixture(t)
			mutate(t, fixture)
			if _, err := loadLicenseFixture(t, fixture); err == nil {
				t.Fatal("the changed policy was accepted")
			}
		})
	}
}

func TestLicenseComponentGrants(t *testing.T) {
	t.Parallel()
	policy, err := loadLicenseFixture(t, licenseFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, expression, selected string
		obligations, want          []string
	}{
		{"permissive", "MIT", "MIT", []string{"MIT"}, []string{"MIT"}},
		{"alias", "MIT License", "MIT License", []string{"MIT"}, []string{"MIT"}},
		{"ported code keeps both grants", "Apache-2.0 AND Zlib", "Apache-2.0 AND Zlib", []string{"Apache-2.0", "Zlib"}, []string{"Apache-2.0", "Zlib"}},
		{"permissive branch", "GPL-2.0-only OR MIT", "MIT", []string{"MIT"}, []string{"MIT"}},
		{"missing obligation", "MIT AND Apache-2.0", "MIT AND Apache-2.0", []string{"MIT"}, nil},
		{"unapproved exception", "MIT WITH LLVM-exception", "MIT WITH LLVM-exception", []string{"MIT WITH LLVM-exception"}, nil},
		{"LGPL", "LGPL-3.0-only", "LGPL-3.0-only", []string{"LGPL-3.0-only"}, nil},
		{"GPL", "GPL-2.0-only", "GPL-2.0-only", []string{"GPL-2.0-only"}, nil},
		{"AGPL", "AGPL-3.0-only", "AGPL-3.0-only", []string{"AGPL-3.0-only"}, nil},
		{"MPL", "MPL-2.0", "MPL-2.0", []string{"MPL-2.0"}, nil},
		{"unlisted", "CDLA-Permissive-2.0", "CDLA-Permissive-2.0", []string{"CDLA-Permissive-2.0"}, nil},
		{"unknown", "NOASSERTION", "NOASSERTION", []string{"NOASSERTION"}, nil},
		{"empty", "", "", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := policy.grants(tc.expression, tc.selected, tc.obligations)
			if tc.want == nil {
				if err == nil {
					t.Fatalf("grants = %v, want a refusal", got)
				}
				return
			}
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("grants = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

// TestLicenseProhibitedFamilyOverridesAllowedGrant keeps the family refusal
// independent of the allowed list.
func TestLicenseProhibitedFamilyOverridesAllowedGrant(t *testing.T) {
	t.Parallel()
	policy := licensePolicy{allowed: map[string]bool{"GPL-2.0-only": true, "SSPL": true, "MIT": true}, prohibited: []string{"GPL-*", "SSPL"}}
	for _, grant := range []string{"GPL-2.0-only", "SSPL"} {
		if _, err := policy.grants(grant, grant, []string{grant}); !errors.Is(err, errLicenseGrant) {
			t.Errorf("%s: error = %v, want a grant refusal", grant, err)
		}
	}
	if _, err := policy.grants("MIT", "MIT", []string{"MIT"}); err != nil {
		t.Errorf("MIT: %v", err)
	}
}
