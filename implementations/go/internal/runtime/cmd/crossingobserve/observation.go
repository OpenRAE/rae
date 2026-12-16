package main

import (
	"context"
	"time"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/internal/runtime/crossingtrace"
	"github.com/OpenRAE/rae/implementations/go/runtime/control"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type observerValidation struct {
	Subjects  []any    `json:"Subjects"`
	Policies  []any    `json:"Policies"`
	Evidence  []string `json:"Evidence"`
	Authority []string `json:"Authority"`
}
type crossingObservation struct {
	Binding         map[string]any             `json:"Binding"`
	InputClass      string                     `json:"InputClass"`
	Cut             string                     `json:"Cut"`
	EntryPoint      string                     `json:"EntryPoint"`
	BeforePolicyCut string                     `json:"BeforePolicyCut"`
	Timed           bool                       `json:"Timed"`
	FinalSink       bool                       `json:"FinalSink"`
	Before          provider.SnapshotState     `json:"Before"`
	After           provider.SnapshotState     `json:"After"`
	RecordsBefore   map[string]observerRecord  `json:"RecordsBefore"`
	RecordsAfter    map[string]observerRecord  `json:"RecordsAfter"`
	AuditBefore     []provider.AuditEvent      `json:"AuditBefore"`
	AuditAfter      []provider.AuditEvent      `json:"AuditAfter"`
	Commits         []observerCommit           `json:"Commits"`
	Intents         []observerIntent           `json:"Intents"`
	Validation      observerValidation         `json:"Validation"`
	Result          any                        `json:"Result"`
	Receipt         binding.OperationReceiptV1 `json:"Receipt"`
	ErrorType       string                     `json:"ErrorType"`
	BackendCalls    int                        `json:"BackendCalls"`
	Events          []crossingtrace.Event      `json:"Events"`
	Complete        bool                       `json:"Complete"`
	recorder        *crossingtrace.Recorder
	fixture         *observerFixture
}

func (f *observerFixture) observe(ctx context.Context, item, cut string, changed bool) (*crossingObservation, error) {
	return f.capture(ctx, item, cut, "admit_participant_action", func(session context.Context) (binding.OperationReceiptV1, error) {
		action := f.action
		if changed {
			input, err := runtimecontract.ParticipantActionInputFor(action)
			if err != nil {
				return binding.OperationReceiptV1{}, err
			}
			input.ActionInstanceID = "different"
			action, err = runtimecontract.BindParticipantAction(input)
			if err != nil {
				return binding.OperationReceiptV1{}, err
			}
		}
		command, commandErr := control.GovernedParticipantActionCommand(action, observerEvidence())
		if commandErr != nil {
			return binding.OperationReceiptV1{}, commandErr
		}
		return f.plane.Submit(session, f.identity, control.Request{Command: command, IdempotencyKey: "request-0"})
	})
}

func (f *observerFixture) capture(ctx context.Context, item, cut, entry string, invoke func(context.Context) (binding.OperationReceiptV1, error)) (*crossingObservation, error) {
	before, err := f.store.LoadSnapshotState(ctx)
	if err != nil {
		return nil, err
	}
	records, err := f.store.LoadRecords(ctx)
	if err != nil {
		return nil, err
	}
	audit, err := f.store.ReadAudit(ctx)
	if err != nil {
		return nil, err
	}
	first, _, validStore := f.store.commitSnapshot()
	calls := f.backend.calls.Load()
	beforeCut, intentStart := f.policy.observationPosition()
	session, recorder := crossingtrace.Start(ctx)
	observed := &crossingObservation{Binding: map[string]any{observerTextParticipant: observerParticipant, "episode": observerEpisode, "audience": observerAudience, "controller": f.identity.controllerRef(), "principal": observerTextOperatorRed, observerTextTarget: "stub", "policy_cuts": []string{"policy-cut:red.p0", "policy-cut:red.p1"}, "run_scope": "run:default"}, InputClass: item, Cut: cut, EntryPoint: "admit_participant_action", BeforePolicyCut: "policy-cut:red." + beforeCut, Before: before, RecordsBefore: observerRecords(records), AuditBefore: audit, recorder: recorder, fixture: f, Complete: validStore}
	if beforeCut != cut {
		environment := crossingtrace.Begin(session)
		f.policy.advance(cut)
		crossingtrace.Record(environment, crossingtrace.Event{Phase: "policy.cut.advance", Cut: "policy-cut:red." + cut, Revision: before.Revision})
	}
	observed.EntryPoint = entry
	observed.Receipt, err = invoke(session)
	observed.ErrorType, err = observerErrorType(err)
	if err != nil {
		return nil, err
	}
	collection, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	observed.After, err = f.store.LoadSnapshotState(collection)
	if err != nil {
		return nil, err
	}
	after, err := f.store.LoadRecords(collection)
	if err != nil {
		return nil, err
	}
	observed.RecordsAfter = observerRecords(after)
	observed.AuditAfter, err = f.store.ReadAudit(collection)
	if err != nil {
		return nil, err
	}
	_, commits, complete := f.store.commitSnapshot()
	observed.Commits = commits[first:]
	observed.Complete = observed.Complete && complete && ctx.Err() == nil
	observed.Intents = f.policy.observedIntents(intentStart)
	observed.BackendCalls = int(f.backend.calls.Load() - calls)
	validation, err := f.policy.ValidationContext(collection, observed.After.Snapshot, observerParticipant)
	if err != nil {
		return nil, err
	}
	observed.Validation = observerValidation{fragmentDocuments(validation.KnownSubjects), fragmentDocuments(validation.Policies), validation.KnownEvidenceRefs, validation.KnownAuthorityBasisRefs}
	return observed, nil
}
func fragmentDocuments(rows []admission.Fragment) []any {
	out := make([]any, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.Document())
	}
	return out
}
func (o *crossingObservation) finish(parent context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 15*time.Second)
	defer cancel()
	settled, err := o.fixture.adapter.Drain(ctx, 15*time.Second)
	events, settledTrace := o.recorder.Finish()
	o.Events = events
	o.Complete = o.Complete && err == nil && settled && settledTrace && o.fixture.adapter.PendingCalls() == 0
}
func (f *observerFixture) close() error {
	err := f.plane.Close()
	adapterErr := f.adapter.Close()
	if err != nil {
		return err
	}
	return adapterErr
}
func observeCrossingCases(ctx context.Context, input observerInput) (map[string]*crossingObservation, error) {
	out := map[string]*crossingObservation{}
	if err := observeIngressCases(ctx, input, out); err != nil {
		return nil, err
	}
	if err := observeReplayCases(ctx, input, out); err != nil {
		return nil, err
	}
	if err := observeBackendFailure(ctx, input, out); err != nil {
		return nil, err
	}
	if err := observeEgressCases(ctx, input, out); err != nil {
		return nil, err
	}
	if err := observeSelectionCases(ctx, input, out); err != nil {
		return nil, err
	}
	if err := observeProviderCases(ctx, input, out); err != nil {
		return nil, err
	}
	return out, nil
}
func finishObserverCase(ctx context.Context, fixture *observerFixture, observed *crossingObservation, err error) (*crossingObservation, error) {
	closeErr := fixture.close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	observed.finish(ctx)
	return observed, nil
}
func observeIngressCase(ctx context.Context, input observerInput, item, cut string, fail bool) (*crossingObservation, error) {
	fixture, err := newObserverFixture(ctx, input, item, cut)
	if err != nil {
		return nil, err
	}
	fixture.backend.fail = fail
	observed, err := fixture.observe(ctx, item, cut, false)
	return finishObserverCase(ctx, fixture, observed, err)
}
func observeIngressCases(ctx context.Context, input observerInput, out map[string]*crossingObservation) error {
	for _, item := range []string{"plain", observerTextTransform, observerTextDeclassify, observerTextUnsupported, "forbidden"} {
		for _, cut := range []string{"p0", "p1"} {
			observed, err := observeIngressCase(ctx, input, item, cut, false)
			if err != nil {
				return err
			}
			out["ingress/"+item+"/"+cut] = observed
		}
	}
	return nil
}
func observeReplayPair(ctx context.Context, input observerInput, mode string) (*crossingObservation, *crossingObservation, error) {
	fixture, err := newObserverFixture(ctx, input, "forbidden", "p0")
	if err != nil {
		return nil, nil, err
	}
	first, err := fixture.observe(ctx, "forbidden", "p0", false)
	if err != nil {
		_ = fixture.close()
		return nil, nil, err
	}
	cut := "p0"
	if mode == "later-cut" {
		cut = "p1"
	}
	retry, err := fixture.observe(ctx, "forbidden", cut, mode == "changed-input")
	closeErr := fixture.close()
	if err != nil {
		return nil, nil, err
	}
	if closeErr != nil {
		return nil, nil, closeErr
	}
	first.finish(ctx)
	retry.finish(ctx)
	return first, retry, nil
}
func observeReplayCases(ctx context.Context, input observerInput, out map[string]*crossingObservation) error {
	for _, mode := range []string{"same-cut", "later-cut", "changed-input"} {
		first, retry, err := observeReplayPair(ctx, input, mode)
		if err != nil {
			return err
		}
		out["replay/"+mode+"/initial"], out["replay/"+mode+"/retry"] = first, retry
	}
	return nil
}
func observeBackendFailure(ctx context.Context, input observerInput, out map[string]*crossingObservation) error {
	failure, err := observeIngressCase(ctx, input, "plain", "p0", true)
	if err != nil {
		return err
	}
	out["ingress/backend-failure"] = failure
	return nil
}
func observeEgressCases(ctx context.Context, input observerInput, out map[string]*crossingObservation) error {
	for _, mode := range []string{observerTextPermit, observerTextDeny} {
		fixture, err := newObserverFixture(ctx, input, "egress/"+mode, "p0")
		if err != nil {
			return err
		}
		observed, err := fixture.observeEgress(ctx)
		observed, err = finishObserverCase(ctx, fixture, observed, err)
		if err != nil {
			return err
		}
		out["egress/"+mode] = observed
	}
	return nil
}
func observeSelectionCases(ctx context.Context, input observerInput, out map[string]*crossingObservation) error {
	for _, mode := range []string{"valid", "missing-identity", "wrong-participant", "stale-epoch"} {
		fixture, err := newObserverFixture(ctx, input, "v2/"+mode, "p0")
		if err != nil {
			return err
		}
		observed, err := fixture.observeV2(ctx, mode)
		observed, err = finishObserverCase(ctx, fixture, observed, err)
		if err != nil {
			return err
		}
		out["v2/"+mode] = observed
	}
	return nil
}
func observeProviderCases(ctx context.Context, input observerInput, out map[string]*crossingObservation) error {
	fixture, err := newObserverFixture(ctx, input, observerTextProvider, "p0")
	if err != nil {
		return err
	}
	parent, err := fixture.observe(ctx, "plain", "p0", false)
	if err != nil {
		_ = fixture.close()
		return err
	}
	owner, err := fixture.observeEffects(ctx)
	closeErr := fixture.close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	parent.finish(ctx)
	owner.finish(ctx)
	out["provider/parent"], out["provider/owner"] = parent, owner
	return nil
}
