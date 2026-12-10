package acquisition

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/u-ai/backend/internal/extension/kernel/capability"
)

var ErrProvisioningUnavailable = errors.New("acquisition: candidate provisioning port is not configured")

type ExperimentRef struct {
	GoalID     string `json:"goalId,omitempty"`
	CampaignID string `json:"campaignId,omitempty"`
	SpaceID    string `json:"spaceId,omitempty"`
}

type ApprovalRef struct {
	ApproverID  string `json:"approverId,omitempty"`
	ApprovalID  string `json:"approvalId,omitempty"`
	PublisherID string `json:"publisherId,omitempty"`
}

type VerifierRef struct {
	VerifierID string `json:"verifierId,omitempty"`
}

type CandidateProvisioningSpec struct {
	Namespace    string                  `json:"namespace"`
	Name         string                  `json:"name"`
	Version      string                  `json:"version"`
	CapabilityID capability.CapabilityID `json:"capabilityId"`
	Manifest     json.RawMessage         `json:"manifest,omitempty"`
	EntryRef     string                  `json:"entryRef,omitempty"`
	EntryCode    string                  `json:"entryCode,omitempty"`
	// DependencyLock 是精确版本锁；存在时必须为 name->exactVersion 的 JSON 对象。
	DependencyLock json.RawMessage `json:"dependencyLock,omitempty"`
	Permissions    []string        `json:"permissions,omitempty"`
	ReadWrite      bool            `json:"readWrite,omitempty"`
	AuthorID       string          `json:"authorId,omitempty"`
	Experiment     ExperimentRef   `json:"experiment,omitempty"`
	Approval       ApprovalRef     `json:"approval,omitempty"`
	Verifier       VerifierRef     `json:"verifier,omitempty"`
}

func (s CandidateProvisioningSpec) validate() error {
	if s.Namespace == "" {
		return errors.New("acquisition: provisioning namespace is required")
	}
	if s.Name == "" {
		return errors.New("acquisition: provisioning name is required")
	}
	if s.Version == "" {
		return errors.New("acquisition: provisioning version is required")
	}
	if s.CapabilityID == "" {
		return errors.New("acquisition: provisioning capabilityId is required")
	}
	if err := ValidateDependencyLock(s.DependencyLock); err != nil {
		return err
	}
	return nil
}

func (s CandidateProvisioningSpec) digest() string {
	raw, err := json.Marshal(s)
	if err != nil {
		raw = []byte(s.Namespace + "\x00" + s.Name + "\x00" + s.Version + "\x00" + string(s.CapabilityID))
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type CandidateProvisioningOutcome struct {
	CandidateID         string                          `json:"candidateId,omitempty"`
	ArtifactDigest      string                          `json:"artifactDigest,omitempty"`
	ReleaseStatus       string                          `json:"releaseStatus,omitempty"`
	Published           bool                            `json:"published"`
	ProviderID          capability.ProviderID           `json:"providerId,omitempty"`
	ProviderInstanceIDs []capability.ProviderInstanceID `json:"providerInstanceIds,omitempty"`
	ReceiptSummary      string                          `json:"receiptSummary,omitempty"`

	PluginKey       string            `json:"pluginKey,omitempty"`
	ReadOnly        bool              `json:"readOnly,omitempty"`
	PublishRequest  *PublishRequest   `json:"publishRequest,omitempty"`
	ReplaySteps     int               `json:"replaySteps,omitempty"`
	VersionCount    int               `json:"versionCount,omitempty"`
	BuildLog        string            `json:"buildLog,omitempty"`
	WorkflowOutputs map[string]string `json:"workflowOutputs,omitempty"`

	// 以下是包完整性事务回执：完整摘要、签名绑定与 hidden/active/rollback 状态。
	PackageDigest       string `json:"packageDigest,omitempty"`
	PackageState        string `json:"packageState,omitempty"`
	PackageSnapshotKey  string `json:"packageSnapshotKey,omitempty"`
	PackageSignatureKey string `json:"packageSignatureKey,omitempty"`
	RollbackDigest      string `json:"rollbackDigest,omitempty"`
}

type CandidateProvisioningRequest struct {
	Spec CandidateProvisioningSpec `json:"spec"`
}

type CandidateProvisioningPort interface {
	Provision(ctx context.Context, request CandidateProvisioningRequest) (*CandidateProvisioningOutcome, error)
}

type ProvisioningCompensator interface {
	Compensate(ctx context.Context, outcome CandidateProvisioningOutcome) error
}

const provisioningMetadataKey = "provisioningSpec"

type ProvisionedInstaller struct {
	mu        sync.RWMutex
	port      CandidateProvisioningPort
	snapshots *PackageSnapshotStore
}

func NewProvisionedInstaller(port CandidateProvisioningPort) *ProvisionedInstaller {
	return &ProvisionedInstaller{port: port, snapshots: NewPackageSnapshotStore(nil)}
}

func (i *ProvisionedInstaller) SetPort(port CandidateProvisioningPort) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.port = port
}

// PackageSnapshots 返回安装器持有的包快照事务存储；生产接入与普通 UI 状态面
// 共用同一实例，不新建平行状态源。
func (i *ProvisionedInstaller) PackageSnapshots() *PackageSnapshotStore {
	if i == nil {
		return nil
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.snapshots
}

func (i *ProvisionedInstaller) SetSnapshotPersistence(persistence PackageSnapshotPersistence) {
	if i == nil {
		return
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	i.snapshots.SetPersistence(persistence)
}

// StageCandidatePackage 原子地把签名候选包写入 hidden staging，供安装事务在
// 真正 publish/promote 前暴露给消费者；冲突时不覆盖既有 active/rollback。
func (i *ProvisionedInstaller) StageCandidatePackage(ctx context.Context, pkg *CandidatePackage, signature ReleaseSignature, verify ReleaseSignatureVerifier) (PackageSnapshot, error) {
	store := i.PackageSnapshots()
	if store == nil {
		return PackageSnapshot{}, fmt.Errorf("%w: package snapshot store unavailable", ErrPackageSnapshotInvalid)
	}
	return store.Stage(ctx, pkg, signature, verify)
}

// PromoteCandidatePackage 把已验证安装的 hidden 快照提升为 active。
func (i *ProvisionedInstaller) PromoteCandidatePackage(ctx context.Context, key string) (PackageSnapshot, error) {
	store := i.PackageSnapshots()
	if store == nil {
		return PackageSnapshot{}, fmt.Errorf("%w: package snapshot store unavailable", ErrPackageSnapshotInvalid)
	}
	return store.Promote(ctx, key)
}

// AbortCandidatePackage 清理未生效的 hidden 记录，保留旧 active/rollback。
func (i *ProvisionedInstaller) AbortCandidatePackage(ctx context.Context, key string) error {
	store := i.PackageSnapshots()
	if store == nil {
		return fmt.Errorf("%w: package snapshot store unavailable", ErrPackageSnapshotInvalid)
	}
	return store.Abort(ctx, key)
}

// RollbackCandidatePackage 用真实 rollback 快照恢复版本，不重新构建。
func (i *ProvisionedInstaller) RollbackCandidatePackage(ctx context.Context, namespace, name string) (PackageSnapshot, error) {
	store := i.PackageSnapshots()
	if store == nil {
		return PackageSnapshot{}, fmt.Errorf("%w: package snapshot store unavailable", ErrPackageSnapshotInvalid)
	}
	return store.Rollback(ctx, namespace, name)
}

func (i *ProvisionedInstaller) Method() InstallMethod { return InstallProvisioned }

func (i *ProvisionedInstaller) currentPort() CandidateProvisioningPort {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.port
}

func provisioningSpecFromCandidate(candidate CapabilityCandidate) (CandidateProvisioningSpec, bool) {
	raw, ok := candidate.Metadata[provisioningMetadataKey]
	if !ok {
		return CandidateProvisioningSpec{}, false
	}
	switch spec := raw.(type) {
	case CandidateProvisioningSpec:
		return spec, true
	case *CandidateProvisioningSpec:
		if spec != nil {
			return *spec, true
		}
	case json.RawMessage:
		var decoded CandidateProvisioningSpec
		if err := json.Unmarshal(spec, &decoded); err == nil {
			return decoded, true
		}
	case []byte:
		var decoded CandidateProvisioningSpec
		if err := json.Unmarshal(spec, &decoded); err == nil {
			return decoded, true
		}
	case map[string]any:
		encoded, err := json.Marshal(spec)
		if err == nil {
			var decoded CandidateProvisioningSpec
			if err := json.Unmarshal(encoded, &decoded); err == nil {
				return decoded, true
			}
		}
	}
	return CandidateProvisioningSpec{}, false
}

func (i *ProvisionedInstaller) Install(ctx context.Context, candidate CapabilityCandidate, target DeploymentTarget) (InstalledCapability, error) {
	spec, ok := provisioningSpecFromCandidate(candidate)
	if !ok {
		return InstalledCapability{}, fmt.Errorf("acquisition: provisioned candidate %q has no provisioning spec", candidate.ID)
	}
	if err := spec.validate(); err != nil {
		return InstalledCapability{}, err
	}
	port := i.currentPort()
	if port == nil {
		return InstalledCapability{}, ErrProvisioningUnavailable
	}
	outcome, err := port.Provision(ctx, CandidateProvisioningRequest{Spec: spec})
	if err != nil {
		return InstalledCapability{}, err
	}
	if outcome == nil || !outcome.Published || outcome.ProviderID == "" {
		return InstalledCapability{}, fmt.Errorf("acquisition: provisioning candidate %q did not publish a bound provider (outcome=%+v)", spec.Name, outcome)
	}
	installed := InstalledCapability{
		Candidate:           candidate,
		Target:              target,
		CapabilityIDs:       []capability.CapabilityID{spec.CapabilityID},
		ProviderIDs:         []capability.ProviderID{outcome.ProviderID},
		ProviderInstanceIDs: append([]capability.ProviderInstanceID{}, outcome.ProviderInstanceIDs...),
		TransactionID:       "provision:" + spec.digest(),
		InstalledAt:         time.Now(),
		Provisioning:        outcome,
	}
	return installed, nil
}

func (i *ProvisionedInstaller) Rollback(ctx context.Context, installed InstalledCapability) error {
	if installed.Provisioning == nil {
		return fmt.Errorf("acquisition: provisioned candidate %q has no provisioning receipt to compensate", installed.Candidate.ID)
	}
	port := i.currentPort()
	if port == nil {
		return ErrProvisioningUnavailable
	}
	compensator, ok := port.(ProvisioningCompensator)
	if !ok {
		return fmt.Errorf("acquisition: provisioning port cannot compensate candidate %q", installed.Candidate.ID)
	}
	return compensator.Compensate(ctx, *installed.Provisioning)
}

func (i *ProvisionedInstaller) VerifyInstalledCapability(ctx context.Context, installed InstalledCapability) (bool, error) {
	if installed.Provisioning == nil {
		return false, nil
	}
	return installed.Provisioning.Published && len(installed.ProviderIDs) > 0, nil
}
