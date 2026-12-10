package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
	"github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	"github.com/u-ai/backend/internal/extension/kernel/dev_mode"
	"github.com/u-ai/backend/internal/interaction"
)

type rsiCapabilityProvisioner struct {
	o *rsiOrchestrator
}

func newRSICapabilityProvisioner(o *rsiOrchestrator) *rsiCapabilityProvisioner {
	return &rsiCapabilityProvisioner{o: o}
}

func (p *rsiCapabilityProvisioner) Provision(ctx context.Context, request acquisition.CandidateProvisioningRequest) (*acquisition.CandidateProvisioningOutcome, error) {
	spec := request.Spec
	buildLog := ""
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(spec.Manifest)) == "" || strings.TrimSpace(spec.EntryCode) == "" {
		return nil, fmt.Errorf("rsi: capability %s requires manifest and entry code", spec.CapabilityID)
	}

	authorID := strings.TrimSpace(spec.AuthorID)
	if authorID == "" {
		authorID = "candidate-builder"
	}

	buildWorkspace := interaction.NewEvolutionBuildWorkspace()
	if p.o.evolutionWorkspace != nil {
		buildWorkspace = p.o.evolutionWorkspace
	}
	cand, err := interaction.NewEvolutionPluginBuilder(buildWorkspace).Build(interaction.EvolutionProposal{
		ID:     fmt.Sprintf("acq-%d", time.Now().UTC().UnixNano()),
		Kind:   interaction.EvolutionTargetKindPlugin,
		Target: string(spec.CapabilityID),
	}, interaction.CandidateSnapshot{
		Target:   string(spec.CapabilityID),
		Revision: spec.Version,
		Payload: map[string]string{
			"kind":         "plugin",
			"manifestJson": string(spec.Manifest),
			"entryCode":    spec.EntryCode,
		},
	})
	if err != nil {
		return nil, err
	}
	if err := interaction.ValidateCandidateArtifact(buildWorkspace, cand); err != nil {
		return nil, err
	}
	snapshot, err := buildWorkspace.SnapshotPluginCandidate(cand)
	if err != nil {
		return nil, err
	}
	manifestBytes, ok := snapshot.Read(cand.ArtifactRef)
	if !ok {
		return nil, errors.New("rsi: candidate manifest missing from snapshot")
	}
	entryRef := strings.TrimSuffix(cand.ArtifactRef, "manifest.json") + cand.EntryPoint
	entryBytes, ok := snapshot.Read(entryRef)
	if !ok {
		return nil, errors.New("rsi: candidate entry missing from snapshot")
	}

	// 先做包完整性校验：摘要覆盖 manifest、入口代码与依赖锁，而不是只覆盖
	// manifest 字节；校验失败时不得登记候选或启动宿主。
	files := map[string][]byte{cand.EntryPoint: entryBytes}
	pkg, err := acquisition.NewCandidatePackage(spec.Namespace, spec.Name, spec.Version, spec.CapabilityID, manifestBytes, files, cand.EntryPoint, spec.DependencyLock)
	if err != nil {
		return nil, fmt.Errorf("rsi: candidate package validation failed: %w", err)
	}
	digest, err := pkg.Digest()
	if err != nil {
		return nil, fmt.Errorf("rsi: candidate package digest failed: %w", err)
	}

	registeredPlugin, err := p.o.kernelContainer.CandidateCatalog.Register(ctx, acquisition.CandidateSpec{
		Namespace:  spec.Namespace,
		Name:       spec.Name,
		Version:    spec.Version,
		Capability: string(spec.CapabilityID),
		Write:      spec.ReadWrite,
		Scope:      strings.TrimSpace(spec.Experiment.GoalID),
	})
	if err != nil {
		return nil, err
	}

	wsID := dev_mode.WorkspaceID("rsi-acq-" + cand.ID)
	extID := spec.Namespace + "/" + spec.Name
	handle, err := startRSIPluginCandidate(ctx, p.o.kernelContainer, rsiPluginCandidateSpec{
		WorkspaceID: wsID,
		ExtensionID: extID,
		Capability:  spec.CapabilityID,
		Manifest:    manifestBytes,
		EntryRef:    cand.EntryPoint,
		EntryCode:   entryBytes,
	})
	if err != nil {
		return nil, err
	}
	buildLog = "dev_mode:" + string(handle.RevisionID())
	discardCandidate := true
	defer func() {
		if discardCandidate {
			_ = handle.Discard(context.Background())
		}
	}()
	defer func() {
		_ = os.RemoveAll(handle.artifactDir)
	}()

	pluginCases, _, casesErr := p.o.productionPluginCases(ctx, cand, string(spec.CapabilityID))
	if casesErr != nil {
		return nil, casesErr
	}
	if len(pluginCases) == 0 {
		return nil, fmt.Errorf("rsi: no trusted or generated plugin contract cases for %s", spec.CapabilityID)
	}
	contractReceipt, err := handle.Verify(ctx, pluginCases)
	if err != nil {
		return nil, err
	}
	if !contractReceipt.PromotionEligible() {
		return nil, fmt.Errorf("rsi: capability candidate failed verification: verdict=%s passed=%d failed=%d negative=%d negativePassed=%d", contractReceipt.Verdict, contractReceipt.Passed, contractReceipt.Failed, contractReceipt.NegativeCases, contractReceipt.NegativePassed)
	}

	verifierID := strings.TrimSpace(spec.Verifier.VerifierID)
	if verifierID == "" {
		verifierID = "independent-verifier"
	}
	approverID := strings.TrimSpace(spec.Approval.ApproverID)
	if approverID == "" {
		approverID = "local-operator"
	}
	publisherID := strings.TrimSpace(spec.Approval.PublisherID)
	if publisherID == "" {
		publisherID = "local-operator"
	}
	evalReceipt := acquisition.EvaluationReceipt{
		ArtifactKey:    registeredPlugin.Key,
		ArtifactDigest: digest,
		VerifierID:     verifierID,
		Cases:          contractReceipt.Passed + contractReceipt.Failed,
		PassedCases:    contractReceipt.Passed,
		NegativeCases:  contractReceipt.NegativeCases,
		IssuedAt:       time.Now().UTC(),
	}
	artifact := acquisition.ArtifactRef{
		Key:      registeredPlugin.Key,
		AuthorID: authorID,
		Digest:   digest,
	}
	approval := acquisition.Approval{
		ApproverID: approverID,
		ApprovedAt: time.Now().UTC(),
	}
	pubReq, err := p.o.kernelContainer.CreationChain.Request(ctx, artifact, evalReceipt, approval)
	if err != nil {
		return nil, err
	}
	published, err := p.o.kernelContainer.CreationChain.Publish(ctx, pubReq.ID, publisherID)
	if err != nil {
		return nil, err
	}
	if err := p.o.kernelContainer.CreationChain.RecordVersion(artifact.Key, spec.Version, digest); err != nil {
		return nil, err
	}

	identity := acquisition.ArtifactIdentity{Namespace: spec.Namespace, Name: spec.Name, Version: spec.Version, ArtifactHash: digest}
	registry, keyID, err := p.resolveReleaseAuthority()
	if err != nil {
		return nil, err
	}
	sig, err := registry.Sign(identity, keyID)
	if err != nil {
		return nil, err
	}
	releaseRec, err := registry.Register(ctx, identity, sig)
	if err != nil {
		return nil, err
	}
	if err := registry.Publish(spec.Namespace, spec.Name, spec.Version); err != nil {
		return nil, err
	}
	releaseStatus := "published"
	if releaseRec.Revoked {
		releaseStatus = "revoked"
	}

	// 校验与发布签名完成后才进入 hidden staging；安装/绑定任一失败都会清理
	// hidden 记录与已登记未生效的 release record，旧 active/rollback 不受影响。
	store := p.packageSnapshotStore()
	if store == nil {
		return nil, errors.New("rsi: package snapshot store unavailable for capability package transaction")
	}
	staged, err := store.Stage(ctx, pkg, sig, registry.VerifyRelease)
	if err != nil {
		return nil, fmt.Errorf("rsi: stage capability package %s: %w", spec.Name, err)
	}
	abortStaged := func(cause error) error {
		return p.abortPackageStage(context.Background(), store, staged, registry, cause)
	}

	if err := handle.Promote(ctx); err != nil {
		return nil, abortStaged(err)
	}
	discardCandidate = false
	providerID, _, err := p.o.registerPromotedPluginProvider(ctx, cand, handle.CandidateID(), handle.RuntimeInstanceID(), digest, cand.EntryPoint)
	if err != nil {
		return nil, abortStaged(err)
	}
	promoted, err := store.Promote(ctx, staged.Key)
	if err != nil {
		return nil, abortStaged(fmt.Errorf("rsi: promote capability package %s: %w", spec.Name, err))
	}
	p.o.kernelContainer.InvalidateRouteState()

	outcome := &acquisition.CandidateProvisioningOutcome{
		CandidateID:    handle.CandidateID(),
		ArtifactDigest: digest,
		ReleaseStatus:  releaseStatus,
		Published:      true,
		ProviderID:     providerID,
		PluginKey:      registeredPlugin.Key,
		ReadOnly:       registeredPlugin.ReadOnly,
		PublishRequest: &published,
		ReplaySteps:    contractReceipt.Passed,
		VersionCount:   len(p.o.kernelContainer.CreationChain.Versions(artifact.Key)),
		BuildLog:       buildLog,
		WorkflowOutputs: map[string]string{
			"candidateId": handle.CandidateID(),
			"instanceId":  contractReceipt.InstanceID,
		},
		PackageDigest:       digest,
		PackageState:        string(promoted.State),
		PackageSnapshotKey:  promoted.Key,
		PackageSignatureKey: sig.KeyID,
	}
	if rollback, ok := store.RollbackSnapshot(spec.Namespace, spec.Name); ok {
		outcome.RollbackDigest = rollback.Digest
	}
	return outcome, nil
}

// abortPackageStage 清理已登记但未生效的包记录：移除 hidden 快照并撤销 release
// 注册，保留原始 cause（errors.Is 可命中），旧 active/rollback 不受影响。
func (p *rsiCapabilityProvisioner) abortPackageStage(ctx context.Context, store *acquisition.PackageSnapshotStore, staged acquisition.PackageSnapshot, registry *acquisition.ReleaseRegistry, cause error) error {
	if store == nil || staged.Key == "" {
		return cause
	}
	var cleanupErr error
	if abortErr := store.Abort(ctx, staged.Key); abortErr != nil && !errors.Is(abortErr, acquisition.ErrPackageSnapshotNotFound) {
		cleanupErr = errors.Join(cleanupErr, fmt.Errorf("rsi: abort staged package %s: %w", staged.Key, abortErr))
	}
	if registry != nil {
		if revokeErr := registry.Revoke(ctx, staged.Namespace, staged.Name, staged.Version, "rsi: capability package did not reach active state; registered release record cleaned"); revokeErr != nil && !errors.Is(revokeErr, acquisition.ErrReleaseNotRegistered) {
			cleanupErr = errors.Join(cleanupErr, fmt.Errorf("rsi: revoke unbound release %s/%s@%s: %w", staged.Namespace, staged.Name, staged.Version, revokeErr))
		}
	}
	if cleanupErr != nil {
		return errors.Join(cause, cleanupErr)
	}
	return cause
}

// packageSnapshotStore 返回既有 acquisition authority 持有的快照存储；生产与
// 普通 UI 状态面复用同一实例，不新建平行状态源。
func (p *rsiCapabilityProvisioner) packageSnapshotStore() *acquisition.PackageSnapshotStore {
	if p == nil || p.o == nil || p.o.kernelContainer == nil || p.o.kernelContainer.AcquisitionProvisioner == nil {
		return nil
	}
	return p.o.kernelContainer.AcquisitionProvisioner.PackageSnapshots()
}

func (p *rsiCapabilityProvisioner) resolveReleaseAuthority() (*acquisition.ReleaseRegistry, string, error) {
	if p.o == nil || p.o.kernelContainer == nil || p.o.kernelContainer.ReleaseRegistry == nil {
		return nil, "", fmt.Errorf("rsi: release authority is not configured: refusing to publish capability")
	}
	registry := p.o.kernelContainer.ReleaseRegistry
	keyID := registry.DefaultKeyID()
	if keyID == "" {
		return nil, "", fmt.Errorf("rsi: release authority has no trusted signing key: refusing to publish capability")
	}
	return registry, keyID, nil
}

func (p *rsiCapabilityProvisioner) Compensate(ctx context.Context, outcome acquisition.CandidateProvisioningOutcome) error {
	if p.o == nil || p.o.kernelContainer == nil || p.o.kernelContainer.CandidateMgr == nil {
		return fmt.Errorf("rsi: candidate manager unavailable for compensation")
	}
	candidateID := ""
	if outcome.WorkflowOutputs != nil {
		candidateID = outcome.WorkflowOutputs["candidateId"]
	}
	if candidateID == "" {
		candidateID = outcome.CandidateID
	}
	if candidateID == "" {
		return fmt.Errorf("rsi: provisioning outcome has no candidate identity to compensate")
	}
	return p.o.kernelContainer.CandidateMgr.DiscardCandidate(ctx, candidateID)
}

type simulationCapabilityProvisioner struct{}

func (simulationCapabilityProvisioner) Provision(_ context.Context, request acquisition.CandidateProvisioningRequest) (*acquisition.CandidateProvisioningOutcome, error) {
	candidateID := "simulation:" + request.Spec.Name
	return &acquisition.CandidateProvisioningOutcome{
		CandidateID:    candidateID,
		Published:      true,
		ProviderID:     capability.ProviderID("simulation." + string(request.Spec.CapabilityID)),
		PluginKey:      request.Spec.Namespace + "." + request.Spec.Name + "@" + request.Spec.Version,
		ReadOnly:       !request.Spec.ReadWrite,
		ReleaseStatus:  "simulation",
		ReceiptSummary: "simulation fixture; no real execution or publication",
		WorkflowOutputs: map[string]string{
			"candidateId": candidateID,
		},
	}, nil
}

func (simulationCapabilityProvisioner) Compensate(context.Context, acquisition.CandidateProvisioningOutcome) error {
	return nil
}
