package control

import (
	"context"
	"fmt"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const clockDriverFailedCode = "runtime.participant-clock-driver-failed"

// commitClockDriverFailure waits until no effect is in flight. Then it records
// one failed operation with the pacing-loss state and stops effect admission.
// The record grants no backend invocation.
func (p *runtimeOwner) commitClockDriverFailure(ctx context.Context, identity Identity, pacer Pacer) error {
	for {
		done, err := p.tryClockDriverFailure(context.WithoutCancel(ctx), identity)
		if done || err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-pacer.After(clockDriverPoll):
		}
	}
}

func (p *runtimeOwner) tryClockDriverFailure(ctx context.Context, identity Identity) (bool, error) {
	p.directory.gate.Lock()
	defer p.directory.gate.Unlock()
	p.mutation.Lock()
	defer p.mutation.Unlock()
	if p.inFlight {
		return false, nil
	}
	if err := p.lifecycleReady(); err != nil {
		return true, err
	}
	baseline, err := p.loadSnapshot(ctx)
	if err != nil {
		return true, err
	}
	snapshot, err := p.scheduling.pacingLoss(baseline.Snapshot)
	if err != nil {
		return true, err
	}
	if _, err = p.checkedSnapshot(snapshot); err != nil {
		return true, err
	}
	findings := []diagnostic.Diagnostic{{Code: clockDriverFailedCode, Domain: participantDomain, Address: "runtime.participant-clock-driver", Severity: severityError, Message: "Participant clock driver terminated unexpectedly."}}
	// This fixed diagnostic is authored by the runtime, not an extension.
	finding := findings[0]
	notices := []portableDiagnostic{{Code: finding.Code, Domain: finding.Domain, Address: pointerAddress(finding.Address), Message: finding.Message, Severity: finding.Severity}}
	record, err := p.claimClockDriverFailure(ctx, identity)
	if err != nil {
		return true, err
	}
	event := provider.AuditEvent{Timestamp: referenceTimestamp(clock.Read(p.clock)), Action: "stop_effect_admission", Identity: identity.ActorRef(), Allowed: true, Target: p.targetRef()}
	if _, err = storeCall(ctx, p, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, p.store.StopEffectAdmission(ctx, event)
	}); err != nil {
		return true, err
	}
	applied := runtimecontract.ApplyResult{Snapshot: snapshot, Diagnostics: findings}
	_, err = p.commit(ctx, baseline, record, settlement{state: stateFailed, diagnostics: notices, applied: &applied})
	return true, err
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func (p *runtimeOwner) claimClockDriverFailure(ctx context.Context, identity Identity) (provider.OperationRecord, error) {
	commitment, err := p.requestCommitment(compositionPhaseKind, map[string]any{"clock_driver_failure": []string{clockDriverFailedCode}}, nil)
	if err != nil {
		return nil, err
	}
	claim, err := p.bindClaim(identity, compositionPhaseKind, "", commitment)
	if err != nil {
		return nil, err
	}
	claim.domain = participantDomain
	candidate, err := p.newClaim(claim, stateRunning)
	if err != nil {
		return nil, err
	}
	return storeCall(ctx, p, func(ctx context.Context) (provider.OperationRecord, error) {
		return p.store.ClaimRecord(ctx, candidate, provider.ClaimOptions{})
	})
}

// pacingLoss pauses each recorded policy service and retains the pacing deviation.
func (installation *schedulingInstallation) pacingLoss(snapshot binding.RuntimeSnapshotV1) (binding.RuntimeSnapshotV1, error) {
	services := ensuredRows(&snapshot.ParticipantExecutionServices)
	for _, policy := range installation.policies {
		service, found := services[policy.Address]
		if !found {
			continue
		}
		generation, err := resourceFieldNumber(service.Generation)
		if err != nil {
			return binding.RuntimeSnapshotV1{}, err
		}
		document, err := transportObject(service)
		if err != nil {
			return binding.RuntimeSnapshotV1{}, err
		}
		evidence := fmt.Sprintf("evidence:%s:pacing-loss:%s:generation-%d", policy.Address, policy.Clock, generation)
		deviations, _ := service.PacingDeviationRefs.Value()
		refs, _ := service.EvidenceRefs.Value()
		document["desired_lifecycle"], document["observed_lifecycle"] = statePaused, statePaused
		document["health"], document["readiness"], document["accepting_new_work"] = "degraded", "not_ready", false
		document["last_transition_ref"] = fmt.Sprintf("operation:%s:pacing-loss:generation-%d", policy.Address, generation)
		document["pacing_deviation_refs"] = appendUnique(slices.Clone(deviations), evidence)
		document[keyEvidenceRefs] = appendUnique(slices.Clone(refs), evidence)
		if err = encodeTo(document, &service); err != nil {
			return binding.RuntimeSnapshotV1{}, err
		}
		services[policy.Address] = service
	}
	if err := setField(&snapshot.ParticipantExecutionServices, services); err != nil {
		return binding.RuntimeSnapshotV1{}, err
	}
	return snapshot, nil
}
