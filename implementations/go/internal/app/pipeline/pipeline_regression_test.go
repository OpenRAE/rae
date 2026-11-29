package pipeline

import (
	"errors"
	"os"
	"testing"
)

// The reference always checks the semantics of a materialized root, also
// when the caller requests the parse phase only.
func TestRegressionMaterializedRootIsSemanticallyChecked(t *testing.T) {
	raw, err := os.ReadFile("testdata/materialized-semantic-invalid.json")
	if err != nil {
		t.Fatal(err)
	}
	_, err = Run(t.Context(), Request{Source: raw, MigrationPolicy: "reject", Through: Parse})
	var failure *Error
	if !errors.As(err, &failure) || failure.Phase != SemanticValidation || failure.Class != Invalid {
		t.Fatalf("Run(materialized, Through: Parse) error = %v, want an invalid semantic validation failure", err)
	}
}
