// Package realization holds the records of a realization probe and checks
// its evidence: operation accounting, the expected-observation inventory,
// each observation's value, source, binding, origin and freshness, and
// material transformations.
package realization

import (
	"context"
	"encoding/json"
	"math/big"
	"slices"
	"strconv"

	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/contract/diagnostic"
)

// Probe outcomes.
const (
	OutcomePassed      = "passed"
	OutcomeFailed      = "failed"
	OutcomeSkipped     = "skipped"
	OutcomeUnsupported = "unsupported"
)

// ExpectedObservation is one independent expected fact that the harness
// projects.
type ExpectedObservation struct {
	Address, FieldPath, Concern string
	Value                       any
}

// Transformation is one material difference between planned and observed
// realization.
type Transformation struct {
	Address, Concern, Kind string
	Disclosed              bool
}

// Observation is one independently read realization fact and its binding.
// A nil sequence is absent.
type Observation struct {
	Address, FieldPath, Concern, Source string
	Value                               any
	OperationID, ProbeDigest            string
	EnvelopeDigest, ConfigurationDigest string
	ObserverVersion, Origin             string
	Sequence                            *int64
	BindingVerified                     bool
}

// Request is a validated probe request for an independent harness.
type Request struct {
	ProbeDigest, ProbeKind              string
	Payload                             map[string]any
	Negative                            bool
	Plan                                *binding.ProvisioningPlanV1
	EnvelopeDigest, ConfigurationDigest string
	ObserverVersion                     string
}

// Evidence is the evidence that a backend-specific but independently owned
// harness returns.
type Evidence struct {
	Accepted                      bool
	AccountedOperations, Changed  []string
	Expected                      []ExpectedObservation
	Observations                  []Observation
	Transformations               []Transformation
	DriverInvoked, NativeMutated  bool
	PortableBefore, PortableAfter string
	NativeBefore, NativeAfter     string
	BaselineSequence              int64
	CleanupVerified               bool
	ResidualState, EvidenceRefs   []string
	Diagnostics                   []diagnostic.Diagnostic
}

// Harness executes one validated positive or negative probe.
type Harness interface {
	Execute(ctx context.Context, request Request) (Evidence, error)
}

func newDiagnostic(code, address, message string) diagnostic.Diagnostic {
	return diagnostic.Diagnostic{Code: code, Domain: "conformance", Address: address, Message: message, Severity: "error"}
}

// resourceConcerns returns the concerns that a provisioning resource type
// must observe.
func resourceConcerns(resourceType string) []string {
	return map[string][]string{
		domainNetwork:                 {domainTopology, domainNetwork},
		"node":                        {domainTopology, "architecture", "image", "resource-allocation", domainNetwork, "service", "acl"},
		"content-placement":           {"content-placement"},
		"account-placement":           {"account-placement"},
		"domain-controller-placement": {domainTopology},
		"feature-binding":             {"feature-binding"},
	}[resourceType]
}

// RequiredStrengths returns the required observation strength of each
// supported concern of an envelope.
func RequiredStrengths(envelope binding.RealizationEnvelopeV1) map[string]string {
	var fields struct {
		Concerns []struct {
			Concern     string `json:"concern"`
			Disposition string `json:"disposition"`
			Strength    string `json:"observation_strength"`
		} `json:"concerns"`
	}
	strengths := map[string]string{}
	raw, err := json.Marshal(envelope)
	if err != nil || json.Unmarshal(raw, &fields) != nil {
		return strengths
	}
	for _, disclosure := range fields.Concerns {
		if disclosure.Disposition != "unsupported" {
			strengths[disclosure.Concern] = disclosure.Strength
		}
	}
	return strengths
}

// actionable returns the addresses and resource types of the operations
// that change state.
func actionable(plan binding.ProvisioningPlanV1) [][2]string {
	var fields struct {
		Operations []struct {
			Action  string `json:"action"`
			Address string `json:"address"`
			Kind    string `json:"resource_type"`
		} `json:"operations"`
	}
	result := [][2]string{}
	raw, err := json.Marshal(plan)
	if err != nil || json.Unmarshal(raw, &fields) != nil {
		return result
	}
	for _, operation := range fields.Operations {
		if operation.Action != "unchanged" {
			result = append(result, [2]string{operation.Address, operation.Kind})
		}
	}
	return result
}

// OperationInventoryDiagnostics checks exact operation accounting and the
// coverage of the expected-observation inventory.
func OperationInventoryDiagnostics(plan binding.ProvisioningPlanV1, evidence Evidence, strengths map[string]string) []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	operations := actionable(plan)
	expected := []string{}
	for _, operation := range operations {
		expected = append(expected, operation[0])
	}
	if !sameSet(evidence.AccountedOperations, expected) || !sameSet(evidence.Changed, expected) {
		diagnostics = append(diagnostics, newDiagnostic("conformance.operation-accounting-incomplete", "runtime.provisioning.operations", "Every actionable provisioning operation must have exactly one terminal accounting result."))
	}
	inventory := map[[2]string]bool{}
	for _, item := range evidence.Expected {
		inventory[[2]string{item.Address, item.Concern}] = true
	}
	for _, operation := range operations {
		for _, concern := range resourceConcerns(operation[1]) {
			if _, required := strengths[concern]; required && !inventory[[2]string{operation[0], concern}] {
				diagnostics = append(diagnostics, newDiagnostic("conformance.observation-inventory-incomplete", operation[0], "The independent expected-observation inventory omits a required realization concern."))
				break
			}
		}
	}
	return diagnostics
}

// ObservationDiagnostics checks each expected observation against the one
// matching observation: value, source, binding, origin and freshness.
func ObservationDiagnostics(request Request, evidence Evidence, strengths map[string]string) []diagnostic.Diagnostic {
	observed := map[[3]string][]Observation{}
	for _, item := range evidence.Observations {
		key := [3]string{item.Address, item.FieldPath, item.Concern}
		observed[key] = append(observed[key], item)
	}
	diagnostics := []diagnostic.Diagnostic{}
	for _, expected := range evidence.Expected {
		candidates := observed[[3]string{expected.Address, expected.FieldPath, expected.Concern}]
		if len(candidates) != 1 || !equal(candidates[0].Value, expected.Value) {
			diagnostics = append(diagnostics, newDiagnostic("conformance.observation-missing", expected.Address, "A required addressed realization observation is missing, duplicated or mismatched."))
			continue
		}
		diagnostics = append(diagnostics, observationProblems(candidates[0], expected, request, evidence.BaselineSequence, strengths)...)
	}
	return diagnostics
}

func observationProblems(item Observation, expected ExpectedObservation, request Request, baseline int64, strengths map[string]string) []diagnostic.Diagnostic {
	address := expected.Address
	diagnostics := []diagnostic.Diagnostic{}
	required, present := strengths[expected.Concern]
	sourceSatisfied := item.Source == required
	if !present {
		sourceSatisfied = item.Source == "daemon-observed" || item.Source == "guest-observed"
	}
	if !sourceSatisfied {
		diagnostics = append(diagnostics, newDiagnostic("conformance.observation-strength-insufficient", address, "The realization observation source does not match the configuration requirement."))
	}
	bound := item.OperationID == address && item.ProbeDigest == request.ProbeDigest && item.EnvelopeDigest == request.EnvelopeDigest &&
		item.ConfigurationDigest == request.ConfigurationDigest && item.ObserverVersion == request.ObserverVersion && item.BindingVerified
	if !bound {
		diagnostics = append(diagnostics, newDiagnostic("conformance.observation-binding-invalid", address, "The realization observation is not bound to this operation, probe, envelope and observer."))
	}
	if item.Origin != "observed" {
		diagnostics = append(diagnostics, newDiagnostic("conformance.observation-not-independent", address, "Planned or echoed state cannot satisfy an independent realization observation."))
	}
	if item.Sequence == nil || *item.Sequence <= baseline {
		diagnostics = append(diagnostics, newDiagnostic("conformance.observation-stale", address, "The realization observation is not fresh for this probe execution."))
	}
	return diagnostics
}

// TransformationDiagnostics rejects each material transformation that lacks
// a governed executable rule and exact evidence.
func TransformationDiagnostics(evidence Evidence) []diagnostic.Diagnostic {
	diagnostics := []diagnostic.Diagnostic{}
	for _, transformation := range evidence.Transformations {
		code := "conformance.transformation-unverified"
		if !transformation.Disclosed {
			code = "conformance.transformation-undisclosed"
		}
		diagnostics = append(diagnostics, newDiagnostic(code, transformation.Address, "A material realization transformation lacks a governed executable rule and exact evidence."))
	}
	return diagnostics
}

func sameSet(values, expected []string) bool {
	for _, value := range values {
		if !slices.Contains(expected, value) {
			return false
		}
	}
	for _, value := range expected {
		if !slices.Contains(values, value) {
			return false
		}
	}
	return true
}

// equal compares JSON values as the reference does: numbers by value.
func equal(left, right any) bool {
	leftNumber, leftIsNumber := number(left)
	rightNumber, rightIsNumber := number(right)
	if leftIsNumber || rightIsNumber {
		return leftIsNumber && rightIsNumber && leftNumber.Cmp(rightNumber) == 0
	}
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftJSON) == string(rightJSON)
}

func number(value any) (*big.Rat, bool) {
	var text string
	switch typed := value.(type) {
	case json.Number:
		text = typed.String()
	case int:
		text = strconv.Itoa(typed)
	case int64:
		text = strconv.FormatInt(typed, 10)
	case float64:
		text = strconv.FormatFloat(typed, 'g', -1, 64)
	default:
		return nil, false
	}
	result, ok := new(big.Rat).SetString(text)
	return result, ok
}
