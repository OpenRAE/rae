package governance

import (
	"context"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"
)

func checkSpecificationCoverage(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	if _, err := researchBundleObject(repo, specificationCoverageIndex); err != nil {
		return specificationInventoryFailure(err), ctx.Err()
	}
	inventory, err := researchcapture.Inspect(ctx, repo.dir, request.Tool)
	if err != nil {
		if ctx.Err() != nil {
			return Report{}, ctx.Err()
		}
		return specificationInventoryFailure(err), nil
	}
	bundles, selected, err := loadSpecificationInventory(repo, inventory)
	if err != nil {
		return specificationInventoryFailure(err), ctx.Err()
	}
	var findings []Finding
	for _, bundle := range bundles {
		bundle.validateProtocol()
		bundle.validateSnapshot()
		if bundle == selected {
			observer, err := openResearchObserver(request.ObserverPath, request.ObserverSHA256)
			if err != nil {
				return Report{}, err
			}
			err = bundle.replaySpecificationArtifacts(ctx, observer)
			_ = observer.file.Close()
			if err != nil {
				return Report{}, err
			}
		}
		bundle.validateAnalysis()
		findings = append(findings, bundle.findings...)
	}
	return finish(findings), ctx.Err()
}

func specificationInventoryFailure(err error) Report {
	return finish([]Finding{finding("specification-coverage-bundle-invalid", err.Error(), specificationCoverageIndex)})
}

func loadSpecificationInventory(repo *repository, inventory researchcapture.Inventory) ([]*specificationBundle, *specificationBundle, error) {
	bundles := make([]*specificationBundle, 0, len(inventory.Records))
	var selected *specificationBundle
	for _, record := range inventory.Records {
		raw, err := researchBundleData(repo, record.Path)
		if err != nil {
			return nil, nil, err
		}
		if researchDigest(raw) != record.SHA256 {
			return nil, nil, policyInputError("evidence manifest changed after inventory admission")
		}
		bundle, err := loadSpecificationBundle(repo, record.Path)
		if err != nil {
			return nil, nil, err
		}
		bundles = append(bundles, bundle)
		if record.Path == inventory.Selected {
			selected = bundle
		}
	}
	return bundles, selected, nil
}
