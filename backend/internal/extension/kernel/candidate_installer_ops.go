package kernel

import (
	"context"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/domain"
)

func (i *TypedContributionInstaller) RegisterCandidateContributions(
	ctx context.Context,
	candidateID string,
	extID domain.ExtensionID,
	instanceIDs []string,
	generationID string,
	generation int64,
	contribs []domain.ContributionDefinition,
	definitionHash string,
	artifactPath string,
) error {
	if i == nil || i.container == nil {
		return fmt.Errorf("contribution-installer: container not attached")
	}
	if i.candidateNS == nil {
		return fmt.Errorf("contribution-installer: candidate namespace not configured")
	}
	if candidateID == "" {
		return fmt.Errorf("contribution-installer: candidateID is required")
	}

	for _, contrib := range contribs {
		if _, err := i.buildInstallOp(ctx, contrib, generation); err != nil {
			return fmt.Errorf("contribution-installer: validate candidate contribution %s: %w", contrib.ID, err)
		}
	}

	keys := make([]CandidateKey, 0, len(contribs))
	for _, contrib := range contribs {
		keys = append(keys, CandidateKey{
			ExtensionID:         string(contrib.ExtensionID),
			ModuleID:            string(contrib.ModuleID),
			CandidateGeneration: generation,
			ContributionID:      string(contrib.ID),
			DefinitionHash:      definitionHash,
		})
	}

	entry := &CandidateNamespaceEntry{
		CandidateID:    candidateID,
		ExtensionID:    extID,
		InstanceIDs:    instanceIDs,
		GenerationID:   generationID,
		Generation:     generation,
		Keys:           keys,
		Contribs:       contribs,
		DefinitionHash: definitionHash,
		ArtifactPath:   artifactPath,
		RegisteredAt:   time.Now().UTC(),
	}

	if err := i.candidateNS.Store(entry); err != nil {
		return fmt.Errorf("contribution-installer: store candidate %s in namespace: %w", candidateID, err)
	}

	log.Printf("[contribution-installer] registered %d candidate contributions for %s in isolated namespace (candidate=%s, generation=%d)",
		len(contribs), extID, candidateID, generation)
	return nil
}

func (i *TypedContributionInstaller) ValidateCandidateContributions(ctx context.Context, candidateID string) error {
	if i == nil || i.container == nil {
		return fmt.Errorf("contribution-installer: container not attached")
	}
	if i.candidateNS == nil {
		return fmt.Errorf("contribution-installer: candidate namespace not configured")
	}

	entry, ok := i.candidateNS.Load(candidateID)
	if !ok {
		return fmt.Errorf("contribution-installer: candidate %s not found in namespace", candidateID)
	}

	for _, contrib := range entry.Contribs {
		if _, err := i.buildInstallOp(ctx, contrib, entry.Generation); err != nil {
			return fmt.Errorf("contribution-installer: validate candidate contribution %s: %w", contrib.ID, err)
		}
	}

	if err := i.candidateNS.MarkValidated(candidateID); err != nil {
		return fmt.Errorf("contribution-installer: mark candidate %s validated: %w", candidateID, err)
	}

	log.Printf("[contribution-installer] validated %d candidate contributions for %s (candidate=%s)",
		len(entry.Contribs), entry.ExtensionID, candidateID)
	return nil
}

func (i *TypedContributionInstaller) PromoteCandidateContributions(ctx context.Context, candidateID string) ([]string, error) {
	if i == nil || i.container == nil {
		return nil, fmt.Errorf("contribution-installer: container not attached")
	}
	if i.candidateNS == nil {
		return nil, fmt.Errorf("contribution-installer: candidate namespace not configured")
	}

	entry, ok := i.candidateNS.Load(candidateID)
	if !ok {
		return nil, fmt.Errorf("contribution-installer: candidate %s not found in namespace", candidateID)
	}

	if !i.candidateNS.IsValidated(candidateID) {
		return nil, fmt.Errorf("contribution-installer: candidate %s has not been validated", candidateID)
	}

	beforeScheduleIDs, _ := i.ListScheduleIDs(ctx, entry.ExtensionID)

	if err := i.InstallContributions(ctx, entry.Contribs, entry.Generation); err != nil {
		return nil, fmt.Errorf("contribution-installer: promote install for candidate %s: %w", candidateID, err)
	}
	if err := i.ActivateCandidateContributions(ctx, candidateID); err != nil {
		return nil, fmt.Errorf("contribution-installer: promote activate for candidate %s: %w", candidateID, err)
	}
	// 激活态必须落到权威 ContributionRepository：进程重启后 kernel Recover 才能
	// 重放这些工具/Skill 定义，否则普通聊天将看不到已晋升的候选产物。
	if err := i.persistPromotedContributions(ctx, entry); err != nil {
		return nil, fmt.Errorf("contribution-installer: persist promoted contributions for candidate %s: %w", candidateID, err)
	}

	afterScheduleIDs, _ := i.ListScheduleIDs(ctx, entry.ExtensionID)
	beforeSet := make(map[string]bool, len(beforeScheduleIDs))
	for _, id := range beforeScheduleIDs {
		beforeSet[id] = true
	}
	newScheduleIDs := make([]string, 0)
	for _, id := range afterScheduleIDs {
		if !beforeSet[id] {
			newScheduleIDs = append(newScheduleIDs, id)
		}
	}

	log.Printf("[contribution-installer] promoted %d candidate contributions to production for %s (candidate=%s, generation=%d, newSchedules=%d) - namespace preserved for deferred cleanup",
		len(entry.Contribs), entry.ExtensionID, candidateID, entry.Generation, len(newScheduleIDs))
	return newScheduleIDs, nil
}

// ActivateCandidateContributions 把已安装到生产注册表的候选贡献切换为激活态：
// 工具定义启用并绑定扩展 scope，使普通聊天无需重启即可发现并调用；失败按原错误链
// 返回，由调用方回滚，绝不留下「已安装但未激活」的静默降级。
func (i *TypedContributionInstaller) ActivateCandidateContributions(ctx context.Context, candidateID string) error {
	if i == nil || i.container == nil {
		return fmt.Errorf("contribution-installer: container not attached")
	}
	if i.candidateNS == nil {
		return fmt.Errorf("contribution-installer: candidate namespace not configured")
	}
	entry, ok := i.candidateNS.Load(candidateID)
	if !ok {
		return fmt.Errorf("contribution-installer: candidate %s not found in namespace", candidateID)
	}
	ordered, err := orderContributionsForInstall(entry.Contribs)
	if err != nil {
		return fmt.Errorf("contribution-installer: order candidate contributions: %w", err)
	}
	for _, contrib := range ordered {
		if err := i.activateSingle(ctx, contrib, entry.Generation); err != nil {
			return fmt.Errorf("contribution-installer: activate candidate contribution %s: %w", contrib.ID, err)
		}
	}
	log.Printf("[contribution-installer] activated %d candidate contributions for %s (candidate=%s, generation=%d)",
		len(ordered), entry.ExtensionID, candidateID, entry.Generation)
	return nil
}

func (i *TypedContributionInstaller) RemoveCandidateNamespaceAfterCommit(ctx context.Context, candidateID string) error {
	if i == nil {
		return fmt.Errorf("contribution-installer: not initialized")
	}
	if i.candidateNS == nil {
		return nil
	}

	entry, ok := i.candidateNS.Load(candidateID)
	if !ok {
		return nil
	}

	i.candidateNS.Remove(candidateID)

	log.Printf("[contribution-installer] removed candidate %s from namespace after commit (ext=%s, contribs=%d)",
		candidateID, entry.ExtensionID, len(entry.Contribs))
	return nil
}

func (i *TypedContributionInstaller) DiscardCandidateNamespace(ctx context.Context, candidateID string) error {
	if i == nil {
		return fmt.Errorf("contribution-installer: not initialized")
	}
	if i.candidateNS == nil {
		return nil
	}

	entry, ok := i.candidateNS.Load(candidateID)
	if !ok {
		return nil
	}

	i.candidateNS.Remove(candidateID)

	log.Printf("[contribution-installer] discarded candidate %s from namespace (ext=%s, contribs=%d) - production untouched",
		candidateID, entry.ExtensionID, len(entry.Contribs))
	return nil
}

func (i *TypedContributionInstaller) IsCandidateRegistered(candidateID string) bool {
	if i == nil || i.candidateNS == nil {
		return false
	}
	return i.candidateNS.HasCandidate(candidateID)
}

func (i *TypedContributionInstaller) IsCandidateValidated(candidateID string) bool {
	if i == nil || i.candidateNS == nil {
		return false
	}
	return i.candidateNS.IsValidated(candidateID)
}

func (i *TypedContributionInstaller) ListNamespaceCandidates() []*CandidateNamespaceEntry {
	if i == nil || i.candidateNS == nil {
		return nil
	}
	return i.candidateNS.ListAll()
}

const (
	promotedContributionMarker     = "rsi.promoted"
	promotedCandidateIDMetadataKey = "rsi.promotedCandidateId"
)

// persistPromotedContributions 把已激活的候选贡献写入权威 ContributionRepository，
// 并打上 RSI 来源标记。写入失败按原错误链返回，由候选晋升事务中止并补偿，绝不
// 留下「内存已激活但重启后消失」的半应用状态。
func (i *TypedContributionInstaller) persistPromotedContributions(ctx context.Context, entry *CandidateNamespaceEntry) error {
	if i == nil || i.container == nil || i.container.ContributionRepository == nil {
		return nil
	}
	for _, contrib := range entry.Contribs {
		persisted := contrib
		metadata := make(map[string]any, len(contrib.Metadata)+2)
		for key, value := range contrib.Metadata {
			metadata[key] = value
		}
		metadata[promotedContributionMarker] = true
		if entry.CandidateID != "" {
			metadata[promotedCandidateIDMetadataKey] = entry.CandidateID
		}
		persisted.Metadata = metadata
		if err := i.container.ContributionRepository.PutContribution(ctx, persisted); err != nil {
			return fmt.Errorf("contribution-installer: put promoted contribution %s: %w", contrib.ID, err)
		}
	}
	return nil
}

func isPromotedContribution(contrib domain.ContributionDefinition) bool {
	if contrib.Metadata == nil {
		return false
	}
	switch value := contrib.Metadata[promotedContributionMarker].(type) {
	case bool:
		return value
	case string:
		return value == "true"
	default:
		return false
	}
}

// RecoverPromotedContributions 重放 RSI 候选晋升时持久化的贡献定义，使进程
// 重启后普通聊天仍可发现这些工具/Skill。只处理没有正式安装记录的扩展：有安装
// 记录的扩展由 Container.Recover 的既有安装/启用链路负责，避免双路径争抢同一
// 权威。运行宿主是否可用由 supervisor/路由实时探测决定，本方法不设置健康。
func (i *TypedContributionInstaller) RecoverPromotedContributions(ctx context.Context) ([]domain.ExtensionID, error) {
	if i == nil || i.container == nil || i.container.ContributionRepository == nil {
		return nil, nil
	}
	all, err := i.container.ContributionRepository.ListAllContributions(ctx)
	if err != nil {
		return nil, err
	}
	grouped := make(map[domain.ExtensionID]struct{})
	for _, contrib := range all {
		if !isPromotedContribution(contrib) {
			continue
		}
		if i.container.InstallationRepository != nil {
			if _, installErr := i.container.InstallationRepository.GetInstallation(ctx, contrib.ExtensionID); installErr == nil {
				continue
			}
		}
		grouped[contrib.ExtensionID] = struct{}{}
	}
	extensionIDs := make([]domain.ExtensionID, 0, len(grouped))
	for extensionID := range grouped {
		extensionIDs = append(extensionIDs, extensionID)
	}
	sort.Slice(extensionIDs, func(left, right int) bool { return extensionIDs[left] < extensionIDs[right] })
	recovered := make([]domain.ExtensionID, 0, len(extensionIDs))
	for _, extensionID := range extensionIDs {
		if err := i.ActivateContributions(ctx, extensionID); err != nil {
			return recovered, fmt.Errorf("contribution-installer: recover promoted contributions for %s: %w", extensionID, err)
		}
		recovered = append(recovered, extensionID)
	}
	if len(recovered) > 0 {
		log.Printf("[contribution-installer] recovered %d promoted contribution set(s) after restart: %v", len(recovered), recovered)
	}
	return recovered, nil
}
