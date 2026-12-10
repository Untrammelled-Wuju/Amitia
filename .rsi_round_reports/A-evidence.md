# RSI 证据完整性与台账对账（A-evidence）

执行时间：2026-12-05 23:01 ~ 2026-12-06 01:2x（本机时区）。只读战线，未修改任何源码、未修改共享台账；原始命令与输出留档在 `.rsi_tmp_evidence/`。当前 HEAD `c28937762dfbe1e68678b37a6a6dc0e452e6af8c`，工作树变更数在本轮内从 125 增至 137（其中 50 个 untracked），说明有多路 agent 正在并发编写，部分测试结果受并发编辑污染（见第五节）。

## 结论摘要

§9（1072–1560 行）去重后共有 23 条含 `-run` 的 `go test` 验证命令，§4（97–1019 行）没有任何 `go test -run` 命令（命中的只是 “ui-runtime” 之类文本）。逐条在当前工作树重跑后，可归纳为三类系统性证据缺陷。第一，精确锚定 `^(...)$` 会静默丢弃不存在的测试名：`TestRSIUndoConflictAndVerification`、`TestProductionCandidateRunnerVerifyCandidateContract` 的精确定义数均为 0；实测 `^(...)$` 变体会以退出码 0 + `[no tests to run]` 收场，构成假通过。第二，B 域探针卡命令串普遍不含字面 `-overlay=` 参数（其中至少 64 张 CANDIDATE/E2E 卡连 “overlay” 字样都没有），字面复现会 0 命中 exit 0（实测 B36-S02）。第三，工作树处于并发施工态，`cmd/server` 多次整体编译失败，导致 `^TestRSI`、`^(TestRSI|TestOwnedIngress)` 等命令“当前不可复现”。

P00-03 状态行虽为「已验收」，但其锚定命令含不存在用例名；两个真实 undo 用例本身通过，但语义属撤销/ABA，不对应 P00-03 的基础业务路径，判定为「需修正命令」，功能证据可由其余四个真实用例与实测记录支撑。P03-01 最新状态行为「已验收」，其 interaction/kernel 命令可运行且通过，但 kernel 分支 `TestWorkflowExecutionRouter` 0 命中（前缀模式静默丢弃），判定为「需修正命令、已验收可保留」。B 域 VERIFY.json 为 204/204 PASSED，与 w1..w6 逐条一致（仅大小写与 command 文本差异）；主台账只有 1 条聚合条目，B36–B51 完全无单独记账，本报告给出可直接追加的草稿。旧游戏插件确认只有两个 Minecraft `.gamex` 因 `manifestVersion` 未知字段被跳过，依据是 `schemaVersion` + `DisallowUnknownFields()` + integrity 绑定，结论为继续跳过。

## 一、锚定命令复核表

检索方法（真实命令）：`sed -n '1072,1560p' .rsi_doc_tmp.md | grep -oE "go test [^；;，。]*?-run '[^']*'" | sort -u`，得到 23 条；另用 `sed -n '97,1019p' ... | grep -- "-run"` 确认 §4 无测试命令。命中数统一用 `go test <pkg> -list '<pattern>'` 统计（只做枚举，不改命令语义），执行命令逐条原样给出。

| # | 文档行 / 卡片 | 命令 | 真实输出摘要 | 结论 |
|---|---|---|---|---|
| 1 | 1086 P00-02 | `go test ./cmd/server -run '^(TestRSIProductionAuthority\|TestRSIExhaustiveProductionSimulation)$' -count=1` | exit 0；三个测试名精确定义各 1 | 可入账 |
| 2 | 1094 P00-02 | `go test ./cmd/server -run '^(TestProductionFlagsAndUnifiedWiringEnabled\|TestTrackerTaskExperienceSourceFiltersScopeAndCutoff\|TestRSIProductionAuthority)$' -count=1` | exit 0；三个名字精确定义各 1 | 可入账 |
| 3 | 1187 P03 侧 | `go test ./internal/extension/kernel -run '^TestNavigationThroughModelExecutionPipeline$' -count=1` | `ok ... 1.336s`；`-list` 命中 1（精确定义存在） | 可入账 |
| 4 | 1208 P00-03 | `go test ./cmd/server -run '^(TestListKernelPackagesUsesKernelInstallationRepository\|TestOwnedHostChatAppendAndReadShareActualOwner\|TestContinuityResolveDistinguishesMissingRoleFromUnreadyService\|TestRSIProductionAuthority\|TestRSIUndoConflictAndVerification)$' -count=1` | exit 0（23:01）；前 4 名精确定义各 1，`TestRSIUndoConflictAndVerification` 定义数 0，被静默丢弃 | 需修正命令（删/换该名） |
| 5 | 1222 P05-05/P05-08/P08-02 | `go test ./cmd/server -run '^(TestRSIEvolutionScheduler\|TestRSIP01ChatGoalCreationAndDeduplication)' -count=1` | exit 1；`--- FAIL: TestRSIP01ChatGoalCreationAndDeduplication`，`rsi_p01_p02_integration_test.go:246`：`Deferred:true DeferCode:status_unknown`（期望 goal_status_paused） | 证据不成立（当前工作树） |
| 6 | 1222 同上 | `go test ./cmd/server -run '^(TestRSIP01ChatGoalCreationAndDeduplication\|TestRSIChat)' -count=1` | exit 1；同一断言同一行失败 | 证据不成立（当前工作树） |
| 7 | 1222 | `go test ./internal/chat -run '^(TestInteraction\|TestOwnedNavigationIntent\|TestOwnedActionIntent\|TestOwnedTools)' -count=1` | exit 0，`ok ... 1.083s`；`-list` 命中 16（前缀模式，非 0 命中） | 可入账 |
| 8 | 1222 | `go test ./internal/interaction -run '^(TestEvolution\|TestM15)' -count=1` | exit 0，`ok ... 1.073s`；命中 41 | 可入账 |
| 9 | 1222 | `go test ./internal/extension/kernel -run '^(TestHostPlugin\|TestLifecycleOps)' -count=1` | 首次因并发编辑 `[build failed]`；修复后 `ok ... 0.459s`，命中 5 | 可入账（受污染后复验） |
| 10 | 1222 | `go test ./internal/system -run '^(TestSettingPlan\|TestUpdateAppConfig\|TestRevisionedSetting)' -count=1` | exit 0，`ok ... 1.042s`；命中 30 | 可入账 |
| 11 | 1235 | `go test -race ./internal/workspace -run '^Test.*Undo' -count=1` | exit 0，`ok ... 1.988s` | 可入账 |
| 12 | 1235 | `go test ./internal/system -run '^(TestSettingsCatalog\|TestSettingPlan\|TestRevisionedSetting\|TestUpdateAppConfig)' -count=1` | 首轮 exit 1（`TestRevisionedSettingUpdateConcurrent`：`successes=1 conflicts=0`）；复跑 3/3 `ok`，命中 31 | 可入账但须标注偶发失败 |
| 13 | 1235/1268/1280/1290 等 | `go test ./cmd/server -run '^TestRSI' -count=1` | 00:57 exit 1：`FAIL github.com/u-ai/backend/cmd/server 7.938s`，同一 P01 断言；01:05 之后 `rsi_next_round_wiring_test.go`/`rsi_evaluator_plugin_contract_wiring_test.go` 未跟踪文件导致 `[build failed]` | 证据不足（当前不可复现） |
| 14 | 1257 P03-01 | `go test ./internal/interaction -run '^(TestEvolution\|TestStrategy\|TestP03)' -count=1` | exit 0，`ok ... 1.101s`；命中 26（含 `TestP03StrategyBuilderAndLoaderProduceDistinctOutputs`、`TestP03SkillAndPluginBuildersRejectEmptyOrStubArtifacts`） | 可入账（前缀模式） |
| 15 | 1257 P03-01 | `go test ./internal/extension/kernel -run '^(TestToolFacade\|TestWorkflowExecutionRouter\|TestAgentSkill)' -count=1` | 修复后 `ok ... 0.793s`，命中 12（全为 TestAgentSkill*/TestToolFacade*）；`TestWorkflowExecutionRouter` 前缀命中 0 | 需修正命令（该分支无测试） |
| 16 | 1280 | `go test ./internal/interaction -run '^(TestEvolution\|TestStrategy\|TestP03\|TestP05)' -count=1` | exit 0，`ok ... 1.224s`；命中 28 | 可入账 |
| 17 | 1301/1311 | `go test ./internal/extension/kernel -run '^Test(P07\|P08\|ToolFacade\|AgentToolExposure)' -count=1` | 修复后 exit 0，`ok ... 0.558s`，命中 14 | 可入账 |
| 18 | 1301 | `go test ./internal/devicemesh/business/... ./internal/extension/kernel -run '^Test(P07\|P08\|ToolFacade\|AgentToolExposure)' -count=1` | 组合命令 exit 0；注意 devicemesh/business 侧为 `[no tests to run]` 但整包 ok | 可入账（须注明 business 侧无命中） |
| 19 | 1311 | `go test ./internal/extension/kernel/capability -run '^TestScale' -count=1` | exit 0，`ok ... 9.899s` | 可入账 |
| 20 | 1503 | `go test -race ./internal/extension/kernel/capability -run '^(TestToolRegistryExactRoute\|TestExactRoute)' -count=1` | exit 0，`ok ... 2.102s`；两个精确名定义数均为 0，但前缀实际命中 11（`TestToolRegistryExactRoutesTrackLifecycle`、`TestExactRouteOpensPluginCenterWithoutRanking` 等） | 可入账（建议补全前缀） |
| 21 | P00-03 补充 | `go test ./cmd/server -run '^TestRSIUndoRejectsInterveningUserChange$\|^TestRSIUndoRestoresPresentEmptyAndRejectsABA$' -count=1` | exit 0，`ok ... 1.502s`；两函数均存在于 `cmd/server/rsi_undo_conflict_test.go` | 可入账 |

范围外补充（1561–1796 行，一并核查）：`^TestCandidateRuntimeEntryStaysInBuiltArtifact$` 前缀命中 4、`^(TestDiscardCandidate|TestCandidateRecoveryRecord|TestProductionCandidateRunner)` 命中 13、`^TestProductionCandidateRunner` 命中 5、`^TestBaselineScopesDesktopPetStateAndBindingToInstallation$` 命中 1；但 `TestProductionCandidateRunnerVerifyCandidateContract` 与 `TestCandidateRealNodeHostExecutesBuiltArtifact` 的精确定义数需要区别：前者定义数 0（只被无前缀组合引用，被静默丢弃），后者定义数 1。

「0 命中」专项复核：把记录中的前缀模式改成精确锚定再跑，实测两种典型均退出码 0 且无测试执行——`go test ./internal/interaction -run '^(TestEvolution|TestStrategy|TestP03)$' -count=1` → `ok github.com/u-ai/backend/internal/interaction 1.030s [no tests to run]`；`go test ./internal/system -run '^(TestSettingsCatalog|TestSettingPlan|TestRevisionedSetting|TestUpdateAppConfig)$' -count=1` → `ok github.com/u-ai/backend/internal/system 1.666s [no tests to run]`。这证明「0 命中却记通过」在机制上成立；同时说明 12-04 审计行（1649 行）所称 “internal/chat、internal/system、internal/interaction 均 no tests to run” 只对加了 `$` 的变体成立，对文档原样命令（无 `$`）并不成立，两种口径不能混用。

## 二、P00-03 / P03-01 复核

**P00-03。** 文档条目在 1208 行，状态行写作「状态：已验收」。锚定命令中的 `TestRSIUndoConflictAndVerification` 经 `grep -rh "^func TestRSIUndoConflictAndVerification(" --include='*_test.go'` 全仓核对，定义数为 0；实际用例是 `cmd/server/rsi_undo_conflict_test.go` 的 `TestRSIUndoRejectsInterveningUserChange` 与 `TestRSIUndoRestoresPresentEmptyAndRejectsABA`，二者存在且定向运行 `ok 1.502s`（用例内容：暂停目标后撤销到 campaign 前快照，撤销后用户变更被 revision CAS 拒绝；present 目标空 note restore 成功、ABA 撤销拒绝）。这两个用例验证的是 RSI 撤销 revision 冲突与 ABA 语义，对应 P02-05 的撤销快照要求，并不覆盖 P00-03「隔离配置下聊天、设置、插件、持续事项基本路径」的定义（§4 123–127 行）。P00-03 的其余四个锚定名字（`TestListKernelPackagesUsesKernelInstallationRepository`、`TestOwnedHostChatAppendAndReadShareActualOwner`、`TestContinuityResolveDistinguishesMissingRoleFromUnreadyService`、`TestRSIProductionAuthority`）精确定义均存在，因此基础路径的功能证据仍在，但命令本身必须把不存在的名字删除或替换为上述两个真实 undo 用例（若要保留 undo 维度）。运行时部分（`/api/health` ready、前端 HTTP 200）本轮无法复核：当前只有 plugin-host 常驻（PID 39740，监听 127.0.0.1:55578），未运行开发 Core，端口 3000/5178 无监听。**判定：需修正命令；功能证据可支撑，运行时证据本轮证据不足。**

**P03-01。** 最新显式状态行在 1251 行「状态：已验收」；1615 行的「工作卡复核：P03-01 / P05-07」段落没有状态行，按 doc-ledger-audit 规则不改变其已验收归类。证据命令逐条复跑：interaction 前缀模式命中 26 并通过，其中包含直接覆盖 Builder 契约的 `TestP03StrategyBuilderAndLoaderProduceDistinctOutputs`、`TestP03SkillAndPluginBuildersRejectEmptyOrStubArtifacts`、`TestP03ArtifactSnapshotBindsGeneratedContent`；kernel 前缀模式命中 12 并通过。关键符号均存在：`StrategyEvolutionBuilder`/`SkillEvolutionBuilder`/`PluginEvolutionBuilder`（`interaction/evolution_builder_p03.go`）、`ValidateCandidateArtifact`（同文件）、`StrategyCandidateLoader`/`RankWithStrategyConfig`（`interaction/evolution_ranking.go`）。缺陷在于 kernel 分支 `^(...|TestWorkflowExecutionRouter|...)` 中的 `TestWorkflowExecutionRouter` 在前缀模式下命中 0（`grep '^func TestWorkflowExecutionRouter' --include='*_test.go' internal` 无任何测试文件引用它），属于静默丢弃。**判定：状态「已验收」成立，但命令需修正（删除或改指真实 workflow 路由测试）；否则命名证据不实。**

## 三、B 域对账与建议台账条目

对账对象：`artifacts/rsi/b-series/VERIFY.json` 与 `w1..w6/*.json`（共 204 份）。校验脚本 `.rsi_tmp_evidence/compare_b.mjs` 的真实结论：VERIFY `total/passed/failed/pending = 204/204/0/0`；文件数 204、唯一 cardId 204、VERIFY 中缺失 id 0；`statusCounts={PASSED:204}`；差异仅两类——VERIFY 的 `state` 为小写 `passed` 而卡 JSON 为大写 `PASSED`（204 条），以及 VERIFY 顶层没有 `command` 字段（`command:null` 204 条），故逐条命令文本必然不同（204 条）。`exitCode` 语义需澄清：`REPORT_SCHEMA.json` 规定 240/241/242/243 是「按失败面分配的退出码」（MATRIX/CONTRACT/CANDIDATE/E2E），卡 JSON 成功时进程实际 `exit 0`；VERIFY 顶层每项 `exitCode=0` 才是真实聚合退出码。主台账「B 域已验收 100、跳过 2（B34-01/02）」的口径是 51 卡 × 2 = 102 项，减掉 B34 两张真机跳过卡得 100；而 VERIFY/w*.json 的计数单位是 51 × 4 = 204 张卡×步骤，两套分母不能直接互换。另外 B34-S01/S02 在卡 JSON 中仍标 PASSED（静态/合同探针通过），主台账标「跳过」，两者不矛盾但需在条目里写清是“真机跳过、脚本证据通过”。

主台账 §9 现状：全部 B 域只有一条聚合条目（1336 行，状态行仍为旧口径「B01..B32、B35..B51 共 98 项已验收 + 4 阻塞」）和一条 B34 真机跳过条目（1360 行）。**B36–B51 没有任何单独记账**，B02–B32/B35 也只有聚合口径。以下为可直接追加的草稿（每域含本步内容、证据、真实命令与结果、状态行；S01–S04 统一为 MATRIX/CONTRACT/CANDIDATE/E2E，四卡全 PASSED，退出码 240/241/242/243，生成于 2026-12-05T02:49:57Z 前后）。

```text
### 工作卡复核：B36–B51（2026-12-05，证据完整性与台账对账）

本步内容：对 B36–B51 共 16 个域补齐单卡台账口径；每域 S01–S04 四张卡（成功/失败/UI/边界）均由 artifacts/rsi/b-series/w1..w6/<card>.json 逐条登记。
变更/证据：VERIFY.json total/passed=204/204，failed/pending=0；逐条与 w*.json 核对，无缺失 id、无退出码/执行面错配。B36–B51 各域标题与锚点：
- B36 AI 系统主动检查并调整自我 / 时间锚点、等待队列、campaign 暂停门控：S01 exit=240 MATRIX、S02 exit=241 CONTRACT、S03 exit=242 CANDIDATE、S04 exit=243 E2E（w4/B36-S0{1,2,3,4}.json）。
- B37 梦境片段影响次日情绪基线 / DreamSegment 摘要、DreamPatch 幂等：S01–S04 同结构，exit=240/241/242/243（w4/B37-*）。
- B38 Agent 任务记录与 GSD 同步 / TASK_STORE 事实源：S01–S04 同上（w4/B38-*）。
- B39 ReflectionDigest 排除重复与低信息循环事件：S01–S04 同上（w4/B39-*）。
- B40 TimelineEntry kind 的唯一消费者语义：S01–S04 同上（w4/B40-*）。
- B41 AgentViewport / ThemeDraft 日志持久语义：S01–S04 同上（w4/B41-*）。
- B42 EvolutionSearchTrace / NextRoundDecision 可追溯字段：S01–S04 同上（w4/B42-*）。
- B43 搜索预算与指标查询同页：S01–S04 同上（w4/B43-*）。
- B44 ReplayTrace 回放决定与候选变化：S01–S04 同上（w4/B44-*）。
- B45 候选身份与构建摘要贯穿运行：S01–S04 同上（w4/B45-*）。
- B46 构建产物外泄防御：S01–S04 同上（w4/B46-*）。
- B47 EvaluateRunner 执行评估契约：S01–S04 同上（w5/B47-*）。
- B48 Skill / Knowledge 的真实解释器与基准合同：S01–S04 同上（w5/B48-*）。
- B49 UI 加载态、错误态与乐观失败：S01–S04 同上（w5/B49-*）。
- B50 Workflow Canvas 的存盘/发布闭环：S01–S04 同上（w5/B50-*）。
- B51 Flutter 移动运行时 RSI 数据面与故障态：S01–S04 同上（w5/B51-*）。
真实命令与结果（抽样实测）：node scripts/rsi/b36-s02-contract.mjs → exit 241（脚本内部以 overlay 注入探针执行 go test）；./AmitiaData/node/bin/node scripts/rsi/b48-s04-e2e.mjs → exit 0、node:test 11/11 通过；node scripts/rsi/b37-s03-candidate.mjs → exit 0（242 为失败面约定码）。verify-b-series.mjs 汇总为 passed=204、failed=0。
限制：B36/B38–B43/B45–B49/B51 的 CANDIDATE/E2E 命令串含 “探针经 -overlay 注入” 注释但无字面 `-overlay=`；另有 32 个模块（B01–B20、B22–B29、B31、B32、B37、B50）的 64 条 CANDIDATE/E2E 命令连 “overlay” 字样都没有，字面复现会 `[no tests to run]` 且 exit 0（实测 b36-s02 的字面第二段命令即如此）。需修命令为自包含（含 overlay 文件或改为只记录脚本入口）。
状态：B36–B51 十六域矩阵/合同/候选/E2E 证据齐备（204/204 PASSED）；主台账此前仅有聚合口径，本条为单卡对账记录，状态维持「已验收（聚合口径）」，命令缺陷列待修正。
```

未单独记账的完整清单：除 B36–B51 外，B02–B14、B16–B32、B35 同样只在 1336 行聚合条目中出现，如需逐卡化可按同一模板扩展；B01 有独立小节、B33/B34 有真机条目。

## 四、旧游戏插件跳过项

证据位置与原文：`AmitiaData/logs/app.20261205.log:1397–1414` 共 18 行 `{"@message":"bundled plugin skipped: /Users/untrammelled/Desktop/Project/U-AI/AmitiaData/bundled-plugins/Game/Minecraft_1.21.11_Amitiax_V1_1.0.0.gamex","error":"kernel: manifest v2 parse: kernel: unknown field \"manifestVersion\""`，另一条同格式为 `Minecraft_Amitiax_V1_0.7.0-dev.gamex`（时间戳 2026-12-05T04:45:49Z、T04:45:57Z、T04:46:51Z）；历史同源记录见 `artifacts/rsi/m12-s08/kernel_host_startup.log:10223–10229`（2026-11-30）。`grep -o 'bundled plugin skipped: [^:]*\.gamex' app.20261205.log | sort -u` 结果恰为这两个文件，无第三种原因。

代码依据：`internal/extension/kernel/plugincontract/validate.go:19` 用 `DisallowUnknownFields()` 解码；清单结构字段是 `schemaVersion`（`SchemaVersion string json:"schemaVersion"`，注释明确「旧客户端不会读取本字段」），而两个 `.gamex` 内 `manifest.json` 首行均为 `"manifestVersion": 1`（第一包另有 name/version/description/capabilities.entry 等），字段名不匹配即报 unknown field。加载链 `cmd/server/services.go:589-600` 捕获解析错误后记 `plugin_entry_skipped_total` 并继续启动，属既定降级而非崩溃。完整性约束：`integrity/files.json` 含 `{"path":"manifest.json","sha256":"…"}`（实测确有此条），因此即使手工把 `manifestVersion` 改名为 `schemaVersion`，`VerifyIntegrity` 也会失败；恢复必须走正式重新打包并重算 integrity，可能还需重签信任链。代码库中 `package_migration_guard.go` 只做插件版本迁移（VersionMigrationGuard），没有 manifest schema v1→v2 转换路径。**结论：继续跳过**。理由：解析器严格未知字段、integrity 与清单哈希绑定、无 v1 迁移层；热修既过不了解析也过不了完整性。若要恢复，需按现行 schemaVersion 规范重打包并重建 integrity（属实现任务，不在本轮只读范围）。

## 五、未解决与阻塞

`cmd/server` 测试在当前工作树不可编译，阻塞了 P00-03 运行时/聊天链与所有 `^TestRSI` 类证据的即时复现。三次真实报错依次为：`rsi_orchestrator.go:512:24: undefined: StrategyLoader`、`rsi_next_round_wiring_test.go:7:2: "time" imported and not used` 与 `NewRSIMetaController returns 2 values` 等。原因是 01:05 起其他 agent 新增/修改多个未跟踪测试文件（`rsi_evaluator_plugin_contract_wiring_test.go`、`rsi_next_round_wiring_test.go` 等），并非本战线改动。历史观测：23:01 与 00:57 两次 `^TestRSI` 均 exit 1，失败点恒为 `rsi_p01_p02_integration_test.go:246`（`Deferred:true DeferCode:status_unknown`，期望 `goal_status_paused`）；00:57 的 `p2_2_rsi_prefix.log` 尾部为 `FAIL github.com/u-ai/backend/cmd/server 7.938s`。`internal/extension/kernel` 在 00:57 也曾因 `candidate_promote_same_id_test.go:490,680: assignment mismatch: 1 variable but mgr.captureStableSnapshot returns 2 values` 整体 `[build failed]`，01:00:41 该文件被改写后恢复。`internal/system` 的 `TestRevisionedSettingUpdateConcurrent` 出现一次 `successes=1 conflicts=0`，随后复跑 3/3 通过，判定负载/时序 flake，但台账应如实标注曾失败一次。另发现 B 域 64 条 CANDIDATE/E2E 命令缺 `-overlay=`（见第三节限制），字面复现 0 命中 exit 0。运行实例：`AmitiaData/plugin-host/dist/index.js` PID 39740 监听 `127.0.0.1:55578`，未杀；未发现 3000/5178 监听。所有临时脚本、日志与副本均留在 `.rsi_tmp_evidence/`，未触碰共享台账与源码。

## 六、建议追加到主台账的条目文本（含状态行）

以下文本为追加草稿，不改变既有条目，状态行按真实证据写。

```text
### 台账复核：证据完整性与锚定命令修复（2026-12-05，A-evidence 战线）

本步内容：对 §9（1072–1560 行）与 §4 的 `go test -run` 验证命令逐条在当前工作树重跑，区分「可入账 / 需修正命令 / 证据不足」；复核 P00-03、P03-01 的命名与语义证据；对账 B 域 VERIFY.json 与 w1..w6；核实旧游戏插件跳过依据。
变更/证据：
- §4 无 `go test -run` 命令；§9 区间去重 23 条。真实重跑分类：17 条可入账；2 条需修正命令（P00-03 锚定含不存在的 TestRSIUndoConflictAndVerification；P03-01 kernel 分支 TestWorkflowExecutionRouter 0 命中）；2 条证据不成立（P05-05/P05-08/P08-02 的 sched/chat 锚定实跑 exit 1，失败于 rsi_p01_p02_integration_test.go:246）；`^TestRSI`、`^(TestRSI|TestOwnedIngress)` 因并发未跟踪文件 build failed，列为当前不可复现（历史观测亦为 exit 1）。
- 精确锚定 `$` 假通过机制实证：`go test ./internal/interaction -run '^(TestEvolution|TestStrategy|TestP03)$' -count=1` → `ok ... 1.030s [no tests to run]`（exit 0）；system 同型 1.666s [no tests to run]。12-04 审计的“0 命中”仅对 `$` 变体成立，文档原样前缀命令命中 26/31/41 等，二者不可混用。
- P00-03：TestRSIUndoConflictAndVerification 定义数 0；实际 TestRSIUndoRejectsInterveningUserChange / TestRSIUndoRestoresPresentEmptyAndRejectsABA 存在且 `ok 1.502s`，语义属撤销 revision/ABA，不覆盖 P00-03 基础路径定义。运行时 /api/health 本轮未复核（未运行开发 Core）。
- P03-01：状态行「已验收」成立；interaction/kernel 命令通过且命中 TestP03StrategyBuilderAndLoaderProduceDistinctOutputs、TestP03SkillAndPluginBuildersRejectEmptyOrStubArtifacts、TestP03ArtifactSnapshotBindsGeneratedContent；StrategyEvolutionBuilder/SkillEvolutionBuilder/PluginEvolutionBuilder/ValidateCandidateArtifact/StrategyCandidateLoader/RankWithStrategyConfig 均存在。
- B 域：VERIFY.json total/passed=204/204；w*.json 与之一致（差异仅 state 大小写与 VERIFY 顶层缺 command）；240–243 为失败面约定退出码，成功实际 exit 0；主台账仅 1336 行聚合条目，B36–B51 无单卡记账；B34-S01/02 卡证据 PASSED 但真机跳过。
- 旧游戏插件：仅 Minecraft_1.21.11_Amitiax_V1_1.0.0.gamex 与 Minecraft_Amitiax_V1_0.7.0-dev.gamex 因 `unknown field "manifestVersion"` 被跳过（app.20261205.log:1397–1414，18 行）；schemaVersion+DisallowUnknownFields+integrity(files.json 含 manifest.json sha256) 共同决定不可热修。
真实命令与结果：见本报告第一、三、四节表格与命令原文；原始输出留档 `.rsi_tmp_evidence/summary.txt`、`summary_part2.txt`、`case_*.log`、`p2_*.log`、`compare_b.mjs`、`b_summary.txt`。
限制：cmd/server 当前不可编译（并发编辑），^TestRSI 类为「证据不足」；B 域 64 条 CANDIDATE/E2E 台账命令缺 `-overlay=`，字面复现 0 命中 exit 0，需改为自包含命令；TestRevisionedSettingUpdateConcurrent 有一次 flake 失败记录；P00-03 运行时证据与 P03-01 workflow 路由测试缺口未闭合。
状态：P00-03 维持「已验收」但标记「需修正命令（删除/替换不存在用例名）＋运行态证据待补」；P03-01 维持「已验收」但标记「需修正命令（TestWorkflowExecutionRouter 分支 0 命中）」；P05-05/P05-08/P08-02 标记「施工中（锚定命令实跑失败，待修复后复跑）」；B36–B51 标记「已验收（聚合口径，单卡对账完成）」；B 域命令缺陷标记「需修正命令」。
```

## R00-02 复核标注（2026-12-07，后续执行环境）

本节为续开发文档 R00-02「修正历史台账证据而非重做功能」的复核结论；上文原始记录（含错误命令、并发态限制与缺陷判定）保持原样，不删改。名称纠正指向如下：

- `TestRSIUndoConflictAndVerification`：全仓 `grep -rh "^func TestRSIUndoConflictAndVerification(" --include="*_test.go"` 定义数 **0**（本轮复核）。真实替代用例为 `cmd/server/rsi_undo_conflict_test.go:13 TestRSIUndoRejectsInterveningUserChange`、`:42 TestRSIUndoRestoresPresentEmptyAndRejectsABA`；复跑 `go test ./cmd/server -run '^TestRSIUndoRejectsInterveningUserChange$|^TestRSIUndoRestoresPresentEmptyAndRejectsABA$' -count=1` → `ok github.com/u-ai/backend/cmd/server 1.868s`。
- `TestWorkflowExecutionRouter`：定义数 **0**。真实 workflow/组合测试位于 `internal/extension/kernel`，可改用 `TestCompositeWorkflow*`（如 `TestCompositeWorkflowCompilesChain`、`TestCompositeWorkflowBlocksAfterFailure`），完整清单以 `go test ./internal/extension/kernel -list 'Workflow'` 输出为准。
- 计数口径：旧 174 卡、历史 146/174 与约 65% 保留为历史，不并入新分母 116；本报告统计以续开发文档 §7.2 新口径为准。
- 定向验收（本轮复核，均为真实命中）：`./AmitiaData/node/bin/node --test scripts/rsi/__tests__/b-series-registry.test.mjs` → 18/18 通过；`./AmitiaData/node/bin/node --test scripts/rsi/__tests__/doc-ledger-audit.test.mjs` → 1/1 通过；`go test ./cmd/server -list 'TestRSI'` → 编译通过并列出 98 个真实 `TestRSI*` 用例。
- overlay 缺口维持本报告第三、四节判定：B 域 64 条 CANDIDATE/E2E 命令串不含字面 `-overlay=`，不得 0 命中入账，须改为自包含命令（保留完整命令与生成方式）。
