package governance

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
)

const jsonArtifactCheck = "json-artifacts"
const jsonValidationRule = "json-schema-validation"

func (c *checker) jsonArtifacts(ctx context.Context, r *repository) (Report, error) {
	paths, err := r.changed(ctx, c.request)
	if err != nil {
		return Report{}, err
	}
	if len(paths) == 0 {
		paths = nil
	}
	targets, err := collectJSONTargets(r, paths)
	if err != nil {
		return Report{}, err
	}
	if len(targets) == 0 {
		return finish(nil), nil
	}
	if err := jsonWorkerSetting(); err != nil {
		return Report{}, err
	}
	failures := []Finding{}
	for _, batch := range jsonValidationBatches(targets) {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		if err := c.validateJSONBatch(r, batch); err != nil {
			if errors.Is(err, errSchemaPattern) {
				return Report{}, err
			}
			// The reference wraps check-jsonschema's implementation-specific prose.
			// Keep its rule, deterministic batch order and complete affected path set.
			failures = append(failures, finding(jsonValidationRule, strings.Join(batch.paths, ", ")+": schema validation failed", ""))
		}
	}
	return finish(failures), nil
}

type jsonValidationBatch struct {
	paths        []string
	schema, mode string
}

func jsonValidationBatches(targets []jsonTarget) []jsonValidationBatch {
	meta := []string{}
	groups := map[string][]string{}
	for _, target := range targets {
		switch target.mode {
		case jsonMetaschemaMode:
			meta = append(meta, target.path)
		case jsonSchemaMode:
			groups[target.schema] = append(groups[target.schema], target.path)
		}
	}
	batches := []jsonValidationBatch{}
	slices.Sort(meta)
	if len(meta) > 0 {
		batches = append(batches, jsonValidationBatch{paths: meta, mode: jsonMetaschemaMode})
	}
	keys := []string{}
	for schema := range groups {
		keys = append(keys, schema)
	}
	slices.Sort(keys)
	for _, schema := range keys {
		slices.Sort(groups[schema])
		batches = append(batches, jsonValidationBatch{groups[schema], schema, jsonSchemaMode})
	}
	return batches
}

func (c *checker) validateJSONBatch(r *repository, batch jsonValidationBatch) error {
	if batch.mode == jsonMetaschemaMode {
		return validateJSONMetaschemas(r, batch.paths)
	}
	value, err := readJSONArtifact(r, batch.schema)
	if err != nil {
		return err
	}
	schema, err := compileCandidate(value, false, true)
	if err != nil {
		return err
	}
	for _, name := range batch.paths {
		value, err := c.sealedJSONArtifact(r, name)
		if err != nil {
			return err
		}
		if err := schema.Validate(schemaTransport(value)); err != nil {
			return err
		}
	}
	return nil
}

// sealedJSONArtifact reads one artifact. A contract fixture can omit derived
// fields, so the contract owner fills them before the schema check.
func (c *checker) sealedJSONArtifact(r *repository, name string) (any, error) {
	value, err := readJSONArtifact(r, name)
	parts := strings.Split(name, "/")
	if err != nil || !strings.HasPrefix(name, contractFixturesPrefix) || len(parts) < 5 {
		return value, err
	}
	text, err := r.text(name)
	if err != nil {
		return nil, err
	}
	validator, err := c.contractValidator()
	if err != nil {
		return nil, err
	}
	contract, kind := parts[len(parts)-3], parts[len(parts)-2]
	sealed, err := admission.SealFixture(validator, contract, kind, []byte(text), referenceLimits())
	if err != nil {
		return nil, err
	}
	return decodeJSON(sealed, 0, false)
}

func readJSONArtifact(r *repository, name string) (any, error) {
	if !regularRepoFile(r, name) {
		return nil, policyInputError("JSON source is not a regular in-repository file")
	}
	text, err := r.text(name)
	if err != nil {
		return nil, err
	}
	value, err := decodeJSON([]byte(text), 0, false)
	if err != nil {
		return nil, policyInputError(name + " is not UTF-8 JSON within the decoder limits")
	}
	if err := checkSchemaJSON(value); err != nil {
		return nil, err
	}
	return value, nil
}

func jsonWorkerSetting() error {
	value, set := os.LookupEnv("RAES_JSON_SCHEMA_WORKERS")
	if !set {
		return nil
	}
	integer, valid := pythonIntegerText(value)
	if !valid {
		return policyInputError("RAES_JSON_SCHEMA_WORKERS must be an integer")
	}
	text := integer
	if text == "0" || strings.HasPrefix(text, "-") {
		return policyInputError("RAES_JSON_SCHEMA_WORKERS must be at least one")
	}
	return nil
}

func validateJSONMetaschemas(r *repository, paths []string) error {
	for _, name := range paths {
		value, err := readJSONArtifact(r, name)
		if err != nil {
			return err
		}
		if err := checkCandidateMeta(value, false); err != nil {
			return err
		}
	}
	return nil
}
