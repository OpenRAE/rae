package conformance

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	portable "github.com/OpenRAE/rae/implementations/go/conformance"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

func (r *Runner) mixedCompositionResult(c mixedCaseDef, m *mixedMeasurement, result portable.Case) (portable.Case, error) {
	m.check(m.cleanup, "runtime-close-unverified")
	result.Passed = len(m.failures) == 0 && !m.unrealized
	result.Outcome = portable.OutcomePassed
	if len(m.failures) > 0 {
		appendFailure(&result, "conformance.mixed-case-failed", c.id)
	} else if m.unrealized {
		result = mixedUnsupported(result, "conformance.mixed-condition-unrealized")
	}
	binding, err := r.mixedReportBinding(c, m)
	if err != nil {
		return result, err
	}
	result.MixedBinding = binding
	result.ProfileDigest = valueOf(binding.ProfileDigest)
	result.TargetBinding = "mixed-composition:" + valueOf(binding.PlanID) + ":" + valueOf(binding.PlanEntryID)
	result.Configuration, err = r.mixedConfigurationDigest(m.configuration, m.declaration)
	if err != nil {
		return result, err
	}
	result.RealizationOwner = "installed-service"
	result.EvidenceOrigin = originExecuted
	result.Expected, result.Accounted = mixedAccounting(m.expected, m.calls)
	result.Limitations = append(slices.Clone(m.limitations), result.Limitations...)
	result.CleanupVerified = new(m.cleanup)
	if m.read.reserved != nil && *m.read.reserved {
		result.ResidualState = []string{"operation:" + m.read.id + ":reserved"}
	}
	for _, record := range binding.Evidence {
		for _, ref := range record.EvidenceRefs {
			if !slices.Contains(result.EvidenceRefs, ref) {
				result.EvidenceRefs = append(result.EvidenceRefs, ref)
			}
		}
	}
	return result, nil
}
func valueOf(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
func mixedAccounting(expected, calls map[string]int) ([]string, []string) {
	labels := map[string]bool{}
	for label := range expected {
		labels[label] = true
	}
	for label := range calls {
		_, suffix, ok := strings.Cut(label, ".")
		if ok && slices.Contains([]string{"grant", "start_operation", "stage_reports", "read_stage"}, suffix) {
			labels[label] = true
		}
	}
	ordered := make([]string, 0, len(labels))
	for label := range labels {
		ordered = append(ordered, label)
	}
	slices.Sort(ordered)
	wanted, observed := []string{}, []string{}
	for _, label := range ordered {
		wanted = append(wanted, label+"="+strconv.Itoa(expected[label]))
		observed = append(observed, label+"="+strconv.Itoa(calls[label]))
	}
	return wanted, observed
}
func (r *Runner) mixedReportBinding(c mixedCaseDef, m *mixedMeasurement) (*portable.MixedBackendCaseBinding, error) {
	input := m.configuration.Installation
	profile := document(json.RawMessage(input.Profile.JSON()))
	subject := mapValue(document(m.declaration), "subject")
	time := mapValue(subject, "time")
	digest, err := mixedBindingDigest(m.declaration)
	if err != nil {
		return nil, err
	}
	plan := document(input.Plan)
	out := &portable.MixedBackendCaseBinding{Subject: c.subject, Condition: c.condition, ObligationRef: optionalString(m.configuration.Obligation), ProfileID: optionalString(stringValue(profile, "profile_id")), ProfileRevision: optionalString(stringValue(profile, "profile_revision")), ProfileDigest: optionalString(stringValue(profile, "profile_digest")), PlanID: optionalString(stringValue(plan, "plan_id")), PlanEntryID: optionalString(input.PlanEntryID), RunID: optionalString(mixedRunID(input)), BindingID: optionalString(stringValue(document(m.declaration), "binding_id")), BindingDigest: optionalString(digest), TimeModelRef: optionalString(stringValue(time, "time_model_ref")), TimeModelDigest: optionalString(stringValue(time, "time_model_digest")), SourceClock: optionalString(stringValue(time, "source_clock_address")), DestinationClock: optionalString(stringValue(time, "destination_clock_address")), MappingRef: optionalString(stringValue(time, "mapping_ref")), OrderingBasis: optionalString(stringValue(time, "ordering_basis")), TemporalCoupling: optionalString(stringValue(time, "temporal_coupling")), ExpectedState: optionalString(c.expectedState), ObservedState: optionalString(m.read.state)}
	if c.subject == mixedEdgeSubject {
		out.MappingLossRef = optionalString(stringValue(mapValue(subject, "mapping_loss"), "limitation_ref"))
	}
	out.Components, err = r.mixedComponents(m.configuration)
	if err != nil {
		return nil, err
	}
	out.Services = mixedServiceCoordinates(m.declaration)
	out.Evidence, err = mixedReportEvidence(m.read.reports)
	if err != nil {
		return nil, err
	}
	return out, nil
}
func (r *Runner) mixedComponents(configuration MixedConfiguration) ([]portable.MixedComponentCoordinate, error) {
	input := configuration.Installation
	ids := make([]string, 0, len(input.Components))
	for id := range input.Components {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	out := []portable.MixedComponentCoordinate{}
	for _, id := range ids {
		target := input.Components[id]
		if target == nil {
			return nil, invalid()
		}
		manifest := target.Manifest()
		doc := document(manifest)
		identity := mapValue(doc, "identity")
		envelope := mapValue(doc, "realization_envelope")
		digest, err := r.checker.ManifestDigest(manifest)
		if err != nil {
			return nil, err
		}
		name := stringValue(identity, "name")
		if raw, present := configuration.Components[id]; present {
			name = targetName(raw)
		}
		out = append(out, portable.MixedComponentCoordinate{ComponentID: id, TargetName: name, BackendName: stringValue(identity, "name"), BackendVersion: stringValue(identity, keyVersion), ManifestDigest: digest, EnvelopeID: optionalString(stringValue(envelope, "envelope_id")), EnvelopeDigest: optionalString(stringValue(envelope, "digest")), ConfigurationDigest: optionalString(stringValue(envelope, "configuration_digest"))})
	}
	return out, nil
}
func mixedServiceCoordinates(declaration binding.MixedBackendExecutionBindingV1) []portable.MixedServiceCoordinate {
	doc := document(declaration)
	subject := mapValue(doc, "subject")
	pins := []struct {
		role string
		doc  map[string]any
	}{{"coordinator", mapValue(mapValue(subject, "time"), "coordinator")}}
	for _, role := range []string{"bridge", keyDeliveryReader, keyObservationReader, "transfer", keyOwnerReader} {
		if pin := mapValue(subject, role); pin != nil {
			pins = append(pins, struct {
				role string
				doc  map[string]any
			}{strings.ReplaceAll(role, "_", "-"), pin})
		}
	}
	out := []portable.MixedServiceCoordinate{}
	for _, pin := range pins {
		out = append(out, portable.MixedServiceCoordinate{Role: pin.role, ServiceRef: stringValue(pin.doc, "service_ref"), Version: stringValue(pin.doc, keyVersion), Digest: stringValue(pin.doc, "digest")})
	}
	return out
}
func (r *Runner) mixedConfigurationDigest(configuration MixedConfiguration, declaration binding.MixedBackendExecutionBindingV1) (string, error) {
	components, err := r.mixedComponents(configuration)
	if err != nil {
		return "", err
	}
	services := []any{}
	for _, pin := range mixedServiceCoordinates(declaration) {
		implementation := ""
		for _, installation := range configuration.Installation.Backends {
			service := installation.Services[pin.ServiceRef]
			switch {
			case service.Bridge != nil:
				implementation = fmt.Sprintf("%T", service.Bridge)
			case service.Coordinator != nil:
				implementation = fmt.Sprintf("%T", service.Coordinator)
			case service.Reader != nil:
				implementation = fmt.Sprintf("%T", service.Reader)
			}
		}
		services = append(services, map[string]any{"coordinate": document(pin), keyImplementation: implementation})
	}
	return commitment(map[string]any{keyRuntime: runtimeImplementation, keyVersion: r.version, "profile": json.RawMessage(configuration.Installation.Profile.JSON()), "plan": []string{stringValue(document(configuration.Installation.Plan), "plan_id"), configuration.Installation.PlanEntryID}, "binding": document(declaration), "components": mixedComponentDocuments(components), "services": services, "supervision": document(configuration.Runtime.Supervision)})
}

func mixedComponentDocuments(components []portable.MixedComponentCoordinate) []any {
	rows := make([]any, 0, len(components))
	for _, component := range components {
		rows = append(rows, document(component))
	}
	return rows
}

func mixedReportEvidence(reports []map[string]any) ([]portable.MixedEvidenceRecord, error) {
	var out []portable.MixedEvidenceRecord
	for _, report := range reports {
		stage := mapValue(report, "stage")
		digest, hashErr := commitment(report)
		if hashErr != nil {
			return nil, hashErr
		}
		status := stringValue(stage, "status")
		if status == "" {
			status = stringValue(stage, "comparison")
		}
		refs := []string{}
		for _, key := range []string{keyEvidenceRefs, "mapping_evidence_refs", "timing_evidence_refs"} {
			for _, ref := range stringsOf(listValue(stage, key)) {
				if !slices.Contains(refs, ref) {
					refs = append(refs, ref)
				}
			}
		}
		out = append(out, portable.MixedEvidenceRecord{Position: int(stringNumber(report["sequence"])), Kind: stringValue(stage, "stage"), ProducerRef: stringValue(mapValue(stage, "producer"), "service_ref"), Digest: digest, Status: optionalString(status), EvidenceRefs: refs})
	}
	return out, nil
}
