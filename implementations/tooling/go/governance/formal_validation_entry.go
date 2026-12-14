package governance

import (
	"context"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"
)

func checkFormalValidation(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	if _, err := researchBundleObject(repo, formalValidationIndex); err != nil {
		return formalInventoryFailure(err), ctx.Err()
	}
	inventory, err := researchcapture.Inspect(ctx, repo.dir, request.Tool)
	if err != nil {
		return formalInventoryFailure(err), ctx.Err()
	}
	releases, selected, err := loadFormalInventory(repo, inventory)
	if err != nil {
		return formalInventoryFailure(err), ctx.Err()
	}
	var findings []Finding
	for _, release := range releases {
		if release.validatePins() {
			release.validateProtocol()
			cases := release.validateCorpus()
			release.validateSnapshot(cases)
			release.validateAnalysis()
			release.validateScopeSupplement()
		}
		findings = append(findings, release.findings...)
	}
	if len(findings) == 0 && selected != nil {
		if err := selected.replayFormalValidation(ctx, request); err != nil {
			return Report{}, err
		}
		findings = append(findings, selected.findings...)
	}
	result := finish(findings)
	if result.ExitCode == 0 {
		result.Text = "Formal semantic-validation evidence bundle passed integrity and replay checks."
	}
	return result, ctx.Err()
}

func formalInventoryFailure(err error) Report {
	return finish([]Finding{finding("formal-validation-bundle-load", err.Error(), formalValidationIndex)})
}

func loadFormalInventory(repo *repository, inventory researchcapture.Inventory) ([]*formalRelease, *formalRelease, error) {
	releases := make([]*formalRelease, 0, len(inventory.Records))
	var selected *formalRelease
	for _, record := range inventory.Records {
		raw, err := readFormalBundleData(repo, record.Path)
		if err != nil {
			return nil, nil, err
		}
		if researchDigest(raw) != record.SHA256 {
			return nil, nil, policyInputError("evidence manifest changed after inventory admission")
		}
		release, err := loadFormalRelease(repo, record.Path)
		if err != nil {
			return nil, nil, err
		}
		releases = append(releases, release)
		if record.Path == inventory.Selected {
			selected = release
		}
	}
	return releases, selected, nil
}
