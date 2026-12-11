package governance

import (
	"encoding/base64"
	"maps"
	"strings"
)

func (site specificationSite) surfacePins() {
	const rule = "implementation-identity"
	const root = "implementations/python/packages/"
	surfaces := map[string][2]string{
		"contract-models":    {"raes_contracts", "a" + "ces_contracts"},
		"processor-pipeline": {"raes_processor", "a" + "ces_processor"},
		"sdl-pipeline":       {"raes", "a" + "ces_sdl"},
	}
	rows := site.list(site.bundle.snapshot.get("implementation_surfaces"), rule, "implementation_surfaces")
	ids := site.recordIDs(rows, "surface_id", rule, "implementation_surfaces")
	if !maps.Equal(ids, sdlCatalogMapKeys(surfaces)) {
		site.add(rule, "implementation surfaces must bind every executed production package exactly once")
	}
	for i, raw := range rows {
		if !site.shape(raw, specificationImplementationSurfaceKeys, rule, dslIndex("implementation_surfaces", i)) {
			continue
		}
		row := object(raw)
		id := scientificString(row, "surface_id")
		paths, known := surfaces[id]
		name := scientificString(row, researchPathField)
		prefix := "implementation surface " + pythonRepr(row.get("surface_id"))
		if !known || name != root+paths[0] && name != root+paths[1] {
			site.add(rule, prefix+" path is not the registered execution boundary")
			continue
		}
		current := root + paths[0]
		resolved, err := researchPath(site.bundle.repo, current)
		if err != nil {
			site.add(rule, prefix+" is unsafe or missing")
			continue
		}
		info, err := site.bundle.repo.root.Stat(resolved)
		if err != nil || !info.IsDir() {
			site.add(rule, prefix+" is unsafe or missing")
		} else if !relatedWorkSHA.MatchString(scientificString(row, "content_sha256")) {
			(specificationSite{site.bundle, current}).add(rule, prefix+" historical digest is invalid")
		}
	}
}

func (site specificationSite) archiveArtifacts() (map[string]bool, map[string]bool) {
	const rule = "artifacts"
	rows := site.list(site.bundle.snapshot.get("artifacts"), rule, "artifacts")
	ids := site.recordIDs(rows, "artifact_id", rule, "artifacts")
	paths := map[string]bool{}
	for i, raw := range rows {
		if !site.shape(raw, specificationArtifactKeys, rule, dslIndex("artifacts", i)) {
			continue
		}
		row := object(raw)
		path, typed := row.get(researchPathField).(string)
		if !typed || !dslSafePath(site.bundle.repo, path) {
			site.add("artifact-path", "artifact "+pythonRepr(row.get("artifact_id"))+" path is unsafe or missing")
			continue
		}
		if paths[path] {
			site.add(rule, "duplicate artifact path")
		}
		paths[path] = true
		if !site.archiveSource(row, path) {
			(specificationSite{site.bundle, path}).add("artifact-digest", "historical source archive is missing or does not match its exact pin")
		}
	}
	return ids, paths
}

func (site specificationSite) archiveSource(row *mapping, path string) bool {
	digest := scientificString(row, "sha256")
	if !relatedWorkSHA.MatchString(digest) {
		return false
	}
	archivePath := "docs/research/specification-coverage/historical-artifacts/" + digest + ".json"
	archive, err := researchBundleObject(site.bundle.repo, archivePath)
	if err != nil {
		return false
	}
	data, valid := archive.get("content_base64").(string)
	if !researchFields(archive, "artifact_path recovered_from_revision content_base64") || archive.get("artifact_path") != path ||
		!relatedWorkGitRevision.MatchString(scientificString(archive, "recovered_from_revision")) || !valid || strings.ContainsAny(data, "\r\n") {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	return err == nil && researchDigest(raw) == digest
}
