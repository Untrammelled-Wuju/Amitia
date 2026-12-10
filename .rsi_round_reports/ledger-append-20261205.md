# RSI 本轮施工台账（2026-12-05～06）——建议追加到主台账 §9

本文件是 6+1 条并行战线（A/B/C/D/E/F/G）的整合结果，可直接复制追加到 `~/Downloads/Amitia_Harness_RSI_继续开发文档_20261202.md` 的 §9 末尾。因该路径在工作区之外，主线未直接改写共享台账，留待授权后回写。

## 〇、统一回归证据（主线实测）

| 范围 | 命令 | 真实结果 |
| --- | --- | --- |
| 后端 | `go test ./cmd/server ./internal/evaluation/... ./internal/interaction/... ./internal/knowledge/... ./internal/extension/kernel/... -count=1` | 除 plugincontract 外全绿；plugincontract 见下条 |
| 清单漂移 | `UPDATE_GOLDEN=1 go test ./internal/extension/kernel/plugincontract -run '^TestCoreCallInventoryMatchesGolden$'` 后复跑整包 | 更新 golden 后 `ok 5.310s`（漂移为 Flutter 新增 4 个真实 RSI 端点调用所致） |
| 回归修复 | `go test ./cmd/server -run '^(TestRSIEvolutionScheduler|TestRSIP01ChatGoalCreationAndDeduplication)$' -count=1` | `ok 1.374s` |
| 回归修复 | `go test ./cmd/server -run '^(TestRSIP01ChatGoalCreationAndDeduplication|TestRSIChat)' -count=1` | `ok 1.744s` |
| 前端 | `./node_modules/.bin/vue-tsc --noEmit` | 退出码 0 |
| 前端 | `./node_modules/.bin/vitest run`（全量） | 289 文件 / 1497 例全通过（EXIT=0） |
| 移动端 | `flutter test test/core/ui_runtime test/features/settings test/app/router_test.dart` | ui_runtime+settings 304 通过 / 0 失败；router_test 5 通过 |

注：`test/router_test.dart` 实际位于 `test/app/router_test.dart`，首轮误传路径报 "Does not exist"，非代码缺陷。

## 一、完成项（建议入账）

### P09-03 Web RSI 面板实际状态｜已验收

本步内容：把同步成功提示改为真实任务阶段/待审批/未验证/已生效四态，支持查看、取消、重试。
变更/证据：`front/src/views/kernel/rsi-status-phase.ts` 新增 `noticeKindForRSIStatus()`（queued/running→info、failed→error、applied/applied_unverified→warning、仅 verified/completed/promoted→success）、`shouldShowRetryAction()`（仅 failed/unknown）、`campaignControlDecision()`（retry→queued 静默幂等）；`RsiControlPanel.vue` 行内「重试」按钮复用同一控制路径；`rsi-api.ts` action 联合类型加入 `"retry"`；补齐后端 `completed`→`verified` 映射。新增 `src/__tests__/rsiStatusPhase.test.ts`(16) 与 `rsi-api-error.test.ts`(3)，含 queued 不显示成功、422 原文严格相等（cannot retry status running / unsupported control action / cas conflict / record not found）。
后端：`POST /api/rsi/campaigns/control` 新增 `retry`（failed/unknown→queued、重置计数与 lease、保留 phase/checkpoint、revision+1；queued 幂等；非法态原样拒绝），新增 `rsi_campaign_retry_test.go` 4 例（含端点契约，-v 12/12 PASS）。
限制：组件挂载级 E2E 未做（由纯函数断言 + vue-tsc 背书）；全局拦截器会先弹一次原文（既有框架行为，两处均为原文）。

### 生产注入收口（E/F/H）｜建议归属 P04-02 / P06-01 / P06-02（卡片归属待 owner 确认）

- E 插件契约运行器：`WireProductionEvaluator` 经 `wireRSIPluginContractRunner` 注入 `CandidateContractVerificationRunner`（复用 ProductionCandidateRunner 同一 VerifyCandidateContract 逻辑）；未声明契约走兼容分支不产回执，缺端口保持 unavailable。证据：`rsi_evaluator_plugin_contract_wiring_test.go` 2 例 + 既有 4 例全绿。文件：`internal/extension/kernel/candidate_runner.go`、`cmd/server/rsi_orchestrator.go`。
- F 下一轮决策：新增 `(*rsiOrchestrator).PlanNextRoundCandidates`（轨迹按 CreatedAt 升序 + active meta policy + 候选池）与 `RSICampaignRunner.applyNextRoundPlan`（build/evaluate 写 checkpoint，向 cycle payload 注入 candidateIds/decisionDigest/stopReason）；`RSIMetaController.ActivePolicy`。证据：`rsi_next_round_wiring_test.go` 2 例（低代价候选优先于入池顺序）。限制：尚未作用于 continuity 调度器队列优先级。
- H 五域检查器：`BuildRSICapabilityCheckerSet` 注册 strategy/skill/plugin/ui/workflow 真实适配器并接入 `EvaluateWithGate`，错误/NaN/Inf/缺指标 fail-closed、未知契约 unavailable。证据：`rsi_capability_registry_test.go` 5 例 + evaluation/interaction/knowledge 套件 ok。保留缺口：retrieval 端口为 knowledge 包私有类型未注入；skill-execution 未实现保持 unavailable。

### 宿主清理与错误路径传播｜未映射到已编号 P 卡（内容属 P05-07 跨重启恢复与幂等的近邻，归属待 owner 确认）

- javascript_main 清理：复核确认工作树已有幂等实现（done 通道、不再重关已退出进程 stdin、close 失败 errors.Join 上抛）；补 `TestPluginHostCleanupClosesOpenStdinExactlyOnce` 三态测试（正常关闭/已退出幂等/关闭失败传播），`errors.Is` 还原原始 cause。`go test ./internal/extension/kernel/javascript_main/ -count=1` ok 1.036s。
- 晋升路径：`candidate_store.PromoteCandidate` 原 12 处只记日志分支全部改造为传播 joined 原始错误链；新增 abort/restore/delete 辅助函数；`markRequiresRecovery/markFailed` 返回 error；`LoadFromStore` 注册失败由日志改 `%w`。新增故障注入测试 `TestPromotePreFlightPersistenceFailurePropagatesChain`（两条 %w 链同时可见）、`TestPromoteSnapshotCaptureFailurePropagatesSentinel`（errors.Is 命中 sentinel）。`go test ./internal/extension/kernel/ -count=1` ok 96.843s。
- 交叉审计：update/** 无残留吞错；generation Prepare 调用方均处理错误；孤儿恢复分支无残留。边界外遗留：runtime_supervisor 重启停止、dev_mode.PromoteRevision、lifecycle_ops 补偿分支仍只记录不传播。

### 证据完整性修复｜P00-03 / P03-01 命令修正；P05-05/P05-08/P08-02 证据恢复

- §9 去重 23 条 `-run` 命令逐条实跑：17 条可入账；P00-03 锚定含不存在的 `TestRSIUndoConflictAndVerification`（定义数 0，被静默丢弃），应删除或替换为真实的 `TestRSIUndoRejectsInterveningUserChange` / `TestRSIUndoRestoresPresentEmptyAndRejectsABA`（ok 1.502s）；P03-01 kernel 分支 `TestWorkflowExecutionRouter` 前缀 0 命中，应改指真实 workflow 路由测试。（R00-02 复核 2026-12-07：两个名称全仓定义数均为 0；替代 undo 用例复跑 `ok ... 1.868s`，真实 workflow 测试清单与定向验收证据见 A-evidence.md 的「R00-02 复核标注」节。）
- 精确锚定假通过机制实证：`-run '^(TestEvolution|TestStrategy|TestP03)$'` → `ok ... [no tests to run]`（exit 0）。12-04 审计所称「0 命中」仅对 `$` 变体成立，文档原样前缀命令命中 26/31/41，两种口径不可混用。
- P05-05/P05-08/P08-02 的 sched/chat 锚定曾实跑 exit 1（`rsi_p01_p02_integration_test.go:246` 期望 `goal_status_paused`、实得 `status_unknown`）。根因为 campaign 状态机扩状态后 goal 状态闸被 `campaignSteppable` 提前拦截，已由 G 修复（前置 owning-goal 闸），复跑 ok；建议恢复其已验收口径（待 owner 确认无其他缺口）。
- B 域对账：`VERIFY.json` 204/204 PASSED，与 w1..w6 一致（差异仅 state 大小写与 VERIFY 顶层缺 command）；主台账 B36–B51 无单卡记账，草稿见 A-evidence.md 第三节；B34-S01/02 脚本证据 PASSED 但真机跳过，两口径需并列写明。B 域 64 条 CANDIDATE/E2E 命令串不含字面 `-overlay=`，字面复现 0 命中 exit 0，需改为自包含命令。

### 旧游戏插件跳过项｜维持跳过

仅 `Minecraft_1.21.11_Amitiax_V1_1.0.0.gamex` 与 `Minecraft_Amitiax_V1_0.7.0-dev.gamex` 因 `manifestVersion` 未知字段被跳过（`AmitiaData/logs/app.20261205.log:1397–1414`，18 行）。`schemaVersion` + `DisallowUnknownFields()` + integrity(files.json 含 manifest.json sha256) 共同决定不可热修；恢复须按现行 schemaVersion 规范重打包并重建 integrity。结论：继续跳过。

## 二、P10 抽查结论（不改分子）

- P10-02：阻塞。无真机/完整栈数据；前端 `realPlugins.observed=4` 为硬编码，与磁盘第三方插件 3 个（启用 2）不一致。
- P10-03：基准层达标。索引热查询 p95 在 100/500/1000/2000 档 0.64–7.05ms（门槛 ≤100ms）；schema_reads 恒 4、token 恒 1988，未全量 hydrate；2000 实例冷池 active=32/evicted=1968，配额拒绝生效。异常：非索引 selector 在 `-race` 下 p95=129.5ms 超 100ms 目标（非 race 23.7–24.0ms），建议热路径统一走 DescriptorIndex。`scale_matrix.go` 为合成模型，需注明非实测。
- P10-04：逻辑层已验证（providerrouter+supervisor 72 PASS、TestHostIsolation -race 8/8、runtimehost 25 PASS、executionjournal 9 PASS/0 FAIL，executions 0/1/2 证明未知/重复场景不重放）；真实插件进程级回退阻塞（javascript_main 用例均 t.Skip、plugin-host 仅 dist）。

## 三、进度口径（供 reconciliation）

- doc-ledger-audit 当前口径：P 卡 45 已验收 / 27 进行中（共 72）；B 域聚合 100（另 B34-01/02 跳过）。
- 本轮明确收口：P09-03（定义与完成条件逐条对上）→ P 已验收 46。其余完成项（E/F/H、宿主清理/错误传播）的卡片归属尚需 owner 确认，未擅自计入分子。
- 与 12-04 复核的 49/174 存在 4 卡差异，来源是审计工具「最新一条记录」规则与人工复核口径不同（P05-05/P05-08/P08-02 等曾被后续复核记录降级为进行中）。建议以本文件第一节逐条确认后再定稿总分。

## 四、遗留与下一轮

1. 共享台账回写需授权（路径在工作区外）；本文件为可直接追加的草稿。
2. B 域 64 条 CANDIDATE/E2E 命令需改为自包含（含 overlay 注入或只记脚本入口）。
3. 前端/移动基准 real 语义动态化；P10-04 增加环境门控的真实 plugin-host 崩溃回退集成测试。
4. E 战线遗留：RSI 聊天侧展示、未知 ui 事件回执端点、导航回执 deviceId 后端字段、navigation_adapter 的 Provider 回退独立断言。
5. C 战线边界外：runtime_supervisor 重启停止、dev_mode.PromoteRevision、lifecycle_ops 补偿分支仍只记录不传播。
6. 常驻进程 PID 39740（plugin-host，127.0.0.1:55578）全程只读未干预。
