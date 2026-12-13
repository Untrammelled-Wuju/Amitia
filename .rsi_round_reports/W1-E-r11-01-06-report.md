# W1-E 报告（R11-01 / R11-06）

工作卡：R11-01 Skill 连续晋升、更新与回退；R11-06 状态恢复、候选晋升补偿与多模块绑定
状态：已接入待验证（本卡范围真实链路测试全绿；全仓收口依赖并行伙伴对主工作树的改动落盘后统一复跑）
旧卡或需求：R03-06/R00A-11/B17；R00A-11/R03-07～09/R04-02/05/06；G00-01

## 1. R11-01 Skill 连续晋升、更新与回退

### 实际修改与删除（完整路径、符号）

修改：
- `backend/cmd/server/rsi_skill_promotion.go`
  - 删除 `promoteVerifiedSkillLocked` 中「已存在 promoted binding 即拒绝（version update path is not connected）」断点；改为按同候选幂等回读，或把既有绑定作为升级上下文传入安装事务。
  - `installVerifiedSkillLocked(ctx, cand, spaceID, upgrade)`：首次晋升仍走 `acquisition.InstallWorkspaceSkill`（PreviewPackage → ConfirmPackagePreview → ExecutePackageInstall → Enable）；已有真实安装且 Skill 名一致时改走 `AcquisitionSkillPort.UpdateSkillForSpace`（复用 `ExecutePackageUpdate`），安装缺失时回落全新安装。
  - 新增 `promotedSkillArtifact`、`verifyInstalledSkillState(..., requireEnabled)`、`captureSkillUserLocks`/`restoreSkillUserLocks`、`compensateFailedSkillUpgrade`、`restorePromotedSkillVersionLocked`、`promotedSkillBindingLive`、`agentSkillInstalledContains`。
  - 失败补偿：升版失败先尝试恢复上一个稳定版本（版本一致只核对；版本不符卸载当前安装后用冻结产物重装）；首次安装失败仍卸载本次扩展。用户启用覆盖行在升版前后被捕获/还原，避免内核 quiesce 删除 `extension_agent_skill_overrides` 导致锁定丢失。
  - `rollbackPromotedSkillBindingLocked` 的 skill 分支改用真实候选产物的恢复路径，不再直接调用安装函数；历史压栈移到安装成功之后，失败不会污染回退栈。
- `backend/internal/extension/kernel/acquisition_skill_port.go`
  - 新增 `canonicalSkillInstallBridge.UpdateSkillForSpace(ctx, spaceID, expectedExtensionID, sourceURI)`：读取既有 Skill 源、`BuildLocalAgentSkillPackage`、`PreviewPackage`、`ConfirmPackagePreview`、`ExecutePackageUpdate`，并核对预览/构建的 ExtensionID 与已安装身份一致；不强制重新 Enable（保留安装启用态与用户覆盖）。这是既有 Skill 安装桥的最小扩展，未新建第二套安装/更新系统。
- `backend/cmd/server/rsi_r0405_recovery.go`
  - `reconcileSkillChampionLocked` 增加真实生命周期核对：`promotedSkillLiveLocked` 读取 `InstallationRepository`（installed/enabled/版本）、`AgentSkillRuntime.GetInstalled`（身份/版本一致）与动态目录枚举；任一不成立则回退陈旧 champion、移除活跃绑定镜像并记录 unverified 漂移，绝不凭 RSI 镜像判定生效。
- 测试：`rsi_skill_promotion_test.go`（+5 例）、`rsi_skill_effectiveness_test.go`（重复晋升用例由旧「已存在即拒绝」改为幂等 no-op）。

未改动：`rsi_orchestrator.go`、`container_builder.go`、`providerrouter`、`rsi_capability_provisioner.go`（后者经 Discard 语义增强间接收口残留，见 R11-06）。

### 真实用户入口

自动/审批晋升：`POST /api/rsi/cycle`、`executeApprovedPromotion` → `commitPromotedCandidateLocked` → `applyPromotedBindingLocked`（skill 分支）→ `promoteVerifiedSkillLocked` → 既有 `InstallWorkspaceSkill` / 新增 `UpdateSkillForSpace` → 真实 `InstallationRepository` + `AgentSkillRuntime.Available/Installed` 回读。启动对账：进程构造 `newRSIOrchestrator` → `reconcileRestoredState` → `reconcileSkillChampionLocked` → `promotedSkillLiveLocked`（安装仓库 + Skill runtime 权威）。

### 测试

命令与结果（因主工作树正被并行代理改动，验证在 `git worktree add --detach /tmp/uai-r11e-baseline 448c4abf5` 的基线副本中同步本卡全部改动后执行；`AmitiaData` 以软链接指向主仓，满足 node 用例路径）：
- `cd backend && GOTOOLCHAIN=local /usr/local/go/bin/go test ./cmd/server -run 'Skill|Promotion|Recovery|Candidate|Binding' -count=1` → `ok github.com/u-ai/backend/cmd/server 22.086s`
- `GOTOOLCHAIN=local /usr/local/go/bin/go test ./internal/extension/kernel/... -run 'Candidate|Skill|Package|Recover|Snapshot' -count=1` → 主包 `ok .../internal/extension/kernel 61.275s`，其余包全 ok
- 新增用例逐个 PASS：`TestRSIPromotedSkillConsecutiveUpgradeRollbackAndRestart`（v1→v2→v3 同一 ExtensionID、历史 3 条、同版本失败不破坏、回退 v2、重启后 v2 一致）、`TestRSIPromotedSkillUpgradePreservesUserLock`（禁用覆盖跨升版保留）、`TestRSIPromotedSkillStartupReconcileRequiresRealInstallation`（镜像存在但安装缺失必须 unverified 漂移并移除镜像）、`TestRSIPromotedSkillIdentityMismatchRejected`、`TestRSIPromotedSkillUpgradeAfterInstallationMissingReinstalls`。
- `go test ./cmd/server -count=1`（基线工作树全量）→ 仅 `TestSourceTaskEventUsesActualTLSNativeRPCAndSourceDurableOutbox` 失败，原因是 worktree 路径下 TaskHost node 模块加载失败（环境依赖，与本卡无关）；本卡相关全部通过。
- `GOTOOLCHAIN=local /usr/local/go/bin/go vet ./cmd/server ./internal/extension/kernel` → 退出码 0。

### 模拟边界

Mock 仅用于插件宿主能力执行（既有 `rsiPluginTestHostRuntime`/factory），安装/更新、签名与确认、持久化、权限与启用、运行时实例停止均使用真实 SQLite/内核容器与 Supervisor；Skill 用例全部走真实 container/runtime/package saga，无 Mock 安装。`rsiPromotionFaults` 属既有测试注入，本卡未新增生产注入点。

## 2. R11-06 状态恢复、候选晋升补偿与多模块绑定

### 复查结论（已修复项，不重复实现）

- 快照签名/持久化：`acquisition/snapshot.go` 的 `Restore` 已逐条重算摘要、校验签名尺寸与 active/rollback 唯一性；自定义 JSON 以 base64 保存 RawMessage，解决重启摘要漂移；`rsi_package_snapshot_persistence.go` 已有 8MiB 双向限容。既有 `TestPackageSnapshotJSONRoundTripPreservesManifestBytes`、`TestPackageSnapshotRestoreRecomputesDigestAndDetectsTampering`、`TestPackageSnapshotUntrustedKeyRejected` 全部通过，本轮未改。
- `RecoverPromotedContributions`：已由 `Container.Recover` 接入（无正式安装记录的 promoted 贡献重放；有安装记录走既有安装链路），container/kernel 恢复测试随包通过。
- 同包名工作区回收：`reclaimStaleRSIWorkspace` 已存在并在 `startRSIPluginCandidate` 注册前调用；`TestRSIPluginCandidateSameExtensionUpgradeReclaimsWorkspace` 通过。
- health 查询映射：`registerPromotedPluginProvider` 的健康只来自 `RuntimeSupervisor.GetInstance`（healthy/degraded → Ready/Available，其余 Unhealthy）；重启对账用真实 `Probe` 而非历史 Health，既有 providerrouter 测试随包通过。本轮未改，只补充核验。

### 实际修改与删除（完整路径、符号）

- `backend/cmd/server/rsi_plugin_candidate_tx.go`
  - 多模块最后实例 ID 修正：`rsiPluginCandidateHandle` 增 `verifiedInstanceID`；`Verify` 成功后记录回执 `InstanceID`；`RuntimeInstanceID()` 优先返回该能力真实实例，未验证时才回退旧行为。修复「目标能力在模块 A、绑定却指向最后启动的模块 B」。
  - promote 后注册失败残留收口：`Discard` 改走 `discardCandidate`；当候选记录为 `CandidateStatusPromoted` 时执行 `stopPromotedCandidate`——逐实例 `Stop(StopReasonRollback)` 并二次核验、排空/停止/移除候选代际、删除 promoted 记录，不再因 `DiscardCandidate` 对 promoted 是 no-op 而留下孤儿宿主。解决 R03-07/R04-02 遗留④「handle.Promote 成功后注册失败，Discard 终态 no-op」。
- `backend/cmd/server/rsi_r0405_recovery.go`
  - 真实插件生命周期是唯一权威：skill 对账接入 `promotedSkillLiveLocked`；镜像只用于比较与漂移证据。真实安装/运行时不成立即 fallback champion + 删镜像 + unverified 漂移，无伪健康。
- 测试：`rsi_plugin_candidate_test.go` 新增 `TestRSIPluginCandidateMultiModuleBindsCapabilityInstance`（两模块、能力属于 main，断言 RuntimeInstanceID=回执实例≠最后实例）、`TestRSIPluginCandidateDiscardAfterPromotedStopsHost`（promote 后 Discard 必须停实例、删记录、删工作区）。

### 真实用户入口

`POST /api/rsi/capability/acquire` → `rsiCapabilityProvisioner.Provision` → `startRSIPluginCandidate`（真实 DevMode/CandidateMgr/Supervisor）→ `handle.Verify`（回执实例即绑定实例）→ `handle.Promote` → `registerPromotedPluginProvider`；失败/拒绝路径 `handle.Discard`/`discardPluginCandidateForRejectedApproval`。重启：`newRSIOrchestrator` → `restoreStateLocked` 重建真实 provider 注册 → `reconcileRestoredState` 以 Probe/安装态对账。

### 测试

- `go test ./cmd/server -run 'Skill|Promotion|Recovery|Candidate|Binding'` → ok 22.086s（含上述新例）。
- `go test ./internal/extension/kernel/... -run 'Candidate|Skill|Package|Recover|Snapshot'` → 全部 ok。
- 既有收口证据：`TestRSIRestartUnavailablePluginDoesNotResurrectHealth`、`TestRSIRestartStaleHealthRecordDoesNotResurrect`、`TestRSIRestartPluginScopeRevocationRecordsDrift`、`TestRSIPluginCandidateSameExtensionUpgradeReclaimsWorkspace`、`TestRSIPluginCandidateRejectedApprovalIsDiscarded` 全通过。

### 模拟边界

宿主能力执行使用确定性 Mock 工厂；候选登记/晋升 CAS/代际/实例停止/生成移除/工作区回收均为真实内核组件与 SQLite。未使用「伪健康」注入。

### 残余与风险

- 主工作树在本卡施工期间被并行代理同时修改（聊天导入退役、C01 核心文件拆分），一度出现与本卡无关的编译错误；本卡验证因此在基线 detached worktree 中完成。主线需在全部并行改动落盘后做一次全仓编译与定向复跑。
- 升版成功后的业务生效核验 `verifyPromotedSkillLive` 仍要求 `definition.Enabled`；若用户在升版后手动禁用技能，后续 `VerifyCampaignApplication` 可能按旧语义判定失效并回退。升版事务本身已保留用户覆盖，但该「禁用即回退」边界未在本卡改动，列为已知产品口径残余。
- rollback/补偿采用「卸载当前安装 + 用冻结产物重装」，与旧行为一致；该路径会连同 `extension_agent_skill_overrides` 一起清除（内核 UninstallContributions 行为），即回退后不保留回退前一刻的用户禁用选择。升版成功路径已修复该问题，回滚路径未改，避免改变既有测试与语义。
- providerrouter 旧残余「makeTrustedServiceHealthFunc 以 DefinitionID(RuntimeID) 查 Snapshot 对 plugin_service 不自洽」不在本卡文件范围，未处理；本卡相关 provider 健康来自 `RuntimeSupervisor` 真实实例。
- `UpdateSkillForSpace` 复用 `ExecutePackageUpdate`，其版本必须变化；同版本重放会返回 `PACKAGE_UPDATE_TARGET_UNCHANGED`，由上层补偿并保持绑定不变（已测）。候选 TargetRevision 相同但内容变化时需在候选层规避，本卡未改候选契约。

累计正式验收：主线台账基线 0/46（0.00%）；本卡两卡已具备接入与自测证据，是否计入由主线复核后更新。
