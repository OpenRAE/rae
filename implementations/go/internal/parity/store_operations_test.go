package parity

import (
	"errors"
	"testing"
)

func TestStoreRunnerRefusesUntrustedFixturePathsAndSetup(t *testing.T) {
	const localSetup = `{"store":"ledger","commands":`
	for _, test := range []struct {
		name  string
		input Case
	}{
		{"foreign command", Case{Args: []string{"runtime", "other", "check", "ledger"}}},
		{"missing path", Case{Args: []string{"runtime", "store", "check"}}},
		{"path outside the fixture", Case{Args: []string{"runtime", "store", "check", "../ledger"}}},
		{"file outside the fixture", Case{Files: map[string][]byte{"../ledger": {1}}}},
		{"malformed setup", Case{Files: map[string][]byte{"setup.json": []byte(`{`)}}},
		{"store outside the fixture", Case{Files: map[string][]byte{"setup.json": []byte(`{"store":"../ledger"}`)}}},
		{"foreign setup command", Case{Files: map[string][]byte{"setup.json": []byte(localSetup + `[["runtime","other","check","ledger"]]}`)}}},
		{"failed setup command", Case{Files: map[string][]byte{"setup.json": []byte(localSetup + `[["runtime","store","check","missing","--target=stub","--run-scope=run:parity"]]}`)}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := storeRunner(t.Context(), test.input)
			if result != nil || !errors.Is(err, errStoreFixture) {
				t.Fatalf("bad fixture returned %q, %v", result, err)
			}
		})
	}
}
