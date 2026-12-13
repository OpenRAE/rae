package control

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/backend"
	"github.com/OpenRAE/rae/implementations/go/backend/stub"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/runtime/profile"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	runtimestore "github.com/OpenRAE/rae/implementations/go/runtime/store"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const (
	episodeParticipant = "participant.behavior.replayer"
	episodeSource      = "../../../../contracts/fixtures/sdl/participant-episode-policy-v1/valid/standalone-episode-structure.yaml"
)

// The reference file holds the ACT-623 Python manifests and selections.
type episodeImplementationPair struct {
	Manifest  json.RawMessage `json:"manifest"`
	Selection json.RawMessage `json:"selection"`
}

type episodeReference struct {
	Reference        episodeImplementationPair            `json:"reference"`
	Kinds            map[string]episodeImplementationPair `json:"kinds"`
	Refused          map[string]episodeImplementationPair `json:"refused"`
	OtherParticipant episodeImplementationPair            `json:"other_participant"`
	Incompatible     map[string]episodeImplementationPair `json:"incompatible"`
}

func loadEpisodeReference(t *testing.T) episodeReference {
	t.Helper()
	raw, err := os.ReadFile("testdata/participant-episode-binding.json")
	if err != nil {
		t.Fatal(err)
	}
	var reference episodeReference
	if err = json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}
	return reference
}

func episodeFixture(t *testing.T, pair episodeImplementationPair) ParticipantEpisodeImplementation {
	t.Helper()
	var manifest binding.ParticipantImplementationManifestV1
	if err := json.Unmarshal(pair.Manifest, &manifest); err != nil {
		t.Fatal(err)
	}
	validator, err := contractOwner()
	if err != nil {
		t.Fatal(err)
	}
	var document any
	if err = json.Unmarshal(pair.Selection, &document); err != nil {
		t.Fatal(err)
	}
	selection, err := admission.AdmitFragment(validator, admission.ParticipantImplementationSelection, document, snapshotLimits())
	if err != nil {
		t.Fatal(err)
	}
	return ParticipantEpisodeImplementation{Manifest: manifest, Selection: selection}
}

//nolint:ireturn // The compiled model is public only through its interface.
func episodeModel(t *testing.T, edit func(string) string) processor.RuntimeModel {
	t.Helper()
	raw, err := os.ReadFile(episodeSource)
	if err != nil {
		t.Fatal(err)
	}
	source := string(raw)
	if edit != nil {
		source = edit(source)
	}
	scenario, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	return compiled.Model()
}

// withoutResetPolicy removes the authored reset policy.
func withoutResetPolicy(source string) string {
	prefix, _, _ := strings.Cut(source, "      reset_policy:\n")
	return prefix
}

func episodeInstallation(t *testing.T, installed ParticipantEpisodeBinding) *participantEpisodeInstallation {
	t.Helper()
	installation, ok := installed.(*participantEpisodeInstallation)
	if !ok {
		t.Fatal("wrong episode binding implementation")
	}
	return installation
}

//nolint:ireturn // The binding is public only through its sealed interface.
func episodeBinding(t *testing.T, model processor.RuntimeModel, pairs ...episodeImplementationPair) ParticipantEpisodeBinding {
	t.Helper()
	implementations := make([]ParticipantEpisodeImplementation, 0, len(pairs))
	for _, pair := range pairs {
		implementations = append(implementations, episodeFixture(t, pair))
	}
	installed, err := NewParticipantEpisodeBinding(model, implementations)
	if err != nil {
		t.Fatal(err)
	}
	return installed
}

// countingParticipant records each lifecycle call that reaches the backend.
type countingParticipant struct {
	backend.ParticipantRuntime

	calls     []string
	terminate func(runtimecontract.EpisodeTerminateRequest) runtimecontract.EpisodeTerminateRequest
}

func (c *countingParticipant) Reset(ctx context.Context, request runtimecontract.EpisodeResetRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.calls = append(c.calls, resetAction)
	return c.ParticipantRuntime.Reset(ctx, request, snapshot)
}

func (c *countingParticipant) Restart(ctx context.Context, request runtimecontract.EpisodeRestartRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.calls = append(c.calls, restartAction)
	return c.ParticipantRuntime.Restart(ctx, request, snapshot)
}

func (c *countingParticipant) Terminate(ctx context.Context, request runtimecontract.EpisodeTerminateRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	c.calls = append(c.calls, "terminate")
	if c.terminate != nil {
		request = c.terminate(request)
	}
	return c.ParticipantRuntime.Terminate(ctx, request, snapshot)
}

//nolint:ireturn // The fixture returns the public target interface.
func episodeTarget(t *testing.T, withParticipant bool) (Target, *countingParticipant) {
	t.Helper()
	manifest, err := stub.Manifest(stub.Options{WithOrchestrator: true, WithEvaluator: true, WithParticipantRuntime: withParticipant})
	if err != nil {
		t.Fatal(err)
	}
	provisioner, err := stub.NewProvisioner()
	if err != nil {
		t.Fatal(err)
	}
	orchestrator, err := stub.NewOrchestrator()
	if err != nil {
		t.Fatal(err)
	}
	evaluator, err := stub.NewEvaluator()
	if err != nil {
		t.Fatal(err)
	}
	components := Components{Provisioner: provisioner, Orchestrator: orchestrator, Evaluator: evaluator}
	var counter *countingParticipant
	if withParticipant {
		runtime, runtimeErr := stub.NewParticipantRuntimeWithConfiguration(stub.Configuration{Clock: testStartupClock})
		if runtimeErr != nil {
			t.Fatal(runtimeErr)
		}
		counter = &countingParticipant{ParticipantRuntime: runtime}
		components.Participant = counter
	}
	target, err := NewTarget(manifest, components)
	if err != nil {
		t.Fatal(err)
	}
	return target, counter
}

func episodeOwner(t *testing.T, target Target, store provider.AtomicStore, configure func(*Options)) (*runtimeOwner, error) {
	t.Helper()
	options := Options{Store: store, Authority: startupAuthority{}, Clock: testStartupClock, Supervision: productionStoreSupervision()}
	if configure != nil {
		configure(&options)
	}
	plane, err := New(target, options)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() {
		// A test may close the owner first. A second close only reports that fact.
		if closeErr := plane.Close(); closeErr != nil {
			t.Log(closeErr)
		}
	})
	owner, ok := plane.(*runtimeOwner)
	if !ok {
		t.Fatal("wrong control plane implementation")
	}
	return owner, nil
}

func submitEpisode(t *testing.T, owner *runtimeOwner, input ParticipantCommandInput) string {
	t.Helper()
	state, _ := submitEpisodeStatus(t, owner, input)
	return state
}

// submitEpisodeStatus returns the terminal state and the diagnostic codes of
// one participant command.
func submitEpisodeStatus(t *testing.T, owner *runtimeOwner, input ParticipantCommandInput) (string, []string) {
	t.Helper()
	command, err := ParticipantCommand(input)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := owner.Submit(t.Context(), startupIdentity("operator"), Request{Command: command})
	if err != nil {
		t.Fatal(err)
	}
	id, _ := receipt.OperationId.Value()
	status, err := owner.Operation(t.Context(), startupIdentity("operator"), id)
	if err != nil {
		t.Fatal(err)
	}
	state, _ := status.State.Value()
	var diagnostics []struct {
		Code    string `json:"code"`
		Address string `json:"address"`
	}
	if err = encodeTo(status.Diagnostics, &diagnostics); err != nil {
		t.Fatal(err)
	}
	codes := make([]string, 0, len(diagnostics))
	for _, item := range diagnostics {
		codes = append(codes, item.Code+"@"+item.Address)
	}
	return string(state), codes
}

func committedSnapshot(t *testing.T, owner *runtimeOwner) binding.RuntimeSnapshotV1 {
	t.Helper()
	state, err := owner.store.LoadSnapshotState(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state.Snapshot
}

func initializeEpisode() ParticipantCommandInput {
	return ParticipantCommandInput{Initialize: &runtimecontract.EpisodeInitializeRequest{ParticipantAddress: episodeParticipant}}
}

func resetEpisode() ParticipantCommandInput {
	return ParticipantCommandInput{Reset: &runtimecontract.EpisodeResetRequest{ParticipantAddress: episodeParticipant, Reason: "operator"}}
}

func restartEpisode() ParticipantCommandInput {
	return ParticipantCommandInput{Restart: &runtimecontract.EpisodeRestartRequest{ParticipantAddress: episodeParticipant, Reason: "operator"}}
}

func terminateEpisode(reason string) ParticipantCommandInput {
	return ParticipantCommandInput{Terminate: &runtimecontract.EpisodeTerminateRequest{ParticipantAddress: episodeParticipant, TerminalReason: reason}}
}

func TestParticipantEpisodeBindingRunsEachImplementationKind(t *testing.T) {
	reference := loadEpisodeReference(t)
	for name, pair := range reference.Kinds {
		t.Run(name, func(t *testing.T) {
			target, _ := episodeTarget(t, true)
			installed := episodeBinding(t, episodeModel(t, nil), pair)
			owner, err := episodeOwner(t, target, runtimestore.NewMemory(), func(options *Options) { options.ParticipantEpisodes = installed })
			if err != nil {
				t.Fatal(err)
			}
			checkBoundEpisodeLifecycle(t, owner)
		})
	}
}

// checkBoundEpisodeLifecycle runs initialize, reset and terminate. The reset
// starts a new episode that follows the first one.
func checkBoundEpisodeLifecycle(t *testing.T, owner *runtimeOwner) {
	t.Helper()
	if state := submitEpisode(t, owner, initializeEpisode()); state != stateSucceeded {
		t.Fatalf("initialize = %s", state)
	}
	first, _ := committedSnapshot(t, owner).ParticipantEpisodeResults.Value()
	if state := submitEpisode(t, owner, resetEpisode()); state != stateSucceeded {
		t.Fatalf("reset = %s", state)
	}
	following, _ := committedSnapshot(t, owner).ParticipantEpisodeResults.Value()
	if state := submitEpisode(t, owner, terminateEpisode("timed_out")); state != stateSucceeded {
		t.Fatalf("terminate = %s", state)
	}
	before, _ := first[episodeParticipant].EpisodeId.Value()
	after, _ := following[episodeParticipant].EpisodeId.Value()
	raw, _ := following[episodeParticipant].PreviousEpisodeId.Value()
	var previous string
	if json.Unmarshal(raw, &previous) != nil || before == after || previous != before {
		t.Fatalf("reset episode %s follows %s, want a new episode after %s", after, previous, before)
	}
}

// episodeRefusalCase prepares an episode and names the requests that its policy refuses.
type episodeRefusalCase struct {
	edit    func(string) string
	prepare []ParticipantCommandInput
	refused []ParticipantCommandInput
}

func TestParticipantEpisodePolicyRefusesUnauthoredRequestsBeforeTheBackend(t *testing.T) {
	reference := loadEpisodeReference(t)
	for name, check := range map[string]episodeRefusalCase{
		"restart":         {prepare: []ParticipantCommandInput{initializeEpisode(), terminateEpisode("timed_out")}, refused: []ParticipantCommandInput{restartEpisode()}},
		"completed":       {prepare: []ParticipantCommandInput{initializeEpisode()}, refused: []ParticipantCommandInput{terminateEpisode("completed")}},
		"no-reset-policy": {edit: withoutResetPolicy, prepare: []ParticipantCommandInput{initializeEpisode()}, refused: []ParticipantCommandInput{resetEpisode()}},
		"no-reset-policy-restart": {edit: withoutResetPolicy, prepare: []ParticipantCommandInput{initializeEpisode(), terminateEpisode("timed_out")},
			refused: []ParticipantCommandInput{restartEpisode()}},
	} {
		t.Run(name, func(t *testing.T) { checkEpisodeRefusal(t, reference, check) })
	}
}

// episodeMethodAddress gives the reference diagnostic address of one
// episode request: "runtime.control-plane.participant.<participant>.<method>"
// as one JSON pointer token (Python execute_participant_action).
func episodeMethodAddress(input ParticipantCommandInput) string {
	method := "initialize"
	switch {
	case input.Reset != nil:
		method = "reset"
	case input.Restart != nil:
		method = "restart"
	case input.Terminate != nil:
		method = "terminate"
	}
	return "/runtime.control-plane.participant." + participantAddress(input) + "." + method
}

func checkEpisodeRefusal(t *testing.T, reference episodeReference, check episodeRefusalCase) {
	t.Helper()
	target, counter := episodeTarget(t, true)
	installed := episodeBinding(t, episodeModel(t, check.edit), reference.Reference)
	owner, err := episodeOwner(t, target, runtimestore.NewMemory(), func(options *Options) { options.ParticipantEpisodes = installed })
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range check.prepare {
		if state := submitEpisode(t, owner, input); state != stateSucceeded {
			t.Fatalf("preparation = %s", state)
		}
	}
	calls, before := len(counter.calls), committedSnapshot(t, owner)
	for _, input := range check.refused {
		// The reference reports the refusal at the backend method of the participant.
		want := admissionUnverified + "@" + episodeMethodAddress(input)
		if state, codes := submitEpisodeStatus(t, owner, input); state != stateFailed || len(codes) == 0 || codes[0] != want {
			t.Fatalf("refused request = %s %v, want failed %v", state, codes, want)
		}
	}
	if len(counter.calls) != calls || !sameWire(committedSnapshot(t, owner).ParticipantEpisodeHistory, before.ParticipantEpisodeHistory) {
		t.Fatal("a refused request reached the backend or changed episode history")
	}
}

func TestParticipantEpisodeResultMustAgreeWithThePolicy(t *testing.T) {
	reference := loadEpisodeReference(t)
	target, counter := episodeTarget(t, true)
	installed := episodeBinding(t, episodeModel(t, nil), reference.Reference)
	owner, err := episodeOwner(t, target, runtimestore.NewMemory(), func(options *Options) { options.ParticipantEpisodes = installed })
	if err != nil {
		t.Fatal(err)
	}
	if state := submitEpisode(t, owner, initializeEpisode()); state != stateSucceeded {
		t.Fatalf("initialize = %s", state)
	}
	counter.terminate = func(request runtimecontract.EpisodeTerminateRequest) runtimecontract.EpisodeTerminateRequest {
		request.TerminalReason = "completed"
		return request
	}
	before := committedSnapshot(t, owner)
	want := admissionUnverified + "@" + episodeMethodAddress(terminateEpisode("timed_out"))
	if state, codes := submitEpisodeStatus(t, owner, terminateEpisode("timed_out")); state != stateIndeterminate || len(codes) == 0 || codes[0] != want {
		t.Fatalf("contradicting result = %s %v, want indeterminate %v", state, codes, want)
	}
	after := committedSnapshot(t, owner)
	if len(counter.calls) != 1 || !sameWire(after.ParticipantEpisodeHistory, before.ParticipantEpisodeHistory) {
		t.Fatal("a contradicting result changed the episode history")
	}
}

func TestParticipantEpisodeBindingRefusesInvalidImplementations(t *testing.T) {
	reference := loadEpisodeReference(t)
	model := episodeModel(t, nil)
	admitted := episodeFixture(t, reference.Reference)
	for name, implementations := range map[string][]ParticipantEpisodeImplementation{
		"none":              {},
		"duplicate":         {admitted, admitted},
		"other-participant": {episodeFixture(t, reference.OtherParticipant)},
		"extra":             {admitted, episodeFixture(t, reference.OtherParticipant)},
	} {
		if _, err := NewParticipantEpisodeBinding(model, implementations); err == nil {
			t.Fatalf("%s: binding admitted", name)
		}
	}
	for name, pair := range reference.Refused {
		if _, err := NewParticipantEpisodeBinding(model, []ParticipantEpisodeImplementation{episodeFixture(t, pair)}); err == nil {
			t.Fatalf("%s: binding admitted", name)
		}
	}
	if _, err := NewParticipantEpisodeBinding(nil, []ParticipantEpisodeImplementation{admitted}); err == nil {
		t.Fatal("binding admitted a missing model")
	}
	tampered := admitted
	tampered.Selection = nil
	if _, err := NewParticipantEpisodeBinding(model, []ParticipantEpisodeImplementation{tampered}); err == nil {
		t.Fatal("binding admitted a missing selection")
	}
	if _, err := NewParticipantEpisodeBinding(model, make([]ParticipantEpisodeImplementation, maxEpisodeImplementers+1)); err == nil {
		t.Fatal("binding admitted too many implementations")
	}
	// A plain behavior specification needs no implementation.
	plain, err := NewParticipantEpisodeBinding(episodeModel(t, func(source string) string {
		prefix, _, _ := strings.Cut(source, "behavior_specifications:\n")
		return prefix
	}), nil)
	if err != nil || len(episodeInstallation(t, plain).policies) != 0 {
		t.Fatalf("policy-free binding = %v", err)
	}
}

func TestParticipantEpisodeBindingRequiresACompatibleTarget(t *testing.T) {
	reference := loadEpisodeReference(t)
	model := episodeModel(t, nil)
	target, _ := episodeTarget(t, false)
	if _, err := episodeOwner(t, target, runtimestore.NewMemory(), func(options *Options) {
		options.ParticipantEpisodes = episodeBinding(t, model, reference.Reference)
	}); err == nil {
		t.Fatal("a target without a participant runtime admitted the binding")
	}
	for field, pair := range reference.Incompatible {
		target, _ = episodeTarget(t, true)
		if _, err := episodeOwner(t, target, runtimestore.NewMemory(), func(options *Options) {
			options.ParticipantEpisodes = episodeBinding(t, model, pair)
		}); err == nil {
			t.Fatalf("%s: an incompatible implementation was admitted", field)
		}
	}
	target, _ = episodeTarget(t, true)
	if _, err := episodeOwner(t, target, runtimestore.NewMemory(), func(options *Options) {
		options.Participants.OutcomeModel = model
	}); err == nil {
		t.Fatal("authored episode policies opened without their binding")
	}
	other := episodeModel(t, func(source string) string {
		return strings.Replace(source, "semantic_version: 1.0.0", "semantic_version: 1.1.0", 1)
	})
	if _, err := episodeOwner(t, target, runtimestore.NewMemory(), func(options *Options) {
		options.Participants.OutcomeModel = other
		options.ParticipantEpisodes = episodeBinding(t, model, reference.Reference)
	}); err == nil {
		t.Fatal("a binding opened with different behavior specifications")
	}
	if _, err := episodeOwner(t, target, runtimestore.NewMemory(), func(options *Options) {
		options.Participants.OutcomeModel = model
		options.ParticipantEpisodes = episodeBinding(t, model, reference.Reference)
	}); err != nil {
		t.Fatalf("matching binding = %v", err)
	}
}

// durableEpisodeOwner opens an owner on a SQLite store. Each open holds the
// target lease until the release function closes the owner and the lease.
func durableEpisodeOwner(t *testing.T, target Target, directory string, configure func(*Options)) (*runtimeOwner, func(), error) {
	t.Helper()
	registry, err := runtimestore.NewSQLite(directory)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := registry.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(err)
	}
	owner, openErr := episodeOwner(t, target, struct{ runtimestore.DurableStore }{registry}, func(options *Options) {
		options.Profile, options.Lease = profile.P1, lease
		if configure != nil {
			configure(options)
		}
	})
	release := func() {
		if owner != nil {
			if closeErr := owner.Close(); closeErr != nil {
				t.Fatal(closeErr)
			}
		}
		if closeErr := lease.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
	}
	return owner, release, openErr
}

func TestParticipantEpisodeBindingRefusesContradictingRecordedHistory(t *testing.T) {
	reference := loadEpisodeReference(t)
	target, _ := episodeTarget(t, true)
	directory := t.TempDir()
	unbound, release, err := durableEpisodeOwner(t, target, directory, nil)
	if err != nil {
		t.Fatal(err)
	}
	submitEpisode(t, unbound, initializeEpisode())
	if state := submitEpisode(t, unbound, terminateEpisode("completed")); state != stateSucceeded {
		t.Fatalf("unbound terminate = %s", state)
	}
	release()
	installed := episodeBinding(t, episodeModel(t, nil), reference.Reference)
	_, release, err = durableEpisodeOwner(t, target, directory, func(options *Options) { options.ParticipantEpisodes = installed })
	release()
	if !errors.Is(err, provider.ErrConflict) {
		t.Fatalf("restore = %v, want a conflict for the contradicting history", err)
	}
	_, release, err = durableEpisodeOwner(t, target, directory, nil)
	release()
	if err != nil {
		t.Fatalf("unbound reopen = %v", err)
	}
}

func TestParticipantEpisodeHistoryViolations(t *testing.T) {
	policy := episodePolicy{ResetActions: []string{resetAction}}
	policy.Conditions = append(policy.Conditions, struct {
		TerminalReason string `json:"terminal_reason"`
	}{"timed_out"})
	history := []any{
		"unreadable",
		map[string]any{"terminal_reason": "timed_out"},
		map[string]any{"terminal_reason": episodeInterrupted},
		map[string]any{"terminal_reason": "completed"},
		map[string]any{"control_action": resetAction},
		map[string]any{"control_action": restartAction},
		map[string]any{"terminal_reason": nil},
	}
	if got := episodeHistoryViolations(policy, history); !sameWire(got, []int{3, 5}) {
		t.Fatalf("violations = %v, want [3 5]", got)
	}
	if got := episodeHistoryViolations(episodePolicy{}, []any{map[string]any{"control_action": resetAction}}); !sameWire(got, []int{0}) {
		t.Fatalf("policy without reset admitted a reset: %v", got)
	}
}

func TestParticipantEpisodePlanRequiresTheExactInstalledModel(t *testing.T) {
	reference := loadEpisodeReference(t)
	model := episodeModel(t, nil)
	owner, _ := emptyOwner(t)
	err := owner.requireEpisodePlanBinding(model)
	if category, _ := fault.CategoryOf(err); category != fault.Conflict {
		t.Fatalf("unbound plan = %v, want a conflict", err)
	}
	owner.episodes = episodeInstallation(t, episodeBinding(t, model, reference.Reference))
	if err = owner.requireEpisodePlanBinding(model); err != nil {
		t.Fatalf("bound plan = %v", err)
	}
	other := episodeModel(t, func(source string) string { return strings.Replace(source, "tick: 900", "tick: 600", 1) })
	if err = owner.requireEpisodePlanBinding(other); err == nil {
		t.Fatal("a different model used the installed binding")
	}
	plain := episodeModel(t, func(source string) string {
		prefix, _, _ := strings.Cut(source, "behavior_specifications:\n")
		return prefix
	})
	owner.episodes = nil
	if err = owner.requireEpisodePlanBinding(plain); err != nil {
		t.Fatalf("policy-free plan = %v", err)
	}
}

// countingCoordinatedClock records each coordinated reset that reaches the clock.
type countingCoordinatedClock struct {
	coordinatedSchedulingClock

	calls *int
}

func (clock countingCoordinatedClock) ResetWithParticipants(ctx context.Context, address string, replay bool, participant backend.CoordinatedParticipantResetRuntime, requests []runtimecontract.EpisodeResetRequest, snapshot binding.RuntimeSnapshotV1) (runtimecontract.ApplyResult, error) {
	*clock.calls++
	return clock.coordinatedSchedulingClock.ResetWithParticipants(ctx, address, replay, participant, requests, snapshot)
}

func TestParticipantEpisodePolicyBoundsACoordinatedClockReset(t *testing.T) {
	for name, actions := range map[string][]string{"restart-only": {restartAction}, "no-reset-policy": nil, "reset": {resetAction}, "reset-restart": {resetAction, restartAction}} {
		t.Run(name, func(t *testing.T) {
			owner, _ := emptyOwner(t)
			before := schedulingInitializedReference(t, owner)
			result, calls := coordinatedResetUnderPolicy(t, owner, before, actions)
			if !slices.Contains(actions, resetAction) {
				if result.Success || calls != 0 || !sameWire(result.Snapshot, before) || len(result.Diagnostics) != 1 || result.Diagnostics[0].Code != episodeResetRefusal {
					t.Fatalf("refused reset: success=%v calls=%d diagnostics=%v", result.Success, calls, result.Diagnostics)
				}
				return
			}
			if !result.Success || calls != 1 || owner.episodes.requireSnapshot(result.Snapshot) != nil {
				t.Fatalf("admitted reset: success=%v calls=%d diagnostics=%v", result.Success, calls, result.Diagnostics)
			}
		})
	}
}

// coordinatedResetUnderPolicy installs one policy with the reset actions for
// each scheduled participant and resets the scheduling clock.
func coordinatedResetUnderPolicy(t *testing.T, owner *runtimeOwner, before binding.RuntimeSnapshotV1, actions []string) (runtimecontract.ApplyResult, int) {
	t.Helper()
	clock := owner.scheduling.policies[0].Clock
	requests, err := owner.schedulingClockResetRequests(before, clock)
	if err != nil || len(requests) == 0 {
		t.Fatalf("reset requests = %d, %v", len(requests), err)
	}
	policy := episodePolicy{ResetActions: actions}
	for _, request := range requests {
		policy.Participants = append(policy.Participants, request.ParticipantAddress)
	}
	owner.episodes = &participantEpisodeInstallation{policies: []episodePolicy{policy}}
	request := TimeRequest{Action: ResetTime, Clock: clock}
	calls := 0
	owner.target.components.Time = &countingCoordinatedClock{coordinatedSchedulingClock{clockTransitionFixture{want: request, segment: 1, lifecycle: stateRunning}}, &calls}
	capabilities, _ := owner.target.manifest.Capabilities.Value()
	if err = setField(&capabilities.Time, map[string]any{"supports_coordinated_participant_reset": true}); err != nil {
		t.Fatal(err)
	}
	if err = setField(&owner.target.manifest.Capabilities, capabilities); err != nil {
		t.Fatal(err)
	}
	state, err := owner.timeState(before)
	if err != nil {
		t.Fatal(err)
	}
	result, err := owner.checkedTimeEffect(request, before, state)(t.Context(), before)
	if err != nil {
		t.Fatal(err)
	}
	return result, calls
}

func TestParticipantEpisodeResultCheckKeepsThePredecessor(t *testing.T) {
	owner, _ := emptyOwner(t)
	predecessor := schedulingInitializedReference(t, owner)
	following := editSnapshot(t, predecessor, func(document map[string]any) {
		document[episodeHistory] = map[string]any{episodeParticipant: []any{map[string]any{"terminal_reason": "completed"}}}
	})
	owner.episodes = &participantEpisodeInstallation{policies: []episodePolicy{{Participants: []string{episodeParticipant}}}}
	result := owner.verifiedEpisodeResult(predecessor, runtimecontract.ApplyResult{Success: true, Snapshot: following}, "runtime.time.reset")
	if result.Success || !sameWire(result.Snapshot, predecessor) || len(result.Diagnostics) != 1 ||
		result.Diagnostics[0].Code != episodeResultUnproved || result.Diagnostics[0].Address != "runtime.time.reset" {
		t.Fatalf("contradicting result = %+v", result)
	}
	owner.episodes = nil
	if result = owner.verifiedEpisodeResult(predecessor, runtimecontract.ApplyResult{Success: true, Snapshot: following}, "runtime.time.reset"); !result.Success {
		t.Fatal("an unbound runtime checked episode history")
	}
}

// contradictingTermination returns a backend successor of the committed state
// whose episode history the installed policy does not admit.
func contradictingTermination(t *testing.T, owner *runtimeOwner, counter *countingParticipant) (provider.SnapshotState, runtimecontract.ApplyResult) {
	t.Helper()
	baseline, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	counter.terminate = func(request runtimecontract.EpisodeTerminateRequest) runtimecontract.EpisodeTerminateRequest {
		request.TerminalReason = "completed"
		return request
	}
	applied, err := counter.Terminate(t.Context(), *terminateEpisode("timed_out").Terminate, baseline.Snapshot)
	if err != nil || !applied.Success || owner.episodes.requireSnapshot(applied.Snapshot) == nil {
		t.Fatalf("the fixture did not return a contradicting episode history: %v", err)
	}
	return baseline, applied
}

// schedulingPassRecord claims one scheduler pass at the committed state.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func schedulingPassRecord(t *testing.T, owner *runtimeOwner, key string) provider.OperationRecord {
	t.Helper()
	baseline, err := owner.loadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	intent, err := owner.requestCommitment(compositionPhaseKind, map[string]any{"phase": key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	record, _, replay, err := owner.claimSchedulingPass(t.Context(), startupIdentity("operator"), SchedulingRequest{Action: "run-due", IdempotencyKey: key}, baseline, intent)
	if err != nil || replay {
		t.Fatalf("pass claim = %v (replay %t)", err, replay)
	}
	// submitSchedulingDue ends the in-flight fence of each pass. The test
	// drives the pass steps directly, so it ends the fence here.
	owner.mutation.Lock()
	owner.inFlight = false
	owner.mutation.Unlock()
	return record
}

// passStatus returns the state and the first diagnostic of one operation.
func passStatus(t *testing.T, owner *runtimeOwner, record provider.OperationRecord) (string, string) {
	t.Helper()
	id, _ := record.Receipt().OperationId.Value()
	status, err := owner.Operation(t.Context(), startupIdentity("operator"), id)
	if err != nil {
		t.Fatal(err)
	}
	state, _ := status.State.Value()
	var diagnostics []struct {
		Code    string `json:"code"`
		Address string `json:"address"`
	}
	if err = encodeTo(status.Diagnostics, &diagnostics); err != nil || len(diagnostics) == 0 {
		t.Fatalf("status diagnostics = %v", err)
	}
	return string(state), diagnostics[0].Code + "@" + diagnostics[0].Address
}

// TestSchedulingPassRefusesUnadmittedEpisodeResults ports the composed result
// check of the reference scheduler: run-due results must keep the installed
// episode policy (issue 309).
func TestSchedulingPassRefusesUnadmittedEpisodeResults(t *testing.T) {
	reference := loadEpisodeReference(t)
	target, counter := episodeTarget(t, true)
	installed := episodeBinding(t, episodeModel(t, nil), reference.Reference)
	owner, err := episodeOwner(t, target, runtimestore.NewMemory(), func(options *Options) { options.ParticipantEpisodes = installed })
	if err != nil {
		t.Fatal(err)
	}
	if state := submitEpisode(t, owner, initializeEpisode()); state != stateSucceeded {
		t.Fatalf("initialize = %s", state)
	}
	t.Run("pass result", func(t *testing.T) { checkUnadmittedPassResult(t, owner, counter) })
	t.Run("dispatched result", func(t *testing.T) { checkUnadmittedDispatchedResult(t, owner, counter) })
}

// checkUnadmittedPassResult requires a pass result with contradicting
// episode history to fail the pass without an episode change.
func checkUnadmittedPassResult(t *testing.T, owner *runtimeOwner, counter *countingParticipant) {
	t.Helper()
	before, applied := contradictingTermination(t, owner, counter)
	record := schedulingPassRecord(t, owner, "due-pass")
	if _, err := owner.finishSchedulingPass(t.Context(), record, applied, nil); err != nil {
		t.Fatal(err)
	}
	checkRefusedPass(t, owner, record, before)
}

// checkUnadmittedDispatchedResult requires a dispatched result with
// contradicting episode history to stay indeterminate and to fail the pass.
func checkUnadmittedDispatchedResult(t *testing.T, owner *runtimeOwner, counter *countingParticipant) {
	t.Helper()
	before, applied := contradictingTermination(t, owner, counter)
	parent := schedulingPassRecord(t, owner, "due-parent")
	child := schedulingPassRecord(t, owner, "due-child")
	ledger := newDurableSchedulingLedger(owner, startupIdentity("operator"), parent, before)
	ledger.active = []schedulingDispatchCut{{baseline: before, record: child}}
	settleErr := ledger.settle(t.Context(), &applied)
	if !isEpisodeResultRefusal(settleErr) {
		t.Fatalf("settle = %v, want the episode result refusal", settleErr)
	}
	if state, _ := passStatus(t, owner, child); state != stateIndeterminate {
		t.Fatalf("dispatched claim = %s, want indeterminate", state)
	}
	if _, err := owner.finishSchedulingPass(t.Context(), parent, runtimecontract.ApplyResult{}, settleErr); err != nil {
		t.Fatal(err)
	}
	checkRefusedPass(t, owner, parent, before)
}

func checkRefusedPass(t *testing.T, owner *runtimeOwner, record provider.OperationRecord, before provider.SnapshotState) {
	t.Helper()
	want := episodeResultUnproved + "@" + pointerAddress(schedulingDueAddress)
	state, finding := passStatus(t, owner, record)
	if state != stateFailed || finding != want || !sameWire(committedSnapshot(t, owner).ParticipantEpisodeHistory, before.Snapshot.ParticipantEpisodeHistory) {
		t.Fatalf("pass = %s %s, want failed %s and no episode change", state, finding, want)
	}
}

// TestParticipantBindingsShareOneCompiledModel shows that every installed
// participant binding must use the same compiled model. A changed episode
// policy with the same behavior specifications is refused. A scheduling
// binding without an explicit outcome model must agree with the episode
// binding too.
func TestParticipantBindingsShareOneCompiledModel(t *testing.T) {
	reference := loadEpisodeReference(t)
	model := episodeModel(t, nil)
	changedPolicy := episodeModel(t, func(source string) string { return strings.Replace(source, "tick: 900", "tick: 600", 1) })
	target, _ := episodeTarget(t, true)
	if _, err := episodeOwner(t, target, runtimestore.NewMemory(), func(options *Options) {
		options.Participants.OutcomeModel = model
		options.ParticipantEpisodes = episodeBinding(t, changedPolicy, reference.Reference)
	}); err == nil {
		t.Fatal("an episode binding with a changed policy was admitted")
	}
	episodes := requireType[*participantEpisodeInstallation](t, episodeBinding(t, changedPolicy, reference.Reference))
	options := Options{Scheduling: &schedulingInstallation{model: model}, ParticipantEpisodes: episodes}
	if _, same := sharedParticipantModel(options); same {
		t.Fatal("scheduling and episode bindings from different models were accepted")
	}
	options.Scheduling = &schedulingInstallation{model: changedPolicy}
	if shared, same := sharedParticipantModel(options); !same || shared != changedPolicy {
		t.Fatal("bindings from one model were refused")
	}
}
