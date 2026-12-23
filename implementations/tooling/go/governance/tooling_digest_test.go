package governance

import (
	"strings"
	"testing"
)

// TestToolingPolicyDigestBindsEachAuthority changes or removes one authority
// at a time. White space in a JSON authority does not change the digest.
func TestToolingPolicyDigestBindsEachAuthority(t *testing.T) {
	fixture := newToolingFixture(t)
	root := fixture.write(t)
	digest := func() string {
		t.Helper()
		value, err := ToolingPolicyDigest(root)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	base := digest()
	names := []string{licenseSnapshotPath}
	for _, name := range toolingPolicyPaths {
		names = append(names, name, toolingSchemas[name])
	}
	for _, name := range names {
		original := string(fixture.files[name])
		testWrite(t, root, name, []byte(original+"\n"))
		if digest() != base {
			t.Errorf("%s: white space changed the digest", name)
		}
		testWrite(t, root, name, []byte(strings.Replace(original, "{", `{"changed": true, `, 1)))
		if digest() == base {
			t.Errorf("%s: a changed authority kept the digest", name)
		}
		testWrite(t, root, name, []byte("{"))
		if value, err := ToolingPolicyDigest(root); err == nil {
			t.Errorf("%s: a malformed authority gave the digest %s", name, value)
		}
		testWrite(t, root, name, []byte(original))
	}
	if digest() != base {
		t.Fatal("the restored authorities give another digest")
	}
}
