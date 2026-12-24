package governance

import (
	"errors"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

const (
	toolingRoot          = "implementations/tooling"
	selectorBindingsPath = toolingRoot + "/selector-bindings.json"
	toolingSchemaRoot    = toolingRoot + "/schemas/"
	licensePolicyPath    = toolingRoot + "/license-policy.json"
	licenseInventoryPath = toolingRoot + "/license-inventory.json"
	licenseSnapshotPath  = toolingRoot + "/licenses/blueoak-v16.json"
)

// toolingPolicyPaths lists the closed policy authorities in reference order.
var toolingPolicyPaths = []string{ //nolint:gochecknoglobals // Fixed reference authority order.
	licensePolicyPath, licenseInventoryPath, artifactLockPath, artifactProfilesPath, artifactAdmissionPath, selectorBindingsPath,
}

// toolingSchemas binds each policy authority to its local schema.
var toolingSchemas = map[string]string{ //nolint:gochecknoglobals // Fixed reference schema bindings.
	licensePolicyPath:     toolingSchemaRoot + "license-policy.schema.json",
	licenseInventoryPath:  toolingSchemaRoot + "license-inventory.schema.json",
	artifactLockPath:      toolingSchemaRoot + "artifact-lock.schema.json",
	artifactProfilesPath:  toolingSchemaRoot + "profiles.schema.json",
	artifactAdmissionPath: toolingSchemaRoot + "admission-policy.schema.json",
	selectorBindingsPath:  toolingSchemaRoot + "selector-bindings.schema.json",
}

const (
	errToolingAuthority = selectionError("tooling authority is missing, unsafe, or malformed")
	errToolingShape     = selectionError("selected tooling authority has an invalid shape")
)

// selectionError is a selection refusal with the reference message.
type selectionError string

func (e selectionError) Error() string          { return string(e) }
func (selectionError) Category() fault.Category { return fault.InvalidInput }

// toolingDocuments holds the loaded policy authorities by path.
type toolingDocuments map[string]*mapping

// loadToolingDocuments loads and locally validates every policy authority.
// A missing or unreadable authority is a finding, never a fatal error.
func loadToolingDocuments(r *repository) (toolingDocuments, []Finding, error) {
	documents := toolingDocuments{}
	findings := []Finding{}
	for _, policyPath := range toolingPolicyPaths {
		schemaPath := toolingSchemas[policyPath]
		unsafe := ""
		for _, name := range []string{policyPath, schemaPath} {
			if !regularRepoFile(r, name) {
				unsafe = name
				break
			}
		}
		if unsafe != "" {
			findings = append(findings, finding("tooling-json-file", "policy authorities must be bounded regular files inside the repository", unsafe))
			continue
		}
		document, documentErr := readToolingJSON(r, policyPath)
		schema, schemaErr := readToolingJSON(r, schemaPath)
		if documentErr != nil || schemaErr != nil {
			findings = append(findings, finding("tooling-json-parse", "policy or schema could not be loaded and parsed safely", policyPath))
			continue
		}
		documents[policyPath] = document
		schemaFindings, err := toolingSchemaFindings(document, schema, policyPath, schemaPath)
		if err != nil {
			return nil, nil, err
		}
		findings = append(findings, schemaFindings...)
	}
	return documents, findings, nil
}

// readToolingJSON reads one bounded, duplicate-free JSON object. Nonstandard
// numbers and lone surrogates are refused, as in the other schema checks.
func readToolingJSON(r *repository, name string) (*mapping, error) {
	data, err := r.readLimit(name, toolingAuthorityLimit)
	if err != nil {
		return nil, err
	}
	value, err := decodeJSON(data, toolingAuthorityLimit, true)
	if err != nil {
		return nil, err
	}
	if err := checkSchemaJSON(value); err != nil {
		return nil, err
	}
	return object(value), nil
}

// readToolingDocument reads one authority for selection.
func readToolingDocument(r *repository, name string) (*mapping, error) {
	if !regularRepoFile(r, name) {
		return nil, errToolingAuthority
	}
	document, err := readToolingJSON(r, name)
	if err != nil {
		return nil, errToolingAuthority
	}
	return document, nil
}

// validateToolingRecord checks a document, or one named definition, against
// its authority's schema.
func validateToolingRecord(r *repository, document any, policyPath, definition string) error {
	schemaPath := toolingSchemas[policyPath]
	schema, err := readToolingDocument(r, schemaPath)
	if err != nil {
		return err
	}
	if definition != "" {
		wrapper := newMapping()
		wrapper.set("$ref", "#/$defs/"+definition)
		defs := schema.get("$defs")
		if defs == nil {
			defs = newMapping()
		}
		wrapper.set("$defs", defs)
		schema = wrapper
	}
	findings, err := toolingSchemaFindings(document, schema, policyPath, schemaPath)
	if err != nil {
		return err
	}
	if len(findings) > 0 {
		return errToolingShape
	}
	return nil
}

// toolingSchemaFindings validates a document offline. Each distinct failing
// instance location is one finding, as the reference iterates its errors.
// A schema pattern outside the native regular-expression syntax is a
// configuration error that refuses evaluation.
func toolingSchemaFindings(document any, schema *mapping, policyPath, schemaPath string) ([]Finding, error) {
	if nonlocalToolingReference(schema) {
		return []Finding{finding("tooling-schema-reference", "internal tooling schemas may use only local fragment references", schemaPath)}, nil
	}
	compiled, wellFormed, err := admitToolingSchema(schema)
	if err != nil {
		return nil, err
	}
	if !wellFormed {
		return []Finding{finding("tooling-schema", "internal tooling schema is malformed or nested too deeply", schemaPath)}, nil
	}
	err = compiled.Validate(schemaTransport(document))
	if err == nil {
		return nil, nil
	}
	findings := []Finding{}
	seen := map[string]bool{}
	for _, location := range schemaErrorLocations(err) {
		label := strings.Join(location, ".")
		if label == "" {
			label = "<root>"
		}
		if !seen[label] {
			seen[label] = true
			findings = append(findings, finding("tooling-schema", "schema validation failed at "+label, policyPath))
		}
	}
	return findings, nil
}

// admitToolingSchema compiles a schema. A schema that does not compile is
// malformed and reported as a finding; only a schema pattern outside the
// native syntax is an error.
func admitToolingSchema(schema *mapping) (*jsonschema.Schema, bool, error) {
	compiled, err := compileToolingSchema(schema)
	if errors.Is(err, errSchemaPattern) {
		return nil, false, err
	}
	return compiled, err == nil, nil
}

func compileToolingSchema(schema *mapping) (*jsonschema.Schema, error) {
	var profileError error
	compiler := schemaCompiler(true, &profileError)
	compiler.UseRegexpEngine(func(source string) (jsonschema.Regexp, error) {
		pattern, patternErr := compileToolingPattern(source)
		if errors.Is(patternErr, errSchemaPattern) {
			profileError = patternErr
		}
		return pattern, patternErr
	})
	meta, err := compiler.Compile(defaultMetaschema)
	if err != nil {
		return nil, err
	}
	err = meta.Validate(schemaTransport(schema))
	if profileError != nil {
		return nil, profileError
	}
	if err != nil {
		return nil, errToolingShape
	}
	transport, ok := schemaTransport(schema).(map[string]any)
	if !ok {
		return nil, errToolingShape
	}
	transport["$schema"] = defaultMetaschema
	const location = "urn:raes:private:tooling-record"
	if addErr := compiler.AddResource(location, transport); addErr != nil {
		return nil, addErr
	}
	compiled, err := compiler.Compile(location)
	if profileError != nil {
		return nil, profileError
	}
	return compiled, err
}
