package governance

import (
	"context"
	"errors"
	"fmt"

	"github.com/OpenRAE/rae/implementations/go/base/canonjson"
)

func (r *formalRelease) replayFormalValidation(ctx context.Context, request ResearchRequest) error {
	r.observed = map[string]researchReplayCase{}
	observer, err := openResearchObserver(request.ObserverPath, request.ObserverSHA256)
	if err != nil {
		return err
	}
	defer func() { _ = observer.file.Close() }()
	corpus, _ := r.document(formalCorpusField)
	snapshot, site := r.document(researchSnapshotField)
	observations := dslByID(dslRows(snapshot.get("observations")), "case_id")
	for _, raw := range dslRows(corpus.get("cases")) {
		if err := ctx.Err(); err != nil {
			return err
		}
		declared := object(raw)
		id := scientificString(declared, "case_id")
		if err := r.replayFormalCase(ctx, observer, request, site, declared, observations[id]); err != nil {
			return err
		}
	}
	if len(r.findings) == 0 {
		protocol, _ := r.document(researchProtocolField)
		for _, raw := range dslRows(protocol.get("participant_obligations")) {
			if err := r.replayParticipantObservation(ctx, observer, site, object(raw)); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func (site formalFindingSite) replayFormalProduction(ctx context.Context, observer *researchObserver, request ResearchRequest, declared, row *mapping) error {
	entry := scientificString(declared, "fixture_path")
	fixture, err := readFormalBundleData(site.release.repo, entry)
	if err != nil {
		return err
	}
	evidence, err := readFormalBundleData(site.release.repo, scientificString(row, formalEvidencePathField))
	if err != nil {
		return err
	}
	result, refusal, err := observer.request(ctx, "observe-formal-analysis", struct {
		Entry     string            `json:"entry"`
		Kind      string            `json:"kind"`
		Sources   map[string][]byte `json:"sources"`
		Evidence  []byte            `json:"evidence"`
		Solver    string            `json:"solver_path"`
		SolverSHA string            `json:"solver_sha256"`
	}{entry, scientificString(declared, "replay_mode"), map[string][]byte{entry: fixture}, evidence, request.SolverPath, request.SolverSHA256})
	if err != nil {
		return fmt.Errorf("formal production case %s: %w", scientificString(declared, "case_id"), err)
	}
	if refusal != nil {
		return errors.New("formal production analysis refused the declared fixture")
	}
	direct, replay, cli := object(result.get("direct")), object(result.get("replay")), object(result.get("cli"))
	if direct == nil || !dslSame(direct, replay) || !dslSame(direct, cli) || !dslSame(direct.get("outcome"), declared.get("expected_outcome")) {
		site.add(formalProductionJoin, "case "+pythonRepr(declared.get("case_id"))+" source, configuration, outcome, CLI, replay, or evidence joins drifted")
	}
	if direct != nil {
		raw, err := publicationJSON(direct)
		if err != nil {
			return err
		}
		canonical, err := canonjson.JCS(raw)
		if err != nil {
			return err
		}
		digest := "sha256:" + researchDigest(canonical)
		measures := newMapping()
		measures.set("result_digest", digest)
		measures.set("diagnostic_kind", direct.get("profile"))
		measures.set("evidence_digest", digest)
		measures.set("evidence_profile", direct.get("profile"))
		measures.set("evidence", direct)
		encoded, err := publicationJSON(measures)
		if err != nil {
			return err
		}
		site.release.observed[scientificString(declared, "case_id")] = researchReplayCase{Verdict: scientificString(direct, "outcome"), Validation: researchPassed, Measures: encoded, ClaimScope: "formal-semantic-case"}
	}
	return nil
}

func (r *formalRelease) replayPortableObservation(ctx context.Context, observer *researchObserver, site formalFindingSite, declared, row *mapping) error {
	id := scientificString(declared, "case_id")
	got, err := replayFormalPortableCase(ctx, r.repo, observer, declared)
	if err != nil {
		site.add("replay-error", "retained case "+pythonRepr(id)+" could not replay (InvalidInputError)")
		return nil //nolint:nilerr // A replay refusal becomes a report finding; infrastructure errors remain errors.
	}
	var kind any
	if got.refusal != nil {
		kind = got.refusal.code
	}
	measures := newMapping()
	measures.set("result_digest", got.digest)
	measures.set("diagnostic_kind", kind)
	measures.set("evidence_digest", nil)
	measures.set("evidence_profile", nil)
	encoded, err := publicationJSON(measures)
	if err != nil {
		return err
	}
	r.observed[id] = researchReplayCase{Verdict: got.outcome, Validation: researchPassed, Measures: encoded, ClaimScope: "formal-semantic-case"}
	if !dslMatches(row.get(formalOutcomeField), got.outcome) || !dslSame(row.get(formalDiagnosticField), kind) || !dslMatches(row.get(formalResultDigestField), got.digest) {
		site.add("replay-drift", "retained case "+pythonRepr(id)+" drifted without a matching observation")
	}
	return nil
}
func (r *formalRelease) replayParticipantObservation(ctx context.Context, observer *researchObserver, site formalFindingSite, row *mapping) error {
	result, refusal, err := observer.request(ctx, "observe-formal-participant", struct {
		ID       string `json:"obligation_id"`
		Positive string `json:"positive_test_ref"`
		Negative string `json:"negative_test_ref"`
	}{scientificString(row, "obligation_id"), scientificString(row, "positive_test_ref"), scientificString(row, "negative_test_ref")})
	if err != nil {
		return fmt.Errorf("formal participant %s: %w", scientificString(row, "obligation_id"), err)
	}
	if refusal == nil {
		measures := newMapping()
		measures.set("negative_outcome", result.get("negative_outcome"))
		measures.set("reference_scope", result.get("claim_scope"))
		encoded, err := publicationJSON(measures)
		if err != nil {
			return err
		}
		r.observed[scientificString(row, "obligation_id")] = researchReplayCase{Verdict: scientificString(result, "positive_outcome"), Validation: researchPassed, Measures: encoded, ClaimScope: "participant-obligation"}
	}
	if refusal != nil || result.get("positive_outcome") != researchPassed || result.get("negative_outcome") != researchPassed || result.get("claim_scope") == nil {
		site.add("participant-replay", "participant fixture replay did not preserve the declared positive and negative controls")
	}
	return nil
}

func (r *formalRelease) replayFormalCase(ctx context.Context, observer *researchObserver, request ResearchRequest, site formalFindingSite, declared, row *mapping) error {
	mode := scientificString(declared, "replay_mode")
	if mode == researchUnsupported {
		return nil
	}
	if dslOptions(mode, formalProductionEvidenceReplayModes) {
		if err := site.replayFormalProduction(ctx, observer, request, declared, row); err != nil {
			return err
		}
		return nil
	}
	if err := r.replayPortableObservation(ctx, observer, site, declared, row); err != nil {
		return err
	}
	return nil
}
