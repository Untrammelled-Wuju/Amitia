package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/u-ai/backend/internal/devicemesh/business"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/interaction"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotiondecision "github.com/u-ai/backend/internal/promotion/decision"
	"strings"
	"time"
)

func (o *rsiOrchestrator) applyToolRankingCandidateLocked(version string, weights capability.RankingWeights) (RSIToolRankingBindingState, error) {
	if o.kernelContainer == nil || o.kernelContainer.ToolFacade == nil || o.kernelContainer.ToolFacade.RankingPolicy() == nil {
		return RSIToolRankingBindingState{}, errors.New("rsi: tool ranking policy unavailable")
	}
	policy := o.kernelContainer.ToolFacade.RankingPolicy()
	if err := policy.RegisterCandidate(context.Background(), version, weights, nil); err != nil && !errors.Is(err, capability.ErrRankingVersionConflict) {
		return RSIToolRankingBindingState{}, err
	}
	if err := policy.Activate(context.Background(), version); err != nil {
		return RSIToolRankingBindingState{}, err
	}
	snap := policy.Snapshot()
	return RSIToolRankingBindingState{
		Version:  version,
		Snapshot: snap,
		Weights:  weights,
	}, nil
}

func (o *rsiOrchestrator) restoreToolRankingBindingLocked(state RSIToolRankingBindingState) error {
	if o.kernelContainer == nil || o.kernelContainer.ToolFacade == nil || o.kernelContainer.ToolFacade.RankingPolicy() == nil {
		return nil
	}
	policy := o.kernelContainer.ToolFacade.RankingPolicy()
	if state.Snapshot.Version != "" && state.Snapshot.Version != capability.RankingVersionLexical {
		if err := policy.RegisterCandidate(context.Background(), state.Snapshot.Version, state.Weights, nil); err != nil && !errors.Is(err, capability.ErrRankingVersionConflict) {
			return err
		}
	}
	if state.Snapshot.Previous != "" && state.Snapshot.Previous != capability.RankingVersionLexical {
		previous, ok := o.toolRankingHistoryStateLocked(state.Snapshot.Previous)
		if !ok {
			// 内存历史被快照裁剪到 20 条后，较早的回退源只能来自持久化账本。
			durable, found, err := o.resolveDurableToolRankingState(context.Background(), state.Snapshot.Previous)
			if err != nil {
				return err
			}
			if found {
				previous, ok = durable, true
			}
		}
		if ok {
			if err := policy.RegisterCandidate(context.Background(), previous.Version, previous.Weights, nil); err != nil && !errors.Is(err, capability.ErrRankingVersionConflict) {
				return err
			}
		}
	}
	return policy.Restore(context.Background(), state.Snapshot)
}

func baselineChampionForTarget(targetID string) (promotioncore.Champion, bool) {
	if strings.TrimSpace(targetID) == interaction.ToolRankingStrategyTarget {
		return promotioncore.Champion{
			ID:         interaction.ToolRankingStrategyTarget,
			Version:    capability.RankingVersionLexical,
			Digest:     promotioncore.PromotionDigest("champ:", interaction.ToolRankingStrategyTarget, capability.RankingVersionLexical, "gen-0"),
			Generation: "gen-0",
		}, true
	}
	return promotioncore.Champion{}, false
}

// pluginBindingLive 回读 provider 权威，确认 target 上仍存在指向该运行时实例
// 的 promoted provider。kernel 未接入时按已生效处理，避免最小装配场景误判。
func (o *rsiOrchestrator) pluginBindingLive(targetID, runtimeInstanceID string) bool {
	if o == nil || o.kernelContainer == nil || o.kernelContainer.CapabilityProviders == nil {
		return true
	}
	for _, def := range o.kernelContainer.CapabilityProviders.ListByCapability(capability.ParseCapabilityID(targetID)) {
		if def.Runtime.RuntimeID == runtimeInstanceID {
			return true
		}
	}
	return false
}

func (o *rsiOrchestrator) applyPromotedBindingLocked(ctx context.Context, cand interaction.EvolutionCandidate, targetID string, rec *RSICycleRecord) error {
	if o == nil {
		return nil
	}
	if err := o.promotionFaults.bindingError; err != nil {
		return err
	}
	if o.pluginActiveBindings == nil {
		o.pluginActiveBindings = make(map[string]RSIPluginBindingState)
	}
	if o.pluginBindingHistory == nil {
		o.pluginBindingHistory = make(map[string][]RSIPluginBindingState)
	}
	switch strings.ToLower(strings.TrimSpace(cand.TargetKind)) {
	case interaction.EvolutionTargetKindStrategy:
		if strings.TrimSpace(cand.TargetID) == interaction.ToolRankingStrategyTarget {
			cfg, err := interaction.LoadToolRankingCandidate(o.evolutionWorkspace, cand)
			if err != nil {
				return err
			}
			if o.kernelContainer == nil || o.kernelContainer.ToolFacade == nil || o.kernelContainer.ToolFacade.RankingPolicy() == nil {
				return errors.New("rsi: tool ranking policy unavailable")
			}
			policy := o.kernelContainer.ToolFacade.RankingPolicy()
			prevSnap := policy.Snapshot()
			prevState := RSIToolRankingBindingState{
				Version:  prevSnap.Version,
				Snapshot: prevSnap,
				Weights:  prevSnap.Weights,
			}
			nextState, err := o.applyToolRankingCandidateLocked(cand.ID+"@"+cand.TargetRevision, capability.RankingWeights{
				Lexical:  cfg.Lexical,
				Domain:   cfg.Domain,
				Usage:    cfg.Usage,
				Explicit: cfg.Explicit,
			})
			if err != nil {
				return err
			}
			o.toolRankingHistory = append(o.toolRankingHistory, prevState)
			o.toolRankingActive = &nextState
			if rec != nil {
				rec.StrategyBound = true
				rec.StrategyVersion = nextState.Version
			}
			return nil
		}
		if o.strategyLoader != nil && strings.TrimSpace(cand.ArtifactRef) != "" {
			if schema, known := interaction.LookupStrategyTargetSchema(cand.TargetID); known && schema.Kind == interaction.StrategySchemaKindDedicated {
				cfg, err := interaction.LoadStrategyTargetConfigForCandidate(o.evolutionWorkspace, cand)
				if err != nil {
					return err
				}
				if err := o.strategyLoader.ActivateDedicated(cfg); err != nil {
					return err
				}
				if rec != nil {
					rec.StrategyBound = true
					rec.StrategyVersion = cfg.Version
				}
				return nil
			}
			cfg, err := interaction.LoadStrategyConfigFromWorkspace(o.evolutionWorkspace, cand.ArtifactRef)
			if err != nil {
				return err
			}
			if err := o.strategyLoader.StageCandidate(cand.ID, cfg); err != nil {
				return err
			}
			if err := o.strategyLoader.Activate(cfg); err != nil {
				return err
			}
			if strings.TrimSpace(cand.TargetID) == business.MemoryRankerStrategyTarget {
				if o.strategyCheckpointWriter == nil {
					return errors.New("rsi: memory ranker strategy checkpoint writer unavailable")
				}
				snapshot := business.MemoryRankerStrategySnapshot{
					Target:          cfg.Target,
					Version:         cfg.Version,
					ContractVersion: cfg.ContractVersion,
					SnapshotHash:    cfg.SnapshotHash,
					VectorWeight:    cfg.VectorWeight,
					KeywordWeight:   cfg.KeywordWeight,
					RecencyWeight:   cfg.RecencyWeight,
					TopK:            cfg.TopK,
				}
				var spaceID string
				if rec != nil {
					spaceID = rec.SpaceID
				}
				if err := o.strategyCheckpointWriter.WriteMemoryRankerStrategy(ctx, spaceID, snapshot); err != nil {
					return fmt.Errorf("rsi: write memory ranker strategy checkpoint: %w", err)
				}
			}
			if rec != nil {
				rec.StrategyBound = true
				rec.StrategyVersion = cfg.Version
			}
		}
	case interaction.EvolutionTargetKindPlugin:
		if active, applied := o.pluginActiveBindings[targetID]; applied &&
			strings.TrimSpace(active.CandidateID) == strings.TrimSpace(cand.ID) &&
			strings.TrimSpace(active.RuntimeInstanceID) != "" && o.pluginBindingLive(targetID, active.RuntimeInstanceID) {
			// 已按同一候选完成过真实绑定：审批重放/中断恢复直接对账返回，绝不
			// 二次 promote 或重复登记 provider。
			return nil
		}
		prev, hadPrev := o.pluginActiveBindings[targetID]
		if !hadPrev {
			prev = RSIPluginBindingState{HasPrevious: false, TargetID: targetID}
		}
		handle, ok := o.peekPluginCandidate(cand.ID)
		if !ok || handle == nil {
			// 跨重启或内存会话丢失时，冻结产物仍足以经既有构建/启动事务重建
			// 宿主候选；不再把「会话不在内存」当成晋升失败。
			if o.evolutionWorkspace == nil {
				return fmt.Errorf("rsi: promoted plugin %s has no verified runtime candidate and evolution workspace is unavailable", targetID)
			}
			recovered, recoverErr := o.startEvolutionPluginCandidate(ctx, cand)
			if recoverErr != nil {
				return fmt.Errorf("rsi: rebuild promoted plugin candidate %s from frozen artifact: %w", cand.ID, recoverErr)
			}
			handle, ok = recovered, recovered != nil
		}
		if !ok || handle == nil {
			return fmt.Errorf("rsi: promoted plugin %s has no verified runtime candidate", targetID)
		}
		if _, _, err := o.registerPromotedPluginProvider(ctx, cand, handle.CandidateID(), handle.RuntimeInstanceID(), cand.SnapshotHash, cand.EntryPoint); err != nil {
			_ = handle.Discard(ctx)
			return err
		}
		if err := handle.Promote(ctx); err != nil {
			compensateErr := o.deregisterPromotedProvider(targetID)
			discardErr := handle.Discard(ctx)
			if o.kernelContainer != nil {
				o.kernelContainer.InvalidateRouteState()
			}
			return errors.Join(err, compensateErr, discardErr)
		}
		o.consumePluginCandidate(cand.ID)
		o.pluginBindingHistory[targetID] = append(o.pluginBindingHistory[targetID], prev)
		o.pluginActiveBindings[targetID] = RSIPluginBindingState{
			HasPrevious:        true,
			CandidateID:        cand.ID,
			TargetID:           cand.TargetID,
			ArtifactDigest:     cand.ArtifactDigest,
			ContractVersion:    cand.ContractVersion,
			EntryPoint:         cand.EntryPoint,
			SnapshotHash:       cand.SnapshotHash,
			RuntimeCandidateID: handle.CandidateID(),
			RuntimeInstanceID:  handle.RuntimeInstanceID(),
		}
		if o.kernelContainer != nil {
			o.kernelContainer.InvalidateRouteState()
		}
	case interaction.EvolutionTargetKindSkill:
		return o.promoteVerifiedSkillLocked(ctx, cand, targetID, rec)
	}
	return nil
}

// commitPromotedCandidateLocked 把一次已冻结的晋升按「先应用并回读外部绑定，
// 再切换 Champion，最后 CAS candidate」的顺序落地。绑定已经生效但后续提交失败
// 时，用 rollbackPromotedBindingLocked 补偿外部副作用并把 Champion 切回旧版，
// candidate 仍留在 promoted 之前的状态，绝不留下 promoted 成功假象。
// 调用方持有 o.mu；返回旧 revision、旧 Champion 与是否存在旧 Champion。
func (o *rsiOrchestrator) commitPromotedCandidateLocked(ctx context.Context, cand interaction.EvolutionCandidate, targetID, championVersion string, expectedRev uint64, rec *RSICycleRecord) (uint64, promotioncore.Champion, bool, error) {
	prevRev := o.championTable.CurrentRevision()
	if prevRev != expectedRev {
		return prevRev, promotioncore.Champion{}, false, fmt.Errorf("%w: champion revision changed: expected %d, actual %d", interaction.ErrEvolutionVersion, expectedRev, prevRev)
	}
	stored, err := o.evolutionStore.Get(cand.ID)
	if err != nil {
		return prevRev, promotioncore.Champion{}, false, err
	}
	if stored.Revision != cand.Revision {
		return prevRev, promotioncore.Champion{}, false, fmt.Errorf("%w: 候选 %s 期望版本 %d 实际版本 %d", interaction.ErrEvolutionVersion, cand.ID, cand.Revision, stored.Revision)
	}
	if err := o.applyPromotedBindingLocked(ctx, cand, targetID, rec); err != nil {
		return prevRev, promotioncore.Champion{}, false, err
	}
	prevChampion, hasPrev := o.championTable.Lookup(targetID)
	if !hasPrev {
		if seeded, ok := baselineChampionForTarget(targetID); ok {
			prevChampion = seeded
			hasPrev = true
		}
	}
	nextChampion := promotioncore.Champion{
		ID:         targetID,
		Version:    championVersion,
		Digest:     cand.SnapshotHash,
		Generation: fmt.Sprintf("gen-%d", prevRev+1),
	}
	if err := o.championTable.Switch(expectedRev, nextChampion); err != nil {
		rollbackErr := o.rollbackPromotedBindingLocked(targetID)
		return prevRev, prevChampion, hasPrev, errors.Join(err, rollbackErr)
	}
	o.recordChampionBindingIdentity(targetID, nextChampion)
	if o.promotionFaults.candidateCASFail {
		casErr := fmt.Errorf("%w: 候选 %s 模拟 CAS 冲突", interaction.ErrEvolutionVersion, cand.ID)
		restoreErr := o.championTable.Switch(o.championTable.CurrentRevision(), prevChampion)
		rollbackErr := o.rollbackPromotedBindingLocked(targetID)
		return prevRev, prevChampion, hasPrev, errors.Join(casErr, restoreErr, rollbackErr)
	}
	if _, err := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionPromoted, interaction.EvolutionActorOperator); err != nil {
		restoreErr := o.championTable.Switch(o.championTable.CurrentRevision(), prevChampion)
		rollbackErr := o.rollbackPromotedBindingLocked(targetID)
		return prevRev, prevChampion, hasPrev, errors.Join(err, restoreErr, rollbackErr)
	}
	if hasPrev {
		o.championHistory[targetID] = append(o.championHistory[targetID], prevChampion)
	}
	return prevRev, prevChampion, hasPrev, nil
}

func (o *rsiOrchestrator) rollbackPromotedBindingLocked(targetID string) error {
	if o == nil {
		return errors.New("rsi: orchestrator unavailable")
	}
	switch o.promotionKindLocked(targetID) {
	case "toolranking":
		if len(o.toolRankingHistory) == 0 {
			return fmt.Errorf("rsi: previous tool ranking snapshot missing for %s", targetID)
		}
		prev := o.toolRankingHistory[len(o.toolRankingHistory)-1]
		if err := o.restoreToolRankingBindingLocked(prev); err != nil {
			return fmt.Errorf("rsi: rollback tool ranking binding: %w", err)
		}
		o.toolRankingHistory = o.toolRankingHistory[:len(o.toolRankingHistory)-1]
		copied := prev
		o.toolRankingActive = &copied
		return nil
	case "strategy":
		if o.strategyLoader == nil {
			return errors.New("rsi: strategy binding unavailable during rollback")
		}
		_, genericOK := o.strategyLoader.Active(targetID)
		_, dedicatedOK := o.strategyLoader.ActiveDedicated(targetID)
		switch {
		case genericOK:
			if _, err := o.strategyLoader.Rollback(targetID); err != nil {
				// 首次绑定后没有历史可回退：新增的 active 必须显式摘掉，否则补偿
				// 失败会留下孤儿 active。原始错误与停用错误一并按原链上报。
				if deactivateErr := o.strategyLoader.Deactivate(targetID); deactivateErr != nil {
					return fmt.Errorf("rsi: rollback strategy binding: %w", errors.Join(err, deactivateErr))
				}
			}
		case dedicatedOK:
			if _, err := o.strategyLoader.RollbackDedicated(targetID); err != nil {
				if deactivateErr := o.strategyLoader.DeactivateDedicated(targetID); deactivateErr != nil {
					return fmt.Errorf("rsi: rollback dedicated strategy binding: %w", errors.Join(err, deactivateErr))
				}
			}
		default:
			return fmt.Errorf("rsi: strategy binding missing for %s during rollback", targetID)
		}
		return nil
	case "plugin":
		history := o.pluginBindingHistory[targetID]
		if len(history) == 0 {
			return fmt.Errorf("rsi: previous provider binding cannot be verified for %s", targetID)
		}
		prev := history[len(history)-1]
		if o.kernelContainer != nil {
			if err := o.deregisterPromotedProvider(targetID); err != nil {
				return fmt.Errorf("rsi: deregister promoted provider %s: %w", targetID, err)
			}
			if prev.HasPrevious && strings.TrimSpace(prev.CandidateID) != "" {
				if strings.TrimSpace(prev.RuntimeInstanceID) == "" || strings.TrimSpace(prev.RuntimeCandidateID) == "" {
					return fmt.Errorf("rsi: previous plugin binding %s has no persisted host runtime identity", targetID)
				}
				if _, _, err := o.registerPromotedPluginProvider(context.Background(), interaction.EvolutionCandidate{
					ID:              prev.CandidateID,
					TargetKind:      interaction.EvolutionTargetKindPlugin,
					TargetID:        prev.TargetID,
					ArtifactDigest:  prev.ArtifactDigest,
					ContractVersion: prev.ContractVersion,
					EntryPoint:      prev.EntryPoint,
					SnapshotHash:    prev.SnapshotHash,
				}, prev.RuntimeCandidateID, prev.RuntimeInstanceID, prev.SnapshotHash, prev.EntryPoint); err != nil {
					return fmt.Errorf("rsi: restore previous provider binding %s: %w", targetID, err)
				}
			}
			o.kernelContainer.InvalidateRouteState()
		}
		o.pluginBindingHistory[targetID] = history[:len(history)-1]
		if prev.HasPrevious && strings.TrimSpace(prev.CandidateID) != "" {
			o.pluginActiveBindings[targetID] = prev
		} else {
			delete(o.pluginActiveBindings, targetID)
		}
		return nil
	case "skill":
		return o.rollbackPromotedSkillBindingLocked(targetID)
	default:
		return fmt.Errorf("rsi: previous provider binding cannot be verified for %s", targetID)
	}
}

// promotionKindLocked derives the current promoted-binding category from the
// authoritative sources (active tool ranking, strategy loader, plugin
// bindings). Precedence: toolranking > strategy > plugin. Caller holds o.mu.
func (o *rsiOrchestrator) promotionKindLocked(targetID string) string {
	if o == nil {
		return ""
	}
	if targetID == interaction.ToolRankingStrategyTarget && o.toolRankingActive != nil {
		return "toolranking"
	}
	if o.strategyLoader != nil {
		if _, ok := o.strategyLoader.Active(targetID); ok {
			return "strategy"
		}
		if _, ok := o.strategyLoader.ActiveDedicated(targetID); ok {
			return "strategy"
		}
	}
	if binding, ok := o.pluginActiveBindings[targetID]; ok && strings.TrimSpace(binding.CandidateID) != "" {
		return "plugin"
	}
	if binding, ok := o.skillActiveBindings[targetID]; ok && strings.TrimSpace(binding.CandidateID) != "" {
		return "skill"
	}
	return ""
}

func capturePromotionArtifacts(ws *interaction.EvolutionBuildWorkspace, cand interaction.EvolutionCandidate) (map[string][]byte, map[string]string, error) {
	var paths []string
	if cand.TargetKind == interaction.EvolutionTargetKindSkill {
		snapshot, err := ws.SnapshotSkillCandidate(cand)
		if err != nil {
			return nil, nil, fmt.Errorf("rsi: capture skill artifact snapshot: %w", err)
		}
		ws = snapshot
		paths = snapshot.Files()
	} else if cand.TargetKind == interaction.EvolutionTargetKindPlugin {
		snapshot, err := ws.SnapshotPluginCandidate(cand)
		if err != nil {
			return nil, nil, fmt.Errorf("rsi: capture plugin artifact snapshot: %w", err)
		}
		ws = snapshot
		paths = snapshot.Files()
	} else {
		if err := interaction.ValidateCandidateArtifact(ws, cand); err != nil {
			return nil, nil, err
		}
		paths = []string{cand.ArtifactRef}
	}
	files := make(map[string][]byte, len(paths))
	digests := make(map[string]string, len(paths))
	for _, path := range paths {
		data, ok := ws.Read(path)
		if !ok {
			return nil, nil, fmt.Errorf("rsi: candidate artifact missing: %s", path)
		}
		sum := sha256.Sum256(data)
		files[path] = data
		digests[path] = hex.EncodeToString(sum[:])
	}
	return files, digests, nil
}

func restorePromotionArtifacts(ws *interaction.EvolutionBuildWorkspace, pending RSIPendingPromotion) error {
	if len(pending.ArtifactFiles) == 0 || len(pending.ArtifactFiles) != len(pending.ArtifactDigests) {
		return errors.New("rsi: pending promotion artifact evidence is incomplete")
	}
	checked := interaction.NewEvolutionBuildWorkspace()
	for path, data := range pending.ArtifactFiles {
		sum := sha256.Sum256(data)
		if pending.ArtifactDigests[path] != hex.EncodeToString(sum[:]) {
			return fmt.Errorf("rsi: pending promotion artifact digest mismatch: %s", path)
		}
		if err := checked.Write(path, data); err != nil {
			return fmt.Errorf("rsi: validate pending artifact %s: %w", path, err)
		}
	}
	files, _, err := capturePromotionArtifacts(checked, pending.Candidate)
	if err != nil {
		return err
	}
	if len(files) != len(pending.ArtifactFiles) {
		return errors.New("rsi: pending promotion contains unexpected artifacts")
	}
	if err := ws.WriteBatch(files); err != nil {
		return fmt.Errorf("rsi: restore pending artifacts: %w", err)
	}
	return nil
}

func (o *rsiOrchestrator) finalizeApprovedEvolution(ctx context.Context, appr RSIApprovalRecord) (RSICycleRecord, bool, error) {
	var pending RSIPendingPromotion
	if err := json.Unmarshal([]byte(appr.PromotionJSON), &pending); err != nil {
		return RSICycleRecord{}, false, fmt.Errorf("rsi: decode pending promotion: %w", err)
	}
	if appr.Action != "evolution.promote" || appr.Status != "approved" || appr.Target != pending.Candidate.ID || appr.ArgumentsHash != pending.Outcome.Receipt.Digest || pending.CycleRecord.ApprovalID != appr.ID {
		return RSICycleRecord{}, false, errors.New("rsi: pending promotion does not match approval")
	}
	if pending.EvidenceSource != "trusted-runtime" {
		return RSICycleRecord{}, false, errors.New("rsi: pending promotion lacks trusted runtime evidence")
	}
	if err := validatePendingPromotionPlan(pending); err != nil {
		return RSICycleRecord{}, true, err
	}
	o.mu.Lock()
	if pending.ExpectedRevision == nil {
		o.mu.Unlock()
		return RSICycleRecord{}, true, errors.New("rsi: pending promotion has no expected champion revision")
	}
	if pending.UserOverrideGeneration != o.userOverrideGeneration[pending.TargetID] {
		o.mu.Unlock()
		return RSICycleRecord{}, true, fmt.Errorf("%w: 用户已显式回退目标 %s，待晋升候选 %s 失效", interaction.ErrEvolutionVersion, pending.TargetID, pending.Candidate.ID)
	}
	expectedRev := *pending.ExpectedRevision
	ws := o.evolutionWorkspace
	if err := restorePromotionArtifacts(ws, pending); err != nil {
		o.mu.Unlock()
		return RSICycleRecord{}, true, err
	}
	o.mu.Unlock()

	if strings.EqualFold(appr.ResolvedByType, string(promotioncore.PrincipalCandidate)) {
		return RSICycleRecord{}, true, fmt.Errorf("promotion denied: 候选不得自我批准")
	}
	if err := interaction.ValidateCandidateArtifact(ws, pending.Candidate); err != nil {
		return RSICycleRecord{}, true, err
	}

	now := time.Now().UTC()
	subject := promotioncore.PromotionSubject{
		Kind:       pending.Candidate.TargetKind,
		ID:         pending.Candidate.ID,
		Generation: pending.SourceRev,
		Principal: promotioncore.Principal{
			ID:   pending.Candidate.ID,
			Type: promotioncore.PrincipalCandidate,
		},
	}
	evidence := promotioncore.Evidence{
		Digest:     promotioncore.PromotionDigest(promotioncore.PrefixEvidence, pending.Outcome.Receipt.ReceiptID, pending.Outcome.Receipt.Digest, pending.Candidate.ID),
		ReceiptIDs: []string{pending.Outcome.Receipt.ReceiptID},
		GatePassed: pending.Outcome.Verdict.Passed,
		Coverage:   len(pending.Outcome.Cases),
	}
	deciderType := promotioncore.PrincipalType(strings.TrimSpace(appr.ResolvedByType))
	if deciderType == "" {
		deciderType = promotioncore.PrincipalUser
	}
	decider := promotioncore.Principal{ID: appr.ResolvedBy, Type: deciderType}
	decisionRecord := &promotioncore.Decision{
		DecisionID:     promotiondecision.DecisionDigest(subject, decider, evidence.Digest, now),
		CandidateID:    pending.Candidate.ID,
		DecidedBy:      decider,
		EvidenceDigest: evidence.Digest,
		Reason:         pending.Objective,
		DecidedAt:      now,
	}
	decisionRes, err := promotiondecision.DecidePromotion(subject, decisionRecord, evidence)
	if err != nil {
		return RSICycleRecord{}, true, err
	}
	o.mu.Lock()
	prevRev, _, _, err := o.commitPromotedCandidateLocked(ctx, pending.Candidate, pending.TargetID, pending.SourceRev, expectedRev, &pending.CycleRecord)
	if err != nil {
		o.mu.Unlock()
		return pending.CycleRecord, true, err
	}
	rec := pending.CycleRecord
	rec.WaitingApproval = false
	rec.DecisionID = decisionRes.DecisionID
	nextChampion := promotioncore.Champion{
		ID:         pending.TargetID,
		Version:    pending.SourceRev,
		Digest:     pending.Candidate.SnapshotHash,
		Generation: fmt.Sprintf("gen-%d", prevRev+1),
	}
	versionErr := o.recordChampionVersion(pending.TargetID, nextChampion.Version, nextChampion.Digest)
	rec.Promoted = true
	rec.PreviousRevision = prevRev
	rec.ChampionRevision = o.championTable.CurrentRevision()
	rec.Champion = nextChampion
	o.cycleHistory = append(o.cycleHistory, rec)
	persistErr := o.persistStateLocked()
	if persistErr != nil {
		o.persistenceError = persistErr.Error()
	}
	o.mu.Unlock()
	traceErr := o.recordCycleTraceAndMemory(ctx, pending.Candidate, rec, nil, true)
	return rec, true, errors.Join(versionErr, persistErr, traceErr)
}
