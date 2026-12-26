package processor

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	"github.com/OpenRAE/rae/implementations/go/sdl"
)

const (
	controlContextRecordV1       = "participant-control-context-record-v1"
	participantConfigurationV1   = "participant-configuration-result-v1"
	controlContextAssetPrefix    = "control_context_assets."
	controlContextAssetLayer     = "participant_control_context_asset"
	controlContextDispositionUse = "selected"
	controlContextWithheld       = "withheld"
	surfaceDelivered             = "delivered"
)

// AuthoredExposure holds host-owned disclosure or delivery records by compiled
// selection slot. Context resolves the current authority for each record.
type AuthoredExposure struct {
	Records       map[string]json.RawMessage
	Context       admission.ControlContextAgreementContext
	Configuration *binding.ParticipantConfigurationResultV1
}

// AuthoredExposureResolver supplies the records that disclose authored
// control-context assets. A resolver without this method discloses no asset.
type AuthoredExposureResolver interface {
	DecisionExposureResolver
	ResolveAuthoredExposure(ctx context.Context, scope DecisionExposureScope) (AuthoredExposure, error)
}

// DecisionDelivery is one delivery occurrence with the boundary relation and
// the authored exposure that are current at the delivery cut.
type DecisionDelivery struct {
	Occurrence json.RawMessage
	Relation   map[string]string
	Exposure   AuthoredExposure
}

// DecisionDeliveryResolver resolves a delivery occurrence from trusted runtime evidence.
type DecisionDeliveryResolver interface {
	ResolveDecisionDelivery(ctx context.Context, deliveryRef string) (DecisionDelivery, error)
}

// DeliverParticipantDecisionSurfaceV2 binds a delivery occurrence to a projected
// surface. It checks the current authority of each authored asset again.
func DeliverParticipantDecisionSurfaceV2(ctx context.Context, validator *admission.Validator, model RuntimeModel,
	surface binding.ParticipantDecisionSurfaceV2, deliveryRef string, resolver DecisionDeliveryResolver) (result binding.ParticipantDecisionSurfaceV2, err error) {
	defer func() {
		if recover() != nil {
			result, err = binding.ParticipantDecisionSurfaceV2{}, invalidDecisionSurface()
		}
	}()
	owned, err := nativeRuntimeModel(model)
	if err != nil || validator == nil || resolver == nil || deliveryRef == "" || ctx.Err() != nil {
		return result, invalidDecisionSurface()
	}
	document, err := decisionObject(rawJSON(surface))
	if err != nil || document["surface_state"] != "projected" || document["delivery"] != nil {
		return result, invalidDecisionSurface()
	}
	delivery, err := resolver.ResolveDecisionDelivery(ctx, deliveryRef)
	if err != nil || ctx.Err() != nil {
		return result, invalidDecisionSurface()
	}
	occurrence, err := decisionObject(delivery.Occurrence)
	if err != nil || occurrence["delivery_ref"] != deliveryRef {
		return result, invalidDecisionSurface()
	}
	document["surface_state"], document["delivery"] = surfaceDelivered, occurrence
	raw := rawJSON(document)
	if validator.CheckPortable(decisionSurfaceV2, raw, participantRelationLimits()) != nil {
		return result, invalidDecisionSurface()
	}
	if err := (authoredJoin{validator, owned, delivery.Relation, document, raw}).check(ctx, &delivery.Exposure); err != nil {
		return result, err
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return binding.ParticipantDecisionSurfaceV2{}, invalidDecisionSurface()
	}
	return result, nil
}

func checkAuthoredProjection(ctx context.Context, join authoredJoin, scope DecisionExposureScope, resolver DecisionExposureResolver) error {
	host, supplied := resolver.(AuthoredExposureResolver)
	if !supplied {
		return join.check(ctx, nil)
	}
	exposure, err := host.ResolveAuthoredExposure(ctx, scope)
	if err != nil || ctx.Err() != nil {
		return invalidDecisionSurface()
	}
	return join.check(ctx, &exposure)
}

// authoredJoin binds the author's selections to one admitted surface.
type authoredJoin struct {
	validator *admission.Validator
	model     *runtimeModel
	relation  map[string]string
	surface   map[string]any
	raw       []byte
}

// authoredRecordContext pins one authority snapshot and supplies this surface only.
type authoredRecordContext struct {
	admission.ControlContextAgreementContext

	snapshot admission.ControlSnapshot
	surface  []byte
}

func (c authoredRecordContext) ControlSnapshot() admission.ControlSnapshot { return c.snapshot }
func (c authoredRecordContext) ControlSurfaces() [][]byte                  { return [][]byte{slices.Clone(c.surface)} }

func (j authoredJoin) view() map[string]any { return decisionChild(j.surface, "participant_view") }

func (j authoredJoin) check(ctx context.Context, exposure *AuthoredExposure) error {
	participant, known := j.model.participants.behaviors[decisionText(j.view(), "participant_address")]
	if !known {
		return invalidDecisionSurface()
	}
	selections := map[string]controlContextSelection{}
	for _, selection := range participant.ControlContext {
		selections[selection.SlotID] = selection
	}
	covered := map[string]bool{}
	if exposure != nil {
		address := "agents." + participant.ParticipantName
		if err := j.configured(ctx, address, exposure.Configuration, selections); err != nil {
			return err
		}
		if err := j.records(exposure, address, selections, covered); err != nil {
			return err
		}
	}
	if !j.selectionsCovered(selections, covered) || !j.contextCovered(exposure, covered) {
		return invalidDecisionSurface()
	}
	return nil
}

// configured adds the selections of a sealed participant configuration.
func (j authoredJoin) configured(ctx context.Context, address string, configuration *binding.ParticipantConfigurationResultV1, selections map[string]controlContextSelection) error {
	if configuration == nil {
		return nil
	}
	raw := rawJSON(configuration)
	scenario, instantiated := j.model.view.Original.(sdl.InstantiatedScenario)
	if !instantiated || j.validator.CheckPortable(participantConfigurationV1, raw, participantRelationLimits()) != nil {
		return invalidDecisionSurface()
	}
	owner, err := sdl.ControlContextOwner{}.ForScenario(ctx, scenario)
	if err != nil {
		return invalidDecisionSurface()
	}
	var source configuredSelections
	if json.Unmarshal(raw, &source) != nil || source.Address != address {
		return invalidDecisionSurface()
	}
	for _, value := range source.Configuration.Values {
		selected := value.Selection
		if selected == nil {
			continue
		}
		var pin admissionPin
		if _, duplicate := selections[selected.SlotID]; duplicate || json.Unmarshal(selected.AssetRef, &pin) != nil {
			return invalidDecisionSurface()
		}
		reference := admission.ControlContextSelection{SlotID: selected.SlotID, DeclarationRef: selected.DeclarationRef,
			AssetRef: admission.ControlContextAssetReference{AssetID: pin.ID, AssetVersion: pin.Version, AssetDigest: pin.Digest}}
		if owner.ValidateControlContextReference(ctx, address, reference) != nil {
			return invalidDecisionSurface()
		}
		selections[selected.SlotID] = controlContextSelection{SlotID: selected.SlotID, ParticipantAddress: address, DeclarationAddress: selected.DeclarationRef,
			AssetRef: selected.AssetRef, Disposition: controlContextDispositionUse, OwnerAddress: source.ManifestRef}
	}
	return nil
}

type configuredSelections struct {
	Address       string `json:"participant_address"`
	ManifestRef   string `json:"manifest_ref"`
	Configuration struct {
		Values []struct {
			Selection *configuredSelection `json:"control_context_selection"`
		} `json:"values"`
	} `json:"configuration"`
}

type configuredSelection struct {
	SlotID         string          `json:"slot_id"`
	DeclarationRef string          `json:"declaration_ref"`
	AssetRef       json.RawMessage `json:"asset_ref"`
}

type admissionPin struct {
	ID      string `json:"asset_id"`
	Version string `json:"asset_version"`
	Digest  string `json:"asset_digest"`
}

func (j authoredJoin) records(exposure *AuthoredExposure, address string, selections map[string]controlContextSelection, covered map[string]bool) error {
	if len(exposure.Records) == 0 {
		return nil
	}
	if exposure.Context == nil || len(exposure.Records) > len(selections) {
		return invalidDecisionSurface()
	}
	trusted := authoredRecordContext{exposure.Context, exposure.Context.ControlSnapshot(), j.raw}
	if !j.currentCut(trusted.snapshot) {
		return invalidDecisionSurface()
	}
	for _, slot := range slices.Sorted(maps.Keys(exposure.Records)) {
		record, err := decisionObject(exposure.Records[slot])
		if err != nil || !j.recordSelected(record, selections[slot], address) {
			return invalidDecisionSurface()
		}
		item := decisionText(record, "item_ref")
		if covered[item] || !j.recordExposes(record, item) {
			return invalidDecisionSurface()
		}
		if _, err := j.validator.Validate(controlContextRecordV1, exposure.Records[slot], participantRelationLimits(), trusted); err != nil {
			return invalidDecisionSurface()
		}
		covered[item] = true
	}
	return nil
}

// currentCut requires the projection cut for a disclosure. A delivery record has a later cut.
func (j authoredJoin) currentCut(snapshot admission.ControlSnapshot) bool {
	if j.surface["surface_state"] == surfaceDelivered {
		return true
	}
	cut, err := decisionObject(snapshot.RecordCut)
	anchor := decisionChild(decisionChild(j.surface, "assurance"), "derivation_anchor")
	return err == nil && sameDecisionObject(cut, decisionChild(anchor, "state_cut"))
}

func (j authoredJoin) recordSelected(record map[string]any, selection controlContextSelection, address string) bool {
	pin, err := decisionObject(selection.AssetRef)
	return err == nil && selection.ParticipantAddress == address && selection.Disposition == controlContextDispositionUse &&
		sameDecisionObject(pin, decisionChild(record, "asset_ref")) && participantVisible(j.relation[selection.DeclarationAddress])
}

func (j authoredJoin) recordExposes(record map[string]any, item string) bool {
	expected := "disclosed"
	if j.surface["surface_state"] == surfaceDelivered {
		expected = surfaceDelivered
	}
	return record["disposition"] == expected && item != "" && slices.Contains(decisionStrings(j.view()["visible_context_refs"]), item)
}

// selectionsCovered requires a record for each item that carries a selected
// asset. A withheld asset must not occur in the surface.
func (j authoredJoin) selectionsCovered(selections map[string]controlContextSelection, covered map[string]bool) bool {
	bindings, _ := decisionChild(j.surface, "assurance")["exposure_bindings"].([]any)
	visible := decisionStrings(j.view()["visible_context_refs"])
	for _, selection := range selections {
		pin, err := decisionObject(selection.AssetRef)
		if err != nil {
			return false
		}
		var items []string
		if slices.Contains(visible, selection.DeclarationAddress) {
			items = append(items, selection.DeclarationAddress)
		}
		source := "urn:" + decisionText(pin, "asset_digest")
		for _, row := range bindings {
			if item, _ := row.(map[string]any); item["source_ref"] == source {
				items = append(items, decisionText(item, "item_ref"))
			}
		}
		if selection.Disposition == controlContextWithheld && len(items) > 0 {
			return false
		}
		if slices.ContainsFunc(items, func(item string) bool { return !covered[item] }) {
			return false
		}
	}
	return true
}

// contextCovered refuses an asset that has no selection, and a context view
// that has an asset as its source but no record.
func (j authoredJoin) contextCovered(exposure *AuthoredExposure, covered map[string]bool) bool {
	for _, ref := range decisionStrings(j.view()["visible_context_refs"]) {
		if strings.HasPrefix(ref, controlContextAssetPrefix) && !covered[ref] {
			return false
		}
	}
	if exposure == nil || exposure.Context == nil {
		return true
	}
	for _, raw := range exposure.Context.ControlViews() {
		view, err := decisionObject(raw)
		if err != nil {
			return false
		}
		if view["view_ref"] == j.view()["context_view_ref"] && !covered[decisionText(view, "payload_ref")] && assetSourced(view) {
			return false
		}
	}
	return true
}

func assetSourced(view map[string]any) bool {
	layers, _ := view["source_layers"].([]any)
	return slices.ContainsFunc(layers, func(row any) bool {
		layer, _ := row.(map[string]any)
		return layer["source_layer"] == controlContextAssetLayer
	})
}
