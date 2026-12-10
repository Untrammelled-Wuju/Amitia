package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/agent_skill"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/domain"
	"github.com/u-ai/backend/internal/extension/kernel/lifecycle_manager"
	"github.com/u-ai/backend/internal/interaction"
)

const rsiSkillBindingHistoryLimit = 20

// promoteVerifiedSkillLocked 把已验证工作区中的 Skill 产物经现有安装事务
// （PreviewPackage → ConfirmPackagePreview → ExecutePackageInstall → Enable）
// 安装为现有 Agent Skill 扩展，并核对安装仓库与动态目录，而不是只核对摘要。
func (o *rsiOrchestrator) promoteVerifiedSkillLocked(ctx context.Context, cand interaction.EvolutionCandidate, targetID string, rec *RSICycleRecord) error {
	if o == nil {
		return errors.New("rsi: orchestrator unavailable")
	}
	spaceID := ""
	if rec != nil {
		spaceID = strings.TrimSpace(rec.SpaceID)
	}
	if spaceID == "" {
		return errors.New("rsi: campaign space is required for skill promotion")
	}
	if o.evolutionWorkspace == nil {
		return errors.New("rsi: evolution workspace unavailable for skill promotion")
	}
	prev, hasPrev := o.skillActiveBindings[targetID]
	if hasPrev && strings.TrimSpace(prev.ExtensionID) != "" {
		return fmt.Errorf("rsi: skill target %s already has promoted binding %s; version update path is not connected", targetID, prev.ExtensionID)
	}
	state, err := o.installVerifiedSkillLocked(ctx, cand, spaceID)
	if err != nil {
		return err
	}
	historyPrev := RSISkillBindingState{HasPrevious: false, TargetID: targetID, SpaceID: spaceID}
	if hasPrev {
		historyPrev = prev
	}
	o.skillBindingHistory[targetID] = append(o.skillBindingHistory[targetID], historyPrev)
	state.HasPrevious = hasPrev
	state.TargetID = targetID
	state.SpaceID = spaceID
	state.CandidateID = cand.ID
	state.ArtifactDigest = cand.ArtifactDigest
	state.ContractVersion = cand.ContractVersion
	state.SnapshotHash = cand.SnapshotHash
	o.skillActiveBindings[targetID] = state
	if rec != nil {
		rec.SkillBound = true
		rec.SkillVersion = state.Version
	}
	if o.kernelContainer != nil {
		o.kernelContainer.InvalidateRouteState()
	}
	return nil
}

// installVerifiedSkillLocked 物化候选产物、调用既有 ScopedSkillInstallPort，
// 随后核对 InstallationRepository 状态与 AgentSkillRuntime 可发现性；任一核对
// 失败都会补偿卸载本次刚安装的扩展，避免留下不可用绑定。
func (o *rsiOrchestrator) installVerifiedSkillLocked(ctx context.Context, cand interaction.EvolutionCandidate, spaceID string) (RSISkillBindingState, error) {
	if o.kernelContainer == nil || o.kernelContainer.AcquisitionSkillPort == nil {
		return RSISkillBindingState{}, errors.New("rsi: agent skill installer unavailable")
	}
	snapshot, err := o.evolutionWorkspace.SnapshotSkillCandidate(cand)
	if err != nil {
		return RSISkillBindingState{}, fmt.Errorf("rsi: snapshot promoted skill: %w", err)
	}
	rawSkill, ok := snapshot.Read(cand.ArtifactRef)
	if !ok || len(strings.TrimSpace(string(rawSkill))) == 0 {
		return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill artifact missing: %s", cand.ArtifactRef)
	}
	parsed, err := agent_skill.NewSkillParser().Parse(rawSkill)
	if err != nil {
		return RSISkillBindingState{}, fmt.Errorf("rsi: parse promoted skill: %w", err)
	}
	expectedInstructions := agent_skill.SanitizeInstructionText(parsed.InstructionsRaw)
	files := make(map[string][]byte, len(snapshot.Files()))
	for _, path := range snapshot.Files() {
		content, exists := snapshot.Read(path)
		if !exists {
			return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill artifact file missing: %s", path)
		}
		files[path] = content
	}
	extensionID, err := acquisition.InstallWorkspaceSkill(ctx, o.kernelContainer.AcquisitionSkillPort, spaceID, files)
	if err != nil {
		return RSISkillBindingState{}, err
	}
	compensate := func(cause error) (RSISkillBindingState, error) {
		if removeErr := o.removePromotedSkill(ctx, spaceID, extensionID); removeErr != nil {
			return RSISkillBindingState{}, errors.Join(cause, fmt.Errorf("rsi: compensation remove promoted skill %s: %w", extensionID, removeErr))
		}
		return RSISkillBindingState{}, cause
	}
	installation, err := o.kernelContainer.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(extensionID))
	if err != nil {
		return compensate(fmt.Errorf("rsi: verify promoted skill installation %s: %w", extensionID, err))
	}
	if installation.InstallationState != domain.InstallationStateInstalled {
		return compensate(fmt.Errorf("rsi: promoted skill installation %s state=%s", extensionID, installation.InstallationState))
	}
	service := o.kernelContainer.AgentSkillRuntime
	if service == nil {
		return compensate(errors.New("rsi: agent skill runtime unavailable after install"))
	}
	definition, err := service.GetInstalled(ctx, spaceID, extensionID)
	if err != nil {
		return compensate(fmt.Errorf("rsi: promoted skill is not discoverable: %w", err))
	}
	if definition.Name != strings.TrimSpace(fmt.Sprint(parsed.Fields["name"])) {
		return compensate(fmt.Errorf("rsi: promoted skill name=%q does not match workspace name=%q", definition.Name, fmt.Sprint(parsed.Fields["name"])))
	}
	if definition.Instructions.Text != expectedInstructions {
		return compensate(errors.New("rsi: promoted skill instructions do not match the verified workspace artifact"))
	}
	if !definition.Enabled {
		return compensate(fmt.Errorf("rsi: promoted skill %s is not enabled in scope %s", extensionID, spaceID))
	}
	if metadata, ok := parsed.Fields["metadata"].(map[string]any); ok {
		if version := strings.TrimSpace(fmt.Sprint(metadata["version"])); version != "" && definition.Version != version {
			return compensate(fmt.Errorf("rsi: promoted skill version=%q does not match workspace version=%q", definition.Version, version))
		}
	}
	available := service.Available(ctx, extensionkernel.InvocationScope{SpaceID: spaceID})
	discovered := false
	for _, item := range available {
		if item.ExtensionID == extensionID {
			discovered = true
			break
		}
	}
	if !discovered {
		return compensate(fmt.Errorf("rsi: promoted skill %s is not present in the dynamic directory", extensionID))
	}
	scope := string(definition.Scope)
	if scope == "" {
		scope = string(agent_skill.AgentSkillScopeGlobal)
	}
	return RSISkillBindingState{
		InstalledByRSI:  true,
		ExtensionID:     extensionID,
		Version:         definition.Version,
		PackageVersion:  definition.Version,
		Enabled:         definition.Enabled,
		Scope:           scope,
		SpaceID:         spaceID,
		ContractVersion: cand.ContractVersion,
		ArtifactDigest:  cand.ArtifactDigest,
		SnapshotHash:    cand.SnapshotHash,
	}, nil
}

const rsiSkillVerificationTracePrefix = "rsi-skill-verify:"

func (o *rsiOrchestrator) skillBindingSnapshot(targetID string) (RSISkillBindingState, bool) {
	if o == nil {
		return RSISkillBindingState{}, false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	state, ok := o.skillActiveBindings[targetID]
	return state, ok
}

func (o *rsiOrchestrator) storeSkillBindingSnapshot(targetID string, state RSISkillBindingState) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.skillActiveBindings == nil {
		o.skillActiveBindings = make(map[string]RSISkillBindingState)
	}
	o.skillActiveBindings[targetID] = state
}

func expectedPromotedSkillPackageVersion(ws *interaction.EvolutionBuildWorkspace, cand interaction.EvolutionCandidate) string {
	if ws != nil {
		snapshot, err := ws.SnapshotSkillCandidate(cand)
		if err == nil {
			if raw, ok := snapshot.Read(cand.ArtifactRef); ok {
				if parsed, parseErr := agent_skill.NewSkillParser().Parse(raw); parseErr == nil {
					if metadata, ok := parsed.Fields["metadata"].(map[string]any); ok {
						if version := strings.TrimSpace(fmt.Sprint(metadata["version"])); version != "" {
							return version
						}
					}
				}
			}
		}
	}
	return strings.TrimSpace(cand.TargetRevision)
}

// verifyPromotedSkillLive 核对安装仓库中的实际包版本、启用状态与目标 scope 的
// 可发现性。applied=false 表示目标上没有该候选的绑定（漂移或未应用），不触发回滚。
func (o *rsiOrchestrator) verifyPromotedSkillLive(ctx context.Context, targetID string, cand interaction.EvolutionCandidate) (RSISkillBindingState, bool, error) {
	binding, ok := o.skillBindingSnapshot(targetID)
	if !ok || !binding.InstalledByRSI || strings.TrimSpace(binding.ExtensionID) == "" {
		return RSISkillBindingState{}, false, nil
	}
	if strings.TrimSpace(binding.CandidateID) != strings.TrimSpace(cand.ID) ||
		strings.TrimSpace(binding.TargetID) != strings.TrimSpace(targetID) ||
		(strings.TrimSpace(binding.SnapshotHash) != "" && binding.SnapshotHash != cand.SnapshotHash) {
		return RSISkillBindingState{}, false, nil
	}
	if o.kernelContainer == nil || o.kernelContainer.InstallationRepository == nil {
		return binding, true, errors.New("rsi: installation repository unavailable for skill verification")
	}
	service := o.kernelContainer.AgentSkillRuntime
	if service == nil {
		return binding, true, errors.New("rsi: agent skill runtime unavailable for skill verification")
	}
	installation, err := o.kernelContainer.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(binding.ExtensionID))
	if err != nil {
		return binding, true, fmt.Errorf("rsi: load promoted skill installation %s: %w", binding.ExtensionID, err)
	}
	if installation.InstallationState != domain.InstallationStateInstalled {
		return binding, true, fmt.Errorf("rsi: promoted skill installation %s state=%s", binding.ExtensionID, installation.InstallationState)
	}
	if installation.EnablementState != domain.EnablementEnabled {
		return binding, true, fmt.Errorf("rsi: promoted skill installation %s enablement=%s", binding.ExtensionID, installation.EnablementState)
	}
	packageVersion := strings.TrimSpace(installation.InstalledVersion.String())
	if packageVersion == "" || packageVersion == "0.0.0" {
		if raw, ok := installation.Metadata["version"].(string); ok {
			packageVersion = strings.TrimSpace(raw)
		}
	}
	if packageVersion == "" {
		return binding, true, fmt.Errorf("rsi: promoted skill installation %s has no package version", binding.ExtensionID)
	}
	if expected := expectedPromotedSkillPackageVersion(o.evolutionWorkspace, cand); expected != "" && packageVersion != expected {
		return binding, true, fmt.Errorf("rsi: promoted skill package version=%q does not match verified artifact version=%q", packageVersion, expected)
	}
	definition, err := service.GetInstalled(ctx, binding.SpaceID, binding.ExtensionID)
	if err != nil {
		return binding, true, fmt.Errorf("rsi: promoted skill is not discoverable: %w", err)
	}
	if strings.TrimSpace(definition.ExtensionID) != strings.TrimSpace(binding.ExtensionID) {
		return binding, true, fmt.Errorf("rsi: promoted skill identity drift binding=%s installed=%s", binding.ExtensionID, definition.ExtensionID)
	}
	if strings.TrimSpace(definition.Version) != packageVersion {
		return binding, true, fmt.Errorf("rsi: promoted skill definition version=%q does not match installation version=%q", definition.Version, packageVersion)
	}
	if !definition.Enabled {
		return binding, true, fmt.Errorf("rsi: promoted skill %s is disabled in scope %s", binding.ExtensionID, binding.SpaceID)
	}
	discovered := false
	for _, item := range service.Available(ctx, extensionkernel.InvocationScope{SpaceID: binding.SpaceID}) {
		if item.ExtensionID == binding.ExtensionID {
			discovered = true
			break
		}
	}
	if !discovered {
		return binding, true, fmt.Errorf("rsi: promoted skill %s is not present in the dynamic directory of scope %s", binding.ExtensionID, binding.SpaceID)
	}
	binding.PackageVersion = packageVersion
	binding.Enabled = true
	binding.Scope = string(definition.Scope)
	if binding.Scope == "" {
		binding.Scope = string(agent_skill.AgentSkillScopeGlobal)
	}
	if strings.TrimSpace(binding.Version) == "" {
		binding.Version = definition.Version
	}
	return binding, true, nil
}

func (o *rsiOrchestrator) activatePromotedSkillForVerification(ctx context.Context, scope extensionkernel.InvocationScope, definition agent_skill.AgentSkillDefinition) (extensionkernel.ActivatedSkill, error) {
	if facade := o.kernelContainer.ToolFacade; facade != nil {
		_, activated, activationErrors := facade.PrepareAgentSkillPrompt(ctx, scope, "$"+definition.Name)
		for _, item := range activated {
			if strings.EqualFold(item.Name, definition.Name) || item.ExtensionID == definition.ExtensionID {
				return item, nil
			}
		}
		if len(activationErrors) > 0 {
			return extensionkernel.ActivatedSkill{}, fmt.Errorf("rsi: normal skill runtime activation failed: %s", strings.Join(activationErrors, "; "))
		}
	}
	activation, err := o.kernelContainer.AgentSkillRuntime.Activate(ctx, scope, definition.Name, true)
	if err != nil {
		return extensionkernel.ActivatedSkill{}, fmt.Errorf("rsi: normal skill runtime activation failed: %w", err)
	}
	return activation, nil
}

func (o *rsiOrchestrator) readPromotedSkillSampleResource(ctx context.Context, scope extensionkernel.InvocationScope, definition agent_skill.AgentSkillDefinition) (string, string, error) {
	var selected *agent_skill.SkillResourceDescriptor
	for index := range definition.Resources {
		candidate := definition.Resources[index]
		if !candidate.Supported || candidate.Executable || !candidate.TextReadable {
			continue
		}
		selected = &definition.Resources[index]
		break
	}
	if selected == nil {
		return "", "", nil
	}
	output := o.kernelContainer.AgentSkillRuntime.ReadResource(ctx, scope, extensionkernel.ReadSkillResourceInput{
		Skill: definition.Name,
		Path:  selected.Path,
	})
	if output.Error != "" {
		return "", "", fmt.Errorf("rsi: promoted skill sample resource %s: %s", selected.Path, output.Error)
	}
	version := ""
	if selected.Metadata != nil {
		version = strings.TrimSpace(fmt.Sprint(selected.Metadata["version"]))
	}
	if version == "" || version == "<nil>" {
		version = output.SHA256
	}
	return output.Path, version, nil
}

// probePromotedSkillEffectiveness 用正常 Skill runtime 入口执行最小样例：先按
// 用户侧激活路径装载技能，再读取一个只读资源样本，取得 execution/资源版本证据。
func (o *rsiOrchestrator) probePromotedSkillEffectiveness(ctx context.Context, binding RSISkillBindingState, definition agent_skill.AgentSkillDefinition) (string, string, string, string, error) {
	scope := extensionkernel.InvocationScope{
		SpaceID:   binding.SpaceID,
		TraceID:   rsiSkillVerificationTracePrefix + binding.ExtensionID,
		RequestID: "rsi-skill-verify-" + binding.CandidateID,
	}
	defer o.kernelContainer.AgentSkillRuntime.EndRound(scope)
	activation, err := o.activatePromotedSkillForVerification(ctx, scope, definition)
	if err != nil {
		return "", "failed", "", "", err
	}
	resourcePath, resourceVersion, err := o.readPromotedSkillSampleResource(ctx, scope, definition)
	if err != nil {
		return activation.ActivationID, "failed", "", "", err
	}
	return activation.ActivationID, "succeeded", resourcePath, resourceVersion, nil
}

// verifyPromotedSkillEffectiveness 是 Skill 晋升的生效核验：真实安装状态、启用态、
// 可发现性与最小样例执行全部通过才写回证据；任一失败都按原版本恢复绑定。
func (o *rsiOrchestrator) verifyPromotedSkillEffectiveness(ctx context.Context, targetID string, cand interaction.EvolutionCandidate) (RSISkillBindingState, bool, error) {
	if o == nil {
		return RSISkillBindingState{}, false, errors.New("rsi: orchestrator unavailable")
	}
	binding, applied, err := o.verifyPromotedSkillLive(ctx, targetID, cand)
	if err != nil {
		return binding, true, o.rollbackFailedSkillPromotion(ctx, targetID, err)
	}
	if !applied {
		return RSISkillBindingState{}, false, nil
	}
	definition, err := o.kernelContainer.AgentSkillRuntime.GetInstalled(ctx, binding.SpaceID, binding.ExtensionID)
	if err != nil {
		return binding, true, o.rollbackFailedSkillPromotion(ctx, targetID, fmt.Errorf("rsi: reload promoted skill definition: %w", err))
	}
	executionID, status, resourcePath, resourceVersion, probeErr := o.probePromotedSkillEffectiveness(ctx, binding, definition)
	if probeErr != nil {
		return binding, true, o.rollbackFailedSkillPromotion(ctx, targetID, probeErr)
	}
	binding.ExecutionID = executionID
	binding.ExecutionStatus = status
	binding.ResourcePath = resourcePath
	binding.ResourceVersion = resourceVersion
	binding.VerifiedAt = time.Now().UTC().Format(time.RFC3339)
	o.storeSkillBindingSnapshot(targetID, binding)
	o.persistSkillBindingEvidence()
	return binding, true, nil
}

func (o *rsiOrchestrator) persistSkillBindingEvidence() {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := o.persistStateLocked(); err != nil {
		o.persistenceError = err.Error()
	}
}

// promotedSkillBusinessEvidence 为业务回执取得生效证据：已有同候选的成功证据时
// 只重新核对实时安装/启用/可发现性，避免重复执行最小样例；否则执行完整生效核验。
func (o *rsiOrchestrator) promotedSkillBusinessEvidence(ctx context.Context, targetID string, cand interaction.EvolutionCandidate) (RSISkillBindingState, error) {
	stored, ok := o.skillBindingSnapshot(targetID)
	if ok && stored.InstalledByRSI && strings.TrimSpace(stored.CandidateID) == strings.TrimSpace(cand.ID) &&
		strings.TrimSpace(stored.ExecutionID) != "" && stored.ExecutionStatus == "succeeded" &&
		strings.TrimSpace(stored.PackageVersion) != "" {
		live, applied, err := o.verifyPromotedSkillLive(ctx, targetID, cand)
		if err != nil {
			return live, o.rollbackFailedSkillPromotion(ctx, targetID, err)
		}
		if !applied {
			return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill binding does not match candidate %s", cand.ID)
		}
		live.ExecutionID = stored.ExecutionID
		live.ExecutionStatus = stored.ExecutionStatus
		live.ResourcePath = stored.ResourcePath
		live.ResourceVersion = stored.ResourceVersion
		live.VerifiedAt = stored.VerifiedAt
		return live, nil
	}
	state, applied, err := o.verifyPromotedSkillEffectiveness(ctx, targetID, cand)
	if err != nil {
		return state, err
	}
	if !applied {
		return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill binding does not match candidate %s", cand.ID)
	}
	return state, nil
}

func (o *rsiOrchestrator) rollbackFailedSkillPromotion(ctx context.Context, targetID string, cause error) error {
	if err := ctx.Err(); err != nil {
		return cause
	}
	o.mu.Lock()
	rollbackErr := o.rollbackPromotedSkillBindingLocked(targetID)
	o.mu.Unlock()
	if rollbackErr != nil {
		return errors.Join(cause, fmt.Errorf("rsi: rollback promoted skill after failed verification: %w", rollbackErr))
	}
	return cause
}

// rollbackPromotedSkillBindingLocked 撤销最近一次 Skill 晋升：先移除本次安装
// 的扩展；若存在可读取的上一版候选产物，则用同一安装事务恢复旧版本。
func (o *rsiOrchestrator) rollbackPromotedSkillBindingLocked(targetID string) error {
	history := o.skillBindingHistory[targetID]
	current, hasCurrent := o.skillActiveBindings[targetID]
	if len(history) == 0 {
		if !hasCurrent || strings.TrimSpace(current.ExtensionID) == "" {
			return fmt.Errorf("rsi: previous skill binding cannot be verified for %s", targetID)
		}
		if err := o.removePromotedSkill(context.Background(), current.SpaceID, current.ExtensionID); err != nil {
			return fmt.Errorf("rsi: remove unverifiable promoted skill %s: %w", current.ExtensionID, err)
		}
		delete(o.skillActiveBindings, targetID)
		return nil
	}
	prev := history[len(history)-1]
	var restore *interaction.EvolutionCandidate
	if strings.TrimSpace(prev.CandidateID) != "" && o.evolutionStore != nil {
		cand, err := o.evolutionStore.Get(prev.CandidateID)
		if err != nil {
			return fmt.Errorf("rsi: load previous skill candidate %s: %w", prev.CandidateID, err)
		}
		if o.evolutionWorkspace != nil {
			if _, err := o.evolutionWorkspace.SnapshotSkillCandidate(cand); err != nil {
				return fmt.Errorf("rsi: previous skill artifact unavailable for %s: %w", prev.CandidateID, err)
			}
		}
		restore = &cand
	}
	ctx := context.Background()
	if hasCurrent && strings.TrimSpace(current.ExtensionID) != "" {
		if err := o.removePromotedSkill(ctx, current.SpaceID, current.ExtensionID); err != nil {
			return fmt.Errorf("rsi: remove promoted skill %s: %w", current.ExtensionID, err)
		}
		delete(o.skillActiveBindings, targetID)
	}
	if restore != nil {
		state, err := o.installVerifiedSkillLocked(ctx, *restore, prev.SpaceID)
		if err != nil {
			return fmt.Errorf("rsi: restore previous skill %s: %w", prev.CandidateID, err)
		}
		state.HasPrevious = true
		state.TargetID = targetID
		state.CandidateID = restore.ID
		o.skillActiveBindings[targetID] = state
	}
	o.skillBindingHistory[targetID] = history[:len(history)-1]
	return nil
}

func (o *rsiOrchestrator) removePromotedSkill(ctx context.Context, spaceID, extensionID string) error {
	if o.kernelContainer == nil || o.kernelContainer.AcquisitionSkillPort == nil {
		return errors.New("rsi: agent skill installer unavailable")
	}
	if strings.TrimSpace(spaceID) == "" || strings.TrimSpace(extensionID) == "" {
		return errors.New("rsi: promoted skill target is incomplete")
	}
	if manager := o.kernelContainer.LifecycleManager; manager != nil {
		if _, err := manager.Execute(ctx, lifecycle_manager.LifecycleCommand{
			Kind:        lifecycle_manager.CmdDisable,
			ExtensionID: domain.ExtensionID(extensionID),
			SpaceID:     spaceID,
			Reason:      "rsi promoted skill rollback",
		}); err != nil {
			return fmt.Errorf("rsi: disable promoted skill %s before removal: %w", extensionID, err)
		}
	}
	return o.kernelContainer.AcquisitionSkillPort.RemoveSkillForSpace(ctx, spaceID, extensionID)
}

func trimSkillBindingHistory(history map[string][]RSISkillBindingState) map[string][]RSISkillBindingState {
	if history == nil {
		return nil
	}
	out := make(map[string][]RSISkillBindingState, len(history))
	for targetID, items := range history {
		out[targetID] = trimSliceTail(items, rsiSkillBindingHistoryLimit)
	}
	return out
}
