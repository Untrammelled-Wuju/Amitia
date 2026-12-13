package main

import (
	"context"
	"errors"
	"github.com/u-ai/backend/internal/interaction"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
	"strings"
	"time"
)

func (o *rsiOrchestrator) recordCycleTraceAndMemory(ctx context.Context, cand interaction.EvolutionCandidate, rec RSICycleRecord, costMicro *int64, isPromoFinalize bool) error {
	if o == nil {
		return errors.New("rsi: orchestrator unavailable")
	}
	var traceErr, searchErr, metaErr, memoryErr error
	trialID := rec.CycleID
	if isPromoFinalize {
		trialID = rec.CycleID + "-promo"
	}
	if o.evolutionStore != nil {
		traceErr = o.evolutionStore.RecordTrialTrace(ctx, interaction.EvolutionTrialTrace{
			ID:               trialID,
			GoalID:           rec.GoalID,
			CycleID:          rec.CycleID,
			ProposalID:       rec.ProposalID,
			CandidateID:      rec.CandidateID,
			ParentIDs:        cand.ParentIDs,
			TargetKind:       rec.TargetKind,
			TargetID:         rec.TargetID,
			ArtifactRef:      rec.ArtifactPath,
			EvaluationDigest: rec.EvaluationDigest,
			HiddenHitRate:    rec.HiddenHitRate,
			HiddenMRR:        rec.HiddenMRR,
			Promoted:         rec.Promoted,
			Approved:         rec.Promoted,
			Error:            rec.Error,
			CostMicroUSD:     costMicro,
		})
		o.mu.Lock()
		simulation := o.simulationFixtures
		o.mu.Unlock()
		if o.db != nil && !simulation && !isPromoFinalize && cand.ID != "" && rec.GoalID != "" {
			node := metapolicy.SearchNode{ID: cand.ID, Attempt: 1, Order: 1, CostUnknown: costMicro == nil, ObservedCostMicro: costMicro, FailureReason: rec.Error}
			if rec.EvaluationDigest != "" {
				metric := rec.HiddenMRR
				node.OutcomeMetric = &metric
			}
			searchErr = o.evolutionStore.RecordSearchTrace(ctx, metapolicy.SearchTraceRecord{RootID: cand.ID, GoalID: rec.GoalID, Trace: metapolicy.SearchTrace{RootID: cand.ID, Nodes: []metapolicy.SearchNode{node}}, CreatedAt: time.Now().UTC()})
		}
	}
	if o.metaController != nil && !isPromoFinalize && costMicro != nil {
		var outcomeMetric *float64
		if rec.EvaluationDigest != "" {
			metric := rec.HiddenMRR
			outcomeMetric = &metric
		}
		metaErr = o.metaController.RecordSearchOutcomeWithMetric(ctx, "", cand.ID, 1, *costMicro, outcomeMetric, rec.Error)
	}
	o.mu.Lock()
	submitter := o.reflectionSubmitter
	o.mu.Unlock()
	if submitter != nil && (rec.Promoted || rec.Error != "") {
		request, ok := interaction.BuildCycleExperienceMemory(o.cycleExperienceEvidence(ctx, cand, rec, trialID, costMicro))
		if !ok {
			memoryErr = errors.New("rsi: evolution experience lacks trial identity")
		} else {
			memoryErr = submitter(request)
		}
	}
	return errors.Join(traceErr, searchErr, metaErr, memoryErr)
}

func (o *rsiOrchestrator) cycleExperienceEvidence(ctx context.Context, cand interaction.EvolutionCandidate, rec RSICycleRecord, trialID string, costMicro *int64) interaction.CycleExperienceEvidence {
	var goal interaction.EvolutionGoal
	if o.evolutionStore != nil && strings.TrimSpace(rec.GoalID) != "" {
		if loaded, err := o.evolutionStore.GetGoal(ctx, rec.GoalID); err == nil {
			goal = loaded
		}
	}
	outcome := interaction.CycleExperienceOutcomeSucceeded
	if strings.TrimSpace(rec.Error) != "" {
		outcome = interaction.CycleExperienceOutcomeFailed
	}
	spaceID := strings.TrimSpace(goal.SpaceID)
	if spaceID == "" {
		spaceID = strings.TrimSpace(rec.SpaceID)
	}
	goalID := strings.TrimSpace(goal.ID)
	if goalID == "" {
		goalID = strings.TrimSpace(rec.GoalID)
	}
	candidateID := strings.TrimSpace(cand.ID)
	if candidateID == "" {
		candidateID = strings.TrimSpace(rec.CandidateID)
	}
	proposalID := strings.TrimSpace(cand.ProposalID)
	if proposalID == "" {
		proposalID = strings.TrimSpace(rec.ProposalID)
	}
	evidence := interaction.CycleExperienceEvidence{
		Outcome:          outcome,
		Scope:            interaction.ReflectionScopeKey{SpaceID: spaceID, CharacterID: goal.CharacterID, ConversationID: goal.ConversationID},
		GoalID:           goalID,
		TargetKind:       rec.TargetKind,
		TargetID:         rec.TargetID,
		CandidateID:      candidateID,
		ProposalID:       proposalID,
		CycleID:          rec.CycleID,
		TrialID:          trialID,
		EvaluationDigest: rec.EvaluationDigest,
		HiddenMRR:        rec.HiddenMRR,
		Error:            rec.Error,
		CostMicroUSD:     costMicro,
		Verified:         false,
	}
	if receipt, ok := o.cycleExperienceBusinessReceipt(ctx, cand, rec, spaceID); ok {
		evidence.Verified = true
		evidence.EvidenceRefs = append(evidence.EvidenceRefs, "business:"+receipt)
	}
	return evidence
}

func (o *rsiOrchestrator) cycleExperienceBusinessReceipt(ctx context.Context, cand interaction.EvolutionCandidate, rec RSICycleRecord, spaceID string) (string, bool) {
	if o == nil || !rec.Promoted || strings.TrimSpace(rec.Error) != "" {
		return "", false
	}
	if strings.TrimSpace(rec.EvaluationDigest) == "" || rec.HiddenMRR <= 0 {
		return "", false
	}
	targetKind := strings.ToLower(strings.TrimSpace(rec.TargetKind))
	targetID := strings.TrimSpace(rec.TargetID)
	if targetID == "" {
		return "", false
	}
	switch targetKind {
	case interaction.EvolutionTargetKindStrategy:
		expectedVersion := strings.TrimSpace(rec.Champion.Version)
		if expectedVersion == "" && o.championTable != nil {
			if champion, ok := o.championTable.Lookup(targetID); ok {
				expectedVersion = champion.Version
			}
		}
		if targetID == interaction.ToolRankingStrategyTarget {
			expectedVersion = strings.TrimSpace(cand.ID) + "@" + strings.TrimSpace(cand.TargetRevision)
		}
		consumer := o.strategyBusinessConsumer(ctx, targetID)
		if consumer == nil {
			return "", false
		}
		evidence, err := o.verifyStrategyConsumption(ctx, targetID, spaceID, expectedVersion)
		if err != nil || strings.TrimSpace(evidence.Receipt) == "" {
			return "", false
		}
		return evidence.Receipt, true
	case interaction.EvolutionTargetKindPlugin:
		o.mu.Lock()
		binding, ok := o.pluginActiveBindings[targetID]
		o.mu.Unlock()
		if !ok || strings.TrimSpace(binding.RuntimeInstanceID) == "" || strings.TrimSpace(binding.CandidateID) != strings.TrimSpace(cand.ID) {
			return "", false
		}
		if !o.pluginBindingLive(targetID, binding.RuntimeInstanceID) {
			return "", false
		}
		return "verified:business:plugin:" + targetID + ":" + strings.TrimSpace(binding.ChampionVersion), true
	case interaction.EvolutionTargetKindSkill:
		o.mu.Lock()
		state, ok := o.skillActiveBindings[targetID]
		o.mu.Unlock()
		if !ok || state.ExecutionStatus != "succeeded" || strings.TrimSpace(state.ExecutionID) == "" {
			return "", false
		}
		return "verified:business:skill:" + state.ExtensionID + ":exec:" + state.ExecutionID, true
	default:
		return "", false
	}
}
