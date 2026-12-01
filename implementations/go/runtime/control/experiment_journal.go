package control

import (
	"context"
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/experiment"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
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
}

func (p *runtimeOwner) checkRetiringTrial(ctx context.Context, scope string) error {
	decisions, err := storeCall(ctx, p, p.store.LoadRuntimeDecisions)
	if err != nil {
		return err
	}
	return verifyTrialRetirement(decisions, scope)
}

func verifyTrialRetirement(decisions []provider.RuntimeDecision, scope string) error {
	var starts []trialRetirementDecision
	terminals := make(map[string]trialRetirementDecision)
	for _, decision := range decisions {
		if decision == nil {
			return invalidJournalRecord()
		}
		version := decision.SchemaVersion()
		if version != "runtime-trial-attempt/v1" && version != "runtime-trial-terminal/v1" {
			continue
		}
		var row trialRetirementDecision
		if json.Unmarshal(decision.JSON(), &row) != nil {
			return invalidJournalRecord()
		}
		if version == "runtime-trial-terminal/v1" {
			terminals[row.Attempt] = row
		} else if "run:"+row.Run == scope {
			starts = append(starts, row)
		}
	}
	for _, start := range starts {
		terminal := terminals[start.Attempt]
		receipt := terminal.Receipt
		if !terminal.Reusable || receipt.Attempt != start.Attempt || receipt.Run != start.Run || receipt.Entry != start.Entry {
			return provider.ErrConflict
		}
	}
	return nil
}
