package admission

import (
	"bytes"
	"io"
	"maps"
	"math"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

const retainedFile = "\xd4\xc3\xb2\xa1\x00retained original bytes\xff"

type wholeFileDocuments struct {
	archivalEvidenceDocuments

	backend map[string]any
}

// wholeFileBaseline joins a published file fixture pair to the retained run.
// The fixture's configuration digest comes from the reference implementation.
func wholeFileBaseline(t *testing.T, name string) wholeFileDocuments {
	t.Helper()
	documents := wholeFileDocuments{archivalEvidenceDocuments: archivalEvidenceBaseline(t)}
	documents.capture = fixtureObject(t, "fixtures/experiment-core/experiment-capture-spec-v1/valid/"+name+".json")
	documents.record = fixtureObject(t, "fixtures/experiment-core/experiment-evidence-record-v1/valid/"+name+".json")
	documents.payload = []byte(retainedFile)
	documents.run["evidence_artifacts"] = []any{maps.Clone(object(at(documents.record, "raw_content", "artifact_ref")))}
	documents.backend = wholeFileBackend(t, documents.requirement(), stringAt(documents.artifact(), "media_type"))
	return documents
}

func (d wholeFileDocuments) requirement() map[string]any {
	return object(at(d.capture, "capture_requirements", "auth-log-evidence"))
}
func (d wholeFileDocuments) artifact() map[string]any {
	return object(array(at(d.run, "evidence_artifacts"))[0])
}
func (d wholeFileDocuments) coverage() map[string]any {
	return object(at(d.record, "collection_coverage"))
}

func wholeFileBackend(t *testing.T, requirement any, media ...string) map[string]any {
	t.Helper()
	manifest := fixtureObject(t, "fixtures/backend-manifest/backend-manifest-v2/valid/stub.json")
	manifest["identity"] = map[string]any{"name": "stub-backend", "version": "0.1.0"}
	observation := object(at(manifest, "capabilities", "observation"))
	offered := []any{}
	for _, item := range media {
		offered = append(offered, item)
		if !set(observation["supported_media_types"])[item] {
			observation["supported_media_types"] = append(array(observation["supported_media_types"]), item)
		}
	}
	observation["capture_offers"] = []any{map[string]any{
		"offer_id": "file", "offer_version": "1.0.0", "output_contract": "whole-file-v1", "field_selectors": []any{}, "artifact_roles": []any{"observation"},
		"media_types": offered, "capture_kind": at(requirement, "capture_kind"), "source_classes": []any{"participant_action"}, "scopes": []any{at(requirement, "capture_scope")},
		"channel_kinds": []any{"backend-log"}, "channel_refs": []any{at(requirement, "channel_ref", "ref_id")}, "window_kinds": []any{"run"}, "integrity_modes": []any{"sha256-digest"},
		"sensitivity": at(requirement, "sensitivity"), "availability": "available", "fidelity": "complete", "disclosure": "full",
		"retention_policy_refs": []any{at(requirement, "retention_policy")}, "export_policy": "not-required",
	}}
	return manifest
}

func (d wholeFileDocuments) inputs(t *testing.T, structural *validation.Validator) ExperimentEvidenceInputs {
	t.Helper()
	inputs := d.archivalEvidenceDocuments.inputs(t, structural)
	if d.backend != nil {
		inputs.BackendManifest = archivalExperimentValue(t, structural, "backend-manifest-v2", controlJSON(t, d.backend))
	}
	return inputs
}

func (d wholeFileDocuments) prove(t *testing.T, change func(*ExperimentEvidenceInputs)) error {
	t.Helper()
	owner := boundTestOwner(t)
	structural := schemaOnlyTestOwner(t, owner)
	inputs := d.inputs(t, structural)
	if change != nil {
		change(&inputs)
	}
	task := archivalExperimentValue(t, structural, termExperimentTaskV1, controlJSON(t, d.task))
	run := archivalExperimentValue(t, structural, termExperimentRunV1, controlJSON(t, d.run))
	return ValidateExperimentRun(owner, task, run, &inputs)
}

func TestWholeFileCaptureProvesExactRetainedBytes(t *testing.T) {
	for _, name := range []string{"whole-file-pcap", "whole-file-binary"} {
		t.Run(name, func(t *testing.T) {
			if err := wholeFileBaseline(t, name).prove(t, nil); err != nil {
				t.Fatal("published file evidence refused", err)
			}
		})
	}
}

func TestWholeFileCaptureRefusesEachBrokenJoin(t *testing.T) {
	setArtifact := func(d wholeFileDocuments, field string, value any) {
		d.artifact()[field] = value
		object(at(d.record, "raw_content", "artifact_ref"))[field] = value
	}
	for name, change := range map[string]func(wholeFileDocuments){
		"source":          func(d wholeFileDocuments) { object(array(d.record["source_refs"])[0])["ref_id"] = "other-source" },
		"run":             func(d wholeFileDocuments) { object(d.record["run_ref"])["ref_id"] = "other-run" },
		"configuration":   func(d wholeFileDocuments) { d.coverage()["configuration_digest"] = "sha256:" + strings.Repeat("0", 64) },
		"late start":      func(d wholeFileDocuments) { d.coverage()["started_at"] = "2026-05-26T00:10:01Z" },
		"early end":       func(d wholeFileDocuments) { d.coverage()["ended_at"] = "2026-05-26T00:39:59Z" },
		"incomplete":      func(d wholeFileDocuments) { d.coverage()["status"] = "incomplete" },
		"unknown":         func(d wholeFileDocuments) { d.coverage()["status"] = "unknown" },
		"absent coverage": func(d wholeFileDocuments) { delete(d.record, "collection_coverage") },
		"loss":            func(d wholeFileDocuments) { object(d.record["raw_content"])["loss_disclosure"] = "dropped packets" },
		"substitution": func(d wholeFileDocuments) {
			object(at(d.record, "raw_content", "artifact_ref"))["source"] = "other collector"
		},
		"kind": func(d wholeFileDocuments) { d.record["evidence_kind"] = "log" },
		"declared media": func(d wholeFileDocuments) {
			d.requirement()["expected_media_types"] = []any{"application/octet-stream"}
		},
		"inline locator": func(d wholeFileDocuments) { setArtifact(d, "uri", "data:application/octet-stream;base64,eA==") },
		"file locator":   func(d wholeFileDocuments) { setArtifact(d, "uri", "file:///capture.pcap") },
		"apparatus": func(d wholeFileDocuments) {
			object(at(d.run, "apparatus_context", "components", "backend"))["limitations"] = []any{"changed"}
		},
		"integrity":        func(d wholeFileDocuments) { d.requirement()["integrity_requirements"] = []any{"signature"} },
		"missing backend":  func(d wholeFileDocuments) { clear(d.backend); maps.Copy(d.backend, map[string]any{"absent": true}) },
		"backend identity": func(d wholeFileDocuments) { object(d.backend["identity"])["version"] = "0.2.0" },
		"lossy offer": func(d wholeFileDocuments) {
			object(array(at(d.backend, "capabilities", "observation", "capture_offers"))[0])["fidelity"] = "lossy"
		},
		"backend digest": func(d wholeFileDocuments) {
			d.bindBackend(t, "sha256:"+strings.Repeat("0", 64))
		},
	} {
		t.Run(name, func(t *testing.T) {
			documents := wholeFileBaseline(t, "whole-file-pcap")
			change(documents)
			if documents.backend["absent"] == true {
				documents.backend = nil
			}
			if err := documents.prove(t, nil); err == nil {
				t.Fatal("inconsistent file evidence admitted")
			}
		})
	}
}

// The backend is valid by itself, so only the emitted media can cause a refusal.
func TestWholeFileCaptureRefusesADeclaredButUnofferedMediaType(t *testing.T) {
	const emitted, alternative = "application/vnd.tcpdump.pcap", "application/octet-stream"
	owner := boundTestOwner(t)
	for offered, valid := range map[string]bool{emitted: true, alternative: false} {
		t.Run(offered, func(t *testing.T) {
			documents := wholeFileBaseline(t, "whole-file-pcap")
			documents.requirement()["expected_media_types"] = []any{emitted, alternative}
			documents.backend = wholeFileBackend(t, documents.requirement(), offered)
			if _, err := owner.Validate("backend-manifest-v2", controlJSON(t, documents.backend), experimentEvidenceLimits(), nil); err != nil {
				t.Fatal("backend with one offered type refused", err)
			}
			if err := documents.prove(t, nil); (err == nil) != valid {
				t.Fatal("emitted media verdict =", err)
			}
		})
	}
}

// The artifact reference selects the content, but each supplied locator stays inert.
func TestEvidenceRecordChecksEachSuppliedLocator(t *testing.T) {
	for name, test := range map[string]struct {
		uri   string
		valid bool
	}{
		"relative": {"evidence/retained-file.bin", true},
		"inline":   {"data:application/octet-stream;base64,eA==", false},
		"file":     {"file:///capture.pcap", false},
	} {
		t.Run(name, func(t *testing.T) {
			documents := wholeFileBaseline(t, "whole-file-pcap")
			raw := object(documents.record["raw_content"])
			raw["content_uri"], raw["content_checksum"] = test.uri, documents.artifact()["checksum"]
			if err := documents.prove(t, nil); (err == nil) != test.valid {
				t.Fatal("record locator verdict =", err)
			}
		})
	}
}

func TestWholeFileCaptureBindsTheDeclaredBackendDigest(t *testing.T) {
	documents := wholeFileBaseline(t, "whole-file-pcap")
	projected, err := ManifestModelProjection(boundTestOwner(t), "backend-manifest-v2", controlJSON(t, documents.backend))
	if err != nil {
		t.Fatal(err)
	}
	digest, err := jsonDigest(decodeRuleObject(t, string(projected)))
	if err != nil {
		t.Fatal(err)
	}
	documents.bindBackend(t, digest)
	if err = documents.prove(t, nil); err != nil {
		t.Fatal("original backend digest refused", err)
	}
	object(at(documents.backend, "capabilities", "observation"))["name"] = "other-observation"
	if err = documents.prove(t, nil); err == nil {
		t.Fatal("different backend payload admitted")
	}
}

// bindBackend pins the backend payload in both apparatus references and then
// updates the configuration digest that covers them.
func (d wholeFileDocuments) bindBackend(t *testing.T, digest string) {
	t.Helper()
	apparatus := at(d.run, "apparatus_context")
	object(at(apparatus, "components", "backend", "manifest_ref"))["ref_digest"] = digest
	for _, reference := range array(at(apparatus, "selected_manifests")) {
		if stringAt(reference, "ref_id") == "stub-backend" {
			object(reference)["ref_digest"] = digest
		}
	}
	d.coverage()["configuration_digest"] = wholeFileConfiguration(t, d.run)
}

func wholeFileConfiguration(t *testing.T, run any) string {
	t.Helper()
	owner := boundTestOwner(t)
	view, err := owner.experimentValue(archivalExperimentValue(t, schemaOnlyTestOwner(t, owner), termExperimentRunV1, controlJSON(t, run)), termExperimentRunV1)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := jsonDigest(map[string]any{"apparatus": at(view, "apparatus_context"), "parameter_set": at(view, "parameter_set")})
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

type untouchedReader struct{ t *testing.T }

func (r untouchedReader) Read([]byte) (int, error) {
	r.t.Error("refused evidence reached its reader")
	return 0, io.EOF
}

func TestWholeFileCaptureAppliesLimitsBeforeReads(t *testing.T) {
	size := len(retainedFile)
	for name, test := range map[string]struct {
		limits AssociatedArtifactLimits
		valid  bool
	}{
		"exact":     {AssociatedArtifactLimits{MaxArtifacts: 1, MaxArtifactBytes: size, MaxTotalBytes: size}, true},
		"artifact":  {AssociatedArtifactLimits{MaxArtifacts: 1, MaxArtifactBytes: size - 1, MaxTotalBytes: size}, false},
		"total":     {AssociatedArtifactLimits{MaxArtifacts: 1, MaxArtifactBytes: size, MaxTotalBytes: size - 1}, false},
		"count":     {AssociatedArtifactLimits{MaxArtifacts: 0, MaxArtifactBytes: size, MaxTotalBytes: size}, false},
		"malformed": {AssociatedArtifactLimits{MaxArtifacts: 1, MaxArtifactBytes: -1, MaxTotalBytes: size}, false},
	} {
		t.Run(name, func(t *testing.T) {
			documents := wholeFileBaseline(t, "whole-file-pcap")
			err := documents.prove(t, func(inputs *ExperimentEvidenceInputs) {
				inputs.Limits = &test.limits
				if !test.valid {
					inputs.ArtifactReaders = map[string]io.Reader{"auth-log-evidence": untouchedReader{t}}
				}
			})
			if (err == nil) != test.valid {
				t.Fatal("limit verdict =", err)
			}
		})
	}
}

func TestWholeFileCaptureCallerLimitsReplaceStructuredDefaults(t *testing.T) {
	const size = 64<<20 + 1
	documents := wholeFileBaseline(t, "whole-file-pcap")
	checksum := zeroChecksum(t, size)
	for _, artifact := range []map[string]any{documents.artifact(), object(at(documents.record, "raw_content", "artifact_ref"))} {
		artifact["size_bytes"] = size
		artifact["checksum"] = map[string]any{"algorithm": "sha256", "value": checksum}
	}
	readers := func(inputs *ExperimentEvidenceInputs) {
		inputs.ArtifactReaders = map[string]io.Reader{"auth-log-evidence": io.LimitReader(zeroReader{}, size)}
	}
	if err := documents.prove(t, readers); err == nil {
		t.Fatal("default limit admitted an oversized file")
	}
	if err := documents.prove(t, func(inputs *ExperimentEvidenceInputs) {
		readers(inputs)
		limits := DefaultAssociatedArtifactLimits()
		inputs.Limits = &limits
	}); err != nil {
		t.Fatal("caller limit did not apply", err)
	}
}

type zeroReader struct{}

func (zeroReader) Read(buffer []byte) (int, error) { clear(buffer); return len(buffer), nil }

func zeroChecksum(t *testing.T, size int64) string {
	t.Helper()
	checksum, err := readArtifact(io.LimitReader(zeroReader{}, size), size, "sha256", nil)
	if err != nil {
		t.Fatal(err)
	}
	return checksum
}

func TestWholeFileCaptureRefusesBrokenContent(t *testing.T) {
	for name, reader := range map[string]io.Reader{
		"missing":   nil,
		"typed nil": (*bytes.Reader)(nil),
		"short":     strings.NewReader(retainedFile[1:]),
		"extra":     strings.NewReader(retainedFile + "x"),
		"checksum":  strings.NewReader(strings.Repeat("x", len(retainedFile))),
		"failed":    failedArtifactReader{},
		"panic":     malformedBoundaryReader{panicRead: true},
		"count":     malformedBoundaryReader{},
	} {
		t.Run(name, func(t *testing.T) {
			err := wholeFileBaseline(t, "whole-file-pcap").prove(t, func(inputs *ExperimentEvidenceInputs) {
				inputs.ArtifactReaders = map[string]io.Reader{"auth-log-evidence": reader}
			})
			if err == nil || strings.Contains(err.Error(), "private") {
				t.Fatal("broken content verdict =", err)
			}
		})
	}
}

// structuredAndFileEvidence adds a file requirement to the structured baseline.
// The returned file record keeps the identity of the structured record.
func structuredAndFileEvidence(t *testing.T) (wholeFileDocuments, map[string]any) {
	t.Helper()
	documents := wholeFileDocuments{archivalEvidenceDocuments: archivalEvidenceBaseline(t)}
	requirement := maps.Clone(documents.requirement())
	maps.Copy(requirement, map[string]any{"requirement_id": "a-file", "output_contract": "whole-file-v1", "field_selectors": []any{}})
	object(documents.capture["capture_requirements"])["a-file"] = requirement
	documents.backend = wholeFileBackend(t, requirement, "application/json")
	record := maps.Clone(documents.record)
	maps.Copy(record, map[string]any{
		"capture_requirement_ref": "a-file", "output_contract": "whole-file-v1",
		"collection_coverage": wholeFileBaseline(t, "whole-file-pcap").coverage(),
	})
	return documents, record
}

// One forward-only stream serves the structured claim and the file claim.
func TestSharedReaderServesStructuredAndFileRequirements(t *testing.T) {
	documents, record := structuredAndFileEvidence(t)
	record["evidence_record_id"] = "file-record"
	references := object(documents.run["traceability"])
	reference := maps.Clone(object(array(references["evidence_record_refs"])[0]))
	reference["ref_id"] = "file-record"
	references["evidence_record_refs"] = append(array(references["evidence_record_refs"]), reference)
	structural := schemaOnlyTestOwner(t, boundTestOwner(t))
	addRecord := func(inputs *ExperimentEvidenceInputs) {
		inputs.EvidenceRecords["file-record"] = archivalExperimentValue(t, structural, termExperimentEvidenceRecordV1, controlJSON(t, record))
		inputs.ArtifactReaders["auth-log-evidence"] = io.MultiReader(bytes.NewReader(documents.payload))
	}
	if err := documents.prove(t, addRecord); err != nil {
		t.Fatal("shared reader refused", err)
	}
	documents.requirement()["output_contract"], documents.record["output_contract"] = termExperimentEvidenceRecordV1, termExperimentEvidenceRecordV1
	if err := documents.prove(t, addRecord); err == nil {
		t.Fatal("file retention satisfied a different structured contract")
	}
}

func TestSuppliedEvidenceCannotReplaceARetainedOriginal(t *testing.T) {
	for name, status := range map[string]string{"original": "complete", "conflict": "incomplete"} {
		t.Run(name, func(t *testing.T) {
			documents := wholeFileBaseline(t, "whole-file-pcap")
			owner := boundTestOwner(t)
			structural := schemaOnlyTestOwner(t, owner)
			inputs := documents.inputs(t, structural)
			documents.coverage()["status"] = status
			documents.run["execution_accounting"] = map[string]any{"attempts": []any{map[string]any{"evidence_records": []any{documents.record}}}}
			_, err := owner.prepareExperimentEvidence(documents.task, projectedRun(t, documents.run), inputs)
			if (err == nil) != (status == "complete") {
				t.Fatal("retained original verdict =", err)
			}
		})
	}
}

// The retained original matches only the last supplied record. The other record
// must not use the same identity to satisfy a different requirement.
func TestSuppliedEvidenceCannotShareOneRecordIdentity(t *testing.T) {
	documents, record := structuredAndFileEvidence(t)
	owner := boundTestOwner(t)
	structural := schemaOnlyTestOwner(t, owner)
	inputs := documents.inputs(t, structural)
	inputs.EvidenceRecords["z-file"] = archivalExperimentValue(t, structural, termExperimentEvidenceRecordV1, controlJSON(t, record))
	documents.run["execution_accounting"] = map[string]any{"attempts": []any{map[string]any{"evidence_records": []any{record}}}}
	if _, err := owner.prepareExperimentEvidence(documents.task, projectedRun(t, documents.run), inputs); err == nil {
		t.Fatal("two records shared one retained identity")
	}
}

func TestSuppliedEvidenceSetNeedsDistinctIdentities(t *testing.T) {
	references := []any{map[string]any{"ref_id": "a", "ref_version": "1"}}
	first := map[string]any{"id": "a", "version": "1", "body": "first"}
	second := map[string]any{"id": "a", "version": "1", "body": "second"}
	if !evidenceSuppliedSet(references, []any{first}, "id", "version") || evidenceSuppliedSet(references, []any{first, second}, "id", "version") {
		t.Fatal("supplied evidence identity verdict changed")
	}
}

// projectedRun keeps the run shape that the model projection gives embedded records.
func projectedRun(t *testing.T, run map[string]any) map[string]any {
	t.Helper()
	for _, attempt := range array(at(run, "execution_accounting", "attempts")) {
		records := array(at(attempt, "evidence_records"))
		for index, record := range records {
			raw, err := ExperimentModelProjection(boundTestOwner(t), termExperimentEvidenceRecordV1, controlJSON(t, record))
			if err != nil {
				t.Fatal(err)
			}
			records[index] = decodeRuleObject(t, string(raw))
		}
	}
	return run
}

func TestAbsentCollectionCoverageKeepsTheLegacyProjection(t *testing.T) {
	owner := boundTestOwner(t)
	record := archivalEvidenceBaseline(t).record
	legacy, err := ExperimentModelProjection(owner, termExperimentEvidenceRecordV1, controlJSON(t, record))
	if err != nil {
		t.Fatal(err)
	}
	record["collection_coverage"] = nil
	explicit, err := ExperimentModelProjection(owner, termExperimentEvidenceRecordV1, controlJSON(t, record))
	if err != nil || !bytes.Equal(legacy, explicit) || bytes.Contains(legacy, []byte("collection_coverage")) {
		t.Fatal("absent coverage changed the record identity", err)
	}
}

func TestWholeFileCaptureSpecRules(t *testing.T) {
	for name, test := range map[string]struct {
		change func(map[string]any, map[string]any)
		valid  bool
	}{
		"baseline": {func(map[string]any, map[string]any) {}, true},
		"interval": {func(spec, _ map[string]any) { object(array(spec["capture_windows"])[0])["window_kind"] = "interval" }, true},
		"unbounded manual": {func(spec, _ map[string]any) {
			window := object(array(spec["capture_windows"])[0])
			window["window_kind"], window["ends_at"] = "manual", nil
		}, false},
		"two equal windows": {func(spec, requirement map[string]any) {
			second := maps.Clone(object(array(spec["capture_windows"])[0]))
			second["window_id"] = "second"
			spec["capture_windows"] = append(array(spec["capture_windows"]), second)
			requirement["window_refs"] = []any{"run-window", "second"}
		}, false},
		"root pointer":     {func(_, requirement map[string]any) { requirement["field_selectors"] = []any{""} }, false},
		"pointer":          {func(_, requirement map[string]any) { requirement["field_selectors"] = []any{"/0"} }, false},
		"unknown contract": {func(_, requirement map[string]any) { requirement["output_contract"] = "pcap-format-check-v1" }, false},
		"wildcard media":   {func(_, requirement map[string]any) { requirement["expected_media_types"] = []any{"application/*"} }, false},
		"media parameters": {func(_, requirement map[string]any) {
			requirement["expected_media_types"] = []any{"text/plain;charset=x"}
		}, false},
		"structured selectors": {func(_, requirement map[string]any) {
			requirement["output_contract"] = termExperimentEvidenceRecordV1
			requirement["expected_media_types"] = []any{"application/json"}
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			spec := fixtureObject(t, "fixtures/experiment-core/experiment-capture-spec-v1/valid/whole-file-pcap.json")
			test.change(spec, object(at(spec, "capture_requirements", "auth-log-evidence")))
			if err := validateTestDocument(t, boundTestOwner(t), contractExperimentCapture, spec, nil); (err == nil) != test.valid {
				t.Fatal("capture spec verdict =", err)
			}
		})
	}
}

// The published schema cannot express these model rules, so check them directly.
func TestWholeFileModelRulesDoNotDependOnTheSchema(t *testing.T) {
	requirement := func(contract string, selectors, windows, media []any) any {
		return map[string]any{"capture_windows": []any{map[string]any{"window_id": "w", "window_kind": "run"}, map[string]any{"window_id": "x", "window_kind": "run"}}, "capture_requirements": map[string]any{"file": map[string]any{"requirement_id": "file", "output_contract": contract, "field_selectors": selectors, "window_refs": windows, "expected_media_types": media}}}
	}
	pcap := []any{"application/vnd.tcpdump.pcap"}
	for name, test := range map[string]struct {
		spec  any
		valid bool
	}{
		"one window":        {requirement("whole-file-v1", []any{}, []any{"w"}, pcap), true},
		"two windows":       {requirement("whole-file-v1", []any{}, []any{"w", "x"}, pcap), false},
		"structured window": {requirement(termExperimentEvidenceRecordV1, []any{"/a"}, []any{"w", "x"}, []any{"application/json"}), true},
	} {
		if err := captureSpecWindows(test.spec); (err == nil) != test.valid {
			t.Fatal(name, "window verdict =", err)
		}
	}
	if fileSelectors("whole-file-v1", []string{"/0"}) == nil || fileSelectors("whole-file-v1", nil) != nil || fileSelectors(termExperimentEvidenceRecordV1, nil) == nil || fileSelectors("", nil) != nil || fileSelectors("", []string{"/0"}) == nil {
		t.Fatal("selector rule does not separate files from structured content")
	}
	if mediaDeclaration("whole-file-v1", nil) == nil || mediaDeclaration("whole-file-v1", []string{"image/x-raw", "*"}) == nil || mediaDeclaration("whole-file-v1", []string{"image/x-raw"}) != nil {
		t.Fatal("file media must be concrete")
	}
	if mediaDeclaration(termExperimentEvidenceRecordV1, []string{"image/x-raw"}) == nil {
		t.Fatal("file media widened a structured contract")
	}
}

func TestCollectionCoverageOrdersItsPeriod(t *testing.T) {
	record := fixtureObject(t, "fixtures/experiment-core/experiment-evidence-record-v1/valid/whole-file-pcap.json")
	owner := boundTestOwner(t)
	coverage := object(record["collection_coverage"])
	if err := owner.CheckPortable(termExperimentEvidenceRecordV1, controlJSON(t, record), experimentEvidenceLimits()); err != nil {
		t.Fatal(err)
	}
	coverage["started_at"], coverage["ended_at"] = coverage["ended_at"], coverage["started_at"]
	if err := owner.CheckPortable(termExperimentEvidenceRecordV1, controlJSON(t, record), experimentEvidenceLimits()); err == nil {
		t.Fatal("reversed collection period admitted")
	}
}

func TestWholeFileBackendManifestRoundTrip(t *testing.T) {
	owner := boundTestOwner(t)
	requirement := wholeFileBaseline(t, "whole-file-pcap").requirement()
	manifest := wholeFileBackend(t, requirement, "application/vnd.tcpdump.pcap")
	if err := validateTestDocument(t, owner, "backend-manifest-v2", manifest, nil); err != nil {
		t.Fatal("file manifest refused", err)
	}
	projected, err := ManifestModelProjection(owner, "backend-manifest-v2", controlJSON(t, manifest))
	if err != nil {
		t.Fatal(err)
	}
	again, err := ManifestModelProjection(owner, "backend-manifest-v2", projected)
	if err != nil || !bytes.Equal(projected, again) {
		t.Fatal("file manifest changed in a round trip", err)
	}
	normalized := object(decodeRuleObject(t, string(projected)))
	normalizeManifestClaims(normalized)
	if !set(normalized["supported_contract_versions"])["whole-file-v1"] {
		t.Fatal("manifest normalization removed the file contract")
	}
	for name, change := range map[string]func(map[string]any){
		"undeclared contract": func(m map[string]any) {
			kept := []any{}
			for _, id := range array(m["supported_contract_versions"]) {
				if id != "whole-file-v1" {
					kept = append(kept, id)
				}
			}
			m["supported_contract_versions"] = kept
		},
		"file selectors": func(m map[string]any) {
			object(array(at(m, "capabilities", "observation", "capture_offers"))[0])["field_selectors"] = []any{"/0"}
		},
		"structured without selectors": func(m map[string]any) {
			offer := object(array(at(m, "capabilities", "observation", "capture_offers"))[0])
			offer["output_contract"], offer["media_types"] = termExperimentEvidenceRecordV1, []any{"application/json"}
		},
		"unknown check": func(m map[string]any) {
			object(array(at(m, "capabilities", "observation", "capture_offers"))[0])["output_contract"] = "pcap-format-check-v1"
		},
		"wildcard media": func(m map[string]any) {
			observation := object(at(m, "capabilities", "observation"))
			observation["supported_media_types"] = append(array(observation["supported_media_types"]), "*")
			object(array(observation["capture_offers"])[0])["media_types"] = []any{"*"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := wholeFileBackend(t, requirement, "application/vnd.tcpdump.pcap")
			change(changed)
			if err := validateTestDocument(t, owner, "backend-manifest-v2", changed, nil); err == nil {
				t.Fatal("unsupported file offer admitted")
			}
		})
	}
}

func TestWholeFileAuthoredEvidenceRules(t *testing.T) {
	requirement := func(contract string, selectors, media []any) map[string]any {
		return map[string]any{"source_class": "participant_action", "scope": "run", "window": "run", "channel": "packet_capture", "output_contract": contract, "field_selectors": selectors, "media_types": media}
	}
	for name, test := range map[string]struct {
		value map[string]any
		valid bool
	}{
		"file":                 {requirement("whole-file-v1", []any{}, []any{"application/vnd.tcpdump.pcap"}), true},
		"file selectors":       {requirement("whole-file-v1", []any{"/0"}, []any{"application/vnd.tcpdump.pcap"}), false},
		"file without media":   {requirement("whole-file-v1", []any{}, []any{}), false},
		"structured":           {requirement(termExperimentEvidenceRecordV1, []any{"/a"}, []any{"application/json"}), true},
		"structured selectors": {requirement(termExperimentEvidenceRecordV1, []any{}, []any{"application/json"}), false},
		"selectors alone":      {requirement("", []any{"/a"}, []any{}), false},
		"unknown":              {requirement("pcap-format-check-v1", []any{}, []any{"application/vnd.tcpdump.pcap"}), false},
	} {
		if err := evidenceRequirementModel(test.value); (err == nil) != test.valid {
			t.Fatal(name, "authored verdict =", err)
		}
	}
}

func TestArtifactReaderToleratesOnlyBoundedEmptyReads(t *testing.T) {
	if _, err := readArtifact(&emptyReads{remaining: 3, next: strings.NewReader("abc")}, 3, "sha256", nil); err != nil {
		t.Fatal("permitted empty reads refused", err)
	}
	if _, err := readArtifact(&emptyReads{remaining: 1 << 30, next: strings.NewReader("abc")}, 3, "sha256", nil); err == nil {
		t.Fatal("reader without progress admitted")
	}
}

func TestArtifactReaderBoundsTheLargestDeclaredSize(t *testing.T) {
	if _, err := readArtifact(strings.NewReader("abc"), math.MaxInt64, "sha256", nil); err == nil {
		t.Fatal("short content satisfied the largest size")
	}
}

type emptyReads struct {
	remaining int
	next      io.Reader
}

func (r *emptyReads) Read(buffer []byte) (int, error) {
	if r.remaining > 0 {
		r.remaining--
		return 0, nil
	}
	return r.next.Read(buffer)
}
