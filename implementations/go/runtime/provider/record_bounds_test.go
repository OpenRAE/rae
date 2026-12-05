package provider_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

func TestOperationRecordRejectsInvalidReceiptAndStatusJoins(t *testing.T) {
	for _, row := range []struct {
		name   string
		change func(*provider.OperationRecordData) error
	}{
		{"unaccepted receipt", func(data *provider.OperationRecordData) error {
			return data.Receipt.Accepted.UnmarshalJSON([]byte("false"))
		}},
		{"different operation", func(data *provider.OperationRecordData) error {
			return data.Status.OperationId.UnmarshalJSON([]byte(`"different-operation"`))
		}},
		{"different domain", func(data *provider.OperationRecordData) error {
			return data.Status.Domain.UnmarshalJSON([]byte(`"evaluation"`))
		}},
		{"different submission time", func(data *provider.OperationRecordData) error {
			return data.Status.SubmittedAt.UnmarshalJSON([]byte(`"2026-01-01T00:00:01Z"`))
		}},
		{"status predates submission", func(data *provider.OperationRecordData) error {
			return data.Status.UpdatedAt.UnmarshalJSON([]byte(`"2025-12-31T23:59:59Z"`))
		}},
		{"unbounded history head", func(data *provider.OperationRecordData) error {
			data.DecisionHistoryHeads = map[string]*string{"decisions": new(strings.Repeat("x", 513))}
			return nil
		}},
		{"source operation is its own parent", setRecordParentToSelf},
	} {
		t.Run(row.name, func(t *testing.T) {
			data := recordInput(t)
			if err := row.change(&data); err != nil {
				t.Fatal(err)
			}
			if _, err := provider.NewOperationRecord(data); err == nil {
				t.Fatal("inconsistent receipt and status were retained")
			}
		})
	}
}

func setRecordParentToSelf(data *provider.OperationRecordData) error {
	scope, _ := data.Receipt.Context.Value()
	self, _ := data.Receipt.OperationId.Value()
	if err := setRecordFixtureField(&scope.ParentOperationId, self); err != nil {
		return err
	}
	if err := setRecordFixtureField(&data.Receipt.Context, scope); err != nil {
		return err
	}
	return setRecordFixtureField(&data.Status.Context, scope)
}

func setRecordFixtureField[T any](field *binding.Field[T], value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return field.UnmarshalJSON(raw)
}

func TestOperationRecordEnforcesTheDiagnosticLimit(t *testing.T) {
	data := recordInput(t)
	advisory := map[string]string{
		"code": "runtime.fixture-advisory", "domain": "runtime", "address": "/state",
		"message": "A runtime advisory.", "severity": "info",
	}
	diagnostics := slices.Repeat([]map[string]string{advisory}, 1024)
	if err := setRecordFixtureField(&data.Status.Diagnostics, diagnostics); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.NewOperationRecord(data); err != nil {
		t.Fatalf("record at the diagnostic limit was refused: %v", err)
	}
	if err := setRecordFixtureField(&data.Status.Diagnostics, append(diagnostics, advisory)); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.NewOperationRecord(data); err == nil {
		t.Fatal("record above the diagnostic limit was retained")
	}
}

func TestOperationRecordRefusesInvalidAdmissionScope(t *testing.T) {
	scopes := make([]string, 65)
	for i := range scopes {
		scopes[i] = "role:" + strings.Repeat("x", i+1)
	}
	for _, row := range []struct {
		name   string
		member string
		value  any
	}{
		{"missing scope", "authorization_scope", []string{}},
		{"duplicate scope", "authorization_scope", []string{"role:operator", "role:operator"}},
		{"too many scopes", "authorization_scope", scopes},
		{"unknown operation kind", "operation_kind", "unregistered"},
		{"parent is not an identifier", "parent_operation_id", []string{"parent"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			original := recordInput(t)
			var declaration map[string]any
			context, _ := original.Receipt.Context.Value()
			raw, err := json.Marshal(context)
			if err != nil {
				t.Fatal(err)
			}
			decode(t, string(raw), &declaration)
			declaration[row.member] = row.value
			if receiptErr := setRecordFixtureField(&original.Receipt.Context, declaration); receiptErr != nil {
				t.Fatal(receiptErr)
			}
			if statusErr := setRecordFixtureField(&original.Status.Context, declaration); statusErr != nil {
				t.Fatal(statusErr)
			}
			record, err := provider.NewOperationRecord(original)
			if err == nil || record != nil {
				t.Fatal("invalid admission scope reached the retained ledger")
			}
		})
	}
}
