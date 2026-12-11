package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const auditState = "state"

const dispositionFailed = "failed"

const dispositionDeny = "deny"

const dispositionStale = "stale"

const dispositionUnsupported = "unsupported"

const dispositionUnresolved = "unresolved"

const dispositionWithhold = "withhold"

const dispositionPermit = "permit"

var (
	errInvalidAudit = fault.New(fault.InvalidInput, "runtime-store-audit-invalid", nil)
	auditIdentifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:@#-]{0,255}$`)
	diagnosticCode  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,255}$`)
)

func (s *ledger) AppendAudit(ctx context.Context, event provider.AuditEvent) error {
	return s.withState(ctx, func(rows cells, meta catalog) error {
		if err := appendAudit(ctx, rows, &meta, event); err != nil {
			return err
		}
		return writeCatalog(ctx, rows, meta)
	})
}
func (s *ledger) ReadAudit(ctx context.Context) ([]provider.AuditEvent, error) {
	out := make([]provider.AuditEvent, 0)
	err := s.withState(ctx, func(rows cells, meta catalog) error {
		return scanAudit(ctx, rows, meta, func(event provider.AuditEvent) { out = append(out, event) })
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func auditKey(sequence int64) cellKey { return cellKey{auditFamily, fmt.Sprintf("%020d", sequence)} }

func appendAudit(ctx context.Context, rows cells, meta *catalog, event provider.AuditEvent) error {
	if meta.AuditSequence == math.MaxInt64 {
		return provider.ErrConflict
	}
	if event.Target != meta.Target {
		return errScopeConflict
	}
	data, err := auditBytes(event)
	if err != nil {
		return err
	}
	key := auditKey(meta.AuditSequence + 1)
	if _, found, err := rows.get(ctx, key); err != nil {
		return err
	} else if found {
		return errCorruptStore
	}
	if err := putEncoded(ctx, rows, key, data); err != nil {
		return err
	}
	meta.AuditSequence++
	return nil
}

func scanAudit(ctx context.Context, rows cells, meta catalog, visit func(provider.AuditEvent)) error {
	var sequence int64
	err := rows.scan(ctx, auditFamily, func(id string, entry cell) error {
		sequence++
		if sequence <= 0 || id != auditKey(sequence).id || sequence > meta.AuditSequence {
			return errCorruptStore
		}
		var event provider.AuditEvent
		if err := decodeValue(entry, &event); err != nil {
			return err
		}
		if event.Target != meta.Target {
			return errCorruptStore
		}
		if _, err := auditBytes(event); err != nil {
			return errCorruptStore
		}
		visit(event)
		return nil
	})
	if err != nil {
		return err
	}
	if sequence != meta.AuditSequence {
		return errCorruptStore
	}
	return nil
}

func auditBytes(event provider.AuditEvent) ([]byte, error) {
	for _, text := range []string{event.Timestamp, event.Action, event.Identity, event.Target} {
		if text == "" || !safeAuditText(text) {
			return nil, errInvalidAudit
		}
	}
	if len(event.Details) > 16 || !safeAuditText(event.OperationID) || !safeAuditText(event.Reason) {
		return nil, errInvalidAudit
	}
	for key, value := range event.Details {
		if !auditKeyAllowed(event.Action, key) || !validAuditValue(key, value, event.Details) {
			return nil, errInvalidAudit
		}
	}
	details, err := json.Marshal(event.Details)
	if err != nil || len(details) > 4096 {
		return nil, errInvalidAudit
	}
	raw, err := json.Marshal(event)
	if err != nil {
		return nil, errInvalidAudit
	}
	return raw, nil
}

func safeAuditText(text string) bool {
	return utf8.ValidString(text) && utf8.RuneCountInString(text) <= 512 &&
		!strings.ContainsFunc(text, func(r rune) bool { return r < 32 || r == 127 })
}

func auditKeyAllowed(action, key string) bool {
	switch action {
	case "dispatch_participant_control_effects":
		return key == "participant_address"
	case "record_participant_control_realization":
		return controlAuditKey(key)
	case "record_participant_control":
		return key == "episode_id" || key == "kind" || key == "event_id" || crossingAuditKey(key)
	case "record_participant_crossing", "authorize_participant_action", "admit_participant_action",
		"admit_participant_tool_action", "dispatch_participant_tool_action":
		return crossingAuditKey(key)
	}
	switch {
	case strings.HasSuffix(action, "_terminal"):
		return key == auditState
	case strings.HasSuffix(action, "_admission"):
		return key == "diagnostic_codes" || key == "diagnostics_truncated"
	default:
		return key == "count"
	}
}

func crossingAuditKey(key string) bool {
	switch key {
	case "episode_id", "audience_scope_ref", "decision_id", "decision_cut_ref", "disposition", "flow_sink_decision_id",
		"flow_relation_document_id", "flow_relation_document_revision", "flow_final_disposition", "crossing_decision_id",
		"crossing_decision_cut_ref", "crossing_disposition":
		return true
	default:
		return controlAuditKey(key)
	}
}
func controlAuditKey(key string) bool {
	return key == "control_evaluation_id" || key == "control_selection_id" || key == "control_disposition"
}

func validAuditValue(key string, value any, details map[string]any) bool {
	switch key {
	case "count":
		return validAuditCount(value)
	case "diagnostics_truncated":
		_, ok := value.(bool)
		return ok
	case "diagnostic_codes":
		return validAuditCodes(value)
	}
	text, ok := value.(string)
	if !ok {
		return false
	}
	return validAuditEnumOrIdentifier(key, text, details)
}

func validAuditEnumOrIdentifier(key, text string, details map[string]any) bool {
	switch key {
	case "participant_address":
		return address.Valid(text)
	case auditState:
		return slices.Contains([]string{"accepted", "running", "succeeded", dispositionFailed, "cancelled", "indeterminate"}, text)
	case "kind":
		return slices.Contains([]string{"proposal", "approval", "denial", "external-direction", "intervention", "handoff", "override", "cancellation"}, text)
	case "disposition", "crossing_disposition":
		return slices.Contains([]string{dispositionPermit, dispositionDeny, "transform", dispositionWithhold, dispositionUnsupported}, text)
	case "flow_final_disposition":
		return slices.Contains([]string{dispositionPermit, dispositionDeny, dispositionUnsupported, dispositionStale, dispositionUnresolved}, text)
	case "control_disposition":
		return slices.Contains([]string{"eligible", dispositionDeny, dispositionWithhold, dispositionUnsupported, dispositionStale, dispositionFailed, "weakened", "conflict", dispositionUnresolved}, text)
	case "flow_sink_decision_id", "flow_relation_document_id", "flow_relation_document_revision":
		disposition, _ := details["flow_final_disposition"].(string)
		return auditIdentifier.MatchString(text) || text == "" && slices.Contains([]string{dispositionDeny, dispositionUnsupported, dispositionStale, dispositionUnresolved}, disposition)
	case "control_evaluation_id", "control_selection_id":
		disposition, _ := details["control_disposition"].(string)
		return auditIdentifier.MatchString(text) || text == "" && slices.Contains([]string{dispositionDeny, dispositionWithhold, dispositionUnsupported, dispositionStale, dispositionFailed, "weakened", "conflict", dispositionUnresolved}, disposition)
	default:
		return auditIdentifier.MatchString(text)
	}
}

func validAuditCount(value any) bool {
	switch n := value.(type) {
	case int:
		return n >= 0
	case int64:
		return n >= 0
	case json.Number:
		count, err := n.Int64()
		return err == nil && count >= 0
	default:
		return false
	}
}

func validAuditCodes(value any) bool {
	switch codes := value.(type) {
	case []string:
		return len(codes) <= 32 && !slices.ContainsFunc(codes, func(code string) bool { return !diagnosticCode.MatchString(code) })
	case []any:
		return len(codes) <= 32 && !slices.ContainsFunc(codes, func(value any) bool {
			text, ok := value.(string)
			return !ok || !diagnosticCode.MatchString(text)
		})
	default:
		return false
	}
}

func exactAudit(ctx context.Context, rows cells, meta catalog, want provider.AuditEvent, unique bool) (bool, error) {
	input, err := auditBytes(want)
	if err != nil {
		return false, err
	}
	var matches, exact int
	err = scanAudit(ctx, rows, meta, func(event provider.AuditEvent) {
		if event.Action != want.Action || event.OperationID != want.OperationID {
			return
		}
		matches++
		data, _ := auditBytes(event)
		if bytes.Equal(data, input) {
			exact++
		}
	})
	return exact == 1 && (!unique || matches == 1), err
}
