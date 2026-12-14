package governance

import (
	"context"
	"fmt"
)

const specificationCoverageIndex = "docs/research/specification-coverage/bundle-manifest.json"
const specificationCoverageProtocol = "docs/research/specification-coverage/protocol-v1.json"
const specificationCoverageLimit = 256

type specificationBundle struct {
	repo                                     *repository
	manifest, protocol, snapshot, analysis   *mapping
	protocolPath, snapshotPath, analysisPath string
	findings                                 []Finding
	catalogs                                 map[string]map[string]*mapping
	ids                                      map[string]map[string]bool
}

type specificationSite struct {
	bundle *specificationBundle
	path   string
}

func checkSpecificationCoverageBundle(ctx context.Context, repo *repository, manifestPath string) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	bundle, err := loadSpecificationBundle(repo, manifestPath)
	if err != nil {
		return finish([]Finding{finding("specification-coverage-bundle-invalid", err.Error(), specificationCoverageIndex)}), nil
	}
	bundle.validateProtocol()
	bundle.validateSnapshot()
	bundle.validateAnalysis()
	return finish(bundle.findings), ctx.Err()
}

func loadSpecificationBundle(repo *repository, manifestPath string) (*specificationBundle, error) {
	manifest, err := researchBundleObject(repo, manifestPath)
	if err != nil {
		return nil, policyInputError("cannot load evidence record " + pythonRepr(manifestPath))
	}
	label := pythonRepr(manifestPath)
	if !researchFields(manifest, specificationManifestKeys) {
		return nil, policyInputError(researchFieldsMessage(manifest, specificationManifestKeys, label))
	}
	if err := researchRevision(manifest.get("revision")); err != nil {
		return nil, err
	}
	bundle := &specificationBundle{repo: repo, manifest: manifest, catalogs: map[string]map[string]*mapping{}, ids: map[string]map[string]bool{}}
	fields := []struct {
		name   string
		path   *string
		result **mapping
	}{
		{researchProtocolField, &bundle.protocolPath, &bundle.protocol}, {researchSnapshotField, &bundle.snapshotPath, &bundle.snapshot}, {researchAnalysisField, &bundle.analysisPath, &bundle.analysis},
	}
	for _, field := range fields {
		path := scientificString(manifest, field.name+"_path")
		if _, exists := researchRegularPath(repo, path); !exists {
			return nil, policyInputError(fmt.Sprintf("%s contains unsafe or missing %s_path", label, field.name))
		}
		pin := scientificString(manifest, field.name+"_sha256")
		if !relatedWorkSHA.MatchString(pin) {
			return nil, policyInputError(fmt.Sprintf("%s contains invalid %s_sha256", label, field.name))
		}
		document, err := researchDocumentBytes(repo, manifest, manifestPath, field.name)
		if err != nil {
			return nil, err
		}
		if researchDigest(document.raw) != pin {
			return nil, policyInputError(fmt.Sprintf("%s contains stale %s_sha256", label, field.name))
		}
		document, err = researchDocumentParse(document)
		if err != nil {
			return nil, err
		}
		*field.path, *field.result = *document.path, document.value
	}
	return bundle, nil
}

func (site specificationSite) add(rule, message string) {
	site.bundle.findings = append(site.bundle.findings, finding("specification-coverage-"+rule, message, site.path))
}

func (site specificationSite) shape(raw any, fields, rule, label string) bool {
	if message := researchShape(raw, fields, label); message != "" {
		site.add(rule, message)
		return false
	}
	return true
}

func (site specificationSite) list(raw any, rule, label string) []any {
	rows, list := raw.([]any)
	switch {
	case !list:
		site.add(rule, label+" must be a list")
	case len(rows) > specificationCoverageLimit:
		site.add(rule, fmt.Sprintf("%s exceeds %d entries", label, specificationCoverageLimit))
	default:
		return rows
	}
	return nil
}
