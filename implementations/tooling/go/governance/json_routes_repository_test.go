package governance

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestEveryContractDocumentIsRoutedOrFrozen checks the whole contract tree. A
// document that names a published contract must reach the validation lane, or
// a content pin must freeze it.
func TestEveryContractDocumentIsRoutedOrFrozen(t *testing.T) {
	r, err := openRepository("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.root.Close() }()
	targets, err := collectJSONTargets(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	routed, err := frozenJSONRecords(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		routed[target.path] = true
	}
	documents := contractDocuments(t, r)
	if len(documents) == 0 {
		t.Fatal("no contract document")
	}
	for name, id := range documents {
		if !routed[name] {
			t.Errorf("%s names %s, but no route validates it", name, id)
		}
	}
}

// contractDocuments maps each positive document of a published contract to its contract.
func contractDocuments(t *testing.T, r *repository) map[string]string {
	t.Helper()
	published := publishedContractIDs(t, r)
	documents := map[string]string{}
	err := fs.WalkDir(r.root.FS(), "contracts", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(name) != ".json" {
			return err
		}
		if strings.HasPrefix(name, schemasPrefix) || strings.HasPrefix(name, "contracts/schema-publication") || strings.Contains(name, "/invalid/") {
			return nil
		}
		id, err := documentContractID(r, name)
		if err == nil && published[id] {
			documents[name] = id
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return documents
}

func publishedContractIDs(t *testing.T, r *repository) map[string]bool {
	t.Helper()
	catalog, err := readPublicationCatalog(r, r.text)
	if err != nil {
		t.Fatal(err)
	}
	published := map[string]bool{}
	rows, _ := catalog.get("schemas").([]any)
	for _, row := range rows {
		if id, ok := object(row).get("contract_id").(string); ok {
			published[id] = true
		}
	}
	if len(published) == 0 {
		t.Fatal("no published contract")
	}
	return published
}

func documentContractID(r *repository, name string) (string, error) {
	text, err := r.text(name)
	if err != nil {
		return "", err
	}
	value, err := decodeJSON([]byte(text), 0, false)
	if err != nil {
		return "", err
	}
	version, _ := object(value).get("schema_version").(string)
	return strings.ReplaceAll(version, "/", "-"), nil
}
