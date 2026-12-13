import { spawnSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { cleanEnv, repoRoot } from './toolchain-preflight.mjs'

export const PACKAGE_DIR = 'backend/internal/extension/kernel/plugincontract'
export const OUT_DIR = 'artifacts/rsi/m02-admission'
export const ADMISSION_PATH = `${OUT_DIR}/M02-ADMISSION.json`
export const ADMISSION_MARKDOWN_PATH = `${OUT_DIR}/M02-ADMISSION.md`
export const MANIFEST_PATH = `${OUT_DIR}/m02-admission-manifest.json`

export const SANCTIONED_CONSUMER_PACKAGES = [
  'backend/internal/extension/kernel/providerrouter/'
]
// plugincontract 目录面的获批包外消费者。routecache 已按 R11-08 整体删除，
// 原 route_cache.go|ServiceGraphInvalidError 白名单同步退役（实现缺席不再需要豁免）。
export const UNWIRED_ALLOWED_SITES = []

export const CANONICAL_KERNEL_HOSTS = new Set([
  'backend/internal/extension/kernel/container.go',
  'backend/internal/extension/kernel/container_builder.go',
  'backend/internal/extension/kernel/tool_facade.go'
])

export function isCanonicalKernelHost(repoRelativePath) {
  return CANONICAL_KERNEL_HOSTS.has(repoRelativePath)
}

export function isSanctionedConsumer(repoRelativePath) {
  return SANCTIONED_CONSUMER_PACKAGES.some((prefix) => repoRelativePath.startsWith(prefix))
}

export const UNWIRED_SYMBOLS = [
  'SelectByPermission',
  'HasPermission',
  'CatalogRevision',
  'DiffCatalogs',
  'DetectCatalogConflicts',
  'ManifestDescriptorCatalog',
  'ManifestCapabilityDescriptorCatalog',
  'ManifestSkillDescriptorCatalog',
  'ManifestUIProviderDescriptorCatalog',
  'DefaultCoreDescriptorCatalog',
  'TargetProfile',
  'RestoreDescriptorIndex',
  'ColdStartDigest',
  'MarshalColdStart',
  'FilterProviderBindings',
  'BindingFilterResult',
  'BindingRejection',
  'LoadCoreCallSources',
  'BuildCoreCallInventory',
  'CoreCallInventory',
  'CoreCallRow',
  'RouteRef',
  'FunctionSurface',
  'LoadUIHostCalls',
  'BuildUIHostCoverage',
  'UIHostCoverage',
  'UIHostCall',
  'BindingSnapshotStore',
  'BindingResolution',
  'BindingHandle',
  'BindingNotFoundError',
  'BindingScopeOrder',
  'BindingVersion',
  'BindingCommitConflictError',
  'ErrBindingCommitConflict',
  'RouteMode',
  'RoutePolicy',
  'RouteDecision',
  'RouteSkip',
  'ErrRoutePolicyInvalid',
  'ErrRouteModeUnsatisfied',
  'ErrRoutePinConflict',
  'SelectRoute',
  'RouteFailureClass',
  'RouteFailureError',
  'CoreImplementationIndex',
  'NewCoreImplementationIndex',
  'ProviderHealth',
  'SelectRouteChecked',
  'CheckRouteAvailability',
  'ErrRouteNoBuiltin',
  'ErrRouteUnavailable',
  'RouteOperation',
  'RouteOutcome',
  'RouteFallbackAction',
  'RouteFallbackDecision',
  'RouteFallbackInvalidError',
  'ErrRouteFallbackInvalid',
  'DecideRouteFallback',
  'ScopeDimension',
  'ScopeClaims',
  'ScopeRequirement',
  'ProviderScopeContract',
  'ScopeMatch',
  'ScopeProviderAvailability',
  'ScopeContractInvalidError',
  'ScopeProviderUnavailableError',
  'ScopeNoMatchError',
  'ErrScopeContractInvalid',
  'ErrScopeProviderUnavailable',
  'ErrScopeNoMatch',
  'SelectScopedProvider',
  'ProviderNotSelectedError',
  'ServiceGraphInvalidError',
  'ErrProviderNotSelected',
  'DescriptorCatalog',
  'DescriptorEntry',
  'CoreDescriptorCatalog'
]

export const BACKPRESSURE_PACKAGE_DIR = 'backend/internal/extension/kernel/task_runtime'
export const AUDIT_SYMBOLS = [
  'SecurityReport',
  'SecurityCheck',
  'SecurityStatus',
  'ManifestAuditInput',
  'AuditManifest'
]
export const ISOLATION_SYMBOLS = [
  'InteractionProbe',
  'ProbeOutcome',
  'ProbeResult',
  'EvaluateInteractionProbe'
]
export const UNDO_SYMBOLS = [
  'UndoSnapshot',
  'UndoEffect',
  'UndoResult',
  'UndoRegistry',
  'NewUndoRegistry'
]
export const STAGE_SYMBOLS = [
  'StageInvocation',
  'StageReceipt',
  'StageVerify',
  'StageRecord',
  'StageLedger',
  'NewStageLedger',
  'ReceiptHash'
]
export const PLAN_SYMBOLS = [
  'CallPlan',
  'PlannedCall',
  'PlanRisk',
  'Confirmation',
  'ConfirmationAuthority',
  'NewConfirmationAuthority',
  'PlanDigest'
]
export const INSPECT_SYMBOLS = [
  'SettingSnapshot',
  'RevisionedStore',
  'InspectSetting',
  'UpdateWithRevision',
  'UpdateUsingSnapshot',
  'SettingRevisionConflict'
]
export const SETTING_SYMBOLS = [
  'SettingCASStore',
  'SettingPlan',
  'SettingApplyResult',
  'RevisionConflictError',
  'ApplySettingPlan'
]
export const CONFIRM_SYMBOLS = [
  'UtteranceKind',
  'UtteranceDecision',
  'AnalyzeUtterance',
  'ConfirmUtterance'
]
export const ECHO_SYMBOLS = [
  'EchoInvocation',
  'EchoReceipt',
  'EchoVerify',
  'ResultEcho',
  'NewResultEcho',
  'ValidateResultEcho',
  'EchoFields',
  'EchoSettingRead'
]
export const PROVENANCE_SYMBOLS = [
  'ProvenanceKind',
  'Provenance',
  'MutationRequest',
  'AuthorizationDecision',
  'AuthorizeMutation',
  'EffectiveProvenance'
]
export const INTENT_SYMBOLS = [
  'InteractionClass',
  'InteractionInput',
  'InteractionIntent',
  'SourceTrust',
  'ClassifyInteraction'
]
export const REPLAY_SYMBOLS = [
  'SkillAuth',
  'SkillNode',
  'ReplayRegistry',
  'ReplayTranscript',
  'ComposeSkills',
  'Replay'
]
export const PERMISSION_SYMBOLS = [
  'PermissionPolicy',
  'PluginManifest',
  'CapabilityRequest',
  'ReviewPermissions',
  'ApplyReview'
]
export const GENERATION_SYMBOLS = [
  'GenerationPolicy',
  'GenerationFS',
  'ResolveGenerationTarget',
  'WriteGeneratedFile',
  'IsTrustedCorePath'
]
export const CHAIN_SYMBOLS = [
  'CreationChain',
  'EvaluationReceipt',
  'PublishRequest',
  'ArtifactVersion',
  'NewCreationChain'
]
export const CANDIDATE_SYMBOLS = [
  'CandidateSpec',
  'CandidatePlugin',
  'CandidateCatalog',
  'NewCandidateCatalog'
]
export const PUBLISH_SYMBOLS = [
  'SigningKey',
  'ReleaseSignature',
  'ReleaseRecord',
  'ReleaseRegistry',
  'SignArtifact'
]
export const WORKFLOW_SYMBOLS = [
  'WorkflowSpec',
  'WorkflowPlan',
  'WorkflowCheckpoint',
  'CompileWorkflow',
  'RunWorkflow'
]
export const HARNESS_SYMBOLS = [
  'ContractCase',
  'HarnessPolicy',
  'HarnessReport',
  'HarnessInvoker',
  'RunContractSuite'
]
export const WORKSPACE_SYMBOLS = [
  'WorkspacePolicy',
  'GeneratedArtifact',
  'ResolveGeneratedPath',
  'SealGeneratedArtifact',
  'VerifyGeneratedArtifactUnsigned',
  'ErrWorkspaceInvalid',
  'ErrWorkspaceDenied',
  'ErrWorkspaceSealed'
]
export const BUILD_SYMBOLS = [
  'BuildRequest',
  'BuildPlan',
  'BuildStep',
  'PlanIsolatedBuild',
  'DependencyAllowlist',
  'ErrBuildInvalid',
  'ErrBuildDenied'
]
export const ARTIFACT_SYMBOLS = [
  'ArtifactSpec',
  'ArtifactIdentity',
  'AssignArtifactIdentity',
  'ValidateArtifactSource',
  'ComputeArtifactHash',
  'CheckArtifactLineage',
  'ErrArtifactInvalid',
  'ErrArtifactSourceDenied',
  'ErrArtifactHashMismatch',
  'ErrArtifactLineage'
]
export const GAP_SYMBOLS = [
  'CapabilityGapReport',
  'GapEntry',
  'GapState',
  'CompositionRule',
  'AnalyzeCapabilityGap',
  'ErrGapInvalid'
]
export const RATELIMIT_SYMBOLS = [
  'RateLimitConfig',
  'RateLimitError',
  'DeadLetter',
  'EventLimiter',
  'NewEventLimiter',
  'ErrRateLimitInvalid',
  'ErrRateLimited'
]
export const NETBUDGET_SYMBOLS = [
  'NetworkBudget',
  'NetworkBucket',
  'NetworkBudgetError',
  'NewNetworkBucket',
  'ErrNetworkBudgetInvalid',
  'ErrNetworkBudgetExceeded'
]
export const PLATFORM_SYMBOLS = [
  'PlatformQuotaPlatform',
  'PlatformQuotaLevel',
  'PlatformQuotaCapability',
  'PlatformQuotaRequest',
  'PlatformQuotaDecision',
  'NegotiatePlatformQuota',
  'ErrPlatformQuotaInvalid'
]
export const JOBBUDGET_SYMBOLS = [
  'JobBudget',
  'JobBudgetSupport',
  'JobBudgetPolicy',
  'JobBudgetRefusal',
  'PlanJobBudget',
  'ErrJobBudgetInvalid',
  'ErrJobBudgetUnsupported'
]
export const MEMQUOTA_SYMBOLS = [
  'MemoryQuotaPlan',
  'PlanMemoryQuota',
  'ApplyMemoryQuota',
  'ReadOOMKills',
  'MemoryQuotaFS',
  'OSMemoryQuotaFS',
  'ErrMemoryQuotaInvalid',
  'ErrMemoryQuotaNotApplied'
]
export const CPUQUOTA_SYMBOLS = [
  'CPUQuotaPlan',
  'PlanCPUQuota',
  'ApplyCPUQuota',
  'CPUQuotaFS',
  'OSCPUQuotaFS',
  'ErrCPUQuotaInvalid',
  'ErrCPUQuotaNotApplied'
]
export const EXPERIMENT_SYMBOLS = [
  'ExperimentGovernor',
  'ExperimentJob',
  'ExperimentCheckpoint',
  'ExperimentGovernorConfig',
  'ExperimentLoad',
  'ExperimentLoadDeniedError',
  'ExperimentPauseReport',
  'ExperimentResumeReport',
  'ExperimentGovernorStats'
]
export const PROFILE_SYMBOLS = [
  'QuotaProfileSpec',
  'QuotaProfile',
  'DeviceClass',
  'ProfileGrant',
  'DefaultQuotaProfiles',
  'DefaultQuotaProfile',
  'ResolveQuotaProfile',
  'ConfigureQuotaCeiling',
  'AbsoluteQuotaMax'
]
export const QUOTA_SYMBOLS = [
  'ResourceQuota',
  'QuotaCeiling',
  'QuotaLedger',
  'QuotaRejection',
  'QuotaViolation',
  'QuotaBudgetError',
  'ValidateQuota',
  'NormalizeQuota',
  'DefaultQuotaCeiling',
  'ApplyQuotaSupport',
  'NewQuotaLedger'
]
export const BACKPRESSURE_SYMBOLS = [
  'BoundedQueue',
  'NewBoundedQueue',
  'BoundedQueueConfig',
  'QueuePriority',
  'QueueItem',
  'BoundedQueueStats',
  'QueueFullError',
  'PressureLevel'
]
export const EVENTING_PACKAGE_DIR = 'backend/internal/extension/kernel/event'
export const EVENTING_SYMBOLS = [
  'ScopeSubscriptionKey',
  'ScopedRegistration',
  'ScopedRegistry',
  'ScopedEvent',
  'ScopedHandler',
  'ScopedHandlerFunc',
  'ScopedSubscription',
  'ScopedDeliveryReport',
  'ScopeFilter',
  'RuntimeActivator',
  'ErrScopedSubscriptionInvalid',
  'ErrScopedSubscriptionConflict'
]

export const ROUTE_CACHE_PACKAGE_DIR = 'backend/internal/extension/kernel/routecache/'
export const INVOCATION_PACKAGE_DIR = 'backend/internal/execution/'
export const INVOCATION_SYMBOLS = [
  'InvocationTrace',
  'InvocationContract',
  'NewInvocationContract',
  'InvocationOutcome',
  'InvocationOutcomeSuccess',
  'InvocationOutcomeFailed',
  'InvocationOutcomeUnknown',
  'InvocationContractInvalidError',
  'UnknownInvocationOutcomeError',
  'SideEffectClass',
  'SideEffectClassNone',
  'SideEffectClassRead',
  'SideEffectClassWrite',
  'SideEffectClassExternal',
  'ErrInvocationContractInvalid',
  'ErrInvocationOutcomeUnknown',
  'ErrInvocationTransportLost',
  'ClassifyInvocationOutcome',
  'IsAmbiguousInvocationFailure'
]
export const INVOCATION_BRIDGE_SITES = [
  'backend/internal/extension/kernel/host_api/invocation_bridge.go',
  'backend/internal/extension/kernel/capability/provider_invocation.go',
  'backend/internal/devicemesh/executionjournal/ledger.go',
  'backend/internal/devicemesh/executionjournal/ledger_test.go',
  'backend/internal/devicemesh/executionjournal/ledger_unknown_rsi_trust_test.go',
  'backend/internal/extension/kernel/plugincontract/route_read_fallback.go',
  'backend/internal/extension/kernel/plugincontract/route_read_fallback_test.go',
  'backend/internal/devicemesh/executionjournal/effect_token_test.go',
  'backend/internal/devicemesh/executionjournal/reconciliation.go',
  'backend/internal/devicemesh/executionjournal/reconciliation_test.go',
  'backend/internal/devicemesh/executionjournal/run_guard.go',
  'backend/internal/devicemesh/executionjournal/fault_matrix_test.go',
  'backend/internal/devicemesh/executionjournal/e2e_sink_test.go',
  'backend/internal/devicemesh/executionjournal/reconciling_state_test.go',
  'backend/internal/devicemesh/executionjournal/ledger_identity_test.go',
  'backend/internal/devicemesh/executionjournal/proof_test.go',
  'backend/internal/devicemesh/executionjournal/recovery_test.go'
]
export const LEDGER_PACKAGE_DIR = 'backend/internal/devicemesh/executionjournal/'
export const LEDGER_SYMBOLS = [
  'InvocationLedger',
  'NewLedger',
  'LedgerSchema',
  'LedgerScope',
  'LedgerRequest',
  'LedgerEntry',
  'EffectState',
  'EffectPending',
  'EffectCommitted',
  'EffectRejected',
  'EffectUnknown',
  'ErrLedgerKeyInvalid',
  'ErrLedgerPayloadConflict',
  'ErrLedgerBindingFrozen',
  'ErrLedgerEffectUnknown',
  'ErrLedgerRejected'
]
export const EFFECT_TOKEN_SYMBOLS = [
  'EffectToken',
  'EffectRecord',
  'EffectAuthority',
  'EffectResolution',
  'EffectResolvedCommitted',
  'EffectResolvedAbsent',
  'EffectResolvedRejected',
  'EffectResolvedUndetermined',
  'Reconciliation',
  'EffectTokenSchema',
  'ErrEffectTokenInvalid',
  'ErrEffectRecordConflict',
  'BusinessKey',
  'IssueEffectToken',
  'VerifyEffectToken',
  'Reconcile',
  'CommitWithEffect'
]
export const RECONCILIATION_SYMBOLS = [
  'ReconciliationSchema',
  'ReconciliationState',
  'ReconciliationAttempting',
  'ReconciliationNeedsCheck',
  'ReconciliationDelivered',
  'ReconciliationNotSent',
  'ReconciliationVerdict',
  'VerdictDelivered',
  'VerdictNotSent',
  'IrreversibleRequest',
  'ReconciliationCase',
  'ErrReconciliationKeyInvalid',
  'ErrReconciliationPending',
  'ErrReconciliationDelivered',
  'ErrReconciliationResolved',
  'ErrReconciliationVerdictInvalid',
  'ErrReconciliationNotFound',
  'ReserveIrreversible',
  'DispatchIrreversible',
  'ResolveReconciliation',
  'RecoverInterrupted',
  'OpenReconciliations'
]
export const TRUSTED_SERVICE_PACKAGE_DIR = 'backend/internal/extension/kernel/trusted_service/'
export const SCOPED_BREAKER_SYMBOLS = [
  'BreakerKey',
  'ErrBreakerKeyInvalid',
  'ErrCircuitHalfOpenExhausted',
  'ScopedBreakers',
  'NewScopedBreakers',
  'BreakerSnapshot'
]
export const EXECUTIONJOURNAL_PACKAGE_DIR = 'backend/internal/devicemesh/executionjournal/'
export const FAULT_MATRIX_SYMBOLS = ['RunPanicError']
export const RECONCILING_STATE_SYMBOLS = ['ReconcilingState', 'ReconcileSnapshot', 'ErrReconcileQueryInvalid', 'DescribeReconciliation']
export const LEDGER_IDENTITY_SYMBOLS = ['ErrLedgerInvocationMismatch', 'LedgerBinding', 'BindingVerdict', 'InspectBinding', 'IsEffectTokenImmutableError']
export const EFFECT_PROOF_SYMBOLS = ['EffectProof', 'EffectProofKind', 'EffectProofRecord', 'RecordEffectProof', 'InspectProofs', 'ExactlyOnceClaim', 'ProofKindForCapability', 'ErrEffectProofIncomplete', 'IsEffectProofImmutableError']

export const RECOVERY_SYMBOLS = ['RecoveryRecord', 'RecoveryDecision', 'RecoveryReport', 'RecoverInFlight', 'InspectRecovery', 'IsRecoveryImmutableError', 'ErrRecoveryRequired', 'RecoveryReconcile']

export const CAPABILITY_INDEX_SYMBOLS = ['DescriptorIndex', 'DescriptorEntry', 'BuildDescriptorIndex', 'SchemaStore', 'SchemaRef', 'NewSchemaStore', 'HydrateOptions', 'ErrSchemaRefImmutable', 'ErrSchemaExpired', 'ErrDescriptorUnknown']

export const DESCRIPTOR_REVISION_SYMBOLS = ['DescriptorEvent', 'DescriptorEventKind', 'ApplyReport', 'RepairReport', 'RevisionGap', 'ErrDescriptorRevisionGap', 'ErrDescriptorRevisionStale', 'ErrDescriptorEventInvalid', 'DescriptorRegister', 'DescriptorUnregister', 'DescriptorUpdate']

export const TASK_FILTER_SYMBOLS = ['TaskProfile', 'TaskDomain', 'TaskAction', 'ClassifyTask', 'TaskSelector', 'NewTaskSelector', 'SelectedTool', 'RejectedTool', 'SelectionReport', 'ContractResolver', 'GrantResolver', 'ErrTaskSelectorInvalid', 'ErrTaskContractInvalid']
// 任务域硬过滤的获批包外接线点：ToolFacade 生产消费者 + RSI 自评器（rsi_evaluator）。
export const TASK_FILTER_ALLOWED_SITES = [
  { path: 'backend/internal/extension/kernel/tool_facade.go', symbols: ['NewTaskSelector', 'SelectionReport', 'ErrTaskSelectorInvalid'] },
  { path: 'backend/cmd/server/rsi_evaluator.go', symbols: ['SelectionReport'] }
]

export const TASK_RANKING_SYMBOLS = ['RankingStrategy', 'RankingPolicy', 'NewRankingPolicy', 'HybridStrategy', 'LexicalStrategy', 'RankedTool', 'RankCandidate', 'StrategySnapshot', 'RankingWeights', 'UsageStat', 'ErrRankingStrategyMissing', 'ErrRankingSnapshotDrift']
// 排序策略的获批包外接线点：ToolFacade 生产消费者、编排/自评器与其测试。
export const TASK_RANKING_ALLOWED_SITES = [
  { path: 'backend/internal/extension/kernel/tool_facade.go', symbols: ['RankingPolicy', 'RankingWeights'] },
  // C01-01 拆分后，排序策略与快照落在 rsi_models.go，权重应用落在 rsi_promotion.go。
  { path: 'backend/cmd/server/rsi_models.go', symbols: ['RankingWeights', 'StrategySnapshot'] },
  { path: 'backend/cmd/server/rsi_promotion.go', symbols: ['RankingWeights'] },
  { path: 'backend/cmd/server/rsi_evaluator.go', symbols: ['RankingWeights'] },
  { path: 'backend/cmd/server/rsi_evaluator_execution_test.go', symbols: ['ErrRankingStrategyMissing'] },
  { path: 'backend/cmd/server/rsi_r0404_consumption_test.go', symbols: ['RankingWeights'] },
  { path: 'backend/cmd/server/rsi_r05_02_history_test.go', symbols: ['RankingWeights', 'StrategySnapshot'] },
  { path: 'backend/internal/extension/kernel/providerrouter_and_exposure_wiring_test.go', symbols: ['RankingWeights'] }
]

export const DETAIL_BUDGET_SYMBOLS = ['DetailRequest', 'DetailPage', 'TrimSchemaToBudget', 'TrimReport', 'ErrDetailRequestInvalid', 'ErrDetailBudgetExhausted', 'ErrDetailCursorInvalid', 'DefaultDetailTopK', 'MaxDetailTopK', 'DefaultSchemaTokenBudget']
// 详情预算面唯一获批的包外接线点是 ToolFacade（tool_facade.go）的 detail 调用；其它包外引用一律按「消费步未批准」上报。
export const DETAIL_BUDGET_ALLOWED_SITES = [
  { path: 'backend/internal/extension/kernel/tool_facade.go', symbols: ['DefaultDetailTopK', 'DefaultSchemaTokenBudget', 'DetailRequest', 'MaxDetailTopK'] }
]

export const ARTIFACT_IDENTITY_ALLOWED_SITES = [
  { path: 'backend/cmd/server/rsi_capability_provisioner.go', symbols: ['ArtifactIdentity'] }
]
export const CONTRACT_HARNESS_ALLOWED_SITES = [
  { path: 'backend/cmd/server/rsi_evaluator_plugin_contract.go', symbols: ['ContractCase', 'HarnessPolicy', 'RunContractSuite'] },
  { path: 'backend/cmd/server/rsi_models.go', symbols: ['HarnessInvoker'] }
]
export const RELEASE_PUBLICATION_ALLOWED_SITES = [
  { path: 'backend/cmd/server/rsi_capability_provisioner.go', symbols: ['ReleaseRegistry'] },
  // C01-02 容器装配拆分后，发布注册与签名装配分别落在 release/state/options 阶段文件。
  { path: 'backend/internal/extension/kernel/container_build_release.go', symbols: ['ReleaseRegistry'] },
  { path: 'backend/internal/extension/kernel/container_build_state.go', symbols: ['ReleaseRegistry'] },
  { path: 'backend/internal/extension/kernel/release_signing.go', symbols: ['SigningKey'] },
  { path: 'backend/internal/extension/kernel/container_builder_options.go', symbols: ['SigningKey'] }
]
export const CANDIDATE_CATALOG_ALLOWED_SITES = [
  { path: 'backend/cmd/server/rsi_capability_provisioner.go', symbols: ['CandidateSpec'] },
  // C01-01/C01-02 拆分后，候选规格装配落在 rsi_capability.go，目录构造落在 assemble 阶段文件。
  { path: 'backend/cmd/server/rsi_capability.go', symbols: ['CandidateSpec'] },
  { path: 'backend/internal/extension/kernel/container_build_assemble.go', symbols: ['NewCandidateCatalog'] }
]
export const CREATION_CHAIN_ALLOWED_SITES = [
  { path: 'backend/cmd/server/rsi_capability_provisioner.go', symbols: ['EvaluationReceipt'] },
  { path: 'backend/cmd/server/rsi_evaluator.go', symbols: ['EvaluationReceipt'] },
  { path: 'backend/cmd/server/rsi_evaluator_plugin_contract.go', symbols: ['EvaluationReceipt'] },
  // C01-01/C01-02 拆分后，发布请求装配落在 rsi_capability.go / rsi_models.go，创建链构造落在 assemble 阶段文件。
  { path: 'backend/cmd/server/rsi_capability.go', symbols: ['PublishRequest'] },
  { path: 'backend/cmd/server/rsi_models.go', symbols: ['PublishRequest'] },
  { path: 'backend/internal/extension/kernel/container_build_assemble.go', symbols: ['NewCreationChain'] }
]
export const PERMISSION_REVIEW_ALLOWED_SITES = [
  // C01-01 拆分后，能力请求面落在 rsi_capability.go 与 rsi_models.go。
  { path: 'backend/cmd/server/rsi_capability.go', symbols: ['CapabilityRequest'] },
  { path: 'backend/cmd/server/rsi_models.go', symbols: ['CapabilityRequest'] }
]
export const INTENT_ALLOWED_SITES = [
  // C01-01 拆分后，意图分级入口从 rsi_orchestrator.go 迁至 rsi_chat_ingress.go。
  { path: 'backend/cmd/server/rsi_chat_ingress.go', symbols: ['ClassifyInteraction', 'InteractionInput', 'SourceTrust'] },
  { path: 'backend/cmd/server/rsi_self_control.go', symbols: ['ClassifyInteraction', 'InteractionInput', 'InteractionIntent', 'SourceTrust'] }
]
export const PROVENANCE_ALLOWED_SITES = [
  { path: 'backend/cmd/server/rsi_control_tool_runner.go', symbols: ['Provenance'] },
  // C01-01 拆分后，溯源字段新增 rsi_models.go 承载；orchestrator 内装配仍保留。
  { path: 'backend/cmd/server/rsi_models.go', symbols: ['Provenance'] },
  { path: 'backend/cmd/server/rsi_orchestrator.go', symbols: ['AuthorizeMutation', 'MutationRequest', 'Provenance'] },
  { path: 'backend/cmd/server/rsi_routes.go', symbols: ['Provenance'] },
  { path: 'backend/cmd/server/rsi_self_control.go', symbols: ['AuthorizeMutation', 'MutationRequest', 'Provenance', 'ProvenanceKind'] }
]
export const CONFIRM_ALLOWED_SITES = [
  { path: 'backend/cmd/server/rsi_self_control.go', symbols: ['AnalyzeUtterance', 'ConfirmUtterance', 'UtteranceDecision'] }
]
export const SETTING_ALLOWED_SITES = [
  // rsi_budget_settings.go 是预算设置的合法应用方（同源设置写入）。
  { path: 'backend/cmd/server/rsi_budget_settings.go', symbols: ['SettingApplyResult', 'SettingPlan'] },
  { path: 'backend/cmd/server/rsi_self_control.go', symbols: ['RevisionConflictError', 'SettingApplyResult', 'SettingPlan'] }
]
export const INSPECT_ALLOWED_SITES = [
  { path: 'backend/cmd/server/rsi_budget_settings.go', symbols: ['InspectSetting'] },
  { path: 'backend/cmd/server/rsi_self_control.go', symbols: ['InspectSetting'] }
]
export const UNDO_ALLOWED_SITES = [
  { path: 'backend/cmd/server/rsi_self_control.go', symbols: ['UndoEffect', 'UndoSnapshot'] }
]
export const ECHO_ALLOWED_SITES = [
  { path: 'backend/cmd/server/rsi_self_control.go', symbols: ['EchoSettingRead', 'ValidateResultEcho'] }
]

export const AGENT_CONTEXT_PACKAGE_DIR = 'backend/internal/extension/kernel/agentcontext/'
export const CUTOVER_PACKAGE_DIR = 'backend/internal/extension/kernel/retrievalcutover/'
export const AGENT_CONTEXT_SYMBOLS = ['AgentContextBuilder', 'NewAgentContextBuilder', 'AgentContextRequest', 'AgentContext', 'AgentContextMode', 'AgentContextTask', 'AgentContextLegacy', 'ErrAgentContextInvalid']
export const CUTOVER_SYMBOLS = ['Thresholds', 'DefaultThresholds', 'Metrics', 'Evaluate', 'Verdict', 'Failure', 'Unit', 'NewUnit', 'Baseline', 'BaselineFromMetrics', 'ErrThresholdsNotMet', 'ErrCutoverInvalid']
export const DETAIL_BUDGET_CONSUMED_SYMBOLS = ['DetailRequest', 'DetailPage']
export const E2E_INTEGRATION_PATH = 'artifacts/rsi/m04-s08/INTEGRATION.json'
export const E2E_INTEGRATION_MIN_FILES = 14
export const E2E_INTEGRATION_REQUIRED_GATES = ['LEDGER', 'EFFECT_TOKEN', 'RECONCILIATION', 'FAULT_MATRIX', 'E2E_MATRIX']
export const E2E_INTEGRATION_CASES = ['no-duplicate', 'concurrent', 'irreversible', 'default-core', 'restart', 'cancelled']
export const READ_FALLBACK_SYMBOLS = [
  'InvokeReadWithFallback',
  'ReadFallbackRequest',
  'ReadFallbackCandidate',
  'ReadFallbackOptions',
  'ReadFallbackAttempt',
  'ReadFallbackResult',
  'ReadFallbackInvalidError',
  'ReadFallbackPanicError',
  'ReadFallbackExhaustedError',
  'ErrReadFallbackInvalid',
  'ErrReadFallbackMutating',
  'ErrReadFallbackPermissionDenied',
  'ErrReadFallbackExhausted'
]
export const ROUTE_CACHE_ENTRY_FILE = `${ROUTE_CACHE_PACKAGE_DIR}route_cache.go`
export const ROUTE_E2E_PACKAGE_DIR = 'backend/internal/extension/kernel/routee2e/'
export const ROUTE_CONFORMANCE_PACKAGE_DIR = 'backend/internal/extension/kernel/routeconformance/'

export const WIRED_BY_ROUTE_CACHE = [
  'Binding',
  'BindingInvalidError',
  'BindingKey',
  'BindingRequest',
  'BindingScope',
  'BindingSnapshot',
  'ErrServiceGraphInvalid',
  'NewBindingSnapshot',
  'NewBindingSnapshotStore',
  'ProviderCandidates',
  'SelectProviderCandidates'
]

export const ROUTE_CACHE_PRODUCTION_SYMBOLS = [
  'BindingInvalidError',
  'BindingRequest',
  'BindingSnapshot',
  'ProviderCandidates',
  'SelectProviderCandidates'
]

export const PRESERVED_EVIDENCE = [
  'artifacts/rsi/m01-s06-offstate-db-guard.json',
  'artifacts/rsi/m01-s06-frontend-route-guard.json'
]

export const GATES = [
  { id: 'GO_BUILD', file: 'm02-s08-go-build.log', command: 'go', args: ['build', '-buildvcs=false', './...'], cwd: 'backend' },
  { id: 'GO_TESTS', file: 'm02-s08-go-tests-verbose.log', command: 'go', args: ['test', '-count=1', '-v', './internal/extension/kernel/plugincontract', './internal/extension/kernel/capability'], cwd: 'backend' },
  { id: 'CONTRACT_REGRESSION', file: 'm02-s08-contract-regression.log', command: 'go', args: ['test', '-count=1', '-run', 'TestContractRegression', '-v', './internal/extension/kernel/plugincontract'], cwd: 'backend' },
  { id: 'NODE_SUITE', file: 'm02-s08-node-tests.log', command: 'node', args: ['--test', 'scripts/rsi/__tests__/*.test.mjs'], cwd: '.' },
  { id: 'OFFSTATE_DB_GUARD', file: 'm02-s08-db-guard.log', command: 'node', args: ['scripts/rsi/featuregate-sideeffect-guard.mjs'], cwd: '.' },
  { id: 'FRONTEND_ROUTE_GUARD', file: 'm02-s08-frontend-route-guard.log', command: 'node', args: ['scripts/rsi/frontend-route-guard.mjs'], cwd: '.' },
  { id: 'CONTRACT_INVENTORY', file: 'm02-s08-inventory.log', command: 'node', args: ['scripts/rsi/m02-contract-inventory.mjs'], cwd: '.' },
  { id: 'TARGET_PROFILE', file: 'm02-s11-target-profile.log', command: 'node', args: ['scripts/rsi/m02-target-profile.mjs'], cwd: '.' },
  { id: 'COLD_START', file: 'm02-s12-cold-start.log', command: 'go', args: ['test', '-count=1', '-run', 'TestColdStart', '-v', './internal/extension/kernel/plugincontract'], cwd: 'backend' },
  { id: 'CORE_INVENTORY', file: 'm03-s01-core-inventory.log', command: 'node', args: ['scripts/rsi/m03-core-inventory.mjs'], cwd: '.' },
  { id: 'BINDING_SNAPSHOT', file: 'm03-s02-binding.log', command: 'node', args: ['scripts/rsi/m03-binding-snapshot.mjs'], cwd: '.' },
  { id: 'PROVIDER_SELECTION', file: 'm03-s03-provider.log', command: 'node', args: ['scripts/rsi/m03-provider-selection.mjs'], cwd: '.' },
  { id: 'CORE_ADAPTER', file: 'm03-s04-core-adapter.log', command: 'node', args: ['scripts/rsi/m03-core-adapter.mjs'], cwd: '.' },
  { id: 'PLUGIN_ADAPTER', file: 'm03-s05-plugin-adapter.log', command: 'node', args: ['scripts/rsi/m03-plugin-adapter.mjs'], cwd: '.' },
  { id: 'ROUTE_CACHE', file: 'm03-s06-route-cache.log', command: 'node', args: ['scripts/rsi/m03-route-cache.mjs'], cwd: '.' },
  { id: 'ROUTE_E2E', file: 'm03-s07-route-e2e.log', command: 'node', args: ['scripts/rsi/m03-route-e2e.mjs'], cwd: '.' },
  { id: 'ROUTE_RELEASE', file: 'm03-s08-route-release.log', command: 'node', args: ['scripts/rsi/m03-route-release.mjs'], cwd: '.' },
  { id: 'BINDING_CAS', file: 'm03-s09-binding-cas.log', command: 'node', args: ['scripts/rsi/m03-binding-cas.mjs'], cwd: '.' },
  { id: 'ROUTE_POLICY', file: 'm03-s10-route-policy.log', command: 'node', args: ['scripts/rsi/m03-route-policy.mjs'], cwd: '.' },
  { id: 'ROUTE_AVAILABILITY', file: 'm03-s11-route-availability.log', command: 'node', args: ['scripts/rsi/m03-route-availability.mjs'], cwd: '.' },
  { id: 'ROUTE_FALLBACK', file: 'm03-s12-route-fallback.log', command: 'node', args: ['scripts/rsi/m03-route-fallback.mjs'], cwd: '.' },
  { id: 'ROUTE_SCOPE', file: 'm03-s13-route-scope.log', command: 'node', args: ['scripts/rsi/m03-route-scope.mjs'], cwd: '.' },
  { id: 'INVOCATION_CONTRACT', file: 'm04-s01-invocation-contract.log', command: 'node', args: ['scripts/rsi/m04-invocation-contract.mjs'], cwd: '.' },
  { id: 'LEDGER_IDEMPOTENCY', file: 'm04-s02-ledger.log', command: 'node', args: ['scripts/rsi/m04-ledger.mjs'], cwd: '.' },
  { id: 'READ_FALLBACK', file: 'm04-s03-read-fallback.log', command: 'node', args: ['scripts/rsi/m04-read-fallback.mjs'], cwd: '.' },
  { id: 'EFFECT_TOKEN', file: 'm04-s04-effect-token.log', command: 'node', args: ['scripts/rsi/m04-effect-token.mjs'], cwd: '.' },
  { id: 'RECONCILIATION', file: 'm04-s05-reconciliation.log', command: 'node', args: ['scripts/rsi/m04-reconciliation.mjs'], cwd: '.' },
  { id: 'SCOPED_BREAKER', file: 'm04-s06-scoped-breaker.log', command: 'node', args: ['scripts/rsi/m04-scoped-breaker.mjs'], cwd: '.' },
  { id: 'FAULT_MATRIX', file: 'm04-s07-fault-matrix.log', command: 'node', args: ['scripts/rsi/m04-fault-matrix.mjs'], cwd: '.' },
  { id: 'E2E_MATRIX', file: 'm04-s08-e2e-matrix.log', command: 'node', args: ['scripts/rsi/m04-e2e-matrix.mjs'], cwd: '.' },
  { id: 'RECONCILING_STATE', file: 'm04-s09-reconciling-state.log', command: 'node', args: ['scripts/rsi/m04-reconciling-state.mjs'], cwd: '.' },
  { id: 'LEDGER_IDENTITY', file: 'm04-s10-ledger-identity.log', command: 'node', args: ['scripts/rsi/m04-ledger-identity.mjs'], cwd: '.' },
  { id: 'EFFECT_PROOF', file: 'm04-s11-effect-proof.log', command: 'node', args: ['scripts/rsi/m04-s11-effect-proof.mjs'], cwd: '.' },
  { id: 'RECOVERY', file: 'm04-s12-recovery.log', command: 'node', args: ['scripts/rsi/m04-s12-recovery.mjs'], cwd: '.' }
,  { id: 'DESCRIPTOR_INDEX', file: 'm05-s01-descriptor-index.log', command: 'node', args: ['scripts/rsi/m05-s01-descriptor-index.mjs'], cwd: '.' }
,  { id: 'DESCRIPTOR_REVISION', file: 'm05-s02-descriptor-revision.log', command: 'node', args: ['scripts/rsi/m05-s02-descriptor-revision.mjs'], cwd: '.' }
,  { id: 'TASK_FILTER', file: 'm05-s03-task-filter.log', command: 'node', args: ['scripts/rsi/m05-s03-task-filter.mjs'], cwd: '.' }
,  { id: 'TASK_RANKING', file: 'm05-s04-ranking.log', command: 'node', args: ['scripts/rsi/m05-s04-ranking.mjs'], cwd: '.' }
,  { id: 'DETAIL_BUDGET', file: 'm05-s05-detail-budget.log', command: 'node', args: ['scripts/rsi/m05-s05-detail-budget.mjs'], cwd: '.' }
,  { id: 'AGENT_CONTEXT', file: 'm05-s06-agent-context.log', command: 'node', args: ['scripts/rsi/m05-s06-agent-context.mjs'], cwd: '.' }
,  { id: 'SCALE_BENCH', file: 'm05-s07-scale-bench.log', command: 'node', args: ['scripts/rsi/m05-s07-scale-bench.mjs'], cwd: '.' }
,  { id: 'RETRIEVAL_CUTOVER', file: 'm05-s08-cutover.log', command: 'node', args: ['scripts/rsi/m05-s08-cutover.mjs'], cwd: '.' }
,  { id: 'PREAUTH_ORDER', file: 'm05-s09-preauth.log', command: 'node', args: ['scripts/rsi/m05-s09-preauth.mjs'], cwd: '.' }
,  { id: 'SCHEMA_CACHE', file: 'm05-s10-schema-cache.log', command: 'node', args: ['scripts/rsi/m05-s10-schema-cache.mjs'], cwd: '.' }
,  { id: 'EXACT_ROUTE', file: 'm05-s11-exact-route.log', command: 'node', args: ['scripts/rsi/m05-s11-exact-route.mjs'], cwd: '.' }
,  { id: 'QUALITY_BENCH', file: 'm05-s12-quality.log', command: 'node', args: ['scripts/rsi/m05-s12-quality.mjs'], cwd: '.' }
,  { id: 'LIFECYCLE_STATES', file: 'm06-s01-lifecycle.log', command: 'node', args: ['scripts/rsi/m06-s01-lifecycle.mjs'], cwd: '.' }
,  { id: 'PLUGIN_METADATA', file: 'm06-s02-metadata.log', command: 'node', args: ['scripts/rsi/m06-s02-metadata.mjs'], cwd: '.' }
,  { id: 'EXECUTE_ON_DEMAND', file: 'm06-s03-execute.log', command: 'node', args: ['scripts/rsi/m06-s03-execute.mjs'], cwd: '.' }
,  { id: 'IDLE_RECLAIM', file: 'm06-s04-idle.log', command: 'node', args: ['scripts/rsi/m06-s04-idle.mjs'], cwd: '.' }
,  { id: 'HOT_RESIDENCY', file: 'm06-s05-hot.log', command: 'node', args: ['scripts/rsi/m06-s05-hot.mjs'], cwd: '.' }
,  { id: 'RELEASE_LEAKS', file: 'm06-s06-release.log', command: 'node', args: ['scripts/rsi/m06-s06-release.mjs'], cwd: '.' }
,  { id: 'COLD_BASELINE', file: 'm06-s07-baseline.log', command: 'node', args: ['scripts/rsi/m06-s07-baseline.mjs'], cwd: '.' }
,  { id: 'HOST_ISOLATION', file: 'm06-s08-host.log', command: 'node', args: ['scripts/rsi/m06-s08-host.mjs'], cwd: '.' }
,  { id: 'RESOURCE_GOVERNANCE', file: 'm07-s01-governance.log', command: 'node', args: ['scripts/rsi/m07-s01-governance.mjs'], cwd: '.' }
,  { id: 'EVENT_SUBSCRIPTIONS', file: 'm07-s02-eventing.log', command: 'node', args: ['scripts/rsi/m07-s02-eventing.mjs'], cwd: '.' }
,  { id: 'BACKPRESSURE', file: 'm07-s03-backpressure.log', command: 'node', args: ['scripts/rsi/m07-s03-backpressure.mjs'], cwd: '.' }
,  { id: 'QUOTA_SCHEMA', file: 'm07-s04-quota.log', command: 'node', args: ['scripts/rsi/m07-s04-quota.mjs'], cwd: '.' }
,  { id: 'QUOTA_PROFILES', file: 'm07-s05-profiles.log', command: 'node', args: ['scripts/rsi/m07-s05-profiles.mjs'], cwd: '.' }
,  { id: 'EXPERIMENT_GOVERNOR', file: 'm07-s06-experiment.log', command: 'node', args: ['scripts/rsi/m07-s06-experiment.mjs'], cwd: '.' }
,  { id: 'STRESS_INJECTION', file: 'm07-s07-stress.log', command: 'node', args: ['scripts/rsi/m07-s07-stress.mjs'], cwd: '.' }
,  { id: 'SOAK_VERIFY', file: 'm07-s08-soak.log', command: 'node', args: ['scripts/rsi/m07-s08-soak.mjs'], cwd: '.' }
,  { id: 'CPU_QUOTA', file: 'm07-s09-cpuquota.log', command: 'node', args: ['scripts/rsi/m07-s09-cpuquota.mjs'], cwd: '.' }
,  { id: 'MEMORY_QUOTA', file: 'm07-s10-memquota.log', command: 'node', args: ['scripts/rsi/m07-s10-memquota.mjs'], cwd: '.' }
,  { id: 'JOB_BUDGET', file: 'm07-s11-jobbudget.log', command: 'node', args: ['scripts/rsi/m07-s11-jobbudget.mjs'], cwd: '.' }
,  { id: 'PLATFORM_QUOTA', file: 'm07-s12-platformquota.log', command: 'node', args: ['scripts/rsi/m07-s12-platformquota.mjs'], cwd: '.' }
,  { id: 'NET_BUDGET', file: 'm07-s13-netbudget.log', command: 'node', args: ['scripts/rsi/m07-s13-netbudget.mjs'], cwd: '.' }
,  { id: 'RATE_LIMIT', file: 'm07-s14-ratelimit.log', command: 'node', args: ['scripts/rsi/m07-s14-ratelimit.mjs'], cwd: '.' }
,  { id: 'GAP_REPORT', file: 'm08-s01-gap.log', command: 'node', args: ['scripts/rsi/m08-s01-gap.mjs'], cwd: '.' }
,  { id: 'ARTIFACT_IDENTITY', file: 'm08-s02-artifact.log', command: 'node', args: ['scripts/rsi/m08-s02-artifact.mjs'], cwd: '.' }
,  { id: 'BUILD_SANDBOX', file: 'm08-s03-build.log', command: 'node', args: ['scripts/rsi/m08-s03-build.mjs'], cwd: '.' }
,  { id: 'WORKSPACE_GUARD', file: 'm08-s03-workspace.log', command: 'node', args: ['scripts/rsi/m08-s03-workspace.mjs'], cwd: '.' }
,  { id: 'SECURITY_AUDIT', file: 'm08-s04-audit.log', command: 'node', args: ['scripts/rsi/m08-s04-audit.mjs'], cwd: '.' }
,  { id: 'CONTRACT_HARNESS', file: 'm08-s05-harness.log', command: 'node', args: ['scripts/rsi/m08-s05-harness.mjs'], cwd: '.' }
,  { id: 'COMPOSITE_WORKFLOW', file: 'm08-s06-workflow.log', command: 'node', args: ['scripts/rsi/m08-s06-workflow.mjs'], cwd: '.' }
,  { id: 'RELEASE_PUBLICATION', file: 'm08-s07-publish.log', command: 'node', args: ['scripts/rsi/m08-s07-publish.mjs'], cwd: '.' }
,  { id: 'CANDIDATE_CATALOG', file: 'm08-s07-candidate.log', command: 'node', args: ['scripts/rsi/m08-s07-candidate.mjs'], cwd: '.' }
,  { id: 'CREATION_CHAIN', file: 'm08-s08-chain.log', command: 'node', args: ['scripts/rsi/m08-s08-chain.mjs'], cwd: '.' }
,  { id: 'GENERATION_WHITELIST', file: 'm08-s09-generation.log', command: 'node', args: ['scripts/rsi/m08-s09-generation.mjs'], cwd: '.' }
,  { id: 'PERMISSION_REVIEW', file: 'm08-s10-permission.log', command: 'node', args: ['scripts/rsi/m08-s10-permission.mjs'], cwd: '.' }
,  { id: 'SKILL_REPLAY', file: 'm08-s11-replay.log', command: 'node', args: ['scripts/rsi/m08-s11-replay.mjs'], cwd: '.' }
,  { id: 'INTERACTION_INTENT', file: 'm09-s01-intent.log', command: 'node', args: ['scripts/rsi/m09-s01-intent.mjs'], cwd: '.' }
,  { id: 'PROVENANCE_REVIEW', file: 'm09-s02-provenance.log', command: 'node', args: ['scripts/rsi/m09-s02-provenance.mjs'], cwd: '.' }
,  { id: 'SETTING_PLAN', file: 'm09-s03-setting.log', command: 'node', args: ['scripts/rsi/m09-s03-setting.mjs'], cwd: '.' }
,  { id: 'CALL_PLAN_CHECK', file: 'm09-s04-plancheck.log', command: 'node', args: ['scripts/rsi/m09-s04-plancheck.mjs'], cwd: '.' }
,  { id: 'STAGE_CONTRACT', file: 'm09-s05-tristage.log', command: 'node', args: ['scripts/rsi/m09-s05-tristage.mjs'], cwd: '.' }
,  { id: 'UNDO_SNAPSHOT', file: 'm09-s06-undo.log', command: 'node', args: ['scripts/rsi/m09-s06-undo.mjs'], cwd: '.' }
,  { id: 'ISOLATION_GUARD', file: 'm09-s07-isolation.log', command: 'node', args: ['scripts/rsi/m09-s07-isolation.mjs'], cwd: '.' }
,  { id: 'M09_PACKAGE', file: 'm09-s08-bundle.log', command: 'node', args: ['scripts/rsi/m09-s08-bundle.mjs'], cwd: '.' }
,  { id: 'CONFIRMATION_SEMANTICS', file: 'm09-s09-confirm.log', command: 'node', args: ['scripts/rsi/m09-s09-confirm.mjs'], cwd: '.' }
,  { id: 'INSPECT_CAS', file: 'm09-s10-inspect.log', command: 'node', args: ['scripts/rsi/m09-s10-inspect.mjs'], cwd: '.' }
,  { id: 'ECHO_EVIDENCE', file: 'm09-s11-echo.log', command: 'node', args: ['scripts/rsi/m09-s11-echo.mjs'], cwd: '.' }
,  { id: 'M10_BOUNDARY', file: 'm10-s01-boundary.log', command: 'node', args: ['scripts/rsi/m10-s01-boundary.mjs'], cwd: '.' }
,  { id: 'M10_LAZY_LOAD', file: 'm10-s02-loader.log', command: 'node', args: ['scripts/rsi/m10-s02-loader.mjs'], cwd: '.' }
,  { id: 'M10_STYLE_PREVIEW', file: 'm10-s03-preview.log', command: 'node', args: ['scripts/rsi/m10-s03-preview.mjs'], cwd: '.' }
,  { id: 'M10_LAYOUT_ACTIVATION', file: 'm10-s04-activation.log', command: 'node', args: ['scripts/rsi/m10-s04-activation.mjs'], cwd: '.' }
,  { id: 'M10_ERROR_BOUNDARY', file: 'm10-s05-boundary.log', command: 'node', args: ['scripts/rsi/m10-s05-boundary-host.mjs'], cwd: '.' }
,  { id: 'M10_LIST_WINDOW', file: 'm10-s06-list-window.log', command: 'node', args: ['scripts/rsi/m10-s06-list-window.mjs'], cwd: '.' }
,  { id: 'M10_CATALOG_BENCH', file: 'm10-s07-bench.log', command: 'node', args: ['scripts/rsi/m10-s07-bench.mjs'], cwd: '.' }
,  { id: 'M10_SCENARIO', file: 'm10-s08-scenario.log', command: 'node', args: ['scripts/rsi/m10-s08-scenario.mjs'], cwd: '.' }
,  { id: 'M10_ROUTE_MANIFEST', file: 'm10-s09-route-manifest.log', command: 'node', args: ['scripts/rsi/m10-s09-route-manifest.mjs'], cwd: '.' }
,  { id: 'M10_PAGE_COST', file: 'm10-s10-page-cost.log', command: 'node', args: ['scripts/rsi/m10-s10-page-cost.mjs'], cwd: '.' }
,  { id: 'M10_COMPLEX_UI', file: 'm10-s11-complex-ui.log', command: 'node', args: ['scripts/rsi/m10-s11-complex-ui.mjs'], cwd: '.' }
,  { id: 'M10_RUNTIME_PROFILE', file: 'm10-s12-runtime.log', command: 'node', args: ['scripts/rsi/m10-s12-runtime.mjs'], cwd: '.' }
,  { id: 'M11_FLUTTER_BOUNDARY', file: 'm11-s01-flutter-boundary.log', command: 'node', args: ['scripts/rsi/m11-s01-flutter-boundary.mjs'], cwd: '.' }
,  { id: 'M11_MOBILE_NAVIGATION', file: 'm11-s02-navigation.log', command: 'node', args: ['scripts/rsi/m11-s02-navigation.mjs'], cwd: '.' }
,  { id: 'M11_STYLE_SNAPSHOT', file: 'm11-s03-style-snapshot.log', command: 'node', args: ['scripts/rsi/m11-s03-style-snapshot.mjs'], cwd: '.' }
,  { id: 'M11_PAGE_DISPOSAL', file: 'm11-s04-disposal.log', command: 'node', args: ['scripts/rsi/m11-s04-disposal.mjs'], cwd: '.' }
,  { id: 'M11_BACKGROUND_TRANSFER', file: 'm11-s05-background.log', command: 'node', args: ['scripts/rsi/m11-s05-background-transfer.mjs'], cwd: '.' }
,  { id: 'M11_PAGE_FALLBACK', file: 'm11-s06-fallback.log', command: 'node', args: ['scripts/rsi/m11-s06-page-fallback.mjs'], cwd: '.' }
,  { id: 'M11_FRAME_BUDGET', file: 'm11-s07-frame-budget.log', command: 'node', args: ['scripts/rsi/m11-s07-frame-budget.mjs'], cwd: '.' }
,  { id: 'M11_E2E_PACKAGE', file: 'm11-s08-e2e-package.log', command: 'node', args: ['scripts/rsi/m11-s08-e2e-package.mjs'], cwd: '.' }
,  { id: 'M11_HOT_UPDATE', file: 'm11-s09-hot-update.log', command: 'node', args: ['scripts/rsi/m11-s09-hot-update.mjs'], cwd: '.' }
,  { id: 'M11_PLUGIN_FRAME_BENCH', file: 'm11-s10-bench.log', command: 'node', args: ['scripts/rsi/m11-s10-plugin-frame-bench.mjs'], cwd: '.' }
,  { id: 'M11_IOS_BACKGROUND', file: 'm11-s11-ios-background.log', command: 'node', args: ['scripts/rsi/m11-s11-ios-background.mjs'], cwd: '.' }
,  { id: 'M11_RUNTIME_LOCK', file: 'm11-s12-runtime-lock.log', command: 'node', args: ['scripts/rsi/m11-s12-runtime-lock.mjs'], cwd: '.' }
,  { id: 'M12_OWNER_TABLE', file: 'm12-s01-owner-table.log', command: 'node', args: ['scripts/rsi/m12-s01-owner-table.mjs'], cwd: '.' }
,  { id: 'M12_REMOTE_COMMAND', file: 'm12-s02-remote-command.log', command: 'node', args: ['scripts/rsi/m12-s02-remote-command.mjs'], cwd: '.' }
,  { id: 'M12_DEVICE_DISPATCH', file: 'm12-s03-device-dispatch.log', command: 'node', args: ['scripts/rsi/m12-s03-device-dispatch.mjs'], cwd: '.' }
,  { id: 'M12_EXECUTION_RECEIPT', file: 'm12-s04-execution-receipt.log', command: 'node', args: ['scripts/rsi/m12-s04-execution-receipt.mjs'], cwd: '.' }
,  { id: 'M12_WAITING_DEVICE', file: 'm12-s05-waiting-device.log', command: 'node', args: ['scripts/rsi/m12-s05-waiting-device.mjs'], cwd: '.' }
,  { id: 'M12_LEASE_EPOCH', file: 'm12-s06-lease-epoch.log', command: 'node', args: ['scripts/rsi/m12-s06-lease-epoch.mjs'], cwd: '.' }
,  { id: 'M12_PARTITION_SIM', file: 'm12-s07-partition-sim.log', command: 'node', args: ['scripts/rsi/m12-s07-partition-sim.mjs'], cwd: '.' }
,  { id: 'M12_CONTRACT_E2E', file: 'm12-s08-contract-e2e.log', command: 'node', args: ['scripts/rsi/m12-s08-contract-e2e.mjs'], cwd: '.' }
,  { id: 'M12_ACK_STAGE', file: 'm12-s09-ack-stage.log', command: 'node', args: ['scripts/rsi/m12-s09-ack-stage.mjs'], cwd: '.' }
,  { id: 'M12_REDELIVERY', file: 'm12-s10-redelivery.log', command: 'node', args: ['scripts/rsi/m12-s10-redelivery.mjs'], cwd: '.' }
,  { id: 'M12_SURFACE_IDENTITY', file: 'm12-s11-surface-identity.log', command: 'node', args: ['scripts/rsi/m12-s11-surface-identity.mjs'], cwd: '.' }
,  { id: 'M12_CENTER_FAILOVER', file: 'm12-s12-center-failover.log', command: 'node', args: ['scripts/rsi/m12-s12-center-failover.mjs'], cwd: '.' },  { id: 'M13_MEMORY_EVOLUTION', file: 'm13-s01-memory-evolution.log', command: 'node', args: ['scripts/rsi/m13-s01-memory-evolution.mjs'], cwd: '.' }
,  { id: 'M13_EVOLUTION_INTENT', file: 'm13-s02-evolution-intent.log', command: 'node', args: ['scripts/rsi/m13-s02-evolution-intent.mjs'], cwd: '.' }
,  { id: 'M13_TASK_EXPERIENCE', file: 'm13-s03-task-experience.log', command: 'node', args: ['scripts/rsi/m13-s03-task-experience.mjs'], cwd: '.' }
,  { id: 'M13_VERIFY_STATE', file: 'm13-s04-verify-state.log', command: 'node', args: ['scripts/rsi/m13-s04-verify-state.mjs'], cwd: '.' }
,  { id: 'M13_IMPROVEMENT_PROPOSAL', file: 'm13-s05-improvement-proposal.log', command: 'node', args: ['scripts/rsi/m13-s05-improvement-proposal.mjs'], cwd: '.' }
,  { id: 'M13_DEFECT_AGGREGATION', file: 'm13-s06-defect-aggregation.log', command: 'node', args: ['scripts/rsi/m13-s06-defect-aggregation.mjs'], cwd: '.' }
,  { id: 'M13_EVOLUTION_GATE', file: 'm13-s07-evolution-gate.log', command: 'node', args: ['scripts/rsi/m13-s07-evolution-gate.mjs'], cwd: '.' }
,  { id: 'M13_EVOLUTION_LOOP', file: 'm13-s08-evolution-loop.log', command: 'node', args: ['scripts/rsi/m13-s08-evolution-loop.mjs'], cwd: '.' }
,  { id: 'M13_SOURCE_MARKERS', file: 'm13-s09-source-markers.log', command: 'node', args: ['scripts/rsi/m13-s09-source-markers.mjs'], cwd: '.' }
,  { id: 'M13_FALSIFICATION', file: 'm13-s10-falsification.log', command: 'node', args: ['scripts/rsi/m13-s10-falsification.mjs'], cwd: '.' }
,  { id: 'M13_PREFERENCE_GOAL', file: 'm13-s11-preference-vs-goal.log', command: 'node', args: ['scripts/rsi/m13-s11-preference-vs-goal.mjs'], cwd: '.' },  { id: 'M14_CAMPAIGN_IDENTITY', file: 'm14-s01-campaign-identity.log', command: 'node', args: ['scripts/rsi/m14-s01-campaign-identity.mjs'], cwd: '.' }
,  { id: 'M14_CAMPAIGN_PROTOCOL', file: 'm14-s02-campaign-protocol.log', command: 'node', args: ['scripts/rsi/m14-s02-campaign-protocol.mjs'], cwd: '.' }
,  { id: 'M14_STEP_RUNNER', file: 'm14-s03-step-runner.log', command: 'node', args: ['scripts/rsi/m14-s03-step-runner.mjs'], cwd: '.' }
,  { id: 'M14_RESUME_ELIGIBILITY', file: 'm14-s04-resume-eligibility.log', command: 'node', args: ['scripts/rsi/m14-s04-resume-eligibility.mjs'], cwd: '.' }
,  { id: 'M14_BUDGET_PAUSE', file: 'm14-s05-budget-pause.log', command: 'node', args: ['scripts/rsi/m14-s05-budget-pause.mjs'], cwd: '.' }
,  { id: 'M14_RECONCILIATION', file: 'm14-s06-reconciliation.log', command: 'node', args: ['scripts/rsi/m14-s06-reconciliation.mjs'], cwd: '.' }
,  { id: 'M14_CAMPAIGN_CONCURRENCY', file: 'm14-s07-campaign-concurrency.log', command: 'node', args: ['scripts/rsi/m14-s07-campaign-concurrency.mjs'], cwd: '.' }
,  { id: 'M14_CAMPAIGN_ACCEPTANCE', file: 'm14-s08-campaign-acceptance.log', command: 'node', args: ['scripts/rsi/m14-s08-campaign-acceptance.mjs'], cwd: '.' }
,  { id: 'M14_TASK_DEDUPE', file: 'm14-s09-task-dedupe.log', command: 'node', args: ['scripts/rsi/m14-s09-task-dedupe.mjs'], cwd: '.' }
,  { id: 'M14_CAMPAIGN_WINDOW', file: 'm14-s10-campaign-window.log', command: 'node', args: ['scripts/rsi/m14-s10-campaign-window.mjs'], cwd: '.' }
,  { id: 'M14_IDLE_PREEMPTION', file: 'm14-s11-idle-preemption.log', command: 'node', args: ['scripts/rsi/m14-s11-idle-preemption.mjs'], cwd: '.' },  { id: 'M15_EVOLUTION_DOMAIN', file: 'm15-s01-domain.log', command: 'node', args: ['scripts/rsi/m15-s01-domain.mjs'], cwd: '.' }
,  { id: 'M15_EVOLUTION_STATE', file: 'm15-s02-state.log', command: 'node', args: ['scripts/rsi/m15-s02-state.mjs'], cwd: '.' }
,  { id: 'M15_EVOLUTION_RANKING', file: 'm15-s03-ranking.log', command: 'node', args: ['scripts/rsi/m15-s03-ranking.mjs'], cwd: '.' }
,  { id: 'M15_EVOLUTION_SNAPSHOT', file: 'm15-s04-snapshot.log', command: 'node', args: ['scripts/rsi/m15-s04-snapshot.mjs'], cwd: '.' }
,  { id: 'M15_EVOLUTION_BUILDER', file: 'm15-s05-builder.log', command: 'node', args: ['scripts/rsi/m15-s05-builder.mjs'], cwd: '.' }
,  { id: 'M15_EVOLUTION_BUDGET', file: 'm15-s06-budget.log', command: 'node', args: ['scripts/rsi/m15-s06-budget.mjs'], cwd: '.' }
,  { id: 'M15_EVOLUTION_E2E', file: 'm15-s07-e2e.log', command: 'node', args: ['scripts/rsi/m15-s07-e2e.mjs'], cwd: '.' }
,  { id: 'M15_EVOLUTION_CONTROLLER', file: 'm15-s08-controller.log', command: 'node', args: ['scripts/rsi/m15-s08-controller.mjs'], cwd: '.' }
,  { id: 'M15_EVOLUTION_AUTHZ', file: 'm15-s09-authorization.log', command: 'node', args: ['scripts/rsi/m15-s09-authorization.mjs'], cwd: '.' }
,  { id: 'M15_EVOLUTION_TARGET', file: 'm15-s10-target.log', command: 'node', args: ['scripts/rsi/m15-s10-target.mjs'], cwd: '.' }
,  { id: 'M15_EVOLUTION_STOP', file: 'm15-s11-stop.log', command: 'node', args: ['scripts/rsi/m15-s11-stop.mjs'], cwd: '.' },  { id: 'M16_BENCH_SUITE', file: 'm16-s01-suite.log', command: 'node', args: ['scripts/rsi/m16-s01-suite.mjs'], cwd: '.' }
,  { id: 'M16_KNOWLEDGE_ADAPTER', file: 'm16-s02-knowledge.log', command: 'node', args: ['scripts/rsi/m16-s02-knowledge.mjs'], cwd: '.' }
,  { id: 'M16_TRIAL_PAIRING', file: 'm16-s03-trial.log', command: 'node', args: ['scripts/rsi/m16-s03-trial.mjs'], cwd: '.' }
,  { id: 'M16_HIDDEN_BOUNDARY', file: 'm16-s04-hidden.log', command: 'node', args: ['scripts/rsi/m16-s04-hidden.mjs'], cwd: '.' }
,  { id: 'M16_EVAL_VECTOR', file: 'm16-s05-vector.log', command: 'node', args: ['scripts/rsi/m16-s05-vector.mjs'], cwd: '.' }
,  { id: 'M16_SIDE_EFFECT_SIM', file: 'm16-s06-simulator.log', command: 'node', args: ['scripts/rsi/m16-s06-simulator.mjs'], cwd: '.' }
,  { id: 'M16_ADVERSARIAL', file: 'm16-s07-adversarial.log', command: 'node', args: ['scripts/rsi/m16-s07-adversarial.mjs'], cwd: '.' }
,  { id: 'M16_EVALUATOR_BUNDLE', file: 'm16-s08-bundle.log', command: 'node', args: ['scripts/rsi/m16-s08-bundle.mjs'], cwd: '.' }
,  { id: 'M16_EVAL_DECOUPLING', file: 'm16-s09-decoupling.log', command: 'node', args: ['scripts/rsi/m16-s09-decoupling.mjs'], cwd: '.' }
,  { id: 'M16_ISOLATED_RUNNER', file: 'm16-s10-runner.log', command: 'node', args: ['scripts/rsi/m16-s10-runner.mjs'], cwd: '.' }
,  { id: 'M16_EVAL_NOISE', file: 'm16-s11-noise.log', command: 'node', args: ['scripts/rsi/m16-s11-noise.mjs'], cwd: '.' }
,  { id: 'M16_EVAL_GENERATOR', file: 'm16-s12-generator.log', command: 'node', args: ['scripts/rsi/m16-s12-generator.mjs'], cwd: '.' }
,  { id: 'M16_DOMAIN_ADAPTERS', file: 'm16-s13-domains.log', command: 'node', args: ['scripts/rsi/m16-s13-domains.mjs'], cwd: '.' },  { id: 'M17_PROMOTION_DECISION', file: 'm17-s01-decision.log', command: 'node', args: ['scripts/rsi/m17-s01-decision.mjs'], cwd: '.' }
,  { id: 'M17_PROMOTION_OBSERVATION', file: 'm17-s02-observation.log', command: 'node', args: ['scripts/rsi/m17-s02-observation.mjs'], cwd: '.' }
,  { id: 'M17_CHAMPION_SWITCH', file: 'm17-s03-switch.log', command: 'node', args: ['scripts/rsi/m17-s03-switch.mjs'], cwd: '.' }
,  { id: 'M17_PROMOTION_REGRESSION', file: 'm17-s04-regression.log', command: 'node', args: ['scripts/rsi/m17-s04-regression.mjs'], cwd: '.' }
,  { id: 'M17_PROMOTION_STATUS', file: 'm17-s05-status.log', command: 'node', args: ['scripts/rsi/m17-s05-status.mjs'], cwd: '.' }
,  { id: 'M17_PROMOTION_ENTRY', file: 'm17-s06-entry.log', command: 'node', args: ['scripts/rsi/m17-s06-entry.mjs'], cwd: '.' }
,  { id: 'M17_INTERRUPT_RECOVERY', file: 'm17-s07-interrupt.log', command: 'node', args: ['scripts/rsi/m17-s07-interrupt.mjs'], cwd: '.' }
,  { id: 'M17_PROMOTION_DRILL', file: 'm17-s08-drill.log', command: 'node', args: ['scripts/rsi/m17-s08-drill.mjs'], cwd: '.' }
,  { id: 'M17_PROMOTION_EVIDENCE', file: 'm17-s09-evidence.log', command: 'node', args: ['scripts/rsi/m17-s09-evidence.mjs'], cwd: '.' }
,  { id: 'M17_PROVIDER_CANARY', file: 'm17-s10-provider-canary.log', command: 'node', args: ['scripts/rsi/m17-s10-provider-canary.mjs'], cwd: '.' }
,  { id: 'M17_NO_FALLBACK_FUSE', file: 'm17-s11-fuse.log', command: 'node', args: ['scripts/rsi/m17-s11-fuse.mjs'], cwd: '.' },  { id: 'M18_META_POLICY', file: 'm18-s01-policy.log', command: 'node', args: ['scripts/rsi/m18-s01-policy.mjs'], cwd: '.' }
,  { id: 'M18_META_TRACE', file: 'm18-s02-trace.log', command: 'node', args: ['scripts/rsi/m18-s02-trace.mjs'], cwd: '.' }
,  { id: 'M18_META_SEARCH', file: 'm18-s03-metasearch.log', command: 'node', args: ['scripts/rsi/m18-s03-metasearch.mjs'], cwd: '.' }
,  { id: 'M18_META_AB', file: 'm18-s04-ab.log', command: 'node', args: ['scripts/rsi/m18-s04-ab.mjs'], cwd: '.' }
,  { id: 'M18_GAP_BUDGET', file: 'm18-s05-gap.log', command: 'node', args: ['scripts/rsi/m18-s05-gap.mjs'], cwd: '.' }
,  { id: 'M18_SCALE_MATRIX', file: 'm18-s06-scale.log', command: 'node', args: ['scripts/rsi/m18-s06-scale.mjs'], cwd: '.' }
,  { id: 'M18_SCENARIOS', file: 'm18-s07-scenarios.log', command: 'node', args: ['scripts/rsi/m18-s07-scenarios.mjs'], cwd: '.' }
,  { id: 'M18_RELEASE_EVIDENCE', file: 'm18-s08-release.log', command: 'node', args: ['scripts/rsi/m18-s08-release.mjs'], cwd: '.' }
,  { id: 'M18_BUDGET_LEDGER', file: 'm18-s09-budget.log', command: 'node', args: ['scripts/rsi/m18-s09-budget.mjs'], cwd: '.' }
,  { id: 'M18_HOLDOUT', file: 'm18-s10-holdout.log', command: 'node', args: ['scripts/rsi/m18-s10-holdout.mjs'], cwd: '.' }
,  { id: 'M18_SMALL_PLUGIN_PERF', file: 'm18-s11-perf.log', command: 'node', args: ['scripts/rsi/m18-s11-perf.mjs'], cwd: '.' }
,  { id: 'M18_COVERAGE', file: 'm18-s12-coverage.log', command: 'node', args: ['scripts/rsi/m18-s12-coverage.mjs'], cwd: '.' },
  { id: 'T01_TRUST_IDENTITY', file: 't01-s01-trust-identity.log', command: 'node', args: ['scripts/rsi/t01-s01-trust-identity.mjs'], cwd: '.' },
  { id: 'T01_TRUST_IDENTITY_ATTACK', file: 't01-s02-trust-identity-attack.log', command: 'node', args: ['scripts/rsi/t01-s02-trust-identity-attack.mjs'], cwd: '.' },
  { id: 'T02_AUDIT_CHAIN', file: 't02-s01-audit-chain.log', command: 'node', args: ['scripts/rsi/t02-s01-audit-chain.mjs'], cwd: '.' },
  { id: 'T02_AUDIT_CHAIN_ATTACK', file: 't02-s02-audit-chain-attack.log', command: 'node', args: ['scripts/rsi/t02-s02-audit-chain-attack.mjs'], cwd: '.' },
  { id: 'T03_HOST_ISOLATION', file: 't03-s01-host-isolation.log', command: 'node', args: ['scripts/rsi/t03-s01-host-isolation.mjs'], cwd: '.' },
  { id: 'T03_HOST_ISOLATION_ATTACK', file: 't03-s02-host-isolation-attack.log', command: 'node', args: ['scripts/rsi/t03-s02-host-isolation-attack.mjs'], cwd: '.' },
  { id: 'T04_SERVICE_GRAPH', file: 't04-s01-service-graph.log', command: 'node', args: ['scripts/rsi/t04-s01-service-graph.mjs'], cwd: '.' },
  { id: 'T04_SERVICE_GRAPH_ATTACK', file: 't04-s02-service-graph-attack.log', command: 'node', args: ['scripts/rsi/t04-s02-service-graph-attack.mjs'], cwd: '.' },
  { id: 'T05_PROVIDER_CATALOG', file: 't05-s01-provider-catalog.log', command: 'node', args: ['scripts/rsi/t05-s01-provider-catalog.mjs'], cwd: '.' },
  { id: 'T05_PROVIDER_CATALOG_ATTACK', file: 't05-s02-provider-catalog-attack.log', command: 'node', args: ['scripts/rsi/t05-s02-provider-catalog-attack.mjs'], cwd: '.' },
  { id: 'T06_HOSTAPI_MINIMAL', file: 't06-s01-hostapi-minimal.log', command: 'node', args: ['scripts/rsi/t06-s01-hostapi-minimal.mjs'], cwd: '.' },
  { id: 'T06_HOSTAPI_MINIMAL_ATTACK', file: 't06-s02-hostapi-minimal-attack.log', command: 'node', args: ['scripts/rsi/t06-s02-hostapi-minimal-attack.mjs'], cwd: '.' },
  { id: 'T07_LEDGER_OWNERSHIP', file: 't07-s01-ledger-ownership.log', command: 'node', args: ['scripts/rsi/t07-s01-ledger-ownership.mjs'], cwd: '.' },
  { id: 'T07_LEDGER_OWNERSHIP_ATTACK', file: 't07-s02-ledger-ownership-attack.log', command: 'node', args: ['scripts/rsi/t07-s02-ledger-ownership-attack.mjs'], cwd: '.' },
  { id: 'T08_RUNTIME_HEALTH', file: 't08-s01-runtime-health.log', command: 'node', args: ['scripts/rsi/t08-s01-runtime-health.mjs'], cwd: '.' },
  { id: 'T08_RUNTIME_HEALTH_ATTACK', file: 't08-s02-runtime-health-attack.log', command: 'node', args: ['scripts/rsi/t08-s02-runtime-health-attack.mjs'], cwd: '.' },
  { id: 'T09_PACKAGE_TRUST', file: 't09-s01-package-trust.log', command: 'node', args: ['scripts/rsi/t09-s01-package-trust.mjs'], cwd: '.' },
  { id: 'T09_PACKAGE_TRUST_ATTACK', file: 't09-s02-package-trust-attack.log', command: 'node', args: ['scripts/rsi/t09-s02-package-trust-attack.mjs'], cwd: '.' },
  { id: 'T10_DEVICE_OWNERSHIP', file: 't10-s01-device-ownership.log', command: 'node', args: ['scripts/rsi/t10-s01-device-ownership.mjs'], cwd: '.' },
  { id: 'T10_DEVICE_OWNERSHIP_ATTACK', file: 't10-s02-device-ownership-attack.log', command: 'node', args: ['scripts/rsi/t10-s02-device-ownership-attack.mjs'], cwd: '.' },
  { id: 'T11_RELEASE_UPDATE', file: 't11-s01-release-update.log', command: 'node', args: ['scripts/rsi/t11-s01-release-update.mjs'], cwd: '.' },
  { id: 'T11_RELEASE_UPDATE_ATTACK', file: 't11-s02-release-update-attack.log', command: 'node', args: ['scripts/rsi/t11-s02-release-update-attack.mjs'], cwd: '.' },
  { id: 'T12_STORAGE_BOUNDARY', file: 't12-s01-storage-boundary.log', command: 'node', args: ['scripts/rsi/t12-s01-storage-boundary.mjs'], cwd: '.' },
  { id: 'T12_STORAGE_BOUNDARY_ATTACK', file: 't12-s02-storage-boundary-attack.log', command: 'node', args: ['scripts/rsi/t12-s02-storage-boundary-attack.mjs'], cwd: '.' }
]

export const POST_RESTORE_GATE = { id: 'M01_ADMISSION_VERIFY', file: 'm02-s08-m01-verify.log', command: 'node', args: ['scripts/rsi/m01-audit.mjs', '--verify'], cwd: '.' }

export function sha256File(path) {
  return createHash('sha256').update(readFileSync(path)).digest('hex')
}

export function relativeFiles(dir, extension) {
  const out = []
  const walk = (current) => {
    for (const entry of readdirSync(current, { withFileTypes: true })) {
      const full = join(current, entry.name)
      if (entry.isDirectory()) {
        walk(full)
      } else if (entry.isFile() && entry.name.endsWith(extension)) {
        out.push(full)
      }
    }
  }
  walk(dir)
  return out.sort()
}

export function packageSources(root) {
  const dir = resolve(root, PACKAGE_DIR)
  const sources = relativeFiles(dir, '.go')
  const testdataDir = join(dir, 'testdata')
  if (existsSync(testdataDir)) sources.push(...relativeFiles(testdataDir, '.json'))
  return sources.sort().map((path) => ({
    path: path.slice(resolve(root).length + 1),
    sha256: sha256File(path),
    bytes: statSync(path).size
  }))
}

export function qualifiedRef(symbol) {
  return new RegExp(`plugincontract\\.${symbol}\\b`)
}

export function scanAuditSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of AUDIT_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanIsolationSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/interaction') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of ISOLATION_SYMBOLS) {
      if (new RegExp(`interaction\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanUndoSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/workspace') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of UNDO_SYMBOLS) {
      if (new RegExp(`workspace\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanStageSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/execution') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of STAGE_SYMBOLS) {
      if (new RegExp(`execution\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanPlanSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/execution') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of PLAN_SYMBOLS) {
      if (new RegExp(`execution\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanInspectSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/system') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of INSPECT_SYMBOLS) {
      if (new RegExp(`system\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanSettingSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/system') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of SETTING_SYMBOLS) {
      if (new RegExp(`system\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanConfirmSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/chat') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of CONFIRM_SYMBOLS) {
      if (new RegExp(`chat\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanEchoSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/chat') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of ECHO_SYMBOLS) {
      if (new RegExp(`chat\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export const BOUNDARY_SYMBOLS = ['uiCompileBoundary']
export const BOUNDARY_CONSUMERS = new Set(['front/src/ui-runtime/stylePreview.ts'])

export function scanBoundaryWiring(root) {
  const front = resolve(root, 'front', 'src')
  const policy = resolve(root, 'front', 'src', 'ui-runtime', 'uiCompileBoundary.ts')
  const hits = []
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name)
      if (entry.isDirectory()) {
        if (entry.name === '__tests__') continue
        walk(full)
        continue
      }
      if (!/\.(ts|tsx|vue)$/.test(entry.name)) continue
      if (full === policy) continue
      const relative = full.slice(resolve(root).length + 1)
      if (BOUNDARY_CONSUMERS.has(relative)) continue
      const source = readFileSync(full, 'utf8')
      for (const symbol of BOUNDARY_SYMBOLS) {
        if (new RegExp(symbol).test(source)) hits.push({ path: full.slice(resolve(root).length + 1), symbol })
      }
    }
  }
  walk(front)
  return hits.sort((left, right) => (left.path < right.path ? -1 : 1))
}

export const LOADER_SYMBOLS = ['pageProviderLoader']
export const LOADER_CONSUMERS = new Set(['front/src/ui-runtime/pluginCatalogBench.ts', 'front/src/ui-runtime/pluginPageLifecycle.ts', 'front/src/components/extension/ClientModulePage.vue'])

export function scanLoaderWiring(root) {
  const front = resolve(root, 'front', 'src')
  const loader = resolve(root, 'front', 'src', 'ui-runtime', 'pageProviderLoader.ts')
  const hits = []
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name)
      if (entry.isDirectory()) {
        if (entry.name === '__tests__') continue
        walk(full)
        continue
      }
      if (!/\.(ts|tsx|vue)$/.test(entry.name)) continue
      if (full === loader) continue
      const relative = full.slice(resolve(root).length + 1)
      if (LOADER_CONSUMERS.has(relative)) continue
      const source = readFileSync(full, 'utf8')
      for (const symbol of LOADER_SYMBOLS) {
        if (new RegExp(symbol).test(source)) hits.push({ path: full.slice(resolve(root).length + 1), symbol })
      }
    }
  }
  walk(front)
  return hits.sort((left, right) => (left.path < right.path ? -1 : 1))
}

export const PREVIEW_SYMBOLS = ['previewStyleCommand', 'diffStyleState', 'validateStyleCommand', 'StylePreviewError']
export const PREVIEW_CONSUMERS = new Set(['front/src/ui-runtime/styleCommand.ts'])

export function scanPreviewWiring(root) {
  const front = resolve(root, 'front', 'src')
  const owner = resolve(root, 'front', 'src', 'ui-runtime', 'stylePreview.ts')
  const hits = []
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name)
      if (entry.isDirectory()) {
        if (entry.name === '__tests__') continue
        walk(full)
        continue
      }
      if (!/\.(ts|tsx|vue)$/.test(entry.name)) continue
      if (full === owner) continue
      const relative = full.slice(resolve(root).length + 1)
      if (PREVIEW_CONSUMERS.has(relative)) continue
      const source = readFileSync(full, 'utf8')
      for (const symbol of PREVIEW_SYMBOLS) {
        if (new RegExp(symbol).test(source)) hits.push({ path: full.slice(resolve(root).length + 1), symbol })
      }
    }
  }
  walk(front)
  return hits.sort((left, right) => (left.path < right.path ? -1 : 1))
}

export const ACTIVATION_SYMBOLS = ['layoutActivation']
export const ACTIVATION_CONSUMERS = new Set(['front/src/ui-runtime/styleCommand.ts'])

export function scanActivationWiring(root) {
  const front = resolve(root, 'front', 'src')
  const owner = resolve(root, 'front', 'src', 'ui-runtime', 'layoutActivation.ts')
  const hits = []
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name)
      if (entry.isDirectory()) {
        if (entry.name === '__tests__') continue
        walk(full)
        continue
      }
      if (!/\.(ts|tsx|vue)$/.test(entry.name)) continue
      if (full === owner) continue
      const relative = full.slice(resolve(root).length + 1)
      if (ACTIVATION_CONSUMERS.has(relative)) continue
      const source = readFileSync(full, 'utf8')
      for (const symbol of ACTIVATION_SYMBOLS) {
        if (new RegExp(symbol).test(source)) hits.push({ path: full.slice(resolve(root).length + 1), symbol })
      }
    }
  }
  walk(front)
  return hits.sort((left, right) => (left.path < right.path ? -1 : 1))
}

export function scanProvenanceSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/chat') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of PROVENANCE_SYMBOLS) {
      if (new RegExp(`chat\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

function stripLineComments(source) {
  return source
    .split('\n')
    .map((line) => {
      const index = line.indexOf('//')
      return index === -1 ? line : line.slice(0, index)
    })
    .join('\n')
}

export function scanIntentSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/chat') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = stripLineComments(readFileSync(path, 'utf8'))
    for (const symbol of INTENT_SYMBOLS) {
      if (new RegExp(`chat\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanReplaySymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const rel = path.slice(resolve(root).length + 1)
    if (isCanonicalKernelHost(rel)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of REPLAY_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: rel, symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanPermissionSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of PERMISSION_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanGenerationSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of GENERATION_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanChainSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const rel = path.slice(resolve(root).length + 1)
    if (isCanonicalKernelHost(rel)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of CHAIN_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: rel, symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanCandidateSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const rel = path.slice(resolve(root).length + 1)
    if (isCanonicalKernelHost(rel)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of CANDIDATE_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: rel, symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanPublishSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const rel = path.slice(resolve(root).length + 1)
    if (isCanonicalKernelHost(rel)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of PUBLISH_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: rel, symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanWorkflowSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of WORKFLOW_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanHarnessSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of HARNESS_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanWorkspaceSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of WORKSPACE_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanBuildSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of BUILD_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanArtifactSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability/acquisition') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of ARTIFACT_SYMBOLS) {
      if (new RegExp(`acquisition\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanGapSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, 'backend/internal/extension/kernel/capability') + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of GAP_SYMBOLS) {
      if (new RegExp(`capability\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanRateLimitSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, BACKPRESSURE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of RATELIMIT_SYMBOLS) {
      if (new RegExp(`task_runtime\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanNetBudgetSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, BACKPRESSURE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of NETBUDGET_SYMBOLS) {
      if (new RegExp(`task_runtime\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanPlatformSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, BACKPRESSURE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of PLATFORM_SYMBOLS) {
      if (new RegExp(`task_runtime\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanJobBudgetSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, BACKPRESSURE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of JOBBUDGET_SYMBOLS) {
      if (new RegExp(`task_runtime\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanMemoryQuotaSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, BACKPRESSURE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of MEMQUOTA_SYMBOLS) {
      if (new RegExp(`task_runtime\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanCPUQuotaSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, BACKPRESSURE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of CPUQUOTA_SYMBOLS) {
      if (new RegExp(`task_runtime\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanExperimentSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, BACKPRESSURE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of EXPERIMENT_SYMBOLS) {
      if (new RegExp(`task_runtime\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanProfileSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, BACKPRESSURE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of PROFILE_SYMBOLS) {
      if (new RegExp(`task_runtime\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanQuotaSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, BACKPRESSURE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of QUOTA_SYMBOLS) {
      if (new RegExp(`task_runtime\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanBackpressureSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, BACKPRESSURE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of BACKPRESSURE_SYMBOLS) {
      if (new RegExp(`task_runtime\\.${symbol}\\b`).test(source)) hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanEventingSymbols(root) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, EVENTING_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const rel = path.slice(resolve(root).length + 1)
    if (isCanonicalKernelHost(rel)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of EVENTING_SYMBOLS) {
      if (new RegExp(`\\b${symbol}\\b`).test(source)) hits.push({ path: rel, symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanUnwiredSymbols(root, symbols = UNWIRED_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    if (isSanctionedConsumer(path.slice(resolve(root).length + 1))) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (qualifiedRef(symbol).test(source)) {
        hits.push({ path: path.slice(resolve(root).length + 1), symbol })
      }
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanInvocationSymbols(root, symbols = INVOCATION_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, INVOCATION_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (isSanctionedConsumer(path.slice(resolve(root).length + 1))) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`execution\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function invocationBridgeProblems(root) {
  const problems = []
  const hits = scanInvocationSymbols(root)
  for (const hit of hits) {
    if (INVOCATION_BRIDGE_SITES.includes(hit.path)) continue
    if (isSanctionedConsumer(hit.path)) continue
    problems.push(`invocation contract reached an unfrozen site: ${hit.path} -> ${hit.symbol}`)
  }
  for (const site of INVOCATION_BRIDGE_SITES) {
    if (!hits.some((hit) => hit.path === site)) problems.push(`${site} does not bridge the invocation contract`)
  }
  return problems
}

export function scanLedgerSymbols(root, symbols = LEDGER_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, LEDGER_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`executionjournal\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function ledgerWiringProblems(root) {
  return scanLedgerSymbols(root).map((hit) => `invocation ledger reached a site before its wiring step: ${hit.path} -> ${hit.symbol}`)
}

export function scanReadFallbackSymbols(root, symbols = READ_FALLBACK_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`plugincontract\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function readFallbackWiringProblems(root) {
  return scanReadFallbackSymbols(root).map((hit) => `read fallback reached a site before its wiring step: ${hit.path} -> ${hit.symbol}`)
}

export function scanEffectTokenSymbols(root, symbols = EFFECT_TOKEN_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, LEDGER_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`executionjournal\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function effectTokenWiringProblems(root) {
  return scanEffectTokenSymbols(root).map((hit) => `effect token reached a site before its wiring step: ${hit.path} -> ${hit.symbol}`)
}

export function scanReconciliationSymbols(root, symbols = RECONCILIATION_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, LEDGER_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`executionjournal\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function reconciliationWiringProblems(root) {
  return scanReconciliationSymbols(root).map((hit) => `irreversible reconciliation reached a site before its wiring step: ${hit.path} -> ${hit.symbol}`)
}

export function scanScopedBreakerSymbols(root, symbols = SCOPED_BREAKER_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, TRUSTED_SERVICE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`trusted_service\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scopedBreakerWiringProblems(root) {
  return scanScopedBreakerSymbols(root).map((hit) => `scoped breaker reached a site before its wiring step: ${hit.path} -> ${hit.symbol}`)
}

export function scanFaultMatrixSymbols(root, symbols = FAULT_MATRIX_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, EXECUTIONJOURNAL_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`executionjournal\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function faultMatrixWiringProblems(root) {
  return scanFaultMatrixSymbols(root).map((hit) => `fault matrix guard reached a site before its wiring step: ${hit.path} -> ${hit.symbol}`)
}

export function scanReconcilingStateSymbols(root, symbols = RECONCILING_STATE_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, EXECUTIONJOURNAL_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`executionjournal\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function reconcilingStateWiringProblems(root) {
  return scanReconcilingStateSymbols(root).map((hit) => `reconciling state query reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
}

export function scanLedgerIdentitySymbols(root, symbols = LEDGER_IDENTITY_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, EXECUTIONJOURNAL_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`executionjournal\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function ledgerIdentityWiringProblems(root) {
  return scanLedgerIdentitySymbols(root).map((hit) => `ledger identity surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
}

export function scanEffectProofSymbols(root, symbols = EFFECT_PROOF_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, EXECUTIONJOURNAL_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`executionjournal\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function effectProofWiringProblems(root) {
  return scanEffectProofSymbols(root).map((hit) => `effect proof surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
}

export function scanRecoverySymbols(root, symbols = RECOVERY_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const packagePrefix = resolve(root, EXECUTIONJOURNAL_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(packagePrefix)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`executionjournal\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function recoveryWiringProblems(root) {
  return scanRecoverySymbols(root).map((hit) => `interrupted recovery surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
}

export function scanCapabilityIndexSymbols(root, symbols = CAPABILITY_INDEX_SYMBOLS, options = {}) {
  const backend = resolve(root, 'backend')
  const skipDirs = options.skipDirs ?? [AGENT_CONTEXT_PACKAGE_DIR, CUTOVER_PACKAGE_DIR]
  const skipPrefixes = [resolve(root, 'backend/internal/extension/kernel/capability') + '/', ...skipDirs.map((dir) => resolve(root, dir) + '/')]
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (skipPrefixes.some((prefix) => path.startsWith(prefix))) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`capability\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanAgentContextConsumers(root, symbols = DETAIL_BUDGET_CONSUMED_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const capabilityPrefix = resolve(root, 'backend/internal/extension/kernel/capability') + '/'
  const agentPrefix = resolve(root, AGENT_CONTEXT_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(capabilityPrefix)) continue
    if (path.endsWith('_test.go')) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`capability\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: path.slice(resolve(root).length + 1), symbol, consumer: path.startsWith(agentPrefix) })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanAgentContextSymbols(root, symbols = AGENT_CONTEXT_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const ownPrefix = resolve(root, AGENT_CONTEXT_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(ownPrefix)) continue
    if (path.endsWith('_test.go')) continue
    const rel = path.slice(resolve(root).length + 1)
    if (isCanonicalKernelHost(rel)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`agentcontext\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: rel, symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function scanCutoverSymbols(root, symbols = CUTOVER_SYMBOLS) {
  const backend = resolve(root, 'backend')
  const ownPrefix = resolve(root, CUTOVER_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (path.startsWith(ownPrefix)) continue
    if (path.endsWith('_test.go')) continue
    const rel = path.slice(resolve(root).length + 1)
    if (isCanonicalKernelHost(rel)) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!new RegExp(`retrievalcutover\\.${symbol}\\b`).test(source)) continue
      hits.push({ path: rel, symbol })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function capabilityIndexWiringProblems(root) {
  return scanCapabilityIndexSymbols(root)
    .filter((hit) => !isCanonicalKernelHost(hit.path))
    .map((hit) => `descriptor index surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
}

export function detailBudgetWiringProblems(root) {
  const hits = scanCapabilityIndexSymbols(root, DETAIL_BUDGET_SYMBOLS)
  const allowed = new Set(DETAIL_BUDGET_ALLOWED_SITES.flatMap((site) => site.symbols.map((symbol) => `${site.path}|${symbol}`)))
  const problems = hits
    .filter((hit) => !allowed.has(`${hit.path}|${hit.symbol}`))
    .map((hit) => `detail budget surface reached a site outside the sanctioned ToolFacade wiring: ${hit.path} -> ${hit.symbol}`)
  for (const site of DETAIL_BUDGET_ALLOWED_SITES) {
    for (const symbol of site.symbols) {
      if (!hits.some((hit) => hit.path === site.path && hit.symbol === symbol)) {
        problems.push(`sanctioned detail budget consumer lost its reference: ${site.path} -> ${symbol}`)
      }
    }
  }
  return problems.sort()
}

export function detailBudgetConsumerProblems(root) {
  const hits = scanAgentContextConsumers(root, DETAIL_BUDGET_CONSUMED_SYMBOLS)
  const sanctionedDetailSites = new Set(DETAIL_BUDGET_ALLOWED_SITES.flatMap((site) => site.symbols.map((symbol) => `${site.path}|${symbol}`)))
  const problems = []
  for (const hit of hits.filter((entry) => !entry.consumer)) {
    if (sanctionedDetailSites.has(`${hit.path}|${hit.symbol}`)) continue
    problems.push(`detail budget symbol left the approved consumer: ${hit.path} -> ${hit.symbol}`)
  }
  for (const symbol of DETAIL_BUDGET_CONSUMED_SYMBOLS) {
    if (!hits.some((entry) => entry.consumer && entry.symbol === symbol)) {
      problems.push(`detail budget symbol has no approved consumer: ${symbol}`)
    }
  }
  return problems.sort()
}

function surfaceWiringProblems(hits, sites, label) {
  const allowed = new Set(sites.flatMap((site) => site.symbols.map((symbol) => `${site.path}|${symbol}`)))
  const problems = hits
    .filter((hit) => !allowed.has(`${hit.path}|${hit.symbol}`))
    .map((hit) => `${label}扩散到未获批接线点：${hit.path} -> ${hit.symbol}`)
  for (const site of sites) {
    for (const symbol of site.symbols) {
      if (!hits.some((hit) => hit.path === site.path && hit.symbol === symbol)) {
        problems.push(`获批接线点失去引用：${site.path} -> ${symbol}`)
      }
    }
  }
  return problems.sort()
}

export function taskFilterWiringProblems(root) {
  return surfaceWiringProblems(scanCapabilityIndexSymbols(root, TASK_FILTER_SYMBOLS), TASK_FILTER_ALLOWED_SITES, 'task filter surface')
}

export function taskRankingWiringProblems(root) {
  return surfaceWiringProblems(scanCapabilityIndexSymbols(root, TASK_RANKING_SYMBOLS), TASK_RANKING_ALLOWED_SITES, 'task ranking surface')
}

export function unwiredWiringProblems(root) {
  return surfaceWiringProblems(scanUnwiredSymbols(root), UNWIRED_ALLOWED_SITES, 'plugincontract 目录面')
}

export function artifactWiringProblems(root) {
  return surfaceWiringProblems(scanArtifactSymbols(root), ARTIFACT_IDENTITY_ALLOWED_SITES, 'artifact identity surface')
}

export function harnessWiringProblems(root) {
  return surfaceWiringProblems(scanHarnessSymbols(root), CONTRACT_HARNESS_ALLOWED_SITES, 'contract harness surface')
}

export function publishWiringProblems(root) {
  return surfaceWiringProblems(scanPublishSymbols(root), RELEASE_PUBLICATION_ALLOWED_SITES, 'release publication surface')
}

export function candidateWiringProblems(root) {
  return surfaceWiringProblems(scanCandidateSymbols(root), CANDIDATE_CATALOG_ALLOWED_SITES, 'candidate catalog surface')
}

export function chainWiringProblems(root) {
  return surfaceWiringProblems(scanChainSymbols(root), CREATION_CHAIN_ALLOWED_SITES, 'creation chain surface')
}

export function permissionWiringProblems(root) {
  return surfaceWiringProblems(scanPermissionSymbols(root), PERMISSION_REVIEW_ALLOWED_SITES, 'permission review surface')
}

export function intentWiringProblems(root) {
  return surfaceWiringProblems(scanIntentSymbols(root), INTENT_ALLOWED_SITES, 'interaction intent surface')
}

export function provenanceWiringProblems(root) {
  return surfaceWiringProblems(scanProvenanceSymbols(root), PROVENANCE_ALLOWED_SITES, 'provenance surface')
}

export function confirmWiringProblems(root) {
  return surfaceWiringProblems(scanConfirmSymbols(root), CONFIRM_ALLOWED_SITES, 'confirmation semantics surface')
}

export function settingWiringProblems(root) {
  return surfaceWiringProblems(scanSettingSymbols(root), SETTING_ALLOWED_SITES, 'setting plan surface')
}

export function inspectWiringProblems(root) {
  return surfaceWiringProblems(scanInspectSymbols(root), INSPECT_ALLOWED_SITES, 'inspect CAS surface')
}

export function undoWiringProblems(root) {
  return surfaceWiringProblems(scanUndoSymbols(root), UNDO_ALLOWED_SITES, 'undo snapshot surface')
}

export function echoWiringProblems(root) {
  return surfaceWiringProblems(scanEchoSymbols(root), ECHO_ALLOWED_SITES, 'result echo surface')
}

export function readIntegrationPackage(root, path = E2E_INTEGRATION_PATH) {
  const full = resolve(root, path)
  if (!existsSync(full)) return { ok: false, manifest: null, detail: `missing=${path}` }
  let manifest
  try {
    manifest = JSON.parse(readFileSync(full, 'utf8'))
  } catch (error) {
    return { ok: false, manifest: null, detail: `unreadable=${path} error=${error.message}` }
  }
  const files = Array.isArray(manifest.files) ? manifest.files.length : 0
  const gateIds = Array.isArray(manifest.gates) ? manifest.gates.map((gate) => gate.id) : []
  const caseIds = Array.isArray(manifest.cases) ? manifest.cases : []
  const missingGates = E2E_INTEGRATION_REQUIRED_GATES.filter((id) => !gateIds.includes(id))
  const missingCases = E2E_INTEGRATION_CASES.filter((id) => !caseIds.includes(id))
  const ok =
    manifest.verdict === 'READY_FOR_APPROVAL' &&
    manifest.step === 'M04-S08' &&
    files >= E2E_INTEGRATION_MIN_FILES &&
    missingGates.length === 0 &&
    missingCases.length === 0
  return {
    ok,
    manifest,
    detail: `step=${manifest.step ?? 'none'} verdict=${manifest.verdict ?? 'none'} files=${files} gates=${gateIds.length} cases=${caseIds.length} missingGates=${missingGates.join(',') || 'none'} missingCases=${missingCases.join(',') || 'none'}`
  }
}

export function scanWiredSymbols(root, symbols = WIRED_BY_ROUTE_CACHE) {
  const backend = resolve(root, 'backend')
  const cachePrefix = resolve(root, ROUTE_CACHE_PACKAGE_DIR) + '/'
  const e2ePrefix = resolve(root, ROUTE_E2E_PACKAGE_DIR) + '/'
  const conformancePrefix = resolve(root, ROUTE_CONFORMANCE_PACKAGE_DIR) + '/'
  const hits = []
  for (const path of relativeFiles(backend, '.go')) {
    if (isSanctionedConsumer(path.slice(resolve(root).length + 1))) continue
    const source = readFileSync(path, 'utf8')
    for (const symbol of symbols) {
      if (!qualifiedRef(symbol).test(source)) continue
      hits.push({
        path: path.slice(resolve(root).length + 1),
        symbol,
        inRouteCache: path.startsWith(cachePrefix),
        inRouteE2E: path.startsWith(e2ePrefix),
        inRouteConformance: path.startsWith(conformancePrefix)
      })
    }
  }
  return hits.sort((left, right) => (left.path === right.path ? (left.symbol < right.symbol ? -1 : 1) : left.path < right.path ? -1 : 1))
}

export function routeCacheWiringProblems(root) {
  const problems = []
  const hits = scanWiredSymbols(root)
  for (const hit of hits) {
    if (hit.inRouteCache || hit.inRouteE2E || hit.inRouteConformance) continue
    problems.push(`binding API used outside the routing packages: ${hit.path} -> ${hit.symbol}`)
  }
  // routecache 已按 R11-08 删除：真实仓库缺席时不再要求其接线生产符号；
  // 仅在文件仍存在（含测试夹具）时保留“少接一个 API 即点名”的定向断言。
  if (!existsSync(resolve(root, ROUTE_CACHE_ENTRY_FILE))) return problems
  const production = hits.filter((hit) => hit.inRouteCache && hit.path === ROUTE_CACHE_ENTRY_FILE)
  for (const symbol of ROUTE_CACHE_PRODUCTION_SYMBOLS) {
    if (!production.some((hit) => hit.symbol === symbol)) problems.push(`route_cache.go does not wire plugincontract.${symbol}`)
  }
  return problems
}

export function runGate(gate, root, logPath) {
  const executable = gate.command === 'node' ? process.execPath : gate.command
  const result = spawnSync(executable, gate.args, {
    cwd: resolve(root, gate.cwd),
    env: cleanEnv(),
    encoding: 'utf8',
    timeout: 600000
  })
  const body = `${result.stdout ?? ''}${result.stderr ?? ''}`
  writeFileSync(logPath, body, 'utf8')
  return {
    id: gate.id,
    command: [gate.command, ...gate.args].join(' '),
    exitCode: result.status === null ? 1 : result.status,
    log: logPath.slice(resolve(root).length + 1),
    logSha256: sha256File(logPath)
  }
}

export function computeVerdict(checks) {
  const blockers = checks.filter((check) => !check.ok).map((check) => check.id)
  return { verdict: blockers.length === 0 ? 'READY_FOR_APPROVAL' : 'PENDING_APPROVAL', blockers }
}

export function verifyManifest(root, manifestPath) {
  const manifest = JSON.parse(readFileSync(resolve(root, manifestPath), 'utf8'))
  const mismatches = []
  for (const file of manifest.files) {
    const target = resolve(root, file.path)
    if (!existsSync(target)) {
      mismatches.push(`${file.path} missing`)
      continue
    }
    const actual = sha256File(target)
    if (actual !== file.sha256) mismatches.push(`${file.path} sha ${actual} != ${file.sha256}`)
  }
  return { ok: mismatches.length === 0, mismatches, files: manifest.files.length }
}

export function renderMarkdown(admission) {
  const lines = []
  lines.push('# M02 独立目录功能接入包', '')
  lines.push(`- 步骤：${admission.stepId}`)
  lines.push(`- 源码版本：\`${admission.sourceRevision}\``)
  lines.push(`- 结论：\`${admission.verdict}\``)
  lines.push(`- 生成时间：${admission.generatedAt}`)
  lines.push('', '## 门禁', '')
  lines.push('| 门禁 | 命令 | 退出码 | 日志 sha256 |')
  lines.push('|---|---|---|---|')
  for (const gate of admission.gates) {
    lines.push(`| ${gate.id} | \`${gate.command}\` | ${gate.exitCode} | \`${gate.logSha256.slice(0, 8)}\` |`)
  }
  lines.push('', '## 断言', '')
  for (const check of admission.checks) {
    lines.push(`- ${check.ok ? 'PASS' : 'FAIL'} ${check.id} :: ${check.detail}`)
  }
  lines.push('', '## 纳入文件', '')
  for (const file of admission.files) {
    lines.push(`- \`${file.path}\` \`${file.sha256.slice(0, 8)}\` (${file.bytes} B)`)
  }
  if (admission.blockers.length > 0) {
    lines.push('', '## 阻断项', '')
    for (const blocker of admission.blockers) lines.push(`- ${blocker}`)
  }
  return `${lines.join('\n')}\n`
}

export function buildAdmission(root) {
  mkdirSync(resolve(root, OUT_DIR), { recursive: true })
  const preserved = PRESERVED_EVIDENCE.filter((path) => existsSync(resolve(root, path))).map((path) => ({
    path,
    sha256: sha256File(resolve(root, path)),
    snapshot: readFileSync(resolve(root, path))
  }))
  let gates
  try {
    gates = GATES.map((gate) => {
      const logPath = resolve(root, 'artifacts', 'rsi', gate.file)
      return runGate(gate, root, logPath)
    })
  } finally {
    for (const entry of preserved) writeFileSync(resolve(root, entry.path), entry.snapshot)
  }
  gates.push(runGate(POST_RESTORE_GATE, root, resolve(root, 'artifacts', 'rsi', POST_RESTORE_GATE.file)))
  const preservedEvidence = preserved.map((entry) => ({
    path: entry.path,
    sha256: entry.sha256,
    afterSha256: sha256File(resolve(root, entry.path))
  }))
  const preservedOk = preservedEvidence.every((entry) => entry.sha256 === entry.afterSha256)
  const gateById = Object.fromEntries(gates.map((gate) => [gate.id, gate]))
  const contractLog = readFileSync(resolve(root, 'artifacts', 'rsi', 'm02-s08-contract-regression.log'), 'utf8')
  const pinnedCases = (contractLog.match(/--- PASS: TestContractRegression/g) ?? []).length
  const unwired = scanUnwiredSymbols(root)
  const unwiredProblems = unwiredWiringProblems(root)
  const wiringProblems = routeCacheWiringProblems(root)
  const bridgeProblems = invocationBridgeProblems(root)
  const ledgerProblems = ledgerWiringProblems(root)
  const readFallbackProblems = readFallbackWiringProblems(root)
  const effectTokenProblems = effectTokenWiringProblems(root)
  const reconciliationProblems = reconciliationWiringProblems(root)
  const scopedBreakerProblems = scopedBreakerWiringProblems(root)
  const faultMatrixProblems = faultMatrixWiringProblems(root)
  const reconcilingStateProblems = reconcilingStateWiringProblems(root)
  const ledgerIdentityProblems = ledgerIdentityWiringProblems(root)
  const effectProofProblems = effectProofWiringProblems(root)
  const recoveryProblems = recoveryWiringProblems(root)
  const capabilityIndexProblems = capabilityIndexWiringProblems(root)
  const descriptorRevisionProblems = scanCapabilityIndexSymbols(root, DESCRIPTOR_REVISION_SYMBOLS).map((hit) => `descriptor revision surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const taskFilterProblems = taskFilterWiringProblems(root)
  const taskRankingProblems = taskRankingWiringProblems(root)
  const detailBudgetProblems = detailBudgetWiringProblems(root)
  const agentContextProblems = scanAgentContextSymbols(root, AGENT_CONTEXT_SYMBOLS).map((hit) => `agent context surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const cutoverProblems = scanCutoverSymbols(root, CUTOVER_SYMBOLS).map((hit) => `retrieval cutover surface is wired before its approval step: ${hit.path} -> ${hit.symbol}`)
  const eventingProblems = scanEventingSymbols(root).map((hit) => `scoped event surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const backpressureProblems = scanBackpressureSymbols(root).map((hit) => `bounded queue surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const quotaProblems = scanQuotaSymbols(root).map((hit) => `quota schema surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const profileProblems = scanProfileSymbols(root).map((hit) => `quota profile surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const experimentProblems = scanExperimentSymbols(root).map((hit) => `experiment governor surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const cpuQuotaProblems = scanCPUQuotaSymbols(root).map((hit) => `cpu quota surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const memQuotaProblems = scanMemoryQuotaSymbols(root).map((hit) => `memory quota surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const jobBudgetProblems = scanJobBudgetSymbols(root).map((hit) => `job budget surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const platformProblems = scanPlatformSymbols(root).map((hit) => `platform quota surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const netBudgetProblems = scanNetBudgetSymbols(root).map((hit) => `network budget surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const rateLimitProblems = scanRateLimitSymbols(root).map((hit) => `event limiter surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const gapProblems = scanGapSymbols(root).map((hit) => `capability gap surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const artifactProblems = artifactWiringProblems(root)
  const buildProblems = scanBuildSymbols(root).map((hit) => `build sandbox surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const workspaceProblems = scanWorkspaceSymbols(root).map((hit) => `workspace guard surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const auditProblems = scanAuditSymbols(root).map((hit) => `security audit surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const harnessProblems = harnessWiringProblems(root)
  const workflowProblems = scanWorkflowSymbols(root).map((hit) => `composite workflow surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const publishProblems = publishWiringProblems(root)
  const candidateProblems = candidateWiringProblems(root)
  const chainProblems = chainWiringProblems(root)
  const generationProblems = scanGenerationSymbols(root).map((hit) => `generation whitelist surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const permissionProblems = permissionWiringProblems(root)
  const replayProblems = scanReplaySymbols(root).map((hit) => `skill replay surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const intentProblems = intentWiringProblems(root)
  const provenanceProblems = provenanceWiringProblems(root)
  const confirmProblems = confirmWiringProblems(root)
  const settingProblems = settingWiringProblems(root)
  const inspectProblems = inspectWiringProblems(root)
  const planProblems = scanPlanSymbols(root).map((hit) => `call plan check surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const stageProblems = scanStageSymbols(root).map((hit) => `stage contract surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const undoProblems = undoWiringProblems(root)
  const isolationProblems = scanIsolationSymbols(root).map((hit) => `isolation guard surface reached a site before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const echoProblems = echoWiringProblems(root)
  const boundaryProblems = scanBoundaryWiring(root).map((hit) => `compile boundary surfaced outside its audit step: ${hit.path} -> ${hit.symbol}`)
  const loaderProblems = scanLoaderWiring(root).map((hit) => `lazy page loader surfaced before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const previewProblems = scanPreviewWiring(root).map((hit) => `style preview surfaced before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const activationProblems = scanActivationWiring(root).map((hit) => `layout activation surfaced before its consumption step: ${hit.path} -> ${hit.symbol}`)
  const detailConsumerProblems = detailBudgetConsumerProblems(root)
  const integration = readIntegrationPackage(root)
  const checks = [
    { id: 'GO_BUILD', ok: gateById.GO_BUILD.exitCode === 0, detail: `exit=${gateById.GO_BUILD.exitCode}` },
    { id: 'GO_TESTS', ok: gateById.GO_TESTS.exitCode === 0, detail: `exit=${gateById.GO_TESTS.exitCode}` },
    { id: 'CONTRACT_REGRESSION', ok: gateById.CONTRACT_REGRESSION.exitCode === 0 && pinnedCases === 6, detail: `exit=${gateById.CONTRACT_REGRESSION.exitCode} pinnedCases=${pinnedCases}` },
    { id: 'NODE_SUITE', ok: gateById.NODE_SUITE.exitCode === 0, detail: `exit=${gateById.NODE_SUITE.exitCode}` },
    { id: 'OFFSTATE_DB_GUARD', ok: gateById.OFFSTATE_DB_GUARD.exitCode === 0, detail: `exit=${gateById.OFFSTATE_DB_GUARD.exitCode}` },
    { id: 'FRONTEND_ROUTE_GUARD', ok: gateById.FRONTEND_ROUTE_GUARD.exitCode === 0, detail: `exit=${gateById.FRONTEND_ROUTE_GUARD.exitCode}` },
    { id: 'CONTRACT_INVENTORY', ok: gateById.CONTRACT_INVENTORY.exitCode === 0, detail: `exit=${gateById.CONTRACT_INVENTORY.exitCode}` },
    { id: 'TARGET_PROFILE', ok: gateById.TARGET_PROFILE.exitCode === 0, detail: `exit=${gateById.TARGET_PROFILE.exitCode}` },
    { id: 'COLD_START', ok: gateById.COLD_START.exitCode === 0, detail: `exit=${gateById.COLD_START.exitCode}` },
    { id: 'CORE_INVENTORY', ok: gateById.CORE_INVENTORY.exitCode === 0, detail: `exit=${gateById.CORE_INVENTORY.exitCode}` },
    { id: 'BINDING_SNAPSHOT', ok: gateById.BINDING_SNAPSHOT.exitCode === 0, detail: `exit=${gateById.BINDING_SNAPSHOT.exitCode}` },
    { id: 'PROVIDER_SELECTION', ok: gateById.PROVIDER_SELECTION.exitCode === 0, detail: `exit=${gateById.PROVIDER_SELECTION.exitCode}` },
    { id: 'CORE_ADAPTER', ok: gateById.CORE_ADAPTER.exitCode === 0, detail: `exit=${gateById.CORE_ADAPTER.exitCode}` },
    { id: 'PLUGIN_ADAPTER', ok: gateById.PLUGIN_ADAPTER.exitCode === 0, detail: `exit=${gateById.PLUGIN_ADAPTER.exitCode}` },
    { id: 'ROUTE_CACHE', ok: gateById.ROUTE_CACHE.exitCode === 0, detail: `exit=${gateById.ROUTE_CACHE.exitCode}` },
    { id: 'ROUTE_E2E', ok: gateById.ROUTE_E2E.exitCode === 0, detail: `exit=${gateById.ROUTE_E2E.exitCode}` },
    { id: 'ROUTE_RELEASE', ok: gateById.ROUTE_RELEASE.exitCode === 0, detail: `exit=${gateById.ROUTE_RELEASE.exitCode}` },
    { id: 'BINDING_CAS', ok: gateById.BINDING_CAS.exitCode === 0, detail: `exit=${gateById.BINDING_CAS.exitCode}` },
    { id: 'ROUTE_POLICY', ok: gateById.ROUTE_POLICY.exitCode === 0, detail: `exit=${gateById.ROUTE_POLICY.exitCode}` },
    { id: 'ROUTE_AVAILABILITY', ok: gateById.ROUTE_AVAILABILITY.exitCode === 0, detail: `exit=${gateById.ROUTE_AVAILABILITY.exitCode}` },
    { id: 'ROUTE_FALLBACK', ok: gateById.ROUTE_FALLBACK.exitCode === 0, detail: `exit=${gateById.ROUTE_FALLBACK.exitCode}` },
    { id: 'ROUTE_SCOPE', ok: gateById.ROUTE_SCOPE.exitCode === 0, detail: `exit=${gateById.ROUTE_SCOPE.exitCode}` },
    { id: 'INVOCATION_CONTRACT', ok: gateById.INVOCATION_CONTRACT.exitCode === 0, detail: `exit=${gateById.INVOCATION_CONTRACT.exitCode}` },
    { id: 'M01_EVIDENCE_PRESERVED', ok: preservedOk, detail: `files=${preservedEvidence.length}` },
    { id: 'M01_ADMISSION_VERIFY', ok: gateById.M01_ADMISSION_VERIFY.exitCode === 0, detail: `exit=${gateById.M01_ADMISSION_VERIFY.exitCode}` },
    { id: 'CATALOG_API_NOT_WIRED', ok: unwiredProblems.length === 0, detail: `qualifiedRefsOutsidePackage=${unwired.length} approvedSites=${UNWIRED_ALLOWED_SITES.reduce((total, site) => total + site.symbols.length, 0)} problems=${unwiredProblems.length}` },
    { id: 'ROUTE_CACHE_OWNS_BINDING_APIS', ok: wiringProblems.length === 0, detail: `wiredSymbols=${WIRED_BY_ROUTE_CACHE.length} problems=${wiringProblems.length}` },
    { id: 'INVOCATION_BRIDGE_FROZEN', ok: bridgeProblems.length === 0, detail: `sites=${INVOCATION_BRIDGE_SITES.length} problems=${bridgeProblems.length}` },
    { id: 'LEDGER_IDEMPOTENCY', ok: gateById.LEDGER_IDEMPOTENCY.exitCode === 0, detail: `exit=${gateById.LEDGER_IDEMPOTENCY.exitCode}` },
    { id: 'LEDGER_UNWIRED', ok: ledgerProblems.length === 0, detail: `symbols=${LEDGER_SYMBOLS.length} problems=${ledgerProblems.length}` },
    { id: 'READ_FALLBACK', ok: gateById.READ_FALLBACK.exitCode === 0, detail: `exit=${gateById.READ_FALLBACK.exitCode}` },
    { id: 'READ_FALLBACK_UNWIRED', ok: readFallbackProblems.length === 0, detail: `symbols=${READ_FALLBACK_SYMBOLS.length} problems=${readFallbackProblems.length}` },
    { id: 'EFFECT_TOKEN', ok: gateById.EFFECT_TOKEN.exitCode === 0, detail: `exit=${gateById.EFFECT_TOKEN.exitCode}` },
    { id: 'EFFECT_TOKEN_UNWIRED', ok: effectTokenProblems.length === 0, detail: `symbols=${EFFECT_TOKEN_SYMBOLS.length} problems=${effectTokenProblems.length}` },
    { id: 'RECONCILIATION', ok: gateById.RECONCILIATION.exitCode === 0, detail: `exit=${gateById.RECONCILIATION.exitCode}` },
    { id: 'RECONCILIATION_UNWIRED', ok: reconciliationProblems.length === 0, detail: `symbols=${RECONCILIATION_SYMBOLS.length} problems=${reconciliationProblems.length}` },
    { id: 'SCOPED_BREAKER', ok: gateById.SCOPED_BREAKER.exitCode === 0, detail: `exit=${gateById.SCOPED_BREAKER.exitCode}` },
    { id: 'SCOPED_BREAKER_UNWIRED', ok: scopedBreakerProblems.length === 0, detail: `symbols=${SCOPED_BREAKER_SYMBOLS.length} problems=${scopedBreakerProblems.length}` },
    { id: 'FAULT_MATRIX', ok: gateById.FAULT_MATRIX.exitCode === 0, detail: `exit=${gateById.FAULT_MATRIX.exitCode}` },
    { id: 'FAULT_MATRIX_UNWIRED', ok: faultMatrixProblems.length === 0, detail: `symbols=${FAULT_MATRIX_SYMBOLS.length} problems=${faultMatrixProblems.length}` },
    { id: 'E2E_MATRIX', ok: gateById.E2E_MATRIX.exitCode === 0, detail: `exit=${gateById.E2E_MATRIX.exitCode}` },
    { id: 'E2E_INTEGRATION_PACKAGE', ok: integration.ok, detail: integration.detail },
    { id: 'RECONCILING_STATE', ok: gateById.RECONCILING_STATE.exitCode === 0, detail: `exit=${gateById.RECONCILING_STATE.exitCode}` },
    { id: 'RECONCILING_STATE_UNWIRED', ok: reconcilingStateProblems.length === 0, detail: `symbols=${RECONCILING_STATE_SYMBOLS.length} problems=${reconcilingStateProblems.length}` },
    { id: 'LEDGER_IDENTITY', ok: gateById.LEDGER_IDENTITY.exitCode === 0, detail: `exit=${gateById.LEDGER_IDENTITY.exitCode}` },
    { id: 'LEDGER_IDENTITY_UNWIRED', ok: ledgerIdentityProblems.length === 0, detail: `symbols=${LEDGER_IDENTITY_SYMBOLS.length} problems=${ledgerIdentityProblems.length}` },
    { id: 'EFFECT_PROOF', ok: gateById.EFFECT_PROOF.exitCode === 0, detail: `exit=${gateById.EFFECT_PROOF.exitCode}` },
    { id: 'RECOVERY', ok: gateById.RECOVERY.exitCode === 0, detail: `exit=${gateById.RECOVERY.exitCode}` },
    { id: 'EFFECT_PROOF_UNWIRED', ok: effectProofProblems.length === 0, detail: `symbols=${EFFECT_PROOF_SYMBOLS.length} problems=${effectProofProblems.length}` },
    { id: 'RECOVERY_UNWIRED', ok: recoveryProblems.length === 0, detail: `symbols=${RECOVERY_SYMBOLS.length} problems=${recoveryProblems.length}` },
    { id: 'DESCRIPTOR_INDEX', ok: gateById.DESCRIPTOR_INDEX.exitCode === 0, detail: `exit=${gateById.DESCRIPTOR_INDEX.exitCode}` },
    { id: 'DESCRIPTOR_INDEX_UNWIRED', ok: capabilityIndexProblems.length === 0, detail: `symbols=${CAPABILITY_INDEX_SYMBOLS.length} problems=${capabilityIndexProblems.length}` },
    { id: 'DESCRIPTOR_REVISION', ok: gateById.DESCRIPTOR_REVISION.exitCode === 0, detail: `exit=${gateById.DESCRIPTOR_REVISION.exitCode}` },
    { id: 'DESCRIPTOR_REVISION_UNWIRED', ok: descriptorRevisionProblems.length === 0, detail: `symbols=${DESCRIPTOR_REVISION_SYMBOLS.length} problems=${descriptorRevisionProblems.length}` },
    { id: 'TASK_FILTER', ok: gateById.TASK_FILTER.exitCode === 0, detail: `exit=${gateById.TASK_FILTER.exitCode}` },
    { id: 'TASK_FILTER_UNWIRED', ok: taskFilterProblems.length === 0, detail: `symbols=${TASK_FILTER_SYMBOLS.length} problems=${taskFilterProblems.length}` },
    { id: 'TASK_RANKING', ok: gateById.TASK_RANKING.exitCode === 0, detail: `exit=${gateById.TASK_RANKING.exitCode}` },
    { id: 'TASK_RANKING_UNWIRED', ok: taskRankingProblems.length === 0, detail: `symbols=${TASK_RANKING_SYMBOLS.length} problems=${taskRankingProblems.length}` },
    { id: 'DETAIL_BUDGET', ok: gateById.DETAIL_BUDGET.exitCode === 0, detail: `exit=${gateById.DETAIL_BUDGET.exitCode}` },
    { id: 'DETAIL_BUDGET_UNWIRED', ok: detailBudgetProblems.length === 0, detail: `symbols=${DETAIL_BUDGET_SYMBOLS.length} problems=${detailBudgetProblems.length}` },
    { id: 'DETAIL_BUDGET_CONSUMER', ok: detailConsumerProblems.length === 0, detail: `symbols=${DETAIL_BUDGET_CONSUMED_SYMBOLS.length} problems=${detailConsumerProblems.length}` },
    { id: 'AGENT_CONTEXT', ok: gateById.AGENT_CONTEXT.exitCode === 0, detail: `exit=${gateById.AGENT_CONTEXT.exitCode}` },
    { id: 'AGENT_CONTEXT_UNWIRED', ok: agentContextProblems.length === 0, detail: `symbols=${AGENT_CONTEXT_SYMBOLS.length} problems=${agentContextProblems.length}` },
    { id: 'SCALE_BENCH', ok: gateById.SCALE_BENCH.exitCode === 0, detail: `exit=${gateById.SCALE_BENCH.exitCode}` },
    { id: 'RETRIEVAL_CUTOVER', ok: gateById.RETRIEVAL_CUTOVER.exitCode === 0, detail: `exit=${gateById.RETRIEVAL_CUTOVER.exitCode}` },
    { id: 'RETRIEVAL_CUTOVER_UNWIRED', ok: cutoverProblems.length === 0, detail: `symbols=${CUTOVER_SYMBOLS.length} problems=${cutoverProblems.length}` },
    { id: 'PREAUTH_ORDER', ok: gateById.PREAUTH_ORDER.exitCode === 0, detail: `exit=${gateById.PREAUTH_ORDER.exitCode}` },
    { id: 'SCHEMA_CACHE', ok: gateById.SCHEMA_CACHE.exitCode === 0, detail: `exit=${gateById.SCHEMA_CACHE.exitCode}` },
    { id: 'EXACT_ROUTE', ok: gateById.EXACT_ROUTE.exitCode === 0, detail: `exit=${gateById.EXACT_ROUTE.exitCode}` },
    { id: 'QUALITY_BENCH', ok: gateById.QUALITY_BENCH.exitCode === 0, detail: `exit=${gateById.QUALITY_BENCH.exitCode}` },
    { id: 'LIFECYCLE_STATES', ok: gateById.LIFECYCLE_STATES.exitCode === 0, detail: `exit=${gateById.LIFECYCLE_STATES.exitCode}` },
    { id: 'PLUGIN_METADATA', ok: gateById.PLUGIN_METADATA.exitCode === 0, detail: `exit=${gateById.PLUGIN_METADATA.exitCode}` },
    { id: 'EXECUTE_ON_DEMAND', ok: gateById.EXECUTE_ON_DEMAND.exitCode === 0, detail: `exit=${gateById.EXECUTE_ON_DEMAND.exitCode}` },
    { id: 'IDLE_RECLAIM', ok: gateById.IDLE_RECLAIM.exitCode === 0, detail: `exit=${gateById.IDLE_RECLAIM.exitCode}` },
    { id: 'HOT_RESIDENCY', ok: gateById.HOT_RESIDENCY.exitCode === 0, detail: `exit=${gateById.HOT_RESIDENCY.exitCode}` },
    { id: 'RELEASE_LEAKS', ok: gateById.RELEASE_LEAKS.exitCode === 0, detail: `exit=${gateById.RELEASE_LEAKS.exitCode}` },
    { id: 'COLD_BASELINE', ok: gateById.COLD_BASELINE.exitCode === 0, detail: `exit=${gateById.COLD_BASELINE.exitCode}` },
    { id: 'HOST_ISOLATION', ok: gateById.HOST_ISOLATION.exitCode === 0, detail: `exit=${gateById.HOST_ISOLATION.exitCode}` },
    { id: 'RESOURCE_GOVERNANCE', ok: gateById.RESOURCE_GOVERNANCE.exitCode === 0, detail: `exit=${gateById.RESOURCE_GOVERNANCE.exitCode}` },
    { id: 'EVENT_SUBSCRIPTIONS', ok: gateById.EVENT_SUBSCRIPTIONS.exitCode === 0, detail: `exit=${gateById.EVENT_SUBSCRIPTIONS.exitCode}` },
    { id: 'EVENTING_UNWIRED', ok: eventingProblems.length === 0, detail: `symbols=${EVENTING_SYMBOLS.length} problems=${eventingProblems.length}` },
    { id: 'BACKPRESSURE', ok: gateById.BACKPRESSURE.exitCode === 0, detail: `exit=${gateById.BACKPRESSURE.exitCode}` },
    { id: 'BACKPRESSURE_UNWIRED', ok: backpressureProblems.length === 0, detail: `symbols=${BACKPRESSURE_SYMBOLS.length} problems=${backpressureProblems.length}` },
    { id: 'QUOTA_SCHEMA', ok: gateById.QUOTA_SCHEMA.exitCode === 0, detail: `exit=${gateById.QUOTA_SCHEMA.exitCode}` },
    { id: 'QUOTA_UNWIRED', ok: quotaProblems.length === 0, detail: `symbols=${QUOTA_SYMBOLS.length} problems=${quotaProblems.length}` },
    { id: 'QUOTA_PROFILES', ok: gateById.QUOTA_PROFILES.exitCode === 0, detail: `exit=${gateById.QUOTA_PROFILES.exitCode}` },
    { id: 'PROFILES_UNWIRED', ok: profileProblems.length === 0, detail: `symbols=${PROFILE_SYMBOLS.length} problems=${profileProblems.length}` },
    { id: 'EXPERIMENT_GOVERNOR', ok: gateById.EXPERIMENT_GOVERNOR.exitCode === 0, detail: `exit=${gateById.EXPERIMENT_GOVERNOR.exitCode}` },
    { id: 'EXPERIMENT_UNWIRED', ok: experimentProblems.length === 0, detail: `symbols=${EXPERIMENT_SYMBOLS.length} problems=${experimentProblems.length}` },
    { id: 'STRESS_INJECTION', ok: gateById.STRESS_INJECTION.exitCode === 0, detail: `exit=${gateById.STRESS_INJECTION.exitCode}` },
    { id: 'SOAK_VERIFY', ok: gateById.SOAK_VERIFY.exitCode === 0, detail: `exit=${gateById.SOAK_VERIFY.exitCode}` },
    { id: 'CPU_QUOTA', ok: gateById.CPU_QUOTA.exitCode === 0, detail: `exit=${gateById.CPU_QUOTA.exitCode}` },
    { id: 'CPUQUOTA_UNWIRED', ok: cpuQuotaProblems.length === 0, detail: `symbols=${CPUQUOTA_SYMBOLS.length} problems=${cpuQuotaProblems.length}` },
    { id: 'MEMORY_QUOTA', ok: gateById.MEMORY_QUOTA.exitCode === 0, detail: `exit=${gateById.MEMORY_QUOTA.exitCode}` },
    { id: 'MEMQUOTA_UNWIRED', ok: memQuotaProblems.length === 0, detail: `symbols=${MEMQUOTA_SYMBOLS.length} problems=${memQuotaProblems.length}` },
    { id: 'JOB_BUDGET', ok: gateById.JOB_BUDGET.exitCode === 0, detail: `exit=${gateById.JOB_BUDGET.exitCode}` },
    { id: 'JOBBUDGET_UNWIRED', ok: jobBudgetProblems.length === 0, detail: `symbols=${JOBBUDGET_SYMBOLS.length} problems=${jobBudgetProblems.length}` },
    { id: 'PLATFORM_QUOTA', ok: gateById.PLATFORM_QUOTA.exitCode === 0, detail: `exit=${gateById.PLATFORM_QUOTA.exitCode}` },
    { id: 'PLATFORM_UNWIRED', ok: platformProblems.length === 0, detail: `symbols=${PLATFORM_SYMBOLS.length} problems=${platformProblems.length}` },
    { id: 'NET_BUDGET', ok: gateById.NET_BUDGET.exitCode === 0, detail: `exit=${gateById.NET_BUDGET.exitCode}` },
    { id: 'NETBUDGET_UNWIRED', ok: netBudgetProblems.length === 0, detail: `symbols=${NETBUDGET_SYMBOLS.length} problems=${netBudgetProblems.length}` },
    { id: 'RATE_LIMIT', ok: gateById.RATE_LIMIT.exitCode === 0, detail: `exit=${gateById.RATE_LIMIT.exitCode}` },
    { id: 'RATELIMIT_UNWIRED', ok: rateLimitProblems.length === 0, detail: `symbols=${RATELIMIT_SYMBOLS.length} problems=${rateLimitProblems.length}` },
    { id: 'GAP_REPORT', ok: gateById.GAP_REPORT.exitCode === 0, detail: `exit=${gateById.GAP_REPORT.exitCode}` },
    { id: 'GAP_UNWIRED', ok: gapProblems.length === 0, detail: `symbols=${GAP_SYMBOLS.length} problems=${gapProblems.length}` },
    { id: 'ARTIFACT_IDENTITY', ok: gateById.ARTIFACT_IDENTITY.exitCode === 0, detail: `exit=${gateById.ARTIFACT_IDENTITY.exitCode}` },
    { id: 'ARTIFACT_UNWIRED', ok: artifactProblems.length === 0, detail: `symbols=${ARTIFACT_SYMBOLS.length} problems=${artifactProblems.length}` },
    { id: 'BUILD_SANDBOX', ok: gateById.BUILD_SANDBOX.exitCode === 0, detail: `exit=${gateById.BUILD_SANDBOX.exitCode}` },
    { id: 'BUILD_UNWIRED', ok: buildProblems.length === 0, detail: `symbols=${BUILD_SYMBOLS.length} problems=${buildProblems.length}` },
    { id: 'WORKSPACE_GUARD', ok: gateById.WORKSPACE_GUARD.exitCode === 0, detail: `exit=${gateById.WORKSPACE_GUARD.exitCode}` },
    { id: 'WORKSPACE_UNWIRED', ok: workspaceProblems.length === 0, detail: `symbols=${WORKSPACE_SYMBOLS.length} problems=${workspaceProblems.length}` },
    { id: 'SECURITY_AUDIT', ok: gateById.SECURITY_AUDIT.exitCode === 0, detail: `exit=${gateById.SECURITY_AUDIT.exitCode}` },
    { id: 'AUDIT_UNWIRED', ok: auditProblems.length === 0, detail: `symbols=${AUDIT_SYMBOLS.length} problems=${auditProblems.length}` },
    { id: 'HARNESS_UNWIRED', ok: harnessProblems.length === 0, detail: `symbols=${HARNESS_SYMBOLS.length} problems=${harnessProblems.length}` },
    { id: 'WORKFLOW_UNWIRED', ok: workflowProblems.length === 0, detail: `symbols=${WORKFLOW_SYMBOLS.length} problems=${workflowProblems.length}` },
    { id: 'PUBLISH_UNWIRED', ok: publishProblems.length === 0, detail: `symbols=${PUBLISH_SYMBOLS.length} problems=${publishProblems.length}` },
    { id: 'CANDIDATE_UNWIRED', ok: candidateProblems.length === 0, detail: `symbols=${CANDIDATE_SYMBOLS.length} problems=${candidateProblems.length}` },
    { id: 'CHAIN_UNWIRED', ok: chainProblems.length === 0, detail: `symbols=${CHAIN_SYMBOLS.length} problems=${chainProblems.length}` },
    { id: 'GENERATION_UNWIRED', ok: generationProblems.length === 0, detail: `symbols=${GENERATION_SYMBOLS.length} problems=${generationProblems.length}` },
    { id: 'PERMISSION_UNWIRED', ok: permissionProblems.length === 0, detail: `symbols=${PERMISSION_SYMBOLS.length} problems=${permissionProblems.length}` },
    { id: 'REPLAY_UNWIRED', ok: replayProblems.length === 0, detail: `symbols=${REPLAY_SYMBOLS.length} problems=${replayProblems.length}` },
    { id: 'INTENT_UNWIRED', ok: intentProblems.length === 0, detail: `symbols=${INTENT_SYMBOLS.length} problems=${intentProblems.length}` },
    { id: 'PROVENANCE_UNWIRED', ok: provenanceProblems.length === 0, detail: `symbols=${PROVENANCE_SYMBOLS.length} problems=${provenanceProblems.length}` },
    { id: 'CONFIRM_UNWIRED', ok: confirmProblems.length === 0, detail: `symbols=${CONFIRM_SYMBOLS.length} problems=${confirmProblems.length}` },
    { id: 'SETTING_UNWIRED', ok: settingProblems.length === 0, detail: `symbols=${SETTING_SYMBOLS.length} problems=${settingProblems.length}` },
    { id: 'INSPECT_UNWIRED', ok: inspectProblems.length === 0, detail: `symbols=${INSPECT_SYMBOLS.length} problems=${inspectProblems.length}` },
    { id: 'PLAN_UNWIRED', ok: planProblems.length === 0, detail: `symbols=${PLAN_SYMBOLS.length} problems=${planProblems.length}` },
    { id: 'STAGE_UNWIRED', ok: stageProblems.length === 0, detail: `symbols=${STAGE_SYMBOLS.length} problems=${stageProblems.length}` },
    { id: 'UNDO_UNWIRED', ok: undoProblems.length === 0, detail: `symbols=${UNDO_SYMBOLS.length} problems=${undoProblems.length}` },
    { id: 'ISOLATION_UNWIRED', ok: isolationProblems.length === 0, detail: `symbols=${ISOLATION_SYMBOLS.length} problems=${isolationProblems.length}` },
    { id: 'ECHO_EVIDENCE', ok: gateById.ECHO_EVIDENCE.exitCode === 0, detail: `exit=${gateById.ECHO_EVIDENCE.exitCode}` },
    { id: 'ECHO_UNWIRED', ok: echoProblems.length === 0, detail: `symbols=${ECHO_SYMBOLS.length} problems=${echoProblems.length}` },
    { id: 'M10_BOUNDARY', ok: gateById.M10_BOUNDARY.exitCode === 0, detail: `exit=${gateById.M10_BOUNDARY.exitCode}` },
    { id: 'BOUNDARY_UNWIRED', ok: boundaryProblems.length === 0, detail: `symbols=${BOUNDARY_SYMBOLS.length} problems=${boundaryProblems.length}` },
    { id: 'M10_LAZY_LOAD', ok: gateById.M10_LAZY_LOAD.exitCode === 0, detail: `exit=${gateById.M10_LAZY_LOAD.exitCode}` },
    { id: 'LOADER_UNWIRED', ok: loaderProblems.length === 0, detail: `symbols=${LOADER_SYMBOLS.length} problems=${loaderProblems.length}` },
    { id: 'M10_STYLE_PREVIEW', ok: gateById.M10_STYLE_PREVIEW.exitCode === 0, detail: `exit=${gateById.M10_STYLE_PREVIEW.exitCode}` },
    { id: 'PREVIEW_UNWIRED', ok: previewProblems.length === 0, detail: `symbols=${PREVIEW_SYMBOLS.length} problems=${previewProblems.length}` },
    { id: 'M10_LAYOUT_ACTIVATION', ok: gateById.M10_LAYOUT_ACTIVATION.exitCode === 0, detail: `exit=${gateById.M10_LAYOUT_ACTIVATION.exitCode}` },
    { id: 'ACTIVATION_UNWIRED', ok: activationProblems.length === 0, detail: `symbols=${ACTIVATION_SYMBOLS.length} problems=${activationProblems.length}` },
    { id: 'M10_ERROR_BOUNDARY', ok: gateById.M10_ERROR_BOUNDARY.exitCode === 0, detail: `exit=${gateById.M10_ERROR_BOUNDARY.exitCode}` },
    { id: 'M10_LIST_WINDOW', ok: gateById.M10_LIST_WINDOW.exitCode === 0, detail: `exit=${gateById.M10_LIST_WINDOW.exitCode}` },
    { id: 'M10_CATALOG_BENCH', ok: gateById.M10_CATALOG_BENCH.exitCode === 0, detail: `exit=${gateById.M10_CATALOG_BENCH.exitCode}` },
    { id: 'M10_SCENARIO', ok: gateById.M10_SCENARIO.exitCode === 0, detail: `exit=${gateById.M10_SCENARIO.exitCode}` },
    { id: 'M10_ROUTE_MANIFEST', ok: gateById.M10_ROUTE_MANIFEST.exitCode === 0, detail: `exit=${gateById.M10_ROUTE_MANIFEST.exitCode}` },
    { id: 'M10_PAGE_COST', ok: gateById.M10_PAGE_COST.exitCode === 0, detail: `exit=${gateById.M10_PAGE_COST.exitCode}` },
    { id: 'M10_COMPLEX_UI', ok: gateById.M10_COMPLEX_UI.exitCode === 0, detail: `exit=${gateById.M10_COMPLEX_UI.exitCode}` },
    { id: 'M10_RUNTIME_PROFILE', ok: gateById.M10_RUNTIME_PROFILE.exitCode === 0, detail: `exit=${gateById.M10_RUNTIME_PROFILE.exitCode}` },
    { id: 'M11_FLUTTER_BOUNDARY', ok: gateById.M11_FLUTTER_BOUNDARY.exitCode === 0, detail: `exit=${gateById.M11_FLUTTER_BOUNDARY.exitCode}` },
    { id: 'M11_MOBILE_NAVIGATION', ok: gateById.M11_MOBILE_NAVIGATION.exitCode === 0, detail: `exit=${gateById.M11_MOBILE_NAVIGATION.exitCode}` },
    { id: 'M11_STYLE_SNAPSHOT', ok: gateById.M11_STYLE_SNAPSHOT.exitCode === 0, detail: `exit=${gateById.M11_STYLE_SNAPSHOT.exitCode}` },
    { id: 'M11_PAGE_DISPOSAL', ok: gateById.M11_PAGE_DISPOSAL.exitCode === 0, detail: `exit=${gateById.M11_PAGE_DISPOSAL.exitCode}` },
    { id: 'M11_BACKGROUND_TRANSFER', ok: gateById.M11_BACKGROUND_TRANSFER.exitCode === 0, detail: `exit=${gateById.M11_BACKGROUND_TRANSFER.exitCode}` },
    { id: 'M11_PAGE_FALLBACK', ok: gateById.M11_PAGE_FALLBACK.exitCode === 0, detail: `exit=${gateById.M11_PAGE_FALLBACK.exitCode}` },
    { id: 'M11_FRAME_BUDGET', ok: gateById.M11_FRAME_BUDGET.exitCode === 0, detail: `exit=${gateById.M11_FRAME_BUDGET.exitCode}` },
    { id: 'M11_E2E_PACKAGE', ok: gateById.M11_E2E_PACKAGE.exitCode === 0, detail: `exit=${gateById.M11_E2E_PACKAGE.exitCode}` },
    { id: 'M11_HOT_UPDATE', ok: gateById.M11_HOT_UPDATE.exitCode === 0, detail: `exit=${gateById.M11_HOT_UPDATE.exitCode}` },
    { id: 'M11_PLUGIN_FRAME_BENCH', ok: gateById.M11_PLUGIN_FRAME_BENCH.exitCode === 0, detail: `exit=${gateById.M11_PLUGIN_FRAME_BENCH.exitCode}` },
    { id: 'M11_IOS_BACKGROUND', ok: gateById.M11_IOS_BACKGROUND.exitCode === 0, detail: `exit=${gateById.M11_IOS_BACKGROUND.exitCode}` },
    { id: 'M11_RUNTIME_LOCK', ok: gateById.M11_RUNTIME_LOCK.exitCode === 0, detail: `exit=${gateById.M11_RUNTIME_LOCK.exitCode}` },
    { id: 'M12_OWNER_TABLE', ok: gateById.M12_OWNER_TABLE.exitCode === 0, detail: `exit=${gateById.M12_OWNER_TABLE.exitCode}` },
    { id: 'M12_REMOTE_COMMAND', ok: gateById.M12_REMOTE_COMMAND.exitCode === 0, detail: `exit=${gateById.M12_REMOTE_COMMAND.exitCode}` },
    { id: 'M12_DEVICE_DISPATCH', ok: gateById.M12_DEVICE_DISPATCH.exitCode === 0, detail: `exit=${gateById.M12_DEVICE_DISPATCH.exitCode}` },
    { id: 'M12_EXECUTION_RECEIPT', ok: gateById.M12_EXECUTION_RECEIPT.exitCode === 0, detail: `exit=${gateById.M12_EXECUTION_RECEIPT.exitCode}` },
    { id: 'M12_WAITING_DEVICE', ok: gateById.M12_WAITING_DEVICE.exitCode === 0, detail: `exit=${gateById.M12_WAITING_DEVICE.exitCode}` },
    { id: 'M12_LEASE_EPOCH', ok: gateById.M12_LEASE_EPOCH.exitCode === 0, detail: `exit=${gateById.M12_LEASE_EPOCH.exitCode}` },
    { id: 'M12_PARTITION_SIM', ok: gateById.M12_PARTITION_SIM.exitCode === 0, detail: `exit=${gateById.M12_PARTITION_SIM.exitCode}` },
    { id: 'M12_CONTRACT_E2E', ok: gateById.M12_CONTRACT_E2E.exitCode === 0, detail: `exit=${gateById.M12_CONTRACT_E2E.exitCode}` },
    { id: 'M12_ACK_STAGE', ok: gateById.M12_ACK_STAGE.exitCode === 0, detail: `exit=${gateById.M12_ACK_STAGE.exitCode}` },
    { id: 'M12_REDELIVERY', ok: gateById.M12_REDELIVERY.exitCode === 0, detail: `exit=${gateById.M12_REDELIVERY.exitCode}` },
    { id: 'M12_SURFACE_IDENTITY', ok: gateById.M12_SURFACE_IDENTITY.exitCode === 0, detail: `exit=${gateById.M12_SURFACE_IDENTITY.exitCode}` },
    { id: 'M12_CENTER_FAILOVER', ok: gateById.M12_CENTER_FAILOVER.exitCode === 0, detail: `exit=${gateById.M12_CENTER_FAILOVER.exitCode}` },
    { id: 'M13_MEMORY_EVOLUTION', ok: gateById.M13_MEMORY_EVOLUTION.exitCode === 0, detail: `exit=${gateById.M13_MEMORY_EVOLUTION.exitCode}` },
    { id: 'M13_EVOLUTION_INTENT', ok: gateById.M13_EVOLUTION_INTENT.exitCode === 0, detail: `exit=${gateById.M13_EVOLUTION_INTENT.exitCode}` },
    { id: 'M13_TASK_EXPERIENCE', ok: gateById.M13_TASK_EXPERIENCE.exitCode === 0, detail: `exit=${gateById.M13_TASK_EXPERIENCE.exitCode}` },
    { id: 'M13_VERIFY_STATE', ok: gateById.M13_VERIFY_STATE.exitCode === 0, detail: `exit=${gateById.M13_VERIFY_STATE.exitCode}` },
    { id: 'M13_IMPROVEMENT_PROPOSAL', ok: gateById.M13_IMPROVEMENT_PROPOSAL.exitCode === 0, detail: `exit=${gateById.M13_IMPROVEMENT_PROPOSAL.exitCode}` },
    { id: 'M13_DEFECT_AGGREGATION', ok: gateById.M13_DEFECT_AGGREGATION.exitCode === 0, detail: `exit=${gateById.M13_DEFECT_AGGREGATION.exitCode}` },
    { id: 'M13_EVOLUTION_GATE', ok: gateById.M13_EVOLUTION_GATE.exitCode === 0, detail: `exit=${gateById.M13_EVOLUTION_GATE.exitCode}` },
    { id: 'M13_EVOLUTION_LOOP', ok: gateById.M13_EVOLUTION_LOOP.exitCode === 0, detail: `exit=${gateById.M13_EVOLUTION_LOOP.exitCode}` },
    { id: 'M13_SOURCE_MARKERS', ok: gateById.M13_SOURCE_MARKERS.exitCode === 0, detail: `exit=${gateById.M13_SOURCE_MARKERS.exitCode}` },
    { id: 'M13_FALSIFICATION', ok: gateById.M13_FALSIFICATION.exitCode === 0, detail: `exit=${gateById.M13_FALSIFICATION.exitCode}` },
    { id: 'M13_PREFERENCE_GOAL', ok: gateById.M13_PREFERENCE_GOAL.exitCode === 0, detail: `exit=${gateById.M13_PREFERENCE_GOAL.exitCode}` },
    { id: 'M14_CAMPAIGN_IDENTITY', ok: gateById.M14_CAMPAIGN_IDENTITY.exitCode === 0, detail: `exit=${gateById.M14_CAMPAIGN_IDENTITY.exitCode}` },
    { id: 'M14_CAMPAIGN_PROTOCOL', ok: gateById.M14_CAMPAIGN_PROTOCOL.exitCode === 0, detail: `exit=${gateById.M14_CAMPAIGN_PROTOCOL.exitCode}` },
    { id: 'M14_STEP_RUNNER', ok: gateById.M14_STEP_RUNNER.exitCode === 0, detail: `exit=${gateById.M14_STEP_RUNNER.exitCode}` },
    { id: 'M14_RESUME_ELIGIBILITY', ok: gateById.M14_RESUME_ELIGIBILITY.exitCode === 0, detail: `exit=${gateById.M14_RESUME_ELIGIBILITY.exitCode}` },
    { id: 'M14_BUDGET_PAUSE', ok: gateById.M14_BUDGET_PAUSE.exitCode === 0, detail: `exit=${gateById.M14_BUDGET_PAUSE.exitCode}` },
    { id: 'M14_RECONCILIATION', ok: gateById.M14_RECONCILIATION.exitCode === 0, detail: `exit=${gateById.M14_RECONCILIATION.exitCode}` },
    { id: 'M14_CAMPAIGN_CONCURRENCY', ok: gateById.M14_CAMPAIGN_CONCURRENCY.exitCode === 0, detail: `exit=${gateById.M14_CAMPAIGN_CONCURRENCY.exitCode}` },
    { id: 'M14_CAMPAIGN_ACCEPTANCE', ok: gateById.M14_CAMPAIGN_ACCEPTANCE.exitCode === 0, detail: `exit=${gateById.M14_CAMPAIGN_ACCEPTANCE.exitCode}` },
    { id: 'M14_TASK_DEDUPE', ok: gateById.M14_TASK_DEDUPE.exitCode === 0, detail: `exit=${gateById.M14_TASK_DEDUPE.exitCode}` },
    { id: 'M14_CAMPAIGN_WINDOW', ok: gateById.M14_CAMPAIGN_WINDOW.exitCode === 0, detail: `exit=${gateById.M14_CAMPAIGN_WINDOW.exitCode}` },
    { id: 'M14_IDLE_PREEMPTION', ok: gateById.M14_IDLE_PREEMPTION.exitCode === 0, detail: `exit=${gateById.M14_IDLE_PREEMPTION.exitCode}` },
    { id: 'M15_EVOLUTION_DOMAIN', ok: gateById.M15_EVOLUTION_DOMAIN.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_DOMAIN.exitCode}` },
    { id: 'M15_EVOLUTION_STATE', ok: gateById.M15_EVOLUTION_STATE.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_STATE.exitCode}` },
    { id: 'M15_EVOLUTION_RANKING', ok: gateById.M15_EVOLUTION_RANKING.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_RANKING.exitCode}` },
    { id: 'M15_EVOLUTION_SNAPSHOT', ok: gateById.M15_EVOLUTION_SNAPSHOT.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_SNAPSHOT.exitCode}` },
    { id: 'M15_EVOLUTION_BUILDER', ok: gateById.M15_EVOLUTION_BUILDER.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_BUILDER.exitCode}` },
    { id: 'M15_EVOLUTION_BUDGET', ok: gateById.M15_EVOLUTION_BUDGET.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_BUDGET.exitCode}` },
    { id: 'M15_EVOLUTION_E2E', ok: gateById.M15_EVOLUTION_E2E.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_E2E.exitCode}` },
    { id: 'M15_EVOLUTION_CONTROLLER', ok: gateById.M15_EVOLUTION_CONTROLLER.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_CONTROLLER.exitCode}` },
    { id: 'M15_EVOLUTION_AUTHZ', ok: gateById.M15_EVOLUTION_AUTHZ.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_AUTHZ.exitCode}` },
    { id: 'M15_EVOLUTION_TARGET', ok: gateById.M15_EVOLUTION_TARGET.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_TARGET.exitCode}` },
    { id: 'M15_EVOLUTION_STOP', ok: gateById.M15_EVOLUTION_STOP.exitCode === 0, detail: `exit=${gateById.M15_EVOLUTION_STOP.exitCode}` },
    { id: 'M16_BENCH_SUITE', ok: gateById.M16_BENCH_SUITE.exitCode === 0, detail: `exit=${gateById.M16_BENCH_SUITE.exitCode}` },
    { id: 'M16_KNOWLEDGE_ADAPTER', ok: gateById.M16_KNOWLEDGE_ADAPTER.exitCode === 0, detail: `exit=${gateById.M16_KNOWLEDGE_ADAPTER.exitCode}` },
    { id: 'M16_TRIAL_PAIRING', ok: gateById.M16_TRIAL_PAIRING.exitCode === 0, detail: `exit=${gateById.M16_TRIAL_PAIRING.exitCode}` },
    { id: 'M16_HIDDEN_BOUNDARY', ok: gateById.M16_HIDDEN_BOUNDARY.exitCode === 0, detail: `exit=${gateById.M16_HIDDEN_BOUNDARY.exitCode}` },
    { id: 'M16_EVAL_VECTOR', ok: gateById.M16_EVAL_VECTOR.exitCode === 0, detail: `exit=${gateById.M16_EVAL_VECTOR.exitCode}` },
    { id: 'M16_SIDE_EFFECT_SIM', ok: gateById.M16_SIDE_EFFECT_SIM.exitCode === 0, detail: `exit=${gateById.M16_SIDE_EFFECT_SIM.exitCode}` },
    { id: 'M16_ADVERSARIAL', ok: gateById.M16_ADVERSARIAL.exitCode === 0, detail: `exit=${gateById.M16_ADVERSARIAL.exitCode}` },
    { id: 'M16_EVALUATOR_BUNDLE', ok: gateById.M16_EVALUATOR_BUNDLE.exitCode === 0, detail: `exit=${gateById.M16_EVALUATOR_BUNDLE.exitCode}` },
    { id: 'M16_EVAL_DECOUPLING', ok: gateById.M16_EVAL_DECOUPLING.exitCode === 0, detail: `exit=${gateById.M16_EVAL_DECOUPLING.exitCode}` },
    { id: 'M16_ISOLATED_RUNNER', ok: gateById.M16_ISOLATED_RUNNER.exitCode === 0, detail: `exit=${gateById.M16_ISOLATED_RUNNER.exitCode}` },
    { id: 'M16_EVAL_NOISE', ok: gateById.M16_EVAL_NOISE.exitCode === 0, detail: `exit=${gateById.M16_EVAL_NOISE.exitCode}` },
    { id: 'M16_EVAL_GENERATOR', ok: gateById.M16_EVAL_GENERATOR.exitCode === 0, detail: `exit=${gateById.M16_EVAL_GENERATOR.exitCode}` },
    { id: 'M16_DOMAIN_ADAPTERS', ok: gateById.M16_DOMAIN_ADAPTERS.exitCode === 0, detail: `exit=${gateById.M16_DOMAIN_ADAPTERS.exitCode}` },
    { id: 'M17_PROMOTION_DECISION', ok: gateById.M17_PROMOTION_DECISION.exitCode === 0, detail: `exit=${gateById.M17_PROMOTION_DECISION.exitCode}` },
    { id: 'M17_PROMOTION_OBSERVATION', ok: gateById.M17_PROMOTION_OBSERVATION.exitCode === 0, detail: `exit=${gateById.M17_PROMOTION_OBSERVATION.exitCode}` },
    { id: 'M17_CHAMPION_SWITCH', ok: gateById.M17_CHAMPION_SWITCH.exitCode === 0, detail: `exit=${gateById.M17_CHAMPION_SWITCH.exitCode}` },
    { id: 'M17_PROMOTION_REGRESSION', ok: gateById.M17_PROMOTION_REGRESSION.exitCode === 0, detail: `exit=${gateById.M17_PROMOTION_REGRESSION.exitCode}` },
    { id: 'M17_PROMOTION_STATUS', ok: gateById.M17_PROMOTION_STATUS.exitCode === 0, detail: `exit=${gateById.M17_PROMOTION_STATUS.exitCode}` },
    { id: 'M17_PROMOTION_ENTRY', ok: gateById.M17_PROMOTION_ENTRY.exitCode === 0, detail: `exit=${gateById.M17_PROMOTION_ENTRY.exitCode}` },
    { id: 'M17_INTERRUPT_RECOVERY', ok: gateById.M17_INTERRUPT_RECOVERY.exitCode === 0, detail: `exit=${gateById.M17_INTERRUPT_RECOVERY.exitCode}` },
    { id: 'M17_PROMOTION_DRILL', ok: gateById.M17_PROMOTION_DRILL.exitCode === 0, detail: `exit=${gateById.M17_PROMOTION_DRILL.exitCode}` },
    { id: 'M17_PROMOTION_EVIDENCE', ok: gateById.M17_PROMOTION_EVIDENCE.exitCode === 0, detail: `exit=${gateById.M17_PROMOTION_EVIDENCE.exitCode}` },
    { id: 'M17_PROVIDER_CANARY', ok: gateById.M17_PROVIDER_CANARY.exitCode === 0, detail: `exit=${gateById.M17_PROVIDER_CANARY.exitCode}` },
    { id: 'M17_NO_FALLBACK_FUSE', ok: gateById.M17_NO_FALLBACK_FUSE.exitCode === 0, detail: `exit=${gateById.M17_NO_FALLBACK_FUSE.exitCode}` },
    { id: 'M18_META_POLICY', ok: gateById.M18_META_POLICY.exitCode === 0, detail: `exit=${gateById.M18_META_POLICY.exitCode}` },
    { id: 'M18_META_TRACE', ok: gateById.M18_META_TRACE.exitCode === 0, detail: `exit=${gateById.M18_META_TRACE.exitCode}` },
    { id: 'M18_META_SEARCH', ok: gateById.M18_META_SEARCH.exitCode === 0, detail: `exit=${gateById.M18_META_SEARCH.exitCode}` },
    { id: 'M18_META_AB', ok: gateById.M18_META_AB.exitCode === 0, detail: `exit=${gateById.M18_META_AB.exitCode}` },
    { id: 'M18_GAP_BUDGET', ok: gateById.M18_GAP_BUDGET.exitCode === 0, detail: `exit=${gateById.M18_GAP_BUDGET.exitCode}` },
    { id: 'M18_SCALE_MATRIX', ok: gateById.M18_SCALE_MATRIX.exitCode === 0, detail: `exit=${gateById.M18_SCALE_MATRIX.exitCode}` },
    { id: 'M18_SCENARIOS', ok: gateById.M18_SCENARIOS.exitCode === 0, detail: `exit=${gateById.M18_SCENARIOS.exitCode}` },
    { id: 'M18_RELEASE_EVIDENCE', ok: gateById.M18_RELEASE_EVIDENCE.exitCode === 0, detail: `exit=${gateById.M18_RELEASE_EVIDENCE.exitCode}` },
    { id: 'M18_BUDGET_LEDGER', ok: gateById.M18_BUDGET_LEDGER.exitCode === 0, detail: `exit=${gateById.M18_BUDGET_LEDGER.exitCode}` },
    { id: 'M18_HOLDOUT', ok: gateById.M18_HOLDOUT.exitCode === 0, detail: `exit=${gateById.M18_HOLDOUT.exitCode}` },
    { id: 'M18_SMALL_PLUGIN_PERF', ok: gateById.M18_SMALL_PLUGIN_PERF.exitCode === 0, detail: `exit=${gateById.M18_SMALL_PLUGIN_PERF.exitCode}` },
    { id: 'M18_COVERAGE', ok: gateById.M18_COVERAGE.exitCode === 0, detail: `exit=${gateById.M18_COVERAGE.exitCode}` },
    { id: 'T01_TRUST_IDENTITY', ok: gateById.T01_TRUST_IDENTITY.exitCode === 0, detail: `exit=${gateById.T01_TRUST_IDENTITY.exitCode}` },
    { id: 'T01_TRUST_IDENTITY_ATTACK', ok: gateById.T01_TRUST_IDENTITY_ATTACK.exitCode === 0, detail: `exit=${gateById.T01_TRUST_IDENTITY_ATTACK.exitCode}` },
    { id: 'T02_AUDIT_CHAIN', ok: gateById.T02_AUDIT_CHAIN.exitCode === 0, detail: `exit=${gateById.T02_AUDIT_CHAIN.exitCode}` },
    { id: 'T02_AUDIT_CHAIN_ATTACK', ok: gateById.T02_AUDIT_CHAIN_ATTACK.exitCode === 0, detail: `exit=${gateById.T02_AUDIT_CHAIN_ATTACK.exitCode}` },
    { id: 'T03_HOST_ISOLATION', ok: gateById.T03_HOST_ISOLATION.exitCode === 0, detail: `exit=${gateById.T03_HOST_ISOLATION.exitCode}` },
    { id: 'T03_HOST_ISOLATION_ATTACK', ok: gateById.T03_HOST_ISOLATION_ATTACK.exitCode === 0, detail: `exit=${gateById.T03_HOST_ISOLATION_ATTACK.exitCode}` },
    { id: 'T04_SERVICE_GRAPH', ok: gateById.T04_SERVICE_GRAPH.exitCode === 0, detail: `exit=${gateById.T04_SERVICE_GRAPH.exitCode}` },
    { id: 'T04_SERVICE_GRAPH_ATTACK', ok: gateById.T04_SERVICE_GRAPH_ATTACK.exitCode === 0, detail: `exit=${gateById.T04_SERVICE_GRAPH_ATTACK.exitCode}` },
    { id: 'T05_PROVIDER_CATALOG', ok: gateById.T05_PROVIDER_CATALOG.exitCode === 0, detail: `exit=${gateById.T05_PROVIDER_CATALOG.exitCode}` },
    { id: 'T05_PROVIDER_CATALOG_ATTACK', ok: gateById.T05_PROVIDER_CATALOG_ATTACK.exitCode === 0, detail: `exit=${gateById.T05_PROVIDER_CATALOG_ATTACK.exitCode}` },
    { id: 'T06_HOSTAPI_MINIMAL', ok: gateById.T06_HOSTAPI_MINIMAL.exitCode === 0, detail: `exit=${gateById.T06_HOSTAPI_MINIMAL.exitCode}` },
    { id: 'T06_HOSTAPI_MINIMAL_ATTACK', ok: gateById.T06_HOSTAPI_MINIMAL_ATTACK.exitCode === 0, detail: `exit=${gateById.T06_HOSTAPI_MINIMAL_ATTACK.exitCode}` },
    { id: 'T07_LEDGER_OWNERSHIP', ok: gateById.T07_LEDGER_OWNERSHIP.exitCode === 0, detail: `exit=${gateById.T07_LEDGER_OWNERSHIP.exitCode}` },
    { id: 'T07_LEDGER_OWNERSHIP_ATTACK', ok: gateById.T07_LEDGER_OWNERSHIP_ATTACK.exitCode === 0, detail: `exit=${gateById.T07_LEDGER_OWNERSHIP_ATTACK.exitCode}` },
    { id: 'T08_RUNTIME_HEALTH', ok: gateById.T08_RUNTIME_HEALTH.exitCode === 0, detail: `exit=${gateById.T08_RUNTIME_HEALTH.exitCode}` },
    { id: 'T08_RUNTIME_HEALTH_ATTACK', ok: gateById.T08_RUNTIME_HEALTH_ATTACK.exitCode === 0, detail: `exit=${gateById.T08_RUNTIME_HEALTH_ATTACK.exitCode}` },
    { id: 'T09_PACKAGE_TRUST', ok: gateById.T09_PACKAGE_TRUST.exitCode === 0, detail: `exit=${gateById.T09_PACKAGE_TRUST.exitCode}` },
    { id: 'T09_PACKAGE_TRUST_ATTACK', ok: gateById.T09_PACKAGE_TRUST_ATTACK.exitCode === 0, detail: `exit=${gateById.T09_PACKAGE_TRUST_ATTACK.exitCode}` },
    { id: 'T10_DEVICE_OWNERSHIP', ok: gateById.T10_DEVICE_OWNERSHIP.exitCode === 0, detail: `exit=${gateById.T10_DEVICE_OWNERSHIP.exitCode}` },
    { id: 'T10_DEVICE_OWNERSHIP_ATTACK', ok: gateById.T10_DEVICE_OWNERSHIP_ATTACK.exitCode === 0, detail: `exit=${gateById.T10_DEVICE_OWNERSHIP_ATTACK.exitCode}` },
    { id: 'T11_RELEASE_UPDATE', ok: gateById.T11_RELEASE_UPDATE.exitCode === 0, detail: `exit=${gateById.T11_RELEASE_UPDATE.exitCode}` },
    { id: 'T11_RELEASE_UPDATE_ATTACK', ok: gateById.T11_RELEASE_UPDATE_ATTACK.exitCode === 0, detail: `exit=${gateById.T11_RELEASE_UPDATE_ATTACK.exitCode}` },
    { id: 'T12_STORAGE_BOUNDARY', ok: gateById.T12_STORAGE_BOUNDARY.exitCode === 0, detail: `exit=${gateById.T12_STORAGE_BOUNDARY.exitCode}` },
    { id: 'T12_STORAGE_BOUNDARY_ATTACK', ok: gateById.T12_STORAGE_BOUNDARY_ATTACK.exitCode === 0, detail: `exit=${gateById.T12_STORAGE_BOUNDARY_ATTACK.exitCode}` },
  ]
  const { verdict, blockers } = computeVerdict(checks)
  const sources = packageSources(root)
  const admission = {
    schemaVersion: 1,
    stepId: 'M02-S08',
    generatedAt: new Date().toISOString(),
    sourceRevision: readSourceRevision(root),
    verdict,
    blockers,
    counts: { gates: gates.length, checks: checks.length, pinnedCases, unwiredSymbols: unwiredProblems.length },
    gates,
    checks,
    unwired,
    preservedEvidence,
    files: sources
  }
  const admissionPath = resolve(root, ADMISSION_PATH)
  writeFileSync(admissionPath, `${JSON.stringify(admission, null, 2)}\n`, 'utf8')
  const markdownPath = resolve(root, ADMISSION_MARKDOWN_PATH)
  writeFileSync(markdownPath, renderMarkdown(admission), 'utf8')
  const evidence = [
    ...sources,
    ...gates.map((gate) => ({ path: gate.log, sha256: gate.logSha256, bytes: statSync(resolve(root, gate.log)).size })),
    { path: ADMISSION_PATH, sha256: sha256File(admissionPath), bytes: statSync(admissionPath).size },
    { path: ADMISSION_MARKDOWN_PATH, sha256: sha256File(markdownPath), bytes: statSync(markdownPath).size }
  ]
  const deduped = new Map()
  for (const file of evidence) if (!deduped.has(file.path)) deduped.set(file.path, file)
  const files = [...deduped.values()].sort((left, right) => (left.path < right.path ? -1 : left.path > right.path ? 1 : 0))
  const manifest = {
    schemaVersion: 1,
    generatedAt: admission.generatedAt,
    sourceRevision: admission.sourceRevision,
    verdict: admission.verdict,
    blockers: admission.blockers,
    files
  }
  writeFileSync(resolve(root, MANIFEST_PATH), `${JSON.stringify(manifest, null, 2)}\n`, 'utf8')
  return { admission, manifest }
}

function readSourceRevision(root) {
  const result = spawnSync('git', ['rev-parse', 'HEAD'], { cwd: resolve(root), env: cleanEnv(), encoding: 'utf8' })
  return (result.stdout ?? '').trim() || 'unknown'
}

function main() {
  const verify = process.argv.includes('--verify')
  try {
    if (verify) {
      const result = verifyManifest(repoRoot, MANIFEST_PATH)
      for (const mismatch of result.mismatches) process.stdout.write(`MISMATCH ${mismatch}\n`)
      process.stdout.write(`verify=${result.ok} manifest=${resolve(repoRoot, MANIFEST_PATH)} files=${result.files}\n`)
      if (!result.ok) process.exit(20)
      return
    }
    const { admission, manifest } = buildAdmission(repoRoot)
    process.stdout.write(`verdict=${admission.verdict}\n`)
    for (const blocker of admission.blockers) process.stdout.write(`BLOCKER ${blocker}\n`)
    process.stdout.write(`admission=${resolve(repoRoot, ADMISSION_PATH)}\nmanifest=${resolve(repoRoot, MANIFEST_PATH)} files=${manifest.files.length}\n`)
    process.stdout.write(`counts=${JSON.stringify(admission.counts)}\n`)
    if (process.argv.includes('--require-ready') && admission.verdict !== 'READY_FOR_APPROVAL') process.exit(22)
  } catch (error) {
    process.stderr.write(`${error.stack ?? error.message}\n`)
    if (error.cause) process.stderr.write(`cause: ${error.cause.stack ?? error.cause.message ?? error.cause}\n`)
    process.exit(20)
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) main()
