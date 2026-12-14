package conformance

import (
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
	"github.com/OpenRAE/rae/implementations/go/internal/contract/runtimestate"
	"github.com/OpenRAE/rae/implementations/go/processor"
)

// semanticDiagnostics runs the semantic phase of a schema-valid payload.
func (c *Checker) semanticDiagnostics(contract string, data []byte) []diagnostic.Diagnostic {
	states := map[string]func([]byte) error{
		"workflow-result-envelope-v1":           runtimestate.CheckWorkflowResult,
		"evaluation-result-envelope-v1":         runtimestate.CheckEvaluationResult,
		"participant-episode-state-envelope-v1": runtimestate.CheckEpisodeState,
	}
	if check, ok := states[contract]; ok {
		if check(data) != nil {
			return []diagnostic.Diagnostic{newDiagnostic(CodeSemanticInvalid, contract, "The result state is not valid.")}
		}
		return nil
	}
	if contract == "participant-episode-history-event-stream-v1" {
		return eventDiagnostics(contract, data, runtimestate.CheckEpisodeEvent)
	}
	if contract == "participant-behavior-history-event-stream-v1" {
		return behaviorStreamDiagnostics(contract, data)
	}
	if contract == contractExperimentRun {
		return observabilityDiagnostics(data)
	}
	if contract == contractRuntimeSnapshot {
		return c.snapshotDiagnostics(data)
	}
	return nil
}

// eventDiagnostics checks each event of a stream and reports its index.
func eventDiagnostics(contract string, data []byte, check func([]byte) error) []diagnostic.Diagnostic {
	events, err := arrayItems(data)
	if err != nil {
		return []diagnostic.Diagnostic{newDiagnostic(CodeSemanticInvalid, contract, "The history payload must be a list.")}
	}
	diagnostics := []diagnostic.Diagnostic{}
	for index, event := range events {
		if check(event) != nil {
			diagnostics = append(diagnostics, newDiagnostic(CodeSemanticInvalid, contract+"["+strconv.Itoa(index)+"]", "The history event is not valid."))
		}
	}
	return diagnostics
}

// snapshotDiagnostics composes the runtime-snapshot rule families in the
// reference order. Autonomous scheduler findings stop the check.
func (c *Checker) snapshotDiagnostics(data []byte) []diagnostic.Diagnostic {
	snapshot, err := runtimestate.ParseSnapshot(data)
	if err != nil {
		return []diagnostic.Diagnostic{newDiagnostic(CodeSemanticInvalid, contractRuntimeSnapshot, "The runtime snapshot could not be read.")}
	}
	if findings := snapshot.AutonomousStateFindings(); len(findings) > 0 {
		return semanticFindings(findings)
	}
	if findings := snapshot.AutonomousRuntimeFindings(); len(findings) > 0 {
		return semanticFindings(findings)
	}
	diagnostics := append(snapshot.WorkflowDiagnostics(), snapshot.EvaluationDiagnostics()...)
	diagnostics = append(diagnostics, semanticFindings(snapshot.EpisodeFindings())...)
	diagnostics = append(diagnostics, semanticFindings(snapshot.ClosureFindings())...)
	diagnostics = append(diagnostics, c.behaviorDiagnostics(data)...)
	diagnostics = append(diagnostics, semanticFindings(snapshot.SharedStateFindings())...)
	diagnostics = append(diagnostics, semanticFindings(snapshot.ConcurrencyFindings())...)
	return append(diagnostics, semanticFindings(snapshot.InformationFindings(nil))...)
}

func semanticFindings(findings []runtimestate.Finding) []diagnostic.Diagnostic {
	diagnostics := make([]diagnostic.Diagnostic, 0, len(findings))
	for _, finding := range findings {
		diagnostics = append(diagnostics, newDiagnostic(CodeSemanticInvalid, finding.Address, finding.Message))
	}
	return diagnostics
}

// behaviorDiagnostics checks the participant behavior histories of a
// snapshot against the facts of its entries.
func (c *Checker) behaviorDiagnostics(data []byte) []diagnostic.Diagnostic {
	findings, err := processor.ParticipantSnapshotHistoryViolations(data)
	if err != nil {
		return []diagnostic.Diagnostic{newDiagnostic(CodeSemanticInvalid, behaviorHistoryRoot, "The participant behavior histories exceed the check limits.")}
	}
	diagnostics := make([]diagnostic.Diagnostic, 0, len(findings))
	for _, finding := range findings {
		diagnostics = append(diagnostics, newDiagnostic(CodeSemanticInvalid, finding.Address, finding.Message))
	}
	return diagnostics
}

const behaviorHistoryRoot = "runtime.snapshot.participant-behavior-history"

// behaviorStreamDiagnostics checks each event of a behavior history stream,
// then the history rules that need no compiled facts.
func behaviorStreamDiagnostics(contract string, data []byte) []diagnostic.Diagnostic {
	diagnostics := eventDiagnostics(contract, data, processor.CheckParticipantHistoryEvent)
	findings, err := processor.ParticipantHistoryViolations(data)
	if err != nil {
		return append(diagnostics, newDiagnostic(CodeSemanticInvalid, contract, "The participant behavior history exceeds the check limits."))
	}
	for _, finding := range findings {
		address := contract + "." + finding.Pointer
		if suffix, ok := strings.CutPrefix(finding.Pointer, behaviorHistoryRoot); ok {
			address = contract + suffix
		}
		diagnostics = append(diagnostics, newDiagnostic(CodeSemanticInvalid, address, finding.Message))
	}
	return diagnostics
}
