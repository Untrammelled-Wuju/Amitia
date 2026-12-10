package interaction

import (
	"context"
	"errors"
	"fmt"

	"github.com/u-ai/backend/internal/mindruntime"
)

type ImprovementProposalEnqueuer interface {
	EnqueueImprovementProposal(ctx context.Context, req ImprovementProposalEnqueueRequest) error
}

type ImprovementProposalEnqueueRequest struct {
	SpaceID     string
	CharacterID string
	CandidateID string
	Proposal    mindruntime.ImprovementProposal
}

func WithReflectionOpportunityEnqueuer(enqueuer ImprovementProposalEnqueuer) ReflectionServiceOption {
	return func(s *ReflectionService) { s.enqueuer = enqueuer }
}

func (s *ReflectionService) SetImprovementProposalEnqueuer(enqueuer ImprovementProposalEnqueuer) {
	s.enqueuer = enqueuer
}

func (s *ReflectionService) enqueueImprovementProposals(
	ctx context.Context,
	candidate mindruntime.ReflectionCandidate,
	scopeKey ReflectionScopeKey,
) error {
	if s.enqueuer == nil || len(candidate.Proposals) == 0 {
		return nil
	}
	errs := make([]error, 0, len(candidate.Proposals))
	for _, proposal := range candidate.Proposals {
		req := ImprovementProposalEnqueueRequest{
			SpaceID:     scopeKey.SpaceID,
			CharacterID: scopeKey.CharacterID,
			CandidateID: candidate.ID,
			Proposal:    proposal,
		}
		if err := s.enqueuer.EnqueueImprovementProposal(ctx, req); err != nil {
			errs = append(errs, fmt.Errorf("proposal %q: %w", proposal.ID, err))
		}
	}
	return errors.Join(errs...)
}
