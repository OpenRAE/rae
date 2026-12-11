package control

import (
	"cmp"
	"context"
	"slices"

	"github.com/OpenRAE/rae/implementations/go/base/address"
	"github.com/OpenRAE/rae/implementations/go/contract/admission"
	"github.com/OpenRAE/rae/implementations/go/contract/binding"
)

const maxControlGroup = 256

// ParticipantControlSubmission pairs an admitted control application with its retry key.
type ParticipantControlSubmission struct {
	Intent         admission.Fragment
	IdempotencyKey string
}

// RecordParticipantControls applies one episode's control group in distinct effective order.
// If an operation cannot complete, the returned receipts cover the committed prefix.
func RecordParticipantControls(ctx context.Context, plane ControlPlane, identity Identity, participant string,
	applications []ParticipantControlSubmission) ([]binding.OperationReceiptV1, error) {
	owner, ok := plane.(*runtimeOwner)
	if !ok || owner == nil || !address.Valid(participant) {
		return nil, invalidCommand()
	}
	if err := owner.authorize(ctx, identity, participantControlKind); err != nil {
		return nil, err
	}
	ordered, err := orderControlGroup(applications)
	if err != nil {
		return nil, err
	}
	if !tryLockUntilCanceled(ctx, owner.controlSubmissions.TryLock) {
		return nil, ctx.Err()
	}
	defer owner.controlSubmissions.Unlock()
	receipts := make([]binding.OperationReceiptV1, 0, len(ordered))
	for _, submission := range ordered {
		if err := owner.authorize(ctx, identity, participantControlKind); err != nil {
			return receipts, err
		}
		receipt, err := owner.recordParticipantControl(ctx, identity, participant, submission.Intent, nil, submission.IdempotencyKey)
		if err != nil {
			return receipts, err
		}
		receipts = append(receipts, receipt)
	}
	return receipts, nil
}

type orderedControlApplication struct {
	ParticipantControlSubmission

	order int64
}

func orderControlGroup(applications []ParticipantControlSubmission) ([]orderedControlApplication, error) {
	if len(applications) == 0 || len(applications) > maxControlGroup {
		return nil, invalidCommand()
	}
	ordered := make([]orderedControlApplication, 0, len(applications))
	seen := make(map[int64]bool, len(applications))
	var episode string
	for _, submission := range applications {
		if submission.IdempotencyKey == "" || admission.CheckFragment(submission.Intent, admission.ParticipantControlIntent) != nil {
			return nil, invalidCommand()
		}
		input, _ := submission.Intent.Document().(map[string]any)
		itemEpisode := controlText(input, keyEpisodeID)
		application := controlChild(input, keyControlApplication)
		order := controlInteger(application["effective_order"])
		if application == nil || itemEpisode == "" || episode != "" && itemEpisode != episode || seen[order] {
			return nil, invalidCommand()
		}
		episode, seen[order] = itemEpisode, true
		ordered = append(ordered, orderedControlApplication{submission, order})
	}
	slices.SortFunc(ordered, func(a, b orderedControlApplication) int { return cmp.Compare(a.order, b.order) })
	return ordered, nil
}
