// Command crossingobserve checks native runtime observations. It reports
// witnessed facts and preservation failures without granting runtime realization.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/OpenRAE/rae/implementations/go/base/ingress"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

type intentWire struct {
	ParticipantAddress string `json:"participant_address"`
	EpisodeID          string `json:"episode_id"`
	AudienceScopeRef   string `json:"audience_scope_ref"`
	ControllerRef      string `json:"controller_ref"`
}
type auditEvent = provider.AuditEvent
type runtimeBinding struct {
	Participant string    `json:"participant"`
	Episode     string    `json:"episode"`
	Audience    string    `json:"audience"`
	Controller  string    `json:"controller"`
	Principal   string    `json:"principal"`
	Target      string    `json:"target"`
	PolicyCuts  [2]string `json:"policy_cuts"`
	RunScope    string    `json:"run_scope"`
}
type runtimeEvent struct {
	Label       string            `json:"label"`
	Coordinates map[string]string `json:"coordinates"`
	Facts       map[string]any    `json:"facts"`
	Ordinal     *int              `json:"ordinal"`
}
type crossingContext struct {
	Rows      [][]byte `json:"rows"`
	Subjects  [][]byte `json:"subjects"`
	Policies  [][]byte `json:"policies"`
	Evidence  []string `json:"evidence_refs"`
	Authority []string `json:"authority_refs"`
}

func (c crossingContext) CrossingOccurrences() [][]byte   { return c.Rows }
func (c crossingContext) CrossingSubjects() [][]byte      { return c.Subjects }
func (c crossingContext) CrossingPolicies() [][]byte      { return c.Policies }
func (c crossingContext) CrossingEvidenceRefs() []string  { return c.Evidence }
func (c crossingContext) CrossingAuthorityRefs() []string { return c.Authority }

type commitWire struct {
	Snapshot         json.RawMessage            `json:"snapshot"`
	Record           json.RawMessage            `json:"record"`
	Audit            []auditEvent               `json:"audit"`
	ExpectedSnapshot json.RawMessage            `json:"expected_snapshot"`
	ExpectedRecord   json.RawMessage            `json:"expected_record"`
	ExpectedAudit    auditEvent                 `json:"expected_audit"`
	ExpectedRevision int64                      `json:"expected_revision"`
	Revision         int64                      `json:"revision"`
	Records          map[string]json.RawMessage `json:"records"`
	AuditBefore      []auditEvent               `json:"audit_before"`
}
type observation struct {
	Binding         runtimeBinding             `json:"binding"`
	InputClass      string                     `json:"input_class"`
	Events          []runtimeEvent             `json:"events"`
	Intents         []intentWire               `json:"intents"`
	Before          json.RawMessage            `json:"before"`
	After           json.RawMessage            `json:"after"`
	RecordsBefore   map[string]json.RawMessage `json:"records_before"`
	RecordsAfter    map[string]json.RawMessage `json:"records_after"`
	Audit           []auditEvent               `json:"audit"`
	Commits         []commitWire               `json:"commits"`
	Context         crossingContext            `json:"context"`
	Result          json.RawMessage            `json:"result"`
	ErrorType       *string                    `json:"error_type"`
	BackendCalls    int                        `json:"backend_calls"`
	Cut             string                     `json:"cut"`
	Timed           bool                       `json:"timed"`
	EntryPoint      string                     `json:"entry_point"`
	FinalSink       bool                       `json:"final_sink"`
	Configuration   map[string]any             `json:"configuration"`
	BeforeRevision  int64                      `json:"before_revision"`
	AfterRevision   int64                      `json:"after_revision"`
	BeforePolicyCut *string                    `json:"before_policy_cut"`
	WitnessCount    int                        `json:"witness_count"`
	AuditBefore     []auditEvent               `json:"audit_before"`
}
type nativeReport struct {
	CarrierIssues []string       `json:"carrier_issues"`
	Binding       runtimeBinding `json:"runtime_binding"`
	InputClass    string         `json:"input_class"`
	Cut           string         `json:"cut"`
	Events        []runtimeEvent `json:"events"`
	Issues        []string       `json:"runtime_safety_issues"`
	Initial       map[string]any `json:"initial_state"`
	InitialIssues []string       `json:"initial_issues"`
	Timed         bool           `json:"timed"`
	EntryPoint    string         `json:"entry_point"`
	FinalSink     bool           `json:"final_sink_enforced"`
	Configuration map[string]any `json:"configuration"`
	Revisions     [2]int64       `json:"snapshot_revisions"`
	WitnessCount  int            `json:"witness_count"`
	BackendCalls  int            `json:"backend_calls"`
	ErrorType     *string        `json:"observed_error"`
	CrossingAdded int            `json:"crossing_rows_added"`
	RecordsAdded  int            `json:"operation_records_added"`
	Outcomes      []string       `json:"operation_outcomes"`
}

func main() {
	os.Exit(command(context.Background(), os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func command(ctx context.Context, args []string, input io.Reader, out, diagnostic io.Writer) int {
	if len(args) == 1 && args[0] == "record" {
		cases, err := recordedObservations(ctx)
		if err == nil {
			err = json.NewEncoder(out).Encode(cases)
		}
		if err != nil {
			_, _ = fmt.Fprintln(diagnostic, "crossingobserve: native recording failed")
			return 1
		}
		return 0
	}
	if len(args) != 0 {
		_, _ = fmt.Fprintln(diagnostic, "crossingobserve: invalid operation")
		return 2
	}
	return run(ctx, input, out, diagnostic)
}
func run(ctx context.Context, input io.Reader, out, diagnostic io.Writer) int {
	raw, err := io.ReadAll(io.LimitReader(input, (64<<20)+1))
	if err != nil {
		_, _ = fmt.Fprintln(diagnostic, "crossingobserve: input unavailable")
		return 2
	}
	value, err := ingress.Parse(raw, ingress.Limits{MaxBytes: 64 << 20, MaxDepth: 32}, ingress.Object)
	if err != nil || checkObservationShape(value) != nil {
		_, _ = fmt.Fprintln(diagnostic, "crossingobserve: invalid observations")
		return 2
	}
	var observations map[string]observation
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&observations); err != nil || len(observations) < 1 || len(observations) > 64 {
		_, _ = fmt.Fprintln(diagnostic, "crossingobserve: invalid observation inventory")
		return 2
	}
	reports := map[string]nativeReport{}
	for id, observation := range observations {
		report, observationErr := observe(ctx, observation)
		if observationErr != nil {
			_, _ = fmt.Fprintln(diagnostic, "crossingobserve: observation could not be checked")
			return 1
		}
		reports[id] = report
	}
	if err = json.NewEncoder(out).Encode(map[string]any{"version": 1, "cases": reports}); err != nil {
		return 1
	}
	return 0
}
