# W2-C 报告（R11-11 / R11-15）

工作卡：R11-11 Campaign 调度执行权收敛；R11-15 Skill、重规划与无调用者能力清理
状态：已接入待验证（两卡真实链路与定向测试全绿；R11-15 的 psyche 死码删除已落盘，但 `scripts/rsi` 的 B11 门禁同步受边界限制未由本代理修改，见「残余与风险」）
旧卡或需求：R00A-09/R02-03/R02-04；R00A-08/B11/B12/R10-02；G00-01
基线：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`

## 一、R11-11 Campaign 调度执行权唯一化

### 复查结论（唯一权威已成立，未新建第二套调度）

- 全仓仅一个 `RSICampaignRunner`（`cmd/server/rsi_orchestrator.go:876` 构造，`CampaignRunner()` 唯一出口）与一个 `RSIEvolutionScheduler`（`cmd/server/main.go:462` 构造）。
- 后台调度唯一入口：`startCoreWorkers` → `OwnedBusiness.SetContinuityWork(scheduler.Tick)` → 单个 `RunContinuityWorker`（5s tick）→ `TickContinuity` 内调用 `scheduler.Tick`（自带 30s 间隔闸）。不存在第二个 campaign 定时器。
- 手动入口 `/api/rsi/campaigns/step`（`rsi_routes.go:414`）与 Agent 工具入口（`rsi_control_tool_runner.go`）都收敛到同一 `StepCampaign`/`ControlCampaign`，共用同一 CAS 租约（`id + status + revision + lease_id`），无双执行。
- 长租约续租（心跳 `lease_expires_at`）、过期回收（`RecoverExpiredLeases` → unknown）、前台让路（`PreemptForeground` 门控 + 250ms 监视器）、unknown 对账（`reconcileUnknownCampaign` 三态）均为既有实现，本卡未改语义。

### 实际修改（完整路径、符号）

- `backend/cmd/server/rsi_campaign_runner.go`
  - `RSICampaignRunner` 新增 `yieldedMu sync.Mutex`、`yieldedIDs map[string]bool`。
  - 新增 `markForegroundYielded(id)`、`clearForegroundYielded(id)`、`ResumeForegroundYielded(ctx)`。
  - `StepCampaign` 末尾：当步骤因 `errCampaignForegroundYield` 让路且最终落入 `paused` 时记录该 campaign ID。
  - `ControlCampaign`：任一成功控制动作（pause/resume/retry/cancel）后清除该 ID 的让路标记，保证用户显式操作优先。
  - `ReleaseForeground` 注释更正（原注释「不会被自动续跑」已与新语义不符）。
- `backend/cmd/server/rsi_evolution_scheduler.go`
  - `tickWork`：先算 `blocked := foregroundBlocked(...)`；仅在未阻塞时调用 `runner.ResumeForegroundYielded(ctx)`，再走 `auto_evolve_disabled` 闸与 `ListQueuedCampaigns`/`StepCampaign`。
- 新增测试 `backend/cmd/server/rsi_campaign_foreground_autoresume_test.go`：`TestRSICampaignForegroundYieldAutoResumesAfterRelease`。

### 语义说明（区分用户暂停与前台抢占）

- 前台抢占：步骤让路 → 记录保持 `paused`（与既有 `TestRSIR02ForegroundYieldPausesSlowResearchAndResumesSafely` 兼容），同时打内存标记；前台释放后的下一个调度 tick 自动 `paused → queued`（清空 `last_error`、`revision+1`），不消耗 attempt，任务不丢。
- 用户主动暂停：无标记，调度器不会自动恢复，只能显式 `resume`（保持既有语义）。
- 不可中断副作用：让路但最终落入 `unknown` 的记录不打标记（仅 `paused` 打标记），必须走既有核实/重试链，绝不自动重放。
- 边界：标记仅存内存；进程重启后让路记录按 `paused` 保守处理（不丢任务，需人工 resume）。这是刻意的保守取舍，避免持久化第二套状态。

### 真实用户入口

自动调度：`RunContinuityWorker` → `TickContinuity` → `scheduler.Tick` → `ResumeForegroundYielded` → `StepCampaign`（真实 SQLite CAS + 真实 research/cycle 执行链）。手动：`POST /api/rsi/campaigns/{control,step}` → 同一 runner。暂停/恢复：`POST /api/rsi/campaigns/control` → `ControlCampaign`。

### 测试

- `cd backend && GOTOOLCHAIN=local /usr/local/go/bin/go test ./cmd/server -run 'Campaign|Continuity|Scheduler|Evolution' -count=1` → `ok github.com/u-ai/backend/cmd/server 12.723s`。
- 新增用例 verbose：`--- PASS: TestRSICampaignForegroundYieldAutoResumesAfterRelease`；既有 `TestRSICampaignPauseCarriesForegroundYieldReason`、`TestRSIEvolutionSchedulerYieldsToForeground`、`TestRSIR02ForegroundYieldPausesSlowResearchAndResumesSafely` 全部 PASS（语义未削弱）。
- `go test ./cmd/server -count=1`（主工作树）→ `ok 141.827s`。
- `go vet ./cmd/server ./internal/interaction ./internal/extension/kernel/agent_skill ./internal/psyche/...` → 退出码 0。

### 模拟边界

测试用真实 SQLite（`setupTestRSIEvalRouter`）与真实 CAS/心跳/门控；`research`/`verifyBusiness` 为既有确定性测试注入点，本卡未新增生产注入。未使用 Mock 调度器。

## 二、R11-15 Skill、重规划与无调用者能力清理

### 删除清单（逐条证据）

1. `backend/internal/psyche/compiler.go`、`model.go`、`runtime.go` 及 `compiler_test.go`、`runtime_test.go`
   - 证据：全仓无 `"github.com/u-ai/backend/internal/psyche"` 导入（根包零消费者）；`CompilePersonality`/`ModulateRuntime`/`NewPsycheState` 仅被本包测试引用；`NewPsycheState` 全仓零出现。B11 已按 N/A 收口，文档明确「不因 N/A 守卫保留死码」。
   - 保留同目录 `appraisal/`、`budget/`：被 `internal/interaction/runtime_pipeline.go`、`runtime_appraisal.go`、`cmd/server/services.go` 真实消费。
2. `backend/internal/interaction/runtime_replan.go`（`Replanner`、`RuntimePipeline.Replan`、`RuntimeReplanResult`、`hasAchievedGoalsOnly`）
   - 证据：全仓 `.Replan(` 零调用、`Replanner` 零引用；真实重规划权威是 `decision.EvaluateContinuation` + `interaction/continuation.go`，无任何生产接线。属 B12 休眠接口。
3. `backend/internal/interaction/execution_lease.go` 与 `execution_lease_test.go`
   - 证据：`ClaimExecution`/`RenewExecution`/`ReleaseExecution` 仅被自身测试引用；`executionLeaseTracker` 接口仅一处 `var _` 断言，无消费者。
4. `backend/internal/interaction/supersede.go`，并移除 `tracker_sqlite_test.go` 中仅覆盖它的 `TestSupersedeResolverExcludesCurrentRecord`
   - 证据：`NewSupersedeResolver` 仅测试引用；`Resolve/ResolveExcluding` 无外部调用。`sameSupersedeScope` 位于 `tracker.go` 且被 tracker 真实使用，保留。
5. `backend/internal/interaction/pause_resume_service.go` 的 `ListControllable` 方法
   - 证据：生产与测试均零调用；`Pause`/`Resume` 仍被 `multi_agent.go` 真实消费，保留。
6. `backend/internal/extension/kernel/agent_skill/definition.go` 的 `ActivationRule.MaxPerRound` 与 `package_loader.go` 的解析行
   - 证据：全仓仅「解析」与「结构体定义」两处，运行时从未读取（固定上限 `agentSkillMaxActivations=4`）；round 模型按 StateID 去重，每技能每轮至多激活一次，该字段无可执行语义。

### 保留清单（含证据）

- `AgentSkillContext`（`internal/prompt/builder*.go`）：生产 prompt 走 `internal/chat/assembleOwnedPrompt` 直组装（`PrepareOwnedPrompt` 结果直接拼消息），IR 通道确实休眠；但删除会连带 `GwSectionAgentSkillInstructions`、`PromptTrace.AgentSkillSectionUsed`（JSON `agent_skill_section_used`）、`internal/chat/prompt_budget.go` 映射等契约，超出本卡安全边界。判定保留，登记为独立 IR 收敛项。
- `ResolvedAgentRuntime.Skills`：在 `cmd/server/agent_platform_runtime_bridge.go:77-85` 作为 `agent_skill_*` 工具白名单真实消费，保留。
- `internal/psyche/appraisal`、`internal/psyche/budget`：真实消费者存在，保留。
- `internal/psyche_testdata`：零外部导入，但测试真实驱动 `interaction` 运行时装配；AGENTS.md 已登记为陈旧用例（未注入统一入口执行器）。非本卡引入，保留。
- `plugins-code/psyche/**`：`src/runtime/index.mjs` 全部函数均有调用；`node --test` 3/3 通过。
- `plugins-code/emote/**`：仅 `scripts/test-api-contract.mjs`、`scripts/test-runtime.mjs` 未被 package.json 引用，但属手工验证脚本（QA 规则不删测试），保留；`src/index.mjs` 无孤儿导出。
- `plugins-code/channels/**`、`plugins-code/dsh-compatible-host/**`：按基名导入图扫描无孤儿源文件；`.build/`、`runtime/dist/` 为构建产物，未改动。

### 测试

- `go test ./internal/interaction/... ./internal/extension/kernel/agent_skill/... ./internal/psyche/... ./internal/prompt/... -count=1` → 全 ok（interaction 3.026s、agent_skill 0.321s、psyche/appraisal 2.041s、psyche/budget 2.551s、prompt 1.601s）。
- `go test ./internal/extension/kernel/... -count=1` → 全 ok（首轮 `adapterprovider/TestAdapterProviderProcessLifecycle` 因并行负载出现 `context deadline exceeded`，隔离复跑与二次全量复跑均 PASS，非本卡改动）。
- `go test ./internal/chat/... ./internal/decision/... ./internal/relationship/... -count=1` → 全 ok。
- `cd plugins-code/psyche && ../../AmitiaData/node/bin/node --test scripts/runtime.test.mjs` → tests 3 / pass 3 / fail 0。
- `go build ./...` → exit 0。

## 三、残余与风险（不隐瞒）

1. **B11 门禁同步（跨代理依赖，归 D/主线）**：`scripts/rsi/b11-s01-matrix.mjs`、`b11-s02-contract.mjs`、`b11-s03-candidate.mjs`、`b11-s04-e2e.mjs` 仍 pin `backend/internal/psyche/runtime.go`、`compiler.go`。基线四脚本 exit 0（PASSED）；本卡删除后依次 exit 240/241/242/243，首条报错 `Error: sourceHash 目标不存在：backend/internal/psyche/compiler.go`。因边界规定 `scripts/rsi` 归 D，本代理未修改。需同步：
   - b11-s01：删除 `PSYCHE_RUNTIME_FILE`/`PSYCHE_COMPILER_FILE` 常量（L18/L20）、对应 SOURCE_GUARDS（L51-57、L67-73）、ABSENT_GUARDS（L96 起）、`compilerHits` 对 `PSYCHE_COMPILER_FILE` 的断言（L196-201）、sourceHash 列表（L290-292）及 EVIDENCE_ROWS 中 psyche 表述。
   - b11-s02：删除 `PSYCHE_RUNTIME_FILE`（L20）、SOURCE_GUARDS（L83-85）、sourceHash 列表项（L413）。
   - b11-s03：删除 `PSYCHE_RUNTIME_FILE`（L22）、对应 guard（L119）、sourceHash 列表项（L332）。
   - b11-s04：删除 `PSYCHE_RUNTIME_FILE`（L20）、对应 guard（L111）、sourceHash 列表项（L398）。
   - 台账 B11 为 N/A，Wave2 集成若不含 B11 则不阻塞；若包含需先行同步。
2. `MaxPerRound` 删除后 `AgentSkillDefinition` JSON 不再输出 `maxPerRound`（原为 `omitempty`，仅显式配置的 manifest 可见）；运行行为不变（原本也未读取）。
3. R11-11 自动续跑标记为内存态：进程在「让路后、释放前」重启时，campaign 保持 `paused`（安全，不丢任务，需人工 resume）。如需持久化需新增字段/迁移，不在本卡范围。
4. `adapterprovider` 生命周期用例在并行全量测试下偶发 `context deadline exceeded`，隔离与复跑均通过，判定环境/负载抖动。
5. 未改动：`rsi_orchestrator.go`、`container_builder.go`/`services.go`、`scripts/rsi`、plugincontract descriptors、构建产物；未执行任何 git commit/push/pull/checkout/stash。

累计正式验收：0/46（0.00%）。本卡两卡具备接入与自测证据，是否计入由主线复核后更新。
