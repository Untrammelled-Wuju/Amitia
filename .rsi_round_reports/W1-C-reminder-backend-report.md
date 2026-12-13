# W1-C 提醒/调度域后端重构报告（2026-12-13）

工作卡：A01-01、F01-01、F01-02、F01-03、T01-04、T01-05、S01-01、S01-02（后端部分）
状态：已接入待验证（自测通过，未提交主线正式验收）
旧卡或需求：RSI 继续开发与主动任务收敛文档 §A01-01/§F01-01~03/§T01-04~05/§S01-01~02；基线 448c4abf5。

## 实际修改与删除

- `backend/internal/reminder/model.go`：`ProactivePolicy` 仅保留 `RandomMinutes/Enabled/RuleType`；删除 `ActiveLevel、MinInterval、MaxPerDay、MaxDailyCalls、RuleMaxPerDay、UnrepliedSlowdown*、UnrepliedCooldownMultiplier、UnrepliedRecoveryOnReply、QuietStart、QuietEnd、RuleQuietStart、RuleQuietEnd`。
- `backend/internal/reminder/cooldown.go`：整文件删除（`ScaleCooldown`、`ProactiveMinimumInterval`）。
- `backend/internal/reminder/service.go`：`Dependencies.CheckPolicy` 去掉 `history` 形参；`build` 删除“所属角色不能为空”与全部频率/安静校验；新增 `systemTimezoneName()`（TZ → `/etc/localtime` zoneinfo → `Local`），`normalizeCreateRequest/build` 不再硬编码 `Asia/Shanghai`。
- `backend/internal/reminder/operations.go`：删除 `PolicyHistory`；`Execute` 不再调用 `historyFor(...,10000)`，`CheckPolicy(ctx,item)` 直接判定。
- `backend/internal/reminder/settings.go`：`historyCutoff` 只按用户清理天数计算，不再被主动任务冷却/降频倍率延长。
- `backend/internal/reminder/handler.go`：`reminderViewKind` 空 `kind` 即全部，List/Status/History/Prospective/QueueSummary/ClearBackpressure 统一走混合语义。
- `backend/internal/reminder/archive.go`：备份校验允许空 `CharacterID`（来源角色不再是必填发送者）。
- `backend/cmd/server/reminder_runtime.go`：`deliver` 不再把 `item.CharacterID` 作为发送角色；通知 `QueueScheduled`、渠道 payload、SSE `AgentUIEvent` 均改读 `message.Scope.RoleID`；`checkProactivePolicy` 仅保留 `policy.Enabled` 与系统本地时间安静策略（经 `temporal.ResolveSnapshot().Signals.QuietHours`）；删除 Attention.Check、未回复降频、冷却与 `proactiveMinimumInterval/firstNonEmptyAttentionReason`。
- `backend/internal/devicemesh/business/scheduled.go`：新增 `selectDefaultScheduledRole`（唯一启用 `IsDefault`，缺失/冲突明确失败）、`resolveTrustedDefaultRole`（受控目录解析，不用 SelectedRole/首可用）、`findScheduledCheckpoint`（按候选角色探测同一 trigger 回执，避免默认切换后重复生成）、`sameScheduledOwnerExceptSender`；`AuthorizeScheduledMessage` 空 RoleID 时解析默认角色；`SendScheduledMessage` 默认发送者流程：先按绑定角色定位 → 探测/复用 checkpoint → 无回执则解析届时默认并在生成提交前固定 scope/Revision；保留 `sameScheduledOwner`（显式角色模式）与 `ValidateRoleRevision`、会话 scope 校验。
- `backend/internal/character/repository.go`：新增 `uniqueDefaultCharacter(spaceID)`，`GetRuntimeProfile("")` 与 `GetRuntimeProfileForSpace("",space)` 均要求唯一启用 `IsDefault`，删除“第一可用角色”兜底；缺失返回记录不存在，冲突返回“默认角色不唯一”。
- 测试：新增 `internal/reminder/w1c_contract_test.go`；改写 `cmd/server/reminder_policy_test.go`；扩展 `cmd/server/reminder_runtime_integration_test.go`；同步修正 `service_test.go`、`validation_messages_test.go`、`history_cleanup_test.go` 的过期断言。

未改动并说明：`cmd/server/mesh_local_data_port.go` 已按 owner 暴露 `IsDefault`，严格解析在 business/character 层完成，无需改动；`cmd/server/services.go` 的 `defaultCharacterProvider` 经 repository 收紧自动生效，按边界不做大动。

## 真实用户入口

- 混合列表：Web `GET /api/reminders`（无 kind）→ `Handler.List` → `Service.List(kind="")` → ScheduleService 全量定义按 Space/Plugin 过滤，主动提醒与定时提醒同列；Status/History 同样混合。
- 创建：`POST /api/reminders`（可不含 characterId）→ `Service.Create/build` → `AuthorizeScheduledMessage`（空 RoleID 时解析默认角色并保存授权 binding）→ HostWorkload 定义落库。
- 执行：到期扫描或 `POST /:id/trigger` → `Service.Execute` → `CheckPolicy`（仅启用与系统时区安静）→ `deliver` → `SendScheduledMessage`（默认角色、首次生成前冻结 sender/revision、checkpoint 幂等）→ 消息/通知/渠道/SSE 统一 `message.Scope.RoleID`。

## 测试

命令与结果（均在本机 backend/ 下，`GOTOOLCHAIN=local /usr/local/go/bin/go`）：

- `go build ./...`：exit 0。
- `go test ./internal/reminder/... ./internal/devicemesh/... ./cmd/server -run 'Reminder|Schedule|Proactive|Default' -count=1`：exit 0；reminder、business、coordination、pairing、cmd/server 等全部 `ok`。
- `go test ./internal/character/... -count=1`：exit 0。

覆盖证据：

- A01-01：`TestReminderListReturnsMixedKindsAndIsolatesOwners`（混合两类、owner 隔离、按类过滤、Status 汇总与隔离）。
- F01-01/F01-02/F01-03：`TestConsecutiveProactiveTriggersAreNotRejectedByHistoryOrInterval`、`TestReminderExecuteNoLongerScansHistoryForProactiveFrequency`、`TestProactivePolicyIgnoresAttentionBudgetAndHistory`（注意力预算耗尽仍放行）、旧频率字段备份恢复不自动启用。
- T01-04：`TestReminderDefaultsToSystemTimezoneButKeepsExplicitAnchor`（TZ=America/New_York 生效、显式 Asia/Tokyo 保留）。
- T01-05：`TestProactivePolicyQuietWindowFollowsSystemTime`（显式安静窗口按系统时间命中/关闭）、`TestProactivePolicyDisabledStillSkips`。
- S01-01：`TestDefaultCharacterResolutionRequiresUniqueEnabledDefault`（无默认失败、双默认冲突失败、唯一默认命中、跨 Space 不串用）。
- S01-02：`TestReminderRuntimeSendsAsTrustedDefaultRoleNotInSource`（来源角色 two → 实际发送 one）；`TestReminderRuntimeFreezesSenderPerTriggerAndSwitchesDefaultForNext`（同 trigger 重放零重复生成、默认切换后旧 trigger 仍复用、新 trigger 用届时默认）；`TestReminderRuntimeFailsExplicitlyWhenDefaultRoleMissingOrAmbiguous`（缺失/冲突明确失败且不调模型）；既有离线/Owner 转移阻断测试继续通过。

模拟边界：模型生成为测试假模型；调度、OwnershipStore、checkpoint、鉴权与真实 SQLite 路径为真实执行；安静策略使用真实 `temporal.Service` + SystemClock + 内存库；未连接真实推送厂商。

## 残余与风险

1. 旧任务 `activeLevel<=0` 的隐性停用未做运行时守卫：字段删除后仅按 `Enabled/policy.Enabled` 判定。需在数据迁移/dry-run 中清点并显式禁用这些任务，否则旧主动停用任务可能恢复执行；本次未包含 DB 迁移。
2. 安静策略依赖伙伴 B 的 `temporal.Service.ResolveSnapshot` 契约，且当前 B 正在并行改造 temporal（文件实时变动）；若接口更名需联调。另外当前 temporal 默认 profile 仍内置 23:00–07:00 安静时段，未显式配置的空间可能默认进入免打扰，需 B 的 T01-05 去除硬编码默认后复核。
3. 跨角色回执探测要求发送角色仍在目录且启用；若某 trigger 首次发送后该角色被删除/禁用，重放会返回 `ErrUncertainExecution`（不重复发送），需人工对账。
4. `historyFor` 仍保留未使用的 `limit` 形参（历史展示路径），未扩大清理范围。
5. 测试夹具修正：三核夹具原用在 `CanonicalSpaceID()=="local-space"` 时会与 provision 的哈希 Space 不一致导致 401（已在基线工作树复现）；本轮仅在允许的测试文件内改为隔离 `InitializeDefault`，生产代码未改。

累计正式验收：0/46（0.00%）。本卡为自测通过，未提交主线正式验收，不计入 N。
