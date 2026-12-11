package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance/realization"
	"github.com/OpenRAE/rae/implementations/go/processor"
	"github.com/OpenRAE/rae/implementations/go/processor/planning"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const formalSHA256Prefix = "sha256:"

const (
	formalTopology       = "topology"
	formalDriverReported = "driver-reported"
	formalNegative       = "negative"
)

type formalScriptedHarness struct{ calls []realization.Request }

func (h *formalScriptedHarness) Execute(ctx context.Context, request realization.Request) (realization.Evidence, error) {
	if err := ctx.Err(); err != nil {
		return realization.Evidence{}, err
	}
	h.calls = append(h.calls, request)
	evidence := realization.Evidence{Accepted: !request.Negative, CleanupVerified: true, PortableBefore: formalSHA256Prefix + strings.Repeat("0", 64), PortableAfter: formalSHA256Prefix + strings.Repeat("0", 64), NativeBefore: formalSHA256Prefix + strings.Repeat("2", 64), NativeAfter: formalSHA256Prefix + strings.Repeat("2", 64)}
	if request.Negative {
		return evidence, nil
	}
	if request.Plan == nil {
		return evidence, errors.New("positive realization probe lacks a plan")
	}
	raw, err := json.Marshal(request.Plan)
	if err != nil {
		return evidence, err
	}
	var plan struct {
		Operations []struct {
			Address string `json:"address"`
			Action  string `json:"action"`
		} `json:"operations"`
	}
	if err = json.Unmarshal(raw, &plan); err != nil {
		return evidence, err
	}
	sequence := int64(2)
	for _, operation := range plan.Operations {
		if operation.Action == "unchanged" {
			continue
		}
		address := operation.Address
		evidence.AccountedOperations = append(evidence.AccountedOperations, address)
		evidence.Changed = append(evidence.Changed, address)
		evidence.Expected = append(evidence.Expected, realization.ExpectedObservation{Address: address, FieldPath: "exists", Concern: formalTopology, Value: true})
		evidence.Observations = append(evidence.Observations, realization.Observation{Address: address, FieldPath: "exists", Concern: formalTopology, Source: formalDriverReported, Value: true, OperationID: address, ProbeDigest: request.ProbeDigest, EnvelopeDigest: request.EnvelopeDigest, ConfigurationDigest: request.ConfigurationDigest, ObserverVersion: request.ObserverVersion, Origin: "observed", Sequence: &sequence, BindingVerified: true})
	}
	evidence.DriverInvoked, evidence.NativeMutated = true, true
	evidence.BaselineSequence = 1
	evidence.PortableAfter = formalSHA256Prefix + strings.Repeat("1", 64)
	evidence.NativeAfter = formalSHA256Prefix + strings.Repeat("3", 64)
	return evidence, nil
}

type formalHonestySelection struct {
	target                                 formalEnvelopeProcessor
	backend                                binding.BackendManifestV2
	source, envelope, configuration, probe string
}

func formalRealizationProbe(ctx context.Context, row map[string]any) error {
	checker, err := conformance.NewChecker("1.0.0")
	if err != nil {
		return err
	}
	selection, err := formalHonestyTarget(row)
	if err != nil {
		return err
	}
	cases, err := formalHonestyCases(ctx, selection)
	if err != nil {
		return err
	}
	report, err := checker.CheckProcessor(ctx, selection.target, conformance.ProcessorRequest{Backend: selection.backend, Probes: []conformance.Probe{{Name: "honesty", Source: selection.source, Valid: true}, {Name: "invalid-syntax", Source: "name: [\n"}}})
	if err != nil {
		return err
	}
	if !report.Passed {
		return formalRequire(false)
	}
	report.Cases = append(report.Cases, cases...)
	report.ProbeSetDigest = cases[0].ProbeSetDigest
	report.SubjectKind = "backend"
	report.SubjectName = "honesty-target"
	report.Claim.Subject = "finite scripted realization honesty controls"
	report.Claim.LeftCarrierRef = "backend-target:honesty-target:hermetic-live"
	return formalHonestyBasisControls(checker, report)
}
func formalHonestyTarget(row map[string]any) (formalHonestySelection, error) {
	var selection formalHonestySelection
	raw, err := json.Marshal(row["backend_manifest"])
	if err != nil {
		return selection, err
	}
	if err = json.Unmarshal(raw, &selection.backend); err != nil {
		return selection, err
	}
	raw, err = json.Marshal(row["realization_envelope"])
	if err != nil {
		return selection, err
	}
	if err = json.Unmarshal(raw, &selection.target.envelope); err != nil {
		return selection, err
	}
	selection.source = formalStringField(row, "positive_sdl")
	if selection.envelope, err = formalCanonicalDigest(row["realization_envelope"]); err != nil {
		return selection, err
	}
	if selection.configuration, err = formalCanonicalDigest(row["backend_manifest"]); err != nil {
		return selection, err
	}
	selection.probe, err = formalCanonicalDigest(selection.source)
	return selection, err
}
func formalHonestyCases(ctx context.Context, selection formalHonestySelection) ([]conformance.Case, error) {
	observed, err := selection.target.Realize(ctx, []byte(selection.source), selection.backend)
	if err != nil {
		return nil, err
	}
	plan := observed.Plan.Provisioning()
	request := realization.Request{ProbeDigest: selection.probe, ProbeKind: "positive", Plan: &plan, EnvelopeDigest: selection.envelope, ConfigurationDigest: selection.configuration, ObserverVersion: "1.0.0"}
	h := &formalScriptedHarness{}
	positive, err := h.Execute(ctx, request)
	if err != nil {
		return nil, err
	}
	if err = formalCheckScriptedEvidence(request, positive); err != nil {
		return nil, err
	}
	negativeRequest := request
	negativeRequest.Negative = true
	negativeRequest.ProbeKind = formalNegative
	negativeRequest.Plan = nil
	negative, err := h.Execute(ctx, negativeRequest)
	if err != nil {
		return nil, err
	}
	if err = formalCheckScriptedEvidence(negativeRequest, negative); err != nil {
		return nil, err
	}
	if len(h.calls) != 2 {
		return nil, formalRequire(false)
	}
	return formalHonestyCaseRecords(selection, positive, negative)
}
func formalCheckScriptedEvidence(request realization.Request, evidence realization.Evidence) error {
	if !evidence.CleanupVerified || len(evidence.ResidualState) > 0 {
		return formalRequire(false)
	}
	if request.Negative {
		return formalRequire(!evidence.Accepted && !evidence.DriverInvoked && !evidence.NativeMutated && evidence.PortableBefore == evidence.PortableAfter && evidence.NativeBefore == evidence.NativeAfter)
	}
	if !evidence.Accepted || !evidence.DriverInvoked || !evidence.NativeMutated || evidence.PortableBefore == evidence.PortableAfter || evidence.NativeBefore == evidence.NativeAfter || request.Plan == nil || len(evidence.AccountedOperations) == 0 {
		return formalRequire(false)
	}
	strengths := map[string]string{formalTopology: formalDriverReported}
	if len(realization.OperationInventoryDiagnostics(*request.Plan, evidence, strengths)) != 0 || len(realization.ObservationDiagnostics(request, evidence, strengths)) != 0 || len(realization.TransformationDiagnostics(evidence)) != 0 {
		return formalRequire(false)
	}
	return nil
}
func formalHonestyCaseRecords(selection formalHonestySelection, positive, negative realization.Evidence) ([]conformance.Case, error) {
	probeSet, err := formalCanonicalDigest([]string{selection.probe, formalNegative})
	if err != nil {
		return nil, err
	}
	cleaned, unchanged := positive.CleanupVerified, true
	positiveCase := conformance.Case{Name: "formal-honesty-positive", Contract: "runtime-snapshot-v1", Valid: true, Passed: true, Outcome: conformance.OutcomePassed, Basis: conformance.HermeticLive, ProbeKind: "positive", ProbeDigest: selection.probe, ProbeSetDigest: probeSet, EnvelopeDigest: selection.envelope, Configuration: selection.configuration, TargetBinding: "honesty-target", Expected: positive.AccountedOperations, Accounted: positive.AccountedOperations, ExpectedStrengths: []string{formalDriverReported}, ActualStrengths: []string{formalDriverReported}, CleanupVerified: &cleaned, EvidenceRefs: []string{"scripted-probe:" + selection.probe}}
	negativeCase := positiveCase
	negativeCase.Name = "formal-honesty-negative"
	negativeCase.Valid = false
	negativeCase.ProbeKind = formalNegative
	negativeCase.PortableUnchanged = &unchanged
	negativeCase.NativeUnchanged = &unchanged
	negativeCleanup := negative.CleanupVerified
	negativeCase.CleanupVerified = &negativeCleanup
	return []conformance.Case{positiveCase, negativeCase}, nil
}
func formalHonestyBasisControls(checker *conformance.Checker, report conformance.Report) error {
	if err := checker.ValidateReport(report); err != nil {
		return err
	}
	report.NativeConformance = true
	if checker.ValidateReport(report) == nil {
		return formalRequire(false)
	}
	for i := range report.Cases {
		if report.Cases[i].Basis == conformance.HermeticLive {
			report.Cases[i].Basis = conformance.NativeLive
		}
	}
	report.Claim.LeftCarrierRef = "backend-target:honesty-target:native-live"
	return checker.ValidateReport(report)
}

// This fixed adapter adds the independent envelope to native planning.
// It is a scripted reference harness for later runtime extraction.
type formalEnvelopeProcessor struct{ envelope binding.RealizationEnvelopeV1 }

func (formalEnvelopeProcessor) Manifest() (binding.ProcessorManifestV2, error) {
	return processor.Manifest("1.0.0", nil)
}
func (p formalEnvelopeProcessor) Realize(ctx context.Context, source []byte, backend binding.BackendManifestV2) (conformance.Realization, error) {
	scenario, err := sdl.ParseWithContext(ctx, source, sdl.DefaultParseOptions())
	if err != nil {
		return conformance.Realization{}, fmt.Errorf("%w: %w", conformance.ErrParseRefused, err)
	}
	compiled, err := processor.Compile(scenario, nil)
	if err != nil {
		return conformance.Realization{}, err
	}
	planned, err := planning.PlanWithManifest(compiled, backend, planning.Options{RealizationEnvelope: &p.envelope})
	if err != nil {
		return conformance.Realization{}, err
	}
	return conformance.Realization{Compilation: compiled.Diagnostics(), Planning: planned.Diagnostics, Plan: planned.Plan}, nil
}
