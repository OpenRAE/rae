package release

import "testing"

func TestNativeBuildVersionUsesIndependentGoVersion(t *testing.T) {
	previous := buildVersion
	t.Cleanup(func() { buildVersion = previous })
	buildVersion = "0.1.0"
	if got := Version(); got != "0.1.0" {
		t.Errorf("Version()=%q; want 0.1.0", got)
	}
	buildVersion = ""
	if got := Version(); got != version {
		t.Errorf("Version()=%q; want %q", got, version)
	}
}
