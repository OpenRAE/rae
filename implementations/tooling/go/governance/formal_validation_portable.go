package governance

import (
	"context"
	"errors"
)

type formalPortableObservation struct {
	outcome string
	digest  string
	refusal *observationRefusal
}

// replayFormalPortableCase evaluates a supplied test fixture through the
// native SDL owner. Its digest identifies this native observation.
func replayFormalPortableCase(ctx context.Context, repo *repository, observer *researchObserver, declared *mapping) (formalPortableObservation, error) {
	if observer == nil {
		return formalPortableObservation{}, errors.New("formal replay requires an admitted product observer")
	}
	entry := scientificString(declared, "fixture_path")
	switch declared.get("replay_mode") {
	case "parse":
		result, refusal, err := replayFormalSDL(ctx, repo, observer, entry, "parse", scientificString(declared, "case_id"))
		if err != nil {
			return formalPortableObservation{}, err
		}
		if refusal != nil {
			return formalPortableObservation{outcome: "rejected", refusal: refusal, digest: researchValueDigest(refusal.message)}, nil
		}
		return formalPortableObservation{outcome: formalAccepted, digest: researchValueDigest(result.get("authored"))}, nil
	case "compile-stability", formalCompileDistinguish:
		return replayFormalCompilation(ctx, repo, observer, declared, entry)
	default:
		return formalPortableObservation{}, errors.New("unsupported portable formal replay mode")
	}
}

func replayFormalSDL(ctx context.Context, repo *repository, observer *researchObserver, entry, mode, caseID string) (*mapping, *observationRefusal, error) {
	fixture, err := readFormalBundleData(repo, entry)
	if err != nil {
		return nil, nil, err
	}
	return observeResearchSDL(ctx, repo, observer, entry, mode, caseID, fixture)
}

func replayFormalCompilation(ctx context.Context, repo *repository, observer *researchObserver, declared *mapping, entry string) (formalPortableObservation, error) {
	comparison := entry
	if declared.get("replay_mode") == formalCompileDistinguish {
		comparison = scientificString(declared, "comparison_fixture_path")
	}
	digests := make([]string, 0, 2)
	for _, name := range []string{entry, comparison} {
		result, refusal, err := replayFormalSDL(ctx, repo, observer, name, "compile", scientificString(declared, "case_id"))
		if err != nil {
			return formalPortableObservation{}, err
		}
		if refusal != nil {
			return formalPortableObservation{}, errors.New("formal compilation refused the fixture (" + refusal.code + ")")
		}
		digest := researchValueDigest(result.get("compiled"))
		if digest == "" {
			return formalPortableObservation{}, errors.New("formal compilation did not produce a digest")
		}
		digests = append(digests, digest)
	}
	outcome := formalCompilationOutcome(declared.get("replay_mode") == "compile-stability", digests[0] == digests[1])
	return formalPortableObservation{outcome: outcome, digest: researchValueDigest(digests)}, nil
}

func formalCompilationOutcome(repeat, equal bool) string {
	switch {
	case repeat && equal:
		return "stable"
	case repeat:
		return "drifted"
	case equal:
		return "indistinguishable"
	default:
		return "distinguishable"
	}
}
