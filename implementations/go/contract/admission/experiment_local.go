package admission

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
	"github.com/OpenRAE/rae/implementations/go/base/digest"
	"github.com/OpenRAE/rae/implementations/go/contract/validation"
	"github.com/OpenRAE/rae/implementations/go/internal/base/timestamp"
)

func experimentCaptureRequirement(v any) error {
	for _, selector := range stringsOf(at(v, "field_selectors")) {
		if !canonicalPointer(selector) {
			return invalid()
		}
	}
	contract := stringAt(v, "output_contract")
	if err := fileSelectors(contract, stringsOf(at(v, "field_selectors"))); err != nil {
		return err
	}
	return mediaDeclaration(contract, stringsOf(at(v, "expected_media_types")))
}

// fileSelectors separates retention of a whole file from selection of
// structured content. A selector without an output contract selects nothing.
func fileSelectors(contract string, selectors []string) error {
	return require((contract != "" && contract != termWholeFileV1) == (len(selectors) > 0))
}

// captureSpecWindows requires one bounded window for each whole-file capture.
// Its single coverage record cannot prove more than one period.
func captureSpecWindows(spec any) error {
	windows := map[string]any{}
	for _, window := range array(at(spec, "capture_windows")) {
		windows[stringAt(window, "window_id")] = window
	}
	for _, requirement := range object(at(spec, "capture_requirements")) {
		if stringAt(requirement, "output_contract") != termWholeFileV1 {
			continue
		}
		refs := stringsOf(at(requirement, "window_refs"))
		if len(refs) != 1 {
			return invalid()
		}
		window := windows[refs[0]]
		kind := stringAt(window, "window_kind")
		if kind != kindRun && kind != kindTask && (at(window, "starts_at") == nil || at(window, "ends_at") == nil) {
			return invalid()
		}
	}
	return nil
}

func experimentAllocationControl(plan any) error {
	policy := at(plan, "allocation_policy")
	if policy == nil {
		return nil
	}
	controls := array(at(plan, "stochastic_controls"))
	index := slices.IndexFunc(controls, func(control any) bool {
		return stringAt(control, "control_id") == stringAt(policy, "stochastic_control_ref")
	})
	if index < 0 {
		return invalid()
	}
	control := controls[index]
	binding := at(control, "executable_binding")
	return require(stringAt(control, "role") == experimentTermRandomization &&
		stringAt(binding, "profile_ref", "ref_id") == termBlake3XofV1 &&
		stringAt(binding, "profile_ref", "ref_version") == "random-stream-profile/v1" &&
		stringAt(binding, "root_entropy", termKind) == "public-seed")
}

func (e *Validator) experimentLocalRules() map[string]definition {
	return map[string]definition{
		"capture-window-interval-valid":                  {check: captureInterval},
		"capture-requirement-key-matches-requirement-id": {check: captureKeys},
		"capture-media-type-provable":                    {check: captureMedia},
		"derived-measure-generated-at-valid":             {check: func(i validation.Invocation) error { return timestamps(i.Instance, "generated_at") }},
		"derived-measure-reported-value-present": {check: func(i validation.Invocation) error {
			return require((stringAt(i.Instance, "value_status") == termReported) == (at(i.Instance, "value") != nil))
		}},
		"evidence-record-captured-at-valid":   {check: func(i validation.Invocation) error { return timestamps(i.Instance, "captured_at") }},
		"evidence-record-raw-content-present": {check: evidenceContent},
		"metric-definition-key-matches-metric-id": {check: func(i validation.Invocation) error {
			return require(keyed(at(i.Instance, "metric_definitions"), "metric_id"))
		}},
		"participant-configuration-digest-valid":        {check: configurationDigest},
		"ended-at-not-before-started-at":                {check: runInterval},
		"task-archival-times-rfc3339-valid":             {check: func(i validation.Invocation) error { return artifactTimes(at(i.Instance, "artifact_refs")) }},
		"apparatus-archival-times-rfc3339-valid":        {check: apparatusTimes},
		"run-archival-times-rfc3339-valid":              {check: runTimes},
		"study-archival-times-rfc3339-valid":            {check: studyTimes},
		"trial-replacement-policy-explicit-and-bounded": {check: replacementPolicy},
		"analysis-plan-substantive-methods-required": {check: func(i validation.Invocation) error {
			return require(set(at(i.Instance, "metrics"))[stringAt(i.Instance, "primary_metric")])
		}},
		"realized-form-disclosure-substantive": {check: realizedDisclosure},
		"run-traceability-refs-unique":         {check: traceabilityRefs},
	}
}

func timestamps(v any, fields ...string) error {
	for _, field := range fields {
		if value := at(v, field); value != nil {
			if _, err := timestamp.ParseRFC3339(codeContractTime, text(value)); err != nil {
				return invalid()
			}
		}
	}
	return nil
}
func artifactTimes(v any) error {
	for _, artifact := range array(v) {
		if err := timestamps(artifact, "created_at"); err != nil {
			return err
		}
	}
	return nil
}
func interval(v any, start, end string) error {
	left, right := at(v, start), at(v, end)
	if left == nil || right == nil {
		return nil
	}
	a, err := timestamp.ParseRFC3339(codeContractTime, text(left))
	if err != nil {
		return invalid()
	}
	b, err := timestamp.ParseRFC3339(codeContractTime, text(right))
	if err != nil {
		return invalid()
	}
	return require(!b.Instant().Before(a.Instant()))
}
func captureInterval(i validation.Invocation) error {
	return interval(i.Instance, "starts_at", "ends_at")
}
func runInterval(i validation.Invocation) error {
	if err := timestamps(i.Instance, "started_at", "ended_at"); err != nil {
		return err
	}
	return interval(i.Instance, "started_at", "ended_at")
}
func apparatusTimes(i validation.Invocation) error {
	if err := timestamps(i.Instance, "declared_at"); err != nil {
		return err
	}
	return artifactTimes(at(i.Instance, "observed_setup_evidence"))
}
func runTimes(i validation.Invocation) error {
	if err := timestamps(i.Instance, "started_at", "ended_at"); err != nil {
		return err
	}
	if err := timestamps(at(i.Instance, "invalidation"), "invalidated_at"); err != nil {
		return err
	}
	return artifactTimes(at(i.Instance, "evidence_artifacts"))
}
func studyTimes(i validation.Invocation) error {
	if err := artifactTimes(at(i.Instance, "report_artifacts")); err != nil {
		return err
	}
	return artifactTimes(at(i.Instance, "export_artifacts"))
}
func captureKeys(i validation.Invocation) error {
	var ids []string
	for _, window := range array(at(i.Instance, "capture_windows")) {
		ids = append(ids, stringAt(window, "window_id"))
	}
	if !unique(ids) || !keyed(at(i.Instance, "capture_requirements"), "requirement_id") {
		return invalid()
	}
	windows := map[string]bool{}
	for _, id := range ids {
		windows[id] = true
	}
	for _, requirement := range object(at(i.Instance, "capture_requirements")) {
		if !subset(stringsOf(at(requirement, "window_refs")), windows) {
			return invalid()
		}
	}
	return nil
}
func captureMedia(i validation.Invocation) error {
	if requirements := object(at(i.Instance, "capture_requirements")); requirements != nil {
		for _, requirement := range requirements {
			if err := mediaDeclaration(stringAt(requirement, "output_contract"), stringsOf(at(requirement, "expected_media_types"))); err != nil {
				return err
			}
		}
		return nil
	}
	return mediaDeclaration(stringAt(i.Instance, "output_contract"), stringsOf(at(i.Instance, "expected_media_types")))
}
func mediaDeclaration(id string, media []string) error {
	if id == "" && len(media) == 0 {
		return nil
	}
	if id == termWholeFileV1 {
		return require(len(media) > 0 && !slices.ContainsFunc(media, func(item string) bool { return !concreteMediaType(item) }))
	}
	allowed := map[string]bool{"application/json": true}
	switch id {
	case "":
		allowed["application/jsonl"] = true
	case termExperimentEvidenceRecordV1:
	case termParticipantBehaviorHistoryEventStreamV1:
		allowed["application/jsonl"] = true
	default:
		return invalid()
	}
	return require(subset(media, allowed))
}

// concreteMediaType accepts one type and subtype without a wildcard or a parameter.
func concreteMediaType(media string) bool {
	const tokens = "abcdefghijklmnopqrstuvwxyz0123456789!#$&^_.+-"
	kind, subtype, found := strings.Cut(media, "/")
	return found && kind != "" && subtype != "" && strings.Trim(kind, tokens) == "" && strings.Trim(subtype, tokens) == ""
}
func evidenceContent(i validation.Invocation) error {
	raw := at(i.Instance, "raw_content")
	if at(raw, "artifact_ref") == nil && at(raw, "content_uri") == nil && at(raw, "payload_summary") == nil {
		return invalid()
	}
	if at(raw, "content_uri") != nil && at(raw, "content_checksum") == nil {
		return invalid()
	}
	redacted := stringAt(i.Instance, "redaction_state") != postureNone
	if redacted && at(raw, "loss_disclosure") == nil {
		return invalid()
	}
	return require(redacted == (at(i.Instance, "redaction_policy") != nil))
}
func replacementPolicy(i validation.Invocation) error {
	limit, ok := number(at(i.Instance, "max_replacements"))
	if !ok {
		return invalid()
	}
	triggers := stringsOf(at(i.Instance, "replace_on"))
	return require(unique(triggers) && (limit.Sign() > 0) == (len(triggers) > 0))
}
func realizedDisclosure(i validation.Invocation) error {
	if at(i.Instance, "realized_ref") == nil && at(i.Instance, "realized_value_summary") == nil {
		return invalid()
	}
	kind := stringAt(i.Instance, "realized_by_ref", fieldRefKind)
	switch stringAt(i.Instance, "basis") {
	case "processor-realized":
		if kind != kindProcessor {
			return invalid()
		}
	case termBackendRealized:
		if kind != kindBackend {
			return invalid()
		}
	}
	return require(uniqueReferences(at(i.Instance, fieldEvidenceRefs)))
}
func referenceKey(v any) string {
	return join(stringAt(v, fieldRefKind), stringAt(v, fieldRefID), stringAt(v, fieldRefVersion), strings.ToLower(stringAt(v, "ref_digest")), stringAt(v, "ref_path"), referenceSubject(v))
}
func referenceSubject(v any) string {
	if subject := at(v, "subject_ref"); subject != nil {
		return referenceKey(subject)
	}
	return ""
}
func uniqueReferences(v any) bool {
	keys := make([]string, 0, len(array(v)))
	for _, ref := range array(v) {
		keys = append(keys, referenceKey(ref))
	}
	return unique(keys)
}
func traceabilityRefs(i validation.Invocation) error {
	for _, field := range []string{"capture_spec_refs", "evidence_record_refs", "derived_measure_refs", "claim_refs"} {
		if !uniqueReferences(at(i.Instance, field)) {
			return invalid()
		}
	}
	return require(len(array(at(i.Instance, "claim_refs"))) == 0 || len(array(at(i.Instance, "derived_measure_refs"))) > 0)
}
func configurationDigest(i validation.Invocation) error {
	expected, err := expectedConfigurationDigest(i.Instance)
	if err != nil {
		return err
	}
	return require(stringAt(i.Instance, "configuration_digest") == expected)
}

// expectedConfigurationDigest digests the configuration without absent
// control-context selections.
func expectedConfigurationDigest(instance any) (string, error) {
	configuration := maps.Clone(object(at(instance, termConfiguration)))
	values := make([]any, 0, len(array(configuration["values"])))
	for _, raw := range array(configuration["values"]) {
		value := maps.Clone(object(raw))
		if value["control_context_selection"] == nil {
			delete(value, "control_context_selection")
		}
		values = append(values, value)
	}
	configuration["values"] = values
	data, err := json.Marshal(configuration)
	if err != nil {
		return "", invalid()
	}
	canonical, err := canonjson.JCS(data)
	if err != nil {
		return "", invalid()
	}
	return digest.SHA256(canonical), nil
}
