package provider

import (
	"bytes"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const (
	recordVersion  = "raes-go-operation-record/v1"
	recordMaxBytes = 64 * 1024 * 1024
	recordMaxDepth = 64
)

var recordValidator = sync.OnceValues(admission.New) //nolint:gochecknoglobals // The contract validator is immutable and shared across records.

type operationRecord struct {
	data    OperationRecordData
	context OperationAdmissionContext
	wire    []byte
	legacy  bool
}

type storedFragment struct {
	Profile  admission.FragmentProfile `json:"profile"`
	Document json.RawMessage           `json:"document"`
}

type observationWire struct {
	Collected        []ObservationMetadata `json:"collected"`
	Retained         []ObservationMetadata `json:"retained"`
	Exported         []ObservationMetadata `json:"exported"`
	OperationalCount int                   `json:"operational_count"`
	Disclosures      []storedFragment      `json:"disclosures"`
	Values           []RetainedObservation `json:"protected_values,omitempty"`
}

type operationWire struct {
	Version              string                             `json:"schema_version"`
	Receipt              binding.OperationReceiptV1         `json:"receipt"`
	Status               binding.OperationStatusV1          `json:"status"`
	IdempotencyKey       string                             `json:"idempotency_key"`
	RequestFingerprint   string                             `json:"request_fingerprint"`
	DecisionHistoryHeads map[string]*string                 `json:"decision_history_heads"`
	ResultHistoryHeads   map[string]*string                 `json:"result_history_heads"`
	Invocation           *InvocationState                   `json:"invocation"`
	Workflow             *WorkflowState                     `json:"workflow"`
	Observation          *observationWire                   `json:"observation"`
	Inject               *binding.InjectOccurrenceV1        `json:"inject"`
	InjectOutcome        *binding.InjectOccurrenceOutcomeV1 `json:"inject_outcome"`
	InjectEvidence       *RetainedInjectEvidence            `json:"inject_evidence,omitempty"`
	TrialObservation     json.RawMessage                    `json:"trial_observation,omitempty"`
	ParticipantResult    json.RawMessage                    `json:"participant_result,omitempty"`
	Legacy               bool                               `json:"legacy_request_commitment"`
}

func recordLimits() ingress.Limits {
	return ingress.Limits{MaxBytes: recordMaxBytes, MaxDepth: recordMaxDepth}
}

func invalidRecord() error { return fault.New(fault.InvalidInput, "runtime-record-invalid", nil) }

func (operationRecord) operationRecord() {
	// This marker restricts direct implementations of OperationRecord to this package.
}

func (r operationRecord) JSON() []byte                        { return bytes.Clone(r.wire) }
func (r operationRecord) LegacyRequestCommitment() bool       { return r.legacy }
func (r operationRecord) RequestFingerprint() string          { return r.data.RequestFingerprint }
func (r operationRecord) Receipt() binding.OperationReceiptV1 { return cloneCarrier(r.data.Receipt) }
func (r operationRecord) Status() binding.OperationStatusV1   { return cloneCarrier(r.data.Status) }

func (r operationRecord) DecisionHistoryHeads() map[string]*string {
	return cloneHeads(r.data.DecisionHistoryHeads)
}

func (r operationRecord) ResultHistoryHeads() map[string]*string {
	return cloneHeads(r.data.ResultHistoryHeads)
}

func (r operationRecord) ClaimIdentity() ClaimIdentity {
	return ClaimIdentity{ActorID: r.context.ActorID, OperationKind: r.context.OperationKind, IdempotencyKey: r.data.IdempotencyKey}
}

func (r operationRecord) AdmissionContext() OperationAdmissionContext {
	out := r.context
	out.AuthorizationScope = slices.Clone(out.AuthorizationScope)
	if out.ParentOperationID != nil {
		out.ParentOperationID = new(*out.ParentOperationID)
	}
	return out
}

func cloneHeads(heads map[string]*string) map[string]*string {
	if heads == nil {
		return nil
	}
	out := make(map[string]*string, len(heads))
	for key, value := range heads {
		out[key] = value
		if value != nil {
			out[key] = new(*value)
		}
	}
	return out
}

// cloneCarrier is only for already sealed typed state, for which JSON is total.
//
//nolint:ireturn // The type parameter preserves the concrete result type.
func cloneCarrier[T any](input T) T {
	body, err := json.Marshal(input)
	if err != nil {
		panic("provider: sealed operation record could not be encoded")
	}
	var out T
	if err := json.Unmarshal(body, &out); err != nil {
		panic("provider: sealed operation record could not be decoded")
	}
	return out
}

// OperationData returns a detached typed projection for the runtime owner.
func OperationData(record OperationRecord) OperationRecordData {
	r, ok := record.(operationRecord)
	if !ok {
		return OperationRecordData{}
	}
	in := r.data
	in.Receipt = r.Receipt()
	in.Status = r.Status()
	in.DecisionHistoryHeads = r.DecisionHistoryHeads()
	in.ResultHistoryHeads = r.ResultHistoryHeads()
	in.Invocation = cloneCarrier(in.Invocation)
	in.Workflow = cloneCarrier(in.Workflow)
	in.Inject = cloneCarrier(in.Inject)
	in.InjectOutcome = cloneCarrier(in.InjectOutcome)
	in.InjectEvidence = cloneCarrier(in.InjectEvidence)
	in.TrialObservation = bytes.Clone(in.TrialObservation)
	in.ParticipantResult = bytes.Clone(in.ParticipantResult)
	in.RetainedObservations = cloneCarrier(in.RetainedObservations)
	if in.Observation != nil {
		obs := *in.Observation
		obs.Collected = slices.Clone(obs.Collected)
		obs.Retained = slices.Clone(obs.Retained)
		obs.Exported = slices.Clone(obs.Exported)
		obs.Disclosures = slices.Clone(obs.Disclosures)
		in.Observation = &obs
	}
	return in
}

// RecordsEqual compares the complete provider record.
func RecordsEqual(left, right OperationRecord) bool {
	if left == nil || right == nil {
		return left == right
	}
	l, lok := left.(operationRecord)
	r, rok := right.(operationRecord)
	return lok && rok && bytes.Equal(l.wire, r.wire)
}

// NewOperationRecord validates and seals a native store record.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func NewOperationRecord(data OperationRecordData) (OperationRecord, error) {
	obs, err := encodeObservation(data.Observation, data.RetainedObservations)
	if err != nil {
		return nil, err
	}
	return sealRecord(operationWire{
		Version: recordVersion, Receipt: data.Receipt, Status: data.Status,
		IdempotencyKey: data.IdempotencyKey, RequestFingerprint: data.RequestFingerprint,
		DecisionHistoryHeads: data.DecisionHistoryHeads, ResultHistoryHeads: data.ResultHistoryHeads,
		Invocation: data.Invocation, Workflow: data.Workflow, Observation: obs,
		Inject: data.Inject, InjectOutcome: data.InjectOutcome, InjectEvidence: data.InjectEvidence, TrialObservation: data.TrialObservation,
		ParticipantResult: data.ParticipantResult,
	})
}

func encodeObservation(observation *ObservationResult, retained []RetainedObservation) (*observationWire, error) {
	if observation == nil {
		if len(retained) != 0 {
			return nil, invalidRecord()
		}
		return nil, nil //nolint:nilnil // An absent observation has no stored carrier.
	}
	if err := admission.CheckFragmentBudget(observation.Disclosures, recordMaxBytes); err != nil {
		return nil, invalidRecord()
	}
	encoded := &observationWire{
		Collected: observation.Collected, Retained: observation.Retained, Exported: observation.Exported,
		OperationalCount: observation.OperationalCount,
		Disclosures:      make([]storedFragment, 0, len(observation.Disclosures)),
		Values:           retained,
	}
	if !validRetention(encoded) {
		return nil, invalidRecord()
	}
	for _, claim := range observation.Disclosures {
		raw, err := json.Marshal(claim.Document())
		if err != nil {
			return nil, invalidRecord()
		}
		encoded.Disclosures = append(encoded.Disclosures, storedFragment{Profile: claim.Profile(), Document: raw})
	}
	return encoded, nil
}

// DecodeOperationRecord restores a strict, bounded private ledger record.
//
//nolint:ireturn // Store records use the provider-owned sealed interface.
func DecodeOperationRecord(data []byte) (OperationRecord, error) {
	if _, err := ingress.Parse(data, recordLimits(), ingress.Object); err != nil {
		return nil, invalidRecord()
	}
	var source operationWire
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&source); err != nil {
		return nil, invalidRecord()
	}
	record, err := sealRecord(source)
	if err != nil {
		return nil, err
	}
	canonical, err := canonjson.Sorted(data, false)
	if err != nil || !bytes.Equal(canonical, record.JSON()) {
		return nil, invalidRecord()
	}
	return record, nil
}

//nolint:ireturn // Store records use the provider-owned sealed interface.
func sealRecord(input operationWire) (OperationRecord, error) {
	if err := validateRecordBounds(input); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > recordMaxBytes {
		return nil, invalidRecord()
	}
	if _, err = ingress.Parse(raw, recordLimits(), ingress.Object); err != nil {
		return nil, invalidRecord()
	}
	var detached operationWire
	if err = json.Unmarshal(raw, &detached); err != nil {
		return nil, invalidRecord()
	}
	input = detached
	context, err := recordContext(input)
	if err != nil {
		return nil, err
	}
	if err = validateRecordCarriers(input, context); err != nil {
		return nil, err
	}
	obs, err := decodeObservation(input.Observation)
	if err != nil {
		return nil, err
	}
	canonical, err := canonjson.Sorted(raw, false)
	if err != nil {
		return nil, invalidRecord()
	}
	// A restored record reads its participant result from the canonical JSON.
	// Use the same representation for newly constructed records.
	var participantResult json.RawMessage
	if input.ParticipantResult != nil {
		participantResult, err = canonjson.Sorted(input.ParticipantResult, false)
		if err != nil {
			return nil, invalidRecord()
		}
	}
	var retained []RetainedObservation
	if input.Observation != nil {
		retained = input.Observation.Values
	}
	return operationRecord{wire: canonical, legacy: input.Legacy, context: context, data: OperationRecordData{
		Receipt: input.Receipt, Status: input.Status, IdempotencyKey: input.IdempotencyKey,
		RequestFingerprint: input.RequestFingerprint, DecisionHistoryHeads: input.DecisionHistoryHeads,
		ResultHistoryHeads: input.ResultHistoryHeads, Invocation: input.Invocation, Workflow: input.Workflow,
		Observation: obs, RetainedObservations: retained, Inject: input.Inject, InjectOutcome: input.InjectOutcome,
		InjectEvidence:    input.InjectEvidence,
		TrialObservation:  input.TrialObservation,
		ParticipantResult: participantResult,
	}}, nil
}

func validateRecordBounds(input operationWire) error {
	if input.Version != recordVersion || !validIdempotencyKey(input.IdempotencyKey) ||
		!validDigest(input.RequestFingerprint) || !validHeads(input.DecisionHistoryHeads) || !validHeads(input.ResultHistoryHeads) {
		return invalidRecord()
	}
	receiptDiagnostics, _ := input.Receipt.Diagnostics.Value()
	statusDiagnostics, _ := input.Status.Diagnostics.Value()
	addresses, _ := input.Status.ChangedAddresses.Value()
	if len(receiptDiagnostics) > 1024 || len(statusDiagnostics) > 1024 || len(addresses) > 16384 {
		return invalidRecord()
	}
	if input.Invocation != nil && (len(input.Invocation.Responses) > 1024 || len(input.Invocation.Controls) > 256 ||
		len(input.Invocation.Delivered) > 256 || len(input.Invocation.Automatic) > 128) {
		return invalidRecord()
	}
	if input.InjectEvidence != nil && !validInjectRecordBounds(input) {
		return invalidRecord()
	}
	if input.TrialObservation != nil {
		return validateTrialObservation(input)
	}
	return nil
}

func validInjectRecordBounds(input operationWire) bool {
	evidence := input.InjectEvidence
	if input.InjectOutcome == nil || !boundedInjectContents(evidence.Contents) ||
		admission.CheckTransport(evidence.Manifest, recordLimits()) != nil {
		return false
	}
	switch evidence.CaptureState {
	case "":
		return true
	case stateSucceeded:
		return input.Observation != nil
	case stateFailed:
		return input.Observation == nil
	default:
		return false
	}
}

func validHeads(heads map[string]*string) bool {
	if len(heads) > 16384 {
		return false
	}
	for key, head := range heads {
		if !validText(key, 512) || head != nil && !validText(*head, 512) {
			return false
		}
	}
	return true
}

func recordContext(input operationWire) (OperationAdmissionContext, error) {
	receipt := input.Receipt
	status := input.Status
	id, _ := receipt.OperationId.Value()
	statusID, _ := status.OperationId.Value()
	domain, _ := receipt.Domain.Value()
	statusDomain, _ := status.Domain.Value()
	submitted, _ := receipt.SubmittedAt.Value()
	statusSubmitted, _ := status.SubmittedAt.Value()
	updated, _ := status.UpdatedAt.Value()
	accepted, _ := receipt.Accepted.Value()
	if !accepted || id != statusID || string(domain) != string(statusDomain) || submitted != statusSubmitted {
		return OperationAdmissionContext{}, invalidRecord()
	}
	start, startErr := time.Parse(time.RFC3339Nano, submitted)
	end, endErr := time.Parse(time.RFC3339Nano, updated)
	if startErr != nil || endErr != nil || end.Before(start) {
		return OperationAdmissionContext{}, invalidRecord()
	}
	receiptContext, _ := receipt.Context.Value()
	statusContext, _ := status.Context.Value()
	if !sameWire(receiptContext, statusContext) {
		return OperationAdmissionContext{}, invalidRecord()
	}
	out := OperationAdmissionContext{}
	out.ActorID, _ = receiptContext.ActorId.Value()
	out.AuthorizationScope, _ = receiptContext.AuthorizationScope.Value()
	out.TargetScope, _ = receiptContext.TargetScope.Value()
	out.RunScope, _ = receiptContext.RunScope.Value()
	kind, _ := receiptContext.OperationKind.Value()
	out.OperationKind = string(kind)
	out.RequestCommitment, _ = receiptContext.RequestCommitment.Value()
	if parent, ok := receiptContext.ParentOperationId.Value(); ok {
		if err := json.Unmarshal(parent, &out.ParentOperationID); err != nil {
			return OperationAdmissionContext{}, invalidRecord()
		}
	}
	if !validAdmission(out) || out.ParentOperationID != nil && *out.ParentOperationID == id {
		return OperationAdmissionContext{}, invalidRecord()
	}
	return out, nil
}

func sameWire(left, right any) bool {
	l, leftErr := json.Marshal(left)
	r, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(l, r)
}

func localCarrier(validator *admission.Validator, id string, carrier any) error {
	raw, err := json.Marshal(carrier)
	if err != nil {
		return invalidRecord()
	}
	if err = validator.CheckPortable(id, raw, recordLimits()); err != nil {
		return invalidRecord()
	}
	return nil
}

func decodeObservation(input *observationWire) (*ObservationResult, error) {
	if input == nil {
		return nil, nil //nolint:nilnil // An absent observation has no result metadata.
	}
	if !validRetention(input) || input.OperationalCount < 0 || len(input.Collected) > 16384 || len(input.Retained) > 16384 ||
		len(input.Exported) != 0 || len(input.Disclosures) > 16384 {
		return nil, invalidRecord()
	}
	if !validObservationMetadata(input.Collected) || !validObservationMetadata(input.Retained) {
		return nil, invalidRecord()
	}
	disclosures, err := decodeObservationDisclosures(input.Disclosures)
	if err != nil {
		return nil, err
	}
	return &ObservationResult{input.Collected, input.Retained, input.Exported, input.OperationalCount, disclosures}, nil
}

func validObservationMetadata(entries []ObservationMetadata) bool {
	for _, item := range entries {
		if !validText(item.SelectorKey, 1024) || item.IntegrityRef != "" && !validText(item.IntegrityRef, 1024) {
			return false
		}
	}
	return true
}

func decodeObservationDisclosures(stored []storedFragment) ([]admission.Fragment, error) {
	validator, err := recordValidator()
	if err != nil {
		return nil, err
	}
	disclosures := make([]admission.Fragment, 0, len(stored))
	for _, item := range stored {
		doc, err := ingress.Parse(item.Document, recordLimits(), ingress.Object)
		if err != nil {
			return nil, invalidRecord()
		}
		fragment, err := admission.AdmitFragment(validator, item.Profile, doc, recordLimits())
		if err != nil {
			return nil, invalidRecord()
		}
		disclosures = append(disclosures, fragment)
	}
	return disclosures, nil
}

func validRetention(input *observationWire) bool {
	if len(input.Values) != len(input.Retained) || len(input.Values) > 16384 {
		return false
	}
	remaining := recordMaxBytes
	for index, row := range input.Values {
		if row.Metadata != input.Retained[index] || len(row.Values) > 1_000_000 {
			return false
		}
		for _, value := range row.Values {
			if len(value) == 0 || len(value) > remaining {
				return false
			}
			remaining -= len(value)
		}
		if admission.CheckTransportTree(row.Values, recordLimits()) != nil {
			return false
		}
	}
	return true
}
