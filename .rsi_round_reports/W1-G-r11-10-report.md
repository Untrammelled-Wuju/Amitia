工作卡：R11-10（统一设置写入与实际生效）

状态：已接入待验证

旧卡或需求：R00A-06 / B47～B49；《Amitia_Harness_RSI_继续开发与主动任务收敛文档_20261213》第 551-561 行（依赖 T01-01）。

实际修改与删除：

允许范围内（backend/internal/system/）：
- `setting_apply.go`
  - 新增 `SettingApplyHooks.ConsumerRequired`；新增 `ErrSettingNoConsumer`/`ErrSettingNotWritable` 语义落点（错误定义在 `setting_plan.go`）。
  - 新增批量权威写入 `ApplySettingBatch`（逐键校验、按 Key 去重、nil expectedRevision 时先读当前版本再 CAS、空值允许、失败即返回并由调用方事务回滚）与 `ConsumeSettingBatch`（提交后统一通知 + 消费者回读；`RuntimeConsumed` 键缺少真实消费者时降级 `unknown` 并原样返回 `ErrSettingNoConsumer`，绝不报 `verified`）。
  - `ApplySettingPlanAndConsume` 改为复用 `ConsumeSettingBatch`，单键/批量共用同一通知与回读口径。
- `settings_catalog.go`
  - `SettingDescriptor` 增加 `RuntimeConsumed`；新增 `SettingKeyClass`（managed/internal/generic）、`internalSettingKeys`（last_release_check、last_update_check、config_last_reload、rsi.runtime.state.v1、rsi.trusted.cases.v1、rsi.package.snapshots.v1）与 `Classify`。
  - 新增 `PruneInvalidConsumers`：清理不存在 descriptor、不可写或需重启的无效消费者注册；每次批量消费前调用。
  - 取消 `timezone` 的 `app.timezone` 消费者声明，描述改为“仅展示、永不作为时间来源”；未新增任何时间/频率类设置。
  - `task_runtime_max_concurrent`、`features.runtime-canary` 标记 `RuntimeConsumed`；`rsi.auto_reflect`/`rsi.auto_evolve` 明确为运行时消费。
- `app_config_context.go`
  - `applyAppSettings` 重构为 `applyAppSettingsWithResults`：validate → 预检（不可写拒绝、RuntimeConsumed 无消费者拒绝）→ 事务内 `ApplySettingBatch`（每键独立 CAS）→ 提交后 `currentAppSettings` 回读 → `ConsumeSettingBatch` 并按类标注 `Class`。
  - 新增 `expectedRevision`（整批基线）与 `expectedRevisions`（逐键）解析及校验（未知键、负数、非整数、类型错误均拒绝）。
  - `UpdateAppConfigContext`/`UpdateThemeContext` 响应新增 `writeStatus` 与逐键 `writes`（含 PreviousValue/Revision/Changed/WriteStatus/Class）；管理端 `AdministratorSettingsContext` 继续经 `applyAppSettings` 走同一航路。
- `settings_store.go`（最小改动，已登记）：`setAppSetting` 由裸 `Upsert` 改为调用 `applyAppSettings`，从而把 release_check/maintenance/audit/security/setup 的全部 20 处直写汇入唯一校验/CAS/通知/回读服务；删除无调用者的 `setAppSettingWithRevision`、`deleteAppSetting`。
- `setting_plan.go`（最小改动，已登记）：抽出 `applySettingPlan(..., allowEmptyValue)`，批量路径允许合法空值（如 setup_step=""/theme_accent_color=""）；新增两个哨兵错误与 `SettingApplyResult.Class`。
- 测试：`setting_apply_test.go`、`settings_catalog_test.go`、`app_config_context_test.go` 新增 CAS/批量冲突回滚、逐键 expectedRevision、空值、回读失败降级、未消费不 verified、非可写拒绝、分类/剪除、重启重开一致性、setAppSetting 走统一路径等用例。

未改动并登记的其余直写点（按归属/性质区分）：
- `internal/system/timeout_settings.go:44`：`operation_timeout_policy`，非时钟业务策略，已有唯一入口 `UpdateTimeoutSettingsContext`（TransactionAndApply），保留。
- `internal/system/task_maintenance.go:51/126/129`：任务并发与超时策略的唯一入口，已带 expectedRevision CAS；未接线 catalog 消费者（descriptor `RuntimeConsumed=true`、`HasConsumer=false`，故 self-control 仍拒绝，符合“未消费不显示 verified”）。
- `internal/system/settings_backup_contributor.go:245`：备份恢复批量导入，刻意保留原始值与体积。
- `cmd/server/rsi_package_snapshot_persistence.go:68`、`rsi_orchestrator.go:1522`、`rsi_trusted_cases.go:102`：内部状态/快照/可信用例，已登记为 internal 元数据；体积与修订语义特殊，不经用户设置校验。
- `cmd/server/reminder_runtime.go:47`：reminder 域，归伙伴 C。
- `cmd/server/rsi_self_control.go:1016/1018`：撤销内的 SetWithCAS/DeleteWithTombstone，本轮禁改（R11-13 处理）；其调用前已做 revision/回读校验并内联 Notify+ReadConsumerState，已登记。
- `internal/sync/business_applier.go`：跨设备/中心同步的 CAS 变更应用器，属另一权威。
- `internal/userfeedback/service.go:55`：`user_feedback_upload_url` 的唯一既有入口。

真实用户入口：
- Web/管理端：`PUT /api/config`、`PUT /api/theme` → `UpdateAppConfigContext`/`UpdateThemeContext` → 批量 CAS + 回读 + catalog 通知/校验；`/api/audit/settings`、`/api/security/access-config`、`/api/update/config`、`/api/setup/*`、`/api/onboarding/*`、`/api/maintenance/reload-config`、`/api/release-check/run` → `AdministratorSettingsContext` → `applyAppSettings`（错误原样 409 返回）。
- Flutter：`SystemService.updateConfig`（语言等）→ `PUT /api/config`；RSI 开关 → `/api/rsi/self-control/execute` → `ExecuteSelfControl` → `ApplySettingPlanAndConsume`。
- 自然语言：RSI 控制工具 → `ExecuteSelfControl`；仅 `HasConsumer` 的真实运行时消费者可写，避免空消费者冒充 verified。
- 20 处内部直写：release_check/maintenance/audit/security/setup → `setAppSetting` → `applyAppSettings`。

测试：
- `cd backend && GOTOOLCHAIN=local /usr/local/go/bin/go test ./internal/system/... ./cmd/server -run 'Setting|Config|Apply' -count=1` → 退出码 0；`ok internal/system 5.132s`、`ok internal/system/dataportability 6.344s`、`ok cmd/server 10.251s`（证据 /tmp/r11g-test.log）。
- `go vet ./internal/system/...` → 退出码 0。`go vet ./cmd/server` 曾被伙伴 C 的瞬态未编译测试阻断（reminder_runtime_integration_test.go undefined engineReminderFind），与本卡无关。
- `go test -race ./internal/system/ -run 'Setting|Config|Apply'` → ok。
- 隔离基线叠加验证（因多伙伴并行改 cmd/server/temporal）：以 `git archive HEAD backend` 建立干净基线后仅覆盖本卡 8 个文件，`./internal/system/...` 全量 ok；`./cmd/server -run 'TestRSIUndo|TestRSIProductionAuthority|TestRSIExhaustiveProductionSimulation|Setting|Config|Apply'` ok；宽口径 RSI 测试仅有 6 项失败，与干净基线完全一致（project node/TLS 沙箱环境缺失，如 TestRSIPackageSnapshotsRestoreAfterRestart 报 node binary missing），非本卡引入。

模拟边界：
- `fakeSettingStore`/`failingReadbackSettingStore` 为内存 Mock，用于 CAS 冲突、回读失败、逐键顺序；批量冲突的“回滚”由真实 SQLite 上的 service 层用例验证（TestUpdateAppConfigBatchConflictRollsBackEveryKey）。
- catalog 用例使用内存 fake consumer；`app_config_context_test` 使用真实 glebarez/sqlite 临时库验证持久化、重开一致性与事务回滚。
- 未做真实 Web/Flutter 整机点击与真机验证；跨端一致性以同一后端权威路径 + 逐键状态回传保证。

残余与风险：
- `setAppSetting` 仍是 fire-and-forget（错误只记日志）；生产可见的管理端入口已走 `AdministratorSettingsContext` 并回传错误，但 `UpdateAuditSettings`/`UpdateSecurityAccessConfig`/`UpdateUpdateConfig`/`Setup*` 等 Service 方法在生产路由中无调用者（仅测试直调），未改签名。
- `verified` 语义分层：请求时读取的设置（language/theme/timezone 等）以存储回读作为验证（消费者是客户端读取），`RuntimeConsumed=true` 的键必须有真实注册消费者，否则预检直接拒绝、绝不报 verified。需在主在线程明确该口径，避免误读验收。
- 并发下未带 expectedRevision 的写入若遇他方抢先提交，会收到显式 revision conflict（不再静默覆盖）；高频内部元数据（如 last_release_check）理论上可能偶发冲突并仅记日志。
- 空值语义：空目标值与“键不存在”等价，视为 no-op，不新建空行（setup_step 重置在键不存在时保持不存在）。
- 时间口径：设置域未引入任何时间覆盖，`timezone` 已降级为展示字段；temporal Profile/记忆时间解析侧由伙伴 B 收口，本卡未触碰 temporal/reminder。
- 工作树存在多伙伴并行改动；上述测试结论取自本卡完成时点，最终全量回归需待全部伙伴收口后复跑。

累计正式验收：待主线汇总（本卡自评「已接入待验证」，未计入 N）。
