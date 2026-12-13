package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/scope"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
)

// reconcileRestoredState 在启动恢复完成后，以真实 Artifact/snapshot/binding
// 状态对账 champion：
//   - 实际绑定存在且与 champion 身份一致：不产生漂移；
//   - 实际绑定存在但与 champion 不一致：以实际绑定为准对齐 champion（aligned）；
//   - 实际绑定缺失：陈旧注册回退到上一个 champion/基线（fallback）；
//   - 绑定仍在但宿主/消费者/scope 无法核实：进入待核实（unverified），绝不静默
//     全量重建，也不凭历史健康记录自动复活。
//
// 调用方持有 o.mu；返回本次进程累计的漂移条目（含持久化的历史条目）。
func (o *rsiOrchestrator) reconcileRestoredState(ctx context.Context) []RSIRecoveryDrift {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	snapshot := o.championTable.Snapshot()
	for _, entry := range snapshot.Entries {
		if drift := o.reconcileChampionEntryLocked(ctx, entry); drift != nil {
			o.recoveryDrifts = append(o.recoveryDrifts, *drift)
		}
	}
	return append([]RSIRecoveryDrift(nil), o.recoveryDrifts...)
}

func (o *rsiOrchestrator) reconcileChampionEntryLocked(ctx context.Context, entry promotionlifecycle.ChampionEntry) *RSIRecoveryDrift {
	targetID := strings.TrimSpace(entry.Key)
	if targetID == "" {
		return nil
	}
	kind := o.promotionKindLocked(targetID)
	if kind == "" {
		// ensureBaselineChampionLocked 会写入 core.strategy 占位 champion；
		// 它不是真实晋升产物，没有权威绑定时直接跳过，不得误判为陈旧注册。
		if targetID == rsiProviderDefault && entry.Champion.Generation == "gen-0" {
			return nil
		}
		o.fallbackStaleChampionLocked(targetID, entry.Champion)
		return &RSIRecoveryDrift{
			TargetID: targetID, Kind: kind, ChampionVersion: entry.Champion.Version,
			ChampionDigest: entry.Champion.Digest, Outcome: RSIRecoveryOutcomeFallback,
			Reason:     "champion has no authoritative artifact/snapshot/binding after restart",
			ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
	}
	switch kind {
	case "toolranking":
		return o.reconcileToolRankingChampionLocked(entry.Champion)
	case "strategy":
		return o.reconcileStrategyChampionLocked(ctx, entry.Champion)
	case "plugin":
		return o.reconcilePluginChampionLocked(ctx, entry.Champion)
	case "skill":
		return o.reconcileSkillChampionLocked(ctx, entry.Champion)
	default:
		return nil
	}
}

func (o *rsiOrchestrator) reconcileToolRankingChampionLocked(champ promotioncore.Champion) *RSIRecoveryDrift {
	active := o.toolRankingActive
	if active == nil {
		o.fallbackStaleChampionLocked(champ.ID, champ)
		return &RSIRecoveryDrift{
			TargetID: champ.ID, Kind: "toolranking", ChampionVersion: champ.Version,
			ChampionDigest: champ.Digest, Outcome: RSIRecoveryOutcomeFallback,
			Reason:     "restored tool ranking binding missing",
			ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
	}
	if o.kernelContainer != nil && o.kernelContainer.ToolFacade != nil && o.kernelContainer.ToolFacade.RankingPolicy() != nil {
		live := o.kernelContainer.ToolFacade.RankingPolicy().Snapshot()
		if live.Version != active.Snapshot.Version {
			return &RSIRecoveryDrift{
				TargetID: champ.ID, Kind: "toolranking", ChampionVersion: champ.Version,
				ChampionDigest: champ.Digest, ActualVersion: active.Version, ActualDigest: active.ChampionDigest,
				Outcome:    RSIRecoveryOutcomeUnverified,
				Reason:     fmt.Sprintf("ranking policy actual version=%q does not match restored binding version=%q", live.Version, active.Snapshot.Version),
				ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
			}
		}
	}
	if champ.Digest != "" && active.ChampionDigest != "" && champ.Digest != active.ChampionDigest {
		next := champ
		next.Version = active.ChampionVersion
		next.Digest = active.ChampionDigest
		if err := o.championTable.Switch(o.championTable.CurrentRevision(), next); err != nil {
			return &RSIRecoveryDrift{
				TargetID: champ.ID, Kind: "toolranking", ChampionVersion: champ.Version,
				ChampionDigest: champ.Digest, ActualVersion: active.Version, ActualDigest: active.ChampionDigest,
				Outcome:    RSIRecoveryOutcomeUnverified,
				Reason:     fmt.Sprintf("align tool ranking champion to actual binding failed: %v", err),
				ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
			}
		}
		return &RSIRecoveryDrift{
			TargetID: champ.ID, Kind: "toolranking", ChampionVersion: champ.Version,
			ChampionDigest: champ.Digest, ActualVersion: active.Version, ActualDigest: active.ChampionDigest,
			Outcome:    RSIRecoveryOutcomeAligned,
			Reason:     "champion digest does not match actual tool ranking binding; aligned to actual",
			ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
	}
	return nil
}

func (o *rsiOrchestrator) reconcileStrategyChampionLocked(ctx context.Context, champ promotioncore.Champion) *RSIRecoveryDrift {
	if o.strategyLoader == nil {
		return nil
	}
	version, snapshotHash, ok := o.activeStrategyBindingLocked(champ.ID)
	if !ok {
		o.fallbackStaleChampionLocked(champ.ID, champ)
		return &RSIRecoveryDrift{
			TargetID: champ.ID, Kind: "strategy", ChampionVersion: champ.Version,
			ChampionDigest: champ.Digest, Outcome: RSIRecoveryOutcomeFallback,
			Reason:     "restored strategy binding missing",
			ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
	}
	drift := &RSIRecoveryDrift{
		TargetID: champ.ID, Kind: "strategy", ChampionVersion: champ.Version,
		ChampionDigest: champ.Digest, ActualVersion: version, ActualDigest: snapshotHash,
		ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	identityMismatch := champ.Version != version ||
		(strings.TrimSpace(champ.Digest) != "" && strings.TrimSpace(snapshotHash) != "" && champ.Digest != snapshotHash)
	if identityMismatch {
		next := champ
		next.Version = version
		if strings.TrimSpace(snapshotHash) != "" {
			next.Digest = snapshotHash
		}
		if err := o.championTable.Switch(o.championTable.CurrentRevision(), next); err != nil {
			drift.Outcome = RSIRecoveryOutcomeUnverified
			drift.Reason = fmt.Sprintf("align strategy champion to actual binding failed: %v", err)
			return drift
		}
		drift.Outcome = RSIRecoveryOutcomeAligned
		drift.Reason = "champion identity does not match actual strategy binding; aligned to actual"
		return drift
	}
	if err := o.strategyLoader.VerifyConsumer(champ.ID); err != nil {
		drift.Outcome = RSIRecoveryOutcomeUnverified
		drift.Reason = fmt.Sprintf("strategy consumer re-check after restart failed: %v", err)
		return drift
	}
	return nil
}

func (o *rsiOrchestrator) reconcilePluginChampionLocked(ctx context.Context, champ promotioncore.Champion) *RSIRecoveryDrift {
	binding, ok := o.pluginActiveBindings[champ.ID]
	if !ok || strings.TrimSpace(binding.CandidateID) == "" {
		o.fallbackStaleChampionLocked(champ.ID, champ)
		_ = o.deregisterPromotedProvider(champ.ID)
		return &RSIRecoveryDrift{
			TargetID: champ.ID, Kind: "plugin", ChampionVersion: champ.Version,
			ChampionDigest: champ.Digest, Outcome: RSIRecoveryOutcomeFallback,
			Reason:     "restored plugin binding missing",
			ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
	}
	drift := &RSIRecoveryDrift{
		TargetID: champ.ID, Kind: "plugin", ChampionVersion: champ.Version,
		ChampionDigest: champ.Digest, ActualVersion: binding.ChampionVersion,
		ActualDigest: binding.SnapshotHash, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if champ.Digest != "" && binding.SnapshotHash != "" && champ.Digest != binding.SnapshotHash {
		next := champ
		next.Digest = binding.SnapshotHash
		if strings.TrimSpace(binding.ChampionVersion) != "" {
			next.Version = binding.ChampionVersion
		}
		if err := o.championTable.Switch(o.championTable.CurrentRevision(), next); err != nil {
			drift.Outcome = RSIRecoveryOutcomeUnverified
			drift.Reason = fmt.Sprintf("align plugin champion to actual binding failed: %v", err)
			return drift
		}
		drift.Outcome = RSIRecoveryOutcomeAligned
		drift.Reason = "champion identity does not match actual plugin binding; aligned to actual"
		return drift
	}
	live, reason, _ := o.promotedProviderLiveLocked(ctx, champ.ID, binding)
	if !live {
		// 探测未通过时不得把该注册继续当作可用 champion：注册与活跃镜像一起
		// 撤销，只保留可观测的待核实漂移，绝不用历史健康记录维持假象。
		_ = o.deregisterPromotedProvider(champ.ID)
		delete(o.pluginActiveBindings, champ.ID)
		drift.Outcome = RSIRecoveryOutcomeUnverified
		drift.Reason = reason
		return drift
	}
	if allowed, reason := o.promotedScopeAllowedLocked(ctx, champ.ID); !allowed {
		_ = o.deregisterPromotedProvider(champ.ID)
		delete(o.pluginActiveBindings, champ.ID)
		drift.Outcome = RSIRecoveryOutcomeUnverified
		drift.Reason = reason
		return drift
	}
	return nil
}

func (o *rsiOrchestrator) reconcileSkillChampionLocked(ctx context.Context, champ promotioncore.Champion) *RSIRecoveryDrift {
	binding, ok := o.skillActiveBindings[champ.ID]
	if !ok || strings.TrimSpace(binding.CandidateID) == "" {
		o.fallbackStaleChampionLocked(champ.ID, champ)
		return &RSIRecoveryDrift{
			TargetID: champ.ID, Kind: "skill", ChampionVersion: champ.Version,
			ChampionDigest: champ.Digest, Outcome: RSIRecoveryOutcomeFallback,
			Reason:     "restored skill binding missing",
			ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
	}
	if champ.Digest != "" && binding.SnapshotHash != "" && champ.Digest != binding.SnapshotHash {
		next := champ
		next.Digest = binding.SnapshotHash
		if strings.TrimSpace(binding.ChampionVersion) != "" {
			next.Version = binding.ChampionVersion
		}
		if err := o.championTable.Switch(o.championTable.CurrentRevision(), next); err != nil {
			return &RSIRecoveryDrift{
				TargetID: champ.ID, Kind: "skill", ChampionVersion: champ.Version,
				ChampionDigest: champ.Digest, ActualVersion: binding.ChampionVersion,
				ActualDigest: binding.SnapshotHash, Outcome: RSIRecoveryOutcomeUnverified,
				Reason:     fmt.Sprintf("align skill champion to actual binding failed: %v", err),
				ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
			}
		}
		return &RSIRecoveryDrift{
			TargetID: champ.ID, Kind: "skill", ChampionVersion: champ.Version,
			ChampionDigest: champ.Digest, ActualVersion: binding.ChampionVersion,
			ActualDigest: binding.SnapshotHash, Outcome: RSIRecoveryOutcomeAligned,
			Reason:     "champion identity does not match actual skill binding; aligned to actual",
			ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
	}
	live, reason := o.promotedSkillLiveLocked(ctx, champ.ID, binding)
	if !live {
		o.fallbackStaleChampionLocked(champ.ID, champ)
		delete(o.skillActiveBindings, champ.ID)
		return &RSIRecoveryDrift{
			TargetID: champ.ID, Kind: "skill", ChampionVersion: champ.Version,
			ChampionDigest: champ.Digest, ActualVersion: binding.Version,
			ActualDigest: binding.SnapshotHash, Outcome: RSIRecoveryOutcomeUnverified,
			Reason: reason, ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		}
	}
	return nil
}

func (o *rsiOrchestrator) promotedSkillLiveLocked(ctx context.Context, targetID string, binding RSISkillBindingState) (bool, string) {
	container := o.kernelContainer
	if container == nil || container.InstallationRepository == nil || container.AgentSkillRuntime == nil {
		return false, "rsi: installation repository or agent skill runtime unavailable for skill verification"
	}
	extensionID := strings.TrimSpace(binding.ExtensionID)
	if extensionID == "" {
		return false, "restored skill binding has no installation identity"
	}
	installation, err := container.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(extensionID))
	if err != nil {
		return false, fmt.Sprintf("restored skill installation %s unavailable: %v", extensionID, err)
	}
	if installation.InstallationState != domain.InstallationStateInstalled {
		return false, fmt.Sprintf("restored skill installation %s state=%s", extensionID, installation.InstallationState)
	}
	if installation.EnablementState != domain.EnablementEnabled {
		return false, fmt.Sprintf("restored skill installation %s enablement=%s", extensionID, installation.EnablementState)
	}
	packageVersion := strings.TrimSpace(installation.InstalledVersion.String())
	if packageVersion == "" || packageVersion == "0.0.0" {
		if raw, ok := installation.Metadata["version"].(string); ok {
			packageVersion = strings.TrimSpace(raw)
		}
	}
	if expected := strings.TrimSpace(binding.PackageVersion); expected != "" {
		if packageVersion == "" {
			return false, fmt.Sprintf("restored skill installation %s has no package version", extensionID)
		}
		if packageVersion != expected {
			return false, fmt.Sprintf("restored skill package version=%s does not match binding version=%s", packageVersion, expected)
		}
	}
	definition, err := container.AgentSkillRuntime.GetInstalled(ctx, binding.SpaceID, extensionID)
	if err != nil {
		return false, fmt.Sprintf("promoted skill is not discoverable after restart: %v", err)
	}
	if strings.TrimSpace(definition.ExtensionID) != extensionID {
		return false, fmt.Sprintf("promoted skill identity drift binding=%s installed=%s", extensionID, definition.ExtensionID)
	}
	if packageVersion != "" && definition.Version != packageVersion {
		return false, fmt.Sprintf("promoted skill definition version=%s does not match installation version=%s", definition.Version, packageVersion)
	}
	discovered, listErr := agentSkillInstalledContains(ctx, container.AgentSkillRuntime, binding.SpaceID, extensionID)
	if listErr != nil {
		return false, fmt.Sprintf("promoted skill %s is not enumerable after restart: %v", extensionID, listErr)
	}
	if !discovered {
		return false, fmt.Sprintf("promoted skill %s is not present in the dynamic directory of scope %s", extensionID, binding.SpaceID)
	}
	return true, ""
}

// fallbackStaleChampionLocked 把陈旧冠军回退到最近一次历史快照；没有历史时
// 已知目标回退到基线冠军。回退只影响 champion 表，不触碰真实业务绑定。
func (o *rsiOrchestrator) fallbackStaleChampionLocked(targetID string, champ promotioncore.Champion) {
	history := o.championHistory[targetID]
	if len(history) > 0 {
		prev := history[len(history)-1]
		if err := o.championTable.Switch(o.championTable.CurrentRevision(), prev); err == nil {
			o.championHistory[targetID] = history[:len(history)-1]
			return
		}
	}
	if seeded, ok := baselineChampionForTarget(targetID); ok {
		_ = o.championTable.Switch(o.championTable.CurrentRevision(), seeded)
	}
}

func (o *rsiOrchestrator) promotedProviderLiveLocked(ctx context.Context, targetID string, binding RSIPluginBindingState) (bool, string, *capability.CapabilityProviderDefinition) {
	container := o.kernelContainer
	if container == nil || container.CapabilityProviders == nil {
		return true, "", nil
	}
	var matched *capability.CapabilityProviderDefinition
	for _, def := range container.CapabilityProviders.ListByCapability(capability.ParseCapabilityID(targetID)) {
		if def != nil && def.Runtime.RuntimeID == binding.RuntimeInstanceID {
			copied := *def
			matched = &copied
			break
		}
	}
	if matched == nil {
		return false, "promoted provider definition does not point at persisted runtime instance", nil
	}
	if container.RuntimeSupervisor != nil {
		snapshot, err := container.RuntimeSupervisor.GetInstance(ctx, binding.RuntimeInstanceID)
		if err != nil {
			return false, fmt.Sprintf("host runtime instance unavailable after restart: %v", err), matched
		}
		// 重启对账只认可本次真实探测（R07-04 Probe 语义）：GetInstance 的
		// Health 是上一次探测留下的记录，宿主进程消失/重建后它可能是残影，
		// 绝不能凭它把已失效的 provider 重新标记为健康。
		prober, ok := container.RuntimeSupervisor.(promotedRuntimeProber)
		if !ok {
			return false, "host runtime supervisor does not support real health probe; persisted health record must not resurrect", matched
		}
		result := prober.Probe(ctx, snapshot.Identity.RuntimeDefinitionID)
		if result.SyncError != nil {
			return false, fmt.Sprintf("host runtime probe sync failed after restart: %v", result.SyncError), matched
		}
		for _, instance := range result.Instances {
			if instance.InstanceID != binding.RuntimeInstanceID {
				continue
			}
			if !instance.Stable ||
				(instance.Health != runtime_supervisor.HealthHealthy && instance.Health != runtime_supervisor.HealthDegraded) ||
				instance.Circuit == runtime_supervisor.CircuitOpen {
				return false, fmt.Sprintf(
					"host runtime probe did not verify bound instance: health=%s circuit=%s stable=%t",
					instance.Health, instance.Circuit, instance.Stable,
				), matched
			}
			return true, "", matched
		}
		return false, "host runtime probe did not report the bound instance", matched
	}
	return true, "", matched
}

// promotedRuntimeProber 是恢复对账可复用的真实宿主探测能力；*
// runtime_supervisor.DefaultSupervisor 满足它（R07-04），providerrouter 侧另有
// 只读调用，本处不修改其实现。
type promotedRuntimeProber interface {
	Probe(ctx context.Context, defID runtime_supervisor.DefinitionID) runtime_supervisor.ProbeResult
}

// promotedScopeAllowedLocked 只在存在显式 scope 绑定时做判断：有绑定且被拒
// 才记录授权漂移；没有任何绑定证据时保持既有可用语义，避免把「未登记」误判成
// 「已撤销」。这复用了内核 ScopeManager 的评估语义，不另建授权副本。
func (o *rsiOrchestrator) promotedScopeAllowedLocked(ctx context.Context, targetID string) (bool, string) {
	container := o.kernelContainer
	if container == nil || container.ScopeManager == nil {
		return true, ""
	}
	bindings, err := container.ScopeManager.ListBindings(ctx, scope.ScopeBindingFilter{SubjectType: scope.SubjectTool, SubjectID: targetID})
	if err != nil || len(bindings) == 0 {
		return true, ""
	}
	decision := container.ScopeManager.Evaluate(ctx, scope.ScopeEvaluationRequest{
		SubjectType: scope.SubjectTool,
		SubjectID:   targetID,
	})
	if decision.Allowed {
		return true, ""
	}
	reasons := make([]string, 0, len(decision.Reasons))
	for _, reason := range decision.Reasons {
		reasons = append(reasons, string(reason.Code))
	}
	return false, "scope/authorization re-check denied: " + strings.Join(reasons, ",")
}

// recordChampionBindingIdentity 在 champion 切换成功后，把冠军身份写回对应
// 绑定镜像，供下次重启对账比较。策略的权威身份由 strategyLoader.active 自身
// 表达，不在此处复制。
func (o *rsiOrchestrator) recordChampionBindingIdentity(targetID string, champ promotioncore.Champion) {
	if o == nil {
		return
	}
	switch o.promotionKindLocked(targetID) {
	case "toolranking":
		if o.toolRankingActive != nil {
			copied := *o.toolRankingActive
			copied.ChampionVersion = champ.Version
			copied.ChampionDigest = champ.Digest
			o.toolRankingActive = &copied
		}
	case "plugin":
		if binding, ok := o.pluginActiveBindings[targetID]; ok {
			binding.ChampionVersion = champ.Version
			o.pluginActiveBindings[targetID] = binding
		}
	case "skill":
		if binding, ok := o.skillActiveBindings[targetID]; ok {
			binding.ChampionVersion = champ.Version
			o.skillActiveBindings[targetID] = binding
		}
	}
}
