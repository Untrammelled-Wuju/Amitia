package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/extension/kernel/plugincontract"
	"github.com/u-ai/backend/internal/extension/kernel/runtime_supervisor"
	"github.com/u-ai/backend/internal/extension/kernel/update"
	"github.com/u-ai/backend/internal/interaction"
)

// rsiPluginCandidateSpec 是创建与优化两条入口共用的插件候选输入。两条路径
// 都必须经此物化、构建、启动、验证与晋升，不再各自实现一套分叉流程。
type rsiPluginCandidateSpec struct {
	WorkspaceID dev_mode.WorkspaceID
	ExtensionID string
	Capability  capability.CapabilityID
	Manifest    json.RawMessage
	EntryRef    string
	EntryCode   []byte
}

// rsiPluginCandidateHandle 持有宿主生成的真实候选身份与运行时实例。候选 ID、
// 实例 ID 全部来自 ProductionCandidateRunner / RuntimeSupervisor，调用方不得
// 用临时 ID 冒充，也不得在缺少健康实例时登记 Ready Provider。
type rsiPluginCandidateHandle struct {
	container          *extensionkernel.Container
	workspaceID        dev_mode.WorkspaceID
	extensionID        string
	artifactDir        string
	runner             *extensionkernel.ProductionCandidateRunner
	revisionID         dev_mode.RevisionID
	candidateID        string
	definitionHash     string
	instanceIDs        []string
	verifiedInstanceID string
	capability         capability.CapabilityID
}

func (h *rsiPluginCandidateHandle) RevisionID() dev_mode.RevisionID {
	if h == nil {
		return ""
	}
	return h.revisionID
}

func (h *rsiPluginCandidateHandle) CandidateID() string {
	if h == nil {
		return ""
	}
	return h.candidateID
}

func (h *rsiPluginCandidateHandle) DefinitionHash() string {
	if h == nil {
		return ""
	}
	return h.definitionHash
}

func (h *rsiPluginCandidateHandle) ExtensionID() string {
	if h == nil {
		return ""
	}
	return h.extensionID
}

func (h *rsiPluginCandidateHandle) RuntimeInstanceID() string {
	if h == nil {
		return ""
	}
	if strings.TrimSpace(h.verifiedInstanceID) != "" {
		return h.verifiedInstanceID
	}
	if len(h.instanceIDs) == 0 {
		return ""
	}
	return h.instanceIDs[len(h.instanceIDs)-1]
}

// reclaimStaleRSIWorkspace 回收同一扩展上一次 RSI 候选遗留的 DevMode 工作区
// 注册，解决「同包名升版工作区冲突 extension already has a workspace」。只回收
// rsi-evo-/rsi-acq- 前缀的 RSI 自有工作区；用户开发会话保留原有冲突错误，绝不
// 误删。宿主实例由 supervisor 的闲置回收链路处理，这里不伪造健康或停止状态。
func reclaimStaleRSIWorkspace(ctx context.Context, container *extensionkernel.Container, extensionID string) error {
	if container == nil || container.DevModeRegistry == nil {
		return nil
	}
	existing, err := container.DevModeRegistry.GetByExtension(dev_mode.ExtensionID(extensionID))
	if err != nil {
		return nil
	}
	workspaceID := string(existing.WorkspaceID)
	if !strings.HasPrefix(workspaceID, "rsi-evo-") && !strings.HasPrefix(workspaceID, "rsi-acq-") {
		return nil
	}
	if err := container.DevModeRegistry.Remove(existing.WorkspaceID); err != nil {
		return fmt.Errorf("remove stale RSI workspace %s for %s: %w", existing.WorkspaceID, extensionID, err)
	}
	log.Printf("[rsi] reclaimed stale dev workspace %s for extension %s before candidate start", existing.WorkspaceID, extensionID)
	return nil
}

// startRSIPluginCandidate 执行统一的构建→宿主启动事务：物化候选目录、注册
// DevMode 工作区、经 DevModePipeline 构建、由 ProductionCandidateRunner 真实
// 启动并登记到 CandidateMgr。任一步失败都会停止已启动实例、回滚代际与工作区，
// 保留原始错误链，绝不留下 Ready/Healthy 实例。
func startRSIPluginCandidate(ctx context.Context, container *extensionkernel.Container, spec rsiPluginCandidateSpec) (*rsiPluginCandidateHandle, error) {
	if container == nil {
		return nil, fmt.Errorf("rsi: plugin candidate transaction requires a kernel container")
	}
	if container.DevModeRegistry == nil || container.DevModePipeline == nil ||
		container.RuntimeSupervisor == nil || container.CandidateMgr == nil ||
		container.ContributionInstaller == nil || container.UpdateGenerationMgr == nil {
		return nil, fmt.Errorf("rsi: plugin candidate transaction is not connected")
	}
	if strings.TrimSpace(string(spec.Manifest)) == "" || len(strings.TrimSpace(string(spec.EntryCode))) == 0 {
		return nil, fmt.Errorf("rsi: plugin candidate requires manifest and entry code")
	}
	if strings.TrimSpace(string(spec.WorkspaceID)) == "" {
		return nil, fmt.Errorf("rsi: plugin candidate requires workspace identity")
	}
	entryRef := strings.TrimSpace(spec.EntryRef)
	if entryRef == "" || filepath.IsAbs(entryRef) {
		return nil, fmt.Errorf("rsi: invalid plugin candidate entry %q", entryRef)
	}
	manifest, err := plugincontract.Parse(spec.Manifest)
	if err != nil {
		return nil, fmt.Errorf("rsi: parse plugin candidate manifest: %w", err)
	}
	manifestExtensionID := strings.TrimSpace(manifest.Plugin.ID)
	if manifestExtensionID == "" {
		return nil, fmt.Errorf("rsi: plugin candidate manifest missing plugin.id")
	}
	registryExtensionID := strings.TrimSpace(spec.ExtensionID)
	if registryExtensionID == "" {
		registryExtensionID = manifestExtensionID
	}

	artifactDir, err := os.MkdirTemp("", "rsi-plugin-candidate-*")
	if err != nil {
		return nil, fmt.Errorf("rsi: create plugin candidate dir: %w", err)
	}
	cleanupArtifactDir := true
	defer func() {
		if cleanupArtifactDir {
			_ = os.RemoveAll(artifactDir)
		}
	}()

	manifestPath := filepath.Join(artifactDir, "manifest.json")
	if err := os.WriteFile(manifestPath, spec.Manifest, 0o600); err != nil {
		return nil, fmt.Errorf("rsi: materialize plugin candidate manifest: %w", err)
	}
	entryPath := filepath.Join(artifactDir, entryRef)
	if err := os.MkdirAll(filepath.Dir(entryPath), 0o700); err != nil {
		return nil, fmt.Errorf("rsi: prepare plugin candidate entry dir: %w", err)
	}
	if err := os.WriteFile(entryPath, spec.EntryCode, 0o600); err != nil {
		return nil, fmt.Errorf("rsi: materialize plugin candidate entry: %w", err)
	}

	if err := reclaimStaleRSIWorkspace(ctx, container, registryExtensionID); err != nil {
		return nil, err
	}

	wsID := spec.WorkspaceID
	if _, err := container.DevModeRegistry.Register(ctx, dev_mode.RegisterWorkspaceInput{
		WorkspaceID:   wsID,
		ExtensionID:   dev_mode.ExtensionID(registryExtensionID),
		PathReference: artifactDir,
		ManifestPath:  manifestPath,
	}); err != nil {
		return nil, fmt.Errorf("rsi: register plugin candidate workspace: %w", err)
	}
	workspaceRegistered := true
	cleanup := func() {
		if workspaceRegistered {
			_ = container.DevModeRegistry.Remove(wsID)
		}
	}

	rev, err := container.DevModePipeline.BuildCandidate(ctx, wsID, dev_mode.BuildOptions{})
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("rsi: build plugin candidate: %w", err)
	}

	runner := extensionkernel.NewProductionCandidateRunner(
		container.RuntimeSupervisor,
		container.ContributionInstaller,
		container.UpdateGenerationMgr,
		container.CandidateMgr,
		artifactDir,
	)
	candidateID, err := runner.StartCandidate(ctx, wsID, rev)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("rsi: start plugin candidate: %w", err)
	}

	record, ok := container.CandidateMgr.GetCandidate(candidateID)
	if !ok || record == nil {
		cleanup()
		_ = container.CandidateMgr.DiscardCandidate(context.Background(), candidateID)
		return nil, fmt.Errorf("rsi: started plugin candidate %s missing from candidate manager", candidateID)
	}
	handle := &rsiPluginCandidateHandle{
		container:      container,
		workspaceID:    wsID,
		extensionID:    manifestExtensionID,
		artifactDir:    artifactDir,
		runner:         runner,
		revisionID:     rev.RevisionID,
		candidateID:    candidateID,
		definitionHash: rev.ArtifactHash,
		instanceIDs:    append([]string(nil), record.InstanceIDs...),
		capability:     spec.Capability,
	}
	if len(handle.instanceIDs) == 0 {
		cleanup()
		_ = container.CandidateMgr.DiscardCandidate(context.Background(), candidateID)
		return nil, fmt.Errorf("rsi: plugin candidate %s has no runtime instance", candidateID)
	}
	cleanupArtifactDir = false
	return handle, nil
}

// Verify 使用宿主实例执行独立用例；验证失败不改变候选状态，由调用方决定丢弃。
func (h *rsiPluginCandidateHandle) Verify(ctx context.Context, cases []acquisition.CandidateContractCase) (acquisition.CandidateExecutionReceipt, error) {
	if h == nil || h.runner == nil {
		return acquisition.CandidateExecutionReceipt{}, fmt.Errorf("rsi: plugin candidate handle is not initialized")
	}
	receipt, err := h.runner.VerifyCandidateContract(ctx, acquisition.CandidateContractRequest{
		CandidateID:    h.candidateID,
		DefinitionHash: h.definitionHash,
		Namespace:      h.extensionID,
		Capability:     string(h.capability),
		Cases:          cases,
	})
	if err == nil && strings.TrimSpace(receipt.InstanceID) != "" {
		h.verifiedInstanceID = receipt.InstanceID
	}
	return receipt, err
}

// Promote 走既有 CandidateMgr 健康检查与原子命名空间切换，只有真实健康实例才
// 能晋升为 promoted。
func (h *rsiPluginCandidateHandle) Promote(ctx context.Context) error {
	if h == nil || h.runner == nil {
		return fmt.Errorf("rsi: plugin candidate handle is not initialized")
	}
	if err := h.runner.HealthCheck(ctx, h.candidateID); err != nil {
		return fmt.Errorf("rsi: promote plugin candidate %s: %w", h.candidateID, err)
	}
	return nil
}

// Discard 清理未晋升候选的命名空间、实例、代际、DevMode 工作区与临时产物。
func (h *rsiPluginCandidateHandle) Discard(ctx context.Context) error {
	if h == nil {
		return nil
	}
	var errs []error
	if h.container != nil && h.container.CandidateMgr != nil && h.candidateID != "" {
		if err := h.discardCandidate(ctx); err != nil {
			errs = append(errs, fmt.Errorf("rsi: discard plugin candidate %s: %w", h.candidateID, err))
		}
	}
	if h.container != nil && h.container.DevModeRegistry != nil && h.workspaceID != "" {
		if err := h.container.DevModeRegistry.Remove(h.workspaceID); err != nil && !errors.Is(err, dev_mode.ErrWorkspaceNotFound) {
			errs = append(errs, fmt.Errorf("rsi: remove plugin candidate workspace %s: %w", h.workspaceID, err))
		}
	}
	if h.artifactDir != "" {
		if err := os.RemoveAll(h.artifactDir); err != nil {
			errs = append(errs, fmt.Errorf("rsi: remove plugin candidate artifact %s: %w", h.artifactDir, err))
		}
	}
	return errors.Join(errs...)
}

func (h *rsiPluginCandidateHandle) discardCandidate(ctx context.Context) error {
	if h == nil || h.container == nil || h.container.CandidateMgr == nil {
		return errors.New("rsi: candidate manager unavailable")
	}
	record, ok := h.container.CandidateMgr.GetCandidate(h.candidateID)
	if ok && record != nil && record.Status == extensionkernel.CandidateStatusPromoted {
		return h.stopPromotedCandidate(ctx, record)
	}
	return h.container.CandidateMgr.DiscardCandidate(ctx, h.candidateID)
}

func (h *rsiPluginCandidateHandle) stopPromotedCandidate(ctx context.Context, record *extensionkernel.CandidateRecord) error {
	var errs []error
	for _, instanceID := range record.InstanceIDs {
		if err := h.container.RuntimeSupervisor.Stop(ctx, instanceID, runtime_supervisor.StopReasonRollback); err != nil && !errors.Is(err, runtime_supervisor.ErrInstanceNotFound) {
			errs = append(errs, fmt.Errorf("rsi: stop promoted candidate instance %s: %w", instanceID, err))
			continue
		}
		verifyCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		snapshot, verifyErr := h.container.RuntimeSupervisor.GetInstance(verifyCtx, instanceID)
		cancel()
		if verifyErr == nil && snapshot.Actual != runtime_supervisor.ActualStopped && snapshot.Actual != runtime_supervisor.ActualFailed {
			errs = append(errs, fmt.Errorf("rsi: promoted candidate instance %s not stopped (state=%s)", instanceID, snapshot.Actual))
		}
	}
	if h.container.UpdateGenerationMgr != nil {
		generation, genErr := h.container.UpdateGenerationMgr.Get(ctx, string(record.ExtensionID), record.GenerationID)
		if genErr == nil && generation != nil {
			if generation.State == update.GenerationStateActive || generation.State == update.GenerationStateDraining {
				if err := h.container.UpdateGenerationMgr.DrainGeneration(ctx, string(record.ExtensionID), record.GenerationID); err != nil {
					errs = append(errs, fmt.Errorf("rsi: drain promoted candidate generation %s: %w", record.GenerationID, err))
				}
			}
			if len(errs) > 0 {
				if err := h.container.UpdateGenerationMgr.Transition(ctx, string(record.ExtensionID), record.GenerationID, update.GenerationStateFailed); err != nil {
					errs = append(errs, fmt.Errorf("rsi: fail promoted candidate generation %s: %w", record.GenerationID, err))
				}
			} else if err := h.container.UpdateGenerationMgr.StopGeneration(ctx, string(record.ExtensionID), record.GenerationID); err != nil {
				errs = append(errs, fmt.Errorf("rsi: stop promoted candidate generation %s: %w", record.GenerationID, err))
			}
		}
		if err := h.container.UpdateGenerationMgr.RemoveGeneration(ctx, string(record.ExtensionID), record.GenerationID); err != nil {
			errs = append(errs, fmt.Errorf("rsi: remove promoted candidate generation %s: %w", record.GenerationID, err))
		}
	}
	h.container.CandidateMgr.RemovePromotedRecord(h.candidateID)
	return errors.Join(errs...)
}

func (o *rsiOrchestrator) storePluginCandidate(candidateID string, handle *rsiPluginCandidateHandle) {
	if o == nil || strings.TrimSpace(candidateID) == "" || handle == nil {
		return
	}
	o.pluginCandidatesMu.Lock()
	defer o.pluginCandidatesMu.Unlock()
	if o.pluginCandidates == nil {
		o.pluginCandidates = make(map[string]*rsiPluginCandidateHandle)
	}
	o.pluginCandidates[candidateID] = handle
}

func (o *rsiOrchestrator) peekPluginCandidate(candidateID string) (*rsiPluginCandidateHandle, bool) {
	if o == nil {
		return nil, false
	}
	o.pluginCandidatesMu.Lock()
	defer o.pluginCandidatesMu.Unlock()
	handle, ok := o.pluginCandidates[strings.TrimSpace(candidateID)]
	if !ok || handle == nil {
		return nil, false
	}
	return handle, true
}

func (o *rsiOrchestrator) consumePluginCandidate(candidateID string) (*rsiPluginCandidateHandle, bool) {
	if o == nil {
		return nil, false
	}
	o.pluginCandidatesMu.Lock()
	defer o.pluginCandidatesMu.Unlock()
	handle, ok := o.peekPluginCandidateUnlocked(candidateID)
	if ok {
		delete(o.pluginCandidates, strings.TrimSpace(candidateID))
	}
	return handle, ok
}

// peekPluginCandidateUnlocked 调用方必须持有 pluginCandidatesMu。
func (o *rsiOrchestrator) peekPluginCandidateUnlocked(candidateID string) (*rsiPluginCandidateHandle, bool) {
	handle, ok := o.pluginCandidates[strings.TrimSpace(candidateID)]
	if !ok || handle == nil {
		return nil, false
	}
	return handle, true
}

func (o *rsiOrchestrator) resolvePluginRuntimeBinding(cand interaction.EvolutionCandidate) (string, string, string, bool) {
	handle, ok := o.peekPluginCandidate(cand.ID)
	if !ok || handle == nil {
		return "", "", "", false
	}
	return handle.CandidateID(), handle.DefinitionHash(), handle.ExtensionID(), true
}

// discardPluginCandidateForRejectedApproval 在插件晋升被拒绝时清理仍在隔离
// 命名空间运行的候选实例，避免留下无人消费的宿主进程。
func (o *rsiOrchestrator) discardPluginCandidateForRejectedApproval(ctx context.Context, rec RSIApprovalRecord) error {
	if o == nil || strings.TrimSpace(rec.PromotionJSON) == "" {
		return nil
	}
	var pending RSIPendingPromotion
	if err := json.Unmarshal([]byte(rec.PromotionJSON), &pending); err != nil {
		return fmt.Errorf("rsi: decode rejected promotion payload: %w", err)
	}
	handle, ok := o.consumePluginCandidate(pending.CycleRecord.CandidateID)
	if !ok || handle == nil {
		return nil
	}
	return handle.Discard(ctx)
}

// startEvolutionPluginCandidate 让普通插件进化走与创建入口完全相同的构建、
// 宿主启动与登记事务，返回的宿主候选身份供评估与最终晋升绑定使用。
func (o *rsiOrchestrator) startEvolutionPluginCandidate(ctx context.Context, cand interaction.EvolutionCandidate) (*rsiPluginCandidateHandle, error) {
	if o == nil || o.kernelContainer == nil {
		return nil, fmt.Errorf("rsi: kernel container unavailable for plugin evolution")
	}
	if o.evolutionWorkspace == nil {
		return nil, fmt.Errorf("rsi: evolution workspace unavailable for plugin candidate %s", cand.ID)
	}
	snapshot, err := o.evolutionWorkspace.SnapshotPluginCandidate(cand)
	if err != nil {
		return nil, fmt.Errorf("rsi: snapshot plugin candidate %s: %w", cand.ID, err)
	}
	rawManifest, ok := snapshot.Read(cand.ArtifactRef)
	if !ok || len(strings.TrimSpace(string(rawManifest))) == 0 {
		return nil, fmt.Errorf("rsi: plugin candidate manifest missing from snapshot: %s", cand.ArtifactRef)
	}
	entryRef := strings.TrimSuffix(cand.ArtifactRef, "manifest.json") + cand.EntryPoint
	rawEntry, ok := snapshot.Read(entryRef)
	if !ok || len(strings.TrimSpace(string(rawEntry))) == 0 {
		return nil, fmt.Errorf("rsi: plugin candidate entry missing from snapshot: %s", entryRef)
	}
	handle, err := startRSIPluginCandidate(ctx, o.kernelContainer, rsiPluginCandidateSpec{
		WorkspaceID: dev_mode.WorkspaceID("rsi-evo-" + cand.ID),
		Manifest:    rawManifest,
		EntryRef:    cand.EntryPoint,
		EntryCode:   rawEntry,
	})
	if err != nil {
		return nil, err
	}
	o.storePluginCandidate(cand.ID, handle)
	return handle, nil
}
