package evidence

import (
	"context"
	"log/slog"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

// SubjectKind names the claim-bearing subject of a behavioral probe.
type SubjectKind string

// The behavioral probe subjects.
const (
	SubjectScenario    SubjectKind = "scenario"
	SubjectParticipant SubjectKind = "participant"
	SubjectWorkflow    SubjectKind = "workflow"
	SubjectExperiment  SubjectKind = "experiment"
)

// Probe outcomes.
const (
	ProbePassed      = "passed"
	ProbeFailed      = "failed"
	ProbeUnsupported = "unsupported"
)

// ProbeBinding is the digest-pinned identity of the trusted code that
// implements one probe.
type ProbeBinding struct {
	ImplementationID, ImplementationVersion, ArtifactDigest string
	Capabilities                                            []string
}

// ProbeCase is one admitted subject, property claim, implementation and
// finite input.
type ProbeCase struct {
	ID           string
	Subject      SubjectKind
	SubjectRef   string
	Claim        conformance.Claim
	Binding      ProbeBinding
	InputDigest  string
	Basis        conformance.ExecutionBasis
	MutatesState bool
}

// Validate checks the case fields.
func (c ProbeCase) Validate() error {
	if err := firstError(requireText(c.ID), requireText(c.SubjectRef), requireDigest(c.InputDigest), requireText(c.Binding.ImplementationID),
		requireText(c.Binding.ImplementationVersion), requireDigest(c.Binding.ArtifactDigest), requireEntries(c.Binding.Capabilities)); err != nil {
		return err
	}
	if !slices.Contains([]SubjectKind{SubjectScenario, SubjectParticipant, SubjectWorkflow, SubjectExperiment}, c.Subject) ||
		!slices.Contains([]conformance.ExecutionBasis{conformance.FixtureOnly, conformance.HermeticLive, conformance.NativeLive}, c.Basis) {
		return invalid()
	}
	return nil
}

// Digest returns the identity of every property-to-result join input.
func (c ProbeCase) Digest() (string, error) {
	return sortedDigest(map[string]any{
		fieldCaseID: c.ID, "subject_kind": c.Subject, fieldSubjectRef: c.SubjectRef, fieldClaim: c.Claim,
		"probe_binding": map[string]any{"implementation_id": c.Binding.ImplementationID, "implementation_version": c.Binding.ImplementationVersion, "artifact_digest": c.Binding.ArtifactDigest, "capability_refs": list(c.Binding.Capabilities)},
		"input_digest":  c.InputDigest, "execution_basis": c.Basis, "mutates_state": c.MutatesState,
	})
}

// ProbeEvidence is the evidence that an injected executor returns.
type ProbeEvidence struct {
	Outcome         string
	EvidenceRefs    []string
	Diagnostics     []diagnostic.Diagnostic
	CleanupVerified bool
	ResidualState   []string
}

// ProbeExecutor is the trusted adapter that executes one admitted case.
type ProbeExecutor interface {
	Capabilities() []string
	Execute(ctx context.Context, c ProbeCase) (ProbeEvidence, error)
}

// ProbeResult is a bounded result whose identities come only from the case.
type ProbeResult struct {
	CaseID, CaseDigest string
	Case               ProbeCase
	Outcome            string
	EvidenceRefs       []string
	Diagnostics        []diagnostic.Diagnostic
	CleanupVerified    bool
	ResidualState      []string
}

// Passed reports whether this exact bounded case passed.
func (r ProbeResult) Passed() bool { return r.Outcome == ProbePassed }

// RunProbe admits and executes one exact subject, property and probe join.
// A case that fails its field rules, or a failed admission rule, makes the
// outcome unsupported, and the executor does not run. An executor failure
// makes it failed.
func RunProbe(ctx context.Context, checker *conformance.Checker, c ProbeCase, executor ProbeExecutor) ProbeResult {
	address := "behavioral-probe." + c.ID
	result := ProbeResult{CaseID: c.ID, Case: c}
	digest, err := c.Digest()
	if err != nil || c.Validate() != nil {
		result.Outcome = ProbeUnsupported
		result.Diagnostics = []diagnostic.Diagnostic{newDiagnostic("conformance.behavioral-probe-case-invalid", address, "The behavioral probe case fails its field rules.")}
		return result
	}
	result.CaseDigest = digest
	if code, message := probeAdmission(checker, c, executor); code != "" {
		result.Outcome, result.Diagnostics = ProbeUnsupported, []diagnostic.Diagnostic{newDiagnostic(code, address, message)}
		return result
	}
	evidence, err := executor.Execute(ctx, c)
	if err != nil {
		if _, classified := fault.CategoryOf(err); !classified {
			slog.ErrorContext(ctx, "behavioral probe executor failed", slog.String("failure_class", "foreign"))
		}
		result.Outcome, result.Diagnostics = ProbeFailed, []diagnostic.Diagnostic{newDiagnostic("conformance.behavioral-probe-execution-failed", address, "The behavioral probe executor failed.")}
		return result
	}
	result.EvidenceRefs, result.CleanupVerified, result.ResidualState = slices.Clone(evidence.EvidenceRefs), evidence.CleanupVerified, slices.Clone(evidence.ResidualState)
	result.Diagnostics = probeEvidenceDiagnostics(address, c, evidence)
	result.Outcome = evidence.Outcome
	if len(result.Diagnostics) > 0 && result.Outcome == ProbePassed {
		result.Outcome = ProbeFailed
	}
	return result
}

func probeAdmission(checker *conformance.Checker, c ProbeCase, executor ProbeExecutor) (string, string) {
	if checker.CheckClaim(c.Claim) != nil {
		return "conformance.behavioral-probe-claim-invalid", "The behavioral probe claim does not resolve against the canonical relation catalog."
	}
	if c.Claim.LeftCarrierRef != c.SubjectRef {
		return "conformance.behavioral-probe-subject-claim-mismatch", "The behavioral claim left carrier does not identify the admitted probe subject."
	}
	if missingCapability(c.Binding.Capabilities, executor.Capabilities()) {
		return "conformance.behavioral-probe-capability-unsupported", "The injected executor does not support every capability required by the probe binding."
	}
	return "", ""
}

func probeEvidenceDiagnostics(address string, c ProbeCase, evidence ProbeEvidence) []diagnostic.Diagnostic {
	diagnostics := slices.Clone(evidence.Diagnostics)
	if evidence.Outcome == ProbePassed && len(evidence.EvidenceRefs) == 0 {
		diagnostics = append(diagnostics, newDiagnostic("conformance.behavioral-probe-evidence-missing", address, "A passed behavioral probe requires at least one evidence reference."))
	} else if evidence.Outcome == ProbePassed && slices.ContainsFunc(evidence.EvidenceRefs, blank) {
		diagnostics = append(diagnostics, newDiagnostic("conformance.behavioral-probe-evidence-invalid", address, "A passed behavioral probe requires nonempty evidence reference identifiers."))
	}
	if c.MutatesState && !evidence.CleanupVerified {
		diagnostics = append(diagnostics, newDiagnostic("conformance.behavioral-probe-cleanup-unverified", address, "A mutating behavioral probe requires independently verified cleanup."))
	}
	if c.MutatesState && len(evidence.ResidualState) > 0 {
		diagnostics = append(diagnostics, newDiagnostic("conformance.behavioral-probe-residual-state", address, "A mutating behavioral probe left residual owned state."))
	}
	return diagnostics
}
