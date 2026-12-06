# B 战线报告：E/F/H 生产注入（后端实现）

日期：2026-12-06
范围：backend/cmd/server/**、backend/internal/evaluation/**（只读）、backend/internal/knowledge/**（只读验证）、backend/internal/interaction/**（只读验证）、backend/internal/extension/kernel/candidate_runner.go。
约束遵守：未执行任何 git commit/push/pull/reset/checkout；共享台账未修改，只读副本为 `.rsi_doc_tmp.md`；错误原样透传；仅做定向测试，未跑 `go build ./...`。

## 一、结论摘要

E｜插件契约运行器生产注入：已在 `WireProductionEvaluator` 注入真实内核契约验证端口（轻量 `CandidateContractVerificationRunner`，复用 `ProductionCandidateRunner.VerifyCandidateContract` 的同一套逻辑），未声明契约候选继续走兼容分支、永不产出回执；缺内核端口时保持 unavailable，不伪造结果。新增 2 个 wiring 单测与既有 4 个契约语义测试全部通过。

F｜搜索轨迹与下一轮决策接生产：`RecordSearchTrace` 已在周期轨迹落库链路中（保持）；新增 `(*rsiOrchestrator).PlanNextRoundCandidates`，从持久化轨迹构造 `metapolicy.SearchTrace`（按 CreatedAt 升序修复历史顺序），结合 `RSIMetaController.ActivePolicy()` 与候选池调用 `EvolutionStore.PlanNextRoundCandidates`；`RSICampaignRunner.applyNextRoundPlan` 在 build/evaluate 阶段把决策写入 checkpoint，并把 `nextRoundCandidateIds/nextRoundDecisionDigest/nextRoundStopReason` 注入 cycle payload，随候选快照/评估摘要传播。新增 2 个行为单测（排序影响下一轮集合、payload/断点证据）通过。

H｜CapabilityRegistry 五域检查器真实注入：新增 `BuildRSICapabilityCheckerSet()`，注册 strategy/skill/plugin/ui/workflow 五个真实适配检查器，分别调用 `RankWithStrategyConfig`、`agent_skill.SkillParser.Parse`、`plugincontract.Parse+Validate`、`uiagent/schema` 校验器、`workflow.ValidateDAG`；由 `RSIProductionEvaluator.EvaluateCapability` 经 `EvaluateWithGate` 暴露，未知契约返回 `ErrCapabilityUnavailable`。检索域仍留在 internal/knowledge（端口为包内私有类型，cmd/server 无法构造），其测试单独通过。新增 5 个 H 单测覆盖错误/NaN/Inf/缺指标/未知契约，全部通过。

总体：本战线定向测试 12/12 通过；要求的 evaluation/interaction/knowledge 套件全绿。唯一失败项 `TestRSIP01ChatGoalCreationAndDeduplication` 属并行 agent 的 campaign 状态机改动引入的既有回归，与本战线无关（证据见“未解决/阻塞”）。

## 二、逐项变更文件清单（绝对路径）

E｜插件契约运行器生产注入

- `/Users/untrammelled/Desktop/Project/U-AI/backend/internal/extension/kernel/candidate_runner.go`
  - 抽出 `verifyCandidateContractWith(ctx, supervisor, candidateMgr, req)`；`ProductionCandidateRunner.VerifyCandidateContract` 改为委托该函数，逻辑不变。
  - 新增 `CandidateContractVerificationRunner` 与 `NewCandidateContractVerificationRunner(supervisor, candidateMgr)`，供装配根在不持有完整候选生命周期依赖时使用；nil 端口返回原始错误 `candidate_runner: runner not initialized`。
- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_orchestrator.go`
  - 新增 `wireRSIPluginContractRunner(evaluator, container)`：仅当 `RuntimeSupervisor`/`CandidateMgr` 非空时注入 `PluginContractRunnerFromVerifier(NewCandidateContractVerificationRunner(...))`；否则保持 nil（evaluatePlugin 记 unavailable，不产回执）。
  - 在 `WireProductionEvaluator` 中调用该注入。
- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_evaluator_plugin_contract_wiring_test.go`（新增）
  - `TestWireRSIPluginContractRunnerInjectsKernelPorts`：nil 容器/缺 supervisor 不注入；具备内核端口即注入。
  - `TestPluginContractRunnerFromVerifierConsumesRealReceipt`：适配器真实委派并消费回执（delegate calls、receipt 字段）；声明契约时 Evaluate 产回执；未声明契约时 verifier 不被调用且走兼容 unavailable 分支。

说明：`rsi_evaluator_plugin_contract.go` 在本轮被并行 agent 重写为导出 `PluginContractRunner`/`PluginCandidateContractVerifier` 版本（含桩 token/恒真拒绝等强化语义）；本战线基于该现状接线，未回改其语义。

F｜搜索轨迹与下一轮决策接生产

- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_meta.go`
  - 新增 `(*RSIMetaController).ActivePolicy()`：持锁拷贝返回当前 active meta policy，供下一轮规划读取。
- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_orchestrator.go`
  - 新增 `(*rsiOrchestrator).PlanNextRoundCandidates(ctx, goalID, historyLimit)`：`ListSearchTraces` 后按 `CreatedAt` 升序（同刻按 RootID）排序，转成 `[]metapolicy.SearchTrace`，取 `metaController.ActivePolicy()`，以 `evolutionStore.Snapshot()` 为池调用 `PlanNextRoundCandidates`；错误原样 `%w` 包裹。
- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_campaign_runner.go`
  - 新增 `const rsiNextRoundHistoryLimit = 50` 与 `(*RSICampaignRunner).applyNextRoundPlan(...)`：成功则写 `checkpoint["nextRoundPlan"]` 并向 payload 注入 `nextRoundCandidateIds`（逗号连接）、`nextRoundDecisionDigest`、`nextRoundStopReason`；失败则写 `checkpoint["nextRoundPlanError"] = err.Error()`（非致命，不阻断 build/evaluate）。
  - 在 StepCampaign 的 CampaignPhaseBuild / CampaignPhaseEvaluate 共享分支、构造 cycle payload 之后、RunEvolutionCycle 之前调用。
- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_next_round_wiring_test.go`（新增）
  - `TestRSIOrchestratorPlanNextRoundCandidatesShapesNextRoundSet`：先记录两条轨迹（历史成本 a=100/b=300；当前 frontier `Unexplored=[a,b]`），断言 `plan.CandidateIDs == [cand-a, cand-b]`（低代价者优先，且不同于入池顺序 b→a）；并断言 List/Get 轨迹真实可读。
  - `TestRSICampaignRunnerApplyNextRoundPlanFeedsCyclePayload`：断言 checkpoint 落计划、payload 携带 `cand-a,cand-b` 与决策摘要；无历史时 checkpoint 记录 planner 错误原文（“元搜索历史为空”）。

H｜CapabilityRegistry 五域检查器真实注入

- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_capability_registry.go`（新增）
  - `BuildRSICapabilityCheckerSet()` 注册五个真实适配器：strategy-ranking（`interaction.RankWithStrategyConfig`，含确定性二次排序比对与 TopK 违规）、skill-draft（`agent_skill.SkillParser.Parse`，支持 `{"raw":...}` 包装）、plugin-harness（`plugincontract.Parse` + `Manifest.Validate`，逐条 issue 转 violations）、ui-definition（`uiagent/schema` 校验 `SchemaUIDocument.Children`）、workflow-preflight（`workflow.ValidateDAG`）。
  - 缺失 payload、解码失败、校验失败均置 `Errored` 并原样返回错误。
- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_evaluator.go`
  - `RSIProductionEvaluator` 增加 `capabilityRegistry *coreeval.CapabilityRegistry`。
  - 新增 `EvaluateCapability(ctx, contract, request, gate)`：未注入返回 `ErrProductionEvaluatorUnavailable`；注入后走 `registry.EvaluateWithGate`，未知契约返回 `ErrCapabilityUnavailable`。
- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_orchestrator.go`
  - `WireProductionEvaluator` 中构建并注入 capability registry；构建失败原样返回 `initialize rsi capability registry: %w`。
- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_capability_registry_test.go`（新增）
  - 五域覆盖、未知契约 unavailable、五类真实无效制品拒绝、五类真实有效制品通过且指标有限、checker error/NaN/Inf/±Inf/缺指标/min 阈值门禁、未注入 evaluator 不伪造 verdict、注入后真实评估通过。

## 三、命令与真实输出摘要

1) 本战线定向测试（-v，真实命中行）
```
cd backend && go test ./cmd/server -run 'TestRSIEvalPluginContract|TestRSIProductionEvaluatorPluginContract|TestWireRSIPlugin|TestPluginContractRunnerFromVerifier|TestRSIOrchestratorPlanNextRoundCandidates|TestRSICampaignRunnerApplyNextRoundPlan|TestBuildRSICapabilityCheckerSet|TestRSICapability|TestRSIProductionEvaluatorEvaluateCapability' -count=1 -v
```
输出（`.rsi_round_reports/logs/b-injection-targeted-v.log`）：
```
--- PASS: TestBuildRSICapabilityCheckerSetCoversFiveDomains (0.00s)
--- PASS: TestRSICapabilityRealCheckersRejectInvalidDomainArtifacts (0.00s)
--- PASS: TestRSICapabilityRealCheckersPassValidDomainArtifacts (0.00s)
--- PASS: TestRSICapabilityGateMetricPolicies (0.00s)
--- PASS: TestRSIProductionEvaluatorEvaluateCapabilityRequiresInjection (0.00s)
--- PASS: TestRSIEvalPluginContractGeneratesReceipt (0.00s)
--- PASS: TestRSIEvalPluginContractRequiresExecutor (0.00s)
--- PASS: TestRSIEvalPluginContractPropagatesRawFailureChain (0.00s)
--- PASS: TestRSIEvalPluginContractRejectsFixedStubAndTautology (0.00s)
--- PASS: TestWireRSIPluginContractRunnerInjectsKernelPorts (0.00s)
--- PASS: TestPluginContractRunnerFromVerifierConsumesRealReceipt (0.00s)
--- PASS: TestRSIOrchestratorPlanNextRoundCandidatesShapesNextRoundSet (0.09s)
--- PASS: TestRSICampaignRunnerApplyNextRoundPlanFeedsCyclePayload (0.08s)
ok  github.com/u-ai/backend/cmd/server  1.604s
```

2) 要求套件
```
cd backend && go test ./internal/evaluation/... ./internal/interaction/ -count=1
ok  github.com/u-ai/backend/internal/evaluation  0.771s
ok  github.com/u-ai/backend/internal/interaction  2.725s
```
```
cd backend && go test ./internal/knowledge/ -count=1
ok  github.com/u-ai/backend/internal/knowledge  2.013s
```

3) 要求套件中的失败项（非本战线引入）
```
cd backend && go test ./cmd/server -run '^TestRSI' -count=1
--- FAIL: TestRSIP01ChatGoalCreationAndDeduplication (0.09s)
    rsi_p01_p02_integration_test.go:246: paused goal must prevent task execution after store restart:
    ... DeferCode:status_unknown ... LastError:rsi campaign: research: rsi campaign research unavailable:
    target kind and target id must be resolved before candidate research ...
FAIL  github.com/u-ai/backend/cmd/server  8.121s
```
归因：`git show HEAD:backend/cmd/server/rsi_campaign_runner.go` 中不存在 `CampaignStatusUnknown`；工作树版本新增了 unknown/applied_unverified 状态并在 research 失败后把 `rec.Status` 置为 `unknown`，导致 `campaignSteppable(rec)` 先于 goal_status 守卫触发 `status_unknown`。属并行 agent 对 campaign 状态机的未提交改动，与 E/F/H 无因果关系（本战线未触碰该状态机与 P01 流程）。

日志：`.rsi_round_reports/logs/b-injection-targeted.log`、`b-injection-targeted-v.log`、`b-injection-full.log`、`b-injection-cmdserver-rsi.log`、`b-p01-repro.log`、`b-knowledge.log`。

## 四、运行实例观测

发现并保持不动：PID 39740 `/Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin/node .../AmitiaData/plugin-host/dist/index.js`，监听 `127.0.0.1:55578`（未 kill、未重启）。

## 五、未解决 / 阻塞

1. `TestRSIP01ChatGoalCreationAndDeduplication` 失败：并行 campaign 状态机改动使 research 失败后将 campaign 置为 `unknown`，测试期望的 `goal_status_paused` 守卫不再可达。需该战线 owner 决定是恢复 queued/steppable 语义还是更新测试预期；本战线不越界修改。
2. F 的“下一轮候选集合”目前体现在：planner 决策进入 checkpoint 与 cycle payload，并作为候选快照/评估摘要内容传播；尚未改变 continuity 调度器对 campaign 队列的优先级/挑选顺序。若主台账定义需要调度层按 `nextRoundCandidateIds` 重排队列，属额外改动（涉及 rsi_evolution_scheduler.go / continuity worker），本轮未做。
3. H 的 retrieval 检查器未进入 cmd/server registry：`knowledge.NewBenchmarkCapabilityChecker` 依赖包内私有端口（runtimeSettings、benchmarkSearchFunc），cmd/server 无法构造。当前检索域仍以 knowledge 包内注册+测试为准（已通过）。若要求统一 registry 暴露，需在 knowledge 增加导出装配端口。
4. skill 域仅接入 `skill-draft`（SkillParser）；`skill-execution` 契约未注册，EvaluateWithGate 会返回 unavailable，符合“不得伪造通过”。
5. 环境负载高：期间出现多次 shell/文件 IO 阻塞超时；已改为串行定向测试避免并发 go build 引发的整体超时。

## 六、建议追加到主台账的条目文本

- `[P04-02/E] 已完成`：插件契约运行器生产注入落地——`WireProductionEvaluator` 经 `wireRSIPluginContractRunner` 注入 `CandidateContractVerificationRunner`（复用 ProductionCandidateRunner 同一 VerifyCandidateContract 逻辑）；未声明契约走兼容分支不产回执，缺端口/未初始化保持 unavailable。证据：`TestWireRSIPluginContractRunnerInjectsKernelPorts`、`TestPluginContractRunnerFromVerifierConsumesRealReceipt` 及既有 4 个契约测试全绿（`.rsi_round_reports/logs/b-injection-targeted-v.log`）。文件：`internal/extension/kernel/candidate_runner.go`、`cmd/server/rsi_orchestrator.go`、`cmd/server/rsi_evaluator_plugin_contract_wiring_test.go`。
- `[P06/F] 已完成`：搜索轨迹与下一轮决策接生产——新增 `(*rsiOrchestrator).PlanNextRoundCandidates`（轨迹按时间升序、active meta policy、候选池调用 PlanNextRoundCandidates）与 `RSICampaignRunner.applyNextRoundPlan`（build/evaluate 阶段写 checkpoint 并向 cycle payload 注入 nextRoundCandidateIds/decision digest/stop reason）；`RSIMetaController.ActivePolicy` 支撑策略读取。证据：`TestRSIOrchestratorPlanNextRoundCandidatesShapesNextRoundSet`（低代价候选优先于入池顺序）、`TestRSICampaignRunnerApplyNextRoundPlanFeedsCyclePayload`。文件：`cmd/server/rsi_meta.go`、`cmd/server/rsi_orchestrator.go`、`cmd/server/rsi_campaign_runner.go`、`cmd/server/rsi_next_round_wiring_test.go`。限制：尚未作用于 continuity 调度器队列优先级。
- `[P04-02/H] 已完成（含保留缺口）`：CapabilityRegistry 五域真实注入——`BuildRSICapabilityCheckerSet` 注册 strategy/skill/plugin/ui/workflow 五个真实适配器并接入 `RSIProductionEvaluator.EvaluateCapability`/`EvaluateWithGate`；错误/NaN/Inf/缺指标按 fail-closed 失败，未知契约 unavailable；retrieval 仍留 knowledge 包（私有端口不可注入）、skill-execution 未实现保持 unavailable。证据：`TestBuildRSICapabilityCheckerSetCoversFiveDomains`、`TestRSICapabilityRealCheckers*`、`TestRSICapabilityGateMetricPolicies`、`TestRSIProductionEvaluatorEvaluateCapabilityRequiresInjection` 全绿；`internal/evaluation`、`internal/interaction`、`internal/knowledge` 套件 ok。文件：`cmd/server/rsi_capability_registry.go`、`cmd/server/rsi_evaluator.go`、`cmd/server/rsi_orchestrator.go`、`cmd/server/rsi_capability_registry_test.go`。
- `[阻塞-非B战线] 待协调`：`TestRSIP01ChatGoalCreationAndDeduplication` 因并行 campaign 状态机改动（research 失败置 status=unknown 先于 goal_status 守卫）失败；HEAD 无 `CampaignStatusUnknown`，属未提交改动引入，需该战线 owner 修复或更新测试。
