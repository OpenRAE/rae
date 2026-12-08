package processing

import (
	"context"
	"encoding/json"
	"io/fs"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
)

// Version names one scenario version of a reconciliation.
type Version int

// The two versions of a reconciliation.
const (
	Baseline Version = iota + 1
	Candidate
)

// RefusalError reports the version whose source or compilation was refused.
type RefusalError struct {
	Version Version
	Err     error
}

func (r *RefusalError) Error() string { return "scenario version refused: " + r.Err.Error() }

// Unwrap returns the classified cause.
func (r *RefusalError) Unwrap() error { return r.Err }

// Source names one root source and the filesystem of its local imports.
type Source struct {
	Files fs.FS
	Root  string
}

// ReconcileRequest selects two scenario versions and the one target that
// plans both. Each version reads its own workspace.
type ReconcileRequest struct {
	Baseline, Candidate Source
	Cache               string
	Manifest            binding.BackendManifestV2
}

// The report states of a reconciliation.
const (
	reconciled        = "reconciled"
	baselineRejected  = "baseline_rejected"
	candidateRejected = "candidate_rejected"
)

// Reconcile plans the baseline, projects its planned state into an assumed
// snapshot, plans the candidate against that snapshot and reports each
// resulting action. The snapshot is assumed state, not backend readback.
// The report summarizes resource identity and dependencies, never payloads.
// A refused source or compilation is a *RefusalError that names its version.
func Reconcile(ctx context.Context, request ReconcileRequest) (Report, error) {
	first, err := compileScenario(ctx, request.Baseline.Files, request.Baseline.Root, request.Cache)
	if err != nil {
		return Report{}, &RefusalError{Version: Baseline, Err: err}
	}
	planned, err := planning.PlanWithManifest(first, request.Manifest, planning.Options{})
	if err != nil {
		return Report{}, err
	}
	baseline := map[string]any{termScenarioName: first.Model().View().Name, termDiagnostics: diagnosticPayloads(planned.Diagnostics), "snapshot": nil}
	report := map[string]any{"status": baselineRejected, "snapshot_kind": "planned-state-projection", "baseline": baseline, "candidate": nil, "actions": nil, "operations": nil}
	if !planned.Plan.Valid() {
		return reconcileReport(report, false)
	}
	snapshot, err := planning.AssumedSnapshot(planned.Plan)
	if err != nil {
		return Report{}, err
	}
	if baseline["snapshot"], err = snapshotSummary(snapshot); err != nil {
		return Report{}, err
	}
	second, err := compileScenario(ctx, request.Candidate.Files, request.Candidate.Root, request.Cache)
	if err != nil {
		return Report{}, &RefusalError{Version: Candidate, Err: err}
	}
	proposed, err := planning.PlanWithManifest(second, request.Manifest, planning.Options{Snapshot: &snapshot})
	if err != nil {
		return Report{}, err
	}
	report["status"] = reconciled
	if !proposed.Plan.Valid() {
		report["status"] = candidateRejected
	}
	report["candidate"] = map[string]any{termScenarioName: second.Model().View().Name, termDiagnostics: diagnosticPayloads(proposed.Diagnostics)}
	report["actions"], report["operations"] = reconcileOperations(proposed.Plan)
	return reconcileReport(report, proposed.Plan.Valid())
}

func reconcileReport(report map[string]any, valid bool) (Report, error) {
	document, err := documentOf(report)
	if err != nil {
		return Report{}, err
	}
	return Report{Document: document, Valid: valid}, nil
}

type snapshotEntry struct {
	Address  string                           `json:"address"`
	Domain   string                           `json:"domain"`
	Kind     string                           `json:"resource_type"`
	Ordering []string                         `json:"ordering_dependencies"`
	Refresh  []string                         `json:"refresh_dependencies"`
	Bindings []binding.DomainProfileBindingV1 `json:"profile_bindings"`
}

type snapshotRow struct {
	Address    string   `json:"address"`
	Domain     string   `json:"domain"`
	Kind       string   `json:"resource_type"`
	Ordering   []string `json:"ordering_dependencies"`
	Refresh    []string `json:"refresh_dependencies"`
	BindingIDs []string `json:"profile_binding_ids"`
}

// snapshotSummary keeps identity and dependencies. Profile bindings appear by
// binding ID only, because a binding value is arbitrary profile data.
func snapshotSummary(snapshot binding.RuntimeSnapshotV1) (map[string]any, error) {
	entries, _ := snapshot.Entries.Value()
	rows := make([]snapshotRow, 0, len(entries))
	for _, raw := range entries {
		var entry snapshotEntry
		if err := json.Unmarshal(raw, &entry); err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(entry.Bindings))
		for _, item := range entry.Bindings {
			id, _ := item.BindingId.Value()
			ids = append(ids, id)
		}
		slices.Sort(ids)
		rows = append(rows, snapshotRow{Address: entry.Address, Domain: entry.Domain, Kind: entry.Kind, Ordering: entry.Ordering, Refresh: entry.Refresh, BindingIDs: ids})
	}
	slices.SortFunc(rows, func(a, b snapshotRow) int { return strings.Compare(a.Address, b.Address) })
	return map[string]any{"entry_count": len(rows), "entries": rows}, nil
}

func reconcileOperations(plan planning.ExecutionPlan) (map[string]int, []any) {
	counts := map[string]int{"create": 0, "update": 0, "delete": 0, "unchanged": 0}
	operations := []any{}
	add := func(domain, address, kind, action string) {
		counts[action]++
		operations = append(operations, map[string]any{"domain": domain, "address": address, "resource_type": kind, "action": action})
	}
	provisioning, _ := plan.Provisioning().Operations.Value()
	for _, operation := range provisioning {
		add("provisioning", field(operation.Address), field(operation.ResourceType), field(operation.Action))
	}
	orchestration, _ := plan.Orchestration().Operations.Value()
	for _, operation := range orchestration {
		add("orchestration", field(operation.Address), field(operation.ResourceType), field(operation.Action))
	}
	evaluation, _ := plan.Evaluation().Operations.Value()
	for _, operation := range evaluation {
		add("evaluation", field(operation.Address), field(operation.ResourceType), field(operation.Action))
	}
	return counts, operations
}

func field(value binding.Field[string]) string {
	text, _ := value.Value()
	return text
}
