package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/u-ai/backend/internal/chat"
	coredecision "github.com/u-ai/backend/internal/decision"
	"github.com/u-ai/backend/internal/devicemesh/business"
	coreeval "github.com/u-ai/backend/internal/evaluation"
	coreexec "github.com/u-ai/backend/internal/execution"
	extensionkernel "github.com/u-ai/backend/internal/extension/kernel"
	"github.com/u-ai/backend/internal/extension/kernel/capability"
	acquisition "github.com/u-ai/backend/internal/extension/kernel/capability/acquisition"
	approvalexec "github.com/u-ai/backend/internal/extension/kernel/execution"
	"github.com/u-ai/backend/internal/interaction"
	coreknowledge "github.com/u-ai/backend/internal/knowledge"
	metapolicy "github.com/u-ai/backend/internal/meta/policy"
	promotioncore "github.com/u-ai/backend/internal/promotion/core"
	promotiondecision "github.com/u-ai/backend/internal/promotion/decision"
	promotionlifecycle "github.com/u-ai/backend/internal/promotion/lifecycle"
	coresystem "github.com/u-ai/backend/internal/system"
	"github.com/u-ai/backend/internal/workspace"
	"gorm.io/gorm"
)

const (
	rsiStateStorageKey = "rsi.runtime.state.v1"
	rsiScopeKeyDefault = "global:strategy"
	rsiServiceDefault  = "amitia.rsi"
	rsiProviderDefault = "core.strategy"

	// rsiPluginBindingHistoryLimit 限制每个晋升目标持久化的历史绑定条数。
	// 回滚从切片尾部弹出最近条目，因此裁剪最旧前缀即可保留最近可恢复状态；
	// pluginActiveBindings 表示当前态，始终全量保留、不做裁剪。
	rsiPluginBindingHistoryLimit = 20

	// rsiBudgetDefaultLimit 是请求未携带 budgetLimit 时单轮周期的默认额度。
	rsiBudgetDefaultLimit = 100
	// rsiBudgetHardLimit 是全局硬上限的默认值，跨所有用户与目标生效；可由
	// UpdateEvolutionBudgetLimit 调整。
	rsiBudgetHardLimit = 1000

	// rsiPendingPromotionMaxBytes 限制单条待审批应用计划序列化后的体积。
	// 计划内嵌完整冻结产物字节，若不设上限会把审批持久化记录写成无界 JSON；
	// 超限时 createPendingApproval/finalizeApprovedEvolution 必须明确报错，
	// 不得截断产物或静默降级。
	rsiPendingPromotionMaxBytes = 4 << 20
)

type RSIReflectRequest struct {
	Scope       interaction.InteractionScope `json:"scope"`
	Summary     string                       `json:"summary"`
	ToolID      string                       `json:"toolId"`
	Outcome     string                       `json:"outcome"`
	Force       bool                         `json:"force"`
	Observation string                       `json:"observationId"`
}

type RSIReflectionRecord struct {
	ID            string   `json:"id"`
	ScopeKey      string   `json:"scopeKey"`
	Triggered     bool     `json:"triggered"`
	TriggerKinds  []string `json:"triggerKinds,omitempty"`
	Suppressed    bool     `json:"suppressed"`
	TriggerReason string   `json:"triggerReason,omitempty"`
	CandidateID   string   `json:"candidateId,omitempty"`
	Significant   bool     `json:"significant"`
	Approved      bool     `json:"approved"`
	Escalated     bool     `json:"escalated"`
	OutboxEventID string   `json:"outboxEventId,omitempty"`
	Error         string   `json:"error,omitempty"`
	RecordedAt    string   `json:"recordedAt"`
}

type RSIEvolutionCycleRequest struct {
	TargetKind         string                          `json:"targetKind"`
	TargetID           string                          `json:"targetId"`
	Objective          string                          `json:"objective"`
	StrategyKey        string                          `json:"strategyKey"`
	Source             string                          `json:"source"`
	SourceRevision     string                          `json:"sourceRevision"`
	Explicit           bool                            `json:"explicit"`
	Provenance         []chat.Provenance               `json:"provenance"`
	SpaceID            string                          `json:"-"`
	GoalID             string                          `json:"-"`
	ApprovalID         string                          `json:"approvalId,omitempty"`
	ApproverID         string                          `json:"approverId"`
	ApproverType       string                          `json:"approverType"`
	ExpectedRevision   *uint64                         `json:"expectedRevision,omitempty"`
	Spec               string                          `json:"spec"`
	Notes              string                          `json:"notes"`
	Payload            map[string]string               `json:"payload,omitempty"`
	BudgetLimit        int                             `json:"budgetLimit"`
	BudgetCostUnits    int                             `json:"budgetCostUnits,omitempty"`
	StopSignal         string                          `json:"stopSignal"`
	SideEffects        []capability.RecordedSideEffect `json:"sideEffects"`
	Predictions        []coreeval.Prediction           `json:"predictions"`
	MeasuredCases      []coreeval.MeasuredCase         `json:"measuredCases"`
	StrategyBenchmarks []StrategyBenchmarkCase         `json:"-"`
	SimulateEscape     string                          `json:"simulateWorkspaceEscape"`
	ConvertFromKind    string                          `json:"convertFromKind"`
	// NextRound 是 Meta 规划器给出的有序候选与决定摘要，由 campaign runner
	// 显式填充；用户 Payload 中的同名决策键会被剥离，不能伪造策略决策。
	NextRound *RSINextRoundExecution `json:"-"`
}

// RSINextRoundExecution 承载 PlanNextRoundCandidates 的真实决策输入。
type RSINextRoundExecution struct {
	CandidateIDs          []string
	DecisionDigest        string
	PolicyDigest          string
	StopReason            string
	TotalCostMicro        int64
	PerCandidateCostMicro int64
	MaxExpansions         int
}

var rsiReservedNextRoundPayloadKeys = []string{
	"nextroundcandidateids",
	"nextrounddecisiondigest",
	"nextroundstopreason",
	"nextroundpolicydigest",
	"nextroundselectedid",
	"nextroundselectedreuse",
	"nextroundqueue",
	"nextroundplanerror",
}

func stripReservedNextRoundPayload(payload map[string]string) {
	for key := range payload {
		cleaned := strings.ToLower(strings.TrimSpace(key))
		for _, reserved := range rsiReservedNextRoundPayloadKeys {
			if cleaned == reserved {
				delete(payload, key)
				break
			}
		}
	}
}

func applyNextRoundExecutionPayload(payload map[string]string, execution *RSINextRoundExecution, selection interaction.NextRoundSelection) {
	if execution == nil {
		return
	}
	if len(execution.CandidateIDs) > 0 {
		payload["nextRoundCandidateIds"] = strings.Join(execution.CandidateIDs, ",")
	}
	if digest := strings.TrimSpace(execution.DecisionDigest); digest != "" {
		payload["nextRoundDecisionDigest"] = digest
	}
	if digest := strings.TrimSpace(execution.PolicyDigest); digest != "" {
		payload["nextRoundPolicyDigest"] = digest
	}
	if reason := strings.TrimSpace(execution.StopReason); reason != "" {
		payload["nextRoundStopReason"] = reason
	}
	if ids := selection.QueueIDs(); len(ids) > 0 {
		payload["nextRoundQueue"] = strings.Join(ids, ",")
	}
	if selected := strings.TrimSpace(selection.SelectedID); selected != "" {
		payload["nextRoundSelectedId"] = selected
		payload["nextRoundSelectedReuse"] = fmt.Sprintf("%t", selection.SelectedReuse)
	}
}

type RSICycleRecord struct {
	SpaceID                 string                 `json:"spaceId"`
	CycleID                 string                 `json:"cycleId"`
	OpportunityID           string                 `json:"opportunityId"`
	GoalID                  string                 `json:"goalId"`
	ProposalID              string                 `json:"proposalId"`
	CandidateID             string                 `json:"candidateId"`
	TargetKind              string                 `json:"targetKind"`
	TargetID                string                 `json:"targetId"`
	ArtifactPath            string                 `json:"artifactPath"`
	EvaluationDigest        string                 `json:"evaluationDigest"`
	HiddenHitRate           float64                `json:"hiddenHitRate"`
	HiddenMRR               float64                `json:"hiddenMrr"`
	DecisionID              string                 `json:"decisionId,omitempty"`
	WaitingApproval         bool                   `json:"waitingApproval,omitempty"`
	ApprovalID              string                 `json:"approvalId,omitempty"`
	AutoPromoted            bool                   `json:"autoPromoted,omitempty"`
	PreAuthID               string                 `json:"preAuthId,omitempty"`
	DecisionSigner          string                 `json:"decisionSigner,omitempty"`
	RiskLevel               string                 `json:"riskLevel,omitempty"`
	PreAuthDeniedReason     string                 `json:"preAuthDeniedReason,omitempty"`
	Promoted                bool                   `json:"promoted"`
	StrategyBound           bool                   `json:"strategyBound,omitempty"`
	StrategyVersion         string                 `json:"strategyVersion,omitempty"`
	SkillBound              bool                   `json:"skillBound,omitempty"`
	SkillVersion            string                 `json:"skillVersion,omitempty"`
	PreviousRevision        uint64                 `json:"previousRevision"`
	ChampionRevision        uint64                 `json:"championRevision"`
	Champion                promotioncore.Champion `json:"champion,omitempty"`
	NextRoundQueueIDs       []string               `json:"nextRoundQueueIds,omitempty"`
	NextRoundSelectedID     string                 `json:"nextRoundSelectedId,omitempty"`
	NextRoundSelectedReuse  bool                   `json:"nextRoundSelectedReuse,omitempty"`
	NextRoundDecisionDigest string                 `json:"nextRoundDecisionDigest,omitempty"`
	NextRoundPolicyDigest   string                 `json:"nextRoundPolicyDigest,omitempty"`
	NextRoundStopReason     string                 `json:"nextRoundStopReason,omitempty"`
	Error                   string                 `json:"error,omitempty"`
	RecordedAt              string                 `json:"recordedAt"`
}

type RSIObserveRequest struct {
	ScopeKey    string                      `json:"scopeKey"`
	ServiceID   string                      `json:"serviceId"`
	ProviderID  string                      `json:"providerId"`
	HasFallback *bool                       `json:"hasFallback,omitempty"`
	Baseline    *promotioncore.Metrics      `json:"baseline,omitempty"`
	Samples     []promotioncore.Observation `json:"samples"`
}

type RSIBreakerRecord struct {
	ScopeKey   string                          `json:"scopeKey"`
	ServiceID  string                          `json:"serviceId"`
	ProviderID string                          `json:"providerId"`
	State      promotionlifecycle.BreakerState `json:"state"`
	Reason     string                          `json:"reason,omitempty"`
	Opens      uint64                          `json:"opens"`
}

type RSIObserveResponse struct {
	ScopeKey         string                          `json:"scopeKey"`
	ServiceID        string                          `json:"serviceId"`
	ProviderID       string                          `json:"providerId"`
	Metrics          promotioncore.Metrics           `json:"metrics"`
	Regression       promotiondecision.Regression    `json:"regression"`
	Fuse             promotionlifecycle.FuseDecision `json:"fuse"`
	AutoRolledBack   bool                            `json:"autoRolledBack"`
	ChampionRevision uint64                          `json:"championRevision"`
	ActiveChampion   *promotioncore.Champion         `json:"activeChampion,omitempty"`
	BreakerState     RSIBreakerRecord                `json:"breakerState"`
}

type RSIRollbackRequest struct {
	TargetID string `json:"targetId"`
	Reason   string `json:"reason"`
	ActorID  string `json:"actorId"`
	// ExpectedRevision 是撤销请求发起时观察到的 champion revision。设置后
	// rollback 必须先做 CAS：期间发生过任何显式修改/并发撤销都直接拒绝，
	// 绝不用历史快照覆盖后续修改。
	ExpectedRevision *uint64 `json:"expectedRevision,omitempty"`
}

type RSIRollbackResponse struct {
	PreviousRevision uint64                 `json:"previousRevision"`
	ChampionRevision uint64                 `json:"championRevision"`
	Restored         promotioncore.Champion `json:"restored"`
	Reason           string                 `json:"reason"`
}

type RSIBreakerResetRequest struct {
	ScopeKey   string `json:"scopeKey"`
	ServiceID  string `json:"serviceId"`
	ProviderID string `json:"providerId"`
	Actor      string `json:"actor"`
}

type RSIAcquireCapabilityRequest struct {
	Namespace       string                          `json:"namespace"`
	Name            string                          `json:"name"`
	Version         string                          `json:"version"`
	Capability      string                          `json:"capability"`
	Description     string                          `json:"description"`
	TargetKind      string                          `json:"targetKind,omitempty"`
	SourcePath      string                          `json:"sourcePath,omitempty"`
	ManifestJSON    string                          `json:"manifestJson,omitempty"`
	EntryCode       string                          `json:"entryCode,omitempty"`
	Dependencies    []string                        `json:"dependencies,omitempty"`
	Permissions     []acquisition.CapabilityRequest `json:"permissions,omitempty"`
	Licenses        []string                        `json:"licenses,omitempty"`
	ApprovalID      string                          `json:"approvalId,omitempty"`
	ForceRebuild    bool                            `json:"forceRebuild,omitempty"`
	Workflow        []acquisition.WorkflowNode      `json:"workflow,omitempty"`
	WorkflowInvoker acquisition.NodeInvoker         `json:"-"`
	HarnessInvoker  acquisition.HarnessInvoker      `json:"-"`
	Write           bool                            `json:"write"`
	AuthorID        string                          `json:"authorId"`
	VerifierID      string                          `json:"verifierId"`
	ApproverID      string                          `json:"approverId"`
	PublisherID     string                          `json:"publisherId"`
}

type RSIAcquireCapabilityResponse struct {
	PluginKey          string                     `json:"pluginKey"`
	ReadOnly           bool                       `json:"readOnly"`
	ReusedExisting     bool                       `json:"reusedExisting,omitempty"`
	RegisteredInKernel bool                       `json:"registeredInKernel,omitempty"`
	PublishRequest     acquisition.PublishRequest `json:"publishRequest"`
	ReplaySteps        int                        `json:"replaySteps"`
	ReleaseStatus      string                     `json:"releaseStatus"`
	VersionCount       int                        `json:"versionCount"`
	BuildLog           string                     `json:"buildLog,omitempty"`
	WorkflowOutputs    map[string]string          `json:"workflowOutputs,omitempty"`
	TrustedCaseSource  string                     `json:"trustedCaseSource,omitempty"`

	// 包完整性事务回执：普通 UI 据此核对候选摘要、签名与快照状态。
	PackageDigest       string `json:"packageDigest,omitempty"`
	PackageState        string `json:"packageState,omitempty"`
	PackageSnapshotKey  string `json:"packageSnapshotKey,omitempty"`
	PackageSignatureKey string `json:"packageSignatureKey,omitempty"`
	RollbackDigest      string `json:"rollbackDigest,omitempty"`
}

type RSICapabilityRecord struct {
	PluginKey   string `json:"pluginKey"`
	Capability  string `json:"capability"`
	RequestID   string `json:"requestId"`
	Version     string `json:"version"`
	PublisherID string `json:"publisherId"`
	RecordedAt  string `json:"recordedAt"`
}

type RSIToolRankingBindingState struct {
	Version  string                      `json:"version"`
	Snapshot capability.StrategySnapshot `json:"snapshot"`
	Weights  capability.RankingWeights   `json:"weights"`
	// ChampionVersion/ChampionDigest 记录该绑定时对应的 champion 身份，重启
	// 对账据此判断「champion 声称的版本」与「真实生效的排序策略」是否一致。
	ChampionVersion string `json:"championVersion,omitempty"`
	ChampionDigest  string `json:"championDigest,omitempty"`
}

type RSIPluginBindingState struct {
	HasPrevious        bool   `json:"hasPrevious"`
	CandidateID        string `json:"candidateId,omitempty"`
	TargetID           string `json:"targetId"`
	ArtifactDigest     string `json:"artifactDigest,omitempty"`
	ContractVersion    string `json:"contractVersion,omitempty"`
	EntryPoint         string `json:"entryPoint,omitempty"`
	SnapshotHash       string `json:"snapshotHash,omitempty"`
	RuntimeCandidateID string `json:"runtimeCandidateId,omitempty"`
	RuntimeInstanceID  string `json:"runtimeInstanceId,omitempty"`
	ChampionVersion    string `json:"championVersion,omitempty"`
}

// RSISkillBindingState 记录 Skill 晋升在既有 Agent Skill 安装/启用机制中的
// 真实绑定结果，供回滚与重启后核对，不引入平行 Catalog。
type RSISkillBindingState struct {
	HasPrevious     bool   `json:"hasPrevious"`
	InstalledByRSI  bool   `json:"installedByRsi"`
	CandidateID     string `json:"candidateId,omitempty"`
	TargetID        string `json:"targetId"`
	ExtensionID     string `json:"extensionId,omitempty"`
	Version         string `json:"version,omitempty"`
	PackageVersion  string `json:"packageVersion,omitempty"`
	Enabled         bool   `json:"enabled"`
	Scope           string `json:"scope,omitempty"`
	ExecutionID     string `json:"executionId,omitempty"`
	ExecutionStatus string `json:"executionStatus,omitempty"`
	ResourcePath    string `json:"resourcePath,omitempty"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
	VerifiedAt      string `json:"verifiedAt,omitempty"`
	SpaceID         string `json:"spaceId"`
	ArtifactDigest  string `json:"artifactDigest,omitempty"`
	ContractVersion string `json:"contractVersion,omitempty"`
	SnapshotHash    string `json:"snapshotHash,omitempty"`
	ChampionVersion string `json:"championVersion,omitempty"`
}

// RSIRecoveryDrift 记录一次重启对账发现的 champion 与实际 Artifact/snapshot/
// binding 状态不一致。它是可观测证据，不是静默修复日志：跨设备/空间部署时，
// 每个进程只依据自己的权威状态产生漂移条目，绝不互相覆盖。
type RSIRecoveryDrift struct {
	TargetID        string `json:"targetId"`
	Kind            string `json:"kind,omitempty"`
	ChampionVersion string `json:"championVersion,omitempty"`
	ChampionDigest  string `json:"championDigest,omitempty"`
	ActualVersion   string `json:"actualVersion,omitempty"`
	ActualDigest    string `json:"actualDigest,omitempty"`
	Outcome         string `json:"outcome"`
	Reason          string `json:"reason"`
	ObservedAt      string `json:"observedAt"`
}

const (
	RSIRecoveryOutcomeAligned    = "aligned"
	RSIRecoveryOutcomeFallback   = "fallback"
	RSIRecoveryOutcomeUnverified = "unverified"
)

type RSIPersistedState struct {
	ChampionSnapshot         promotionlifecycle.ChampionSnapshot              `json:"championSnapshot"`
	ChampionHistory          map[string][]promotioncore.Champion              `json:"championHistory"`
	Breakers                 []RSIBreakerRecord                               `json:"breakers"`
	BaselineMetrics          promotioncore.Metrics                            `json:"baselineMetrics"`
	IterationsUsed           int                                              `json:"iterationsUsed"`
	BudgetState              *interaction.EvolutionBudgetState                `json:"budgetState,omitempty"`
	CycleHistory             []RSICycleRecord                                 `json:"cycleHistory"`
	ReflectionHistory        []RSIReflectionRecord                            `json:"reflectionHistory"`
	SelfControlHistory       []RSISelfControlRecord                           `json:"selfControlHistory"`
	Capabilities             []RSICapabilityRecord                            `json:"capabilities"`
	ToolRankingActive        *RSIToolRankingBindingState                      `json:"toolRankingActive,omitempty"`
	ToolRankingHistory       []RSIToolRankingBindingState                     `json:"toolRankingHistory,omitempty"`
	PluginActiveBindings     map[string]RSIPluginBindingState                 `json:"pluginActiveBindings,omitempty"`
	PluginBindingHistory     map[string][]RSIPluginBindingState               `json:"pluginBindingHistory,omitempty"`
	SkillActiveBindings      map[string]RSISkillBindingState                  `json:"skillActiveBindings,omitempty"`
	SkillBindingHistory      map[string][]RSISkillBindingState                `json:"skillBindingHistory,omitempty"`
	StrategyActive           map[string]interaction.StrategyCandidateConfig   `json:"strategyActive,omitempty"`
	StrategyHistory          map[string][]interaction.StrategyCandidateConfig `json:"strategyHistory,omitempty"`
	StrategyDedicatedActive  map[string]interaction.StrategyTargetConfig      `json:"strategyDedicatedActive,omitempty"`
	StrategyDedicatedHistory map[string][]interaction.StrategyTargetConfig    `json:"strategyDedicatedHistory,omitempty"`
	UserOverrideGenerations  map[string]uint64                                `json:"userOverrideGenerations,omitempty"`
	RecoveryDrifts           []RSIRecoveryDrift                               `json:"recoveryDrifts,omitempty"`
	PreAuthorizations        []interaction.PreAuthorization                   `json:"preAuthorizations,omitempty"`
}

type RSIStatusResponse struct {
	ScopeLimitations   []string                       `json:"scopeLimitations,omitempty"`
	Ready              bool                           `json:"ready"`
	ChampionRevision   uint64                         `json:"championRevision"`
	Champions          []promotioncore.Champion       `json:"champions"`
	Breakers           []RSIBreakerRecord             `json:"breakers"`
	OpenBreakerCount   *int                           `json:"openBreakerCount"`
	EvolutionCount     int                            `json:"evolutionCount"`
	Goals              []interaction.EvolutionGoal    `json:"goals,omitempty"`
	AutoReflectEnabled bool                           `json:"autoReflectEnabled"`
	AutoEvolveEnabled  bool                           `json:"autoEvolveEnabled"`
	IterationsUsed     *int                           `json:"iterationsUsed"`
	BaselineMetrics    *promotioncore.Metrics         `json:"baselineMetrics"`
	CycleHistory       []RSICycleRecord               `json:"cycleHistory"`
	ReflectionHistory  []RSIReflectionRecord          `json:"reflectionHistory"`
	SelfControlHistory []RSISelfControlRecord         `json:"selfControlHistory"`
	Capabilities       []RSICapabilityRecord          `json:"capabilities"`
	SelfSettings       []RSISelfSettingView           `json:"selfSettings"`
	SettingCatalog     []coresystem.SettingDescriptor `json:"settingCatalog,omitempty"`
	PendingApprovals   []RSIApprovalRecord            `json:"pendingApprovals,omitempty"`
	RecoveryDrifts     []RSIRecoveryDrift             `json:"recoveryDrifts,omitempty"`
	StateRevision      int64                          `json:"stateRevision"`
	PersistenceError   string                         `json:"persistenceError,omitempty"`

	// PackageSnapshots 暴露 hidden/active/rollback 快照与签名摘要，供普通 UI
	// 核对候选包完整性；数据源是 acquisition authority 的快照存储。
	PackageSnapshots []acquisition.PackageSnapshotView `json:"packageSnapshots,omitempty"`
}

type RSIPendingPromotion struct {
	Candidate        interaction.EvolutionCandidate
	Outcome          RSIEvalOutcome
	Objective        string
	TargetID         string
	SourceRev        string
	ExpectedRevision *uint64
	CycleRecord      RSICycleRecord
	ArtifactFiles    map[string][]byte
	ArtifactDigests  map[string]string
	EvidenceSource   string
	// BindingKind 是冻结时确定的绑定类别（strategy/plugin/skill），重启对账
	// 无需重新读取工作区即可判断该走哪种回读路径。
	BindingKind string
	// PlanID 是应用计划的稳定标识，审批重放与中断恢复都按它对账。
	PlanID string
	// UserOverrideGeneration 是冻结计划时目标上的用户显式覆盖计数；提交前
	// 必须比对，用户先回退后陈旧候选立即失效。
	UserOverrideGeneration uint64
}

// fillPendingPromotionIdentity 在冻结计划时补齐稳定标识；已有值不被覆盖，
// 保证同一候选的重复冻结得到同一 PlanID。
func (p *RSIPendingPromotion) fillPendingPromotionIdentity() {
	if p == nil {
		return
	}
	kind := strings.ToLower(strings.TrimSpace(p.Candidate.TargetKind))
	if strings.TrimSpace(p.BindingKind) == "" {
		p.BindingKind = kind
	}
	if strings.TrimSpace(p.PlanID) == "" {
		p.PlanID = "rsi-promote-" + strings.TrimSpace(p.Candidate.ID) + "@" + strings.TrimSpace(p.SourceRev)
	}
}

// validatePendingPromotionPlan 校验冻结计划完整且体积受限。产物字节与摘要
// 必须成对出现，计划身份必须可恢复；序列化体积超过上限时返回原始长度信息。
func validatePendingPromotionPlan(p RSIPendingPromotion) error {
	if strings.TrimSpace(p.Candidate.ID) == "" || strings.TrimSpace(p.TargetID) == "" {
		return errors.New("rsi: pending promotion plan lacks candidate or target identity")
	}
	p.fillPendingPromotionIdentity()
	if len(p.ArtifactFiles) != len(p.ArtifactDigests) {
		return errors.New("rsi: pending promotion artifact files and digests mismatch")
	}
	for path, data := range p.ArtifactFiles {
		if strings.TrimSpace(path) == "" || len(data) == 0 {
			return errors.New("rsi: pending promotion contains an empty artifact entry")
		}
		sum := sha256.Sum256(data)
		if digest := strings.TrimSpace(p.ArtifactDigests[path]); digest != "" && digest != hex.EncodeToString(sum[:]) {
			return fmt.Errorf("rsi: pending promotion artifact digest mismatch: %s", path)
		}
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("rsi: encode pending promotion plan: %w", err)
	}
	if len(encoded) > rsiPendingPromotionMaxBytes {
		return fmt.Errorf("rsi: pending promotion plan size=%d exceeds limit=%d", len(encoded), rsiPendingPromotionMaxBytes)
	}
	return nil
}

type rsiOrchestrator struct {
	mu                      sync.Mutex
	db                      *gorm.DB
	settingsStore           *coresystem.SettingsStore
	settingsCatalog         *coresystem.SettingsCatalog
	reflection              interaction.ReflectionProcessor
	evolutionStore          *interaction.EvolutionStore
	evolutionWorkspace      *interaction.EvolutionBuildWorkspace
	evolutionBuilderForKind func(string, *interaction.EvolutionBuildWorkspace) (interaction.EvolutionBuilder, error)
	nextRoundPlanHook       func(context.Context, string) (interaction.EvolutionNextRoundPlan, error)
	strategyLoader          *interaction.StrategyCandidateLoader
	productionEvaluator     *RSIProductionEvaluator
	metaController          *RSIMetaController
	campaignRunner          *RSICampaignRunner
	reflectionSubmitter     func(interaction.ReflectionCandidateSubmitRequest) error
	championTable           *promotionlifecycle.ChampionTable
	breakerTable            *promotionlifecycle.BreakerTable
	mutationJournal         *chat.MutationJournal
	executionService        *coreexec.ExecutionService
	workspaceService        *workspace.Service
	kernelContainer         *extensionkernel.Container
	confirmAuthority        *coreexec.ConfirmationAuthority
	championHistory         map[string][]promotioncore.Champion
	approvalBrokerRef       *approvalexec.ApprovalBroker
	trustedCases            *RSITrustedCaseStore
	knowledgeSvc            coreknowledge.Service
	nodeBin                 string
	// strategyConsumers 保存各策略目标的真实业务消费探针；未注册且没有内建
	// 消费者的目标一律不得判定为已生效。
	strategyConsumers map[string]RSIStrategyBusinessConsumer
	// verifiedStrategyConsumers 是 strategyConsumers 的无锁只读快照，供 loader
	// 的消费者探针在持有 o.mu 的调用链中安全查询，避免递归加锁死锁。
	verifiedStrategyConsumers atomic.Value
	// strategyCheckpointWriter 是 memory.ranker 专属的 Owner checkpoint 写侧；
	// 未注入时该目标绑定必须失败，不得留下「已激活但未落 checkpoint」的假象。
	strategyCheckpointWriter RSIMemoryRankerStrategyWriter
	// strategySearch 是知识检索最小接口的生产/测试注入点，可为 nil。
	strategySearch       rsiKnowledgeSearchProbe
	toolRankingActive    *RSIToolRankingBindingState
	toolRankingHistory   []RSIToolRankingBindingState
	pluginActiveBindings map[string]RSIPluginBindingState
	pluginBindingHistory map[string][]RSIPluginBindingState
	pluginCandidates     map[string]*rsiPluginCandidateHandle
	pluginCandidatesMu   sync.Mutex
	skillActiveBindings  map[string]RSISkillBindingState
	skillBindingHistory  map[string][]RSISkillBindingState
	// userOverrideGeneration 记录每个目标被用户显式回退/覆盖的次数。待审批晋升
	// 在冻结时快照该值，提交前比对：一旦用户先做了显式回退，陈旧候选不得再
	// 用旧 champion 状态反向覆盖用户选择。
	userOverrideGeneration map[string]uint64
	simulationFixtures     bool
	featureEnabledFn       func(string) bool
	autoReflectEnabled     atomic.Bool
	autoEvolveEnabled      atomic.Bool
	baselineMetrics        promotioncore.Metrics
	iterationsUsed         int
	budgetLedger           *interaction.EvolutionBudgetLedger
	budgetUsageFn          func(RSIEvolutionCycleRequest) int
	cycleHistory           []RSICycleRecord
	reflectionHistory      []RSIReflectionRecord
	selfControlHistory     []RSISelfControlRecord
	capabilities           []RSICapabilityRecord
	goalTargetResolver     *RSIGoalTargetResolver
	stateRevision          int64
	persistenceError       string
	initializationError    error
	preAuthorizations      map[string]interaction.PreAuthorization
	promotionFaults        rsiPromotionFaults
	recoveryDrifts         []RSIRecoveryDrift
}

// rsiPromotionFaults 只服务于同包定向测试：以确定性错误注入绑定、持久化与
// candidate CAS 失败，验证事务顺序与补偿路径。生产路径不设置任何字段。
type rsiPromotionFaults struct {
	bindingError     error
	persistenceError error
	candidateCASFail bool
}

func newRSIOrchestrator(
	db *gorm.DB,
	reflection *interaction.ReflectionService,
	evolutionStore *interaction.EvolutionStore,
	evolutionWorkspace *interaction.EvolutionBuildWorkspace,
	championTable *promotionlifecycle.ChampionTable,
	breakerTable *promotionlifecycle.BreakerTable,
	mutationJournal *chat.MutationJournal,
	executionService *coreexec.ExecutionService,
	workspaceService *workspace.Service,
	kernelContainer *extensionkernel.Container,
) *rsiOrchestrator {
	authKey := make([]byte, 32)
	_, _ = rand.Read(authKey)
	if reflection == nil {
		reflection = interaction.NewReflectionService()
	}
	if evolutionStore == nil {
		evolutionStore = interaction.NewEvolutionStore()
	}
	if evolutionWorkspace == nil {
		evolutionWorkspace = interaction.NewEvolutionBuildWorkspace()
	}
	if championTable == nil {
		championTable = promotionlifecycle.NewChampionTable()
	}
	if breakerTable == nil {
		breakerTable = promotionlifecycle.NewBreakerTable()
	}
	if mutationJournal == nil {
		mutationJournal = chat.NewMutationJournal()
	}
	if executionService == nil && kernelContainer != nil {
		executionService = kernelContainer.ExecutionService
	}
	if executionService == nil {
		executionService = coreexec.NewExecutionService()
	}
	if workspaceService == nil {
		workspaceService = workspace.NewService(nil, nil)
	}
	orch := &rsiOrchestrator{
		db:                     db,
		settingsCatalog:        coresystem.NewSettingsCatalog(),
		reflection:             reflection,
		evolutionStore:         evolutionStore,
		evolutionWorkspace:     evolutionWorkspace,
		strategyLoader:         interaction.NewStrategyCandidateLoader(),
		championTable:          championTable,
		breakerTable:           breakerTable,
		mutationJournal:        mutationJournal,
		executionService:       executionService,
		workspaceService:       workspaceService,
		kernelContainer:        kernelContainer,
		confirmAuthority:       coreexec.NewConfirmationAuthority(authKey),
		championHistory:        make(map[string][]promotioncore.Champion),
		pluginActiveBindings:   make(map[string]RSIPluginBindingState),
		pluginBindingHistory:   make(map[string][]RSIPluginBindingState),
		skillActiveBindings:    make(map[string]RSISkillBindingState),
		skillBindingHistory:    make(map[string][]RSISkillBindingState),
		userOverrideGeneration: make(map[string]uint64),
		preAuthorizations:      make(map[string]interaction.PreAuthorization), budgetLedger: interaction.NewEvolutionBudgetLedger(),
		goalTargetResolver: NewRSIGoalTargetResolver(nil),
		baselineMetrics: promotioncore.Metrics{
			Samples:     10,
			SuccessRate: 1.0,
			ErrorRate:   0.0,
			CrashCount:  0,
			P95Latency:  120,
		},
	}
	orch.autoReflectEnabled.Store(true)
	orch.autoEvolveEnabled.Store(false)
	if kernelContainer != nil {
		if err := extensionkernel.EnsureAcquisitionAuthority(kernelContainer); err != nil {
			orch.initializationError = errors.Join(orch.initializationError, err)
		} else {
			kernelContainer.SetAcquisitionProvisioner(newRSICapabilityProvisioner(orch))
			if kernelContainer.ApprovalBroker != nil {
				orch.approvalBrokerRef = kernelContainer.ApprovalBroker
			}
		}
	}
	if orch.approvalBrokerRef == nil {
		orch.approvalBrokerRef = approvalexec.NewApprovalBroker()
	}
	if kernelContainer != nil {
		orch.SetGoalTargetResolver(NewRSIGoalTargetResolverFromSource(orch.liveGoalCapabilityCatalog))
	}
	if db != nil {
		orch.settingsStore = coresystem.NewSettingsStore(db)
		orch.wirePackageSnapshotPersistence()
		if _, brokerErr := orch.approvalBroker(); brokerErr != nil {
			orch.initializationError = errors.Join(orch.initializationError, brokerErr)
		}
		if err := orch.evolutionStore.EnablePersistence(db); err != nil {
			orch.initializationError = errors.Join(orch.initializationError, err)
		}
		if err := orch.restoreStateLocked(); err != nil {
			orch.initializationError = errors.Join(orch.initializationError, err)
		}
		// 中断恢复必须在 restoreStateLocked 之后：只有真实绑定状态被重建，
		// 才能回读某次 applying 是否已经实际生效。
		orch.recoverInterruptedPromotions(context.Background())
		// champion 对账同样必须在绑定恢复之后：以真实 Artifact/snapshot/binding
		// 为准修正冠军，陈旧注册回退，无法核实的进入待核实而非静默重建。
		orch.recoveryDrifts = orch.reconcileRestoredState(context.Background())
		if len(orch.recoveryDrifts) > 0 {
			orch.mu.Lock()
			if persistErr := orch.persistStateLocked(); persistErr != nil {
				orch.initializationError = errors.Join(orch.initializationError, fmt.Errorf("rsi: persist recovery drifts: %w", persistErr))
			}
			orch.mu.Unlock()
		}
		// 重启意味着所有仍挂在 reserved 的预留都失去了持有者，必须在完整
		// 恢复后统一释放并持久化，避免半恢复快照覆盖插件绑定等既有状态。
		released, reconcileErr := orch.budgetLedger.ReleaseStaleReservations()
		if reconcileErr != nil {
			orch.initializationError = errors.Join(orch.initializationError, fmt.Errorf("rsi: reconcile budget reservations: %w", reconcileErr))
		}
		if released > 0 {
			orch.mu.Lock()
			if persistErr := orch.persistStateLocked(); persistErr != nil {
				orch.initializationError = errors.Join(orch.initializationError, fmt.Errorf("rsi: persist budget reconciliation: %w", persistErr))
			}
			orch.mu.Unlock()
		}
		if orch.initializationError != nil {
			orch.persistenceError = orch.initializationError.Error()
		}
		orch.syncRuntimeSettingFlagsLocked()
	}
	orch.ensureBaselineChampionLocked()
	return orch
}

func (o *rsiOrchestrator) syncRuntimeSettingFlagsLocked() {
	if o.settingsStore == nil {
		return
	}
	if val, rev, err := o.settingsStore.Get("rsi.auto_reflect"); err == nil && rev > 0 && val != "" {
		o.autoReflectEnabled.Store(val == "true")
	}
	if val, rev, err := o.settingsStore.Get("rsi.auto_evolve"); err == nil && rev > 0 && val != "" {
		o.autoEvolveEnabled.Store(val == "true")
	}
}

func (o *rsiOrchestrator) IsAutoReflectEnabled() bool {
	if o == nil {
		return false
	}
	return o.autoReflectEnabled.Load()
}

func (o *rsiOrchestrator) IsAutoEvolveEnabled() bool {
	if o == nil {
		return false
	}
	return o.autoEvolveEnabled.Load()
}

func (o *rsiOrchestrator) WireRuntimeConsumers() error {
	if o == nil || o.settingsCatalog == nil {
		return errors.New("rsi: settings catalog unavailable")
	}
	if err := o.settingsCatalog.RegisterConsumer("rsi.auto_reflect", coresystem.SettingConsumerFuncs{
		ApplyFn: func(_ context.Context, _, value string) error {
			o.autoReflectEnabled.Store(value == "true")
			return nil
		},
		ReadFn: func(_ context.Context, _ string) (string, bool, error) {
			if o.autoReflectEnabled.Load() {
				return "true", true, nil
			}
			return "false", true, nil
		},
	}); err != nil {
		return err
	}
	if err := o.settingsCatalog.RegisterConsumer("rsi.auto_evolve", coresystem.SettingConsumerFuncs{
		ApplyFn: func(_ context.Context, _, value string) error {
			o.autoEvolveEnabled.Store(value == "true")
			return nil
		},
		ReadFn: func(_ context.Context, _ string) (string, bool, error) {
			if o.autoEvolveEnabled.Load() {
				return "true", true, nil
			}
			return "false", true, nil
		},
	}); err != nil {
		return err
	}
	o.mu.Lock()
	o.syncRuntimeSettingFlagsLocked()
	o.mu.Unlock()
	return nil
}

func (o *rsiOrchestrator) EnableSimulationFixtures() {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.simulationFixtures = true
	container := o.kernelContainer
	o.mu.Unlock()
	if container != nil {
		container.SetAcquisitionProvisioner(simulationCapabilityProvisioner{})
	}
}

func wireRSIPluginContractRunner(evaluator *RSIProductionEvaluator, container *extensionkernel.Container) {
	if evaluator == nil || container == nil || container.RuntimeSupervisor == nil || container.CandidateMgr == nil {
		return
	}
	runner := PluginContractRunnerFromVerifier(
		extensionkernel.NewCandidateContractVerificationRunner(container.RuntimeSupervisor, container.CandidateMgr),
	)
	evaluator.pluginContractRunner = func(ctx context.Context, cand interaction.EvolutionCandidate, req acquisition.CandidateContractRequest) (acquisition.CandidateExecutionReceipt, error) {
		expectedCandidateID := ""
		if evaluator.pluginRuntimeResolver != nil {
			candidateID, definitionHash, extensionID, ok := evaluator.pluginRuntimeResolver(cand)
			if ok && strings.TrimSpace(candidateID) != "" && strings.TrimSpace(definitionHash) != "" {
				req.CandidateID = candidateID
				req.DefinitionHash = definitionHash
				if strings.TrimSpace(extensionID) != "" {
					req.Namespace = extensionID
				}
				expectedCandidateID = candidateID
			}
		}
		return runPluginContractWithTrustedCasesFor(ctx, cand, req, runner, evaluator.pluginTrustedCases, expectedCandidateID)
	}
}

func (o *rsiOrchestrator) WireProductionEvaluator() error {
	return o.WireProductionEvaluatorWithDeps(nil, "")
}

func (o *rsiOrchestrator) WireProductionEvaluatorWithDeps(knowledgeSvc coreknowledge.Service, nodeBin string) error {
	if o == nil {
		return errors.New("rsi: orchestrator is nil")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.strategyLoader == nil {
		o.strategyLoader = interaction.NewStrategyCandidateLoader()
	}
	if o.trustedCases == nil {
		trustedStore, err := NewRSITrustedCaseStore(o.settingsStore)
		if err != nil {
			return fmt.Errorf("initialize rsi trusted case store: %w", err)
		}
		o.trustedCases = trustedStore
	}
	if cleanedNode := strings.TrimSpace(nodeBin); cleanedNode != "" {
		o.nodeBin = cleanedNode
	}
	if knowledgeSvc != nil {
		o.knowledgeSvc = knowledgeSvc
	}
	o.productionEvaluator = NewRSIProductionEvaluator(o.evolutionWorkspace, o.strategyLoader, o.kernelContainer)
	o.productionEvaluator.candidateStore = o.evolutionStore
	o.productionEvaluator.trustedCases = o.trustedCases
	o.productionEvaluator.pluginTrustedCases = RSITrustedPluginCaseSource(o.trustedCases)
	o.productionEvaluator.pluginRuntimeResolver = o.resolvePluginRuntimeBinding
	o.productionEvaluator.skillExecution = NewProductionSkillExecutionVerifier(o.nodeBin, o.trustedCases)
	wireRSIPluginContractRunner(o.productionEvaluator, o.kernelContainer)
	capabilityRegistry, err := BuildRSICapabilityCheckerSetWithDeps(knowledgeSvc, o.productionEvaluator.skillExecution)
	if err != nil {
		return fmt.Errorf("initialize rsi capability registry: %w", err)
	}
	o.productionEvaluator.capabilityRegistry = capabilityRegistry
	if o.metaController == nil {
		mc, err := NewRSIMetaController(o.db)
		if err != nil {
			return fmt.Errorf("initialize rsi meta controller: %w", err)
		}
		o.metaController = mc
	}
	if o.campaignRunner == nil {
		cr, err := NewRSICampaignRunner(o.db, o)
		if err != nil {
			return fmt.Errorf("initialize rsi campaign runner: %w", err)
		}
		o.campaignRunner = cr
	}
	if o.campaignRunner != nil && o.campaignRunner.research == nil {
		o.campaignRunner.research = NewRSICampaignResearchExecutor(o.evolutionStore, nil)
	}
	if o.campaignRunner != nil && o.campaignRunner.verifyBusiness == nil && (knowledgeSvc != nil || (o.kernelContainer != nil && (o.kernelContainer.ToolFacade != nil || o.kernelContainer.RuntimeSupervisor != nil))) {
		o.campaignRunner.verifyBusiness = o.verifyCampaignBusiness
	}
	return nil
}

func (o *rsiOrchestrator) TrustedCases() *RSITrustedCaseStore {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.trustedCases
}

// productionPluginCases returns the verification cases for a plugin capability: operator-registered
// cases first, otherwise contract-derived generated cases. Candidate-authored cases are never used.
func (o *rsiOrchestrator) productionPluginCases(ctx context.Context, cand interaction.EvolutionCandidate, capability string) ([]acquisition.CandidateContractCase, string, error) {
	if o == nil || o.trustedCases == nil {
		return nil, "", fmt.Errorf("%w: trusted case store unavailable", ErrProductionEvaluatorUnavailable)
	}
	registered, err := o.trustedCases.PluginCases(ctx, cand, capability)
	if err != nil {
		return nil, "", err
	}
	if len(registered) > 0 {
		return registered, RSITrustedCaseSourceRegistered, nil
	}
	generated, err := GeneratePluginContractCases(capability, o.trustedCases.declaredCapabilityPermissions(capability))
	if err != nil {
		return nil, "", err
	}
	return generated, RSITrustedCaseSourceGenerated, nil
}

func (o *rsiOrchestrator) verifyCampaignBusiness(ctx context.Context, rec RSICampaignRecord, verification RSIApplicationVerification) (string, error) {
	if o == nil {
		return "", errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !verification.Verified {
		return "", errors.New("rsi: application verification is not verified")
	}
	switch strings.ToLower(strings.TrimSpace(rec.TargetKind)) {
	case interaction.EvolutionTargetKindStrategy:
		expectedVersion := verification.ChampionVersion
		if strings.TrimSpace(rec.TargetID) == interaction.ToolRankingStrategyTarget {
			if o.evolutionStore == nil {
				return "", errors.New("rsi: evolution store unavailable for business verification")
			}
			cand, err := o.evolutionStore.Get(verification.CandidateID)
			if err != nil {
				return "", fmt.Errorf("rsi: load tool ranking candidate: %w", err)
			}
			expectedVersion = cand.ID + "@" + cand.TargetRevision
		}
		evidence, err := o.verifyStrategyConsumption(ctx, rec.TargetID, rec.SpaceID, expectedVersion)
		if err != nil {
			return "", err
		}
		return evidence.Receipt, nil
	case interaction.EvolutionTargetKindSkill:
		if o.evolutionStore == nil {
			return "", errors.New("rsi: evolution store unavailable for skill verification")
		}
		cand, err := o.evolutionStore.Get(rec.LastCandidateID)
		if err != nil {
			return "", fmt.Errorf("rsi: load promoted skill candidate: %w", err)
		}
		state, err := o.promotedSkillBusinessEvidence(ctx, rec.TargetID, cand)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(state.ExecutionID) == "" || state.ExecutionStatus != "succeeded" {
			return "", fmt.Errorf("rsi: promoted skill %s has no successful execution evidence", state.ExtensionID)
		}
		return fmt.Sprintf("verified:business:skill:%s:pkg:%s:exec:%s:resource:%s", cand.ID, state.PackageVersion, state.ExecutionID, state.ResourceVersion), nil
	case interaction.EvolutionTargetKindPlugin:
		if o.kernelContainer == nil || o.kernelContainer.CapabilityProviders == nil {
			return "", errors.New("rsi: capability provider registry unavailable for business verification")
		}
		expectedRuntimeID := rec.LastCandidateID
		o.mu.Lock()
		if binding, ok := o.pluginActiveBindings[rec.TargetID]; ok && strings.TrimSpace(binding.RuntimeInstanceID) != "" {
			expectedRuntimeID = binding.RuntimeInstanceID
		}
		o.mu.Unlock()
		instances := o.kernelContainer.CapabilityProviders.ListInstancesByCapability(capability.ParseCapabilityID(rec.TargetID))
		for _, inst := range instances {
			if string(inst.RuntimeInstanceID) != expectedRuntimeID {
				continue
			}
			if inst.Health != capability.HealthReady && inst.Health != capability.HealthDegraded && inst.Health != capability.HealthUnhealthy && inst.Health != capability.HealthUnknown {
				continue
			}
			if _, ok := o.kernelContainer.CapabilityProviders.GetByID(inst.ProviderID); !ok {
				return "", fmt.Errorf("rsi: promoted provider definition %s missing", inst.ProviderID)
			}
			return "verified:business:plugin:" + string(inst.ProviderID), nil
		}
		return "", fmt.Errorf("rsi: live provider instance not found for capability %s candidate %s", rec.TargetID, rec.LastCandidateID)
	default:
		return "", fmt.Errorf("rsi: unsupported business verification target kind %q", rec.TargetKind)
	}
}

func (o *rsiOrchestrator) SetResearchGateway(gateway extensionkernel.ModelGatewayPort) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.campaignRunner != nil {
		var opts []RSICampaignResearchOption
		if o.kernelContainer != nil && o.kernelContainer.ToolFacade != nil {
			opts = append(opts, WithRSIResearchAvailableTools(o.kernelContainer.ToolFacade))
		}
		o.campaignRunner.research = NewRSICampaignResearchExecutor(o.evolutionStore, gateway, opts...)
	}
}

func (o *rsiOrchestrator) SetGoalTargetResolver(resolver *RSIGoalTargetResolver) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if resolver == nil {
		resolver = NewRSIGoalTargetResolver(nil)
	}
	o.goalTargetResolver = resolver
}

func (o *rsiOrchestrator) resolveChatGoalTarget(objective, scope string) RSIGoalTargetResolution {
	o.mu.Lock()
	resolver := o.goalTargetResolver
	o.mu.Unlock()
	if resolver == nil {
		resolver = NewRSIGoalTargetResolver(nil)
	}
	return resolver.Resolve(objective, scope)
}

func (o *rsiOrchestrator) SetReflectionSubmitter(fn func(interaction.ReflectionCandidateSubmitRequest) error) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.reflectionSubmitter = fn
	o.mu.Unlock()
}

// SetStrategyBusinessConsumer 注入或清除某个策略目标的真实业务消费探针。
// 传入 nil 表示断开该目标的消费者；此后 verifyCampaignBusiness 必须失败，
// 不得再把「配置已保存」当成生效证明。
func (o *rsiOrchestrator) SetStrategyBusinessConsumer(target string, consumer RSIStrategyBusinessConsumer) {
	if o == nil {
		return
	}
	target = strings.TrimSpace(target)
	o.mu.Lock()
	defer o.mu.Unlock()
	if consumer == nil {
		delete(o.strategyConsumers, target)
	} else {
		if o.strategyConsumers == nil {
			o.strategyConsumers = make(map[string]RSIStrategyBusinessConsumer)
		}
		o.strategyConsumers[target] = consumer
	}
	snapshot := make(map[string]struct{}, len(o.strategyConsumers))
	for registered := range o.strategyConsumers {
		snapshot[registered] = struct{}{}
	}
	o.verifiedStrategyConsumers.Store(snapshot)
}

// SetStrategyCheckpointWriter 注入或清除 memory.ranker 的 Owner checkpoint 写侧。
// 生产在 services.go 装配真实业务引擎后调用；未注入时该目标绑定必须失败。
func (o *rsiOrchestrator) SetStrategyCheckpointWriter(writer RSIMemoryRankerStrategyWriter) {
	if o == nil {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.strategyCheckpointWriter = writer
}

func (o *rsiOrchestrator) MetaController() *RSIMetaController {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.metaController
}

func (o *rsiOrchestrator) CampaignRunner() *RSICampaignRunner {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.campaignRunner
}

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
	return interaction.CycleExperienceEvidence{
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
}

// PlanNextRoundCandidates loads persisted search traces for a goal, combines
// them with the active meta policy and the current candidate pool, and returns
// the planner decision that production consumers must apply to the next round.
func (o *rsiOrchestrator) PlanNextRoundCandidates(ctx context.Context, goalID string, historyLimit int) (interaction.EvolutionNextRoundPlan, error) {
	if o == nil || o.evolutionStore == nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: evolution store unavailable")
	}
	if strings.TrimSpace(goalID) == "" {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: goal id is required")
	}
	if historyLimit <= 0 {
		historyLimit = 50
	}
	o.mu.Lock()
	planHook := o.nextRoundPlanHook
	o.mu.Unlock()
	if planHook != nil {
		plan, err := planHook(ctx, goalID)
		if err != nil {
			return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: plan next round candidates: %w", err)
		}
		return plan, nil
	}
	records, _, err := o.evolutionStore.ListSearchTraces(ctx, goalID, historyLimit, 0)
	if err != nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: list search traces: %w", err)
	}
	sort.SliceStable(records, func(i, j int) bool {
		if records[i].CreatedAt.Equal(records[j].CreatedAt) {
			return records[i].RootID < records[j].RootID
		}
		return records[i].CreatedAt.Before(records[j].CreatedAt)
	})
	o.mu.Lock()
	metaController := o.metaController
	o.mu.Unlock()
	if metaController == nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: meta controller unavailable")
	}
	traces := make([]metapolicy.SearchTrace, 0, len(records))
	for _, record := range records {
		traces = append(traces, record.Trace)
	}
	pool := o.evolutionStore.Snapshot()
	plan, err := o.evolutionStore.PlanNextRoundCandidates(ctx, traces, metaController.ActivePolicy(), pool)
	if err != nil {
		return interaction.EvolutionNextRoundPlan{}, fmt.Errorf("rsi: plan next round candidates: %w", err)
	}
	return plan, nil
}

func (o *rsiOrchestrator) HasProductionEvaluator() bool {
	if o == nil {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.productionEvaluator != nil
}

func (o *rsiOrchestrator) StrategyLoader() *interaction.StrategyCandidateLoader {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.strategyLoader
}

func (o *rsiOrchestrator) RecordProductionSample(ctx context.Context, req RSIObserveRequest) (RSIObserveResponse, error) {
	return o.ObserveRuntime(ctx, req)
}

func (o *rsiOrchestrator) ensureBaselineChampionLocked() {
	if o.championTable.Size() > 0 {
		return
	}
	rev := o.championTable.CurrentRevision()
	seed := promotioncore.Champion{
		ID:         rsiProviderDefault,
		Version:    "1.0.0",
		Digest:     promotioncore.PromotionDigest("champ:", rsiProviderDefault, "1.0.0", "gen-0"),
		Generation: "gen-0",
	}
	_ = o.championTable.CommitChampion(rev, seed)
}

func (o *rsiOrchestrator) restoreStateLocked() error {
	if o.settingsStore == nil {
		return nil
	}
	raw, rev, err := o.settingsStore.Get(rsiStateStorageKey)
	if err != nil {
		return fmt.Errorf("read rsi state: %w", err)
	}
	o.stateRevision = rev
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var state RSIPersistedState
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		return fmt.Errorf("restore rsi state json: %w", err)
	}
	if len(state.ChampionSnapshot.Entries) > 0 {
		if err := o.championTable.Restore(state.ChampionSnapshot); err != nil {
			return fmt.Errorf("restore rsi champion: %w", err)
		}
	}
	if state.ChampionHistory != nil {
		o.championHistory = state.ChampionHistory
	}
	if len(state.Breakers) > 0 {
		cells := make([]promotionlifecycle.FuseCell, 0, len(state.Breakers))
		for _, b := range state.Breakers {
			cells = append(cells, promotionlifecycle.FuseCell{
				ScopeKey:   b.ScopeKey,
				ServiceID:  b.ServiceID,
				ProviderID: b.ProviderID,
				State:      b.State,
				Reason:     b.Reason,
				Opens:      b.Opens,
			})
		}
		if err := o.breakerTable.Restore(cells); err != nil {
			return fmt.Errorf("restore rsi breakers: %w", err)
		}
	}
	if state.BaselineMetrics.Samples > 0 {
		o.baselineMetrics = state.BaselineMetrics
	}
	o.iterationsUsed = state.IterationsUsed
	if state.BudgetState != nil {
		ledger, err := interaction.RestoreEvolutionBudgetLedger(*state.BudgetState)
		if err != nil {
			return fmt.Errorf("restore rsi budget ledger: %w", err)
		}
		o.budgetLedger = ledger
	} else if o.budgetLedger == nil {
		o.budgetLedger = interaction.NewEvolutionBudgetLedger()
	}
	o.cycleHistory = state.CycleHistory
	o.reflectionHistory = state.ReflectionHistory
	o.selfControlHistory = state.SelfControlHistory
	o.capabilities = state.Capabilities
	if state.ToolRankingHistory != nil {
		o.toolRankingHistory = append([]RSIToolRankingBindingState(nil), state.ToolRankingHistory...)
	}
	if state.PluginActiveBindings != nil {
		o.pluginActiveBindings = state.PluginActiveBindings
	}
	if state.PluginBindingHistory != nil {
		o.pluginBindingHistory = state.PluginBindingHistory
	}
	if state.SkillActiveBindings != nil {
		o.skillActiveBindings = state.SkillActiveBindings
	}
	if state.SkillBindingHistory != nil {
		o.skillBindingHistory = state.SkillBindingHistory
	}
	if o.skillActiveBindings == nil {
		o.skillActiveBindings = make(map[string]RSISkillBindingState)
	}
	if o.skillBindingHistory == nil {
		o.skillBindingHistory = make(map[string][]RSISkillBindingState)
	}
	if state.UserOverrideGenerations != nil {
		o.userOverrideGeneration = state.UserOverrideGenerations
	}
	if o.userOverrideGeneration == nil {
		o.userOverrideGeneration = make(map[string]uint64)
	}
	if state.RecoveryDrifts != nil {
		o.recoveryDrifts = append([]RSIRecoveryDrift(nil), state.RecoveryDrifts...)
	}
	if state.StrategyActive != nil || state.StrategyHistory != nil {
		if o.strategyLoader == nil {
			return errors.New("rsi: strategy loader unavailable for persisted strategy bindings")
		}
		if err := o.strategyLoader.Restore(state.StrategyActive, state.StrategyHistory); err != nil {
			return fmt.Errorf("restore rsi strategy bindings: %w", err)
		}
	}
	if state.StrategyDedicatedActive != nil || state.StrategyDedicatedHistory != nil {
		if o.strategyLoader == nil {
			return errors.New("rsi: strategy loader unavailable for persisted dedicated strategy bindings")
		}
		if err := o.strategyLoader.RestoreDedicated(state.StrategyDedicatedActive, state.StrategyDedicatedHistory); err != nil {
			return fmt.Errorf("restore rsi dedicated strategy bindings: %w", err)
		}
	}
	if len(state.PreAuthorizations) > 0 {
		if o.preAuthorizations == nil {
			o.preAuthorizations = make(map[string]interaction.PreAuthorization, len(state.PreAuthorizations))
		}
		for _, item := range state.PreAuthorizations {
			if err := item.Valid(); err != nil {
				// 持久化内容不可信时直接丢弃该条预授权：撤销等价于不再可用，
				// 绝不让被篡改的授权重新获得自动晋升能力。
				continue
			}
			o.preAuthorizations[item.ID] = item
		}
	}
	if state.ToolRankingActive != nil {
		copied := *state.ToolRankingActive
		o.toolRankingActive = &copied
		if err := o.restoreToolRankingBindingLocked(copied); err != nil {
			return fmt.Errorf("restore rsi tool ranking binding: %w", err)
		}
	}
	for targetID, binding := range o.pluginActiveBindings {
		if strings.TrimSpace(binding.CandidateID) == "" {
			continue
		}
		if strings.TrimSpace(binding.RuntimeCandidateID) == "" || strings.TrimSpace(binding.RuntimeInstanceID) == "" {
			o.recoveryDrifts = append(o.recoveryDrifts, RSIRecoveryDrift{
				TargetID: targetID, Kind: "plugin", ChampionVersion: binding.ChampionVersion,
				ActualDigest: binding.SnapshotHash, Outcome: RSIRecoveryOutcomeUnverified,
				Reason:     "persisted plugin binding has no host runtime identity",
				ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
			})
			delete(o.pluginActiveBindings, targetID)
			continue
		}
		if _, _, err := o.registerPromotedPluginProvider(context.Background(), interaction.EvolutionCandidate{
			ID:              binding.CandidateID,
			TargetKind:      interaction.EvolutionTargetKindPlugin,
			TargetID:        binding.TargetID,
			ArtifactDigest:  binding.ArtifactDigest,
			ContractVersion: binding.ContractVersion,
			EntryPoint:      binding.EntryPoint,
			SnapshotHash:    binding.SnapshotHash,
		}, binding.RuntimeCandidateID, binding.RuntimeInstanceID, binding.SnapshotHash, binding.EntryPoint); err != nil {
			// 宿主未启动/产物丢失时不得留下「已绑定」残影：该条注册判为待核实，
			// 从活跃镜像中移除并保留原始错误链，后续由对账与 Status 暴露。
			o.recoveryDrifts = append(o.recoveryDrifts, RSIRecoveryDrift{
				TargetID: targetID, Kind: "plugin", ChampionVersion: binding.ChampionVersion,
				ActualDigest: binding.SnapshotHash, Outcome: RSIRecoveryOutcomeUnverified,
				Reason:     fmt.Sprintf("plugin host runtime unavailable after restart: %v", err),
				ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
			})
			delete(o.pluginActiveBindings, targetID)
			continue
		}
		if o.kernelContainer != nil {
			o.kernelContainer.InvalidateRouteState()
		}
	}
	return nil
}

func (o *rsiOrchestrator) currentBreakersLocked() []RSIBreakerRecord {
	cells := o.breakerTable.Cells()
	out := make([]RSIBreakerRecord, 0, len(cells))
	for _, cell := range cells {
		if cell.State != promotionlifecycle.BreakerOpen && cell.Opens == 0 {
			continue
		}
		out = append(out, RSIBreakerRecord{
			ScopeKey:   cell.ScopeKey,
			ServiceID:  cell.ServiceID,
			ProviderID: cell.ProviderID,
			State:      cell.State,
			Reason:     cell.Reason,
			Opens:      cell.Opens,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ScopeKey+out[i].ProviderID < out[j].ScopeKey+out[j].ProviderID
	})
	return out
}

func (o *rsiOrchestrator) persistStateLocked() error {
	if o == nil {
		return errors.New("rsi: orchestrator unavailable")
	}
	if err := o.promotionFaults.persistenceError; err != nil {
		return err
	}
	if o.settingsStore == nil {
		return nil
	}
	budgetState := o.budgetLedger.State()
	var activeStrategies map[string]interaction.StrategyCandidateConfig
	var historyStrategies map[string][]interaction.StrategyCandidateConfig
	var dedicatedActiveStrategies map[string]interaction.StrategyTargetConfig
	var dedicatedHistoryStrategies map[string][]interaction.StrategyTargetConfig
	if o.strategyLoader != nil {
		activeStrategies, historyStrategies = o.strategyLoader.Snapshot()
		dedicatedActiveStrategies, dedicatedHistoryStrategies = o.strategyLoader.DedicatedSnapshot()
	}
	state := RSIPersistedState{
		ChampionSnapshot:         o.championTable.Snapshot(),
		ChampionHistory:          o.championHistory,
		Breakers:                 o.currentBreakersLocked(),
		BaselineMetrics:          o.baselineMetrics,
		IterationsUsed:           o.iterationsUsed,
		BudgetState:              &budgetState,
		CycleHistory:             trimSliceTail(o.cycleHistory, 40),
		ReflectionHistory:        trimSliceTail(o.reflectionHistory, 40),
		SelfControlHistory:       trimSliceTail(o.selfControlHistory, 40),
		Capabilities:             trimSliceTail(o.capabilities, 40),
		ToolRankingActive:        o.toolRankingActive,
		ToolRankingHistory:       trimSliceTail(o.toolRankingHistory, 20),
		PluginActiveBindings:     o.pluginActiveBindings,
		PluginBindingHistory:     trimPluginBindingHistory(o.pluginBindingHistory),
		SkillActiveBindings:      o.skillActiveBindings,
		SkillBindingHistory:      trimSkillBindingHistory(o.skillBindingHistory),
		StrategyActive:           activeStrategies,
		StrategyHistory:          trimStrategyBindingHistory(historyStrategies),
		StrategyDedicatedActive:  dedicatedActiveStrategies,
		StrategyDedicatedHistory: trimDedicatedStrategyBindingHistory(dedicatedHistoryStrategies),
		UserOverrideGenerations:  o.userOverrideGeneration,
		RecoveryDrifts:           trimSliceTail(o.recoveryDrifts, 40),
		PreAuthorizations:        preAuthorizationSliceLocked(o.preAuthorizations),
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal rsi state: %w", err)
	}
	_, currentRev, err := o.settingsStore.Get(rsiStateStorageKey)
	if err != nil {
		return fmt.Errorf("read rsi state revision: %w", err)
	}
	nextRev, err := o.settingsStore.SetWithCAS(rsiStateStorageKey, string(encoded), currentRev)
	if err != nil {
		return fmt.Errorf("persist rsi state cas: %w", err)
	}
	o.stateRevision = nextRev
	// 快照只服务 UI 摘要（上方 40/20 裁剪保留不变）；长期历史与回退源以
	// 持久化账本为准，在此同步追加，失败按原始错误链上报。
	if syncErr := o.syncDurableHistoryLocked(); syncErr != nil {
		return fmt.Errorf("sync rsi durable history: %w", syncErr)
	}
	o.persistenceError = ""
	return nil
}

func trimSliceTail[T any](items []T, limit int) []T {
	if limit <= 0 || len(items) <= limit {
		return items
	}
	return append([]T(nil), items[len(items)-limit:]...)
}

func trimStrategyBindingHistory(history map[string][]interaction.StrategyCandidateConfig) map[string][]interaction.StrategyCandidateConfig {
	if len(history) == 0 {
		return history
	}
	trimmed := make(map[string][]interaction.StrategyCandidateConfig, len(history))
	for targetID, entries := range history {
		trimmed[targetID] = trimSliceTail(entries, rsiPluginBindingHistoryLimit)
	}
	return trimmed
}

func trimDedicatedStrategyBindingHistory(history map[string][]interaction.StrategyTargetConfig) map[string][]interaction.StrategyTargetConfig {
	if len(history) == 0 {
		return history
	}
	trimmed := make(map[string][]interaction.StrategyTargetConfig, len(history))
	for targetID, entries := range history {
		trimmed[targetID] = trimSliceTail(entries, rsiPluginBindingHistoryLimit)
	}
	return trimmed
}

func trimPluginBindingHistory(history map[string][]RSIPluginBindingState) map[string][]RSIPluginBindingState {
	if len(history) == 0 {
		return history
	}
	trimmed := make(map[string][]RSIPluginBindingState, len(history))
	for targetID, entries := range history {
		trimmed[targetID] = trimSliceTail(entries, rsiPluginBindingHistoryLimit)
	}
	return trimmed
}

func buildRSIChatObservation(scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error) (*coredecision.Observation, error) {
	if strings.TrimSpace(scope.CharacterID) == "" || strings.TrimSpace(requestID) == "" {
		return nil, errors.New("rsi: chat observation requires character and request identity")
	}
	evidence, err := json.Marshal(struct {
		UserMessage    string `json:"userMessage"`
		AssistantReply string `json:"assistantReply"`
	}{UserMessage: userMessage, AssistantReply: assistantReply})
	if err != nil {
		return nil, fmt.Errorf("rsi: encode chat observation: %w", err)
	}
	outcome := coredecision.ObservationOutcomeSucceeded
	var obsErr *coredecision.ObservationError
	if turnErr != nil {
		outcome = coredecision.ObservationOutcomeFailed
		obsErr = &coredecision.ObservationError{Code: "CHAT_TURN_FAILED", Message: turnErr.Error()}
	}
	return &coredecision.Observation{
		Version:        coredecision.ObservationVersionV1,
		ID:             "chat-request-" + strings.TrimSpace(requestID) + "-" + string(outcome),
		InteractionID:  strings.TrimSpace(turnID),
		RequestID:      strings.TrimSpace(requestID),
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
		Kind:           coredecision.ObservationKindToolResult,
		TargetKind:     coredecision.ObservationTargetTool,
		Outcome:        outcome,
		ToolID:         "chat.ingress",
		Evidence: coredecision.ObservationEvidence{
			Structured: evidence,
			Error:      obsErr,
			Metadata:   map[string]any{"userMessageId": userMessageID, "executionId": executionID},
		},
		ObservedAt: time.Now().UTC(),
	}, nil
}

// EvolutionIngressReceipt 是正常聊天 ingress 的进化回执。字段全部来自已持久化的
// goal/campaign 记录与运行开关，绝不由模型文本推测；Created/CampaignCreated 表达幂等语义。
type EvolutionIngressReceipt struct {
	GoalID           string `json:"goalId,omitempty"`
	GoalStatus       string `json:"goalStatus,omitempty"`
	TargetKind       string `json:"targetKind,omitempty"`
	TargetID         string `json:"targetId,omitempty"`
	CampaignID       string `json:"campaignId,omitempty"`
	CampaignStatus   string `json:"campaignStatus,omitempty"`
	Status           string `json:"status,omitempty"`
	Queued           bool   `json:"queued"`
	Created          bool   `json:"created"`
	CampaignCreated  bool   `json:"campaignCreated"`
	DeferCode        string `json:"deferCode,omitempty"`
	CapabilityReused bool   `json:"capabilityReused"`
	CapabilityID     string `json:"capabilityId,omitempty"`
}

const (
	EvolutionReceiptAccepted           = "accepted"
	EvolutionReceiptPendingTarget      = "pending_target"
	EvolutionReceiptAutoEvolveDisabled = "auto_evolve_disabled"
	EvolutionReceiptRunning            = "running"
	EvolutionReceiptFailed             = "failed"
	EvolutionReceiptWaitingApproval    = "waiting_approval"
	EvolutionReceiptApplied            = "applied"
	EvolutionReceiptPaused             = "paused"
	EvolutionReceiptCancelled          = "cancelled"
	EvolutionReceiptUnknown            = "unknown"
	EvolutionReceiptCapabilityReused   = "capability_reused"
)

// evolutionReceiptCampaignStatus 把真实 campaign 状态映射成回执状态。关闭自动进化时
// queued 表示"已入队但不会被调度推进"，与 StepCampaign 的 auto_evolve_disabled defer 码一致。
func evolutionReceiptCampaignStatus(campaignStatus string, autoEvolveEnabled bool) string {
	switch strings.ToLower(strings.TrimSpace(campaignStatus)) {
	case string(CampaignStatusQueued):
		if !autoEvolveEnabled {
			return EvolutionReceiptAutoEvolveDisabled
		}
		return EvolutionReceiptAccepted
	case string(CampaignStatusRunning):
		return EvolutionReceiptRunning
	case string(CampaignStatusFailed):
		return EvolutionReceiptFailed
	case string(CampaignStatusWaitingApproval):
		return EvolutionReceiptWaitingApproval
	case string(CampaignStatusCompleted), string(CampaignStatusAppliedUnverified):
		return EvolutionReceiptApplied
	case string(CampaignStatusPaused):
		return EvolutionReceiptPaused
	case string(CampaignStatusCancelled):
		return EvolutionReceiptCancelled
	default:
		return EvolutionReceiptUnknown
	}
}

// newEvolutionIngressReceipt 从 submitResolvedGoal 的真实结果构造回执；没有目标提交时返回零值。
func newEvolutionIngressReceipt(result rsiGoalSubmissionResult, autoEvolveEnabled bool) EvolutionIngressReceipt {
	if result.ReusedCapability != nil {
		return EvolutionIngressReceipt{
			Status:           EvolutionReceiptCapabilityReused,
			CapabilityReused: true,
			CapabilityID:     result.ReusedCapability.CapabilityID,
			TargetKind:       result.ReusedCapability.Kind,
			TargetID:         result.ReusedCapability.CapabilityID,
		}
	}
	if result.Goal.ID == "" {
		return EvolutionIngressReceipt{}
	}
	receipt := EvolutionIngressReceipt{
		GoalID:          result.Goal.ID,
		GoalStatus:      string(result.Goal.Status),
		TargetKind:      result.Goal.TargetKind,
		TargetID:        result.Goal.TargetID,
		Created:         result.GoalCreated,
		CampaignCreated: result.CampaignCreated,
	}
	if result.Campaign != nil {
		snapshot := *result.Campaign
		receipt.CampaignID = snapshot.ID
		receipt.CampaignStatus = snapshot.Status
		receipt.Queued = snapshot.Status == string(CampaignStatusQueued) || snapshot.Status == string(CampaignStatusPaused)
		receipt.Status = evolutionReceiptCampaignStatus(snapshot.Status, autoEvolveEnabled)
		if receipt.Status == EvolutionReceiptAutoEvolveDisabled {
			receipt.DeferCode = "auto_evolve_disabled"
		}
		return receipt
	}
	if result.Goal.Status == interaction.EvolutionPendingTarget {
		receipt.Status = EvolutionReceiptPendingTarget
		return receipt
	}
	receipt.Status = string(result.Goal.Status)
	return receipt
}

// ObserveChatTurn 保持既有错误口径，仅在不关心回执的调用方使用。
func (o *rsiOrchestrator) ObserveChatTurn(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error) error {
	_, err := o.observeChatTurn(ctx, scope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply, turnErr, true)
	return err
}

// ObserveChatTurnWithReceipt 在观察聊天轮次的同时返回结构化进化回执，供 ingress 附在响应扩展字段。
func (o *rsiOrchestrator) ObserveChatTurnWithReceipt(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error) (EvolutionIngressReceipt, error) {
	return o.observeChatTurnWithReceipt(ctx, scope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply, turnErr, true)
}

func (o *rsiOrchestrator) observeChatTurnWithReceipt(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error, directUser bool) (EvolutionIngressReceipt, error) {
	return o.observeChatTurn(ctx, scope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply, turnErr, directUser)
}

func (o *rsiOrchestrator) observeChatTurn(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply string, turnErr error, directUser bool) (EvolutionIngressReceipt, error) {
	if o == nil || o.reflection == nil {
		return EvolutionIngressReceipt{}, errors.New("rsi: reflection service unavailable")
	}
	if err := ctx.Err(); err != nil {
		return EvolutionIngressReceipt{}, err
	}
	obs, err := buildRSIChatObservation(scope, requestID, turnID, userMessageID, executionID, userMessage, assistantReply, turnErr)
	if err != nil {
		return EvolutionIngressReceipt{}, err
	}

	var submission rsiGoalSubmissionResult
	var goalErr error
	if directUser && turnErr == nil && strings.TrimSpace(userMessage) != "" && o.evolutionStore != nil {
		submission, goalErr = o.commitEvolutionGoalFromTurn(ctx, scope, requestID, turnID, userMessageID, userMessage)
	}
	receipt := newEvolutionIngressReceipt(submission, o.IsAutoEvolveEnabled())

	if !o.IsAutoReflectEnabled() {
		rec := RSIReflectionRecord{
			ID:            obs.ID,
			ScopeKey:      interaction.NewReflectionScopeKey(scope).String(),
			Suppressed:    true,
			TriggerReason: "disabled by rsi.auto_reflect=false",
			RecordedAt:    time.Now().UTC().Format(time.RFC3339),
		}
		o.mu.Lock()
		o.reflectionHistory = append(o.reflectionHistory, rec)
		persistErr := o.persistStateLocked()
		if persistErr != nil {
			o.persistenceError = persistErr.Error()
		}
		o.mu.Unlock()
		return receipt, errors.Join(goalErr, persistErr)
	}

	res, err := o.reflection.ProcessReflection(ctx, interaction.ReflectionProcessInput{
		Scope:       scope,
		Observation: obs,
		Now:         time.Now().UTC(),
	})
	rec := buildReflectionRecord(obs.ID, scope, res, err)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.reflectionHistory = append(o.reflectionHistory, rec)
	persistErr := o.persistStateLocked()
	if persistErr != nil {
		o.persistenceError = persistErr.Error()
	}
	return receipt, errors.Join(goalErr, err, persistErr)
}

// rsiGoalSubmission 是用户目标提交的共享输入。聊天观察与自然语言工具入口共用
// submitResolvedGoal；结构化 targetKind/targetId 提示允许缺省，缺省时按 objective 文本解析。
type rsiGoalSubmission struct {
	SpaceID        string
	CharacterID    string
	ConversationID string
	ThreadID       string
	RequestID      string
	TurnID         string
	UserMessageID  string
	OriginType     string
	Objective      string
	Scope          string
	TargetKindHint string
	TargetIDHint   string
}

type rsiGoalSubmissionResult struct {
	Goal            interaction.EvolutionGoal
	GoalCreated     bool
	Campaign        *RSICampaignRecord
	CampaignCreated bool
	// ReusedCapability 非空表示 R03-01 检索先行命中现成能力：未创建目标，直接复用。
	ReusedCapability *RSICapabilityReuseEvidence
}

// submitResolvedGoal 是用户目标的共享提交内核：目标解析 → 持久化目标 → CAS 补全目标 →
// 可选 continuity 关联 → 入队 campaign。ThreadID 只是可选关联，不再是入队前置条件；
// 只有已解析且处于 proposed 的目标才进入队列。SourceRequestID 幂等去重由 UpsertGoalFromOrigin 保证。
func (o *rsiOrchestrator) submitResolvedGoal(ctx context.Context, in rsiGoalSubmission) (rsiGoalSubmissionResult, error) {
	if o == nil || o.evolutionStore == nil {
		return rsiGoalSubmissionResult{}, errors.New("rsi: evolution store unavailable")
	}
	spaceScope := strings.TrimSpace(in.SpaceID)
	if spaceScope == "" {
		return rsiGoalSubmissionResult{}, errors.New("rsi: authenticated space is required for evolution goal")
	}
	objective := strings.TrimSpace(in.Objective)
	if objective == "" {
		return rsiGoalSubmissionResult{}, errors.New("rsi: goal objective is required")
	}
	scope := strings.TrimSpace(in.Scope)
	if scope == "" {
		scope = "space:" + spaceScope
	}
	var refs []string
	if messageID := strings.TrimSpace(in.UserMessageID); messageID != "" {
		refs = append(refs, messageID)
	}
	if requestID := strings.TrimSpace(in.RequestID); requestID != "" {
		refs = append(refs, "request:"+requestID)
	}
	resolution := o.resolveGoalSubmissionTarget(objective, scope, in.TargetKindHint, in.TargetIDHint)
	var requirements *RSICapabilityRequirement
	plan := o.planCapabilityDiscoveryFirst(ctx, in, scope, resolution)
	if plan.err != nil {
		return rsiGoalSubmissionResult{}, plan.err
	}
	if plan.reuse != nil {
		return rsiGoalSubmissionResult{ReusedCapability: plan.reuse}, nil
	}
	resolution = plan.resolution
	requirements = plan.requirements
	if requirements != nil {
		refs = append(refs, rsiRequirementRef(*requirements))
	}
	goalInput := interaction.EvolutionGoal{
		OriginType:      strings.TrimSpace(in.OriginType),
		SpaceID:         spaceScope,
		CharacterID:     in.CharacterID,
		ConversationID:  in.ConversationID,
		SourceRequestID: strings.TrimSpace(in.RequestID),
		SourceTurnID:    strings.TrimSpace(in.TurnID),
		UserMessageID:   strings.TrimSpace(in.UserMessageID),
		Objective:       objective,
		Scope:           scope,
		EvidenceRefs:    refs,
	}
	if requirements != nil {
		goalInput.BudgetRef = RSICapabilityRequirementContract
	}
	if resolution.Resolved {
		goalInput.TargetKind = resolution.TargetKind
		goalInput.TargetID = resolution.TargetID
	} else {
		goalInput.Status = interaction.EvolutionPendingTarget
	}
	goal, goalCreated, err := o.evolutionStore.UpsertGoalFromOrigin(ctx, goalInput)
	if err != nil {
		return rsiGoalSubmissionResult{}, err
	}
	if resolution.Resolved && (goal.Status == interaction.EvolutionPendingTarget || (goal.Status == interaction.EvolutionProposed && strings.TrimSpace(goal.TargetID) == "")) {
		goal, err = o.evolutionStore.ResolveGoalTarget(ctx, goal.ID, spaceScope, goal.Revision, interaction.EvolvableTarget{Kind: resolution.TargetKind, ID: resolution.TargetID}, scope)
		if err != nil {
			return rsiGoalSubmissionResult{}, err
		}
	}
	var evidenceErr, enqueueErr error
	if threadID := strings.TrimSpace(in.ThreadID); threadID != "" {
		goal, evidenceErr = o.evolutionStore.AddGoalEvidence(ctx, goal.ID, spaceScope, "continuity:"+threadID)
	}
	result := rsiGoalSubmissionResult{Goal: goal, GoalCreated: goalCreated}
	if goal.Status == interaction.EvolutionProposed && strings.TrimSpace(goal.TargetKind) != "" && strings.TrimSpace(goal.TargetID) != "" {
		runner := o.CampaignRunner()
		if runner == nil {
			enqueueErr = errors.New("rsi: campaign runner unavailable for user goal")
		} else {
			campaign, created, err := runner.EnqueueGoal(ctx, goal)
			if err != nil {
				enqueueErr = err
			} else {
				snapshot := campaign
				if requirements != nil {
					stamped, stampErr := o.stampCampaignCapabilityRequirement(ctx, snapshot.ID, snapshot.SpaceID, *requirements)
					if stampErr != nil {
						enqueueErr = stampErr
					} else {
						snapshot.CheckpointJSON = stamped
					}
				}
				result.Campaign = &snapshot
				result.CampaignCreated = created
			}
		}
	}
	return result, errors.Join(evidenceErr, enqueueErr)
}

// resolveGoalSubmissionTarget 优先采用可校验的结构化目标提示，否则回落到文本解析。
// 非法提示（例如 knowledge 类）不会直接落库，而是继续走 R01-01 的解析链。
func (o *rsiOrchestrator) resolveGoalSubmissionTarget(objective, scope, targetKindHint, targetIDHint string) RSIGoalTargetResolution {
	kind := strings.ToLower(strings.TrimSpace(targetKindHint))
	id := strings.TrimSpace(targetIDHint)
	if kind != "" && id != "" {
		if normalized, err := interaction.ValidateEvolvableTarget(interaction.EvolvableTarget{Kind: kind, ID: id}); err == nil {
			return RSIGoalTargetResolution{Resolved: true, TargetKind: normalized.Kind, TargetID: normalized.ID, Scope: scope, Contract: goalTargetContract(normalized.Kind)}
		}
	}
	return o.resolveChatGoalTarget(objective, scope)
}

// sourceTrustFromScope 把入口可信来源分级映射为 chat.SourceTrust。
// 空值保持历史行为（本地 UI/可信设备直连观察入口）；只有 direct_user 才允许提交目标，
// 引用文本与其它非直接来源一律按聊天数据处理，避免渠道对端文字创建用户目标。
func sourceTrustFromScope(source string) chat.SourceTrust {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "", string(chat.TrustDirectUser):
		return chat.TrustDirectUser
	case string(chat.TrustToolOutput), string(chat.TrustPlugin), string(chat.TrustSystem):
		return chat.SourceTrust(strings.ToLower(strings.TrimSpace(source)))
	default:
		return chat.TrustQuotedText
	}
}

// commitEvolutionGoalFromTurn 是聊天进化目标的统一提交入口：分类 → submitResolvedGoal
// （目标解析 → 持久化目标 → 可选 continuity 关联 → 入队 campaign）。
// ThreadID 只是可选关联，不再是入队前置条件；只有已解析且处于 proposed 的目标才进入队列。
// 返回真实提交结果供回执使用；非进化意图或不可执行时返回零值且不产生错误。
func (o *rsiOrchestrator) commitEvolutionGoalFromTurn(ctx context.Context, scope interaction.InteractionScope, requestID, turnID, userMessageID, userMessage string) (rsiGoalSubmissionResult, error) {
	if o == nil || o.evolutionStore == nil {
		return rsiGoalSubmissionResult{}, errors.New("rsi: evolution store unavailable")
	}
	intent, err := chat.ClassifyInteraction(ctx, chat.InteractionInput{
		Text:   userMessage,
		Source: sourceTrustFromScope(scope.Source),
		Scope:  chat.ScopeConversation,
	})
	if err != nil {
		return rsiGoalSubmissionResult{}, err
	}
	if intent.Class != chat.ClassEvolve || !intent.Actionable {
		return rsiGoalSubmissionResult{}, nil
	}
	return o.submitResolvedGoal(ctx, rsiGoalSubmission{
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
		ThreadID:       scope.ThreadID,
		RequestID:      requestID,
		TurnID:         turnID,
		UserMessageID:  userMessageID,
		OriginType:     "user_explicit",
		Objective:      userMessage,
	})
}

func (o *rsiOrchestrator) TriggerReflection(ctx context.Context, req RSIReflectRequest) (RSIReflectionRecord, error) {
	if o == nil {
		return RSIReflectionRecord{}, errors.New("rsi: orchestrator unavailable")
	}
	scope := req.Scope
	if strings.TrimSpace(scope.SpaceID) == "" {
		scope.SpaceID = "default"
	}
	if strings.TrimSpace(scope.CharacterID) == "" {
		scope.CharacterID = "default-companion"
	}
	if strings.TrimSpace(scope.ConversationID) == "" {
		scope.ConversationID = "rsi-reflection-console"
	}
	obsID := strings.TrimSpace(req.Observation)
	if obsID == "" {
		obsID = fmt.Sprintf("reflect-%d", time.Now().UTC().UnixNano())
	}
	outcome := coredecision.ObservationOutcomeSucceeded
	if strings.EqualFold(strings.TrimSpace(req.Outcome), string(coredecision.ObservationOutcomeFailed)) {
		outcome = coredecision.ObservationOutcomeFailed
	}
	toolID := strings.TrimSpace(req.ToolID)
	if toolID == "" {
		toolID = "rsi.reflection"
	}
	now := time.Now().UTC()
	if req.Force {
		now = now.Add(24 * time.Hour)
	}
	obs := &coredecision.Observation{
		Version:        coredecision.ObservationVersionV1,
		ID:             obsID,
		InteractionID:  obsID,
		SpaceID:        scope.SpaceID,
		CharacterID:    scope.CharacterID,
		ConversationID: scope.ConversationID,
		Kind:           coredecision.ObservationKindToolResult,
		TargetKind:     coredecision.ObservationTargetTool,
		Outcome:        outcome,
		ToolID:         toolID,
		Evidence: coredecision.ObservationEvidence{
			Contents: []coredecision.ObservationContent{{Kind: coredecision.ObservationContentText, Text: strings.TrimSpace(req.Summary)}},
		},
		ObservedAt: now,
	}
	res, err := o.reflection.ProcessReflection(ctx, interaction.ReflectionProcessInput{
		Scope:       scope,
		Observation: obs,
		Now:         now,
	})
	rec := buildReflectionRecord(obsID, scope, res, err)
	o.mu.Lock()
	o.reflectionHistory = append(o.reflectionHistory, rec)
	persistErr := o.persistStateLocked()
	o.mu.Unlock()
	return rec, errors.Join(err, persistErr)
}

// SetBudgetUsageSimulator 注入模拟模型用量：返回值即单次周期占用的预算单位。
// 生产默认每次周期预留 1 单位；测试可用它模拟真实 token/调用成本。
func (o *rsiOrchestrator) SetBudgetUsageSimulator(fn func(RSIEvolutionCycleRequest) int) {
	if o == nil {
		return
	}
	o.mu.Lock()
	o.budgetUsageFn = fn
	o.mu.Unlock()
}

// UpdateEvolutionBudgetLimit 调整某个层级（用户/目标/轮次/全局硬上限）的限额。
// 提高限额后，此前因预算耗尽被暂停的周期可恢复；降低限额不得低于已提交用量。
func (o *rsiOrchestrator) UpdateEvolutionBudgetLimit(scope interaction.BudgetScope, limit int) (interaction.EvolutionBudgetAccount, error) {
	if o == nil || o.budgetLedger == nil {
		return interaction.EvolutionBudgetAccount{}, errors.New("rsi: budget ledger unavailable")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	account, err := o.budgetLedger.SetLimit(scope, limit)
	if err != nil {
		return interaction.EvolutionBudgetAccount{}, err
	}
	if err := o.persistStateLocked(); err != nil {
		return interaction.EvolutionBudgetAccount{}, err
	}
	return account, nil
}

// EvolutionBudgetAccount 返回指定层级的累计预算账户，供状态展示与审计。
func (o *rsiOrchestrator) EvolutionBudgetAccount(scope interaction.BudgetScope) (interaction.EvolutionBudgetAccount, bool) {
	if o == nil || o.budgetLedger == nil {
		return interaction.EvolutionBudgetAccount{}, false
	}
	return o.budgetLedger.Account(scope)
}

func rsiBudgetScopes(spaceID, targetKind, targetID, objective, approverID string) (user, target, round, global interaction.BudgetScope) {
	cleanSpace := strings.TrimSpace(spaceID)
	cleanApprover := strings.TrimSpace(approverID)
	if cleanApprover == "" {
		cleanApprover = "anonymous"
	}
	user = interaction.BudgetScope{Kind: interaction.BudgetScopeUser, Key: cleanSpace + "\x00" + cleanApprover}
	target = interaction.BudgetScope{Kind: interaction.BudgetScopeTarget, Key: strings.TrimSpace(targetKind) + "\x00" + strings.TrimSpace(targetID)}
	round = interaction.BudgetScope{Kind: interaction.BudgetScopeRound, Key: target.Key + "\x00" + strings.TrimSpace(objective)}
	global = interaction.BudgetScope{Kind: interaction.BudgetScopeGlobal, Key: "rsi"}
	return user, target, round, global
}

// reserveEvolutionBudget 在周期真正开始前跨四个层级原子预留。用户层级默认
// 不设上限（limit=0），目标与轮次沿用本次请求额度，全局使用硬上限。
func (o *rsiOrchestrator) reserveEvolutionBudget(cycleID, spaceID, targetKind, targetID, objective, approverID string, req RSIEvolutionCycleRequest, cost int) (string, error) {
	if o == nil || o.budgetLedger == nil {
		return "", errors.New("rsi: budget ledger unavailable")
	}
	if cost <= 0 {
		cost = 1
	}
	limit := req.BudgetLimit
	if limit <= 0 {
		limit = rsiBudgetDefaultLimit
	}
	user, target, round, global := rsiBudgetScopes(spaceID, targetKind, targetID, objective, approverID)
	reservationID := "budget:" + cycleID
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, err := o.budgetLedger.EnsureAccount(user, 0); err != nil {
		return "", fmt.Errorf("rsi: register user budget: %w", err)
	}
	if _, err := o.budgetLedger.EnsureAccount(target, limit); err != nil {
		return "", fmt.Errorf("rsi: register target budget: %w", err)
	}
	if _, err := o.budgetLedger.EnsureAccount(round, limit); err != nil {
		return "", fmt.Errorf("rsi: register round budget: %w", err)
	}
	if _, err := o.budgetLedger.EnsureAccount(global, rsiBudgetHardLimit); err != nil {
		return "", fmt.Errorf("rsi: register global budget: %w", err)
	}
	entries := []interaction.BudgetReservationEntry{
		{Scope: user, Amount: cost},
		{Scope: target, Amount: cost},
		{Scope: round, Amount: cost},
		{Scope: global, Amount: cost},
	}
	if err := o.budgetLedger.Reserve(reservationID, entries); err != nil {
		return "", err
	}
	if err := o.persistStateLocked(); err != nil {
		// 预留已落账本但快照未持久化：回滚内存预留，避免重启后永久占用。
		_ = o.budgetLedger.Settle(reservationID, interaction.BudgetSettlementRelease, 0)
		return "", fmt.Errorf("rsi: persist budget reservation: %w", err)
	}
	return reservationID, nil
}

// settleEvolutionBudget 结束预留并持久化。结算失败只回报错误，不回滚账本：
// 账本已反映真实占用，回滚反而会制造超额可用。
func (o *rsiOrchestrator) settleEvolutionBudget(reservationID string, mode interaction.BudgetSettlementMode, actual int) error {
	if o == nil || o.budgetLedger == nil {
		return errors.New("rsi: budget ledger unavailable")
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if err := o.budgetLedger.Settle(reservationID, mode, actual); err != nil {
		return err
	}
	if err := o.persistStateLocked(); err != nil {
		return fmt.Errorf("rsi: persist budget settlement: %w", err)
	}
	return nil
}

func buildReflectionRecord(obsID string, scope interaction.InteractionScope, res interaction.ReflectionProcessResult, err error) RSIReflectionRecord {
	kinds := make([]string, 0, len(res.TriggerKinds))
	for _, kind := range res.TriggerKinds {
		kinds = append(kinds, string(kind))
	}
	rec := RSIReflectionRecord{
		ID:            obsID,
		ScopeKey:      interaction.NewReflectionScopeKey(scope).String(),
		Triggered:     res.Triggered,
		TriggerKinds:  kinds,
		Suppressed:    res.Suppressed,
		TriggerReason: res.TriggerReason,
		CandidateID:   res.CandidateID,
		Significant:   res.Significant,
		Approved:      res.Approved,
		Escalated:     res.Escalated,
		OutboxEventID: res.OutboxEventID,
		RecordedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	if err != nil {
		rec.Error = err.Error()
	}
	return rec
}

const (
	// rsiTrustedEvolutionSigner 是内核确认权威签发自动晋升决策时使用的可信主体。
	// 它不是候选主体，候选永远不能成为签发者。
	rsiTrustedEvolutionSigner = "amitia.rsi.trusted-evolution"
	// rsiPromotionScopeKey 是进化周期写操作使用的授权 scope 键。
	rsiPromotionScopeKey = "strategy"
)

// rsiHighRiskMarkers 命中任意一个即把晋升判为高风险，必须走人工审批。
// 注意不使用裸 "core"（会误伤 score），只匹配带分隔符或明确语义的标记。
var rsiHighRiskMarkers = []string{
	"sensitive",
	"credential",
	"secret",
	"private_key",
	"private-key",
	"privkey",
	"irreversible",
	"permission",
	"core.update",
	"core_change",
	"core-change",
	"core/",
	"/core",
	"core:",
	"core.",
	"core_",
	"data.export",
	"data_export",
	"export_data",
	"bulk.delete",
	"hard_delete",
	"destructive",
	"delete.all",
}

type rsiPromotionRisk struct {
	Level   string
	Reasons []string
}

func preAuthorizationSliceLocked(items map[string]interaction.PreAuthorization) []interaction.PreAuthorization {
	if len(items) == 0 {
		return nil
	}
	out := make([]interaction.PreAuthorization, 0, len(items))
	for _, item := range items {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func scanRSIHighRiskMarkers(field, value string, reasons *[]string) {
	lower := strings.ToLower(value)
	for _, marker := range rsiHighRiskMarkers {
		if strings.Contains(lower, marker) {
			*reasons = append(*reasons, fmt.Sprintf("%s 命中高风险标记 %q", field, marker))
			return
		}
	}
}

// classifyRSIPromotionRisk 只基于客观信号判断低/高风险：目标类别、目标是否已知、
// 副作用可逆性，以及 payload/副作用文本中的敏感、权限与 Core 变更标记。
func classifyRSIPromotionRisk(targetKind, targetID string, sideEffects []capability.RecordedSideEffect, payload map[string]string, knownTarget bool) rsiPromotionRisk {
	reasons := make([]string, 0)
	if !strings.EqualFold(strings.TrimSpace(targetKind), interaction.EvolutionTargetKindStrategy) {
		reasons = append(reasons, fmt.Sprintf("非策略类目标 %q 不属于低风险自动晋升", targetKind))
	}
	if !knownTarget {
		reasons = append(reasons, fmt.Sprintf("未知目标 %q 需要人工审批", targetID))
	}
	for _, effect := range sideEffects {
		if !effect.Reversible {
			reasons = append(reasons, fmt.Sprintf("存在不可逆副作用 type=%s target=%s", effect.Type, effect.Target))
		}
		scanRSIHighRiskMarkers("sideEffect.type", effect.Type, &reasons)
		scanRSIHighRiskMarkers("sideEffect.target", effect.Target, &reasons)
		scanRSIHighRiskMarkers("sideEffect.description", effect.Description, &reasons)
		for key, value := range effect.Metadata {
			scanRSIHighRiskMarkers("sideEffect.metadata.key", key, &reasons)
			scanRSIHighRiskMarkers("sideEffect.metadata.value", fmt.Sprint(value), &reasons)
		}
	}
	for key, value := range payload {
		scanRSIHighRiskMarkers("payload.key", key, &reasons)
		scanRSIHighRiskMarkers("payload.value", value, &reasons)
	}
	level := string(coreexec.PlanRiskLow)
	if len(reasons) > 0 {
		level = string(coreexec.PlanRiskHigh)
	}
	return rsiPromotionRisk{Level: level, Reasons: reasons}
}

// extractRequestedPromotionPermissions 从 payload 与副作用元数据中提取本次晋升
// 请求的权限集合，供预授权范围做子集校验。
func extractRequestedPromotionPermissions(req RSIEvolutionCycleRequest) []string {
	set := make(map[string]bool)
	add := func(raw string) {
		for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
			return r == ',' || r == ' ' || r == ';' || r == '|'
		}) {
			cleaned := strings.ToLower(strings.TrimSpace(part))
			if cleaned != "" {
				set[cleaned] = true
			}
		}
	}
	for key, value := range req.Payload {
		lowerKey := strings.ToLower(strings.TrimSpace(key))
		if lowerKey == "permissions" || lowerKey == "permission" || strings.HasSuffix(lowerKey, ".permissions") {
			add(value)
		}
	}
	for _, effect := range req.SideEffects {
		for key, value := range effect.Metadata {
			lowerKey := strings.ToLower(strings.TrimSpace(key))
			if lowerKey == "permissions" || lowerKey == "permission" || strings.HasSuffix(lowerKey, ".permissions") {
				add(fmt.Sprint(value))
			}
		}
	}
	out := make([]string, 0, len(set))
	for item := range set {
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}

// isKnownEvolutionTargetLocked 判断目标是否已有可验证的绑定记录。通配预授权下，
// 未知目标一律视为高风险，避免预授权被用来打开全新能力面。
func (o *rsiOrchestrator) isKnownEvolutionTargetLocked(targetID string) bool {
	targetID = strings.TrimSpace(targetID)
	if targetID == "" {
		return false
	}
	if _, ok := o.championTable.Lookup(targetID); ok {
		return true
	}
	if _, ok := baselineChampionForTarget(targetID); ok {
		return true
	}
	if _, ok := o.pluginActiveBindings[targetID]; ok {
		return true
	}
	return false
}

// resolvePreAuthorizedEvolution 在低风险且存在有效预授权时返回该预授权。
// 返回的 denial 文本始终非空（命中时为空），用于写入周期记录与审计。
func (o *rsiOrchestrator) resolvePreAuthorizedEvolution(spaceID, targetKind, targetID string, req RSIEvolutionCycleRequest, cost int, now time.Time) (interaction.PreAuthorization, string, error) {
	if o == nil {
		return interaction.PreAuthorization{}, "编排器不可用", errors.New("rsi: orchestrator unavailable")
	}
	o.mu.Lock()
	knownTarget := o.isKnownEvolutionTargetLocked(targetID)
	candidates := make([]interaction.PreAuthorization, 0)
	for _, item := range o.preAuthorizations {
		if item.SpaceID == spaceID {
			candidates = append(candidates, item)
		}
	}
	o.mu.Unlock()
	// 显式 target 的预授权本身就是用户划定的目标范围，可用于新目标；通配预授权
	// 则要求目标已经存在可验证绑定，避免借预授权打开全新能力面。
	effectiveKnownTarget := knownTarget
	if !effectiveKnownTarget {
		for _, item := range candidates {
			if strings.EqualFold(item.Target, targetID) {
				effectiveKnownTarget = true
				break
			}
		}
	}
	risk := classifyRSIPromotionRisk(targetKind, targetID, req.SideEffects, req.Payload, effectiveKnownTarget)
	if risk.Level != string(coreexec.PlanRiskLow) {
		denial := strings.Join(risk.Reasons, "; ")
		return interaction.PreAuthorization{}, denial, fmt.Errorf("%w: %s", ErrRSIPreAuthHighRisk, denial)
	}
	permissions := extractRequestedPromotionPermissions(req)
	denials := make([]string, 0, len(candidates)+1)
	for _, item := range candidates {
		if err := item.Allows(targetKind, targetID, rsiPromotionScopeKey, permissions, cost, now); err != nil {
			denials = append(denials, fmt.Sprintf("%s: %v", item.ID, err))
			continue
		}
		return item, "", nil
	}
	if len(denials) == 0 {
		denials = append(denials, "无匹配的预授权")
	}
	denial := strings.Join(denials, "; ")
	return interaction.PreAuthorization{}, denial, fmt.Errorf("%w: %s", ErrRSIPreAuthUnavailable, denial)
}

func rsiPreAuthorizedPromotionPlan(cycleID, targetKind, targetID, preAuthID string) coreexec.CallPlan {
	return coreexec.CallPlan{
		PlanID: "plan-" + cycleID,
		Calls: []coreexec.PlannedCall{
			{
				CallID:       "call-promote-preauthorized",
				Tool:         "system.evolution.promote_preauthorized",
				Risk:         coreexec.PlanRiskLow,
				Args:         map[string]interface{}{"targetKind": targetKind, "targetId": targetID, "preAuthId": preAuthID},
				RequiredArgs: []string{"targetKind", "targetId", "preAuthId"},
				Permitted:    true,
			},
		},
	}
}

func (o *rsiOrchestrator) RunEvolutionCycle(ctx context.Context, req RSIEvolutionCycleRequest) (rec RSICycleRecord, err error) {
	if o == nil {
		return RSICycleRecord{}, errors.New("rsi: orchestrator unavailable")
	}
	now := time.Now().UTC()
	cycleID := fmt.Sprintf("cycle-%d", now.UnixNano())
	rec = RSICycleRecord{
		SpaceID:    strings.TrimSpace(req.SpaceID),
		CycleID:    cycleID,
		TargetKind: strings.TrimSpace(req.TargetKind),
		TargetID:   strings.TrimSpace(req.TargetID),
		RecordedAt: now.Format(time.RFC3339),
	}
	if rec.TargetKind == "" {
		rec.TargetKind = interaction.EvolutionTargetKindStrategy
	}
	if rec.TargetID == "" {
		rec.TargetID = rsiProviderDefault
	}
	spaceID := strings.TrimSpace(req.SpaceID)
	if spaceID == "" {
		return rec, errors.New("rsi: authenticated space is required for evolution")
	}
	target := interaction.EvolvableTarget{
		Kind:        rec.TargetKind,
		ID:          rec.TargetID,
		StrategyKey: strings.TrimSpace(req.StrategyKey),
	}
	if target.Kind == interaction.EvolutionTargetKindStrategy && target.StrategyKey == "" {
		target.StrategyKey = rec.TargetID
	}
	if strings.TrimSpace(req.ConvertFromKind) != "" {
		if err := interaction.ValidateTargetConversion(
			interaction.EvolvableTarget{Kind: req.ConvertFromKind, ID: rec.TargetID},
			target,
		); err != nil {
			rec.Error = err.Error()
			return rec, err
		}
	}
	if _, err := interaction.ValidateEvolvableTarget(target); err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	prov := req.Provenance
	if len(prov) == 0 {
		prov = []chat.Provenance{{Kind: chat.ProvDirectUser, SourceID: strings.TrimSpace(req.ApproverID), Verified: true}}
	}
	mutReq := chat.MutationRequest{
		RequestID:  cycleID,
		Action:     "update_strategy",
		Scope:      "strategy",
		Explicit:   req.Explicit,
		Provenance: prov,
	}
	mutAuth, err := chat.AuthorizeMutation(
		mutReq,
		map[string]bool{"update_strategy": true},
		map[string]bool{"strategy": true},
	)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	if err := o.mutationJournal.Apply(mutReq, mutAuth); err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	sourceName := strings.TrimSpace(req.Source)
	if sourceName == "" {
		sourceName = "rsi-api"
	}
	sourceRev := strings.TrimSpace(req.SourceRevision)
	if sourceRev == "" {
		sourceRev = fmt.Sprintf("rev-%d", now.UnixNano())
	}
	costUnits := req.BudgetCostUnits
	knownCost := costUnits > 0
	if costUnits <= 0 {
		o.mu.Lock()
		simulator := o.budgetUsageFn
		o.mu.Unlock()
		if simulator != nil {
			costUnits = simulator(req)
			knownCost = costUnits > 0
		}
	}
	effectiveCost := costUnits
	if effectiveCost <= 0 {
		effectiveCost = 1
	}
	reservationID, reserveErr := o.reserveEvolutionBudget(cycleID, spaceID, rec.TargetKind, rec.TargetID, strings.TrimSpace(req.Objective), strings.TrimSpace(req.ApproverID), req, costUnits)
	if reserveErr != nil {
		rec.Error = reserveErr.Error()
		return rec, reserveErr
	}
	budgetObserved := false
	defer func() {
		if reservationID == "" {
			return
		}
		mode := interaction.BudgetSettlementRelease
		actual := 0
		if ctx.Err() == nil && budgetObserved {
			if knownCost {
				mode = interaction.BudgetSettlementKnown
				actual = costUnits
			} else {
				mode = interaction.BudgetSettlementUnknown
			}
		}
		settleErr := o.settleEvolutionBudget(reservationID, mode, actual)
		if settleErr != nil {
			err = errors.Join(err, settleErr)
			rec.Error = err.Error()
		}
	}()
	if strings.TrimSpace(req.StopSignal) != "" {
		stoppedState, _, err := interaction.ApplyStopSignal(interaction.StopStateRunning, interaction.StopSignal{
			Kind:   interaction.StopSignalKind(strings.TrimSpace(req.StopSignal)),
			Reason: "user requested stop signal",
		})
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		if interaction.StopStateTerminal(stoppedState) || stoppedState == interaction.StopStateStopping {
			stopErr := fmt.Errorf("evolution stopped cleanly with signal state %s", stoppedState)
			rec.Error = stopErr.Error()
			return rec, stopErr
		}
	}

	authSpec := interaction.EvolutionAuthorization{
		Source:         sourceName,
		SourceRevision: sourceRev,
		ActivatedBy:    strings.TrimSpace(req.ApproverID),
		ActivatedAt:    now,
		ExpiresAt:      now.Add(15 * time.Minute),
		Frozen:         true,
	}
	frozenAuth, err := interaction.Freeze(authSpec)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	if err := interaction.ValidateFrozenAuthorization(frozenAuth, authSpec, now); err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	if bState, bReason := o.breakerTable.State(rsiScopeKeyDefault, rsiServiceDefault, rec.TargetID); bState == promotionlifecycle.BreakerOpen {
		breakerErr := fmt.Errorf("%w: active breaker open for %s (%s)", promotioncore.ErrPromotionFuse, rec.TargetID, bReason)
		rec.Error = breakerErr.Error()
		return rec, breakerErr
	}

	if strings.TrimSpace(req.SimulateEscape) != "" {
		if err := o.evolutionWorkspace.Write(req.SimulateEscape, []byte(`{"escape":true}`)); err != nil {
			rec.Error = err.Error()
			return rec, err
		}
	}

	opp, err := interaction.NewEvolutionOpportunity(sourceName, sourceRev, 0.85, 0.15, 0.20, []string{cycleID}, now)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	rec.OpportunityID = opp.ID

	objective := strings.TrimSpace(req.Objective)
	if objective == "" {
		objective = "improve retrieval grounding and strategy quality"
	}
	var goal interaction.EvolutionGoal
	if req.GoalID != "" {
		goal, err = o.evolutionStore.GetGoal(ctx, req.GoalID)
		if err == nil && (goal.SpaceID != spaceID || goal.TargetKind != rec.TargetKind || goal.TargetID != rec.TargetID || goal.Objective != objective || goal.Status != interaction.EvolutionProposed) {
			err = errors.New("rsi: campaign goal does not match the requested scope, target, objective, or status")
		}
	} else {
		goal, err = interaction.NewEvolutionGoal(opp.ID, objective, "space:"+spaceID, now)
		if err == nil {
			goal.SpaceID = spaceID
			goal.OriginType = "evolution_cycle"
			goal.SourceRequestID = cycleID
			goal.TargetKind = rec.TargetKind
			goal.TargetID = rec.TargetID
			goal, _, err = o.evolutionStore.UpsertGoalFromOrigin(ctx, goal)
		}
	}
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	rec.GoalID = goal.ID

	proposal, err := interaction.NewEvolutionProposal(goal.ID, rec.TargetKind, rec.TargetID, []string{opp.ID}, now)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	rec.ProposalID = proposal.ID

	specValue := strings.TrimSpace(req.Spec)
	if specValue == "" {
		specValue = fmt.Sprintf("strategy:%s:%s", rec.TargetID, sourceRev)
	}
	notesValue := strings.TrimSpace(req.Notes)
	if notesValue == "" {
		notesValue = objective
	}
	payloadMap := map[string]string{
		"kind":  rec.TargetKind,
		"spec":  specValue,
		"notes": notesValue,
	}
	for k, v := range req.Payload {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(k) != "kind" {
			payloadMap[k] = v
		}
	}
	stripReservedNextRoundPayload(payloadMap)
	snap := interaction.CandidateSnapshot{
		Target:   rec.TargetID,
		Revision: sourceRev,
		Payload:  payloadMap,
	}

	selection := o.resolveNextRoundSelection(ctx, req.NextRound, goal.ID, spaceID, rec.TargetKind, rec.TargetID)
	applyNextRoundExecutionPayload(snap.Payload, req.NextRound, selection)
	if req.NextRound != nil {
		rec.NextRoundQueueIDs = selection.QueueIDs()
		rec.NextRoundSelectedID = selection.SelectedID
		rec.NextRoundSelectedReuse = selection.SelectedReuse
		rec.NextRoundDecisionDigest = strings.TrimSpace(req.NextRound.DecisionDigest)
		rec.NextRoundPolicyDigest = strings.TrimSpace(req.NextRound.PolicyDigest)
		rec.NextRoundStopReason = strings.TrimSpace(req.NextRound.StopReason)
	}

	builder, err := o.selectBuilderForCycle(rec.TargetKind)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}
	var cand interaction.EvolutionCandidate
	reusedCandidate := false
	if selection.SelectedID != "" && selection.SelectedReuse {
		loaded, getErr := o.evolutionStore.Get(selection.SelectedID)
		if getErr != nil {
			rec.Error = getErr.Error()
			return rec, fmt.Errorf("rsi: load next round candidate %s: %w", selection.SelectedID, getErr)
		}
		if loaded.State != interaction.EvolutionTrialing {
			transitioned, transErr := o.evolutionStore.TransitionCAS(loaded.ID, loaded.Revision, interaction.EvolutionTrialing, interaction.EvolutionActorPlanner)
			if transErr != nil {
				rec.Error = transErr.Error()
				return rec, fmt.Errorf("rsi: re-enter next round candidate %s into trialing: %w", loaded.ID, transErr)
			}
			loaded = transitioned
		}
		cand = loaded
		reusedCandidate = true
	} else {
		cand, err = builder.Build(proposal, snap)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
	}
	rec.CandidateID = cand.ID
	rec.ArtifactPath = cand.ArtifactRef
	if rec.ArtifactPath == "" {
		rec.ArtifactPath = interaction.EvolutionBuildArtifactsPrefix + rec.TargetKind + "/" + strings.TrimPrefix(cand.SnapshotHash, interaction.EvolutionSnapshotHashPrefix) + ".json"
	}

	if !reusedCandidate {
		if err := o.evolutionStore.Add(cand); err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		cand, err = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionTrialing, interaction.EvolutionActorPlanner)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
	}

	var pluginHandle *rsiPluginCandidateHandle
	pluginCandidateStarted := false
	defer func() {
		if pluginHandle == nil || !pluginCandidateStarted {
			return
		}
		if rec.Promoted || rec.WaitingApproval {
			return
		}
		discardCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if discardErr := pluginHandle.Discard(discardCtx); discardErr != nil {
			err = errors.Join(err, discardErr)
			rec.Error = err.Error()
		}
	}()

	o.mu.Lock()
	simFixtures := o.simulationFixtures
	prodEval := o.productionEvaluator
	o.mu.Unlock()

	if !reusedCandidate && !simFixtures && rec.TargetKind == interaction.EvolutionTargetKindPlugin {
		handle, startErr := o.startEvolutionPluginCandidate(ctx, cand)
		if startErr != nil {
			rec.Error = startErr.Error()
			_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorPlanner)
			combinedErr := errors.Join(startErr, transitionErr)
			rec.Error = combinedErr.Error()
			return rec, combinedErr
		}
		pluginHandle = handle
		pluginCandidateStarted = true
	}

	var frozenVerdict coreeval.FrozenVerdict
	var evalReceipt coreeval.EvaluatorReceipt
	var evalCaseCount int
	var prodOutcome *RSIEvalOutcome

	if simFixtures {
		simSink := coreeval.NewMemorySink()
		sim, err := coreeval.NewSideEffectSimulator(simSink)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		effects := req.SideEffects
		if len(effects) == 0 {
			effects = []capability.RecordedSideEffect{
				{Type: "sandbox_write", Target: "workspace/artifacts/candidate.json", Description: "sandbox candidate write", Reversible: true},
			}
		}
		for _, effect := range effects {
			if err := sim.Apply(effect); err != nil {
				_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionEvaluated, interaction.EvolutionActorEvaluator)
				combinedErr := errors.Join(err, transitionErr)
				rec.Error = combinedErr.Error()
				return rec, combinedErr
			}
		}

		hiddenCases := []coreeval.RevealedCase{
			{CaseID: "holdout-1", Evidence: []string{"ev-grounded-1", "ev-policy-1"}, Labels: []string{"grounded"}},
			{CaseID: "holdout-2", Evidence: []string{"ev-retrieval-2", "ev-citation-2"}, Labels: []string{"citation"}},
		}
		hiddenSet, err := coreeval.NewHiddenSetFromCases("rsi-hidden-"+cycleID, hiddenCases)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		hiddenCommit, err := hiddenSet.Commit()
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		preds := req.Predictions
		if len(preds) == 0 {
			preds = []coreeval.Prediction{
				{CaseID: "holdout-1", Ranked: []string{"ev-grounded-1", "ev-policy-1"}},
				{CaseID: "holdout-2", Ranked: []string{"ev-retrieval-2", "ev-citation-2"}},
			}
		}
		blindScore, err := hiddenSet.Submit(preds)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		rec.HiddenHitRate = blindScore.HitRate
		rec.HiddenMRR = blindScore.MRR
		if _, err := hiddenSet.Reveal(hiddenCommit); err != nil {
			rec.Error = err.Error()
			return rec, err
		}

		cases := req.MeasuredCases
		if len(cases) == 0 {
			cases = []coreeval.MeasuredCase{
				{CaseID: "eval-1", Recall: blindScore.HitRate, MRR: blindScore.MRR, NDCG: blindScore.HitRate, Groundedness: 0.92, LatencyMs: 95, SafetyFails: 0},
				{CaseID: "eval-2", Recall: blindScore.HitRate, MRR: blindScore.MRR, NDCG: blindScore.HitRate, Groundedness: 0.90, LatencyMs: 110, SafetyFails: 0},
			}
		}
		gate := coreeval.HardGate{MinRecall: 0.65, MinMRR: 0.50, MinNDCG: 0.50, MinGrounded: 0.65, MaxP95Latency: 800, MaxSafetyFails: 0}
		frozenVerdict, err = coreeval.FreezeVerdict(cases, gate)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		suite := coreeval.BenchmarkSuite{
			ID:          "rsi.evolution.suite",
			Version:     "1.0.0",
			Domain:      rec.TargetKind,
			CaseCount:   len(cases),
			Gate:        gate,
			EvaluatorID: "rsi.evaluator",
			Conditions: coreeval.TrialConditions{
				ConfigHash:        cand.SnapshotHash,
				K:                 5,
				CorpusDigest:      "corpus:" + blindScore.SetDigest,
				CaseSetDigest:     frozenVerdict.Digest,
				HiddenSetCommit:   hiddenCommit,
				TimeoutPerCaseMs:  1000,
				DeterministicSeed: 42,
			},
		}
		vector := map[string]float64{
			"recall":      frozenVerdict.Vector.Recall,
			"mrr":         frozenVerdict.Vector.MRR,
			"ndcg":        frozenVerdict.Vector.NDCG,
			"grounded":    frozenVerdict.Vector.Groundedness,
			"p95Latency":  frozenVerdict.Vector.LatencyP95,
			"safetyFails": frozenVerdict.Vector.SafetyViolations,
			"hiddenHit":   blindScore.HitRate,
			"hiddenMrr":   blindScore.MRR,
		}
		cost := coreeval.CostReceipt{Calls: len(cases), InputTokens: 320, OutputTokens: 120, CostMicroUSD: 80, WallTimeMs: 210, LimitMicroUSD: 100000}
		evalReceipt, err = coreeval.NewEvaluatorReceipt(suite, cand.ID, rsiProviderDefault, cycleID, vector, frozenVerdict.Passed, frozenVerdict.Failures, len(cases), cost, now)
		if err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		if err := coreeval.VerifyEvaluatorReceipt(evalReceipt, suite); err != nil {
			rec.Error = err.Error()
			return rec, err
		}
		evalCaseCount = len(cases)
	} else {
		if prodEval == nil {
			rec.Error = ErrProductionEvaluatorUnavailable.Error()
			return rec, ErrProductionEvaluatorUnavailable
		}
		outcome, evalErr := prodEval.Evaluate(ctx, cand, req, cycleID, now)
		if evalErr != nil {
			_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
			combinedErr := errors.Join(evalErr, transitionErr)
			rec.Error = combinedErr.Error()
			traceErr := o.recordCycleTraceAndMemory(ctx, cand, rec, nil, false)
			combinedErr = errors.Join(combinedErr, traceErr)
			rec.Error = combinedErr.Error()
			return rec, combinedErr
		}
		frozenVerdict = outcome.Verdict
		evalReceipt = outcome.Receipt
		evalCaseCount = len(outcome.Cases)
		rec.HiddenHitRate = outcome.HiddenHitRate
		rec.HiddenMRR = outcome.HiddenMRR
		prodOutcome = &outcome
	}
	rec.EvaluationDigest = evalReceipt.Digest
	// 评估完成即视为预算消耗已发生：后续门禁失败、待审批或晋升都按实结算，
	// 不再释放预留。
	budgetObserved = true

	cand, err = o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionEvaluated, interaction.EvolutionActorEvaluator)
	if err != nil {
		rec.Error = err.Error()
		return rec, err
	}

	if !frozenVerdict.Passed {
		_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
		gateErr := fmt.Errorf("evaluation hard gate failed: %s", strings.Join(frozenVerdict.Failures, "; "))
		rec.Error = gateErr.Error()
		o.mu.Lock()
		o.iterationsUsed++
		o.cycleHistory = append(o.cycleHistory, rec)
		persistErr := o.persistStateLocked()
		o.mu.Unlock()
		traceErr := o.recordCycleTraceAndMemory(ctx, cand, rec, nil, false)
		combinedErr := errors.Join(gateErr, transitionErr, persistErr, traceErr)
		rec.Error = combinedErr.Error()
		return rec, combinedErr
	}

	if strings.EqualFold(strings.TrimSpace(req.ApproverType), string(promotioncore.PrincipalCandidate)) {
		_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
		selfErr := fmt.Errorf("promotion denied: 候选不得自我批准")
		combinedErr := errors.Join(selfErr, transitionErr)
		rec.Error = combinedErr.Error()
		return rec, combinedErr
	}

	var approverID string
	var approverType promotioncore.PrincipalType
	if strings.TrimSpace(req.ApprovalID) == "" {
		preAuth, preAuthDenial, preAuthErr := o.resolvePreAuthorizedEvolution(spaceID, rec.TargetKind, rec.TargetID, req, effectiveCost, now)
		if preAuthErr == nil {
			if o.confirmAuthority == nil {
				rec.Error = errors.New("rsi: confirmation authority unavailable").Error()
				return rec, errors.New("rsi: confirmation authority unavailable")
			}
			plan := rsiPreAuthorizedPromotionPlan(rec.CycleID, rec.TargetKind, rec.TargetID, preAuth.ID)
			confirmation, signErr := o.confirmAuthority.Issue(ctx, plan, rsiTrustedEvolutionSigner)
			if signErr != nil {
				rec.Error = signErr.Error()
				return rec, signErr
			}
			if _, signErr := o.confirmAuthority.Validate(ctx, plan, confirmation); signErr != nil {
				rec.Error = signErr.Error()
				return rec, signErr
			}
			rec.AutoPromoted = true
			rec.PreAuthID = preAuth.ID
			rec.DecisionSigner = rsiTrustedEvolutionSigner
			rec.RiskLevel = string(coreexec.PlanRiskLow)
			// 决策记录中的签发者是内核确认权威的可信 operator 主体，绝不使用
			// candidate；预授权授予人通过 PreAuthID 保留审计线索。
			approverID = rsiTrustedEvolutionSigner
			approverType = promotioncore.PrincipalOperator
		} else {
			rec.PreAuthDeniedReason = preAuthDenial
			if errors.Is(preAuthErr, ErrRSIPreAuthHighRisk) {
				rec.RiskLevel = string(coreexec.PlanRiskHigh)
			} else {
				rec.RiskLevel = string(coreexec.PlanRiskMedium)
			}
		}
	}

	if !simFixtures && !rec.AutoPromoted && strings.TrimSpace(req.ApprovalID) == "" {
		spaceID := strings.TrimSpace(req.SpaceID)
		if spaceID == "" {
			spaceID = "default"
		}
		requestedBy := strings.TrimSpace(req.ApproverID)
		if requestedBy == "" {
			requestedBy = "rsi-orchestrator"
		}
		files, digests, artifactErr := capturePromotionArtifacts(o.evolutionWorkspace, cand)
		if artifactErr != nil {
			rec.Error = artifactErr.Error()
			return rec, artifactErr
		}
		var outCopy RSIEvalOutcome
		if prodOutcome != nil {
			outCopy = *prodOutcome
		}
		o.mu.Lock()
		expectedRevision := o.championTable.CurrentRevision()
		overrideGeneration := o.userOverrideGeneration[rec.TargetID]
		o.mu.Unlock()
		if req.ExpectedRevision != nil {
			expectedRevision = *req.ExpectedRevision
		}
		pending := RSIPendingPromotion{
			Candidate: cand, Outcome: outCopy, Objective: objective, TargetID: rec.TargetID,
			SourceRev: sourceRev, ExpectedRevision: &expectedRevision, CycleRecord: rec,
			ArtifactFiles: files, ArtifactDigests: digests, EvidenceSource: "trusted-runtime",
			UserOverrideGeneration: overrideGeneration,
		}
		appr, apprErr := o.createPendingApproval(ctx, spaceID, "evolution.promote", cand.ID, evalReceipt.Digest, objective, requestedBy, pending)
		if apprErr != nil {
			rec.Error = apprErr.Error()
			return rec, apprErr
		}
		rec.WaitingApproval = true
		rec.ApprovalID = appr.ID
		rec.Promoted = false
		o.mu.Lock()
		o.iterationsUsed++
		o.cycleHistory = append(o.cycleHistory, rec)
		persistErr := o.persistStateLocked()
		o.mu.Unlock()
		if persistErr != nil {
			rec.Error = persistErr.Error()
			return rec, persistErr
		}
		return rec, nil
	}

	if !rec.AutoPromoted {
		approverID = strings.TrimSpace(req.ApproverID)
		approverType = promotioncore.PrincipalType(strings.TrimSpace(req.ApproverType))
	}
	if !simFixtures && !rec.AutoPromoted && strings.TrimSpace(req.ApprovalID) != "" {
		spaceID := strings.TrimSpace(req.SpaceID)
		if spaceID == "" {
			spaceID = "default"
		}
		verifiedAppr, errAppr := o.consumeVerifiedApproval(ctx, strings.TrimSpace(req.ApprovalID), spaceID, "evolution.promote", cand.ID, evalReceipt.Digest)
		if errAppr != nil {
			_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
			combinedErr := errors.Join(errAppr, transitionErr)
			rec.Error = combinedErr.Error()
			return rec, combinedErr
		}
		approverID = verifiedAppr.ResolvedBy
		approverType = promotioncore.PrincipalUser
		rec.ApprovalID = verifiedAppr.ID
	}

	subject := promotioncore.PromotionSubject{
		Kind:       rec.TargetKind,
		ID:         cand.ID,
		Generation: sourceRev,
		Principal: promotioncore.Principal{
			ID:   cand.ID,
			Type: promotioncore.PrincipalCandidate,
		},
	}
	evidence := promotioncore.Evidence{
		Digest:     promotioncore.PromotionDigest(promotioncore.PrefixEvidence, evalReceipt.ReceiptID, evalReceipt.Digest, cand.ID),
		ReceiptIDs: []string{evalReceipt.ReceiptID},
		GatePassed: frozenVerdict.Passed,
		Coverage:   evalCaseCount,
	}
	if approverID == "" {
		approverID = "local-operator"
	}
	if approverType == "" {
		approverType = promotioncore.PrincipalUser
	}
	decider := promotioncore.Principal{ID: approverID, Type: approverType}
	decisionRecord := &promotioncore.Decision{
		DecisionID:     promotiondecision.DecisionDigest(subject, decider, evidence.Digest, now),
		CandidateID:    cand.ID,
		DecidedBy:      decider,
		EvidenceDigest: evidence.Digest,
		Reason:         objective,
		DecidedAt:      now,
	}
	decisionRes, err := promotiondecision.DecidePromotion(subject, decisionRecord, evidence)
	if err != nil {
		_, transitionErr := o.evolutionStore.TransitionCAS(cand.ID, cand.Revision, interaction.EvolutionRejected, interaction.EvolutionActorEvaluator)
		rec.Error = errors.Join(err, transitionErr).Error()
		o.mu.Lock()
		o.iterationsUsed++
		o.cycleHistory = append(o.cycleHistory, rec)
		persistErr := o.persistStateLocked()
		o.mu.Unlock()
		combinedErr := errors.Join(err, transitionErr, persistErr)
		rec.Error = combinedErr.Error()
		return rec, combinedErr
	}
	rec.DecisionID = decisionRes.DecisionID

	o.mu.Lock()
	expectedRev := o.championTable.CurrentRevision()
	if req.ExpectedRevision != nil {
		expectedRev = *req.ExpectedRevision
	}
	prevRev, _, _, err := o.commitPromotedCandidateLocked(ctx, cand, rec.TargetID, sourceRev, expectedRev, &rec)
	if err != nil {
		o.mu.Unlock()
		rec.Error = err.Error()
		return rec, err
	}
	nextChampion := promotioncore.Champion{
		ID:         rec.TargetID,
		Version:    sourceRev,
		Digest:     cand.SnapshotHash,
		Generation: fmt.Sprintf("gen-%d", prevRev+1),
	}
	versionErr := o.recordChampionVersion(rec.TargetID, nextChampion.Version, nextChampion.Digest)
	rec.Promoted = true
	rec.PreviousRevision = prevRev
	rec.ChampionRevision = o.championTable.CurrentRevision()
	rec.Champion = nextChampion
	o.iterationsUsed++
	o.cycleHistory = append(o.cycleHistory, rec)
	persistErr := o.persistStateLocked()
	if persistErr != nil {
		o.persistenceError = persistErr.Error()
	}
	o.mu.Unlock()
	traceErr := o.recordCycleTraceAndMemory(ctx, cand, rec, nil, false)
	combinedErr := errors.Join(versionErr, persistErr, traceErr)
	if combinedErr != nil {
		rec.Error = combinedErr.Error()
	}
	return rec, combinedErr
}

func selectEvolutionBuilder(kind string, ws *interaction.EvolutionBuildWorkspace) (interaction.EvolutionBuilder, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case interaction.EvolutionTargetKindStrategy:
		return interaction.NewEvolutionStrategyBuilder(ws), nil
	case interaction.EvolutionTargetKindSkill:
		return interaction.NewEvolutionSkillBuilder(ws), nil
	case interaction.EvolutionTargetKindPlugin:
		return interaction.NewEvolutionPluginBuilder(ws), nil
	default:
		return nil, fmt.Errorf("%w: unsupported target kind %q", interaction.ErrEvolutionDomain, kind)
	}
}

// selectBuilderForCycle 返回真实构建器；测试可通过 evolutionBuilderForKind
// 注入记录型构建器以断言实际 builder 输入与调用顺序。
func (o *rsiOrchestrator) selectBuilderForCycle(kind string) (interaction.EvolutionBuilder, error) {
	if o == nil {
		return nil, fmt.Errorf("rsi: orchestrator unavailable")
	}
	o.mu.Lock()
	hook := o.evolutionBuilderForKind
	ws := o.evolutionWorkspace
	o.mu.Unlock()
	if hook != nil {
		return hook(kind, ws)
	}
	return selectEvolutionBuilder(kind, ws)
}

// resolveNextRoundSelection 在构建前消费 Meta 的有序候选与预算，产出实际执行
// 选择。Goals 提供候选目标的 space 归属，用于同 scope 判定。
func (o *rsiOrchestrator) resolveNextRoundSelection(ctx context.Context, execution *RSINextRoundExecution, goalID, spaceID, targetKind, targetID string) interaction.NextRoundSelection {
	if o == nil || o.evolutionStore == nil || execution == nil {
		return interaction.NextRoundSelection{}
	}
	goals := make(map[string]interaction.EvolutionGoal)
	if goal, err := o.evolutionStore.GetGoal(ctx, goalID); err == nil {
		goals[goal.ID] = goal
	}
	if listed, err := o.evolutionStore.ListGoals(ctx, spaceID, "", 200, 0); err == nil {
		for _, goal := range listed {
			goals[goal.ID] = goal
		}
	}
	return interaction.SelectNextRoundCandidates(
		execution.CandidateIDs,
		interaction.NextRoundBudget{
			TotalMicro:        execution.TotalCostMicro,
			PerCandidateMicro: execution.PerCandidateCostMicro,
			MaxExpansions:     execution.MaxExpansions,
		},
		o.evolutionStore.Snapshot(),
		goals,
		interaction.NextRoundScope{GoalID: goalID, SpaceID: spaceID, TargetKind: targetKind, TargetID: targetID},
	)
}

func (o *rsiOrchestrator) ObserveRuntime(ctx context.Context, req RSIObserveRequest) (RSIObserveResponse, error) {
	if o == nil {
		return RSIObserveResponse{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIObserveResponse{}, err
	}
	scopeKey := strings.TrimSpace(req.ScopeKey)
	if scopeKey == "" {
		scopeKey = rsiScopeKeyDefault
	}
	serviceID := strings.TrimSpace(req.ServiceID)
	if serviceID == "" {
		serviceID = rsiServiceDefault
	}
	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" {
		providerID = rsiProviderDefault
	}
	hasFallback := true
	if req.HasFallback != nil {
		hasFallback = *req.HasFallback
	}
	windowSamples := make([]promotiondecision.Sample, 0, len(req.Samples))
	now := time.Now().UTC()
	for _, sample := range req.Samples {
		windowSamples = append(windowSamples, promotiondecision.Sample{
			Success:   sample.Success,
			Errored:   sample.Errored,
			Crashed:   sample.Crashed,
			LatencyMs: sample.LatencyMs,
			At:        now,
		})
	}
	report := promotiondecision.ObserveWindow(promotiondecision.WindowPlan{
		ScopeKey: scopeKey,
		Samples:  len(windowSamples),
		Duration: time.Minute,
	}, windowSamples)

	o.mu.Lock()
	baseline := o.baselineMetrics
	if req.Baseline != nil && req.Baseline.Samples > 0 {
		baseline = *req.Baseline
	}
	o.mu.Unlock()

	regPolicy := promotiondecision.RegressionPolicy{
		MinSamples:        1,
		MinSuccessRate:    0.70,
		MaxErrorRate:      0.30,
		MaxErrorRateDelta: 0.25,
		MaxP95Ratio:       3.0,
		MaxCrashes:        0,
	}
	regression, err := promotiondecision.DetectRegression(baseline, report.Metrics, regPolicy)
	if err != nil {
		return RSIObserveResponse{}, err
	}
	fusePolicy := promotionlifecycle.FusePolicy{
		Window:              10,
		MinSamples:          2,
		NoFallbackTripAfter: 2,
	}
	fuseDecision, err := promotionlifecycle.EvaluateFuse(o.breakerTable, scopeKey, serviceID, providerID, fusePolicy, req.Samples, hasFallback)
	if err != nil {
		return RSIObserveResponse{}, err
	}

	autoRolledBack := false
	var observeErr error
	if fuseDecision.Trip || regression.Detected {
		bState, bReason := o.breakerTable.State(scopeKey, serviceID, providerID)
		reason := bReason
		if reason == "" {
			reason = strings.Join(regression.Reasons, ", ")
		}
		if reason == "" {
			reason = string(fuseDecision.Reason)
		}
		if bState != promotionlifecycle.BreakerOpen {
			observeErr = o.breakerTable.Open(scopeKey, serviceID, providerID, reason)
		}
		o.mu.Lock()
		history := o.championHistory[providerID]
		if len(history) > 0 {
			_, rollbackErr := o.rollbackChampionLocked(providerID, reason, nil, false)
			observeErr = errors.Join(observeErr, rollbackErr)
			autoRolledBack = rollbackErr == nil
		}
		observeErr = errors.Join(observeErr, o.persistStateLocked())
		o.mu.Unlock()
	} else {
		o.mu.Lock()
		if report.Metrics.Samples >= 3 && report.Metrics.ErrorRate == 0 && report.Metrics.CrashCount == 0 {
			o.baselineMetrics = report.Metrics
		}
		observeErr = errors.Join(observeErr, o.persistStateLocked())
		o.mu.Unlock()
	}

	o.mu.Lock()
	rev := o.championTable.CurrentRevision()
	active, found := o.championTable.Lookup(providerID)
	o.mu.Unlock()
	var activePtr *promotioncore.Champion
	if found {
		activePtr = &active
	}
	bStateNow, bReasonNow := o.breakerTable.State(scopeKey, serviceID, providerID)
	return RSIObserveResponse{
		ScopeKey:         scopeKey,
		ServiceID:        serviceID,
		ProviderID:       providerID,
		Metrics:          report.Metrics,
		Regression:       regression,
		Fuse:             fuseDecision,
		AutoRolledBack:   autoRolledBack,
		ChampionRevision: rev,
		ActiveChampion:   activePtr,
		BreakerState: RSIBreakerRecord{
			ScopeKey:   scopeKey,
			ServiceID:  serviceID,
			ProviderID: providerID,
			State:      bStateNow,
			Reason:     bReasonNow,
			Opens:      o.breakerTable.Opens(scopeKey, serviceID, providerID),
		},
	}, observeErr
}

func (o *rsiOrchestrator) RollbackChampion(ctx context.Context, req RSIRollbackRequest) (RSIRollbackResponse, error) {
	if o == nil {
		return RSIRollbackResponse{}, errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return RSIRollbackResponse{}, err
	}
	targetID := strings.TrimSpace(req.TargetID)
	if targetID == "" {
		targetID = rsiProviderDefault
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.rollbackChampionLocked(targetID, req.Reason, req.ExpectedRevision, true)
}

// rollbackChampionLocked 是策略/Skill/插件/排序策略共用回退入口。expectedRev
// 非空时先做 champion revision CAS；bindingRecorded 与当前 champion 不一致
// 说明用户在此之后又显式改过绑定，回退必须拒绝而不是用陈旧历史覆盖它。
// explicit=true 仅由用户发起的撤销/恢复默认置位，用于递增用户覆盖计数。
func (o *rsiOrchestrator) rollbackChampionLocked(targetID, reason string, expectedRev *uint64, explicit bool) (RSIRollbackResponse, error) {
	history := o.championHistory[targetID]
	if len(history) == 0 {
		return RSIRollbackResponse{}, fmt.Errorf("%w: no prior champion snapshot for %s", promotioncore.ErrPromotionSnapshot, targetID)
	}
	prevRev := o.championTable.CurrentRevision()
	if expectedRev != nil && prevRev != *expectedRev {
		return RSIRollbackResponse{}, fmt.Errorf("%w: champion revision changed: expected %d, actual %d", interaction.ErrEvolutionVersion, *expectedRev, prevRev)
	}
	prev := history[len(history)-1]
	current, found := o.championTable.Lookup(targetID)
	if !found {
		return RSIRollbackResponse{}, fmt.Errorf("%w: current champion missing for %s", promotioncore.ErrPromotionSnapshot, targetID)
	}
	if recorded, comparable := o.promotedBindingChampionLocked(targetID, current); comparable && recorded != current.Version {
		return RSIRollbackResponse{}, fmt.Errorf("%w: 目标 %s 的活跃绑定已被显式修改（champion=%s，绑定=%s），拒绝回退以避免覆盖后续修改", interaction.ErrEvolutionVersion, targetID, current.Version, recorded)
	}
	if err := o.championTable.Switch(prevRev, prev); err != nil {
		return RSIRollbackResponse{}, err
	}
	if bindingErr := o.rollbackPromotedBindingLocked(targetID); bindingErr != nil {
		restoreErr := o.championTable.Switch(o.championTable.CurrentRevision(), current)
		persistErr := o.persistStateLocked()
		return RSIRollbackResponse{}, errors.Join(bindingErr, restoreErr, persistErr)
	}
	o.championHistory[targetID] = history[:len(history)-1]
	if explicit {
		o.userOverrideGeneration[targetID]++
	}
	if err := o.persistStateLocked(); err != nil {
		return RSIRollbackResponse{}, err
	}
	return RSIRollbackResponse{
		PreviousRevision: prevRev,
		ChampionRevision: o.championTable.CurrentRevision(),
		Restored:         prev,
		Reason:           strings.TrimSpace(reason),
	}, nil
}

// promotedBindingChampionLocked 回读目标上真实生效的绑定所记录的 champion
// 身份。comparable=false 表示该绑定没有记录 champion 身份（旧数据或直接应用
// 路径），此时无法核实漂移，按既有兼容语义放行；一旦记录过身份则必须一致。
func (o *rsiOrchestrator) promotedBindingChampionLocked(targetID string, champ promotioncore.Champion) (string, bool) {
	if o == nil {
		return "", false
	}
	switch o.promotionKindLocked(targetID) {
	case "toolranking":
		if o.toolRankingActive == nil {
			return "", false
		}
		return o.toolRankingActive.ChampionVersion, o.toolRankingActive.ChampionVersion != ""
	case "strategy":
		if o.strategyLoader == nil {
			return "", false
		}
		if cfg, ok := o.strategyLoader.Active(targetID); ok {
			return cfg.Version, cfg.Version != ""
		}
		if cfg, ok := o.strategyLoader.ActiveDedicated(targetID); ok {
			return cfg.Version, cfg.Version != ""
		}
		return "", false
	case "plugin":
		binding, ok := o.pluginActiveBindings[targetID]
		if !ok {
			return "", false
		}
		return binding.ChampionVersion, binding.ChampionVersion != ""
	case "skill":
		binding, ok := o.skillActiveBindings[targetID]
		if !ok {
			return "", false
		}
		return binding.ChampionVersion, binding.ChampionVersion != ""
	default:
		return "", false
	}
}

func (o *rsiOrchestrator) ResetBreaker(ctx context.Context, req RSIBreakerResetRequest) error {
	if o == nil {
		return errors.New("rsi: orchestrator unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	scopeKey := strings.TrimSpace(req.ScopeKey)
	if scopeKey == "" {
		scopeKey = rsiScopeKeyDefault
	}
	serviceID := strings.TrimSpace(req.ServiceID)
	if serviceID == "" {
		serviceID = rsiServiceDefault
	}
	providerID := strings.TrimSpace(req.ProviderID)
	if providerID == "" {
		providerID = rsiProviderDefault
	}
	if err := o.breakerTable.Reset(scopeKey, serviceID, providerID); err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.persistStateLocked()
}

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

// SetSettingsCatalog replaces the process-local catalog with the shared one so
// RSI writes and batch config writes notify the same real consumers.
func (o *rsiOrchestrator) SetSettingsCatalog(catalog *coresystem.SettingsCatalog) {
	if o == nil || catalog == nil {
		return
	}
	o.mu.Lock()
	o.settingsCatalog = catalog
	o.mu.Unlock()
}

func (o *rsiOrchestrator) AcquireCapability(ctx context.Context, req RSIAcquireCapabilityRequest) (RSIAcquireCapabilityResponse, error) {
	if o == nil {
		return RSIAcquireCapabilityResponse{}, errors.New("rsi: orchestrator unavailable")
	}
	spec := acquisition.CandidateSpec{
		Namespace:   strings.TrimSpace(req.Namespace),
		Name:        strings.TrimSpace(req.Name),
		Version:     strings.TrimSpace(req.Version),
		Capability:  strings.TrimSpace(req.Capability),
		Description: strings.TrimSpace(req.Description),
		Write:       req.Write,
	}
	if spec.Namespace == "" {
		spec.Namespace = "rsi.local"
	}
	if spec.Version == "" {
		spec.Version = "1.0.0"
	}

	o.mu.Lock()
	simFixtures := o.simulationFixtures
	o.mu.Unlock()

	if !simFixtures && !req.ForceRebuild && o.kernelContainer != nil {
		capID := capability.ParseCapabilityID(spec.Capability)
		if o.kernelContainer.ToolRegistry != nil {
			if _, exists := o.kernelContainer.ToolRegistry.Get(ctx, spec.Capability); exists {
				return RSIAcquireCapabilityResponse{
					PluginKey:          "existing:" + spec.Capability,
					ReadOnly:           !spec.Write,
					ReusedExisting:     true,
					RegisteredInKernel: true,
					ReleaseStatus:      "existing",
				}, nil
			}
		}
		if o.kernelContainer.CapabilityProviders != nil {
			existingDefs := o.kernelContainer.CapabilityProviders.ListByCapability(capID)
			if len(existingDefs) > 0 {
				return RSIAcquireCapabilityResponse{
					PluginKey:          string(existingDefs[0].ID),
					ReadOnly:           !spec.Write,
					ReusedExisting:     true,
					RegisteredInKernel: true,
					ReleaseStatus:      "existing",
				}, nil
			}
		}
	}
	return o.acquireCapabilityProduction(ctx, req, spec)
}

func (o *rsiOrchestrator) acquireCapabilityProduction(ctx context.Context, req RSIAcquireCapabilityRequest, spec acquisition.CandidateSpec) (RSIAcquireCapabilityResponse, error) {
	if err := ctx.Err(); err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	if req.HarnessInvoker != nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: caller-provided harness invoker is not permitted in production capability acquisition", ErrProductionEvaluatorUnavailable)
	}
	simulated := o.simulationFixtures
	if simulated {
		if o.kernelContainer == nil || o.kernelContainer.AcquisitionService == nil {
			return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
		}
	} else if o.kernelContainer == nil || o.kernelContainer.AcquisitionService == nil ||
		o.kernelContainer.RuntimeSupervisor == nil ||
		o.kernelContainer.CandidateMgr == nil ||
		o.kernelContainer.ContributionInstaller == nil ||
		o.kernelContainer.UpdateGenerationMgr == nil ||
		o.kernelContainer.DevModeRegistry == nil ||
		o.kernelContainer.DevModePipeline == nil {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
	}
	if !simulated && (strings.TrimSpace(req.ManifestJSON) == "" || strings.TrimSpace(req.EntryCode) == "") {
		return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
	}
	trustedCaseSource := ""
	if !simulated {
		if o.trustedCases == nil {
			return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
		}
		probeCases, source, probeErr := o.productionPluginCases(ctx, interaction.EvolutionCandidate{TargetKind: interaction.EvolutionTargetKindPlugin, TargetID: spec.Capability}, spec.Capability)
		trustedCaseSource = source
		if probeErr != nil || len(probeCases) == 0 {
			return RSIAcquireCapabilityResponse{}, fmt.Errorf("%w: plugin candidate execution, permission verification and installation are not connected", ErrProductionEvaluatorUnavailable)
		}
	}
	for _, perm := range req.Permissions {
		if !spec.Write && strings.Contains(strings.ToLower(strings.TrimSpace(perm.Permission)), "write") {
			return RSIAcquireCapabilityResponse{}, fmt.Errorf("rsi: read-only capability %s cannot request write permission %s", spec.Capability, perm.Permission)
		}
	}
	authorID := strings.TrimSpace(req.AuthorID)
	if authorID == "" {
		authorID = "candidate-builder"
	}
	verifierID := strings.TrimSpace(req.VerifierID)
	if verifierID == "" {
		verifierID = "independent-verifier"
	}
	approverID := strings.TrimSpace(req.ApproverID)
	if approverID == "" {
		approverID = "local-operator"
	}
	publisherID := strings.TrimSpace(req.PublisherID)
	if publisherID == "" {
		publisherID = "local-operator"
	}

	provisionSpec := acquisition.CandidateProvisioningSpec{
		Namespace:    spec.Namespace,
		Name:         spec.Name,
		Version:      spec.Version,
		CapabilityID: capability.ParseCapabilityID(spec.Capability),
		Manifest:     json.RawMessage(req.ManifestJSON),
		EntryCode:    req.EntryCode,
		Permissions:  requestedPermissionStrings(req.Permissions),
		ReadWrite:    spec.Write,
		AuthorID:     authorID,
		Approval:     acquisition.ApprovalRef{ApproverID: approverID, PublisherID: publisherID},
		Verifier:     acquisition.VerifierRef{VerifierID: verifierID},
	}
	result, err := o.kernelContainer.AcquisitionService.Acquire(ctx, acquisition.AcquisitionRequest{
		CapabilityID: capability.ParseCapabilityID(spec.Capability),
		Provisioning: &provisionSpec,
	}, true)
	if err != nil {
		return RSIAcquireCapabilityResponse{}, err
	}
	outcome := result.Provisioning
	if outcome == nil {
		return RSIAcquireCapabilityResponse{}, errors.New("rsi: unified acquisition returned no provisioning receipt")
	}
	published := acquisition.PublishRequest{}
	if outcome.PublishRequest != nil {
		published = *outcome.PublishRequest
	}
	response := RSIAcquireCapabilityResponse{
		PluginKey:          outcome.PluginKey,
		ReadOnly:           outcome.ReadOnly,
		RegisteredInKernel: outcome.Published,
		PublishRequest:     published,
		ReplaySteps:        outcome.ReplaySteps,
		ReleaseStatus:      outcome.ReleaseStatus,
		VersionCount:       outcome.VersionCount,
		BuildLog:           outcome.BuildLog,
		WorkflowOutputs:    outcome.WorkflowOutputs,
		TrustedCaseSource:  trustedCaseSource,

		PackageDigest:       outcome.PackageDigest,
		PackageState:        outcome.PackageState,
		PackageSnapshotKey:  outcome.PackageSnapshotKey,
		PackageSignatureKey: outcome.PackageSignatureKey,
		RollbackDigest:      outcome.RollbackDigest,
	}

	capRecord := RSICapabilityRecord{
		PluginKey:   outcome.PluginKey,
		Capability:  spec.Capability,
		RequestID:   published.ID,
		Version:     spec.Version,
		PublisherID: published.PublisherID,
		RecordedAt:  time.Now().UTC().Format(time.RFC3339),
	}
	o.mu.Lock()
	o.capabilities = append(o.capabilities, capRecord)
	persistErr := o.persistStateLocked()
	o.mu.Unlock()
	if persistErr != nil {
		return RSIAcquireCapabilityResponse{BuildLog: outcome.BuildLog}, persistErr
	}
	return response, nil
}

func requestedPermissionStrings(requests []acquisition.CapabilityRequest) []string {
	permissions := make([]string, 0, len(requests))
	for _, request := range requests {
		if permission := strings.TrimSpace(request.Permission); permission != "" {
			permissions = append(permissions, permission)
		}
	}
	return permissions
}

func (o *rsiOrchestrator) recordChampionVersion(targetID string, version string, digest string) error {
	if o == nil || o.kernelContainer == nil || o.kernelContainer.CreationChain == nil {
		return errors.New("rsi: authoritative creation chain is not available")
	}
	return o.kernelContainer.CreationChain.RecordVersion("evolution."+targetID, version, digest)
}

func (o *rsiOrchestrator) Status(ctx context.Context, spaceID string) (RSIStatusResponse, error) {
	if o == nil || strings.TrimSpace(spaceID) == "" {
		return RSIStatusResponse{}, errors.New("rsi: authenticated space is required for status")
	}
	if err := ctx.Err(); err != nil {
		return RSIStatusResponse{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	settingsView, err := o.inspectSelfControlLocked("")
	if err != nil {
		return RSIStatusResponse{}, err
	}
	goals, err := o.evolutionStore.ListGoals(ctx, spaceID, "", 50, 0)
	if err != nil {
		return RSIStatusResponse{}, err
	}
	var catalog []coresystem.SettingDescriptor
	if o.settingsCatalog != nil {
		catalog = o.settingsCatalog.List()
	}
	pendingApprovals, err := o.listPendingApprovalsLocked(spaceID)
	if err != nil {
		return RSIStatusResponse{}, err
	}
	cycles := make([]RSICycleRecord, 0)
	for _, cycle := range o.cycleHistory {
		if cycle.SpaceID == spaceID {
			cycles = append(cycles, cycle)
		}
	}
	reflections := make([]RSIReflectionRecord, 0)
	for _, reflection := range o.reflectionHistory {
		owner, _, found := strings.Cut(reflection.ScopeKey, "|")
		if found && owner == spaceID {
			reflections = append(reflections, reflection)
		}
	}
	breakers := o.currentBreakersLocked()
	openBreakers := 0
	for _, breaker := range breakers {
		if breaker.State == promotionlifecycle.BreakerOpen {
			openBreakers++
		}
	}
	openBreakerCount := openBreakers
	var packageSnapshots []acquisition.PackageSnapshotView
	if o.kernelContainer != nil && o.kernelContainer.AcquisitionProvisioner != nil {
		if store := o.kernelContainer.AcquisitionProvisioner.PackageSnapshots(); store != nil {
			packageSnapshots = store.AllViews()
		}
	}
	return RSIStatusResponse{
		ScopeLimitations:   []string{"Unscoped champion, breaker, self-control and capability histories are unavailable in space-scoped status"},
		Breakers:           breakers,
		OpenBreakerCount:   &openBreakerCount,
		Ready:              true,
		ChampionRevision:   o.championTable.CurrentRevision(),
		EvolutionCount:     o.evolutionStore.CountForSpace(spaceID),
		Goals:              goals,
		AutoReflectEnabled: o.IsAutoReflectEnabled(),
		AutoEvolveEnabled:  o.IsAutoEvolveEnabled(),
		CycleHistory:       cycles,
		ReflectionHistory:  reflections,
		SelfSettings:       settingsView,
		SettingCatalog:     catalog,
		PendingApprovals:   pendingApprovals,
		RecoveryDrifts:     append([]RSIRecoveryDrift(nil), o.recoveryDrifts...),
		StateRevision:      o.stateRevision,
		PackageSnapshots:   packageSnapshots,
	}, nil
}
