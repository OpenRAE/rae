package control

import (
	"context"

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
