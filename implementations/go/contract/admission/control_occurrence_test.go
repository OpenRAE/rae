package admission

import (
	"encoding/json"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/validation"
)

type controlOccurrenceTestContext struct {
	records      [][]byte
	declarations []ControlDeclaration
	targets      []ControlTarget
}

func (c controlOccurrenceTestContext) ControlOccurrences() [][]byte { return c.records }
func (c controlOccurrenceTestContext) ControlDeclarations() []ControlDeclaration {
	return c.declarations
}
func (c controlOccurrenceTestContext) ControlTargets() []ControlTarget { return c.targets }

func TestControlOccurrenceJoinsCompiledDeclarationAndTransformedSource(t *testing.T) {
	e := boundTestOwner(t)
	proposal := fixtureObject(t, "fixtures/participant-runtime/participant-control-occurrence-v1/valid/proposal.json")
	var declaration ControlDeclaration
	if err := json.Unmarshal(controlJSON(t, at(proposal, "occurrence")), &declaration); err != nil {
		t.Fatal(err)
	}
	declaration.ParticipantAddress, declaration.EpisodeID = stringAt(proposal, "participant_address"), stringAt(proposal, "episode_id")
	context := controlOccurrenceTestContext{records: [][]byte{controlJSON(t, proposal)}, declarations: []ControlDeclaration{declaration}}
	i := validation.Invocation{Instance: proposal, Context: context}
	if err := validateTestDocument(t, e, "participant-control-occurrence-v1", i.Instance, i.Context); err != nil {
		t.Fatal(err)
	}
	context.declarations[0].ControllerRef = "controller.foreign"
	if err := validateTestDocument(t, e, "participant-control-occurrence-v1", i.Instance, i.Context); err == nil {
		t.Error("accepted foreign declaration controller")
	}
	context.declarations[0] = declaration
	transformed := fixtureObject(t, "fixtures/participant-runtime/participant-control-occurrence-v1/valid/proposal.json")
	transformed["event_id"] = "control.transformed"
	transformed["provenance_refs"] = []any{at(proposal, "event_id"), "transform.sanitized"}
	occurrence := object(at(transformed, "occurrence"))
	occurrence["proposal_id"], occurrence["source_proposal_ref"], occurrence["source_proposal_revision"], occurrence["transformation_ref"] = "proposal.transformed", at(proposal, "occurrence", "proposal_id"), at(proposal, "occurrence", "proposal_revision"), "transform.sanitized"
	context.records = append(context.records, controlJSON(t, transformed))
	i.Instance, i.Context = transformed, context
	if err := validateTestDocument(t, e, "participant-control-occurrence-v1", i.Instance, i.Context); err != nil {
		t.Fatal(err)
	}
	transformed["object_marking_refs"] = []any{}
	context.records[1] = controlJSON(t, transformed)
	i.Context = context
	if err := validateTestDocument(t, e, "participant-control-occurrence-v1", i.Instance, i.Context); err == nil {
		t.Error("accepted transformed proposal without inherited markings")
	}
}

func TestControlResolutionValidatesRetainedLegacyAuthority(t *testing.T) {
	e := boundTestOwner(t)
	proposal := fixtureObject(t, "fixtures/participant-runtime/participant-control-occurrence-v1/valid/proposal.json")
	var declaration ControlDeclaration
	if err := json.Unmarshal(controlJSON(t, at(proposal, "occurrence")), &declaration); err != nil {
		t.Fatal(err)
	}
	declaration.ParticipantAddress, declaration.EpisodeID = stringAt(proposal, "participant_address"), stringAt(proposal, "episode_id")
	evaluation, context := controlResolutionFixture(t, e, "v1", "teaching-inject")
	context.controlOccurrenceTestContext = controlOccurrenceTestContext{
		records: [][]byte{controlJSON(t, proposal)}, declarations: []ControlDeclaration{declaration},
	}
	if err := validateTestDocument(t, e, "participant-control-evaluation-v1", evaluation, context); err != nil {
		t.Fatalf("valid retained control authority was refused: %v", err)
	}
	for _, row := range []struct {
		name string
		edit func(*controlOccurrenceTestContext)
	}{
		{"foreign controller", func(c *controlOccurrenceTestContext) { c.declarations[0].ControllerRef = "controller.foreign" }},
		{"ambiguous declaration", func(c *controlOccurrenceTestContext) {
			other := c.declarations[0]
			other.ControllerRef = "controller.foreign"
			c.declarations = append(c.declarations, other)
		}},
		{"unencodable revision", func(c *controlOccurrenceTestContext) { c.declarations[0].ExpectedStateRevision = json.Number("NaN") }},
		{"negative revision", func(c *controlOccurrenceTestContext) { c.declarations[0].ExpectedStateRevision = json.Number("-1") }},
		{"missing controller state", func(c *controlOccurrenceTestContext) { c.declarations[0].ControllerStateRef = "" }},
		{"too many declarations", func(c *controlOccurrenceTestContext) { c.declarations = make([]ControlDeclaration, 4097) }},
		{"too many targets", func(c *controlOccurrenceTestContext) { c.targets = make([]ControlTarget, 4097) }},
		{"unencodable target", func(c *controlOccurrenceTestContext) { c.targets = []ControlTarget{{Revision: json.Number("NaN")}} }},
		{"invalid target", func(c *controlOccurrenceTestContext) {
			c.targets = []ControlTarget{{Kind: "foreign-target", Revision: json.Number("1")}}
		}},
		{"malformed retained record", func(c *controlOccurrenceTestContext) { c.records = append(c.records, []byte(`{"event_id":`)) }},
		{"mixed version history", func(c *controlOccurrenceTestContext) {
			v2 := fixtureObject(t, "fixtures/participant-runtime/participant-control-occurrence-v2/valid/accepted-handoff.json")
			c.records = append(c.records, controlJSON(t, v2))
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			changed := *context
			changed.declarations = []ControlDeclaration{declaration}
			changed.controlOccurrenceTestContext.records = [][]byte{controlJSON(t, proposal)}
			row.edit(&changed.controlOccurrenceTestContext)
			if err := validateTestDocument(t, e, "participant-control-evaluation-v1", evaluation, &changed); err == nil {
				t.Fatal("evaluation accepted unverified retained control authority")
			}
		})
	}
}
