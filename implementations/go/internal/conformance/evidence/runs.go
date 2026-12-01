package evidence

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

// Run is one admitted experiment run with its task and the evidence inputs
// that its task requires.
type Run struct {
	Task, Run validation.Value
	Evidence  *admission.ExperimentEvidenceInputs
}

// runView is the identity and traceability of a run.
type runView struct {
	ID       string  `json:"run_id"`
	Version  *string `json:"run_version"`
	Snapshot struct {
		ID      string  `json:"ref_id"`
		Version *string `json:"ref_version"`
		Digest  string  `json:"ref_digest"`
	} `json:"scenario_snapshot_ref"`
	Traceability struct {
		Records []struct {
			ID      string  `json:"ref_id"`
			Version *string `json:"ref_version"`
		} `json:"evidence_record_refs"`
	} `json:"traceability"`
}

// recordView is the identity and run binding of an evidence record.
type recordView struct {
	ID      string  `json:"evidence_record_id"`
	Version *string `json:"record_version"`
	Run     struct {
		Kind    string  `json:"ref_kind"`
		ID      string  `json:"ref_id"`
		Version *string `json:"ref_version"`
	} `json:"run_ref"`
}

func view(value validation.Value, target any) error {
	if json.Unmarshal(value.JSON(), target) != nil {
		return invalid()
	}
	return nil
}

func text(value *string) string {
	if value == nil {
		return "None"
	}
	return *value
}

func sameVersion(left, right *string) bool {
	return left == nil && right == nil || left != nil && right != nil && *left == *right
}

func (r runView) ref() string { return "experiment-run:" + r.ID + "@" + text(r.Version) }

func (r runView) snapshotRef() string {
	return "scenario-snapshot:" + r.Snapshot.ID + "@" + text(r.Snapshot.Version)
}

// traces reports whether the run traceability lists the record.
func (r runView) traces(record recordView) bool {
	if record.Run.Kind != "run" || record.Run.ID != r.ID || !sameVersion(record.Run.Version, r.Version) {
		return false
	}
	for _, ref := range r.Traceability.Records {
		if ref.ID == record.ID && sameVersion(ref.Version, record.Version) {
			return true
		}
	}
	return false
}

// side is the expected identity of one compared run.
type side struct{ runRef, runDigest, subjectRef, subjectDigest string }

// checkRun validates the run against its task and binds it to the expected
// run and scenario-snapshot identity.
func checkRun(checker *conformance.Checker, run Run, expected side) (runView, error) {
	if checker.ValidateExperimentRun(run.Task, run.Run, run.Evidence) != nil {
		return runView{}, invalid()
	}
	var result runView
	if err := view(run.Run, &result); err != nil {
		return runView{}, err
	}
	digest, err := checker.RunDigest(run.Run)
	if err != nil || expected.runRef != result.ref() || expected.runDigest != digest || expected.subjectRef != result.snapshotRef() || expected.subjectDigest != result.Snapshot.Digest {
		return runView{}, invalid()
	}
	return result, nil
}

// evidenceIndex indexes evidence records by ID. IDs must be unique.
func evidenceIndex(records []validation.Value) (map[string]recordView, error) {
	index := map[string]recordView{}
	for _, value := range records {
		var record recordView
		if err := view(value, &record); err != nil {
			return nil, err
		}
		if _, present := index[record.ID]; present {
			return nil, invalid()
		}
		index[record.ID] = record
	}
	return index, nil
}

// resolve requires each reference to name a record that one of the runs
// traces.
func resolve(refs []string, index map[string]recordView, runs ...runView) error {
	for _, ref := range refs {
		record, ok := index[ref]
		if !ok {
			return invalid()
		}
		traced := false
		for _, run := range runs {
			traced = traced || run.traces(record)
		}
		if !traced {
			return invalid()
		}
	}
	return nil
}
