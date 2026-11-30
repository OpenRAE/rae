package control

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type runParticipant struct {
	address    string
	assertions []string
}

var (
	errParticipantStartWaiting     = fault.New(fault.Conflict, "runtime-participant-release-waiting", nil)
	errParticipantStartUnsupported = fault.New(fault.Conflict, "runtime-participant-release-unsupported", nil)
)

func runParticipants(resources []processor.Resource) ([]runParticipant, error) {
	participants := []runParticipant{}
	for _, resource := range resources {
		if resource.Kind != "participant-behavior" {
			continue
		}
		var behavior struct {
			Assertions []string `json:"starting_assertion_addresses"`
		}
		if json.Unmarshal(resource.Payload.JSON(), &behavior) != nil {
			return nil, invalidCommand()
		}
		participants = append(participants, runParticipant{resource.Address, behavior.Assertions})
	}
	return participants, nil
}

func (p *runtimeOwner) startRunParticipants(ctx context.Context, identity Identity, program planProgram, row runPhaseRow) (runPhaseRow, error) {
	row.State = stateSucceeded
	waiting := false
	for _, participant := range program.participants {
		receipt, err := p.startRunParticipant(ctx, identity, program.record.ID(), row.Phase, participant)
		switch {
		case errors.Is(err, errParticipantStartWaiting):
			waiting = true
			continue
		case errors.Is(err, errParticipantStartUnsupported):
			row.State = stateFailed
			return row, nil
		case err != nil:
			return row, err
		}
		row, err = p.readRunPhaseReceipt(ctx, identity, row, receipt)
		if err != nil || row.State != stateSucceeded {
			return row, err
		}
	}
	if waiting {
		row.State = statePending
	}
	return row, nil
}

func (p *runtimeOwner) startRunParticipant(ctx context.Context, identity Identity, program string, phase int, participant runParticipant) (binding.OperationReceiptV1, error) {
	id, err := commitmentOf([]any{program, phase, participant.address})
	if err != nil {
		return binding.OperationReceiptV1{}, err
	}
	command := participantCommand{
		input: ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: participant.address}},
	}
	return p.Submit(ctx, identity, Request{Command: command, IdempotencyKey: "run-phase:" + strings.TrimPrefix(id, "sha256:")})
}

func runParticipantGates(participants []runParticipant) map[string][]string {
	gates := make(map[string][]string)
	for _, participant := range participants {
		if len(participant.assertions) != 0 {
			gates[participant.address] = participant.assertions
		}
	}
	return gates
}

func (p *runtimeOwner) checkInitialParticipantRelease(ctx context.Context, snapshot binding.RuntimeSnapshotV1, participant string) error {
	decisions, err := storeCall(ctx, p, p.store.LoadRuntimeDecisions)
	if err != nil {
		return err
	}
	gates, started, err := retainedParticipantGates(decisions, p.scope, participant)
	if err != nil {
		return err
	}
	var disposition error
	for execution, assertions := range gates {
		if !started[execution] {
			disposition = errParticipantStartWaiting
			continue
		}
		err := p.checkParticipantStart(snapshot, assertions)
		switch {
		case errors.Is(err, errParticipantStartUnsupported):
			return errParticipantStartUnsupported
		case errors.Is(err, errParticipantStartWaiting):
			disposition = err
		}
	}
	return disposition
}

type runParticipantGateRecord struct {
	Scope       string              `json:"run_scope"`
	ExecutionID string              `json:"execution_id"`
	Gates       map[string][]string `json:"gated_participants"`
	Phase       *int                `json:"phase"`
	State       string              `json:"state"`
}

func retainedParticipantGates(decisions []provider.RuntimeDecision, scope, participant string) (map[string][]string, map[string]bool, error) {
	gates := make(map[string][]string)
	started := make(map[string]bool)
	for _, decision := range decisions {
		if decision == nil {
			return nil, nil, provider.ErrConflict
		}
		version := decision.SchemaVersion()
		if version != runProgramVersion && version != runPhaseVersion {
			continue
		}
		var row runParticipantGateRecord
		if json.Unmarshal(decision.JSON(), &row) != nil {
			return nil, nil, provider.ErrConflict
		}
		if row.Scope != scope {
			continue
		}
		if assertions := row.Gates[participant]; len(assertions) != 0 {
			gates[row.ExecutionID] = assertions
		}
		if row.startsParticipants() {
			started[row.ExecutionID] = true
		}
	}
	return gates, started, nil
}

func (row runParticipantGateRecord) startsParticipants() bool {
	return row.Phase != nil && *row.Phase == runParticipantPhase && row.State == runPhaseStarted
}

func (p *runtimeOwner) checkParticipantStart(snapshot binding.RuntimeSnapshotV1, assertions []string) error {
	var disposition error
	for _, assertion := range assertions {
		switch p.admittedAssertionOutcome(snapshot, assertion) {
		case "unsupported":
			return errParticipantStartUnsupported
		case truthTrue:
		default:
			disposition = errParticipantStartWaiting
		}
	}
	return disposition
}
