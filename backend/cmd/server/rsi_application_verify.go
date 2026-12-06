package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/interaction"
)

type RSIApplicationVerification struct {
	CandidateID     string
	TargetKind      string
	ChampionVersion string
	ChampionDigest  string
	CandidateDigest string
	ChampionMatches bool
	Verified        bool
	Reason          string
}

func (v RSIApplicationVerification) withReason(reason string) RSIApplicationVerification {
	v.Verified = false
	v.Reason = reason
	return v
}

func (o *rsiOrchestrator) VerifyCampaignApplication(ctx context.Context, rec RSICampaignRecord) (RSIApplicationVerification, error) {
	if o == nil {
		return RSIApplicationVerification{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIApplicationVerification{}, err
	}
	result := RSIApplicationVerification{CandidateID: strings.TrimSpace(rec.LastCandidateID), TargetKind: rec.TargetKind}
	if result.CandidateID == "" {
		return result.withReason("missing promotion candidate evidence"), errors.New("rsi campaign: missing promotion candidate evidence")
	}
	cand, err := o.evolutionStore.Get(result.CandidateID)
	if err != nil {
		return result.withReason("promoted candidate unreadable"), fmt.Errorf("rsi campaign: load promoted candidate %s: %w", result.CandidateID, err)
	}
	if cand.TargetID != rec.TargetID || cand.TargetKind != rec.TargetKind || rec.GoalID != "" && cand.GoalID != rec.GoalID {
		return result.withReason("candidate ownership or target does not match campaign"), fmt.Errorf("rsi campaign: candidate %s does not match campaign goal or target", cand.ID)
	}
	if cand.State != interaction.EvolutionPromoted {
		return result.withReason(fmt.Sprintf("candidate state=%s not promoted", cand.State)), fmt.Errorf("rsi campaign: candidate %s state=%s not promoted", cand.ID, cand.State)
	}
	result.CandidateDigest = cand.SnapshotHash

	o.mu.Lock()
	champion, found := o.championTable.Lookup(rec.TargetID)
	o.mu.Unlock()
	result.ChampionDigest = champion.Digest
	result.ChampionVersion = champion.Version
	if !found || champion.Digest != cand.SnapshotHash {
		return result.withReason("live champion digest does not match promoted candidate"), nil
	}
	result.ChampionMatches = true

	switch strings.ToLower(strings.TrimSpace(cand.TargetKind)) {
	case interaction.EvolutionTargetKindStrategy:
		if cand.TargetID == interaction.ToolRankingStrategyTarget {
			if o.kernelContainer == nil || o.kernelContainer.ToolFacade == nil || o.kernelContainer.ToolFacade.RankingPolicy() == nil {
				return result.withReason("tool ranking policy unavailable"), errors.New("rsi campaign: tool ranking policy unavailable")
			}
			expectedVersion := cand.ID + "@" + cand.TargetRevision
			snap := o.kernelContainer.ToolFacade.RankingPolicy().Snapshot()
			if snap.Version != expectedVersion {
				return result.withReason(fmt.Sprintf("tool ranking active=%q expected=%q", snap.Version, expectedVersion)), nil
			}
		} else {
			if o.strategyLoader == nil {
				return result.withReason("strategy loader unavailable"), errors.New("rsi campaign: strategy loader unavailable")
			}
			cfg, active := o.strategyLoader.Active(rec.TargetID)
			if !active || cfg.Version != champion.Version {
				return result.withReason(fmt.Sprintf("strategy binding version=%q champion=%q", cfg.Version, champion.Version)), nil
			}
		}
	case interaction.EvolutionTargetKindPlugin:
		if o.kernelContainer == nil {
			return result.withReason("kernel container unavailable"), errors.New("rsi campaign: kernel container unavailable")
		}
		registry := o.kernelContainer.CapabilityProviders
		if registry == nil {
			return result.withReason("capability provider registry unavailable"), errors.New("rsi campaign: capability provider registry unavailable")
		}
		instanceID := capability.ParseProviderInstanceID("rsi.promoted." + rec.TargetID + "@" + cand.SnapshotHash)
		inst, ok := registry.GetInstanceByID(instanceID)
		if !ok || string(inst.RuntimeID) != cand.ID || inst.Health != capability.HealthReady || inst.Availability != capability.ProviderAvailabilityAvailable {
			return result.withReason("promoted plugin provider instance missing or runtime mismatch"), nil
		}
	case interaction.EvolutionTargetKindSkill:
		if err := interaction.ValidateCandidateArtifact(o.evolutionWorkspace, cand); err != nil {
			return result.withReason(fmt.Sprintf("skill artifact invalid: %v", err)), nil
		}
	default:
		return result.withReason(fmt.Sprintf("unsupported target kind %q", cand.TargetKind)), nil
	}
	result.Verified = true
	return result, nil
}
