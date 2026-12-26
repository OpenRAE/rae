package processor

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const (
	authoredAssetItem = "control_context_assets.shared"
	authoredSlot      = "briefing"
)

type authoredReferenceContext struct {
	Scope      string              `json:"scope_ref"`
	Run        string              `json:"run_id"`
	Address    string              `json:"participant_address"`
	Episode    string              `json:"episode_id"`
	Generation json.Number         `json:"episode_generation"`
	Audience   string              `json:"audience_scope_ref"`
	Cut        json.RawMessage     `json:"record_cut"`
	Assets     []json.RawMessage   `json:"assets"`
	Lifecycle  [][4]string         `json:"lifecycle"`
	Roles      map[string][]string `json:"roles"`
	Selections []json.RawMessage   `json:"selections"`
	Views      []json.RawMessage   `json:"views"`
}

type authoredReferenceCase struct {
	Name            string                                    `json:"name"`
	Source          string                                    `json:"source"`
	Snapshot        binding.RuntimeSnapshotV1                 `json:"snapshot"`
	Implementation  json.RawMessage                           `json:"implementation"`
	Record          json.RawMessage                           `json:"record"`
	Context         authoredReferenceContext                  `json:"context"`
	Surface         json.RawMessage                           `json:"surface"`
	Delivery        json.RawMessage                           `json:"delivery"`
	Delivered       json.RawMessage                           `json:"delivered"`
	DeliveredRecord json.RawMessage                           `json:"delivered_record"`
	Configuration   *binding.ParticipantConfigurationResultV1 `json:"configuration"`
	Relation        map[string]string                         `json:"relation"`
}

type authoredReferences struct {
	Cases      []authoredReferenceCase `json:"cases"`
	Configured authoredReferenceCase   `json:"configured"`
}

func loadAuthoredReferences(t *testing.T) authoredReferences {
	t.Helper()
	file, err := os.Open("testdata/authored-exposure-reference.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	var references authoredReferences
	if err := json.NewDecoder(reader).Decode(&references); err != nil {
		t.Fatal(err)
	}
	return references
}

func authoredReference(t *testing.T, name string) authoredReferenceCase {
	t.Helper()
	for _, row := range loadAuthoredReferences(t).Cases {
		if row.Name == name {
			return row
		}
	}
	t.Fatalf("no reference case %q", name)
	return authoredReferenceCase{}
}

// authoredHost supplies the same trusted facts as the reference host.
type authoredHost struct {
	facts    authoredReferenceContext
	allow    func(admission.ControlAuthorityRequest) bool
	precedes func(earlier, later json.RawMessage) bool
}

func (h authoredHost) ControlSnapshot() admission.ControlSnapshot {
	f := h.facts
	lifecycle := map[[3]string]string{}
	for _, row := range f.Lifecycle {
		lifecycle[[3]string(row[:3])] = row[3]
	}
	return admission.ControlSnapshot{ScopeRef: f.Scope, RunID: f.Run, ParticipantAddress: f.Address, EpisodeID: f.Episode,
		AudienceScopeRef: f.Audience, EpisodeGeneration: f.Generation, RecordCut: f.Cut, Lifecycle: lifecycle, Roles: f.Roles}
}
func (h authoredHost) ControlAssets() [][]byte     { return authoredRows(h.facts.Assets) }
func (h authoredHost) ControlSelections() [][]byte { return authoredRows(h.facts.Selections) }
func (h authoredHost) ControlSurfaces() [][]byte   { return nil }
func (h authoredHost) ControlViews() [][]byte      { return authoredRows(h.facts.Views) }
func (h authoredHost) AuthorizeControl(request admission.ControlAuthorityRequest) (bool, error) {
	return h.allow == nil || h.allow(request), nil
}
func (h authoredHost) ControlCutPrecedes(earlier, later json.RawMessage) (bool, error) {
	return h.precedes != nil && h.precedes(earlier, later), nil
}

func authoredRows(rows []json.RawMessage) [][]byte {
	out := make([][]byte, len(rows))
	for i, row := range rows {
		out[i] = row
	}
	return out
}

type authoredResolver struct {
	decisionFixtureAuthority

	exposure AuthoredExposure
	failure  error
}

func (r authoredResolver) ResolveAuthoredExposure(context.Context, DecisionExposureScope) (AuthoredExposure, error) {
	return r.exposure, r.failure
}

type authoredDelivery struct {
	delivery DecisionDelivery
	failure  error
}

func (d authoredDelivery) ResolveDecisionDelivery(context.Context, string) (DecisionDelivery, error) {
	return d.delivery, d.failure
}

type authoredProjectionCase struct {
	reference authoredReferenceCase
	owner     *admission.Validator
	model     RuntimeModel
	request   binding.ParticipantDecisionSurfaceV2
	resolver  authoredResolver
}

//nolint:ireturn // The projection operations accept the opaque compiled handle.
func authoredModel(t *testing.T, source string) RuntimeModel {
	t.Helper()
	scenario, err := sdl.Parse([]byte(source), sdl.DefaultParseOptions())
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := Compile(scenario, nil)
	if err != nil {
		t.Fatal(err)
	}
	return compiled.Model()
}

func authoredDecisionSurface(t *testing.T, raw json.RawMessage) binding.ParticipantDecisionSurfaceV2 {
	t.Helper()
	var surface binding.ParticipantDecisionSurfaceV2
	if err := json.Unmarshal(raw, &surface); err != nil {
		t.Fatal(err)
	}
	return surface
}

func newAuthoredProjection(t *testing.T, name string) authoredProjectionCase {
	t.Helper()
	reference := authoredReference(t, name)
	owner, err := processorAdmissionOwner()
	if err != nil {
		t.Fatal(err)
	}
	implementation, err := decisionObject(reference.Implementation)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := admission.AdmitFragment(owner, admission.ParticipantImplementationSelection, implementation, participantRelationLimits())
	if err != nil {
		t.Fatal(err)
	}
	surface, err := decisionObject(reference.Surface)
	if err != nil {
		t.Fatal(err)
	}
	var exposed []map[string]any
	if err := participantDecode(rawJSON(decisionChild(surface, "assurance")["exposure_bindings"]), &exposed); err != nil {
		t.Fatal(err)
	}
	items := map[string]json.RawMessage{}
	for _, row := range exposed {
		items[decisionText(row, "item_ref")] = rawJSON(row)
	}
	resolver := authoredResolver{implementation: selected, items: items,
		exposure: AuthoredExposure{Records: map[string]json.RawMessage{authoredSlot: reference.Record}, Context: authoredHost{facts: reference.Context}}}
	return authoredProjectionCase{reference, owner, authoredModel(t, reference.Source), authoredDecisionSurface(t, reference.Surface), resolver}
}

func (c authoredProjectionCase) project(t *testing.T) (binding.ParticipantDecisionSurfaceV2, error) {
	t.Helper()
	return ProjectParticipantDecisionSurfaceV2(t.Context(), c.owner, c.model, c.reference.Snapshot, c.request, c.resolver)
}

func (c authoredProjectionCase) deliver(t *testing.T, delivery DecisionDelivery) (binding.ParticipantDecisionSurfaceV2, error) {
	t.Helper()
	occurrence, err := decisionObject(c.reference.Delivery)
	if err != nil {
		t.Fatal(err)
	}
	return DeliverParticipantDecisionSurfaceV2(t.Context(), c.owner, c.model, c.request, decisionText(occurrence, "delivery_ref"), authoredDelivery{delivery: delivery})
}

func (c authoredProjectionCase) delivery() DecisionDelivery {
	return DecisionDelivery{Occurrence: c.reference.Delivery, Relation: map[string]string{authoredAssetItem: "observable"},
		Exposure: AuthoredExposure{Records: map[string]json.RawMessage{authoredSlot: c.reference.DeliveredRecord},
			Context: authoredHost{facts: c.reference.Context, precedes: func(json.RawMessage, json.RawMessage) bool { return true }}}}
}

func authoredEdit(t *testing.T, raw json.RawMessage, values map[string]any) json.RawMessage {
	t.Helper()
	document, err := decisionObject(raw)
	if err != nil {
		t.Fatal(err)
	}
	maps.Copy(document, values)
	return rawJSON(document)
}

func requireAuthoredSurface(t *testing.T, got binding.ParticipantDecisionSurfaceV2, want json.RawMessage) {
	t.Helper()
	actual, err := decisionObject(rawJSON(got))
	if err != nil {
		t.Fatal(err)
	}
	expected, err := decisionObject(want)
	if err != nil {
		t.Fatal(err)
	}
	if !sameDecisionObject(expected, actual) {
		t.Fatalf("surface differs from the reference: %s", rawJSON(actual))
	}
}

func TestAuthoredExposureProjectsAndDeliversWithExactProvenance(t *testing.T) {
	for _, name := range []string{"direct", "reusable", "later", "reusable-later"} {
		t.Run(name, func(t *testing.T) {
			c := newAuthoredProjection(t, name)
			surface, err := c.project(t)
			if err != nil {
				t.Fatal(err)
			}
			requireAuthoredSurface(t, surface, c.reference.Surface)
			c.request = surface
			delivered, err := c.deliver(t, c.delivery())
			if err != nil {
				t.Fatal(err)
			}
			requireAuthoredSurface(t, delivered, c.reference.Delivered)
			view, _ := delivered.ParticipantView.Value()
			for _, private := range []string{"authorization_record_ref", "provenance_refs", "derivation_anchor"} {
				if strings.Contains(string(rawJSON(view)), private) {
					t.Fatalf("participant view carries %s", private)
				}
			}
		})
	}
}

func TestAuthoredExposureProjectionFailsClosedAtTheJoin(t *testing.T) {
	record := func(t *testing.T, c *authoredProjectionCase, values map[string]any) {
		t.Helper()
		c.resolver.exposure.Records = map[string]json.RawMessage{authoredSlot: authoredEdit(t, c.reference.Record, values)}
	}
	for name, defect := range map[string]func(*testing.T, *authoredProjectionCase){
		"withheld": func(t *testing.T, c *authoredProjectionCase) {
			t.Helper()
			c.model = authoredModel(t, authoredReference(t, "withheld").Source)
		},
		"hidden": func(t *testing.T, c *authoredProjectionCase) {
			t.Helper()
			c.model = authoredModel(t, authoredReference(t, "hidden").Source)
		},
		"no-record": func(_ *testing.T, c *authoredProjectionCase) { c.resolver.exposure.Records = nil },
		"unknown-slot": func(_ *testing.T, c *authoredProjectionCase) {
			c.resolver.exposure.Records = map[string]json.RawMessage{"unknown": c.reference.Record}
		},
		"item-covered-twice": func(_ *testing.T, c *authoredProjectionCase) {
			c.resolver.exposure.Records["other"] = c.reference.Record
		},
		"stale-pin": func(t *testing.T, c *authoredProjectionCase) {
			t.Helper()
			record(t, c, map[string]any{"asset_ref": map[string]any{"asset_id": "privacy-instruction", "asset_version": "two", "asset_digest": "sha256:" + strings.Repeat("0", 64)}})
		},
		"wrong-episode": func(t *testing.T, c *authoredProjectionCase) {
			t.Helper()
			record(t, c, map[string]any{"episode_id": "other"})
		},
		"wrong-participant": func(t *testing.T, c *authoredProjectionCase) {
			t.Helper()
			record(t, c, map[string]any{"participant_address": "other"})
		},
		"delivered-record": func(_ *testing.T, c *authoredProjectionCase) {
			c.resolver.exposure.Records[authoredSlot] = c.reference.DeliveredRecord
		},
		"denied": func(_ *testing.T, c *authoredProjectionCase) {
			c.resolver.exposure.Context = authoredHost{facts: c.reference.Context, allow: func(admission.ControlAuthorityRequest) bool { return false }}
		},
		"stale-cut": func(t *testing.T, c *authoredProjectionCase) {
			t.Helper()
			facts := c.reference.Context
			facts.Cut = authoredEdit(t, facts.Cut, map[string]any{"cut_ref": "cuts.other"})
			c.resolver.exposure.Context = authoredHost{facts: facts}
		},
		"role-revoked": func(_ *testing.T, c *authoredProjectionCase) {
			facts := c.reference.Context
			facts.Roles = nil
			c.resolver.exposure.Context = authoredHost{facts: facts}
		},
		"no-context":       func(_ *testing.T, c *authoredProjectionCase) { c.resolver.exposure.Context = nil },
		"resolver-failure": func(_ *testing.T, c *authoredProjectionCase) { c.resolver.failure = errors.New("host failure") },
		"stale-policy":     func(_ *testing.T, c *authoredProjectionCase) { c.resolver.foreignCut = true },
		"assurance-source": func(t *testing.T, c *authoredProjectionCase) {
			t.Helper()
			c.resolver.items[authoredAssetItem] = authoredEdit(t, c.resolver.items[authoredAssetItem], map[string]any{"source_ref": "assurance.private"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newAuthoredProjection(t, "direct")
			defect(t, &c)
			if _, err := c.project(t); err == nil {
				t.Fatal("projected an asset without current disclosure authority")
			}
		})
	}
}

func TestAuthoredExposureRequiresTheAuthoredResolver(t *testing.T) {
	c := newAuthoredProjection(t, "direct")
	if _, err := ProjectParticipantDecisionSurfaceV2(t.Context(), c.owner, c.model, c.reference.Snapshot, c.request, c.resolver.decisionFixtureAuthority); err == nil {
		t.Fatal("projected a declared asset without its disclosure record")
	}
}

func TestAuthoredExposureRefusesAnUnknownDeclaredAsset(t *testing.T) {
	const unknown = "control_context_assets.unknown"
	c := newAuthoredProjection(t, "direct")
	native, err := nativeRuntimeModel(c.model)
	if err != nil {
		t.Fatal(err)
	}
	native.participants.boundaries[decisionFixtureBoundary].ViewRelationTimeline[0].ViewRelation[unknown] = "observable"
	c.request = authoredDecisionSurface(t, json.RawMessage(strings.ReplaceAll(string(c.reference.Surface), authoredAssetItem, unknown)))
	c.resolver.items[unknown] = authoredEdit(t, json.RawMessage(strings.ReplaceAll(string(c.resolver.items[authoredAssetItem]), authoredAssetItem, unknown)), map[string]any{"source_ref": unknown})
	implementation, err := decisionObject(json.RawMessage(strings.ReplaceAll(string(c.reference.Implementation), authoredAssetItem, unknown)))
	if err != nil {
		t.Fatal(err)
	}
	c.resolver.implementation, err = admission.AdmitFragment(c.owner, admission.ParticipantImplementationSelection, implementation, participantRelationLimits())
	if err != nil {
		t.Fatal(err)
	}
	projection, err := prepareDecisionProjection(c.reference.Snapshot, c.request, true)
	if err != nil {
		t.Fatal(err)
	}
	authority, err := projection.authority(native, c.reference.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := projection.project(t.Context(), authority, c.resolver.decisionFixtureAuthority); err != nil {
		t.Fatalf("the ordinary projection rules refused the item first: %v", err)
	}
	if _, err := ProjectParticipantDecisionSurfaceV2(t.Context(), c.owner, c.model, c.reference.Snapshot, c.request, c.resolver.decisionFixtureAuthority); err == nil {
		t.Fatal("an unknown declared asset passed as ordinary context")
	}
}

func TestAuthoredExposureErrorsCarryNoRecordValue(t *testing.T) {
	c := newAuthoredProjection(t, "direct")
	c.resolver.exposure.Records = map[string]json.RawMessage{authoredSlot: authoredEdit(t, c.reference.Record, map[string]any{"disposition": "private-sentinel"})}
	_, err := c.project(t)
	if err == nil || strings.Contains(err.Error(), "private-sentinel") {
		t.Fatalf("malformed record error: %v", err)
	}
}

func TestAuthoredDeliveryRechecksCurrentAuthority(t *testing.T) {
	c := newAuthoredProjection(t, "direct")
	for name, defect := range map[string]func(*DecisionDelivery){
		"denied": func(d *DecisionDelivery) {
			d.Exposure.Context = authoredHost{facts: c.reference.Context, allow: func(admission.ControlAuthorityRequest) bool { return false }}
		},
		"no-record":        func(d *DecisionDelivery) { d.Exposure = AuthoredExposure{} },
		"disclosed-record": func(d *DecisionDelivery) { d.Exposure.Records[authoredSlot] = c.reference.Record },
		"hidden":           func(d *DecisionDelivery) { d.Relation = nil },
		"other-delivery": func(d *DecisionDelivery) {
			d.Occurrence = authoredEdit(t, d.Occurrence, map[string]any{"delivery_ref": "deliveries.other"})
		},
		"no-delivery": func(d *DecisionDelivery) { d.Occurrence = nil },
		"other-surface": func(d *DecisionDelivery) {
			d.Occurrence = authoredEdit(t, d.Occurrence, map[string]any{"surface_id": "surfaces.other"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			delivery := c.delivery()
			defect(&delivery)
			if _, err := c.deliver(t, delivery); err == nil {
				t.Fatal("delivered an asset without current authority")
			}
		})
	}
	t.Run("already-delivered", func(t *testing.T) {
		repeated := c
		repeated.request = authoredDecisionSurface(t, c.reference.Delivered)
		if _, err := repeated.deliver(t, c.delivery()); err == nil {
			t.Fatal("delivered a surface twice")
		}
	})
}

func TestAuthoredDeliveryUsesThePolicyAtTheDeliveryCut(t *testing.T) {
	c := newAuthoredProjection(t, "direct")
	facts := c.reference.Context
	selection := facts.Cut
	later := authoredEdit(t, selection, map[string]any{"cut_ref": "cuts.9"})
	facts.Cut = later
	first := facts.Lifecycle[0]
	facts.Lifecycle = append(slices.Clone(facts.Lifecycle), [4]string{first[0], first[1], "cuts.9", "active"})
	same := func(left, right json.RawMessage) bool {
		a, aErr := decisionObject(left)
		b, bErr := decisionObject(right)
		return aErr == nil && bErr == nil && sameDecisionObject(a, b)
	}
	for _, revoked := range []bool{false, true} {
		delivery := c.delivery()
		delivery.Occurrence = authoredEdit(t, delivery.Occurrence, map[string]any{"delivery_cut_ref": "cuts.9"})
		var cut any
		if err := json.Unmarshal(later, &cut); err != nil {
			t.Fatal(err)
		}
		delivery.Exposure.Records[authoredSlot] = authoredEdit(t, c.reference.DeliveredRecord, map[string]any{"record_cut": cut})
		delivery.Exposure.Context = authoredHost{facts: facts,
			precedes: func(a, b json.RawMessage) bool { return same(a, selection) && same(b, later) },
			allow: func(request admission.ControlAuthorityRequest) bool {
				return !revoked || !same(request.StateCut, later) || request.Operation != "disclose" && request.Operation != "deliver"
			}}
		if _, err := c.deliver(t, delivery); (err != nil) != revoked {
			t.Fatalf("revoked=%t: %v", revoked, err)
		}
	}
}

func TestAuthoredExposureUsesTheSealedTrialConfiguration(t *testing.T) {
	reference := loadAuthoredReferences(t).Configured
	c := authoredProjectionCase{reference: reference, model: authoredModel(t, reference.Source)}
	var err error
	if c.owner, err = processorAdmissionOwner(); err != nil {
		t.Fatal(err)
	}
	document, err := decisionObject(reference.Delivered)
	if err != nil {
		t.Fatal(err)
	}
	c.reference.Delivery = rawJSON(document["delivery"])
	document["surface_state"], document["delivery"] = "projected", nil
	c.request = authoredDecisionSurface(t, rawJSON(document))
	delivery := c.delivery()
	delivery.Relation, delivery.Exposure.Configuration = reference.Relation, reference.Configuration
	delivered, err := c.deliver(t, delivery)
	if err != nil {
		t.Fatal(err)
	}
	requireAuthoredSurface(t, delivered, reference.Delivered)

	raw := string(rawJSON(reference.Configuration))
	for name, changed := range map[string]string{
		"wrong participant": strings.Replace(raw, `"agents.red"`, `"agents.other"`, 1),
		"stale pin":         strings.Replace(raw, `"asset_version":"two"`, `"asset_version":"one"`, 1),
		"broken seal":       strings.Replace(raw, `"value":"safe"`, `"value":"open"`, 1),
	} {
		var configuration binding.ParticipantConfigurationResultV1
		if changed == raw || json.Unmarshal([]byte(changed), &configuration) != nil {
			t.Fatalf("%s: bad vector", name)
		}
		delivery.Exposure.Configuration = &configuration
		if _, err := c.deliver(t, delivery); err == nil {
			t.Fatalf("%s: configuration selection admitted", name)
		}
	}
	delivery.Exposure.Configuration = nil
	if _, err := c.deliver(t, delivery); err == nil {
		t.Fatal("a record without an authored or configured selection was admitted")
	}
}
