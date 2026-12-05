package evidence

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/conformance"
)

type recordedProbeCase struct {
	ID         string        `json:"case_id"`
	Subject    string        `json:"subject_kind"`
	SubjectRef string        `json:"subject_ref"`
	Claim      recordedClaim `json:"claim"`
	Binding    struct {
		ID           string   `json:"implementation_id"`
		Version      string   `json:"implementation_version"`
		Digest       string   `json:"artifact_digest"`
		Capabilities []string `json:"capability_refs"`
	} `json:"probe_binding"`
	InputDigest string `json:"input_digest"`
	Basis       string `json:"execution_basis"`
	Mutates     bool   `json:"mutates_state"`
}

type recordedExecution struct {
	Error      bool `json:"error"`
	Classified bool `json:"classified"`
	Evidence   struct {
		Outcome     string   `json:"outcome"`
		Refs        []string `json:"evidence_refs"`
		Diagnostics []struct {
			Code    string `json:"code"`
			Domain  string `json:"domain"`
			Address string `json:"address"`
		} `json:"diagnostics"`
		Cleanup  bool     `json:"cleanup_verified"`
		Residual []string `json:"residual_state"`
	} `json:"evidence"`
}

// replayExecutor returns the evidence or failure that the reference
// executor produced.
type replayExecutor struct {
	capabilities []string
	execution    *recordedExecution
}

func (r replayExecutor) Capabilities() []string { return r.capabilities }

func (r replayExecutor) Execute(context.Context, ProbeCase) (ProbeEvidence, error) {
	if r.execution == nil {
		return ProbeEvidence{}, fault.New(fault.Operational, "unexpected-execution", nil)
	}
	if r.execution.Error {
		if r.execution.Classified {
			return ProbeEvidence{}, fault.New(fault.Operational, "probe-refused", nil)
		}
		return ProbeEvidence{}, context.Canceled
	}
	evidence := ProbeEvidence{Outcome: r.execution.Evidence.Outcome, EvidenceRefs: r.execution.Evidence.Refs, CleanupVerified: r.execution.Evidence.Cleanup, ResidualState: r.execution.Evidence.Residual}
	for _, item := range r.execution.Evidence.Diagnostics {
		evidence.Diagnostics = append(evidence.Diagnostics, diagnostic.Diagnostic{Code: item.Code, Domain: item.Domain, Address: item.Address, Severity: "error"})
	}
	return evidence, nil
}

func (recorded recordedProbeCase) probeCase() ProbeCase {
	return ProbeCase{
		ID: recorded.ID, Subject: SubjectKind(recorded.Subject), SubjectRef: recorded.SubjectRef, Claim: recorded.Claim.claim(),
		Binding:     ProbeBinding{recorded.Binding.ID, recorded.Binding.Version, recorded.Binding.Digest, recorded.Binding.Capabilities},
		InputDigest: recorded.InputDigest, Basis: conformance.ExecutionBasis(recorded.Basis), MutatesState: recorded.Mutates,
	}
}

func behavioralVector(t *testing.T, checker *conformance.Checker, v comparisonVector, execution json.RawMessage) recordedResult {
	t.Helper()
	var recorded recordedProbeCase
	decodeVector(t, v.Case, &recorded)
	var replay *recordedExecution
	if len(execution) > 0 && string(execution) != "null" {
		replay = &recordedExecution{}
		decodeVector(t, execution, replay)
	}
	result := RunProbe(t.Context(), checker, recorded.probeCase(), replayExecutor{v.Capabilities, replay})
	refs := result.EvidenceRefs
	if refs == nil {
		refs = []string{}
	}
	got := pairs(refs, diagnosticPairs(result.Diagnostics))
	got.Outcome, got.CaseDigest = result.Outcome, result.CaseDigest
	return got
}
