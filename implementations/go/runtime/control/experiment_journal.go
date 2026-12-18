package control

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/store"
)

type experimentJournal struct{ owner *runtimeOwner }

func (j experimentJournal) Load(ctx context.Context) ([]experiment.Decision, error) {
	if err := j.owner.ready(); err != nil {
		return nil, err
	}
	records, err := j.owner.store.LoadRuntimeDecisions(ctx)
	if err != nil {
		return nil, err
	}
	return decodeExperimentRecords(records)
}

func decodeExperimentRecords(records []provider.RuntimeDecision) ([]experiment.Decision, error) {
	decisions := make([]experiment.Decision, 0, len(records))
	for _, record := range records {
		if record == nil {
			return nil, invalidJournalRecord()
		}
		switch record.SchemaVersion() {
		case runProgramVersion, runPhaseVersion, runGuaranteesVersion, "runtime-run-decision/v1", "runtime-sequence-binding/v1":
			continue
		}
		decision, err := experiment.DecodeDecision(record.JSON())
		if err != nil || decision.ID() != record.ID() || decision.SchemaVersion() != record.SchemaVersion() {
			return nil, invalidJournalRecord()
		}
		decisions = append(decisions, decision)
	}
	return decisions, nil
}

func (j experimentJournal) ClaimBatch(ctx context.Context, candidates []experiment.Decision, expected []string) error {
	if err := j.owner.ready(); err != nil {
		return err
	}
	retained, err := j.owner.store.LoadRuntimeDecisions(ctx)
	if err != nil {
		return err
	}
	experimentRecords, err := decodeExperimentRecords(retained)
	if err != nil {
		return err
	}
	ids := make([]string, len(experimentRecords))
	for i, d := range experimentRecords {
		ids[i] = d.ID()
	}
	if !slices.Equal(ids, expected) {
		return provider.ErrConflict
	}
	allIDs := make([]string, len(retained))
	for i, d := range retained {
		allIDs[i] = d.ID()
	}
	batch := make([]provider.RuntimeDecision, len(candidates))
	for i, candidate := range candidates {
		if !componentPresent(candidate) {
			return invalidJournalRecord()
		}
		batch[i], err = provider.DecodeRuntimeDecision(candidate.JSON())
		if err != nil || batch[i].ID() != candidate.ID() {
			return invalidJournalRecord()
		}
	}
	_, err = store.ClaimRuntimeDecisions(ctx, j.owner.store, batch, allIDs)
	return err
}

func (j experimentJournal) Claim(ctx context.Context, decision experiment.Decision) (bool, error) {
	if !componentPresent(decision) {
		return false, invalidJournalRecord()
	}
	if err := j.owner.ready(); err != nil {
		return false, err
	}
	record, err := provider.DecodeRuntimeDecision(decision.JSON())
	if err != nil || record.ID() != decision.ID() || record.SchemaVersion() != decision.SchemaVersion() || record.Sequence() != nil {
		return false, invalidJournalRecord()
	}
	return j.owner.store.ClaimRuntimeDecision(ctx, record)
}

func invalidJournalRecord() error {
	return fault.New(fault.EvidenceIntegrity, "runtime-experiment-decision-invalid", nil)
}

type trialRetirementDecision struct {
	Attempt  string `json:"execution_attempt_id"`
	Run      string `json:"run_id"`
	Entry    string `json:"plan_entry_id"`
	Reusable bool   `json:"reusable"`
	Receipt  struct {
		Attempt string `json:"execution_attempt_id"`
		Run     string `json:"run_id"`
		Entry   string `json:"plan_entry_id"`
	} `json:"receipt"`
	Observation struct {
		Kind  string `json:"kind"`
		Ready bool   `json:"ready"`
	} `json:"observation"`
}

func (p *runtimeOwner) checkRetiringTrial(ctx context.Context, child *runtimeOwner) error {
	decisions, err := storeCall(ctx, p, p.store.LoadRuntimeDecisions)
	if err != nil {
		return err
	}
	retries, err := retiringTrialRetryRequirements(decisions, child.scope)
	if err != nil || len(retries) == 0 {
		return err
	}
	records, err := storeCall(ctx, child, child.store.LoadRecords)
	if err != nil {
		return err
	}
	return child.verifyTrialRetirementRetries(records, retries)
}

type retirementRetry struct {
	attempt string
	ready   bool
}

func retiringTrialRetryRequirements(decisions []provider.RuntimeDecision, scope string) (map[string]retirementRetry, error) {
	var starts []trialRetirementDecision
	terminals := make(map[string]trialRetirementDecision)
	ready := make(map[string]bool)
	for _, decision := range decisions {
		if decision == nil {
			return nil, invalidJournalRecord()
		}
		version := decision.SchemaVersion()
		switch version {
		case trialAttemptDecisionVersion, "runtime-trial-terminal/v1", "runtime-trial-observation/v1":
		default:
			continue
		}
		var row trialRetirementDecision
		if json.Unmarshal(decision.JSON(), &row) != nil {
			return nil, invalidJournalRecord()
		}
		switch {
		case version == "runtime-trial-terminal/v1":
			terminals[row.Attempt] = row
		case version == trialAttemptDecisionVersion && "run:"+row.Run == scope:
			starts = append(starts, row)
		case row.Observation.Kind == retryPhase:
			ready[row.Attempt] = row.Observation.Ready
		}
	}
	return bindRetiringTrialRetries(starts, terminals, ready)
}

func bindRetiringTrialRetries(starts []trialRetirementDecision, terminals map[string]trialRetirementDecision,
	ready map[string]bool) (map[string]retirementRetry, error) {
	retries := make(map[string]retirementRetry, len(starts))
	for _, start := range starts {
		terminal := terminals[start.Attempt]
		receipt := terminal.Receipt
		if !terminal.Reusable || receipt.Attempt != start.Attempt || receipt.Run != start.Run || receipt.Entry != start.Entry {
			return nil, provider.ErrConflict
		}
		key, err := trialPhaseKey(start.Attempt, retryPhase)
		if err != nil {
			return nil, err
		}
		retries[key] = retirementRetry{start.Attempt, ready[start.Attempt]}
	}
	return retries, nil
}

func (p *runtimeOwner) verifyTrialRetirementRetries(records map[string]provider.OperationRecord, retries map[string]retirementRetry) error {
	verified := make(map[string]bool)
	for _, record := range records {
		if record == nil {
			return invalidJournalRecord()
		}
		claim := record.ClaimIdentity()
		retry, found := retries[claim.IdempotencyKey]
		if !found || claim.OperationKind != compositionPhaseKind {
			continue
		}
		scope := record.AdmissionContext()
		if scope.RunScope != p.scope || scope.TargetScope != p.targetRef() || verified[claim.IdempotencyKey] || !reusableTrialRetry(record, retry) {
			return provider.ErrConflict
		}
		verified[claim.IdempotencyKey] = true
	}
	for key, retry := range retries {
		if retry.ready && !verified[key] {
			return provider.ErrConflict
		}
	}
	return nil
}

func reusableTrialRetry(record provider.OperationRecord, retry retirementRetry) bool {
	state, _ := record.Status().State.Value()
	if state != stateSucceeded || !retry.ready {
		return false
	}
	row, err := decodeTrialPhase(provider.OperationData(record).TrialObservation)
	var proof retryTrialWire
	return err == nil && row.Attempt == retry.attempt && row.Kind == retryPhase &&
		json.Unmarshal(row.Payload, &proof) == nil && proof.Ready
}
