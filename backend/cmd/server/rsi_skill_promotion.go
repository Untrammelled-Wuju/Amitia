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

func agentSkillInstalledContains(ctx context.Context, service *extensionkernel.AgentSkillRuntime, spaceID, extensionID string) (bool, error) {
	if service == nil {
		return false, errors.New("rsi: agent skill runtime unavailable")
	}
	for page := 1; ; page++ {
		items, total, err := service.Installed(ctx, spaceID, "", "", "", "", page, 100)
		if err != nil {
			return false, err
		}
		for _, item := range items {
			if item.ExtensionID == extensionID {
				return true, nil
			}
		}
		if len(items) == 0 || page*100 >= total {
			return false, nil
		}
	}
}

func (o *rsiOrchestrator) promotedSkillBindingLive(binding RSISkillBindingState, spaceID string) (bool, error) {
	if o.kernelContainer == nil || o.kernelContainer.InstallationRepository == nil || o.kernelContainer.AgentSkillRuntime == nil {
		return false, errors.New("rsi: installation repository or agent skill runtime unavailable")
	}
	extensionID := strings.TrimSpace(binding.ExtensionID)
	installation, err := o.kernelContainer.InstallationRepository.GetInstallation(context.Background(), domain.ExtensionID(extensionID))
	if err != nil {
		return false, err
	}
	if installation.InstallationState != domain.InstallationStateInstalled || installation.EnablementState != domain.EnablementEnabled {
		return false, fmt.Errorf("rsi: promoted skill %s installation state=%s enablement=%s", extensionID, installation.InstallationState, installation.EnablementState)
	}
	definition, err := o.kernelContainer.AgentSkillRuntime.GetInstalled(context.Background(), spaceID, extensionID)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(definition.ExtensionID) != extensionID {
		return false, fmt.Errorf("rsi: promoted skill identity drift binding=%s installed=%s", extensionID, definition.ExtensionID)
	}
	expectedVersion := strings.TrimSpace(binding.PackageVersion)
	if expectedVersion == "" {
		expectedVersion = strings.TrimSpace(binding.Version)
	}
	if expectedVersion != "" && definition.Version != expectedVersion {
		return false, fmt.Errorf("rsi: promoted skill version=%s does not match binding version=%s", definition.Version, expectedVersion)
	}
	discovered, listErr := agentSkillInstalledContains(context.Background(), o.kernelContainer.AgentSkillRuntime, spaceID, extensionID)
	if listErr != nil {
		return false, listErr
	}
	if !discovered {
		return false, fmt.Errorf("rsi: promoted skill %s is not present in the dynamic directory", extensionID)
	}
	return true, nil
}

// promoteVerifiedSkillLocked 把已验证工作区中的 Skill 产物经现有安装/更新事务
// 落地为 Agent Skill 扩展：首次晋升走 InstallWorkspaceSkill，已有真实绑定时走
// ExecutePackageUpdate 连续升版；两种路径都核对 InstallationRepository 与
// AgentSkillRuntime，失败时恢复上一个稳定版本或卸载本次安装。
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
	if hasPrev && strings.EqualFold(strings.TrimSpace(prev.CandidateID), strings.TrimSpace(cand.ID)) &&
		strings.TrimSpace(prev.ExtensionID) != "" &&
		(strings.TrimSpace(prev.SnapshotHash) == "" || strings.TrimSpace(prev.SnapshotHash) == strings.TrimSpace(cand.SnapshotHash)) {
		if live, _ := o.promotedSkillBindingLive(prev, spaceID); live {
			if rec != nil {
				rec.SkillBound = true
				rec.SkillVersion = prev.Version
			}
			return nil
		}
	}
	var upgrade *RSISkillBindingState
	if hasPrev && strings.TrimSpace(prev.ExtensionID) != "" {
		copied := prev
		upgrade = &copied
	}
	state, err := o.installVerifiedSkillLocked(ctx, cand, spaceID, upgrade)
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

// installVerifiedSkillLocked 物化候选产物并经既有 Skill 安装事务落地，随后核对
// InstallationRepository 状态与 AgentSkillRuntime 可发现性。upgrade 非空表示
// 目标是同一 Skill 的连续升版，必须复用 ExecutePackageUpdate，不得另起新扩展。
func (o *rsiOrchestrator) installVerifiedSkillLocked(ctx context.Context, cand interaction.EvolutionCandidate, spaceID string, upgrade *RSISkillBindingState) (state RSISkillBindingState, err error) {
	if o.kernelContainer == nil || o.kernelContainer.AcquisitionSkillPort == nil {
		return RSISkillBindingState{}, errors.New("rsi: agent skill installer unavailable")
	}
	files, parsed, err := o.promotedSkillArtifact(cand)
	if err != nil {
		return RSISkillBindingState{}, err
	}
	extensionID := ""
	updated := false
	var userLocks map[string]bool
	locksLoaded := false
	defer func() {
		if !locksLoaded {
			return
		}
		restoreExtensionID := extensionID
		if restoreExtensionID == "" && upgrade != nil {
			restoreExtensionID = upgrade.ExtensionID
		}
		restoreErr := o.restoreSkillUserLocks(context.Background(), spaceID, restoreExtensionID, userLocks)
		if restoreErr != nil {
			err = errors.Join(err, fmt.Errorf("rsi: restore promoted skill user lock for %s: %w", restoreExtensionID, restoreErr))
		}
	}()
	if upgrade != nil && strings.TrimSpace(upgrade.ExtensionID) != "" {
		installation, installErr := o.kernelContainer.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(upgrade.ExtensionID))
		if installErr == nil {
			if installation.InstallationState != domain.InstallationStateInstalled {
				return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill installation %s state=%s cannot be updated", upgrade.ExtensionID, installation.InstallationState)
			}
			service := o.kernelContainer.AgentSkillRuntime
			if service == nil {
				return RSISkillBindingState{}, errors.New("rsi: agent skill runtime unavailable for version update")
			}
			definition, defErr := service.GetInstalled(ctx, spaceID, upgrade.ExtensionID)
			if defErr != nil {
				return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill %s is not discoverable before update: %w", upgrade.ExtensionID, defErr)
			}
			if !strings.EqualFold(strings.TrimSpace(definition.Name), strings.TrimSpace(fmt.Sprint(parsed.Fields["name"]))) {
				return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill identity mismatch: installed=%s candidate=%s", definition.Name, fmt.Sprint(parsed.Fields["name"]))
			}
			userLocks, installErr = o.captureSkillUserLocks(ctx, spaceID, upgrade.ExtensionID)
			if installErr != nil {
				return RSISkillBindingState{}, fmt.Errorf("rsi: capture promoted skill user lock for %s: %w", upgrade.ExtensionID, installErr)
			}
			locksLoaded = true
			materialized, matErr := acquisition.MaterializeWorkspaceSkill(files)
			if matErr != nil {
				return RSISkillBindingState{}, matErr
			}
			defer materialized.Cleanup()
			if _, updateErr := o.kernelContainer.AcquisitionSkillPort.UpdateSkillForSpace(ctx, spaceID, upgrade.ExtensionID, materialized.Dir); updateErr != nil {
				return RSISkillBindingState{}, o.compensateFailedSkillUpgrade(*upgrade, updateErr)
			}
			extensionID = upgrade.ExtensionID
			updated = true
		} else if !errors.Is(installErr, domain.ErrInvalidExtensionID) {
			return RSISkillBindingState{}, fmt.Errorf("rsi: load promoted skill installation %s before update: %w", upgrade.ExtensionID, installErr)
		}
	}
	if !updated {
		extensionID, err = acquisition.InstallWorkspaceSkill(ctx, o.kernelContainer.AcquisitionSkillPort, spaceID, files)
		if err != nil {
			return RSISkillBindingState{}, err
		}
	}
	state, verifyErr := o.verifyInstalledSkillState(ctx, cand, spaceID, extensionID, parsed, upgrade == nil)
	if verifyErr != nil {
		if upgrade != nil {
			return RSISkillBindingState{}, o.compensateFailedSkillUpgrade(*upgrade, verifyErr)
		}
		if removeErr := o.removePromotedSkill(context.Background(), spaceID, extensionID); removeErr != nil {
			return RSISkillBindingState{}, errors.Join(verifyErr, fmt.Errorf("rsi: compensation remove promoted skill %s: %w", extensionID, removeErr))
		}
		return RSISkillBindingState{}, verifyErr
	}
	return state, nil
}

func (o *rsiOrchestrator) promotedSkillArtifact(cand interaction.EvolutionCandidate) (map[string][]byte, *agent_skill.ParsedSkill, error) {
	if o.evolutionWorkspace == nil {
		return nil, nil, errors.New("rsi: evolution workspace unavailable for skill promotion")
	}
	snapshot, err := o.evolutionWorkspace.SnapshotSkillCandidate(cand)
	if err != nil {
		return nil, nil, fmt.Errorf("rsi: snapshot promoted skill: %w", err)
	}
	rawSkill, ok := snapshot.Read(cand.ArtifactRef)
	if !ok || len(strings.TrimSpace(string(rawSkill))) == 0 {
		return nil, nil, fmt.Errorf("rsi: promoted skill artifact missing: %s", cand.ArtifactRef)
	}
	parsed, err := agent_skill.NewSkillParser().Parse(rawSkill)
	if err != nil {
		return nil, nil, fmt.Errorf("rsi: parse promoted skill: %w", err)
	}
	files := make(map[string][]byte, len(snapshot.Files()))
	for _, path := range snapshot.Files() {
		content, exists := snapshot.Read(path)
		if !exists {
			return nil, nil, fmt.Errorf("rsi: promoted skill artifact file missing: %s", path)
		}
		files[path] = content
	}
	return files, parsed, nil
}

func (o *rsiOrchestrator) verifyInstalledSkillState(ctx context.Context, cand interaction.EvolutionCandidate, spaceID, extensionID string, parsed *agent_skill.ParsedSkill, requireEnabled bool) (RSISkillBindingState, error) {
	expectedInstructions := agent_skill.SanitizeInstructionText(parsed.InstructionsRaw)
	installation, err := o.kernelContainer.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(extensionID))
	if err != nil {
		return RSISkillBindingState{}, fmt.Errorf("rsi: verify promoted skill installation %s: %w", extensionID, err)
	}
	if installation.InstallationState != domain.InstallationStateInstalled {
		return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill installation %s state=%s", extensionID, installation.InstallationState)
	}
	service := o.kernelContainer.AgentSkillRuntime
	if service == nil {
		return RSISkillBindingState{}, errors.New("rsi: agent skill runtime unavailable after install")
	}
	definition, err := service.GetInstalled(ctx, spaceID, extensionID)
	if err != nil {
		return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill is not discoverable: %w", err)
	}
	if definition.Name != strings.TrimSpace(fmt.Sprint(parsed.Fields["name"])) {
		return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill name=%q does not match workspace name=%q", definition.Name, fmt.Sprint(parsed.Fields["name"]))
	}
	if definition.Instructions.Text != expectedInstructions {
		return RSISkillBindingState{}, errors.New("rsi: promoted skill instructions do not match the verified workspace artifact")
	}
	if requireEnabled && !definition.Enabled {
		return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill %s is not enabled in scope %s", extensionID, spaceID)
	}
	if metadata, ok := parsed.Fields["metadata"].(map[string]any); ok {
		if version := strings.TrimSpace(fmt.Sprint(metadata["version"])); version != "" && definition.Version != version {
			return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill version=%q does not match workspace version=%q", definition.Version, version)
		}
	}
	discovered := false
	if requireEnabled {
		for _, item := range service.Available(ctx, extensionkernel.InvocationScope{SpaceID: spaceID}) {
			if item.ExtensionID == extensionID {
				discovered = true
				break
			}
		}
	} else {
		installed, listErr := agentSkillInstalledContains(ctx, service, spaceID, extensionID)
		if listErr != nil {
			return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill %s is not enumerable after update: %w", extensionID, listErr)
		}
		discovered = installed
	}
	if !discovered {
		return RSISkillBindingState{}, fmt.Errorf("rsi: promoted skill %s is not present in the dynamic directory", extensionID)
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

func (o *rsiOrchestrator) captureSkillUserLocks(ctx context.Context, spaceID, extensionID string) (map[string]bool, error) {
	if o.kernelContainer == nil || o.kernelContainer.Store == nil {
		return nil, nil
	}
	rows, err := o.kernelContainer.Store.DB().QueryContext(ctx,
		`SELECT skill_id, enabled FROM extension_agent_skill_overrides WHERE owner_space_id = ? AND skill_id LIKE ?`,
		spaceID, extensionID+":%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	locks := map[string]bool{}
	for rows.Next() {
		var skillID string
		var enabled int
		if err := rows.Scan(&skillID, &enabled); err != nil {
			return nil, err
		}
		locks[skillID] = enabled != 0
	}
	return locks, rows.Err()
}

func (o *rsiOrchestrator) restoreSkillUserLocks(ctx context.Context, spaceID, extensionID string, locks map[string]bool) error {
	if o.kernelContainer == nil || o.kernelContainer.Store == nil || len(locks) == 0 || strings.TrimSpace(extensionID) == "" {
		return nil
	}
	enabled := true
	for skillID, value := range locks {
		if !value {
			enabled = false
		}
		state := 0
		if value {
			state = 1
		}
		if _, err := o.kernelContainer.Store.DB().ExecContext(ctx,
			`INSERT INTO extension_agent_skill_overrides(owner_space_id,skill_id,enabled,updated_at) VALUES(?,?,?,?) ON CONFLICT(owner_space_id,skill_id) DO UPDATE SET enabled=excluded.enabled,updated_at=excluded.updated_at`,
			spaceID, skillID, state, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return err
		}
	}
	if service := o.kernelContainer.AgentSkillRuntime; service != nil {
		if err := service.SetEnabled(ctx, spaceID, extensionID, enabled); err != nil {
			return err
		}
	}
	return nil
}

func (o *rsiOrchestrator) compensateFailedSkillUpgrade(prev RSISkillBindingState, cause error) error {
	currentExtensionID := ""
	if current, ok := o.skillActiveBindings[prev.TargetID]; ok {
		currentExtensionID = current.ExtensionID
	}
	if restoreErr := o.restorePromotedSkillVersionLocked(context.Background(), prev.TargetID, prev, currentExtensionID); restoreErr != nil {
		return errors.Join(cause, fmt.Errorf("rsi: restore previous skill %s after failed update: %w", prev.CandidateID, restoreErr))
	}
	return cause
}

// restorePromotedSkillVersionLocked 把同一 Skill 恢复到 prev 指向的真实稳定版：
// 已安装的版本不符时先卸载当前安装，再用冻结产物重新安装；版本一致时只做核对。
func (o *rsiOrchestrator) restorePromotedSkillVersionLocked(ctx context.Context, targetID string, prev RSISkillBindingState, currentExtensionID string) error {
	if o.kernelContainer == nil || o.kernelContainer.AcquisitionSkillPort == nil {
		return errors.New("rsi: agent skill installer unavailable")
	}
	if strings.TrimSpace(prev.CandidateID) == "" {
		return fmt.Errorf("rsi: previous skill binding %s has no candidate identity", targetID)
	}
	if o.evolutionStore == nil {
		return errors.New("rsi: evolution store unavailable for skill rollback")
	}
	cand, err := o.evolutionStore.Get(prev.CandidateID)
	if err != nil {
		return fmt.Errorf("rsi: load previous skill candidate %s: %w", prev.CandidateID, err)
	}
	files, parsed, err := o.promotedSkillArtifact(cand)
	if err != nil {
		return err
	}
	spaceID := strings.TrimSpace(prev.SpaceID)
	if spaceID == "" {
		return fmt.Errorf("rsi: previous skill binding %s has no space identity", targetID)
	}
	extensionID := strings.TrimSpace(prev.ExtensionID)
	if extensionID == "" {
		extensionID = strings.TrimSpace(currentExtensionID)
	}
	if extensionID != "" {
		installation, installErr := o.kernelContainer.InstallationRepository.GetInstallation(ctx, domain.ExtensionID(extensionID))
		if installErr == nil {
			expectedVersion := ""
			if metadata, ok := parsed.Fields["metadata"].(map[string]any); ok {
				expectedVersion = strings.TrimSpace(fmt.Sprint(metadata["version"]))
			}
			actualVersion := strings.TrimSpace(installation.InstalledVersion.String())
			definition, defErr := o.kernelContainer.AgentSkillRuntime.GetInstalled(ctx, spaceID, extensionID)
			if defErr == nil && actualVersion == expectedVersion &&
				strings.EqualFold(strings.TrimSpace(definition.Name), strings.TrimSpace(fmt.Sprint(parsed.Fields["name"]))) &&
				definition.Instructions.Text == agent_skill.SanitizeInstructionText(parsed.InstructionsRaw) {
				state, verifyErr := o.verifyInstalledSkillState(ctx, cand, spaceID, extensionID, parsed, false)
				if verifyErr != nil {
					return verifyErr
				}
				state.HasPrevious = true
				state.TargetID = targetID
				state.CandidateID = cand.ID
				o.skillActiveBindings[targetID] = state
				return nil
			}
			if removeErr := o.removePromotedSkill(ctx, spaceID, extensionID); removeErr != nil {
				return fmt.Errorf("rsi: remove current skill %s before restoring %s: %w", extensionID, prev.CandidateID, removeErr)
			}
			newExtensionID, installSkillErr := acquisition.InstallWorkspaceSkill(ctx, o.kernelContainer.AcquisitionSkillPort, spaceID, files)
			if installSkillErr != nil {
				return fmt.Errorf("rsi: reinstall previous skill %s: %w", prev.CandidateID, installSkillErr)
			}
			extensionID = newExtensionID
			state, verifyErr := o.verifyInstalledSkillState(ctx, cand, spaceID, extensionID, parsed, false)
			if verifyErr != nil {
				return verifyErr
			}
			state.HasPrevious = true
			state.TargetID = targetID
			state.CandidateID = cand.ID
			state.SpaceID = spaceID
			o.skillActiveBindings[targetID] = state
			return nil
		} else if !errors.Is(installErr, domain.ErrInvalidExtensionID) {
			return fmt.Errorf("rsi: load promoted skill installation %s for rollback: %w", extensionID, installErr)
		}
	}
	newExtensionID, installErr := acquisition.InstallWorkspaceSkill(ctx, o.kernelContainer.AcquisitionSkillPort, spaceID, files)
	if installErr != nil {
		return fmt.Errorf("rsi: reinstall previous skill %s: %w", prev.CandidateID, installErr)
	}
	extensionID = newExtensionID
	state, err := o.verifyInstalledSkillState(ctx, cand, spaceID, extensionID, parsed, false)
	if err != nil {
		return err
	}
	state.HasPrevious = true
	state.TargetID = targetID
	state.CandidateID = cand.ID
	state.SpaceID = spaceID
	o.skillActiveBindings[targetID] = state
	return nil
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
	ctx := context.Background()
	if strings.TrimSpace(prev.CandidateID) != "" {
		if o.evolutionStore == nil {
			return fmt.Errorf("rsi: evolution store unavailable for skill rollback of %s", targetID)
		}
		if _, err := o.evolutionStore.Get(prev.CandidateID); err != nil {
			return fmt.Errorf("rsi: load previous skill candidate %s: %w", prev.CandidateID, err)
		}
		if err := o.restorePromotedSkillVersionLocked(ctx, targetID, prev, current.ExtensionID); err != nil {
			return fmt.Errorf("rsi: restore previous skill %s: %w", prev.CandidateID, err)
		}
	} else if hasCurrent && strings.TrimSpace(current.ExtensionID) != "" {
		if err := o.removePromotedSkill(ctx, current.SpaceID, current.ExtensionID); err != nil {
			return fmt.Errorf("rsi: remove promoted skill %s: %w", current.ExtensionID, err)
		}
		delete(o.skillActiveBindings, targetID)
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
