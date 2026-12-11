package control

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/base/clock"
	"github.com/OpenRAE/rae/implementations/go/base/fault"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
	runtimecontract "github.com/OpenRAE/rae/implementations/go/contract/runtime"
	"github.com/OpenRAE/rae/implementations/go/runtime/execution"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
)

const (
	snapshotRevisionPrefix = "runtime.snapshot.revision."
	statusViewContract     = "participant-status-view-v1"
	contextViewContract    = "participant-context-view-v1"
	historyViewContract    = "participant-history-view-v1"
)

// ParticipantViewScope binds a governed read to its audience and retry key.
type ParticipantViewScope struct {
	Audience       *ParticipantAudienceBinding
	Evidence       *CrossingEvidence
	IdempotencyKey string
}

// ParticipantContextRequest supplies the references used to derive a context view.
type ParticipantContextRequest struct {
	ViewRef, EpisodeID, DerivationBasisRef, PayloadRef string
	DerivedFromRefs                                    []string
}

// ParticipantDecisionSelection identifies one proposal from an exact delivered view.
type ParticipantDecisionSelection struct {
	SurfaceID, ParticipantViewDigest, DeliveryRef, ActionContractAddress, ArgumentShapeRef, ProposalRef string
	DecisionEpoch                                                                                       int64
	Arguments                                                                                           map[string]json.RawMessage
}

// ParticipantSelectionRequest binds a surface and proposal to an action submission.
type ParticipantSelectionRequest struct {
	Surface        binding.ParticipantDecisionSurfaceV2
	Selection      ParticipantDecisionSelection
	Action         runtimecontract.ParticipantActionRequest
	Evidence       *CrossingEvidence
	IdempotencyKey string
}

// ParticipantDecisionResolver resolves delivery, apparatus, and argument evidence.
type ParticipantDecisionResolver interface {
	ResolveParticipantSelection(ctx context.Context, surface binding.ParticipantDecisionSurfaceV2, selection ParticipantDecisionSelection, action runtimecontract.ParticipantActionRequest) (runtimecontract.ParticipantActionRequest, error)
}

// ParticipantService exposes participant views and exact-cut action selection.
type ParticipantService interface {
	ReadStatus(ctx context.Context, identity Identity, participant string, scope ParticipantViewScope) (*binding.ParticipantStatusViewV1, int64, error)
	ReadHistory(ctx context.Context, identity Identity, participant, episode string, scope ParticipantViewScope) (*binding.ParticipantHistoryViewV1, int64, error)
	ReadContext(ctx context.Context, identity Identity, participant string, request ParticipantContextRequest, scope ParticipantViewScope) (*binding.ParticipantContextViewV1, int64, error)
	AdmitSelection(ctx context.Context, identity Identity, request ParticipantSelectionRequest) (binding.OperationReceiptV1, error)
}

type participantService struct {
	owner    *runtimeOwner
	decision ParticipantDecisionResolver
}

// ParticipantServiceFor binds the trusted decision resolver at host composition.
// A service without a resolver still supports participant reads.
//
//nolint:ireturn // The approved runtime API exposes the participant service interface.
func ParticipantServiceFor(plane ControlPlane, resolver ParticipantDecisionResolver) (ParticipantService, error) {
	owner, ok := plane.(*runtimeOwner)
	if !ok || owner == nil {
		return nil, invalidCommand()
	}
	return &participantService{owner: owner, decision: resolver}, nil
}

func (s *participantService) ReadStatus(ctx context.Context, identity Identity, participant string,
	scope ParticipantViewScope) (*binding.ParticipantStatusViewV1, int64, error) {
	p := s.owner
	cut, err := p.participantReadCut(ctx, identity, participant, "get_participant_status_view", scope)
	if err != nil {
		return nil, 0, err
	}
	state, found := participantReadState(cut.Snapshot, participant)
	if !found {
		return nil, cut.Revision, nil
	}
	var episodeState map[string]any
	if state.present {
		episodeState, err = scopedProjectionRow(state.episode)
		if err != nil {
			return nil, 0, err
		}
	}
	refs, err := p.openParticipantOperations(ctx, cut.Revision, participant)
	if err != nil {
		return nil, 0, err
	}
	doc := p.baseParticipantView(participant, state.episodeID, "status", cut.Revision)
	doc["episode_state"], doc["open_operation_refs"] = episodeState, refs
	return readParticipantView[binding.ParticipantStatusViewV1](ctx, p, identity, cut, scope, doc,
		participantViewKind{contract: statusViewContract, interaction: "status-projection", episode: state.episodeID})
}

func (s *participantService) ReadHistory(ctx context.Context, identity Identity, participant, episode string,
	scope ParticipantViewScope) (*binding.ParticipantHistoryViewV1, int64, error) {
	p := s.owner
	cut, err := p.participantReadCut(ctx, identity, participant, "get_participant_history_view", scope)
	if err != nil {
		return nil, 0, err
	}
	if !validReference(episode) {
		return nil, 0, invalidCommand()
	}
	state, found := participantReadState(cut.Snapshot, participant)
	if !found || !participantEpisodeExists(cut.Snapshot, participant, episode, state.episodeID) {
		return nil, cut.Revision, nil
	}
	episodes, _ := cut.Snapshot.ParticipantEpisodeHistory.Value()
	behavior, _ := cut.Snapshot.ParticipantBehaviorHistory.Value()
	episodeRows, err := projectedHistory(episodes[participant], episode)
	if err != nil {
		return nil, 0, err
	}
	behaviorRows, err := projectedHistory(behavior[participant], episode)
	if err != nil {
		return nil, 0, err
	}
	doc := p.baseParticipantView(participant, episode, "history", cut.Revision)
	doc["episode_history"], doc["behavior_history"] = episodeRows, behaviorRows
	doc["completeness"], doc["completeness_basis"] = stateComplete, nil
	return readParticipantView[binding.ParticipantHistoryViewV1](ctx, p, identity, cut, scope, doc,
		participantViewKind{contract: historyViewContract, interaction: "history-projection", episode: episode})
}

func (s *participantService) ReadContext(ctx context.Context, identity Identity, participant string, request ParticipantContextRequest,
	scope ParticipantViewScope) (*binding.ParticipantContextViewV1, int64, error) {
	p := s.owner
	cut, err := p.participantReadCut(ctx, identity, participant, "get_participant_context_view", scope)
	if err != nil {
		return nil, 0, err
	}
	if !validContextViewRequest(request) {
		return nil, 0, invalidCommand()
	}
	state, found := participantReadState(cut.Snapshot, participant)
	if !found || request.EpisodeID != "" && !participantEpisodeExists(cut.Snapshot, participant, request.EpisodeID, state.episodeID) {
		return nil, cut.Revision, nil
	}
	doc := p.contextProjection(participant, cut.Revision, request)
	episode := request.EpisodeID
	if episode == "" {
		episode = state.episodeID
	}
	return readParticipantView[binding.ParticipantContextViewV1](ctx, p, identity, cut, scope, doc,
		participantViewKind{contract: contextViewContract, interaction: "decision-surface-projection", episode: episode,
			revisionPaths: participantRevisionPaths{observation: request.EpisodeID == "", sourceEvidence: len(request.DerivedFromRefs) == 0}})
}

func (p *runtimeOwner) participantReadCut(ctx context.Context, identity Identity, participant, action string,
	scope ParticipantViewScope) (provider.SnapshotState, error) {
	if err := p.authorize(ctx, identity, action); err != nil {
		return provider.SnapshotState{}, err
	}
	if !address.Valid(participant) {
		return provider.SnapshotState{}, invalidCommand()
	}
	scopes := identityScopes(identity)
	if !slices.Contains(scopes, operatorScope) && !slices.Contains(scopes, backendScope) && !slices.Contains(scopes, auditorScope) {
		return provider.SnapshotState{}, participantViewForbidden()
	}
	if componentPresent(p.crossing) {
		if _, err := viewAudienceWithEvidence(identity, participant, scope); err != nil {
			return provider.SnapshotState{}, err
		}
	} else if !hasParticipantScope(scopes, participant) {
		return provider.SnapshotState{}, participantViewForbidden()
	}
	return p.loadSnapshot(ctx)
}

type participantViewKind struct {
	contract, interaction, episode string
	revisionPaths                  participantRevisionPaths
}

func readParticipantView[T any](ctx context.Context, p *runtimeOwner, identity Identity, cut provider.SnapshotState,
	scope ParticipantViewScope, doc map[string]any, kind participantViewKind) (*T, int64, error) {
	raw, err := json.Marshal(doc)
	if err != nil || p.validator.CheckPortable(kind.contract, raw, snapshotLimits()) != nil {
		return nil, 0, fault.New(fault.EvidenceIntegrity, "runtime-participant-view-invalid", nil)
	}
	revision := cut.Revision
	if componentPresent(p.crossing) {
		raw, err = p.governParticipantView(ctx, identity, cut, scope, doc, kind, raw)
		if err != nil {
			return nil, 0, err
		}
		var source struct {
			Ref string `json:"source_snapshot_ref"`
		}
		if json.Unmarshal(raw, &source) != nil {
			return nil, 0, invalidCommand()
		}
		var valid bool
		revision, valid = participantSourceRevision(source.Ref)
		if !valid {
			return nil, 0, invalidCommand()
		}
	} else if scope.Evidence != nil {
		return nil, 0, fault.New(fault.Conflict, "runtime-crossing-resolver-required", nil)
	}
	var output T
	if json.Unmarshal(raw, &output) != nil {
		return nil, 0, invalidCommand()
	}
	return &output, revision, nil
}

func (p *runtimeOwner) governParticipantView(ctx context.Context, identity Identity, cut provider.SnapshotState, scope ParticipantViewScope,
	doc map[string]any, kind participantViewKind, raw []byte) ([]byte, error) {
	if err := p.authorize(ctx, identity, participantCrossingKind); err != nil {
		return nil, err
	}
	participant, _ := doc[keyParticipantAddress].(string)
	projection, _ := doc["visibility_projection_ref"].(string)
	viewID, _ := doc["view_id"].(string)
	if !validReference(kind.episode) || !validReference(projection) || !validReference(viewID) {
		return nil, invalidCommand()
	}
	evidence, err := p.participantViewEvidence(ctx, identity, cut, scope, participant, projection, kind)
	if err != nil {
		return nil, err
	}
	kind.revisionPaths.contentAddressed = true
	subject, err := crossingSubjectWithRevisions(p, kind.contract, viewID, participant, kind.episode, doc, kind.revisionPaths)
	if err != nil {
		return nil, err
	}
	intent, err := projectionIntent(cut.Snapshot, participant, kind.episode, projection, subject, evidence)
	if err != nil {
		return nil, err
	}
	intent.InteractionKind = kind.interaction
	claim, err := p.projectionClaim(identity, intent, scope.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	candidate, err := p.projectionCandidate(claim, cut, participant)
	if err != nil {
		return nil, err
	}
	retained, _, err := p.deliverCrossingProjection(ctx, identity, cut, intent, candidate,
		participantProjection{Contract: kind.contract, Payload: raw, revisionPaths: kind.revisionPaths}, nil)
	return retained, err
}

func (p *runtimeOwner) participantViewEvidence(ctx context.Context, identity Identity, cut provider.SnapshotState, scope ParticipantViewScope,
	participant, projection string, kind participantViewKind) (CrossingEvidence, error) {
	audience, err := viewAudienceWithEvidence(identity, participant, scope)
	if err != nil {
		return CrossingEvidence{}, err
	}
	if scope.Evidence != nil {
		return *scope.Evidence, nil
	}
	snapshot, err := isolatedSnapshot(cut.Snapshot)
	if err != nil {
		return CrossingEvidence{}, err
	}
	request := ViewEvidenceRequest{Snapshot: snapshot, ParticipantAddress: participant, EpisodeID: kind.episode,
		InteractionKind: kind.interaction, ProjectionRef: projection, AudienceBinding: audience}
	evidence, err := boundedCall(ctx, p, execution.Control, p.supervision.Admission, func(ctx context.Context) (CrossingEvidence, error) {
		return p.crossing.ResolveParticipantViewEvidence(ctx, request)
	})
	if err != nil || evidence.AudienceScopeRef != audience.AudienceScopeRef {
		return CrossingEvidence{}, fault.New(fault.Conflict, "runtime-participant-view-evidence-unavailable", nil)
	}
	return evidence, nil
}

func viewAudienceWithEvidence(identity Identity, participant string, scope ParticipantViewScope) (ParticipantAudienceBinding, error) {
	if scope.Evidence == nil {
		return resolveViewAudience(identity, participant, scope.Audience)
	}
	binding := ParticipantAudienceBinding{participant, scope.Evidence.AudienceScopeRef}
	if scope.Audience != nil && *scope.Audience != binding {
		return ParticipantAudienceBinding{}, participantViewForbidden()
	}
	return resolveViewAudience(identity, participant, &binding)
}

func resolveViewAudience(identity Identity, participant string, supplied *ParticipantAudienceBinding) (ParticipantAudienceBinding, error) {
	if supplied != nil {
		if supplied.ParticipantAddress != participant || !participantAudienceAllows(identity, participant, supplied.AudienceScopeRef) {
			return ParticipantAudienceBinding{}, participantViewForbidden()
		}
		return *supplied, nil
	}
	scoped, ok := identity.(interface {
		ParticipantAudienceSubjects() []ParticipantAudienceBinding
	})
	if !ok {
		return ParticipantAudienceBinding{}, participantViewForbidden()
	}
	bindings := scoped.ParticipantAudienceSubjects()
	if len(bindings) > 256 {
		return ParticipantAudienceBinding{}, participantViewForbidden()
	}
	var result ParticipantAudienceBinding
	for _, candidate := range bindings {
		if candidate.ParticipantAddress == participant {
			if result.ParticipantAddress != "" || !validReference(candidate.AudienceScopeRef) {
				return ParticipantAudienceBinding{}, participantViewForbidden()
			}
			result = candidate
		}
	}
	if result.ParticipantAddress == "" {
		return ParticipantAudienceBinding{}, participantViewForbidden()
	}
	return result, nil
}

func participantViewForbidden() error {
	return fault.New(fault.Authorization, "runtime-participant-audience-forbidden", nil)
}

func (p *runtimeOwner) baseParticipantView(participant, episode, kind string, revision int64) map[string]any {
	suffix := episode
	if suffix == "" {
		suffix = "current"
	}
	return map[string]any{
		"view_id":             "runtime.participant-view." + kind + "." + participant + "." + suffix,
		keyParticipantAddress: participant, keyEpisodeID: nullableRef(episode),
		"generated_at":              referenceTimestamp(clock.Read(p.clock)),
		"source_snapshot_ref":       snapshotRevisionPrefix + strconv.FormatInt(revision, 10),
		"visibility_projection_ref": "runtime.visibility-projection." + kind + "." + participant + ".v1",
		"marking_definition_refs":   []string{}, "redaction_policy_ref": nil,
	}
}

func nullableRef(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func participantSourceRevision(value any) (int64, bool) {
	ref, _ := value.(string)
	suffix, found := strings.CutPrefix(ref, snapshotRevisionPrefix)
	if !found || suffix == "" {
		return 0, false
	}
	for _, digit := range suffix {
		if digit < '0' || digit > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(suffix, 10, 64)
	return n, err == nil
}

type participantRevisionPaths struct{ observation, sourceEvidence, contentAddressed bool }

func normalizeParticipantRevisionPaths(document map[string]any, paths participantRevisionPaths) error {
	const observed = snapshotRevisionPrefix + "observed"
	source, _ := document["source_snapshot_ref"].(string)
	if _, ok := participantSourceRevision(source); !ok {
		return invalidCommand()
	}
	normalize := func(row map[string]any, key string) bool {
		if row[key] != source {
			return false
		}
		row[key] = observed
		return true
	}
	_ = normalize(document, "source_snapshot_ref")
	if !paths.observation && !paths.sourceEvidence {
		return nil
	}
	layers, _ := document["source_layers"].([]any)
	if len(layers) == 0 {
		return invalidCommand()
	}
	layer, _ := layers[0].(map[string]any)
	if paths.observation && (!normalize(document, "observation_point") || !normalize(layer, "observation_point")) {
		return invalidCommand()
	}
	if !paths.sourceEvidence {
		return nil
	}
	if !normalize(layer, "ref") {
		return invalidCommand()
	}
	return normalizeParticipantSourceRefs(source, observed, document["derived_from_refs"], document[keyEvidenceRefs],
		document[keyProvenanceRefs], layer[keyEvidenceRefs], layer[keyProvenanceRefs])
}

func normalizeParticipantSourceRefs(source, observed string, values ...any) error {
	for _, value := range values {
		refs, _ := value.([]any)
		if len(refs) == 0 {
			return invalidCommand()
		}
		if refs[0] != source {
			return invalidCommand()
		}
		refs[0] = observed
	}
	return nil
}

func scopedProjectionRow(value any) (map[string]any, error) {
	doc, err := transportObject(value)
	if err != nil {
		return nil, err
	}
	delete(doc, keyParticipantAddress)
	delete(doc, keyEpisodeID)
	return doc, nil
}

func projectedHistory[T any](rows []T, episode string) ([]map[string]any, error) {
	result := make([]map[string]any, 0)
	for _, row := range rows {
		view, err := transportObject(row)
		if err != nil {
			return nil, err
		}
		if view[keyEpisodeID] != episode {
			continue
		}
		delete(view, keyParticipantAddress)
		delete(view, keyEpisodeID)
		result = append(result, view)
	}
	return result, nil
}

type participantProjectionState struct {
	episodeID string
	episode   any
	present   bool
}

func participantReadState(snapshot binding.RuntimeSnapshotV1, participant string) (participantProjectionState, bool) {
	states, _ := snapshot.ParticipantEpisodeResults.Value()
	state, present := states[participant]
	episodeID, _ := state.EpisodeId.Value()
	episodes, _ := snapshot.ParticipantEpisodeHistory.Value()
	_, hasEpisodes := episodes[participant]
	behavior, _ := snapshot.ParticipantBehaviorHistory.Value()
	_, hasBehavior := behavior[participant]
	return participantProjectionState{episodeID, state, present}, present || hasEpisodes || hasBehavior
}

func participantEpisodeExists(snapshot binding.RuntimeSnapshotV1, participant, episode, current string) bool {
	if current == episode {
		return true
	}
	episodes, _ := snapshot.ParticipantEpisodeHistory.Value()
	for _, row := range episodes[participant] {
		if id, _ := row.EpisodeId.Value(); id == episode {
			return true
		}
	}
	behavior, _ := snapshot.ParticipantBehaviorHistory.Value()
	for _, row := range behavior[participant] {
		if id, _ := row.EpisodeId.Value(); id == episode {
			return true
		}
	}
	return false
}

func (p *runtimeOwner) openParticipantOperations(ctx context.Context, revision int64, participant string) ([]string, error) {
	records, err := storeCall(ctx, p, p.store.LoadRecords)
	if err != nil {
		return nil, err
	}
	observed, err := storeCall(ctx, p, p.store.LoadSnapshotState)
	if err != nil {
		return nil, err
	}
	if observed.Revision != revision {
		return nil, provider.ErrStaleBaseSnapshot
	}
	refs := make([]string, 0)
	for id, record := range records {
		status := record.Status()
		domain, _ := status.Domain.Value()
		state, _ := status.State.Value()
		addresses, _ := status.ChangedAddresses.Value()
		if string(domain) == participantDomain && (state == stateAccepted || state == stateRunning) && slices.Contains(addresses, participant) {
			refs = append(refs, id)
		}
	}
	slices.Sort(refs)
	return refs, nil
}

func validContextViewRequest(request ParticipantContextRequest) bool {
	if !validReference(request.ViewRef) || len(request.DerivedFromRefs) > 4096 {
		return false
	}
	for _, ref := range []string{request.EpisodeID, request.DerivationBasisRef, request.PayloadRef} {
		if ref != "" && !validReference(ref) {
			return false
		}
	}
	for _, ref := range request.DerivedFromRefs {
		if !validReference(ref) {
			return false
		}
	}
	return true
}

func (p *runtimeOwner) contextProjection(participant string, revision int64, request ParticipantContextRequest) map[string]any {
	suffix := request.EpisodeID
	if suffix == "" {
		suffix = request.ViewRef
	}
	doc := p.baseParticipantView(participant, suffix, "context", revision)
	doc[keyEpisodeID] = nullableRef(request.EpisodeID)
	source := snapshotRevisionPrefix + strconv.FormatInt(revision, 10)
	refs := slices.Clone(request.DerivedFromRefs)
	if len(refs) == 0 {
		refs = []string{source}
	}
	point, basis := request.EpisodeID, request.DerivationBasisRef
	if point == "" {
		point = source
	}
	if basis == "" {
		basis = request.ViewRef
	}
	doc["view_ref"], doc["meaning_ref"] = request.ViewRef, request.ViewRef
	doc["participant_scope"], doc["audience_scope"] = "participant_local", "participant_visible"
	doc["observation_point"], doc["derived_from_refs"] = point, refs
	doc["source_layers"] = []map[string]any{{"source_id": "source-snapshot", "source_layer": "source_snapshot", "ref": refs[0],
		"temporal_relation": "same_observation_point", "observation_point": point, keyEvidenceRefs: refs, keyProvenanceRefs: refs}}
	doc["transformation"] = map[string]any{"transformation_rule_ref": basis,
		"description": "API-408 derived context view relation declared by the governed view reference", "input_source_ids": []string{"source-snapshot"},
		"output_semantics_ref": request.ViewRef}
	doc["comparability"] = map[string]any{"comparability_class": "portable_equivalent", "comparison_basis_ref": "comparability." + request.ViewRef,
		"backend_disclosure_refs": []string{}, "limitations": []string{"Comparable only under the declared view, transformation, visibility, and evidence basis"}}
	doc[keyEvidenceRefs], doc[keyProvenanceRefs] = refs, refs
	doc["semantic_limitations"] = []string{"Context-view payload remains a referenced derived view, not backend-private state"}
	doc["derivation_basis_ref"], doc["payload_ref"] = nullableRef(request.DerivationBasisRef), nullableRef(request.PayloadRef)
	return doc
}
