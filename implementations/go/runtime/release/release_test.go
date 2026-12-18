package release

import "testing"

func TestVersionUsesExecutableMetadataAndAnHonestFallback(t *testing.T) {
	before := version
	t.Cleanup(func() { version = before })
	version = "1.2.3"
	if got := Version(); got != "1.2.3" {
		t.Fatalf("version=%q", got)
	}
	version = ""
	if got := Version(); got == "" || got == "(devel)" {
		t.Fatalf("unversioned build claimed %q", got)
	}
}
