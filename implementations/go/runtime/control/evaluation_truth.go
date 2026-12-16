package control

import (
	"encoding/json"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/result"
)

func (p *runtimeOwner) admitRuntimeResult(predecessor binding.RuntimeSnapshotV1, proposal runtimecontract.ApplyResult) (runtimecontract.ApplyResult, error) {
	admitted, err := result.AdmitApplyResult(result.Context{Validator: p.validator, Predecessor: predecessor}, proposal)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if !p.snapshotCredentialsProtected(admitted.Snapshot) {
		return runtimecontract.ApplyResult{}, fault.New(fault.EvidenceIntegrity, "runtime-snapshot-credentials-invalid", nil)
	}
	truths, _ := admitted.Snapshot.PropositionTruthResults.Value()
	for address, truth := range truths {
		bound, _ := truth.AssertionAddress.Value()
		proposition, _ := truth.PropositionAddress.Value()
		basis, _ := truth.EvaluationBasis.Value()
		polarity, _ := truth.AssertionPolarity.Value()
		if address != bound || !truthMatchesSnapshot(admitted.Snapshot, address, proposition, string(basis), string(polarity)) {
			return runtimecontract.ApplyResult{}, fault.New(fault.EvidenceIntegrity, "runtime-proposition-truth-invalid", nil)
		}
	}
	notices, err := admitBackendFindings(nil, admitted.Diagnostics)
	if err != nil {
		return runtimecontract.ApplyResult{}, err
	}
	if notices != nil {
		admitted.Diagnostics = make([]diagnostic.Diagnostic, len(notices))
		for i, notice := range notices {
			admitted.Diagnostics[i] = diagnostic.Diagnostic{Code: notice.Code, Domain: notice.Domain, Address: notice.Address, Message: notice.Message, Severity: notice.Severity}
		}
	}
	return admitted, nil
}

func (p *runtimeOwner) admittedAssertionOutcome(snapshot binding.RuntimeSnapshotV1, address string) string {
	truths, _ := snapshot.PropositionTruthResults.Value()
	truth := truths[address]
	bound, _ := truth.AssertionAddress.Value()
	proposition, _ := truth.PropositionAddress.Value()
	basis, _ := truth.EvaluationBasis.Value()
	polarity, _ := truth.AssertionPolarity.Value()
	if address != bound || !truthMatchesSnapshot(snapshot, address, proposition, string(basis), string(polarity)) {
		return ""
	}
	raw, err := json.Marshal(truth)
	if err != nil || p.validator.CheckPortable("proposition-truth-result-v1", raw, snapshotLimits()) != nil {
		return ""
	}
	outcome, _ := truth.AssertionOutcome.Value()
	return string(outcome)
}

func truthMatchesSnapshot(snapshot binding.RuntimeSnapshotV1, address, proposition, basis, polarity string) bool {
	entries, _ := snapshot.Entries.Value()
	assertion, err := truthEntryPayload(entries[address], address, "assertion")
	if err != nil || assertion["proposition_address"] != proposition || assertion["polarity"] != polarity {
		return false
	}
	specification, err := truthEntryPayload(entries[proposition], proposition, "proposition")
	return err == nil && specification["evaluation_basis"] == basis
}

func truthEntryPayload(raw json.RawMessage, address, kind string) (map[string]any, error) {
	entry, err := transportObject(raw)
	if err != nil || entry["address"] != address || entry["resource_type"] != kind {
		return nil, invalidCommand()
	}
	payload, ok := entry[keyPayload].(map[string]any)
	if !ok {
		return nil, invalidCommand()
	}
	return payload, nil
}
