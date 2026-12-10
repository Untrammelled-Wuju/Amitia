package main

import (
	"context"
	"errors"

	"github.com/u-ai/backend/internal/interaction"
)

type reflectionOpportunityBridge struct {
	runner *RSICampaignRunner
}

func (b *reflectionOpportunityBridge) EnqueueImprovementProposal(ctx context.Context, req interaction.ImprovementProposalEnqueueRequest) error {
	if b == nil || b.runner == nil {
		return errors.New("rsi opportunity bridge: campaign runner unavailable")
	}
	_, _, err := b.runner.EnqueueImprovementProposal(ctx, req.SpaceID, req.Proposal)
	return err
}
