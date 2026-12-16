package governance

import (
	"context"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/tooling/go/internal/researchcapture"
)

const crossingCaptureFamily = "participant-crossing"
const crossingCollectMode = "capture-collect"
const crossingCaptureProtocol = "docs/research/participant-crossing/protocols/v1.json"

func collectCrossingCapture(ctx context.Context, repo *repository, request ResearchRequest) (map[string]any, map[string][]byte, error) {
	before, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return nil, nil, err
	}
	machine, corpus, err := buildCrossingMachineArtifacts(ctx, repo, request)
	if err != nil {
		return nil, nil, err
	}
	multi, err := buildCrossingModelBundle(ctx, repo, true)
	if err != nil {
		return nil, nil, err
	}
	mapping, err := buildCrossingMappingBundle(ctx, repo, request)
	if err != nil {
		return nil, nil, err
	}
	artifacts, err := crossingCaptureArtifacts(map[string]map[string][]byte{"machine": machine, formalCorpusField: corpus, "multi": multi, crossingTextMapping: mapping})
	if err != nil {
		return nil, nil, err
	}
	cases := map[string]any{}
	add := func(id, verdict, scope string, measures map[string]any) {
		cases[id] = map[string]any{"verdict": verdict, "validation": "passed", "claim_scope": scope, "measures": measures}
	}
	result, err := crossingDecode(machine["result.json"], 2<<20)
	if err != nil {
		return nil, nil, err
	}
	add("machine", "checked", "single-operation finite model only", map[string]any{"result": result, "result_sha256": crossingDigest(machine["result.json"])})
	add(formalCorpusField, "checked", "fixed counterexample and calibration inventory", map[string]any{crossingTextManifestSHA256: crossingDigest(corpus[crossingTextManifestJSON]), "results_sha256": crossingDigest(corpus["results.json"])})
	add("multi", "exported", "multiple-operation carrier; no native equivalence decision", map[string]any{crossingTextManifestSHA256: crossingDigest(multi[crossingTextManifestJSON])})
	mapped, err := crossingDecode(mapping[crossingTextCasesJSON], 2<<20)
	if err != nil {
		return nil, nil, err
	}
	findings := []any{}
	for _, name := range crossingMappingCases() {
		row := crossingMappingObject(mapped[name])
		classification, _ := row["classification"].(string)
		add("mapping/"+name, classification, "selected witnessed path; no runtime equivalence or backend conformance", row)
		if classification == "invalid-evidence" {
			findings = append(findings, map[string]any{"rule_id": "crossing-runtime-evidence-invalid", researchPathField: nil, "message": "fresh runtime evidence failed safety admission: " + name})
		}
	}
	after, err := crossingSourcePins(ctx, repo)
	if err != nil {
		return nil, nil, err
	}
	if !maps.Equal(before, after) {
		return nil, nil, crossingInvalid("crossing capture source identity drift")
	}
	return map[string]any{keyVersion: 1, crossingTextCases: cases, "findings": findings}, artifacts, nil
}
func checkCrossingCapture(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	if request.Mode == crossingCollectMode {
		return crossingCaptureTransport(ctx, repo, request)
	}
	manifest, manifestErr := researchBundleObject(repo, request.ManifestPath)
	if manifestErr != nil {
		return Report{}, manifestErr
	}
	snapshot, manifestErr := admitCrossingCapture(repo, request, manifest)
	if manifestErr != nil {
		return Report{}, manifestErr
	}
	actual, artifacts, manifestErr := collectCrossingCapture(ctx, repo, request)
	if manifestErr != nil {
		return Report{}, manifestErr
	}
	raw, manifestErr := crossingJSON(actual)
	if manifestErr != nil {
		return Report{}, manifestErr
	}
	decoded, manifestErr := researchBundleValue(raw, "fresh crossing replay")
	if manifestErr != nil {
		return Report{}, manifestErr
	}
	if !dslSame(decoded, snapshot.get("replay")) {
		return Report{}, errNativeResearchCapture
	}
	if manifestErr = checkCrossingCaptureInventory(repo, manifest, snapshot, artifacts); manifestErr != nil {
		return Report{}, manifestErr
	}
	return Report{Text: strings.TrimSpace(string(raw))}, nil
}
func admitCrossingCapture(repo *repository, request ResearchRequest, manifest *mapping) (*mapping, error) {
	if !researchFields(manifest, "schema_version revision snapshot_path snapshot_sha256 analysis_path analysis_sha256 protocol_path protocol_sha256 artifacts observation_run source_inventory") || manifest.get("schema_version") != "participant-crossing-capture/v1" || manifest.get("protocol_path") != crossingCaptureProtocol {
		return nil, errNativeResearchCapture
	}
	protocol, err := researchBundleData(repo, crossingCaptureProtocol)
	if err != nil || researchDigest(protocol) != manifest.get("protocol_sha256") {
		return nil, errNativeResearchCapture
	}
	snapshot, err := crossingCaptureSnapshot(repo, request, manifest)
	if err != nil {
		return nil, err
	}
	state, err := publicationJSON(snapshot.get("source_state"))
	if err != nil || !researchcapture.RecordedSourceValid(state) || object(snapshot.get("source_state")).get(crossingTextProfile) != "go-reference-source/v1" {
		return nil, errNativeResearchCapture
	}
	if err = admitNativeRun(repo, request, manifest, snapshot); err != nil {
		return nil, err
	}
	if err = admitNativeAnalysis(repo, manifest, snapshot); err != nil {
		return nil, err
	}
	plain, err := crossingCaptureIdentityFields(manifest)
	if err != nil {
		return nil, err
	}
	raw, err := canonicalJSON(plain, false)
	if err != nil || manifest.get(crossingTextRevision) != "capture-"+researchDigest(raw) || path.Base(path.Dir(request.ManifestPath)) != manifest.get(crossingTextRevision) {
		return nil, errNativeResearchCapture
	}
	return snapshot, nil
}

func crossingCaptureArtifacts(groups map[string]map[string][]byte) (map[string][]byte, error) {
	artifacts := map[string][]byte{}
	for group, files := range groups {
		for name, raw := range files {
			if len(raw) == 0 || len(raw) > 2<<20 {
				return nil, crossingInvalid("crossing capture artifact exceeds limit")
			}
			artifacts[group+"/"+name] = raw
		}
	}
	return artifacts, nil
}

func crossingCaptureTransport(ctx context.Context, repo *repository, request ResearchRequest) (Report, error) {
	protocol, err := researchBundleObject(repo, crossingCaptureProtocol)
	if err != nil || protocol.get("schema_version") != "participant-crossing-capture-protocol/v1" || protocol.get("family") != crossingCaptureFamily {
		return Report{}, errNativeResearchCapture
	}
	report, artifacts, err := collectCrossingCapture(ctx, repo, request)
	if err != nil {
		return Report{}, err
	}
	raw, err := json.Marshal(map[string]any{"report": report, "artifacts": artifacts})
	if err != nil || len(raw) > 128<<20 {
		return Report{}, crossingInvalid("crossing collection transport exceeds limit")
	}
	return Report{Text: string(raw)}, nil
}

func checkCrossingCaptureInventory(repo *repository, manifest, snapshot *mapping, artifacts map[string][]byte) error {
	pins := object(snapshot.get(crossingTextArtifactDigests))
	if pins.size() != len(artifacts) {
		return errNativeResearchCapture
	}
	expectedRows := map[string]string{}
	for name, data := range artifacts {
		expectedRows[name] = researchDigest(data)
	}
	inventoryBytes, manifestErr := canonicalJSON(expectedRows, false)
	if manifestErr != nil {
		return manifestErr
	}
	artifactRoot := "docs/research/participant-crossing/artifacts/" + researchDigest(inventoryBytes)
	for name, data := range artifacts {
		if pins.get(name) != researchDigest(data) {
			return errNativeResearchCapture
		}
		expectedRows[name] = researchDigest(data)
	}
	// The complete independently rebuilt inventory determines membership. A
	// candidate manifest supplies neither omitted files nor additional artifacts.
	seen := map[string]bool{}
	for _, value := range crossingMappingRows(manifest.get("artifacts")) {
		row := object(value)
		id := scientificString(row, "artifact_id")
		name := scientificString(row, researchPathField)
		if !researchFields(row, "artifact_id path sha256") || seen[id] || expectedRows[id] == "" || row.get("sha256") != expectedRows[id] || name != path.Join(artifactRoot, id) {
			return errNativeResearchCapture
		}
		data, dataErr := researchBundleData(repo, name)
		if dataErr != nil || researchDigest(data) != expectedRows[id] {
			return errNativeResearchCapture
		}
		seen[id] = true
	}
	if len(seen) != len(artifacts) {
		return errNativeResearchCapture
	}
	return nil
}

func crossingCaptureIdentityFields(manifest *mapping) (map[string]any, error) {
	// Bind the container's address through the same exclusions as captureIdentity.
	plain := map[string]any{}
	for _, key := range manifest.keys {
		name, ok := key.(string)
		if !ok {
			return nil, errNativeResearchCapture
		}
		if slices.Contains([]string{crossingTextRevision, crossingTextSnapshotPath, crossingTextAnalysisPath}, name) {
			continue
		}
		converted, err := crossingCaptureIdentityValue(manifest.get(key))
		if err != nil {
			return nil, err
		}
		plain[name] = converted
	}
	return plain, nil
}

func crossingCaptureIdentityValue(input any) (any, error) {
	raw, err := publicationJSON(input)
	if err != nil {
		return nil, err
	}
	value, err := decodeJSON(raw, len(raw), true)
	if err != nil {
		return nil, err
	}
	bridge := policyJSONBridge{active: map[any]bool{}, memo: map[any]any{}}
	converted, ok := bridge.value(value, 0)
	if !ok {
		return nil, errNativeResearchCapture
	}
	return converted, nil
}

func crossingCaptureSnapshot(repo *repository, request ResearchRequest, manifest *mapping) (*mapping, error) {
	for _, kind := range []string{"snapshot", "analysis"} {
		name := scientificString(manifest, kind+"_path")
		if path.Dir(name) != path.Dir(request.ManifestPath) {
			return nil, errNativeResearchCapture
		}
		raw, rawErr := researchBundleData(repo, name)
		if rawErr != nil || researchDigest(raw) != manifest.get(kind+"_sha256") {
			return nil, errNativeResearchCapture
		}
	}
	snapshot, err := researchBundleObject(repo, scientificString(manifest, crossingTextSnapshotPath))
	if err != nil || !researchFields(snapshot, "profile source_state captured_at template_path template_sha256 replay artifact_digests") || snapshot.get(crossingTextProfile) != crossingTextGoResearchObservationsV1 || snapshot.get("template_path") != crossingCaptureProtocol || snapshot.get("template_sha256") != manifest.get("protocol_sha256") {
		return nil, errNativeResearchCapture
	}
	return snapshot, nil
}
