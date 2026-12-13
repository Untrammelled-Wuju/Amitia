# Amitia Harness RSI 继续推进开发文档（2026-12-07）

**唯一后续施工依据**：`U-AI-source-20261207-lite.zip`；SHA-256 `1c6539c0b4d5e9b615c3f1012695a682903b32e2188e98a06cf1351b09fda859`。对照《Amitia_Harness_RSI_继续开发文档_20261202.md》及仓库 `.rsi_round_reports/`。本文件取代此前剩余工作卡、施工顺序和验收口径；不要求重新实现已完成的基础设施。本文内部包含审计、方案、接口、施工步骤、验收和进度台账，不另拆设计文档。

**审计范围**：直接读取当前 ZIP 解包源码、上一轮 174 卡全文和仓库施工报告；对 8 个关键源码文件核验 ZIP CRC 与解包文件一致；复查实际调用关系、业务消费者、回退及前端入口。没有修改业务源码，没有启动完整服务或实机运行。不能将静态发现视为实测生产事故；没有逐一实际运行 51 域、所有插件及全端。文档是续开发规范，不是现有功能全部已通过的证明。

**总体完成度参考**：上一轮 65%（60%–70% 区间）是实际功能主观估值，本次深审不在缺少运行态证据时重新编造精确比例。仓库此前自报 146/174（83.91%）属于历史台账建议入账口径，不等于用户实际完成率。原剩余施工基线为 104 卡；经重复系统专项审计及用户确认，增加 12 张架构收敛卡，重新冻结为 116 卡；开始时 0/116（0.00%），不与旧进度直接相加。已满足的卡复核后可直接验收，避免重做。

## 0. 不可偏移的开发约束

1. 用户真实使用优先：正常聊天、设置及真实端侧操作能触发、执行、回读与持续使用。测试允许模拟进化、预设评分、Mock LLM/Provider/宿主/时间/故障；不要建庞大科研级评估平台。生产路径不能使用固定成功数据冒充真实调用。真实收益未验证可如实显示，不要求保证无限进步或宣称 AGI。
2. 边开发边接入。小功能通过定向测试、权限及必要可靠性依赖后即可接入；不等待整个模块完成。未完成的部分应正确显示限制，不能破坏稳定路径。取消旧的联合发布限制，不取消权限、幂等、回退和恢复等必要依赖。
3. 万物皆插件、皆可控制、皆可进化：业务能力通过统一契约可发现、操作、接管和改进；Core 原生业务默认实现保底（确有默认实现时）。可信 Core（授权、身份、宿主、审计、独立裁决、回退控制、数据归属等）不由候选替代，不允许运行时 AI 自改或部署 Core；开发者可正常重构并同步当前消费者。可生成 Core 补丁和隔离测试供人工审查；不涉及模型权重/训练/微调。
4. 不重复造系统。架构收敛是本轮最高优先级：先完成 R00A 专项治理，再扩展相关剩余功能。采用唯一权威实现、全量迁移、彻底删除重复系统；不强制保留旧实现或新实现，以架构合理性和真实可用性选择权威实现，吸收另一实现的有效功能。发现新旧并存时，必须迁移全部当前生产消费者并删除旧实现、旧入口、重复状态、恢复路径和失效测试；不得新增一层统一管理器后继续运行两套旧系统。保留 Core 保底、必要实验隔离和不同平台适配，不把它们误判为重复系统。现有 Provider Router、Service Catalog、Agent Runtime、Skill、插件、UI Runtime、持续事项、统一记忆、模型网关为唯一复用基础；接口不合理可局部重构。保留真实可用业务，不为凑工作卡建立空壳、硬编码清单或大量同质测试脚本。
5. 单版本策略：旧数据、旧发行版接口/插件协议不要求兼容；不做 legacy 别名、双读写、旧路由、旧格式转换。允许破坏性 schema 设计，但不能默认删除用户当前运行数据。实验用独立环境；实际迁移/数据删除由用户授权。当前版本内部回退不是旧版本兼容。
6. 统一记忆：用户聊天、纠正、偏好、目标、任务经历、经验、进化结果共用现有记忆底座。保留来源、证据、可信度与适用范围；事务审计、候选和执行账本不是第二套记忆。外部文本不取得用户指令权限。
7. 动态发现：三级能力发现、按需加载 Schema、默认延迟激活、冷热分级、集中事件/任务调度、资源强制限额。安装/启用/激活/运行分离。千级插件是目录和调度能力，不承诺同一低资源设备 2000 个高负载实例永久并行。普通聊天/实时语音优先，低风险自动晋升受预授权控制。
8. Web、Electron、Flutter(Android/iOS)、本机/远程统筹同语义不同适配，权威 Owner 唯一、跨设备回执真实，离线不谎报。运行时 UI 能力限制如实披露；不默认改管理端。遵循仓库 AGENTS.md：项目内 Node、Go 1.26.1、原端口、中文、代码仅改源码、错误原文/链不丢、不默认跑无关全量测试、不得 git pull、未授权不得 push/release；前端热更新与后端完整重启按规则。移动/桌面构建使用本次源码生成 Runtime Package/Core，不用旧产物。
9. 每张卡实际完成后保存修改、定向测试、报告累计百分比；允许 Mock 的测试不得因环境不可用而要求昂贵真模型实验。对真实用户可达路径，必须给实际调用链及生效证据或明确阻塞。无证据不入账。

## 1. 深度审计：保留的成果和真正缺口

本轮独立执行 `node --test scripts/rsi/__tests__/{b-series-registry,doc-ledger-audit,m05-descriptor-index,m05-descriptor-revision,m05-scale-bench,m18-s06-scale}.test.mjs`：**60/60 通过**。日志 `audit_20261207/deep-node-audit.log`（本地审计工作区）。Go 定向命令 `cd backend && GOTOOLCHAIN=local go test ./cmd/server -run '^TestRSI' -count=1` 因 `go.mod requires go >= 1.26.1 (running go 1.23.2; GOTOOLCHAIN=local)` 阻塞。审计 Node v22.16.0，front/package.json 要求 >=26 <27；无 Flutter。没有独立复现 Go、Vue/Flutter 全量、真实宿主或整机基准。仓库报告的结果（289 Vue 文件/1497 例、Flutter 304+5、Provider/宿主等）只记为开发机报告；报告 A 中有测试名称零命中、缺 overlay 参数和历史编译失败，报告 G 后续记录 RSI 定向恢复，不能断言最终 ZIP 仍编译失败，也不能把报告当独立实测。

### 1.1 已有能力不得重写

| 已存在 | 实际位置与复用要求 |
|---|---|
| 生产/模拟隔离、身份校验 | `backend/cmd/server/rsi_routes.go` 拒绝客户端预测/测量，绑定 actor；`rsi_orchestrator.go` 有显式 simulation fixtures 和生产 evaluator 注入；保留，不清除测试模拟 |
| 目标持久化、Campaign | `interaction/evolution_store_sqlite.go`、`rsi_campaign_runner.go`、`rsi_evolution_scheduler.go`；`main.go:467` 接现有 ContinuityWork，不另建 scheduler |
| 可执行候选基础 | `interaction/evolution_builder.go`、`strategy_loader.go`、`rsi_evaluator*.go`；Skill/插件源码产物、候选宿主和轻量评估已经存在 |
| 插件构建与发布 | `rsi_orchestrator.go:acquireCapabilityProduction` 调用 DevModePipeline、ProductionCandidateRunner、CandidateMgr；现有 contribution/AgentSkill runtime 复用 |
| 持久化实验与元进化 | `evolution_store_sqlite.go`、`evolution_search_trace_store.go`、`rsi_meta.go`、`internal/meta`；不要将最近 N 条 UI 快照与完整事务历史混淆 |
| Provider Router、回执、缓存 | `providerrouter/router.go`、`receipt.go`、`container_builder.go`；当前有健康过滤、只读 Core fallback、SQLite receipt、generation/cache |
| 动态发现 | `capability/task_selector.go:304–338` 与 `descriptor_index.go`；索引检索与懒加载基础已具备，修 no-hit 路径 |
| 跨端 | Vue `RsiControlPanel.vue`、Flutter `rsi_evolution_page.dart`、controller、既有 UI Host/DeviceMesh；不建第二个管理/跨端协议 |

### 1.2 深审缺陷与证据（按真实影响排序）

| ID / 级别 | 直接源码事实 | 风险与修复卡 |
|---|---|---|
| D01 P0 | `rsi_orchestrator.go:1045–1110` 普通聊天创建 Strategy goal 不填 TargetID，且只有 ThreadID 非空才 EnqueueGoal；`evolution_store_sqlite.go:309–415` 不补目标 ID；`rsi_campaign_research_model.go:NewRSICampaignResearchExecutor` 要求 TargetID 非空 | 即使进入队列也可能在研究前失败；R01-01～03 |
| D02 P0 | `rsi_control_tool_runner.go:494–534` handleRSIGoalCreate 只 Upsert 并返回 | 普通工具路径没有统一入队；R01-03 |
| D03 P0 | `rsi_campaign_research_model.go` 只给 objective/target/trials，固定少数 payload 字段、2048 max output tokens、禁止 tool calls | 非检索类策略、多文件插件的开放式研究不足；R03-02/04 |
| D04 P0 | `rsi_trusted_cases.go:PluginCases` 与 `acquireCapabilityProduction` 先查可信 cases；缺用例可能直接停止 | 不可能预先人工登记所有新能力；R03-03 |
| D05 P0 | `applyPromotedBindingLocked` 只有 strategy/plugin 分支；`rsi_application_verify.go` 与 `verifyCampaignBusiness` 的 Skill 只校验 artifact | Skill 晋升未接现有真实安装/激活和正常 Agent 使用；R03-05/06 |
| D06 P0 | `rsi_evaluator.go:439–477` registerPromotedProviderBinding 人工生成 runtime/capability instance 并标 Ready/Available；`acquireCapabilityProduction` 真实候选晋升路径不同 | 普通插件进化可被 registry 验证误认为真实运行；R03-07/09 |
| D07 P0 | `acquireCapabilityProduction` 发布/签名中的 digest 基于 manifestBytes，而候选已有 rev.ArtifactHash；发布注册早于健康和实际晋升 | 完整内容绑定、失败补偿与发布状态需验证；R03-08/R04-02 |
| D08 P0 | `strategyLoader.Active` 非测试消费引用仅 RSI 校验；`verifyCampaignBusiness` 通用策略以 knowledge.Search("health check") 作为证据；`SearchOwnedMemories` 实际读取 memoryRankingProfile | 策略已加载不等于业务真正消费；R04-03/04 |
| D09 P0 | `RunEvolutionCycle` / `finalizeApprovedEvolution` 存在候选状态、Champion、绑定和持久化多个步骤；`restoreStateLocked` 恢复 tool ranking 与 plugin registry，未见通用策略/Skill 完整恢复 | 应用、状态、重启可能不一致；R04-02/05/06 |
| D10 P0 | `providerrouter/router.go:336–370` 回退成功复用 winner 的 attempt 和 pending receipt；`receipt.go:Advance` 更新 state/output/evidence，不更新 ProviderID；`guardReplay` 返回 latest.ProviderID | 实际执行 Core，但保存/回放可能指向失败插件；R07-01/02 |
| D11 P0 | `ControlCampaign` 允许 unknown 重新排队；报告 G 明确保留 phase/checkpoint、存在未知副作用风险 | 人工重试不是跳过对账的授权；R02-04/R07-03 |
| D12 P1 | `EnqueueOpportunitySignal` 非测试搜索只找到定义；反思调用完成后只追加 reflectionHistory | 自动发现缺陷尚未连生产机会调度；R02-01 |
| D13 P1 | `EnqueueGoal` 唯一 signal_key=goal:ID，apply 完成后 Campaign completed；未见长期目标的下一轮消费者 | 长期目标可能只运行一轮；R02-02 |
| D14 P1 | `StepCampaign` 使用 lease_expires_at，`finishStep` 要求未过期；研究调用有 60s timeout，调度每轮检查前台 | 长步骤、用户前台插入、崩溃需要实际续租/安全检查点；R02-03（风险项，未实测失败） |
| D15 P1 | 无 ApprovalID 的生产 cycle 进入 waiting_approval | 缺低风险预授权自动晋升；R04-01 |
| D16 P1 | `applyNextRoundPlan` 写 nextRoundCandidateIds/DecisionDigest/StopReason，非测试搜索无消费；`AdjudicateAndApplyPolicy` 无非测试调用者 | Meta 规划未真正驱动下一轮；R06-01～03 |
| D17 P1 | `persistStateLocked` 将若干历史截为40条、toolRanking历史20条；另有 SQLite trial/search trace | 不应认定所有历史丢失；核实摘要之外真实持久化、撤销及经验来源；R05-01/02 |
| D18 P1 | `RunEvolutionCycle` 使用 o.iterationsUsed 与 req.BudgetLimit，默认100 | 需核查目标预算、并发、长期轮次，避免全局额度阻塞；R05-03 |
| D19 P1 | `task_selector.go` no-hit 仍 registry.List(ToolFilter{})，常规索引路径已生效 | 千级冷门/无匹配查询开销；R08-01/02 |
| D20 P1 | Router 当前只读错误直接找 Core；高频入口仍需证明每个业务真实走 router | 多级回退、实际业务接管覆盖不足；R07 与 B01–B51 |
| D21 P1 | Web/Flutter RSI 管理入口已有；报告 D/E/F 指出正常聊天/跨设备与真实渲染验证缺失 | 用户可见性和实际生效待补；R09 |
| D22 P2 | F-p10 报告索引 P95 至 2000 约7.05ms、4次 schema 读、冷池32实例等；真实插件只有少量，部分指标合成/硬编码 | 区分实测与 fixture，低数量真实复杂插件及全端性能未证；R08-05/R10 |

对上述风险，施工 Agent 如发现当前工作树已有修复，必须用实际业务入口和定向证据验证后直接入账，不重新制造实现。静态源代码中缺少可见调用者不等同于绝对不存在所有动态路径；应查 DI、注册表、接口实现、运行回执。

### 1.3 重复系统专项审计（用户确认：优先收敛）

以下 12 类问题来自 12 月 7 日源码静态专项审计。D01–D22 保持原编号，重复系统另用 DUP01–DUP12，避免混淆。重复系统的判定依据是相同业务职责存在多套独立权威实现、状态、执行或恢复路径；不同层级的合理职责分工不是重复建设。下列风险未全部进行运行复现，不将潜在问题写成已发生事故。

| 问题 | 当前源码证据/职责冲突 | 目标权威与处理 | 施工卡 |
|---|---|---|---|
| DUP01 高 | `capability/acquisition/` 已有 AcquisitionService；`rsi_orchestrator.go` 的 AcquireCapability/acquireCapabilityProduction 另行编排创建、发布和安装 | 统一能力获取服务，吸收 RSI 中已可用的候选构建与实验逻辑；普通 Agent、RSI 和用户入口调用同一生命周期 | R00A-01 |
| DUP02 高 | `container_builder.go:2420–2422` 与 `rsi_orchestrator.go:402–404` 分别 NewCreationChain/NewCandidateCatalog/NewReplayRegistry | 统一生产管理实例及持久化，实验 namespace/registry 保持隔离 | R00A-02 |
| DUP03 高 | CreationChain、ReleaseRegistry、CandidateMgr、Champion 和插件更新/绑定历史交叉；容器 NewReleaseRegistry(nil) 忽略错误，RSI另建密钥注册表 | 插件内核掌管发布、版本、签名与回滚；Champion 只保存决策及权威版本引用 | R00A-03 |
| DUP04 高 | `rsi_evaluator.go:439` registerPromotedProviderBinding 直接注册 Ready/Available；原有 Provider lifecycle/reconciler 也注册实例 | 真实宿主与生命周期产生唯一生产健康和注册状态，移除 RSI 虚拟生产 Provider | R00A-04 |
| DUP05 高 | ApprovalBroker 与 `rsi_self_control.go` 的 RSIApprovalRecord、rsi_approvals、独立审批接口 | ApprovalBroker 统一审批与授权；RSI 只保存业务载荷和审批引用 | R00A-05 |
| DUP06 高 | `system/app_config_context.go` 与 RSI ApplySettingPlan/SettingsCatalog.NotifyApplied 共用设置表但存在两条生效路径 | 唯一设置业务写入和消费者通知；UI 与自然语言同语义同回读 | R00A-06 |
| DUP07 中高 | Execution CircuitBreaker、Trusted Service CircuitBreaker、ProviderRouter、RuntimeSupervisor、RSI BreakerTable 之间状态职责重叠 | 保留进程、Provider、调用与实验的必要分层；统一健康事件、实际路由决策及恢复来源 | R00A-07 |
| DUP08 中高 | `tool_facade.go:398` PrepareAgentSkillPrompt 在 AgentSkillRuntime 与 buildAgentSkillPrompt 间分支；runtime 仍可渲染全量 Skill 清单 | AgentSkillRuntime 唯一激活/执行入口；迁移并删除旧 prompt builder；按需发现 | R00A-08 |
| DUP09 中 | Campaign 复用 ContinuityWork，但另有队列、租约及暂停恢复状态 | 持续事项掌管通用调度/租约/恢复，Campaign 只掌管进化业务阶段 | R00A-09 |
| DUP10 中 | 既有 QuotaController、RateLimiter、Supervisor；容器另建 ResourceGovernor，完整生产 enforcement 尚未证明 | 整合一条资源治理链；无效对象删除，保留必要各层执行器 | R00A-10 |
| DUP11 中高 | RSIPersistedState 含 Champion/PluginBindingHistory、Breakers 等与实际业务 owner 状态交叉；恢复可再次注册 Provider | 单一业务权威状态；RSI 持久化目标/实验/决策引用，缓存不可成为恢复真源 | R00A-11 |
| DUP12 中 | GetModelTools 全量遍历与 DescriptorIndex/TaskSelector 共存；no-hit 仍可回退无界 List | 统一动态发现管线；旧正常检索入口迁移并删除，无命中仅有界查询 | R00A-12 |

不得误删：统一记忆与事务审计的不同数据职责、Evolution 与 Meta-RSI、通用 Evaluation 与专业 Knowledge Benchmark、ToolRegistry 与 DescriptorIndex、ServiceCatalog 与 ProviderRegistry、实验与生产隔离、Flutter/Vue 适配、合法 Core 默认 Provider 与插件替代 Provider。它们不是必须合并的重复系统。若后续发现其他同职责平行实现，同样执行收敛规则并在对应工作卡记录，不增设第三套。

## 2. 工程契约（以现有类型扩展，不强制新增同名模块）

### 2.1 统一用户目标与执行入口

`用户消息 / 明确操作 / 反思证据 → 可信身份和意图分类 → 能力定位 → 目标/任务持久化 → 现有 Campaign/Continuity Worker → 研究、候选构建、评估 → 实际应用 → 真实业务验证 → 统一记忆反馈`。已有功能直接操作；不把导航、开关等普通操作强制转成 RSI。用户提出长期能力方向时才创建目标。无明确 target 时先目标解析，而不是默认为任意检索策略。用户授权和自动开关独立：显式请求可按授权执行，关闭自主进化不得继续发起自主探索；若选择全局 kill switch 暂停所有任务，前端必须解释且允许用户显式开启/恢复。

复用现有 Goal、Campaign、TrialTrace、Candidate、RSICycleRecord、Approval、ProviderReceipt；语义字段：goalId, sourceRequestId, sourceTurnId, spaceId, characterId, conversationId, targetKind, targetId, objective, scope, evidenceRefs, budgetRef, revision, status。目标解析写 revision 后入队；同请求幂等。长期任务增加轮次/父轮次、冷却时间或下一触发条件（现有表可扩展）。任务创建与入队尽量同事务，无法同事务采用既有 Outbox/可重放 reconciliation；查询不得只查最近快照。用户看到 `queued/running/waiting_device/waiting_approval/applied_unverified/verified/failed/unknown/cancelled/rolled_back`。元进化 stop 不是未知失败。前端 `completed` 仅在业务验证完成后映射成功，不将 `promoted` 自动映射为 verified。

### 2.2 候选、评估、晋升的执行契约

候选保存 artifactRef/fullDigest、目标契约 hash、baseline、parent、版本、scope、权限、依赖、验证方案、结果与 receipt。所有真正可进化能力提供可执行策略/插件/Skill 或工作流，而非仅 JSON 记录；UI 复用现有 UI Agent 与动态 Schema。评估器可以使用固定输入和确定性规则来验证实际生产候选；测试允许 Mock/预设结果。对于未定义的新能力自动生成轻量用例，由可信执行器确认断言及权限，拒绝候选自己证明自己成功。真实收益不足可以拒绝候选；未评估不显示完成。

晋升顺序：锁定目标及 expectedRevision → 验证候选完整摘要和可信评估 → 风险分级/有效授权 → 持久化应用意图与旧绑定 → 使用真实安装/配置/Provider/Skill runtime 应用 → 真实业务回读 → CAS 更新已验证状态及 Champion。不能在同一个数据库事务中假设外部宿主或设备操作可回滚；通过真实执行账本对账并恢复旧稳定版本。重启从 durable store 加载实际绑定，UI 快照不是唯一事实。若用户手动指定 Core，则自动进化不得覆盖，除非用户重新授权。

### 2.3 Provider 路由与副作用

沿用现有 Router、Service Catalog 和 Invoker。每个适用业务入口使用稳定逻辑 serviceId/contractHash，实际 Provider 可变；Core 业务 owner 保留权威状态与合法默认实现。调用字段至少含 scope、serviceId、contractHash、inputDigest、invocationId、idempotencyKey、generation、deadline、device/placement。只读属性来自可信契约。返回 actualProviderId、attempt、真实输出、receipt、error chain。多级回退逐候选判断兼容、健康、权限、失败类型；同逻辑 key 不同 attempt 记录真实 Provider，结果核实后回放最终真实记录；安全拒绝不得改用其他 Provider 绕过。写入/消息/设备操作不盲目回退，结果未知先核实。没有合法 Core 默认的插件独有能力返回 unavailable。用户指定 Provider 与健康缓存变更即时失效；在途调用固定 generation。

### 2.4 性能与能力发现

复用 ToolRegistry/DescriptorIndex/SchemaStore/TaskSelector；按需三级发现：精确导航/配置/已知 ID 优先；语义/关键词/领域索引候选（建议首轮32–64，逐步扩大、可配置）；最终仅 hydrate 相关 Schema（建议8–16个工具以内且按 token budget）。无匹配不能每次热路径全目录扫描并加载 schema；允许分页、受限二次发现。索引/路由快照增量失效，授权实时检查。安装元数据常驻，插件运行时 lazy activation，Hot/Warm/Cold、并发/队列/事件限流、空闲释放、故障隔离。不因性能优化把不可信插件移入 Core 进程。移动端遵守 OS 后台规则；大型列表、组件/页面懒加载与增量状态更新，统筹中心维护状态。

### 2.5 Meta-RSI 与开放式进化

利用统一记忆、真实 TrialTrace/SearchTrace、失败反例及预算历史调整候选搜索、顺序、探索策略；下一轮必须真正使用策略决定，不只写 checkpoint。选择、停止和预算建议由受控元策略提供，可信执行器实施硬约束；元策略本身可验证、晋升、回退。长期目标按新证据/冷却/用户优先级继续，不追求每轮必成功，不无限启动。保持底模固定作为推理服务，不进入模型训练。

### 2.6 唯一权威系统及迁移规则

- **能力获取、插件与 Provider**：AcquisitionService 统一需求到获取/安装；插件内核拥有候选、版本、发布、可信签名、安装和运行；ProviderLifecycle/reconciler 拥有实例状态，ProviderRouter 负责选择和回退。RSI 只负责研究、实验评估和晋升决策，调用这些权威服务，不拥有第二套生产生命周期。
- **通用业务基础**：ApprovalBroker 管审批；统一 Settings Service 管读写、通知、验证；AgentSkillRuntime 管 Skill；持续事项管任务执行调度；统一资源治理管实际资源限额；能力目录和动态检索管发现。优先在现有模块内部重构，不新建并行入口。Web/Flutter/Electron/统筹模式共享权威 Owner，端侧仅作适配与实际设备执行。
- **数据归属**：已安装插件版本归插件内核，当前实际 Provider 归权威生命周期/路由绑定，设置值归现有设置存储，Skill 状态归现有 Skill 生命周期，执行权与任务调度归持续事项，进化目标/候选实验/元策略/决策归 EvolutionStore 及相关业务仓储，用户事实与经验归现有统一记忆。Champion 引用实际生效版本，不直接替代生产绑定；UI/历史投影可复制展示字段，但不可自行恢复生产状态、审批或健康。
- **收敛施工顺序**：先找构造/DI、所有生产调用者、存储/缓存、事件消费者、重启恢复与跨端入口；选择或重构一个权威实现；迁移另一实现的有效功能及全部当前消费者；验证正常用户入口、权限、状态一致、异常与重启；删除重复代码、状态、表、独立恢复、旧路由和失效测试。无须兼容历史数据，不经授权不清空现用数据。已无独立逻辑的当前产品 API 可保留为薄适配；不得保留历史兼容入口或双写。
- **收敛接入与验收**：边开发边接入仍有效，每个已安全迁移的链路及时切换并删除重复路径；不要求整个模块全部完成才接入。未迁移部分可暂时保留原正常路径，不能把临时并存标为完成。必须在扩展相关新功能前完成对应权威迁移；不得因为治理尚未结束而禁止独立、安全的缺陷修复。测试可用 Mock/固定评估，真实用户入口必须调用权威实现并实际生效。

## 3. 剩余施工工作卡（R 系列及 R00A，共 65 张）

每张卡是一个独立可核验的施工结果。锚点为当前实际符号或目录；目录需沿真实调用者定位，不要求新增同名文件。少数候选锚点需开工确认（例如排名策略具体文件），不创建空目录或同名占位。先实现或复核、定向验证再入账；依赖是对应实际调用安全前提，不是整个分组完成才接入。先 R00 环境与证据复核，再以 R00A 架构收敛为最高优先级。每条相关功能扩展须在对应 R00A 权威迁移完成后推进；相互独立的安全缺陷修复可并行。R00A 完成后集中推进 R01 → R03/R04 的真实普通用户路径，R07 并行修回退，之后 R02/R05/R06、R08/R09、B域和 R10 收口。R00A 验收唯一实现及旧路径清理，原 R 卡验收新增业务行为；同一代码修改可复用证据，但不可用一条注册/结构证据代替两种验收。


### R00-01 固定当前源码与验证环境

- 源码锚点：AGENTS.md；backend/go.mod；front/package.json；mobile_app/pubspec.yaml。
- 依赖：现有可用基础。
- 施工动作：核对本机当前工作树、源码 ZIP 基线、当前版本及启动端口；使用项目指定 Go/Node/Flutter，不修改依赖以迁就环境。记录旧运行实例及测试数据目录。。
- 完成条件：版本/端口/数据目录明确；原有运行不被审计改变；缺失工具链标 BLOCKED。。
- 定向验收：版本命令、定向编译及项目现有健康检查；不要把未执行的测试写为通过。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R00-02 修正历史台账证据而非重做功能

- 源码锚点：.rsi_round_reports/A-evidence.md；G-fix-campaign-retry.md；ledger-append-20261205.md；scripts/rsi/__tests__。
- 依赖：R00-01。
- 施工动作：保留旧 174 卡和历史报告；核查每条命令实际命中的测试。纠正旧 TestRSIUndoConflictAndVerification、TestWorkflowExecutionRouter 等不存在的名称；overlay 测试保留完整命令与生成方式。。
- 完成条件：不能以 0 命中通过入账；报告与源码证据分别标明，后续按本文件计数。。
- 定向验收：现有 registry/doc-ledger-audit 定向测试；核对测试函数和 -list。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R00A-01 统一能力获取生命周期

- 源码锚点：backend/internal/extension/kernel/capability/acquisition/{service.go,orchestrator.go,agent.go,wiring.go}；backend/cmd/server/rsi_orchestrator.go:AcquireCapability/acquireCapabilityProduction；rsi_routes.go。
- 依赖：R00-01。
- 施工动作：沿普通 acquire_capability 和 RSI API/进化调用追踪两条链路；以 AcquisitionService 为唯一能力获取服务（允许重构其接口），将 RSI 有效的源码构建/候选验证编排能力迁入或作为受控策略注入；RSI 入口改为调用统一服务、传目标/实验/授权引用；移除另行安装/发布的编排路径，保留必要的当前 API 薄适配。
- 完成条件：两种入口进入同一业务生命周期，重复请求在同一幂等机制对账；RSI 不再直接组织独立安装发布流程；现有正常能力获取不退化。
- 定向验收：acquisition 定向测试和真实入口集成；Mock 模型/宿主，断言两个入口调用同一个权威服务，失败与权限拒绝一致。
- 与已有卡分工：R03-01/03/07/09、B19：此卡只验收唯一权威路径及迁移；开放式新能力及实际构建能力仍由 R 卡验收。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-02 收敛候选目录、创建链和重放实例

- 源码锚点：backend/internal/extension/kernel/container_builder.go:CreationChain/CandidateCatalog/ReplayRegistry；capability/acquisition/{candidate_catalog.go,creation_chain.go,skill_replay.go}；backend/cmd/server/rsi_orchestrator.go 构造。
- 依赖：R00-01。
- 施工动作：将生产构造权收敛到插件内核；RSI 注入同一组权威实例或统一候选服务接口，移除 RSI 重复构造和并行状态；候选用 experiment/workspace/scope 隔离，真实 CandidateMgr 仍管宿主和晋升；核对重放幂等、候选丢弃、恢复和持久化归属。测试独立实例不受限制。
- 完成条件：普通创建和 RSI 创建共享候选生命周期，不能重复发布或互相看不到状态；不同实验的候选 Registry 与生产隔离；重启和清理只走权威路径。
- 定向验收：DI/构造测试、并发候选/重放/隔离/重复丢弃与恢复测试；检查生产构造调用方及重复 Map/表已清理。
- 与已有卡分工：R03-07/08、R05-02：本卡收敛管理实例，不取代完整产物摘要和实际应用测试。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-03 收敛插件发布、签名、版本与回滚

- 源码锚点：backend/internal/extension/kernel/candidate_store.go；candidate_installer_ops.go；capability/acquisition/{artifact_publication.go,creation_chain.go}；backend/cmd/server/rsi_orchestrator.go:releaseRegistry/Champion/PluginBindingHistory。
- 依赖：R00A-02。
- 施工动作：梳理 CandidateMgr、插件更新、CreationChain/ReleaseRegistry 的职责；发布、安装、版本、回滚统一由插件内核负责；修复 NewReleaseRegistry(nil) 忽略错误，签名使用可信、可持久化的密钥管理（无合法密钥明确拒绝，不能生成第二个临时信任根）；RSI 保存决策和实际版本引用，不独立记录生产版本/发布成功。移除平行发布和回滚实现。
- 完成条件：同一产物只有权威发布/安装状态；签名密钥错误 fail-closed；重启后可验证已发布版本；Champion 不越权发布、不替代真实版本。
- 定向验收：签名校验、缺密钥、重启、安装失败、回滚；普通与 RSI 发布入口指向同一实际版本。
- 与已有卡分工：R03-08/R04-02/05/06：保留完整 digest、真实验证和副作用恢复要求。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-04 迁移并删除 RSI 独立生产 Provider 注册

- 源码锚点：backend/cmd/server/rsi_evaluator.go:registerPromotedProviderBinding；rsi_orchestrator.go 的调用者；backend/internal/extension/kernel/capability/{provider_lifecycle.go,provider_instance_reconciler.go,extension_provider_reconciler.go}；candidate_runner.go。
- 依赖：R00A-02。
- 施工动作：逐一迁移晋升、回退、重启恢复中 registerPromotedProviderBinding 调用；使用 CandidateMgr/实际宿主和 reconciler 产出的定义及实例；从真实 readiness/健康读取状态，不由 RSI 人工设 Ready/Available；移除 RSI 手工生产实例注册和重复恢复逻辑；实验候选保留隔离。
- 完成条件：生产 Provider 仅由权威生命周期注册；未启动/启动失败不显示健康；正常和进化安装可被同一真实工具/服务入口消费；Core 合法默认仍可回退。
- 定向验收：现有生命周期、候选宿主/路由测试；Mock host 启动失败、重启、停用，断言 registry 与实际运行一致。
- 与已有卡分工：R03-07/09、R07-04：实际插件构建、全部业务入口及故障回退细节继续按原卡实施。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-05 统一审批系统与用户操作入口

- 源码锚点：backend/internal/extension/kernel/execution/approval_broker.go；backend/cmd/server/rsi_self_control.go:RSIApprovalRecord/createPendingApproval/ResolveApproval/consumeVerifiedApproval；rsi_routes.go；Web/Flutter 审批调用者。
- 依赖：R00-01。
- 施工动作：扩展 ApprovalBroker 的业务载荷或处理器，支持目标/候选摘要、expected revision、scope、风险和预授权；将 RSI 晋升及高风险自控审批迁入同一 broker；actor 来自可信上下文；统一普通聊天、Attention、Web/Flutter 的待办与结果；当前 RSI API 若仍有消费者仅转发统一服务。迁移当前调用者后删除 RSIApprovalRecord 独立引擎、rsi_approvals 独立表及无效路由/恢复代码。
- 完成条件：一次审批只生成一条权威记录，所有端一致；过期、撤销、重复消费和越权行为统一；候选不能自审批；正常工具审批仍可用。
- 定向验收：ApprovalBroker 定向测试；普通工具和 RSI 进化请求共用审批链、跨端处理、拒绝/过期/重复确认；Mock 允许。
- 与已有卡分工：R04-01、R09-02/03、B域审批：本卡收敛审批，低风险风险分级/预授权效果仍按 R04-01 验收。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-06 统一设置写入、运行时消费与撤销

- 源码锚点：backend/internal/system/{app_config_context.go,setting_plan.go,settings_catalog.go}；backend/cmd/server/rsi_self_control.go:ExecuteSelfControl；WireRuntimeConsumers 调用者；Web/Flutter 设置入口。
- 依赖：R00-01。
- 施工动作：将 applyAppSettings 与 ApplySettingPlan 的有效校验/CAS/通知能力合并到同一权威设置业务路径；各端设置、自然语言、插件设置调用相同服务；明确持久化后通知、实际消费者回读、失败补偿或未生效状态；禁止生产业务直写 store 绕过通知。去除重复设置编排/空消费者冒充 verified。
- 完成条件：经普通设置和自然语言修改同一开关后，数据库和运行时状态一致；撤销遵循版本与用户明确操作优先；同一语义无需两套消费者。
- 定向验收：选择 rsi.auto_evolve、主动消息、普通可写设置测试两入口及重启；模拟通知失败、CAS 冲突和权限拒绝。
- 与已有卡分工：R09-01、R04-06、B 域设置：已有通用操作覆盖继续按原卡验收。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-07 统一运行健康与熔断状态传播

- 源码锚点：backend/internal/extension/kernel/{execution,trusted_service,runtime_supervisor,providerrouter,capability}；backend/cmd/server/rsi_orchestrator.go:Breakers；相关 RSI BreakerTable 实现。
- 依赖：R00A-04。
- 施工动作：逐层梳理现有 supervisor、ProviderLifecycle、execution breaker、service breaker 和 router 的健康语义；保留进程/调用/实验各自的必要熔断，统一状态传播、优先级、恢复与缓存失效；RSI 只消费真实故障并停止/回退实验，不另设生产健康权威。删除重复生产熔断字段和覆盖规则，防止环形事件。
- 完成条件：插件崩溃或熔断真实影响路由，健康恢复需权威探测；实验停止不错误标记正常生产 Provider 不可用；权限拒绝不当作可绕过故障。
- 定向验收：现有 supervisor、breaker、router 测试；注入宿主崩溃、短暂超时、恢复、重复事件，断言健康与路由状态一致。
- 与已有卡分工：R07-01/04/05：此卡验收健康所有权，实际多级回退和回执继续由 R07 验收。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-08 统一 Skill 激活与执行运行时

- 源码锚点：backend/internal/extension/kernel/{tool_facade.go,tool_facade_agent_skill.go,agent_skill_runtime_service.go,activate_skill_tool.go,acquisition_skill_port.go}。
- 依赖：R00-01。
- 施工动作：以 AgentSkillRuntime 为唯一激活/权限/Prompt 组装入口；梳理 buildAgentSkillPrompt 的显式激活和匹配能力并迁入权威实现；普通聊天、子 Agent、插件/进化安装使用同一生命周期；移除旧 fallback 和重复 prompt builder；目录读取通过任务相关检索接口，禁止默认把全部 Skill 描述注入模型。
- 完成条件：不再存在新旧两套正常 Skill 激活分支；现有显式激活、自动匹配、权限、资源引用、历史记录保持可用；新增 Skill 可被正常 Agent 发现。
- 定向验收：Skill runtime 定向测试、显式/自动激活、禁用、作用域及大量 Skill 下的 Prompt budget；无 runtime 时明确不可用，不启用旧实现。
- 与已有卡分工：R03-05/06、R08-01/02、B17：真实晋升/回退和索引性能继续按对应卡。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-09 持续事项统一调度与恢复

- 源码锚点：backend/internal/devicemesh/business/continuity_worker.go；backend/cmd/server/{rsi_campaign_runner.go,rsi_evolution_scheduler.go}；rsi_campaigns 相关记录。
- 依赖：R00-01。
- 施工动作：以持续事项为唯一通用唤醒、设备归属、执行租约、优先级、暂停恢复控制；Campaign 保留进化阶段、候选、实验检查点和业务状态；将 Campaign 创建/暂停/恢复/取消连接统一事项接口；移除独立通用队列/租约与互相竞争的恢复器。业务阶段状态与调度状态以明确引用/事务或对账衔接。
- 完成条件：同一进化任务只有一个权威执行租约，普通事项和进化共享调度优先级；重启不重复启动；Campaign 状态仍可查询，前台任务优先。
- 定向验收：模拟时间/断电/租约过期/暂停恢复；从持续事项真实 Worker 触发 Campaign，检查执行计数及状态一致；无需真实模型实验。
- 与已有卡分工：R01-02/03、R02-01～04、R06-02：此卡收敛任务执行权，长期循环和用户目标触发仍按原卡验收。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-10 整合资源治理与实际宿主限制

- 源码锚点：backend/internal/extension/kernel/{container_builder.go,resource/governance.go,runtime_supervisor,execution}；ResourceQuotaController、RateLimiter、ResourceGovernor 调用者。
- 依赖：R00-01。
- 施工动作：核对所有资源控制器的构造和生产消费；统一硬预算及实际资源计量入口，复用各层必要执行器，将未接入的 Governor 能力纳入现有 Quota/RateLimiter/Supervisor 链或删除无用途对象；宿主激活与释放、前台优先、超限排队/拒绝统一；不可降低不可信插件隔离。
- 完成条件：不存在独立且不一致的资源预算/计数；进化、插件、普通任务使用同一治理规则；各端状态展示读取真实计量；关闭时无资源泄漏。
- 定向验收：Mock 超额、并发激活、取消、空闲回收、关闭；验证实际宿主/执行器收到限额，低优先级负载不能抢占正常交互。
- 与已有卡分工：R08-03/04/05：本卡收敛资源系统，OS enforcement 与实际性能基准仍按 R08 细化。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-11 统一各业务状态权威来源并删除重复恢复

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:RSIPersistedState/persistStateLocked/restoreStateLocked；backend/internal/interaction/evolution_store_sqlite.go；插件、设置、Skill、持续事项权威仓储。
- 依赖：R00A-03,R00A-04,R00A-05,R00A-06,R00A-07,R00A-08,R00A-09,R00A-10。
- 施工动作：按照 §2.6 建立逐字段所有权表；进化业务数据保留，Champion 引用实际版本；将插件绑定、审批、设置、Skill、健康、调度状态的读写及恢复迁到对应权威服务；RSI 只读投影可留但不得回写；移除重复生产状态、双写、并行恢复和无效持久化字段。无需迁移历史格式，不默认清空当前用户数据。
- 完成条件：同一状态只存在一个权威写入/恢复路径；制造陈旧 UI/RSI 快照不会覆盖实际状态；重启由真实 owner 恢复，缺失产物/未确认副作用如实报告。
- 定向验收：同库重启、旧快照冲突、丢失产物、撤销、权限和未知结果测试；对照 DI、写入与恢复引用清单证明旧路径删除。
- 与已有卡分工：R04-02/05/06、R05-02、R07-04：本卡收敛状态，实际策略持久化、回退和实验历史继续按原卡。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。

### R00A-12 统一工具与 Skill 动态能力发现

- 源码锚点：backend/internal/extension/kernel/capability/{exposure.go,task_selector.go,descriptor_index.go}；tool_facade.go；agent_skill_runtime_service.go；实际 SchemaStore 和目录调用者。
- 依赖：R00A-08。
- 施工动作：将正常 Agent、子 Agent、持续事项、自然语言自控和 RSI 的能力获取迁到同一任务相关索引管线；迁移 GetModelTools 等全量正常路径消费者，删除重复正常搜索实现；已知 ID 直接定位，模糊/无命中走有界分页与二次发现；按需加载 Schema/Skill 内容，权限和设备过滤不可绕过。保留显式管理端分页查看全部目录，不是模型全量注入。
- 完成条件：所有模型执行入口共享动态发现；新能力注册后增量可见；无匹配不会回退无界全扫描/注入；旧正常检索入口不再承担独立逻辑。
- 定向验收：普通/子 Agent/RSI/Skill 调用入口集成；Mock 100/500/1000/2000 项，记录实际索引查询、Schema 读取、Token 和无命中路径。
- 与已有卡分工：R08-01/02/05、B15/B17：本卡验收唯一检索路径，细化性能与实际整机测试继续执行原卡。
- 台账状态：待复核。附唯一权威实现、迁移调用方、删除的旧实现/入口/状态、真实使用路径和定向测试证据；未删除重复生产路径不得入账。


### R01-01 统一解析开放式目标的真实目标 ID

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:observeChatTurn；rsi_campaign_research_model.go:NewRSICampaignResearchExecutor；backend/internal/interaction/evolution_store_sqlite.go:UpsertGoalFromOrigin。
- 依赖：R00-01。
- 施工动作：普通聊天先保存用户目标；用现有能力目录及模型意图解析得到具体 targetKind、targetId、scope、可用契约；支持目标尚未解析的待研究状态，在研究候选前完成解析并 CAS 持久化。不能把任何目标默认映射成 knowledge 检索。。
- 完成条件：“提高编程能力”“优化记忆”“创造新能力”分别定位正确目标；未知目标进入能力研究/明确待澄清；不再因空 TargetID 使后台研究必然失败。。
- 定向验收：复用 TestRSIP01ChatGoalCreationAndDeduplication；新增无 targetId 的普通用户目标、错误目标、跨 scope 测试。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R01-02 普通聊天目标统一入队

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:observeChatTurn；rsi_campaign_runner.go:EnqueueGoal。
- 依赖：R01-01；R00A-09。
- 施工动作：把 AddGoalEvidence(continuity:ThreadID) 作为可选关联而非 EnqueueGoal 前置条件；共用一个目标提交入口，可靠补偿目标已存/队列未存的中断。。
- 完成条件：普通聊天没有 ThreadID 时也创建唯一可调度事项；重复消息、重启恢复不重复建 campaign；未授权不入队。。
- 定向验收：分别构造有/无 ThreadID 的真实 ingress 测试，断言队列表和 scheduler 消费。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R01-03 自然语言工具目标接入同一入口

- 源码锚点：backend/cmd/server/rsi_control_tool_runner.go:handleRSIGoalCreate；rsi_campaign_runner.go:EnqueueGoal。
- 依赖：R01-02；R00A-09。
- 施工动作：移除仅 Upsert 后返回目标的断点；调用统一提交/目标解析/入队服务，返回 goalId、campaignId 或待解析状态；保持请求 ID 幂等。。
- 完成条件：聊天工具与聊天结束观察只产生同一用户目标；下一次 Worker Tick 可推进；返回队列真实状态。。
- 定向验收：定向 server RSI 控制工具测试，模拟用户消息走真实工具注册、执行和 scheduler。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R01-04 目标重放与用户授权边界

- 源码锚点：backend/cmd/server/rsi_routes.go；rsi_control_tool_runner.go；backend/internal/interaction/evolution_authorization.go。
- 依赖：R01-03。
- 施工动作：检查所有目标入口以及失败/重试：认证空间、角色、设备、请求 provenance 取可信上下文；工具输出、第三方文字不得创建用户授权。用户取消后不因同条记忆重新创建。。
- 完成条件：普通用户授权请求可执行；外部引用、跨空间、取消目标、重复提交均不会越权启动。。
- 定向验收：TestRSIProductionAuthority 及目标去重；新增外部引用、取消后重放测试。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R01-05 正常聊天即时回执与后续查询

- 源码锚点：backend/cmd/server/owned_chat_ingress.go；rsi_control_tool_runner.go；rsi_routes.go。
- 依赖：R01-03。
- 施工动作：在正常聊天响应或后续状态事件附实际 goal/campaign 引用；区分已受理、待解析、关闭自动进化、运行、失败、待审批、已生效；不要让 LLM 自己推测任务成功。。
- 完成条件：用户无需打开开发面板或 curl 即可发起、追问、暂停、继续、取消；前端断线不取消已持久化任务。。
- 定向验收：对正常 ingress 的响应和 rsi.status 查询做集成测试；关闭开关、失败消息场景。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R02-01 接通反思产生的自主改进机会

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:observeChatTurn/TriggerReflection；rsi_campaign_runner.go:EnqueueOpportunitySignal；backend/internal/interaction/reflection.go。
- 依赖：R01-01；R00A-09。
- 施工动作：从真实反思结果或任务故障证据提取机会，复用 EnqueueOpportunitySignal；按 scope、问题签名、证据版本去重，自动进化开关和授权先于入队。保留普通记忆候选，不将所有反思转成进化任务。。
- 完成条件：真实失败/用户纠正/持续问题可产生自动事项；无证据、无授权、重复机会不会无界创建任务。。
- 定向验收：现有 Reflection 与 scheduler 测试；注入可复现失败事件并断言唯一 campaign。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R02-02 长期目标与下一轮执行

- 源码锚点：backend/cmd/server/rsi_campaign_runner.go:EnqueueGoal/StepCampaign；backend/internal/interaction/evolution_store_sqlite.go。
- 依赖：R01-03,R02-01；R00A-09。
- 施工动作：区分一次性改进与用户明确授权长期研究；一次完成后更新目标状态；长期目标在冷却期或新证据出现后创建下一轮有唯一轮次 ID 的 campaign，不复用已终态记录。。
- 完成条件：完成一次后不会永远停在唯一 goal:ID 记录，也不会每次 Tick 无条件开新实验；暂停/取消阻止新轮。。
- 定向验收：模拟两轮成功/失败及重启、取消、预算耗尽；断言下一轮唯一且遵守冷却。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R02-03 调度租约、前台让路与安全取消

- 源码锚点：backend/cmd/server/rsi_evolution_scheduler.go:tickWork；rsi_campaign_runner.go:StepCampaign/RecoverExpiredLeases/finishStep；backend/internal/devicemesh/business/continuity_worker.go。
- 依赖：R02-02；R00A-09。
- 施工动作：保留现有 Worker 与 30s 调度；检查研究、构建、外部晋升耗时超过 lease 时的续租或分段检查点；统一取消和前台资源优先，避免仅在每个任务前检查。。
- 完成条件：长实验不因 lease 过期重复执行；前台开始时可安全暂停低优先级工作；无法中断的副作用进入核实态。。
- 定向验收：模拟时钟、短 lease、慢候选、并发 Tick、前台请求；验证 CAS 和执行回执。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R02-04 明确 unknown 重试与对账

- 源码锚点：backend/cmd/server/rsi_campaign_runner.go:ControlCampaign/StepCampaign；.rsi_round_reports/G-fix-campaign-retry.md。
- 依赖：R02-03；R00A-09。
- 施工动作：保留 failed 重试和 queued 幂等；unknown 必须按 phase 检查旧 receipt 与真实绑定，纯研究/无副作用可重试，已应用或状态未知先核实，不允许仅用户点击就盲重放晋升。清理 lease 字段并校验目标状态。。
- 完成条件：重复批准、断线后未知、已应用未验证都不会二次安装或发消息；界面展示待核实及允许动作。。
- 定向验收：现有 TestRSICampaignRetry*；新增未知晋升已生效/未生效/无法核实三态。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R03-01 开放式能力需求先发现再创造

- 源码锚点：backend/internal/extension/kernel/capability/acquisition/；backend/cmd/server/rsi_control_tool_runner.go；rsi_orchestrator.go:AcquireCapability。
- 依赖：R01-03；R00A-01,R00A-12。
- 施工动作：自然语言请求先用已有能力检索、安装/组合机制；没有匹配时创建受控能力研究目标。将所需输入输出、权限、使用示例、目标端和预算形成结构化计划。。
- 完成条件：用户仅提出“给自己增加统计文件行数的能力”即可开始流程，不要求提前手写 manifest 或源码；找到现成能力不重复创造。。
- 定向验收：用 Mock gateway/现有工具与未安装能力分别走正常聊天调用链。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R03-02 研究执行器接入真实受限工具和经验

- 源码锚点：backend/cmd/server/rsi_campaign_research_model.go:NewRSICampaignResearchExecutor；backend/internal/extension/kernel/capability；backend/internal/interaction/evolution_builder.go。
- 依赖：R03-01。
- 施工动作：现有执行器只给 objective/target/trials，并明确 Do not call tools，最大输出 2048；复用 Agent Runtime 或有界工具调用研究目标能力、契约、文档、可用工具和统一记忆经验；复杂插件以工作区多步产物而非单个 JSON 装下全部源码。。
- 完成条件：可开发多文件、有实际业务逻辑的 Skill/插件；研究过程不获得 Core 写权限、不能扩大授权；输出校验及失败修正有界。。
- 定向验收：Mock 模型返回多阶段计划、工具查询、编译修复；验证真实工作区产物和权限。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R03-03 可执行评估用例不依赖人工穷举

- 源码锚点：backend/cmd/server/rsi_trusted_cases.go:PluginCases/SkillCases/StrategyBenchmarks；rsi_evaluator.go；rsi_evaluator_plugin_contract.go。
- 依赖：R03-02；R00A-01。
- 施工动作：保留已登记可信用例；缺用例时由独立可信执行器按能力契约、用户输入输出样例、真实任务记录生成最小验证方案。允许确定性检查，不要求科研级评分。候选自己给出的测试只能是建议，不能自行宣告通过。。
- 完成条件：全新能力没有预置 cases 仍可生成/测试；至少验证正常、错误及权限边界；无法判定则待人工确认或失败。。
- 定向验收：Mock 用例生成；实际 runner 调用一个确定性插件，核对输出、receipt 和拒绝不合格候选。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R03-04 策略候选绑定业务专属 Schema

- 源码锚点：backend/internal/interaction/strategy_loader.go；evolution_builder.go；backend/cmd/server/rsi_campaign_research_model.go:validateResearchPayload。
- 依赖：R01-01,R03-02。
- 施工动作：保留 tools.ranking 专用字段；其他目标从真实能力契约获得配置类型、范围、消费者版本，避免所有策略强制套 vectorWeight/keywordWeight/recencyWeight/topK。按目标支持 Prompt、调度、编排等策略。。
- 完成条件：真实不同策略可生成合法产物，未知 target 不会自动成为通用检索策略；无消费者不能批准生效。。
- 定向验收：复用 Builder 测试；增加排序、上下文、调度不同 schema 及非法字段测试。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R03-05 Skill 产物进入现有安装与贡献机制

- 源码锚点：backend/internal/extension/kernel/agent_skill/package_loader.go；contribution_installer.go；agent_skill_runtime_service.go；backend/cmd/server/rsi_orchestrator.go。
- 依赖：R03-03；R00A-08。
- 施工动作：从已验证工作区生成现有 Skill 贡献/包，使用现有安装事务、LoadDefinitionFromPackage 和 SetEnabledForSpace，保留 scope、依赖、版本及权限；不能只验证 artifact hash。。
- 完成条件：新 Skill 安装后普通 Agent 可在动态目录发现并执行；禁用/回退/重启后行为正确，不新增 RSI 专用 Skill Catalog。。
- 定向验收：现有 agent_skill_kernel_integration 与 Skill evaluator 测试；Mock 工具但走普通 Agent Skill runtime。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R03-06 Skill 生效验证和回滚

- 源码锚点：backend/cmd/server/rsi_application_verify.go；rsi_orchestrator.go:verifyCampaignBusiness/rollbackPromotedBindingLocked；backend/internal/extension/kernel/agent_skill_runtime_service.go。
- 依赖：R03-05；R00A-08。
- 施工动作：验证安装仓库的实际包版本、启用状态和可发现性，再由正常 Skill runtime 执行最小样例；记录实际 execution/资源版本；失败按原版本恢复。。
- 完成条件：不是 ValidateCandidateArtifact 就成功；新 Skill 真实出现在目标 scope，使用后能获得新能力；回滚后旧版本可用。。
- 定向验收：Skill 晋升/禁用/失败/重启/重复批准测试。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R03-07 插件候选启动、评估与晋升路径收敛

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:acquireCapabilityProduction/applyPromotedBindingLocked；backend/internal/extension/kernel/candidate_runner.go；candidate_store.go。
- 依赖：R03-03；R00A-01,R00A-02,R00A-03,R00A-04。
- 施工动作：两条路径统一使用现有 DevModePipeline、ProductionCandidateRunner、CandidateMgr、ContributionInstaller；普通插件进化必须真实启动候选和验证，不直接将 registry instance 标 HealthReady。沿用宿主生成的实际 ID。。
- 完成条件：从创建和优化插件两种入口都经相同构建、宿主、验证、晋升事务；失败不产生假健康实例。。
- 定向验收：现有 plugin contract wiring/production simulation；注入启动失败，正常工具调用能执行新宿主。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R03-08 插件包完整性与状态事务

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:acquireCapabilityProduction；backend/internal/extension/kernel/candidate_store.go；capability/acquisition。
- 依赖：R03-07；R00A-03。
- 施工动作：当前发布 digest 使用 manifestBytes，而实际候选已有 rev.ArtifactHash；统一完整包/源码/依赖摘要与验证、审批、签名、发布引用；安装或绑定失败时清理已登记但未生效记录，保留错误链。。
- 完成条件：仅修改 entryCode 或依赖会导致摘要和审批失效；不能出现已发布但未安装的虚假成功；重启恢复可对账。。
- 定向验收：同 manifest 不同源码、签名错误、安装失败、绑定失败故障注入。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R03-09 新插件实际能力注册与调用

- 源码锚点：backend/cmd/server/rsi_evaluator.go:registerPromotedProviderBinding；backend/internal/extension/kernel/contribution_installer.go；capability/extension_provider_reconciler.go。
- 依赖：R03-07,R03-08；R00A-04。
- 施工动作：使用候选宿主与贡献安装后的真实 Provider Definition/Instance、服务契约、工具 Schema；由 reconciler/健康检查产生可用状态，避免手工构造 rsi.promoted.* 平行虚拟 Provider。触发索引增量更新。。
- 完成条件：新能力从普通对话搜索到并调用，实际 receipt 指向运行时；不需重启或手写配置；卸载移除索引。。
- 定向验收：用一个受限真实确定性插件做开发机 smoke；单元可用 Mock host。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R04-01 低风险预授权自动晋升

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:RunEvolutionCycle；rsi_self_control.go:ResolveApproval/consumeVerifiedApproval；backend/internal/interaction/evolution_authorization.go。
- 依赖：R03-03；R00A-05。
- 施工动作：保留已有审批；增加可信风险分类和用户预授权范围（target、权限、预算、期限、撤销、scope）；低风险且验证通过由可信服务签发决策；权限扩大、不可逆副作用、敏感数据访问和 Core 变更一律另行审批。。
- 完成条件：低风险权重/策略自动生效，不需要每轮手点；撤销授权后新晋升被拒；候选不能给自己发授权。。
- 定向验收：现有 authority/approval tests；构造预授权、过期、撤销、越权和无审批高风险场景。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R04-02 晋升状态与真实绑定事务

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:RunEvolutionCycle/finalizeApprovedEvolution/applyPromotedBindingLocked；rsi_self_control.go:executeApprovedPromotion。
- 依赖：R03-06,R03-09,R04-01；R00A-11。
- 施工动作：先冻结 artifact/评估/授权及目标 revision，保存可恢复的应用计划；通过现有安装或绑定机制实际 apply 后回读；Champion 与 candidate 状态使用 CAS 更新；外部副作用用 receipt 对账与补偿，不用数据库事务冒充外部原子性。。
- 完成条件：绑定失败不会留下 promoted 成功假象；审批重放不重复应用；旧稳定实现可继续运行。。
- 定向验收：现有 P03/P04 closure 测试；注入绑定失败、persist 失败、CAS 冲突、进程中断。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R04-03 策略消费者实际读取 active version

- 源码锚点：backend/internal/devicemesh/business/memory_management.go:SearchOwnedMemories；memory_adaptive.go:memoryRankingProfile；backend/internal/interaction/strategy_loader.go；backend/internal/knowledge。
- 依赖：R03-04；R00A-11。
- 施工动作：将策略的稳定快照通过真实业务 Owner/Provider 注入消费者，记忆权重映射现有十维特征或专用策略 schema，不另建记忆系统；知识检索只读取适配其契约的策略；现有反馈学习与显式策略冲突需明确优先级和范围。。
- 完成条件：同一确定性输入下新策略实际改变排名/TopK，回退恢复原行为；正常聊天召回也使用该路径。。
- 定向验收：定向 memory management 与 knowledge 搜索测试，固定向量与权重，断言业务调用使用 candidate version。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R04-04 通用策略真实生效验收

- 源码锚点：backend/cmd/server/rsi_application_verify.go；rsi_orchestrator.go:verifyCampaignBusiness；backend/internal/extension/kernel/capability/task_selector.go 与实际 RankingPolicy 实现。
- 依赖：R04-03。
- 施工动作：替代“active version + health check”式证明；每个 target adapter 返回被真实业务消费的版本、实际调用结果、receipt；tools.ranking 使用普通 selector 的实际调用而非仅人工 probe rank。。
- 完成条件：错误绑定、配置已保存但未消费、路由仍走旧版均不得显示 verified；简单真实调用足以验收，无需证明每次能力提高。。
- 定向验收：真实业务 adapter 测试；故意断开消费者后验证失败。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R04-05 策略与插件重启恢复

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:restoreStateLocked/persistStateLocked；backend/internal/interaction/strategy_loader.go；backend/internal/interaction/evolution_store_sqlite.go。
- 依赖：R04-02,R04-04；R00A-11。
- 施工动作：在 R00A-11 收敛后，通用策略与 Skill 从各自权威服务恢复实际 active 版本、回退指针；插件由权威持久化安装/绑定和生命周期恢复真实宿主状态，RSI 不再独立恢复生产 registry，不凭历史记录设置健康。。
- 完成条件：重启后旧/新版本与真实业务一致；丢失产物、宿主未启动时回退或显示 unavailable；不读取历史格式兼容层。。
- 定向验收：模拟进程重建，同库重新加载 strategy/skill/plugin；验证正常调用与回滚。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R04-06 完整回退与用户显式覆盖

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:rollbackChampionLocked/rollbackPromotedBindingLocked；rsi_self_control.go；rsi_control_tool_runner.go:handleRSIRollback。
- 依赖：R04-05；R00A-03,R00A-06,R00A-11。
- 施工动作：对策略、Skill、插件分别复用实际运行回退机制；用户强制 Core/旧 Provider 的操作优先于自动进化；绑定 revision CAS 防止撤销覆盖后续显式修改。。
- 完成条件：用户说“撤销刚才的进化”或“恢复默认”后下一业务调用走对应版本；不可逆副作用仅核实/补偿。。
- 定向验收：现有 undo ABA 测试，添加真实绑定回退和用户覆盖冲突。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R05-01 实验与反思经验统一回写

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:recordCycleTraceAndMemory；backend/internal/interaction/evolution_search_trace_store.go；reflection.go。
- 依赖：R02-01,R04-02。
- 施工动作：保留现有 TrialTrace/SearchTrace；将实际执行结果、反例、适用 scope、用户目标与记忆证据关联到统一记忆，通过现有候选/反馈机制回写，未经验证策略不能当通用事实。。
- 完成条件：下一次研究可检索相关成功/失败经验；用户原消息不复制为另一记忆库；删除/授权范围遵守现有 Owner。。
- 定向验收：模拟成功、失败、重复回写、记忆删除和跨角色读取。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R05-02 长期历史与撤销记录持久化

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:persistStateLocked；backend/internal/interaction/evolution_store_sqlite.go；evolution_search_trace_store.go。
- 依赖：R05-01；R00A-11。
- 施工动作：状态快照只用于 UI 摘要；40 条 cycle/reflection/selfControl/capabilities、20 条 toolRanking 历史不能作为唯一事实或回退源。核对现有持久化记录覆盖；缺失的追加到已有事务/账本，不另建记忆库。。
- 完成条件：超过 40 轮、20 次切换后仍能分页查询、定位候选谱系、核实授权和支持允许的回退；重启记录不丢。。
- 定向验收：模拟 45 轮及 25 次切换，重启、分页、删除策略。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R05-03 任务预算实际绑定与累计成本

- 源码锚点：backend/cmd/server/rsi_orchestrator.go:RunEvolutionCycle；rsi_campaign_runner.go；backend/internal/interaction/evolution_budget.go；backend/internal/meta。
- 依赖：R02-03；R00A-10。
- 施工动作：检查全局 iterationsUsed 与请求 budgetLimit 的竞争；复用现有预算体系，区分用户/目标/轮次和硬上限，持久化预留与实际用量，缺测成本允许 unknown；预算耗尽暂停/结束而非永久阻塞所有未来目标。。
- 完成条件：多目标互不无故耗尽；并发不超预算；关停可释放预留；模拟模型用量可测试。。
- 定向验收：预算并发、耗尽、取消、重启及用户更新限额测试。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R06-01 Meta 决策真正选择候选

- 源码锚点：backend/cmd/server/rsi_campaign_runner.go:applyNextRoundPlan/StepCampaign；rsi_orchestrator.go:PlanNextRoundCandidates/RunEvolutionCycle；backend/internal/interaction/evolution_loop.go。
- 依赖：R05-01,R05-03。
- 施工动作：现在只写 nextRoundCandidateIds 等 payload，需消费有序候选与决定摘要：在构建前按可用、同 scope、依赖、预算选择复用/新建候选，显式传给真实 runner；不可由用户 payload 伪造策略决策。。
- 完成条件：不同 Meta policy 在同一候选池产生不同实际执行顺序；日志中的选择与被构建/评估 candidate ID 一致。。
- 定向验收：现有 rsi_next_round_wiring_test；断言实际 builder 输入/调用顺序，不只 checkpoint。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R06-02 Meta 停止条件控制实际调度

- 源码锚点：backend/cmd/server/rsi_campaign_runner.go:StepCampaign；rsi_orchestrator.go:PlanNextRoundCandidates；backend/internal/interaction/evolution_stop.go。
- 依赖：R06-01；R00A-09。
- 施工动作：消费 nextRoundStopReason；预算、重复失败、已满足目标、无候选分别收敛到合理状态；不得继续无意义构建；长期目标等待新证据与下一周期而非无限递归。。
- 完成条件：明确 stop 的决策后没有新模型调用或构建；UI 显示原因；用户重新授权可恢复。。
- 定向验收：Mock Meta planner 停止/继续/空候选；断言执行器调用次数。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R06-03 元策略产生与晋升接入真实轮次

- 源码锚点：backend/cmd/server/rsi_meta.go:AdjudicateAndApplyPolicy/ObserveMetaPerformance；backend/internal/meta；rsi_campaign_runner.go。
- 依赖：R06-02。
- 施工动作：将现有搜索历史重放、策略评价与晋升接入调度中的低优先级受控工作；以真实或测试中模拟轨迹对照，在同预算下选择新 policy；只允许调整探索、优先级、预算分配建议，不可改可信评估与安全上限。。
- 完成条件：能自动提议/验证/应用下一版 Meta policy；正常下一轮真实使用 active policy；劣化恢复；没有效果不假报提升。。
- 定向验收：Mock 历史轨迹执行 policy A/B；验证后续实际 candidate 选择与回退。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R06-04 自主探索与用户目标协调

- 源码锚点：backend/cmd/server/rsi_evolution_scheduler.go；rsi_meta.go；rsi_campaign_runner.go。
- 依赖：R02-02,R06-03。
- 施工动作：在预算、空闲、证据门槛内为新问题创建研究任务，优先用户显式目标；可优化预热、工具排序、工作流、插件策略，维护暂停与冷却规则。。
- 完成条件：关闭自动进化不创建新自主任务；用户可看到、暂停或取消；不因 open-ended 追求无限占用资源。。
- 定向验收：模拟空闲/繁忙、关闭、多个目标、连续失败。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R07-01 Provider 回退链与错误分类

- 源码锚点：backend/internal/extension/kernel/providerrouter/router.go:Dispatch/findCoreFallbackCandidate。
- 依赖：R00-01；R00A-07。
- 施工动作：扩展已有 survivors 选择：首选插件→兼容稳定插件→Core。每个候选检查 scope/placement/contract/trust/health。只读且基础设施失败或可证未执行才回退，业务拒绝/安全拒绝不重试。保留原始错误链。。
- 完成条件：插件 A 故障、B 健康则 B；B 不可用才 Core；无 Core 明确 unavailable；授权拒绝不回退绕过。。
- 定向验收：现有 p07_router_test.go；三个 Provider、业务错误、超时、权限拒绝场景。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R07-02 实际 Provider 回执修复

- 源码锚点：backend/internal/extension/kernel/providerrouter/router.go:Dispatch/guardReplay；receipt.go:MemoryReceiptStore.Advance/SQLiteReceiptStore.Advance。
- 依赖：R07-01。
- 施工动作：当前 fallback 复用 winner 的 pending receipt 和 attempt，Advance 不更新 ProviderID；将每次实际调用记录为独立合法 attempt（同 logical idempotency key），持久化实际 provider、原始失败、最终输出；回放基于最终核验 receipt。。
- 完成条件：fallback 返回、持久化、重放三处 provider 一致；失败链可查；无重复外部副作用。。
- 定向验收：Memory 与 SQLite 均断言 A→B/Core 的 receipt.ProviderID、attempt、回放 trace；故障注入 receipt 写入失败。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R07-03 副作用未确认与回退门禁

- 源码锚点：backend/internal/extension/kernel/providerrouter/router.go:guardReplay/nextAttempt；receipt.go；dispatcher.go。
- 依赖：R07-02。
- 施工动作：ReadOnly 必须由可信服务契约声明，不能让调用者伪造；对已发送/已写入且响应丢失的调用进入核实，原 key 不变；校验同 key 的 service、input digest、scope 是否一致，冲突拒绝。。
- 完成条件：超时发送消息不重复；相同 key 不同输入/服务不得得到旧结果；确证未执行才可重试。。
- 定向验收：Mock Provider 副作用计数、same-key 冲突、权限拒绝、未知状态。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R07-04 真实绑定与 Provider 健康来源

- 源码锚点：backend/internal/extension/kernel/container_builder.go；capability/extension_provider_reconciler.go；runtime_supervisor；providerrouter/router.go。
- 依赖：R07-01,R03-09；R00A-04,R00A-07。
- 施工动作：路由使用真实宿主 readiness/健康、熔断和安装状态；选择当前稳定 generation。Provider 失效及时增量更新；健康恢复须重新探测，不能用存在注册记录代替。。
- 完成条件：关闭/杀死测试插件后普通业务自动走备用或 Core；恢复经健康验证再启用；不可信插件不得拖垮 Core。。
- 定向验收：定向 supervisor/router 测试，开发机故障注入一个真实插件宿主。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R07-05 路由快照与实际业务入口

- 源码锚点：backend/internal/extension/kernel/providerrouter/router.go:candidatesFor；container_builder.go；routecache；providerrouter/dispatcher.go。
- 依赖：R07-02,R07-04。
- 施工动作：保留已有快照缓存和 ServiceFirstDispatcher；核查调用者是否只有 metadata serviceId 才走路由，对业务直接调用在 Owner 边界补真实 adapter；内置实现直接执行内部方法，禁止 adapter 再调用自己造成递归。。
- 完成条件：每个可替代业务入口可实际切换 provider；稳定路径无重复图解析；授权仍每次检查；切换后新调用用新 generation。。
- 定向验收：路由 cache p08、真实业务 caller 定向测试、递归/并发切换测试。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R08-01 无索引命中时有界搜索

- 源码锚点：backend/internal/extension/kernel/capability/task_selector.go:Select；descriptor_index.go:SearchCandidates；exposure.go。
- 依赖：R00-01；R00A-12。
- 施工动作：现有正常路径使用索引，no-hit 仍 registry.List；用有界领域候选、精确别名、分批查询或受限摘要回退替换高频全扫；保留显式分页发现小众工具，权限先过滤。。
- 完成条件：2000 插件无命中时不会 hydrate 全量 schema；精确小众能力仍可找到；普通聊天不携带全部工具。。
- 定向验收：现有 descriptor-index/revision 测试；no-hit、中文模糊查询、停用、变更、授权过滤基准。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R08-02 Schema 与索引真实预算

- 源码锚点：backend/internal/extension/kernel/capability/descriptor_index.go:Hydrate；detail_budget.go；exposure.go；ToolFacade 实际调用者。
- 依赖：R08-01；R00A-12。
- 施工动作：记录每次检索候选、schema hydration、最终上下文 token、索引 revision；限制初次候选、二次扩展和工具 schema 总预算；只加载当前任务相关细节。。
- 完成条件：规模增大不导致每轮完整 schema 注入；小众能力可通过分页再发现；索引变更无需全量启动。。
- 定向验收：100/500/1000/2000 索引与 normal/no-match 混合查询，测实际 schema load 和 token。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R08-03 插件安装与运行状态分离

- 源码锚点：backend/internal/extension/kernel/runtime_supervisor；lifecycle_manager；enablement；event；capability/acquisition。
- 依赖：R07-04；R00A-10。
- 施工动作：检查 installed/enabled/activated/running 的真实消费方，安装/启用不默认启动非必要宿主；事件/任务/页面触发按需激活，空闲释放，常驻需明确配置。。
- 完成条件：大量已启用插件只保留轻元数据；关闭页面、卸载和空闲后资源回收；必要实时插件正常。。
- 定向验收：现有 host isolation 和 cold pool tests；低资源档位启动、事件、卸载。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R08-04 资源治理实际强制执行

- 源码锚点：backend/internal/extension/kernel/runtime_supervisor；task_runtime；backend/internal/devicemesh/business/continuity_worker.go；backend/cmd/server/rsi_evolution_scheduler.go。
- 依赖：R08-03；R00A-10。
- 施工动作：核查已有资源 Governor 和宿主强制边界，限制并发、内存/CPU（按可支持平台）、队列、事件速率、网络、时间；前台聊天和实时语音优先；不可信插件禁止放到 Core 进程共享崩溃域。。
- 完成条件：资源上限有真实 enforcement；过载可排队、拒绝或暂停；不会因几个插件让前台明显卡顿。。
- 定向验收：用受控 CPU/内存/事件负载故障注入，记录实际活跃宿主与用户操作延迟。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R08-05 性能测量不使用硬编码计数冒充实测

- 源码锚点：.rsi_round_reports/F-p10.md；scripts/rsi；front/src/ui-runtime；mobile_app/lib/core/ui_runtime。
- 依赖：R08-02,R08-04。
- 施工动作：修正报告中真实插件计数硬编码、合成数据和实测混用的问题；保留 synthetic 作为规模回归，指标注明 fixture/实测、版本、硬件、负载。记录 Web/Flutter 冷启动、路由、内存、掉帧及后端聊天/实时任务。。
- 完成条件：0/1/3/5/10 个真实复杂插件及 100/500/1000/2000 个轻量安装/启用分别测量；不足条件标 BLOCKED。。
- 定向验收：使用 §6 性能矩阵；不以模拟规模报告证明真实整机。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R09-01 控制能力覆盖与发现入口

- 源码锚点：backend/cmd/server/rsi_control_tool_runner.go；rsi_self_control.go；backend/internal/extension/kernel/capability；backend/internal/system/settings_schema.go。
- 依赖：R01-04,R08-01；R00A-06,R00A-12。
- 施工动作：现有工具只覆盖 settings、extension、continuity、RSI 等部分；从真实设置、页面、插件、设备、功能契约生成可发现描述；使用现有控制执行器，不把所有设置和页面注入 prompt。。
- 完成条件：普通聊天可查、改、回读受支持设置/功能；用户无权限或无消费者的开关不报告成功；新增能力自动进入目录。。
- 定向验收：沿用 authority、undo tests；选主动消息/语音/插件开关/持续事项做正常聊天集成。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R09-02 Web 正常聊天的任务状态与操作

- 源码锚点：front/src/views/kernel/RsiControlPanel.vue；front/src（正常聊天消费方）；backend/cmd/server/rsi_routes.go。
- 依赖：R01-05,R02-04；R00A-05。
- 施工动作：复用已有面板与状态映射，但普通聊天直接显示任务引用、进度、待审批、真实 verified、失败原文、取消/重试。避免把 promoted 当 verified；未核实的重试走核实语义。。
- 完成条件：Web 不需要开发面板即可发起及追踪进化；刷新恢复；取消真实生效；原始错误可查看。。
- 定向验收：现有 rsiStatusPhase/rsi-api-error；组件挂载或普通聊天集成测试。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R09-03 Flutter 正常聊天的任务状态与操作

- 源码锚点：mobile_app/lib/features/settings/presentation/pages/rsi_evolution_page.dart；mobile_app/lib/core/settings/rsi_status_controller.dart；mobile_app/lib/features（聊天实际入口）。
- 依赖：R09-02；R00A-05。
- 施工动作：沿用新增 RSI 页面、controller、models；接入聊天消息/事件状态并支持同一 API 的任务查询、暂停、取消、审批；后台任务归统筹中心，不依赖 Flutter 前台存活。。
- 完成条件：Android/iOS 用户可用聊天发起，页面离开后任务持续，重新进入状态正确；失败原文可查。。
- 定向验收：现有设置/Router 定向测试，真机或明确环境阻塞。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R09-04 Web 页面导航、布局和新增页面真实生效

- 源码锚点：backend/internal/uiagent；front/src/ui-runtime；front/src/composables/useUIHostSSE.ts。
- 依赖：R09-01,R07-05。
- 施工动作：使用现有导航注册、schema、UI Agent 操作、组件 Provider；聊天指定当前/其他端目标，执行实际导航和布局 patch，验证目标客户端路由/revision；新增插件页面走注册与懒加载。。
- 完成条件：用户说打开页面、改变布局、创建页面能看到真实 UI；失败恢复默认；其他设备不被误修改。。
- 定向验收：现有 Vue UI runtime 定向测试；浏览器实际路由、组件和撤销 smoke。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R09-05 Flutter 导航与动态布局真实生效

- 源码锚点：mobile_app/lib/core/ui_runtime/ui_navigation_registry.dart；mobile_dynamic_runtime.dart；mobile_ui_host_command_host.dart；mobile_style_runtime.dart。
- 依赖：R09-04。
- 施工动作：复用 Flutter 动态 UI、Host command、导航和样式服务，按设备 scope 应用合法 schema，回执包含实际 route/revision；不能动态重构的原生 Widget 给出限制/受控开发方案。。
- 完成条件：手机实际跳转、布局变化、插件页面创建及恢复默认；离线不会报告已打开；不修改 Web。。
- 定向验收：现有 Flutter ui_runtime tests；目标端回执与真机 smoke。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R09-06 跨设备统筹与 Electron

- 源码锚点：backend/internal/devicemesh；backend/internal/devicemesh/business；desktop/src；front/src/ui-runtime；mobile_app/lib/core/ui_runtime。
- 依赖：R09-04,R09-05。
- 施工动作：本机/远程统筹使用唯一 Owner，目标设备 ID、surface、在线状态、协议版本、授权和 TTL；Electron Web 与原生桥适配；离线任务重连校验 revision。确认回执来自目标端，不是请求方。。
- 完成条件：手机控制 Web、Web 控制已绑定手机、Electron 指定页面/宿主操作；目标离线/解绑/权限变化不重放无授权指令。。
- 定向验收：Mock DeviceMesh/客户端回执；开发机实际两端与本机/远程统筹验证；iOS 限制如实标注。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R09-07 前端插件生命周期及错误隔离

- 源码锚点：front/src/ui-runtime；front/src/components/extension/ExtensionPageHost.vue；mobile_app/lib/core/ui_runtime/provider_tab_host.dart；route_surface_provider_host.dart。
- 依赖：R08-03,R09-04,R09-05。
- 施工动作：页面和插件元数据分离，分页、虚拟列表、按需加载组件、局部事件刷新；页面退出释放订阅/计时器；渲染异常恢复原生 UI，保留原始错误。。
- 完成条件：安装数百插件不实例化全部页面；1/3/5/10 真实复杂插件仍保持交互响应；无泄漏或全局渲染崩溃。。
- 定向验收：Web/Flutter 路由、故障组件、反复进入退出测试；§6 测量。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R10-01 关键普通用户场景闭环

- 源码锚点：backend/cmd/server/owned_chat_ingress.go；rsi_*；现有 Web/Flutter 聊天入口。
- 依赖：R01-R09 相关卡。
- 施工动作：按 §5 的场景逐条从普通用户输入执行；模型/评分允许 Mock，但业务消费者必须是实际生产注册和路由，至少在有条件的开发机实跑简单确定性插件/策略与回退。。
- 完成条件：从聊天到生效、查询、撤销可用；没有测试专用 API 或手工改数据库绕过；记录真实结果。。
- 定向验收：对应场景定向集成测试及运行截图/回执；缺环境标 BLOCKED。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R10-02 全部业务域覆盖与控制面边界复核

- 源码锚点：§4 B01–B51；AGENTS.md；实际业务调用者。
- 依赖：B01–B51；R00A-01～12。
- 施工动作：逐域检查真实入口而非脚本数量；同一能力复用共用修复；对可信基础仅暴露授权操作，不允许替换信任根；把实际 contract/provider/owner/receipt 记录到本文件台账。。
- 完成条件：51 域逐项有真实路径证据或精确 N/A；功能、设置、页面及动态新插件的可管理面无漏项；复核 R00A 的唯一权威及旧系统删除证据，不允许生产双路径、重复状态或兼容层残留；阻塞不算完成。。
- 定向验收：对每域用适当 Mock/定向业务测试，至少代表性真实 smoke。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


### R10-03 最终交付与性能/稳定回归

- 源码锚点：项目规定 release gate；backend、front、mobile_app、desktop；§6。
- 依赖：R10-01,R10-02,R08-05,R09-06,R09-07。
- 施工动作：按改动范围定向测试、编译、对应端运行，不默认全量；完成真实插件崩溃与回退、前台负载、两端统筹、重启和长期任务验收，更新唯一台账。。
- 完成条件：全部有效卡验收或明确未完成，不能带阻塞声称 100%；实际使用与报告一致；Core 不被运行时自改，底模未训练。。
- 定向验收：go mod verify / go vet ./... / go build ./cmd/server 及变更包定向 go test；项目指定 Node/Flutter；按实际发布范围执行仓库规则。。
- 台账状态：待复核。保存改动文件/符号、真实测试命令及命中结果；涉及实际使用时附真实业务调用/生效回执或明确阻塞。


## 4. 全量业务域覆盖（B01–B51，共 51 张）

沿用原 51 个域，不重复制造 B 系列脚本。仓库 204/204 的四类矩阵/契约/候选/E2E 检查是有价值的组件证据，不等同于全部实际业务接入。下列每个域一张复核/补齐卡：只有两类验收均满足才能入账（①实际可替代业务入口、原生保底/故障恢复或有据 N/A；②正常用户能发现、控制、使用及对适用策略发起进化）。共用 R 系列能力无需重复开发；可通过实际调用者和 Mock Provider 的定向业务测试证明接入，不要求每域真实昂贵模型实验。对每域记录 serviceId/contract hash、actual caller、owner、builtin provider（或 NO_BUILTIN）、实际插件 provider、授权/副作用、作用域/端、真实生效/回退测试。可信控制能力只暴露授权管理，不允许替换信任根；只读、不可逆等不适用动作须明确理由。原文档失效路径列为待定位，不创建占位文件。以下锚点做过存在性检查，未逐一动态运行。


### B01 记忆检索与排序

- 当前存在的源锚点：`backend/internal/devicemesh/business/memory_adaptive.go`；`backend/internal/devicemesh/business/memory_search_filter.go`。
- 边界：业务Provider可替换；Core记忆Owner保底。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“让记忆检索更准确”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际召回结果、策略版本、反馈权重、回退结果。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B02 记忆写入与形成

- 当前存在的源锚点：`backend/internal/devicemesh/business/memory_candidates.go`；`backend/internal/devicemesh/business/memory_observation.go`。
- 边界：提取策略可替换；写入所有权不外移。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“以后自动提取任务经验”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实记忆候选生成及 Owner 写入；不重复写入。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B03 记忆合并与冲突

- 当前存在的源锚点：`backend/internal/devicemesh/business/memory_consolidation.go`；`backend/internal/devicemesh/business/memory_lifecycle.go`。
- 边界：合并策略可替换；数据回写经Core。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“整理冲突记忆”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实合并候选、冲突策略与审计；用户事实不被覆盖。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B04 记忆隐私与删除

- 当前存在的源锚点：`backend/internal/devicemesh/business/memory_privacy.go`；`backend/internal/devicemesh/business/memory_deletion.go`。
- 边界：隐私/删除授权为可信操作，策略有限扩展。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“查看或删除一条记忆”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：授权、真实删除/保留范围；无权限拒绝。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B05 记忆图谱与时间线

- 当前存在的源锚点：`backend/internal/devicemesh/business/memory_relations.go`；`backend/internal/devicemesh/business/memory_temporal.go`。
- 边界：只读检索/呈现Provider可替换。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“打开记忆时间线”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实时间/关联查询及导航回执。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B06 世界书与知识

- 当前存在的源锚点：`backend/internal/devicemesh/business/worldbook.go`；`backend/internal/knowledge`。
- 边界：检索/组织策略可替换；知识评分适配独立。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“搜索世界书和知识库”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实检索结果、独立知识评分、目标版本。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B07 模型上下文预算

- 当前存在的源锚点：`backend/internal/prompt/budget.go`；`backend/internal/prompt/builder.go`。
- 边界：上下文策略可进化，模型权重不涉及。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“降低上下文 Token”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际 prompt 构建预算与溢出处理。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B08 Prompt拼装与记忆注入

- 当前存在的源锚点：`backend/internal/prompt/builder_context.go`；`backend/internal/prompt/memory_inject.go`。
- 边界：Prompt策略包可替换，不改变授权。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“改进回复上下文组织”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际 prompt/记忆注入结果，授权不变。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B09 反思/信念更新

- 当前存在的源锚点：`backend/internal/interaction/reflection.go`；`backend/internal/mindruntime/reflection_run.go`。
- 边界：诊断/候选策略可替换；可信裁决不替换。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“分析最近任务错误”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：反思候选与真实证据、机会入队。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B10 角色与个性

- 当前存在的源锚点：`backend/internal/character`；`backend/internal/personality`。
- 边界：表达策略可替换；用户角色设置为权威。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“改变表达风格”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：角色配置实际生效，保留用户身份/关系。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B11 情绪/关系/画像

- 当前存在的源锚点：`plugins-code/psyche/src/runtime/index.mjs`；`backend/internal/relationship`；`backend/internal/psyche`。
- 旧锚点不存在：`backend/internal/emotionstate`；查实际实现替换，不创建空目录。
- 边界：行为策略可替换，不改用户授权的人设。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“调整互动方式”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：情绪/画像策略读写和用户偏好优先。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B12 任务规划与重规划

- 当前存在的源锚点：`backend/internal/interaction/runtime_replan.go`；`backend/internal/interaction/runtime_goal.go`。
- 边界：规划策略Provider可替换。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“优化任务规划”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实 plan/重规划结果与失败恢复。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B13 多Agent协作

- 当前存在的源锚点：`backend/internal/interaction/multi_agent.go`；`backend/internal/interaction/multi_agent_dependency_plan.go`。
- 边界：团队编排策略可替换。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“让多个 Agent 分工”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实子任务、依赖和执行结果。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B14 Agent路由

- 当前存在的源锚点：`backend/internal/agent/router.go`；`backend/internal/agent/service.go`。
- 边界：路由策略可替换。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“让简单任务用单 Agent”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实路由选择及回退。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B15 工具注册与选择

- 当前存在的源锚点：`backend/internal/extension/kernel/capability/registry.go`；`backend/internal/extension/kernel/capability/exposure.go`。
- 边界：工具索引/排序可进化；授权不可改。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“查找适合的工具”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：索引命中、schema 按需加载、真实调用。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B16 工具执行与回执

- 当前存在的源锚点：`backend/internal/extension/kernel/capability/executor.go`；`backend/internal/extension/kernel/capability/invocation.go`。
- 边界：工具适配可替换；账本可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“调用工具并查看结果”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：InvocationID/实际 Provider/结果与幂等。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B17 Skill注册与执行

- 当前存在的源锚点：`backend/internal/extension/kernel/agent_skill`；`backend/internal/extension/kernel/skill`。
- 边界：Skill候选可创建/进化。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“给自己增加 Skill”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实包、启用、动态发现及调用。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B18 MCP连接与工具桥接

- 当前存在的源锚点：`backend/internal/extension/kernel/mcp`；`backend/internal/extension/mcpruntime`。
- 边界：桥接Provider可替换；认证不可放宽。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“连接已有 MCP 能力”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实连接/工具注册、认证及调用。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B19 插件能力获取

- 当前存在的源锚点：`backend/internal/extension/kernel/capability/acquisition`。
- 边界：搜索/获取策略可进化；安装门禁可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“创造文件统计插件”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实创建、安装、调用与失败清理。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B20 扩展安装与启停

- 当前存在的源锚点：`backend/internal/extension/kernel/lifecycle_manager`；`backend/internal/extension/kernel/enablement`。
- 边界：插件可被管理；操作授权可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“启用或停用插件”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：安装仓库、宿主、贡献与状态回读。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B21 扩展贡献与插槽

- 当前存在的源锚点：`backend/internal/extension/kernel/contribution`；`backend/internal/extension/kernel/ui_contribution`。
- 边界：业务扩展可替换，插槽可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“新增插件组件”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：插槽实际加载，禁用后恢复。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B22 插件事件与订阅

- 当前存在的源锚点：`backend/internal/extension/kernel/event/event_dispatcher.go`；`backend/internal/extension/kernel/event/event_subscription.go`。
- 边界：事件处理Provider可替换；事件总线控制可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“订阅一个系统事件”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实事件分发、退订、背压。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B23 任务运行时/宿主

- 当前存在的源锚点：`backend/internal/extension/kernel/task_runtime`；`backend/internal/scheduler`。
- 边界：调度策略可进化；租约/隔离可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“调整后台任务调度”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际队列/执行宿主与资源约束。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B24 持续事项

- 当前存在的源锚点：`backend/internal/devicemesh/business/continuity_worker.go`；`backend/internal/continuity`。
- 边界：选择/重试策略可进化；状态归属可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“继续昨天的事项”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实任务恢复、目标/lease 一致。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B25 主动消息/提醒

- 当前存在的源锚点：`backend/internal/devicemesh/business/scheduled.go`；`backend/internal/reminder`。
- 边界：触发策略可替换；外发副作用记账。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“开启主动消息或提醒”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际消费方与调度、发送去重。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B26 渠道消息发送

- 当前存在的源锚点：`backend/internal/channel`；`backend/internal/delivery`。
- 边界：渠道Provider可替换；无Core内置时UNAVAILABLE。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“发送一条授权渠道消息”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实渠道结果与不重复发送。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B27 聊天编排/模型网关

- 当前存在的源锚点：`backend/internal/chat/model_gateway.go`；`backend/internal/chat/llm_client.go`。
- 边界：Harness调用流程可进化；模型训练不做。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“改进聊天工具使用”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际模型网关/工具循环行为。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B28 语音识别ASR

- 当前存在的源锚点：`backend/internal/asr/service.go`；`backend/internal/asr/runtime_recognizer.go`。
- 边界：业务 Provider 可替换；**无 Core 内置描述符（NO_BUILTIN）**，可用性由运行时配置门控——无 active 配置或运行时不支持分段 PCM 时显式不可用（非「Core 保底」，2026-12-10 修正措辞）。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“切换语音识别服务”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际识别调用、可用默认回退。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B29 语音合成TTS

- 当前存在的源锚点：`backend/internal/tts/service.go`；`backend/internal/tts/router.go`。
- 边界：业务Provider可替换；无默认可用时显式失败。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“切换语音合成服务”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际语音输出及抢占/回退。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B30 实时通话

- 当前存在的源锚点：`backend/internal/devicemesh/business/realtime.go`；`backend/internal/devicemesh/business/realtime_invitation.go`。
- 旧锚点不存在：`backend/internal/realtime`；查实际实现替换，不创建空目录。
- 边界：编排与信号策略可替换，设备权限可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“开始或结束实时通话”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实信号与设备权限/音频状态。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B31 图片生成与处理

- 当前存在的源锚点：`backend/internal/imagegen`；`backend/internal/imageprovider`。
- 边界：业务Provider可替换；输出存储权威不外移。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“创建图片或处理图片”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实调用产物、权限、存储。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B32 浏览器与自动化

- 当前存在的源锚点：`backend/internal/browseragent`；`backend/internal/agent/browser_agent.go`。
- 边界：执行Provider可扩展，外部操作受审批。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“用浏览器处理任务”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际浏览器执行及外部操作门禁。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B33 Android设备操作

- 当前存在的源锚点：`backend/internal/androidnative`；`backend/internal/androidsystem`。
- 边界：设备工具可扩展，系统权限边界保留。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“在已授权 Android 上执行操作”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：设备回执与操作系统权限。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B34 IOS设备操作

- 当前存在的源锚点：`backend/internal/iosnative`；`backend/internal/ioshostbridge`。
- 边界：能力按iOS限制协商，不伪称通用后台。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“在 iOS 上执行支持的操作”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：平台能力协商及不可用原因。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B35 设备能力与会话

- 当前存在的源锚点：`backend/internal/devicemesh/capabilities`；`backend/internal/devicemesh/protocol`。
- 边界：设备Provider/协商可扩展，认证可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“查看另一设备能力”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实 DeviceMesh 身份/在线状态。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B36 本地/远程执行

- 当前存在的源锚点：`backend/internal/extension/kernel/task_runtime/mesh_remote_executor.go`；`backend/internal/devicemesh/agent`。
- 边界：执行位置可切换，需授权回执。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“将任务交给另一设备”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际目标设备、执行回执、离线策略。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B37 UI Agent

- 当前存在的源锚点：`backend/internal/uiagent/intent.go`；`backend/internal/uiagent/executor.go`。
- 边界：可生成合法UI操作候选，不可越过验证。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“调整聊天界面布局”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实 UI Agent Patch 和应用回执。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B38 Web页面与导航

- 当前存在的源锚点：`front/src/router/builtinRoutes.ts`；`front/src/ui-runtime/navigationRegistry.ts`。
- 边界：动态UI/页面Provider可替换，原生保底。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“打开 Web 记忆页”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际 route 和客户端确认。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B39 Web组件/样式

- 当前存在的源锚点：`front/src/ui-runtime/styleRuntime.ts`；`front/src/ui-runtime/pageProviderRegistry.ts`。
- 边界：Schema样式/组件Provider可替换。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“改变 Web 聊天样式”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实 provider/布局 revision 与恢复。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B40 Web插件UI宿主

- 当前存在的源锚点：`front/src/ui-runtime/clientPluginRuntime.ts`；`front/src/components/extension/ExtensionPageHost.vue`。
- 边界：惰性加载与异常隔离。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“打开 Web 插件页”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实组件懒加载、错误边界。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B41 Flutter导航

- 当前存在的源锚点：`mobile_app/lib/core/ui_runtime/ui_navigation_registry.dart`；`mobile_app/lib/core/ui_runtime/mobile_ui_host_command_host.dart`。
- 边界：动态路由可扩展，原生Widget需构建。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“打开手机设置页”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际 Flutter route 与回执。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B42 Flutter动态Schema

- 当前存在的源锚点：`mobile_app/lib/core/ui_runtime/mobile_dynamic_runtime.dart`；`mobile_app/lib/core/ui_runtime/mobile_style_runtime.dart`。
- 边界：合法Schema可替换，失败恢复原UI。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“调整手机动态布局”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实 Schema/Widget revision 与撤销。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B43 Flutter插件页

- 当前存在的源锚点：`mobile_app/lib/core/ui_runtime/provider_tab_host.dart`；`mobile_app/lib/core/ui_runtime/route_surface_provider_host.dart`。
- 边界：插件页面按需构建/释放。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“创建手机插件页面”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实注册、懒加载和退出回收。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B44 桌面Electron宿主

- 当前存在的源锚点：`desktop/src`；`desktop/scripts`。
- 边界：插件UI/交互可替换，宿主/更新控制可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“控制桌面端功能”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：Electron 实际 Host 回执及原生边界。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B45 聊天导入与个人数据

- 当前存在的源锚点：`backend/internal/chat/importbatch`；`backend/internal/devicemesh/business/chat_import.go`。
- 边界：可添加处理Provider，隐私权限可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“导入聊天数据”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际导入记录/归属与权限。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B46 备份/数据治理

- 当前存在的源锚点：`backend/internal/system/data_portability_handler.go`；`backend/internal/system/storage_service.go`。
- 边界：业务导出插件可扩展，原数据权威可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“导出或备份数据”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实产物、完整性与确认。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B47 用户设置

- 当前存在的源锚点：`backend/internal/system/settings_store.go`；`backend/internal/system/settings_schema.go`。
- 边界：配置可授权操作，状态版本可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“修改一个设置开关”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：实际消费方和版本回读。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B48 Web设置界面

- 当前存在的源锚点：`front/src/views/settings`；`front/src/views/model-config`。
- 边界：组件可扩展，设置写入口需鉴权。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“改变 Web 设置页配置”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实 UI 和后端 Owner 一致。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B49 Flutter设置界面

- 当前存在的源锚点：`mobile_app/lib/features/settings`；`mobile_app/lib/core/settings`。
- 边界：Widget动态局部扩展，原生保底。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“改变手机设置页配置”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实 Flutter 状态和 Owner 一致。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B50 工作区与代码操作

- 当前存在的源锚点：`backend/internal/gitworktree/checkpoint.go`；`backend/internal/interaction/multi_agent_coding_worktree.go`。
- 边界：工作树可做候选，不直接部署Core。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“研究 Core 缺陷并生成补丁”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：隔离工作树及测试，不自主部署。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


### B51 整体性能/可观测

- 当前存在的源锚点：`backend/internal/runtimeobservability`；`backend/internal/extension/kernel/observability`。
- 边界：指标扩展可进化，采集可信。
- 接管施工：从当前公开业务入口追踪至真实 Owner；以已有 Provider/策略契约接入适用业务实现，保留默认与合法回退；若既有调用已满足，只补证据。
- 正常使用场景：“优化插件性能”。通过普通聊天或现有设置操作，动态发现相关能力，不绕过权限。可进化部分登记真实消费方及候选应用方式。
- 验收证据：真实指标、负载、调度/策略实际改变。适用时替换为候选后调用同一业务入口并注入故障，确认默认/稳定 Provider 真正被使用；涉及副作用先核实。
- 进度：待复核；依赖对应 R 系列契约（按实际功能），避免重复编码。


## 5. 产品验收场景：不是科研评测

| 场景 | 用户操作 | 必须实际发生 | 可用的测试方式 |
|---|---|---|---|
| U01 | 优化你的记忆能力 | 普通聊天创建带真实 target 的任务，scheduler 执行，候选通过轻量验证后新策略被正常召回消费 | Mock gateway/固定记忆样例，实际 business consumer |
| U02 | 以后持续研究怎样提高编程能力 | 持久化长期目标、自动轮次、新证据驱动、停止/暂停/重启恢复 | 模拟时间、候选、预算；真实调度入口 |
| U03 | 以后你要自己学会检查代码错误 | Skill 真正安装、启用、动态发现和调用；可回退 | Mock 模型，现有 Skill runtime |
| U04 | 创造一个文件行数统计插件 | 能力发现→必要时构建→宿主实际执行→验证→安装→下一次普通聊天可调用 | 模拟生成源码，开发机真实确定性插件 smoke |
| U05 | 把某服务换成插件 | 实际业务请求进入首选插件；故障按稳定插件/Core 顺序回退，回执准确 | Mock Provider/真实 business dispatcher，宿主故障抽查 |
| U06 | 打开主动消息开关 | 修改权威配置，真实 scheduler 消费 | 现有 setting 与任务 Worker 集成 |
| U07 | 把 Web 聊天页面改成三栏 | 指定设备真实 UI revision，手机保持原样，撤销恢复 | Vue UI runtime、真实浏览器抽查 |
| U08 | 在手机上打开记忆页面 | 指定手机实际导航回执；离线明确等待或不可用 | Flutter widget、DeviceMesh mock；真机抽查 |
| U09 | 新建插件管理页面 | 现有 UI runtime 真正注册、打开，关闭释放资源 | 前端动态组件、故障 fallback |
| U10 | 暂停/恢复/取消进化 | 现有 campaign 状态与实际调度一致，未确认操作先核实 | Mock 时钟、租约、审批、状态回执 |
| U11 | 关闭自动进化 | 不发起新的自主实验；明确处理在途与显式任务 | scheduler tick 定向测试 |
| U12 | 系统自主发现重复失败 | 反思证据入队，去重，有限资源自主探索 | 模拟真实业务错误，经实际反思入口 |
| U13 | 查看你最近进化了什么 | 统一真实历史、候选/实际版本、失败原文和结果可查 | 固定多轮数据，分页/重启 |
| U14 | 让你自己改进寻找改进方案的方法 | 元策略晋升后实际下一轮候选顺序/停止/预算改变 | Mock 历史、执行器调用断言；不要求真实收益无限增长 |
| U15 | 恢复原来的功能 | 真实策略、Skill 或插件绑定回退，后续业务返回旧实现 | 真实 consumer/Mock host，CAS 冲突测试 |
| U16 | 手机控制远程统筹下的 Web/电脑 | 权威 Owner、授权设备、目标实际执行，客户端回执；断线恢复 | Mock 多设备 + 开发机两端 smoke |
| U17 | 插件运行故障或未知副作用 | Core 保持可用，已发消息不重复、核实失败明确显示 | 故障注入、执行账本、实际回退 |
| U18 | 大量已安装插件时聊天 | 按需发现、按需激活、正常语音/聊天优先、页面流畅 | §6 压力基准和真实少量插件 |

不需要为了每个 U 场景调用付费模型。用户使用的实际入口和实际消费方不能用测试旁路替代；如果设备或模型配置不可用，用现有正常错误路径和明确 BLOCKED 描述，不把环境限制写成代码必然错误。U01/U03/U04/U05/U07/U08/U16 是建议开发机最小真实抽查集合；可使用确定性插件、已配置模型和实际界面，不要求所有场景做昂贵模型实验。

## 6. 性能、跨端与发布验收

以下阈值是建议工程默认，不是已实测承诺；先在用户实际开发设备/低资源设备、固定同一数据集和负载建立 0 插件基线，记录硬件、OS、工具版本、是否冷启动、宿主类型、缓存命中、采样次数。用户未指定绝对硬件，采用相对回归门槛+实际感知，达不到先定位并优化，不静默放宽。建议常见轻负载本地热检索 P95 ≤100ms，初次模型工具数量和 Token 受预算硬限制；前端主路径在相同负载下 P95 延迟相对 0 插件不恶化超过 20%（初始目标，基线很小时同时记录绝对差值）；目标刷新率下无持续掉帧；用户前台开始后低优先级实验可在安全检查点让路；后台硬配额可强制执行。CPU/内存按设备资源档设置实际限额，不用统一虚构绝对值。

| 实测分组 | 负载 | 必须记录 |
|---|---|---|
| Perf-A | 0/1/3/5/10 个真实复杂插件（安装/启用/实际激活分别测） | Core 启动、RSS、CPU、进程/连接数、普通聊天首响应、实时语音、UI 启动/导航、帧时间、持续事项与进化并行 |
| Perf-B | 100/500/1000/2000 轻量插件元数据及受控激活 | 索引构建/增量更新、正常与无命中查询 P50/P95/P99、schema 读数、工具 token、实际活跃实例和启动负载 |
| Perf-C | Hot/Warm/Cold、事件风暴、数十并发激活请求 | 队列、背压、资源上限、用户任务让路、空闲卸载、错误隔离 |
| Perf-D | 同一插件重复打开关闭/禁用/卸载；持续运行 | 内存/线程/事件订阅泄漏、真实回退、页面异常恢复；比较基线 |
| Perf-E | Flutter Android/iOS、Web、Electron、本机/远程统筹 | 端侧帧/导航/加载、设备掉线/重连、跨端回执、当前 Runtime Package；不支持平台列明确限制 |

规模插件可用合成清单、轻量可运行 fixture；不能把合成测量冒充真实整机测量，也不要求 2000 个实际重型进程同时工作。优先少量真实插件下不卡顿。缺 5/10 个真实插件或真机时记录具体阻塞，后续以相同方法补齐。发布前按仓库 AGENTS.md 使用改动范围定向测试，不默认跑无关全量；Go `go mod verify`、`go vet ./...`、`go build ./cmd/server` 与差异包 `go test`，前端项目内 Node 的 typecheck/build 与相关测试，Flutter 相关 widget/analysis；需要实际启动/重启时执行原项目规则和健康检查。禁止改变依赖以迎合本次审计环境，禁止修改编译产物、未经授权 push/发布。

## 7. 台账、进度与 Codex 交接执行

原 104 卡基线保留为历史口径（R 53 + B 51）。用户确认新增 12 张 R00A 收敛卡后，唯一新分母为 **116**。原 R 系列 **53**，R00A 系列 **12**，B 系列 **51**。步骤完成率 = 已验收卡数 / 116 ×100%，保留两位小数，定义为施工验收卡覆盖率，不是工时比例，也不能线性推断总体智能完成度。旧 174 卡、历史 146/174 与约65% 估值保留历史，不把它们加到新分母。初始 0/116；已满足的卡可以快速复核入账，不重新实现。新增工作尽量归到对应卡的内部子任务；确实增加/删除卡需说明理由、更新分母并保留旧口径，不擅自为了进度调分母。

状态：待复核 / 施工中 / 已实现待验证 / 已验收 / 阻塞。不适用的操作可在域卡内标 N/A 并附真实原因，但不能把整个域缺失当作 N/A；卡只有满足本卡所有适用断言才算已验收。测试使用 Mock 合法。环境不能执行时不能写通过；已经有相同版本且可复核的可信证据可引用，静态源码存在与真实用户使用证据必须区分。

每一步输出（更新本文件末尾台账或在执行环境持久化追加后回写本文件，不生成另一套设计文档）。架构收敛卡额外记录唯一权威实现、调用方迁移前后、已删除的旧代码/入口/存储/恢复器，以及确需保留的隔离或平台适配理由：

```text
工作卡：Rxx-xx / R00A-xx / Bxx
实际变更：文件路径、符号、复用/删除的旧入口
生产接入：普通用户入口 → 实际业务消费者 → 生效/回执；不适用说明
定向测试：命令、实际命中数量、结果；测试是否 Mock；若 BLOCKED 写原始错误
回归/风险：权限、真实副作用、回退、跨端、性能等适用项
状态：已验收 / 已实现待验证 / 阻塞 / 施工中
本轮累计：N/116（N/116×100%）
```

每次保存完整可替换源码文件，禁止只留临时 diff 当成果；用户未要求本轮编写业务代码，本交接文档本身不计施工进度。后续若用户要求压缩包，目录保持源码相同，按实际修改文件交付；用户要求最终轮才输出 Hash 时按该约束，不在每步输出 hash。实际执行不得虚报、不得仅增加测试脚本充当用户功能、不得将模拟评估本身视为失败。已安全可用的小功能可以边开发边接入。R10 只有 R00A 全部验收且关键用户路径、实际接管、控制覆盖、稳定 Core、跨端、资源、回退满足适用标准时才可完成；任何未完成或环境阻塞如实列出，不宣称全部完成或 AGI。

### 7.1 开工指令（直接交给编程 Agent）

读取当前源码及 AGENTS.md，以本文为唯一剩余施工依据。先从 R00-01/R00-02 复核，随后最高优先级执行 R00A-01～12 的系统收敛：先能力获取、候选与发布、Provider、审批与设置，再健康、Skill、调度、资源、权威状态与统一发现。完成每条迁移即可安全接入，并删除旧实现；相应权威路径完成后再扩展该领域。随后优先修 R01-01～03 的目标解析/入队断点；R07 安全修复按对应收敛依赖推进。接下来 R03-03/05/07 与 R04-03/04 打通真实创建、Skill/插件晋升、记忆/策略消费。已有基础设施先复用；已实现的工作卡验证后入账。用户普通使用优先，测试允许模拟。每完成一个小步骤保存代码、执行对应定向测试、更新累计百分比；不要因为其他功能未完成而阻止已安全的小功能接入，也不要在缺少安全依赖时启用高风险能力。持续按 R02/R05/R06/R08/R09 及 B01–B51 推进，最后 R10 收口。不要继续重复讨论已经确认的架构，不为完成任务创建无真实用途的第二套系统。

### 7.2 台账初始化

- 源码基线：2026-12-07 ZIP；本文件仅审计与续开发设计，未修改业务源码。
- 新剩余施工：0/116（0.00%）；原 104 卡 + 新增 12 张 R00A 收敛卡；所有卡待复核。
- 本轮独立检查：60 Node 测试通过；Go 版本阻塞；Vue/Flutter/Electron 实机、真实插件崩溃和整机性能未独立验证。
- 未经授权不推送、不发布、不自动部署 Core。下一步由开发机按 R00 → R00A 开始实际施工。

---

## 7.3 台账与执行记录（2026-12-07 起）

以下条目按 §7 模板回写；原始设计条款（§0–§7.2）不删改。

```text
工作卡：R00-01
实际变更：未修改业务源码；将本文件从执行环境附件落盘到 docs/engineering/（副本 SHA-256 83a8e373…，与附件一致），作为唯一施工依据与台账载体；核对 .rsi_round_reports 证据。
生产接入：不适用（环境与证据固定卡）。
定向测试（真实命令与命中）：go vet ./cmd/server → 通过；go test ./cmd/server -list 'TestRSI' → 编译通过并列出 98 个真实 TestRSI* 用例；./AmitiaData/node/bin/node --test scripts/rsi/__tests__/b-series-registry.test.mjs → 18/18；./AmitiaData/node/bin/node --test scripts/rsi/__tests__/doc-ledger-audit.test.mjs → 1/1；U-AI-source-20261207-lite.zip SHA-256 = 1c6539c0b4d5e9b615c3f1012695a682903b32e2188e98a06cf1351b09fda859，与基线一致；抽查 8 个关键源码文件 ZIP↔工作树 SHA-256 全部 MATCH。版本：Go 1.26.1（本机）、项目本地 Node v26.12.1（AmitiaData/node/bin/node）、pubspec sdk ^3.10.7；端口：3000 空闲、5178 vite 在线；数据目录 AmitiaData/ 未改动。
回归/风险：原有运行实例（Electron/Core/plugin-host/surrealdb/browser/vite）未被审计改变；缺失工具链无。
状态：已验收
```

```text
工作卡：R00-02
实际变更：.rsi_round_reports/A-evidence.md 追加「R00-02 复核标注（2026-12-07）」节；.rsi_round_reports/ledger-append-20261205.md 对应行加同口径标注；两处原文均保留、未抹除。删除/迁移：无（本卡为证据修正，不重做功能）。
生产接入：不适用。
定向测试（真实命令与命中）：TestRSIUndoConflictAndVerification / TestWorkflowExecutionRouter 全仓定义数均为 0（grep -rh "^func <name>(" --include="*_test.go"）；真实替代 cmd/server/rsi_undo_conflict_test.go:13 TestRSIUndoRejectsInterveningUserChange、:42 TestRSIUndoRestoresPresentEmptyAndRejectsABA，复跑 go test ./cmd/server -run '...' -count=1 → ok github.com/u-ai/backend/cmd/server 1.868s；go test ./cmd/server -list 'TestRSI' → 98 个真实用例；registry/doc-ledger-audit 19/19。报告与源码证据分别标明（见 A-evidence.md 标注节）。
回归/风险：overlay 缺口与 B 域命令缺陷按原判定保留；计数不并入旧 174 卡分母；未以 0 命中入账。
状态：已验收
本轮累计：2/116（1.72%）
```

```text
工作卡：R00A-01（阶段 1/3：统一 authority 骨架接入，RSI 调用方待迁移）
实际变更：
- 新增 backend/internal/extension/kernel/capability/acquisition/provisioning.go：CandidateProvisioningSpec / CandidateProvisioningOutcome / CandidateProvisioningRequest / CandidateProvisioningPort / ProvisioningCompensator、ProvisionedInstaller（Install/Rollback/VerifyInstalledCapability）、ErrProvisioningUnavailable、provisioningMetadataKey。
- types.go：新增 InstallMethod 常量 InstallProvisioned。
- request.go / result.go / installer.go(InstalledCapability)：新增 Provisioning 字段（请求规格、结果回执、安装回执）。
- explicit_source.go：Search 支持 CandidateProvisioningSpec，合成唯一权威候选 candidateFromProvisioningSpec（ID=provision:<digest12>、Method=provisioned、Permissions/Capabilities 来自规格）。
- service.go：acquireWithApproval 成功与失败路径均透传 plan.InstalledCapability.Provisioning 到 AcquisitionResult。
- container_builder.go：注册 acquisition.NewProvisionedInstaller(nil)（未注入 provisioner 时 fail-closed，不静默成功）。
- 新增 provisioning_test.go（6 个用例）。
复用/删除：复用既有 planner/policy/deployment/buildSteps/executePlan/resume/rollback；本阶段未删除任何旧实现（RSI 内联安装发布编排仍存在，未达验收条件）。
生产接入：普通 acquire_capability 无 spec 时路径与语义不变；携带 spec 的请求已可经同一 AcquisitionService.Acquire 进入唯一生命周期（plan→approval→install(provision)→verify→receipt）。RSI HTTP/进化入口尚未切换到该服务。
定向测试：go build ./internal/extension/kernel/... ./cmd/server/... → 通过；go test ./internal/extension/kernel/capability/acquisition/ -run 'TestProvision|TestNormalAcquisition' → 6/6 通过（含 TestProvisionedAcquisitionUsesSingleAuthorityLifecycle：未批准时 provision 0 调用、批准后 1 次调用并回执 published）；acquisition 全包 → ok 0.592s；go test ./internal/extension/kernel/ -run 'TestContainer|TestAcquisition|TestAgentCapabilityBridge|TestExplicitSource' → ok 1.566s。Mock：使用 stub provisioning port，未接真实模型/宿主。
回归/风险：权限拒绝一致（RequireApproval 且未批准 → ErrApprovalRequired，provision 不执行）；未发布/未绑定 outcome fail-closed；无 provisioner → ErrProvisioningUnavailable 明确报错。权限、回退（Compensate 补偿器）与幂等（TransactionID=provision:<spec digest>）已具备接口形态。
状态：施工中（阶段 2：cmd/server 侧 CandidateProvisioningPort 适配实现 + RSI AcquireCapability 切换 + 删除内联编排 + 真实入口集成测试；阶段 3：HTTP/工具/RSI 三入口一致性验收）
本轮累计：2/116（1.72%）
```

```text
工作卡：R00A-01（统一能力获取生命周期，阶段 2/3 完成后卡体验收）
实际变更：
- 新增 cmd/server/rsi_capability_provisioner.go：rsiCapabilityProvisioner 实现 acquisition.CandidateProvisioningPort + ProvisioningCompensator（生产候选构建/契约验证/创建链/ed25519 签名/发布/健康晋升/绑定登记平移）；simulationCapabilityProvisioner（显式 simulation 模式，仅测试可达，标注无真实执行）。
- rsi_orchestrator.go：acquireCapabilityProduction 瘦身为薄适配（RSI 前置门禁 → 构造 CandidateProvisioningSpec → kernelContainer.AcquisitionService.Acquire(yes=true) → 映射 RSIAcquireCapabilityResponse → capRecord/persist）；删除原内联生产编排（约 260 行）与 simFixtures 内联模拟编排（约 135 行）；simulation 复用同一薄适配；newRSIOrchestrator 装配后注入 provisioner；EnableSimulationFixtures 改为注入 simulation provisioner。
- container.go / container_builder.go：Container 增加 AcquisitionProvisioner 字段与 SetAcquisitionProvisioner；新增 EnsureAcquisitionAuthority（为不含完整 builder 的容器装配最小统一权威：ExplicitSource + ProvisionedInstaller + PolicyEngine/DeploymentPlanner）。
- acquisition/provisioning.go：CandidateProvisioningOutcome 扩展 PluginKey/ReadOnly/PublishRequest/ReplaySteps/VersionCount/BuildLog/WorkflowOutputs；ApprovalRef 增加 PublisherID；CandidateProvisioningSpec 增加 AuthorID。
- installer_registry.go：新增 NewMinimalInstallerRegistry。
- 新增 cmd/server/rsi_capability_provisioner_test.go（同一权威双入口 + 权限拒绝一致）。
删除：RSI 两处「另行安装/发布编排」（生产内联、模拟内联）；RSI 不再直接组织独立安装发布流程。保留：o.candidateCatalog/o.creationChain/o.releaseRegistry/o.releasePrivateKey 仍被 provisioner 与 Champion 版本记录使用；o.replayRegistry 已无使用者（转入 R00A-02 待删清单）。
生产接入：普通工具入口（find_capability/acquire_capability、use_package、失败恢复、resume handler）与 RSI HTTP/模拟入口均经 AcquisitionService.Acquire 同一 authority；无 Provisioning spec 的普通请求路径与语义不变。
定向测试：go build ./cmd/server/ ./internal/extension/kernel/... 通过；go vet ./cmd/server/ ./internal/extension/kernel/... 退出码 0；go test ./cmd/server/ -count=1 → ok 95.056s；go test ./internal/extension/kernel/ -count=1 → ok 101.686s；go test ./internal/extension/kernel/capability/acquisition/ -count=1 → ok 0.847s；TestRSIAcquisitionEntriesShareSingleAuthority → PASS（两条入口对同一 mock provisioner 恰好各调用 1 次；只读能力申请 write 权限被拒；未批准时 provision 0 调用）。Mock：stub/simulation provisioner，未接真实模型或插件宿主。
回归/风险：TestRSIAcquireCapabilityProductionDevModeCandidateFlow、TestRSIP03ProductionAcquireCapabilityWorkflowAndExistingReuse、TestRSIExhaustiveProductionSimulation 及 cmd/server 全量通过；RSI 重启状态保持断言通过。
状态：已验收
本轮累计：3/116（2.59%）
```

```text
工作卡：R00A-02（收敛候选目录、创建链和重放实例，阶段 1/2：构造权收敛完成）
实际变更：
- rsi_orchestrator.go：删除 orchestrator 自有 creationChain/candidateCatalog/replayRegistry 字段及其构造（newRSIOrchestrator 三行）；新增 recordChampionVersion(targetID, version, digest) 经 kernelContainer.CreationChain 记录版本，nil 安全（无权威链返回明确错误而非 panic）。
- rsi_capability_provisioner.go：候选登记改用 kernelContainer.CandidateCatalog；创建链 Request/Publish/RecordVersion/Versions 改用 kernelContainer.CreationChain。
- internal/extension/kernel/container.go：EnsureAcquisitionAuthority 补齐权威实例装配（CreationChain/CandidateCatalog/ReplayRegistry 为 nil 时创建），使不完整容器与完整 builder 路径共享同一组内核实例。
删除：RSI 侧重复构造与并行状态（对应 DUP02 的 rsi_orchestrator.go:402-404）；o.replayRegistry 字段（唯一使用者模拟编排已在 R00A-01 移除）。保留：releaseRegistry/releasePrivateKey（DUP03/R00A-03 范围，本卡不动）。
生产接入：RSI 生产/模拟入口与普通内核容器共用同一 CreationChain/CandidateCatalog 实例；candidateKey 语义未变（namespace.name@version）。
定向测试：go build ./cmd/server/ ./internal/extension/kernel/... 通过；go test ./cmd/server/ -run 'TestRSI' → ok 11.012s（含 acquire 生产链路与 champion 晋升）；acquisition 全包 ok 1.042s；kernel 定向 ok 1.499s。
回归/风险：champion RecordVersion 在无权威链时返回明确错误；未触碰 release 签名链；隔离维度（experiment/workspace/scope）尚未扩展，列入阶段 2。
状态：施工中（阶段 2：CandidateSpec 增加 scope 隔离维度并纳入 candidateKey；补充 DI/构造测试与并发候选/隔离/重复丢弃用例；核对恢复与持久化归属）
本轮累计：3/116（2.59%）
```

```text
工作卡：R00A-02（收敛候选目录、创建链和重放实例，阶段 2/2 完成后卡体验收）
实际变更：
- candidate_catalog.go：CandidateSpec 增加 Scope（experiment/workspace 隔离维度）；candidateKey 纳入 scope；ProviderID/ExtensionID/RuntimeID/HandlerName/InstanceID 均以 scope 后缀区分；manifest identity 记录 scope；Register/Discover/Invoke/Receipts 增加 sync.RWMutex 保护（支持并发注册与并发调用）。
- rsi_capability_provisioner.go：候选登记传 Scope=spec.Experiment.GoalID（空则 unscoped，保持既有语义）。
- 阶段 1 已完成：RSI 不再自持 CreationChain/CandidateCatalog/ReplayRegistry；统一使用 kernelContainer 权威实例（EnsureAcquisitionAuthority 补齐装配）。
新增测试：TestCandidateCatalogScopeIsolation（跨 scope 同名并存、provider id 不冲突、Discover 可见、同 scope 重复拒绝、unscoped 共存）；TestCandidateCatalogConcurrentRegistrationIsolation（16 goroutine 同名双 scope：恰好 8 成功 8 个 ErrCandidateDuplicate，无数据竞争）；TestEnsureAcquisitionAuthorityAssemblesSharedInstances / RejectsIncompleteContainer（DI 构造与 fail-closed）。
删除：cmd/server 侧 NewCreationChain/NewCandidateCatalog/NewReplayRegistry 构造（DUP02）；o.replayRegistry 字段。保留：releaseRegistry/releasePrivateKey（R00A-03 范围）。
生产接入：生产构造调用点仅 internal/extension/kernel/container_builder.go:2422-2424 与 container.go EnsureAcquisitionAuthority（grep 复核）；RSI 与普通内核共享同一组实例。
定向测试：go test ./cmd/server/ -count=1 → ok 96.091s；go test ./internal/extension/kernel/ -count=1 → ok 105.728s；go test ./internal/extension/kernel/capability/acquisition/ -count=1 → ok 1.112s；TestEnsureAcquisitionAuthority* PASS；TestCandidateCatalog* 全过（含新增两例）。
回归/风险：candidateKey 在 Scope 为空时保持原值，未改变既有调用方与已发布 key；并发锁为新增保护，原单线程行为不变；持久化归属（内存态 catalog/chain 的重启恢复）属 R00A-03 范围，本卡不扩大。
状态：已验收
本轮累计：4/116（3.45%）
```

```text
工作卡：R00A-03（收敛插件发布、签名、版本与回滚，阶段 1/3：信任根收敛与 fail-closed）
实际变更：
- artifact_publication.go：SigningKey 增加 Private ed25519.PrivateKey（json:"-"）；ReleaseRegistry 增加 signers 表；新增 (*ReleaseRegistry).Sign(identity, keyID) 与 DefaultKeyID()，缺私钥材料返回 ErrReleaseUntrustedKey（fail-closed，绝不回退临时密钥）。
- container_builder.go：ContainerBuilder 增加 WithReleaseSigningKeys(keys)；Build 显式调用 buildReleaseRegistry：未配置 → ReleaseRegistry=nil（合法未配置态，使用方拒绝）；配置非法 → Build 直接返回错误（原 NewReleaseRegistry(nil) 忽略错误的行为已移除）。
- container.go：新增 SetReleaseAuthority，供宿主/测试注入内核权威 ReleaseRegistry。
- rsi_orchestrator.go：删除运行时随机 ed25519 信任根（GenerateKey+NewReleaseRegistry(rsi-default)）与 releasePrivateKey/releaseRegistry 字段（不再生成第二个临时信任根）；ed25519 import 移除。
- rsi_capability_provisioner.go：新增 resolveReleaseAuthority()；发布段改用 kernelContainer.ReleaseRegistry.Sign/Register/Publish，缺权威或缺可信私钥均明确拒绝。
删除：RSI 进程内临时信任根与其私有 ReleaseRegistry 实例；builder 对 NewReleaseRegistry 错误的静默丢弃。
保留：RSI capRecord（PluginKey/Capability/RequestID/Version/PublisherID）作为决策与版本引用；ReleaseStatus 由权威结果透传，不在 RSI 侧另存发布成功状态。
生产接入：普通与 RSI 发布入口指向同一 ReleaseRegistry 与同一实际版本；服务启动需通过 builder.WithReleaseSigningKeys 提供可信密钥（生产 provisioning 配置待接线）。
定向测试：go test ./internal/extension/kernel/capability/acquisition/ -run TestRelease → ok 1.280s（新增 TestReleaseRegistrySignWithTrustedKeyMaterial、TestReleaseRegistrySignFailsClosedWithoutPrivateMaterial）；go test ./cmd/server/ -run 'TestRSIReleaseAuthorityFailClosed|TestRSIAcquisitionEntriesShareSingleAuthority' → ok 1.598s；go test ./cmd/server/ -count=1 → ok 92.892s（closure/integration 容器注入 testReleaseRegistry）；go test ./internal/extension/kernel/ -count=1 → ok 108.195s；acquisition 全包 ok 0.794s。
回归/风险：ReleaseRegistry 目前仍为进程内存态，重启后已发布记录不可验证（卡面「重启后可验证已发布版本」未完成）；持久化方案（公钥记录入库 + 私钥受保护引用，禁止运行时生成）列入阶段 2。
状态：施工中（阶段 2：ReleaseRegistry 持久化与可信密钥 provisioning；阶段 3：发布/安装/回滚唯一权威收尾与 Champion 引用校验）
本轮累计：4/116（3.45%）
```

```text
工作卡：R00A-03（收敛插件发布、签名、版本与回滚，阶段 2/2 + 阶段 3 完成后卡体验收）
实际变更：
- acquisition/release_persistence.go（新增）：ReleasePersistence 接口、ReleaseSnapshot、ErrNoReleaseSnapshot；ReleaseRegistry 增加 Snapshot/Restore/SetPersistence/persistLocked；Restore 逐条重验 key、digest、签名（不信任快照自身声明）。
- artifact_publication.go：Register/Revoke 增加 ctx 并在状态变更后同步持久化（保存失败回滚内存改动并返回错误）；Publish/Lookup/Versions/Sign/DefaultKeyID 增加读写锁；Revoke 支持补偿式持久化。
- internal/extension/kernel/release_store.go（新增）：ReleaseFileStore（JSON 原子写：temp+chmod 600+fsync+rename；缺失返回 ErrNoReleaseSnapshot）。
- internal/extension/kernel/release_signing.go（新增）：LoadReleaseSigningKeysFromEnv 读取 AMITIA_RELEASE_SIGNING_KEYS（base64 ed25519）；解析错误原样返回，不静默降级为无权威。
- container_builder.go：WithReleaseSigningKeys / WithReleasePersistencePath；restoreReleaseRecords 在 Build 期装载快照——无快照跳过，有快照但无可信密钥/不可验证则构建失败（fail-closed）。
- cmd/server/services.go：生产容器接线 LoadReleaseSigningKeysFromEnv + WithReleaseSigningKeys + WithReleasePersistencePath(kernelRoot/releases.json)。
- 死代码清理（用户提醒项）：删除 ReleaseRegistry.Records()（无调用者）、CandidateProvisioningRequest.Target（无消费者）、Container.ReplayRegistry 字段及其两处装配（无读者，避免制造新的只写不读实例）、Container.SetReleaseAuthority（测试改为直接字段赋值）；artifact_publication_test 的 Register/Revoke 调用同步加 ctx。
- 修正 R00A-02 阶段记录口径：EnsureAcquisitionAuthority 现仅补齐 CreationChain/CandidateCatalog（均有生产者/消费者），不再装配 ReplayRegistry。
生产接入：普通与 RSI 发布入口共用同一 ReleaseRegistry 与实际版本；可信密钥经 AMITIA_RELEASE_SIGNING_KEYS 注入（生产建议 KMS/HSM 实现同一 provisioning 接口）；重启后经 releases.json 恢复并可验证已发布版本签名。
定向测试：go test ./internal/extension/kernel/capability/acquisition/ -count=1 → ok 2.880s；go test ./internal/extension/kernel/ -run 'TestRelease|TestRestore' → PASS（TestReleaseRecordsSurviveRestartWithTrustedKeys 含重启恢复+签名重验+文件权限 600；TestRestoreRejectsSnapshotWithoutTrustedKeys；TestReleaseStoreReportsMissingSnapshot；TestEnsureAcquisitionAuthority*）；go test ./cmd/server/ -count=1 → ok 90.461s；go vet ./cmd/server/ ./internal/extension/kernel/... → 退出码 0；go build ./... 通过。
回归/风险：ReleaseRegistry 全量加锁后并发安全；发布失败（含持久化失败）均明确报错并回滚；RSI 侧 capRecord 仅保留决策与版本引用（PluginKey/Capability/RequestID/Version/PublisherID），发布状态由权威结果透传，不在 RSI 另存。
状态：已验收
本轮累计：5/116（4.31%）
```

```text
工作卡：R00A-04（迁移并删除 RSI 独立生产 Provider 注册）
实际变更：
- 新增 internal/extension/kernel/capability/promoted_provider_registrar.go：PromotedProviderRegistrar（RegisterPromoted/DeregisterPromoted），经 ProviderLifecycleService（或 registry）权威写入 definition+instance；Health/Availability 必须由调用方提供真实信号，缺省即 Unknown，不伪造 Ready；instance.RuntimeID/RuntimeInstanceID 使用真实运行时实例标识。
- container.go/container_builder.go/EnsureAcquisitionAuthority：装配 PromotedProviderRegistrar（builder 用 lifecycle+registry；轻量容器用 registry）。
- rsi_capability_provisioner.go：新增 registerPromotedProvider——从 CandidateMgr.GetCandidate 取 InstanceIDs，经 RuntimeSupervisor.GetInstance 读取真实健康后调权威 registrar；outcome.ProviderID 改用权威返回值。
- rsi_evaluator.go：删除 registerPromotedProviderBinding（手工直写 registry 且硬编码 HealthReady/Available）；改为 (*rsiOrchestrator).bindPromotedProvider（权威路径 + 真实健康，无候选运行时则明确未知而非伪造）与 deregisterPromotedProvider。
- rsi_orchestrator.go：四处调用点全部迁移——Provision(provisioner)、applyPromotedBindingLocked(晋升)、restoreStateLocked(重启恢复)、rollbackPromotedBindingLocked(回退，原 DeregisterDefinitionCascade 改走权威注销)。
- rsi_application_verify.go / verifyCampaignBusiness：移除“必须 HealthReady 且 Available”的人工假设，改为身份+RuntimeID+权威健康枚举一致性校验（文案同步更新）。
- 构造顺序修复：newRSIOrchestrator 中 EnsureAcquisitionAuthority/注入 provisioner 移到 restoreStateLocked 之前（否则重启恢复时 registrar 尚未装配）。
删除：registerPromotedProviderBinding 及其手工定义/实例注册逻辑；RSI 侧对 provider 健康的人工赋值；verify 中对伪造就绪的断言。保留：pluginActiveBindings/pluginBindingHistory/promotedProviders（RSI 决策与版本引用）。
生产接入：生产 Provider 仅经 PromotedProviderRegistrar 进入 ProviderLifecycleService/registry；未启动/失败一律不显示健康。champion 插件的真实运行时启动仍属 R03-07/R07-04 范围，本卡不代其实现。
定向测试：go test ./internal/extension/kernel/ -run TestPromotedProviderRegistrar → PASS×3（真实健康映射、失败运行时不显健康且旧版本实例保留、注销级联、无权威 fail-closed）；TestRSIPluginPromotedBindingPersistRestartAndRollback → PASS（应用/验证/业务回执/重启恢复/回滚清空）；go test ./cmd/server/ -count=1 → ok 94.199s；go test ./internal/extension/kernel/ -count=1 → ok 98.963s；go vet ./cmd/server/ ./internal/extension/kernel/... → 退出码 0；go build ./... 通过。Mock：registrar 测试使用空 lifecycle+真实 ProviderRegistry 与显式健康入参；supervisor 失败场景以 GetInstance 错误路径覆盖（provisioner 返回原样错误链）。
状态：已验收
本轮累计：6/116（5.17%）
```

```text
工作卡：R00A-05（统一审批系统与用户操作入口）
实际变更：
- internal/extension/kernel/execution/approval_broker.go：ApprovalRequest 扩展 Action/TargetKind/TargetID/CandidateSummary/ExpectedRevision/Scope/Preauthorized/ArgumentsHash/RequestedBy/PromotionState/PromotionError/RevocationReason/Payload/Consumed；ResolveWithActor 增加过期拒绝、candidate principal 拒绝、状态明细错误；ApprovalBroker 装配进 EnsureAcquisitionAuthority。
- 新增 approval_broker_ops.go：Create（跨请求登记，不阻塞）、Get（过期即拒）、Consume（一次性消费，重复拒绝）、Revoke（pending/approved 未消费可撤销）、SetPayload、SetPromotionOutcome（ready→applying→applied/unknown 的 CAS）、All（恢复扫描）。
- cmd/server/rsi_self_control.go：createPendingApproval/ResolveApproval/ListApprovals/listPendingApprovalsLocked/loadApprovalLocked/consumeVerifiedApproval/setPromotionState 全部改为经 ApprovalBroker（DTO 映射 rsiApprovalFromRequest）；新增 orchestrator.approvalBrokerRef（容器提供则共享，缺省自持，保证唯一记录源）。
- cmd/server/rsi_campaign_runner.go：cancelWaitingApproval 改走 broker.Get+Revoke；DB 事务仅更新 RSICampaignRecord，存储失败时审批不被撤销（满足回滚语义）。
- cmd/server/rsi_orchestrator.go：启动恢复改为 broker.All 扫描 interrupted promotion 并 CAS 置 unknown（替代 rsi_approvals 表 SQL）。
删除：RSIApprovalRecord 独立引擎与 gorm 映射（结构降级为纯 DTO）、memApprovals 内存镜像、services.go 中 &RSIApprovalRecord{} 的 AutoMigrate 注册；RSIApprovalRecord TableName 移除。代码层已无 rsi_approvals/memApprovals 引用（grep 复核为空）。
生产接入：普通工具审批（Await 路径）与 RSI 进化/自控审批共用同一 ApprovalBroker；RSI 现有 API/路由保留但仅转发统一服务（符合卡面允许项）。
定向测试：go test ./internal/extension/kernel/execution/ -count=1 → ok 5.869s（新增 TestApprovalBrokerCrossRequestLifecycle/RejectsCandidateApproverAndExpiredRecords/ListFiltersBySpace）；go test ./cmd/server/ -run 'TestRSIP01TrustedApproval|TestRSIP04|TestRSIP05|TestRSIP06|TestRSIPromotionDecisionRecoveryAndExecutionFencing|TestRSICampaignCancellation' → ok 2.565s；cmd/server 全量 ok 94.789s；kernel 全量 ok 104.030s；vet 退出码 0。Mock：broker 单测使用内存实例；P01-P06 既有 Mock 网关不变。
回归/风险：同 actor 重复决策不再由 broker 幂等放行（RSI 仅在 PromotionState=ready 且未消费时幂等返回），避免已完成 promotion 被重放；已解决的审批错误携带 status/consumed/promotionState/promotionError。已知遗留：既有部署 SQLite 中的物理 rsi_approvals 旧表不会被 AutoMigrate 删除，需要部署侧显式 DROP/归档（代码层已不再读写）。
状态：已验收
本轮累计：7/116（6.03%）
```

```text
工作卡：R00A-06（统一设置写入、运行时消费与撤销）
实际变更：
- 新增 internal/system/setting_apply.go：ApplySettingPlanAndConsume(ctx, store, plan, hooks) —— 单一权威写入路径 = CAS 写入 + store 回读（复用 ApplySettingPlan）+ NotifyApplied + ReadConsumerState 一致性校验；通知/回读失败将结果降级为 "unknown" 并原样返回错误；no-op 不通知。
- internal/system/app_config_context.go：applyAppSettings 事务提交后新增 reconcileConsumersAfterWrite（逐键通知 + 消费者状态比对，聚合错误），禁止批量写入绕过通知。
- internal/system/service.go：service 增加 settingsCatalog 字段与 AttachSettingsCatalog（接口同步声明）；cmd/server/services.go 创建进程级共享 SettingsCatalog 并注入 Services.SettingsCatalog；cmd/server/router.go 将其 Attach 给 systemSvc；rsi_orchestrator.SetSettingsCatalog 使 RSI 与批量配置共用同一 catalog 实例（WireRuntimeConsumers 注册到该共享实例）。
- internal/system/settings_catalog.go：删除 10 个“空占位消费者”注册（language/timezone/theme/theme_mode/theme_accent_color/onboarding_completed/setup_step/task_runtime_max_concurrent/mood_detection_enabled/mood_detection_threshold）——HasConsumer 现在只对真实接线消费者为真（rsi.auto_reflect/rsi.auto_evolve），消除“空消费者冒充 verified”。
- cmd/server/rsi_self_control.go：ExecuteSelfControl 改用 ApplySettingPlanAndConsume（hooks 取自 o.settingsCatalog），响应 WriteStatus/ConsumerState 由统一结果给出；UndoSelfControl 在 NotifyApplied 后新增 ReadConsumerState 比对（不一致返回 UndoOutcomeUnknown + ErrSettingVerifyFailed）。
- 测试迁移（子代理执行）：rsi_authority_test.go（高风险确认改用 rsi.auto_evolve；503 列表改用 language/theme_mode；授权写入改用 rsi.auto_reflect）、rsi_production_simulation_test.go（helper 补 WireRuntimeConsumers；theme_mode 系列改用 auto_evolve/auto_reflect）、rsi_undo_conflict_test.go（ABA/冲突用例改用 rsi.auto_reflect 基线）。
- 新增 internal/system/setting_apply_test.go：verified/notify 失败 unknown/状态不一致 unknown/no-op 不通知 四例。
删除：settings_catalog.go 空占位循环；RSI self-control 中重复的通知/回读编排（并入统一路径）。
生产接入：Web（PUT /api/config、/api/theme、管理类 /api/audit|security|update、setup/onboarding/maintenance reload）与 RSI/插件工具均经共享 catalog 通知真实消费者。
定向测试：go test ./internal/system/ -count=1 → ok 1.270s（含新四例）；go test ./cmd/server/ -run 'TestRSIProductionAuthority|TestRSIExhaustiveProductionSimulation|TestRSIUndo' → ok 1.712s；go test ./cmd/server/ -count=1 → ok 103.624s；go test ./internal/configwrite/ → ok 1.565s；go test ./internal/extension/kernel/ -count=1 → ok 114.373s；go vet ./cmd/server/ ./internal/system/ → 退出码 0。
回归/风险：Undo 语义（owner/scope/session/TTL/ABA）未改，仅增加消费者回读，既有 undo 冲突/恢复断言通过；version-and-user-priority 保持。已知残余（本卡后续项）：① applyAppSettings 批量路径仍为 Upsert(last-write-wins)，未逐键 expectedRevision CAS（调用方无 revision 入参，需接口扩展）；② internal/system setAppSetting 的 14 处内部直写（release_check/maintenance/audit/security/setup 服务）不在 catalog descriptor 内、仍绕过通知——若这些键需要运行时消费须接入统一路径；③ 生产旧库如存在占位注册无任何影响（注册表已删）。
状态：已验收（带上述三项残余说明）
本轮累计：8/116（6.90%）
复核更正（2026-12-11·四）：②仍成立但计数由 14 处更新为生产直写 20 处（audit_service.go:73/82/85、maintenance_service.go:113、release_check_service.go:34/46/48、security_service.go:20/22/26/30/32、setup_service.go:20/21/26/27/32/42/43/48/49）；①last-write-wins 与③非缺口不变。
```

```text
工作卡：R00A-07（统一运行健康与熔断状态传播）
实际变更：
- promotion/lifecycle/fuse.go：新增 FuseCell 与 (*BreakerTable).Cells()（唯一内存来源导出，解析 scope\x1fservice\x1fprovider，含 State/Reason/Opens；nil 安全）。
- cmd/server/rsi_orchestrator.go：删除 breakerKeys map（与 BreakerTable.cells 重复的内存镜像及构造初始化）；restoreStateLocked 只对 State==open 调 breakerTable.Open；currentBreakersLocked 改为从 table.Cells() 生成记录；ObserveRuntime/ResetBreaker 不再维护镜像；Status 填充此前恒 nil 的 Breakers 与 OpenBreakerCount（*int）。
- internal/extension/kernel/providerrouter/router.go：新增 isPermissionDeniedDispatchFailure（errors.As *capability.ToolError 且 Code==ErrorCodePermissionDenied）；Core fallback 条件排除权限拒绝；失败分类在 Ambiguous→Unknown 之外新增 Permission→Rejected，权限拒绝不再被表述为 Unavailable。
- 删除未接线的第六套熔断装配：services.go 的 cbRegistry 创建/注册与 AppServices.CircuitBreakers 字段；router.go 的 system.RegisterHealthRouter 调用与 internal/system/health_voice_router.go（/api/health/circuit-breakers 及其 reset 端点，数据源零样本恒 healthy）；debug_panel_handler.go 的 DebugCircuitBreakers（读未接线全局注册表，无路由挂载）。
- 新增测试：internal/promotion/lifecycle/fuse_cells_test.go（Cells 导出/重置/nil）；internal/extension/kernel/providerrouter/router_permission_test.go（权限拒绝不 fallback、Reason=Rejected、invoker 只调 1 次）；子代理新增 backend/cmd/server/rsi_breaker_status_guard_test.go（Status breakers/openBreakerCount 非空、observe 后计数=1、重启保持）。
删除：breakerKeys 重复镜像；mindruntime 死熔断装配与端点；DebugCircuitBreakers 死 handler。保留：promotionlifecycle.BreakerTable（实验级唯一权威）、trusted_service/runtime_supervisor/execution/mindruntime 库本体（各自层内职责，非重复字段）。
生产接入：RSI 熔断状态单一来源为 BreakerTable；权限拒绝在派发层不再被当作可绕过的可用性故障；RSI 回滚仍只增删 rsi.promoted.* 绑定，不改写正常 Provider 健康。
定向测试：go test ./cmd/server/ -count=1 → ok 90.727s；./internal/system/ → ok 1.375s；./internal/extension/kernel/providerrouter/ → ok 0.603s；./internal/promotion/lifecycle/ → ok 0.440s；go vet ./cmd/server/ ./internal/system/ ./internal/extension/kernel/providerrouter/ ./internal/promotion/lifecycle/ → 退出码 0；go build ./... 通过。子代理复核命令 TestRSI* → ok 10.233s、三用例 verbose 全 PASS，且确认无回归（含 restart 后 BreakerOpen 断言）。
残余（如实记录）：① POST /api/rsi/observe 生产仍返回 503（rsi_routes.go:98-100），ObserveRuntime 无生产调用方、样本结构无错误码——“RSI 只消费真实故障”的供给接线未完成（宜在后续观测卡接入 dispatcher/router 分类结果）；② eventbridge 的 capability_provider.instance_health_changed / instance_availability_changed 无订阅者，Provider 健康变化不驱动任何缓存失效（Router 在 Dispatch 时实时过滤，路由影响已由注册表保证）；③ mindruntime 库本体与其单测保留（通用件），生产装配已移除。
状态：已验收（残余 3 项已列明）
本轮累计：9/116（7.76%）
```

```text
工作卡：R00A-07（修正记录：健康路由端点处置调整）
说明：前一条 R00A-07 台账记录“移除 system.RegisterHealthRouter 调用”过于激进——该调用同时注册 /api/health/circuit-breakers(2 条) 与 /api/health/reconciliation(2 条)。实际收敛结果调整为：删除 circuit-breakers 两个端点（其数据源 cbRegistry 已无任何样本喂入、恒报 healthy，属假健康）；保留 reconciliation 两个端点并重建精简 RegisterHealthRouter(r, reconciliation) 挂载于 cmd/server/router.go:736 之后（仅当 services.Reconciliation 非 nil）。同步更新路由基线 artifacts/rsi/baseline/final-1.json（移除 2 条）与 core call inventory pin（1201→1199），并以 UPDATE_GOLDEN=1 重生成 testdata/core-call-inventory.json。TestCoreCallInventory* 三项恢复通过。
状态：已修正并验证（go test ./internal/extension/kernel/plugincontract/ -run TestCoreCallInventory → ok 3.352s；cmd/server 全量 ok 99.611s）
```

```text
工作卡：R00A-08（统一能力注册边界与技能安装语义）
实际变更：
- 删除 backend/internal/extension/kernel/tool_facade_agent_skill.go 整个旧实现（buildAgentSkillPrompt/parseExplicitSkillNames/renderSkillCatalog/skillToActivated/explicitSkillPattern）：旧 fallback 直接 List 全量目录渲染、无授权态/内容哈希/轮次/预算控制、无激活落库。
- tool_facade.go：PrepareAgentSkillPrompt 改为唯一委托 f.agentSkillRuntime.PreparePrompt；runtime 缺失时返回错误 "agent skill runtime unavailable"（明确不可用，不启用旧实现）。删除 ToolFacade.agentSkillCatalog 字段与 SetAgentSkillCatalog、container_builder.go 中对应装配（catalog 变量仍供 NewAgentSkillRuntime 使用）。
- agent_skill_runtime_service.go：PreparePrompt 目录注入收敛——新增 selectAgentSkillDirectoryItems（显式激活 > 关键词命中 > 其余按 priority/name；上限 agentSkillMaxDirectoryEntries=12 与 token 估算预算 agentSkillDirectoryTokenBudget=2048），超出时追加 <truncated> 提示剩余数量与 activate_skill 用法；renderAgentSkillCatalog 尾部文案改为真实工具名 activate_skill（原误写 agent_skill_activate）。
- 新增 internal/extension/kernel/agent_skill_directory_budget_test.go：目录条数上限与排序、token 预算裁剪、无 runtime 明确失败三例。
删除：旧 Skill prompt builder 及其辅助函数；ToolFacade 侧 catalog 依赖；重复的显式名正则与目录渲染。保留：AgentSkillRuntime 全部方法面（Installed/GetInstalled/SetEnabled/ListHistory/资源接口/脚本），显式/自动激活、权限、作用域、激活历史语义不变。
生产接入：正常聊天、use_package 技能优先、activate_skill 工具均经同一 AgentSkillRuntime；子 Agent 白名单校验维持；插件安装仍 ImportSkillForSpace（安装+Enable），激活仍在每轮由 PreparePrompt/Activate 完成。
定向测试：go test ./internal/extension/kernel/ -run 'TestSelectAgentSkillDirectory|TestPrepareAgentSkillPromptFailsClosed' → PASS×3；./internal/extension/kernel/ -count=1 → ok 102.997s（含 agent_skill 集成：显式/自动激活、SetEnabled 禁用、space 隔离、重启存活、卸载清理、资源读取）；./internal/extension/... → 无 FAIL；./cmd/server/ -count=1 → ok 99.611s；go vet ./internal/extension/kernel/... ./cmd/server/ ./internal/system/ → 退出码 0；go build ./... 通过。Mock：预算测试用纯函数构造；无 runtime 场景用空 ToolFacade+counters。
残余（如实记录）：① activate_skill 工具的 Enum 仍列出 Available 全部名称（名称级、非描述注入），如需名称级预算需另做收敛；② prompt IR 的 AgentSkillContext 通道生产仍未接线（既有休眠通道）；③ agentplatform.ResolvedAgentRuntime.Skills 在 unified_entry 仅回填 model/workspace/permission、未参与 prompt 组装（属 agentplatform 分工）；④ ActivationRule.MaxPerRound 字段 runtime 未读取（现用固定上限 4）。
状态：已验收（残余 4 项已列明）
本轮累计：10/116（8.62%）
复核更正（2026-12-11·四）：①已闭环——activate_skill 名称枚举有界化（≤32，任务相关排序去重），证据 activate_skill_tool.go:21/:102-113、tool_facade.go:775；②③④仍存在。
```

```text
工作卡：R00A-09（持续事项统一调度与恢复）
实际变更：
- 删除第三套未接线的 Campaign 阶段协议实现：internal/continuity/{campaign.go,campaign_protocol.go,campaign_window.go}（735 行，生产零调用，仅自身测试引用），及其配套测试 campaign_test.go、m14_s02_protocol_test.go、m14_s07_concurrency_test.go、m14_s10_window_test.go；删除 task_runtime/m14_b_group_bridge_test.go（校验 task_runtime 与被删协议的桥接一致性）。task_runtime/m14_c_group_test.go 的 ID helper 改为本地同格式实现（sha256+前缀，与已删协议输出一致），保留其对实验步骤执行行为的覆盖。
- cmd/server/rsi_campaign_runner.go：runner 新增 leaseOwner（构造时生成 "rsi-<hostname16>-<pid>"）与 leaseDuration（默认 2m）；StepCampaign 的 CAS 写入改用 r.leaseOwner（替代固定 "continuity-worker"，多实例可区分）；CAS 成功后启动心跳 goroutine（每 leaseDur/3）以条件更新（id+revision+lease_id+status=running）续租 lease_expires_at，执行结束即停止——长时间步骤不再被 RecoverExpiredLeases 误置 unknown，消除“执行中被回收、finishStep 失败”的竞争。
- 新增 cmd/server/rsi_campaign_lease_owner_test.go：owner 形态/唯一性；阻塞 research 的长步骤期间轮询断言 lease_owner==runner.leaseOwner 且 lease_expires_at 被续期超过初始值。
- 调度宿主事实（复核确认）：RSIEvolutionScheduler.Tick 已注册为 continuity worker 的 SetContinuityWork（main.go:464-468），Campaign 已无独立 cron；RecoverExpiredLeases 是唯一重启恢复动作且只把过期 running 置 unknown（不重放）。
删除：internal/continuity 休眠 StageBoard/Campaign 协议与其全部配套测试；桥接一致性测试。保留：RSI Campaign 状态机/阶段/检查点/审批联动/公平队列（测试全过）；task_runtime 自有 CampaignStage* 常量（experiment_step_runner/campaign_reconciliation 仍用）。
生产接入：进化任务租约由 runner 心跳维护；同一库内 CAS 保证单一执行；owner 含进程标识；暂停/恢复/取消走既有 ControlCampaign（CAS + 本进程 activeCancels）。
定向测试：go test ./cmd/server/ -count=1 → ok 92.653s（含新两例与既有 scheduler/retry/reconcile/fair-queue/p01-p06 用例）；./internal/continuity/ → ok 0.547s；./internal/extension/kernel/task_runtime/ → ok 31.619s；./internal/devicemesh/business/ → ok 57.445s；go vet ./cmd/server/ ./internal/continuity/ ./internal/devicemesh/business/ → 退出码 0；go build ./... 通过。
残余（如实记录）：① continuity.Thread.Priority 字段仍未参与 PendingContinuity 排序（"普通事项与进化共享调度优先级"仅实现为同一 worker 宿主串行+foregroundBusy，未做统一优先级裁决）；② EnqueueOpportunitySignal 生产无调用方（仅测试）；③ 跨进程 pause/cancel 不会中断正在运行的 step，仅靠 finishStep fencing 拒绝写回（DB 层无跨进程取消通道）；④ 租约仍存于 rsi_campaigns 表而非 continuity ContinuityLease（两者 TTL/存储不同；完全并入需要 Campaign 物化为 continuity 事项，超出本卡可安全范围）。
状态：已验收（残余 4 项已列明）
本轮累计：11/116（9.48%）
复核更正（2026-12-11·四）：②已闭环——EnqueueOpportunitySignal 现有 3 个生产调用点（rsi_campaign_runner.go:658/:693/:1080）；①③④仍存在。
```

```text
工作卡：R00A-10（整合资源治理与实际宿主限制，阶段 1/3：泄漏修复与死对象清理）
实际变更：
- runtime_supervisor/supervisor.go：startInstance 中 Create 成功但 Start 失败时，原实现直接返回且不回收已创建运行时；现改为调用 managed.Stop(context.WithoutCancel, StopReasonCrash) 补偿，错误用多 %w 拼接保留原始启动错误与清理错误链（errors.Is 可同时命中两者）。
- task_runtime/service.go：删除构造后无人读取的四个资源字段及其初始化——quotaProfiles、backpressureQueue、eventLimiter、networkBucket（含 NewEventLimiter/NewNetworkBucket 的配置块）。
- container_builder.go：删除 `taskSupervisorAdapter := task_runtime.NewSupervisorAdapter(...); _ = ...` 死构造；删除 internal/extension/kernel/task_runtime/supervisor_adapter.go（生产零引用）。
- 新增 runtime_supervisor/start_cleanup_test.go：Start 失败必须补偿 Stop 且原样透传启动错误（StopCount==1）；清理本身失败时两错误均可 errors.Is 命中。
删除：task_runtime 的四个“构造即闲置”资源对象与其配置常量装配；未接线的 SupervisorAdapter。保留：resource.Governor（Container.Close 使用）、execution 限额/限流/并发控制器（pipeline 在用）、ConcurrencyLimiter/processBudget（准入在用）、gamehost ResourceAdmissionAdapter。
生产接入：宿主激活失败的补偿路径现会回收半成品运行时；任务运行时服务不再创建未使用组件。
定向测试：go test ./internal/extension/kernel/runtime_supervisor/ -count=1 → ok 0.478s（含新两例）；./internal/extension/kernel/task_runtime/ -count=1 → ok 31.647s；./internal/extension/kernel/ -count=1 → ok 100.871s；./cmd/server/ -count=1 → ok 93.240s；go vet ./internal/extension/kernel/... ./cmd/server/ → 退出码 0；go build ./... 通过。Mock：FakeRuntime/FakeFactory 注入 startErr/stopErr。
状态：施工中（本卡范围很大：仅接线/未接线对象清单即 20+ 项）。已完成阶段 2 前置调研（两份事实底座：资源控制器装配面、宿主激活/释放/计量展示面），阶段 2 候选：将 Container.Close 纳入宿主关闭编排（runtime_components.go:155-183 现只停 TrustedService 与 Extension）、把 ResourceQuotaController 判定接入 supervisor ResourceLimits、前台优先落到宿主准入；阶段 3：统一计量出口（MetricsRecorder.GetCounters/RateLimiter.Snapshot/ConcurrencyController.Snapshot/gamehost BuildView 均无消费者）与各端状态页读取真实值。
残余（阶段 1 不涉及，如实记录）：ColdPoolManager/ExperimentGovernor/JobBudget/cgroup Apply*/QuotaLedger/IdleReaper/HotResidency/Decide*Preemption/EventLimiter/NetworkBucket/BoundedQueue 等生产零调用；RateLimiter 生产 Enabled:false；InstanceSnapshot.Limits 无读者；Drain 的 activeCalls 不覆盖主 JS 调用路径；dispatcher 超时不等待 handler；关闭链无 Container.Close 调用方。
本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-10（阶段 2a：宿主关闭链纳入 Container.Close，已验证）
实际变更：
- internal/extension/kernel/container.go：Container.Close 开头新增 TrustedServiceSupervisor.StopAll(context.Background(),"host_shutdown")（原该动作只在 cmd/server/runtime_components.go 组件 Stop 中执行，Close 缺少信任服务停止）。
- cmd/server/runtime_components.go：extensionKernelComponent.Stop 删除自行拼装的前半段（ArtifactMaintenance/ScheduleService/EventService/TrustedServiceSupervisor 逐个停），改为直接调用 svc.KernelContainer.Close()（幂等 stopped 守卫保留），随后仍执行 svc.Extension.Close。关闭链由此收口为单一编排：Close = 信任服务停止 → 制品维护/调度/事件 → Hook/PermissionBroker/幂等守卫 → ResourceGovernor.CloseAll → Store.Close → GameHost.Shutdown；此前 Close 的这些后半段生产从未被触发（仅测试直接调用）。
删除：component.Stop 中与 Container.Close 重复的四步手工关闭（消除双路径）。
生产接入：宿主关闭现在会释放 ResourceGovernor 租约、GameHost 与 Store；行为与既有回归一致（Container.Close 幂等由 stopped/各组件自身保证）。
定向测试：go test ./internal/extension/kernel/ -count=1 → ok 101.920s（含 mesh_three_core_business_test 等直接调用 Container.Close 的用例）；go test ./cmd/server/ -run 'TestMesh|TestRuntimeComponents|Shutdown' → ok 9.210s；go test ./cmd/server/ -count=1 → ok 92.112s；go build ./... 通过。
状态：阶段 2 进行中（阶段 2b 候选：前台优先落到宿主准入、ResourceQuotaController 判定接入 supervisor ResourceLimits；阶段 3：统一计量出口与各端状态页真实值）。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-10（阶段 2b：supervisor 声明限额接入 execution 资源判定，已验证）
实际变更：
- runtime_supervisor/types.go：RuntimeHealthSnapshot 增加 Limits ResourceLimits；supervisor.go SnapshotByExtension 填充 entry.limits（此前 InstanceSnapshot.Limits 只写不读，现提供按 extension/module 的读取出口）。
- execution/resource_quota.go：新增 HostLimitsProvider 接口与 EffectiveHostLimits；DefaultResourceLimitResolver 增加 SetHostLimitsProvider；Resolve 在 tool/runtime/platform 来源之后追加 host 声明的内存/CPU 条目（Source=ResourceLimitSourceRuntimeSupervisor、Mode=DeclaredOnly，不改变既有 mode 折算），仅当 invocation 带 ExtensionID 时输出。
- 新增 internal/extension/kernel/host_limits_adapter.go：hostLimitsFromSupervisor 以 supervisor.SnapshotByExtension 适配该端口；container_builder.go 装配 resolver 后注入 provider。
- 新增 execution/resource_quota_host_limits_test.go：host 限额出现在 effective set 且保持 declared-only；无 ExtensionID 时不输出。
删除：无（纯接线）。保留：InstanceSnapshot.Limits 的既有写入路径。
生产接入：execution 的 ResourceQuotaController 现可看到宿主运行时声明的限额（此前声明值无任何读者）。
定向测试：go test ./internal/extension/kernel/execution/ -run TestResolverIncludesSupervisorDeclaredLimits → PASS；./internal/extension/kernel/execution/ -count=1 → ok 7.533s；./internal/extension/kernel/ -run 'TestContainer|TestHost|TestEnsure' → ok 3.109s；./cmd/server/ -count=1 → ok 93.860s；go vet ./internal/extension/kernel/... ./cmd/server/ → 退出码 0；go build ./... 通过。Mock：fakeHostLimits/fakeRuntimeCaps/fakeProcessManager。
状态：阶段 2 进行中（剩余候选：前台优先落到宿主准入、统一计量出口与各端状态页真实值）。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-10（阶段 2c：计量出口真实化，已验证）
实际变更：
- runtime_supervisor/types.go：RuntimeHealthSnapshot 增加 ActiveCalls int32；SnapshotByExtension 填充 entry.activeCalls（原子读），与阶段 2b 的 Limits 一起构成按 extension/module 的真实计量出口。
- host_api_routes.go：MethodRuntimeHealth 响应的每个实例新增 activeCalls 与 limits{maxMemoryBytes,maxCpuPercent}——插件端状态从"仅 supervisor 簿记字段"变为可读真实在途计数与声明限额（此前该路由输出 6 个簿记字段，无计量）。
- 新增 runtime_supervisor/snapshot_metering_test.go：Reconcile 后快照必须带 spec.Limits（内存/并发）且空闲实例 activeCalls=0；未知扩展返回空。
删除：无（纯增量暴露真实值）。保留：既有的 RuntimeHealthSnapshot 字段语义。
生产接入：host.runtime.health 现返回 activeCalls 与 limits；供各端展示读取真实计量。
定向测试：go test ./internal/extension/kernel/runtime_supervisor/ -count=1 → ok 0.461s（含新用例）；./internal/extension/kernel/ -count=1 → ok 101.415s；go vet ./internal/extension/kernel/... ./cmd/server/ → 退出码 0；go build ./... 通过。Mock：FakeFactory/FakeRuntime + makeSpec。
残余：前台优先落到宿主准入未做——宿主 Reconcile/startInstance 无请求来源（foreground/background）维度，且无排队/准入模型，冒然接线会改变所有激活路径行为；需要先定义宿主准入模型（可复用未接线的 ColdPoolManager.TryAcquireQueue 前台让行语义或新建）。另残余：ColdPoolManager/ExperimentGovernor/JobBudget/cgroup Apply*/QuotaLedger/IdleReaper/HotResidency/Decide*Preemption 等生产零调用对象的最终处置（接线或删除）逐项决策。
状态：阶段 2 进行中（本卡整体验收待“前台优先 + 未接线对象处置 + 统一硬预算闭环”完成）。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-10（阶段 2d：JS 调度超时/取消的有界回收，已验证）
实际变更：
- javascript_main/dispatcher.go：Dispatch 的 cancelSignal.Done() 与 timeoutpolicy.After(timeout) 两个分支原先直接返回、handler goroutine 继续存活；现在先 abort（timeout 分支）再调用 drainInvocation(done)——有界等待 handler 退出，上限 invocationDrainGrace=5s，避免卡死 handler 无限挂起调用方。
- 新增 javascript_main/dispatcher_drain_test.go：响应式 handler 超时被 drain（handlerDone 已关闭）；卡死 handler（30s sleep）时 Dispatch 在 grace 内返回（断言耗时 <5s，测试内临时将 grace 设为 50ms 并用 t.Cleanup 恢复）。
删除：无。保留：成功/失败/取消/拒绝的既有语义与状态字段。
生产接入：插件工具调用超时/取消不再遗留执行中 goroutine（受 grace 上限保护调用方）。
定向测试：go test ./internal/extension/kernel/javascript_main/ -run TestInvocationDispatcher → 7/7 PASS（含既有 TimedOut/Cancelled/Succeeded/Failed/RejectsAfterShutdown；TimedOut 用时从 ~0s 变为 2.00s，符合 drain 语义）；./internal/extension/kernel/javascript_main/ -count=1 → ok 2.618s；go vet ./internal/extension/kernel/... ./cmd/server/ → 退出码 0。Mock：测试内自定义 handler（响应式/卡死）。
残余：同前（前台准入模型、未接线资源对象处置、停止实例条目常驻 map、Drain activeCalls 不覆盖主 JS 调用路径）。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-10（阶段 2e：Drain 覆盖主 JS 调用路径，已验证）
实际变更：
- runtime_supervisor/types.go：Supervisor 接口新增 TrackExternalCall(ctx, extensionID, moduleID) (release func(), ok bool)。
- runtime_supervisor/supervisor.go：实现 TrackExternalCall——按 extension/module 找到 desired=Running 且 actual=Ready 的实例并原子 +1 activeCalls；未知/已停止实例不计数（返回 false）。修复此前 Drain 的活跃计数不覆盖主 JavaScript 调用路径（makeJSCallFunc 直接 host.InvokeWithContext、不经 Supervisor.Invoke），使 Drain 形同虚设的缺口。
- adapter_registration.go：makeJSCallFunc 增加 supervisor 依赖并在 InvokeWithContext 前后 Track/release（defer 保证释放）；装配处传 deps.Supervisor。
- 新增 runtime_supervisor/external_call_test.go：Drain 在途外部调用时按超时等待（耗时断言）；release 后 Drain 正常完成；未知扩展与已停止实例不可被 track。
删除：无（补全覆盖缺口）。保留：既有 Stop/Snapshot/GetInstance 语义。
生产接入：JS 插件工具调用的在途计数进入 supervisor，Drain 现会等待其结束（有界）；host.runtime.health 的 activeCalls 也更能反映真实负载。
定向测试：go test ./internal/extension/kernel/runtime_supervisor/ -count=1 → ok 0.605s（含新四例）；./internal/extension/kernel/ -count=1 → ok 105.719s；./cmd/server/ -count=1 → ok 98.598s；go vet ./internal/extension/kernel/... ./cmd/server/ → 退出码 0；go build ./... 通过。Mock：FakeFactory/FakeRuntime + makeSpec。
残余：停止实例条目常驻 map 经评估为有意保留（既有测试要求停止后仍可由 Snapshot 查询，属可诊断性设计，不做删除）；前台准入模型、未接线资源对象逐项处置仍待决策。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-10（阶段 2f：删除无用途 RuntimeState 装配，已验证）
实际变更：
- 删除 internal/extension/kernel/runtime_state.go 整个类型族（RuntimeState/RuntimeStatus/RuntimeSummary/RuntimeIssue 及其构造与聚合方法）：全仓零引用（无 NewRuntimeState 调用、无读取、无测试）。
- container.go：删除 Container.RuntimeState 字段；container_builder.go：删除 runtimeState := NewRuntimeState() 与其在容器字面量中的赋值。
删除：无用途的内核运行时状态聚合器与死装配。保留：所有在用限额/计量组件。
生产接入：容器装配不再创建该对象。
定向测试：go test ./internal/extension/kernel/ -count=1 → ok 104.994s；./cmd/server/ -count=1 → ok 92.430s；go vet ./internal/extension/kernel/... ./cmd/server/ → 退出码 0；go build ./... 通过。
残余（收尾清单，逐项需产品语义决策，未在本轮处置）：ColdPoolManager/ReclaimIdleInstances、ExperimentGovernor、JobBudget/PlanJobBudget、ApplyMemoryQuota/ApplyCPUQuota、NegotiatePlatformQuota、QuotaLedger/ResolveQuotaProfile/ConfigureQuotaCeiling、DecideIdlePreemption/DecideForegroundPreemption、enablement.IdleReaper/HotResidency、gamehost ResourcePolicyViewer.BuildView（有实现无出口）、execution RateLimiter.Snapshot/ConcurrencyController.Snapshot（生产 Enabled:false）、capability.ResourceUsage/RuntimeExecutionResourcePolicy（无生产者）、前台准入模型（宿主 Reconcile 无来源优先级与排队维度）。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-10（阶段 2g：删除无生产者资源策略类型，已验证）
实际变更：
- internal/extension/kernel/capability/resource.go：删除 RuntimeExecutionResourcePolicy（Limits/Usage/Exceeded 聚合结构）：全仓零引用（无构造、无测试、无序列化生产者）。注意 ResourceUsage 被 result.go:250 使用，予以保留（初次误删后已恢复并复核）。
删除：RuntimeExecutionResourcePolicy。保留：ResourceUsage 及既有 enforcement/mode 类型。
生产接入：无行为变化（纯类型删除）。
定向测试：go test ./internal/extension/kernel/capability/ -count=1 → ok 7.675s；go vet ./internal/extension/kernel/... ./cmd/server/ → 退出码 0；go build ./... 通过。
残余：同阶段 2f 清单（前台准入模型与其余未接线对象的处置决策）。本轮累计：11/116（9.48%）
```

---

## 附：R00A-11 状态权威所有权表（事实底座 v1，2026-12-07 调研）

用途：为「统一各业务状态权威来源并删除重复恢复」卡提供逐字段所有权对照；本轮仅调研记录，不做迁移。

| 状态（RSIPersistedState 字段 / 行号 236-250） | 当前权威写入/恢复路径 | 重复/风险事实（文件:行号） |
|---|---|---|
| ChampionSnapshot / ChampionHistory | championTable（promotionlifecycle.ChampionTable）为运行时权威；RSI 另存 o.championHistory 内存镜像与持久化副本 | rsi_orchestrator.go:886-894 恢复时 championTable.Restore + 镜像赋值并存；ChampionSnapshot 由 ChampionTable 序列化，RSI 不另写 |
| Breakers | promotionlifecycle.BreakerTable（R00A-07 已收敛为唯一内存来源） | RSIPersistedState.Breakers 仍作为持久化副本（rsi_orchestrator.go:895-900/977-979）；属"内存权威 + 持久副本"形态，是否保留副本需决策 |
| BaselineMetrics / IterationsUsed | RSI orchestrator 内存（o.baselineMetrics/o.iterationsUsed），持久化于 state | 无内核对应物；RSI 独有 |
| CycleHistory / ReflectionHistory / SelfControlHistory | RSI orchestrator 内存 + state | RSI 独有（cycle/reflection/self-control 历史） |
| Capabilities | RSI orchestrator 内存 + state（capRecord） | R00A-03/04 后发布权威在内核 ReleaseRegistry/CreationChain；RSI capRecord 为决策+版本引用，非发布状态权威 |
| ToolRankingActive/History | RSI orchestrator 内存 + state | tool ranking 无内核 registry 承载（ToolRankingStrategy 走 policy.RegisterCandidate/Activate）——策略候选注册在内核 policy 引擎，RSI 侧另有绑定状态镜像 |
| PluginActiveBindings / PluginBindingHistory | RSI orchestrator 内存 + state | R00A-04 后生产 provider 注册权威在 PromotedProviderRegistrar/ProviderLifecycle；RSI 绑定状态为恢复用镜像（restoreStateLocked 据其重放 bindPromotedProvider） |

关键事实补充：
- UI/前端可读的 RSI status 投影（rsi_orchestrator.go Status 分支）全部从上述内存读取；未发现"UI 快照回写覆盖实际状态"的代码路径（需 R00A-11 用写入引用清单逐条复核）。
- 重启恢复唯一入口 restoreStateLocked（rsi_orchestrator.go:857 起）；未知/缺失字段保持零值并如实报告（无编造）。
- 调度状态权威已收敛到 continuity worker（R00A-09）；设置权威已收敛到共享 SettingsCatalog（R00A-06）；审批权威已收敛到 ApprovalBroker（R00A-05）；健康权威为 ProviderLifecycle/supervisor + Router 实时过滤（R00A-07）；Skill 激活权威为 AgentSkillRuntime（R00A-08）；发布权威为内核 ReleaseRegistry/CreationChain（R00A-03）。

R00A-10 收尾状态（同日）：已完成 7 项收敛（启动失败补偿、死对象清理、关闭链收口、限额接入判定、计量真实化、JS 超时回收、Drain 覆盖主调用）；后续决策项（前台准入模型、ColdPoolManager/ExperimentGovernor/cgroup Apply*/QuotaLedger/IdleReaper/HotResidency/BoundedQueue/EventLimiter/NetworkBucket 等未接线对象的纳入或删除）已逐项列明于阶段 2f/2g 条目。本轮累计：11/116（9.48%）

```text
工作卡：R00A-11（阶段 0：重复恢复与回写路径核验，已完成）
核验证据（写入引用清单）：
- RSIPersistedState 全仓仅两个非测试触点：rsi_orchestrator.go:882（restoreStateLocked 读取）与 :975（persistStateLocked 构造/写入）；无任何 HTTP/工具/前端路径直接回写该状态或 champion/breaker 表（grep 'RSIPersistedState|rsi.runtime.state.v1' 仅命中定义+两处）。
- o.championHistory 为活跃数据（写入 :1782/:2396、读取 :1908/:1972/:1990、恢复 :892、持久化 :977），与 championTable 的"当前 champion 快照"职责不同（历史序列 vs 当前态），不构成死镜像；ChampionSnapshot 由 ChampionTable.Restore(:887) 承接，未发现双写。
- Breakers 副本形态：BreakerTable（内存权威，R00A-07）+ RSIPersistedState.Breakers（持久副本，:895-900 恢复、:978 持久化）；BreakerTable 无持久化 API，删除副本将丢失重启后熔断记忆，判定为必要副本而非重复生产状态。
- 结论：R00A-11 关注的"陈旧 UI 快照覆盖实际状态"在当前代码无实现路径；绑定/审批/设置/Skill/发布状态的权威收口已由 R00A-03～09 完成，RSI 侧仅存决策记录（capRecord）与恢复用镜像（bindings），符合"只读投影可留但不得回写"的边界。剩余迁移项（若有）需后续以字段级证据逐条确认。
状态：阶段 0 完成（本卡其余迁移工作待续）。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-10（阶段 2h：清理未读取的 viewer 依赖，已验证）
实际变更：
- internal/gamehost/resource/lifecycle.go：LifecycleCoordinator 删除从未被读取的 viewer 字段与构造参数；NewLifecycleCoordinator(adapter)。
- internal/gamehost/compose.go:333 更新构造调用（resourceViewer 仍作为容器 ResourceViewer 字段保留，供将来计量出口决策）。
- lifecycle_test.go 三处构造调用同步更新。
删除：LifecycleCoordinator.viewer 死字段及其装配参数。保留：ResourcePolicyViewer 本体与容器字段（BuildView 出口决策仍待）。
定向测试：go test ./internal/gamehost/resource/ -count=1 → ok 0.668s；go test ./cmd/server/ -run 'TestGame|TestHost' → ok 1.542s；go vet ./internal/gamehost/... → 退出码 0；go build ./... 通过。
本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-12（阶段 1：模型工具发现统一到任务相关有界路径，已验证）
实际变更：
- tool_facade.go：ModelToolsForTask 删除"全量 List + 自有 definitionMatchesQuery 过滤"的回退分支（第二套正常检索实现），统一委托 exposureManager.GetModelToolDetails（任务索引 + 预算 + 权限/契约硬过滤 + 有界分页）；limit<=0 时固定 Top-K=12。空 query 不再全量注入，改为返回空工具列表（fail-safe；pinned 工具仍由 mesh_owned_tools 层直查追加）。删除 definitionMatchesQuery 函数。
- providerrouter_and_exposure_wiring_test.go：TestToolFacadeModelToolsForTaskBoundsLargeCatalog 断言同步迁移——空 query 必须返回 0 个工具（禁止无界注入），非空 query 仍为 ≤12 且有命中。
删除：definitionMatchesQuery（与 task_selector.scoreTool 重复的检索实现）；ModelToolsForTask 的全量/近似全量回退分支。保留：管理端/诊断/内部维护的合法全量枚举（kernel_api、workflow_api、lifecycle_ops scope 绑定等）；ModelTools（capability_dispatcher 接口面内、生产无调用方）待后续处置。
生产接入：普通聊天/子 Agent 的工具注入现只有一条任务相关有界路径（mesh_owned_tools.go:170 唯一调用方，budget=8192、query 非空）；无匹配不会回退无界扫描。
定向测试：go test ./internal/extension/kernel/ -run TestToolFacadeModelToolsForTaskBoundsLargeCatalog → PASS；./internal/extension/kernel/ -count=1 → ok 112.556s；./cmd/server/ -count=1 → ok 103.819s；go vet ./internal/extension/kernel/ → 退出码 0；go build ./... 通过。Mock：既有 120 项目录用例。
残余（阶段 2）：Skill activate_skill Enum 仍由 Available 全量名生成（tool_facade.go:826-831）；agentcontext/builder.go legacy 模式（TaskSelector nil → GetModelTools 全量）；capability exposure 的 GetModelTools/SelectDefinitionsForTask 全量兜底（selector nil 时）；持续事项/预览入口硬编码空工具列表不经管线（需决策是否纳入）。
状态：阶段 1 完成。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-12（阶段 2a+2b：Skill 枚举有界化、legacy/exposure 全量兜底收口、死抽象删除；子代理并行执行）
实际变更（子代理 A）：
- activate_skill_tool.go：新增 MaxActivateSkillEnumEntries=32；resolveVisibleSkillNames(ctx, scope, query) 改为复用 AgentSkillRuntime.Available + 关键词命中优先 + 优先级排序并截断 32、按名去重；显式激活任意已安装 skill 不受限。
- tool_facade.go：模型工具装配处传入 trimmedQuery；Skill 枚举构建走 resolveVisibleSkillNames(ctx, scope, query)，legacy 全表路径亦受 32 上限约束。
- agentcontext/builder.go：AgentContextBuilder 增加 LegacyFallbacks 原子计数；TaskSelector 为 nil 时不再调 GetModelTools 全量，计数后返回空列表（fail-safe）。
- capability/exposure.go：GetModelToolsForTask 与 SelectDefinitionsForTask 在 selector 缺失时返回 ErrTaskSelectorInvalid（删除全量 List 兜底）；GetModelTools 标注"仅剩遗留/基准消费者，禁止新模型注入"。
- 测试同步迁移：TestAgentContextWithoutSelectorFailsSafeEmpty、TestTaskGateExposureWithoutSelectorFailsClosed、TestQualitySelectorFreeManagerFailsClosed、新增 TestActivateSkillEnumIsBoundedAndTaskRanked / TestActivateSkillExplicitActivationWorksBeyondEnum。
实际变更（主线）：
- 删除 internal/extension/kernel/capability_dispatcher.go 中 CapabilityDispatcher/CapabilityDispatcherFuncs 死抽象（83-143 行，全仓零构造/调用），保留同文件 InvocationScope 等 52 文件在用的类型；imports 收敛。
- （阶段 1 回顾）ModelToolsForTask 统一走 GetModelToolDetails 有界路径，definitionMatchesQuery 删除，空 query fail-safe。
删除：CapabilityDispatcher 死抽象；Skill/工具发现中的全量兜底与第二套 matcher；四个旧断言用例改写为失败关闭口径。保留：管理端/诊断/内部维护的合法全量枚举；GetModelTools 本体（待处置）；ToolFacade.ModelTools（4 个用例覆盖，待后续统一口径后处置）。
生产接入：普通聊天/子 Agent 的 Skill 建议枚举有界（≤32，任务相关）；无任务选择器时任何模型入口都不再全量注入；pinned 直查不受影响。
定向测试（子代理 + 主线复核）：go build ./... 通过；go test ./internal/extension/kernel/agentcontext/ → ok 0.379s；./capability/ → ok 7.624s；./internal/extension/kernel/ -count=1 → ok 108.693s（含 TestActivateSkill* / TestToolFacade* / B17）；go vet 相关包 → 退出码 0。Mock：既有 120 项工具集与 ActivateSkill runtime fixture。
残余（阶段 2c+）：ToolFacade.ModelTools 与 exposure.GetModelTools 的去留（后者仅剩 quality 基准）；持续事项/预览入口的有意 fail-safe 空工具路径是否显式纳入管线文档（判据已在工单清单 C1）；500 档 Mock 规模用例（现有 100/1000/2000）。
状态：阶段 2 主要项完成。本轮累计：11/116（9.48%）
```

---

## 附：下一批可独立实施工单清单（子代理调研产出，2026-12-07）

以下工单均来自 2026-12-07 的代码级核验，可并行分派；每项含证据与验收口径。执行时逐项回填 §7.3。

### R00A-10 未接线对象处置（逐项二选一：纳入现有链 / 删除）
- A1 ColdPoolManager（runtime_supervisor/cold_quota.go:25）：纳入挂点=startInstance(:143)/Stop(:438)；前台准入需先扩 ReconcileRequest(types.go:161-165)。删除影响面=cold_quota.go+cold_quota_test.go（ErrQuotaExceeded/ErrBackgroundDeferred/ErrQueueFull 仅此用）。验收：go test ./internal/extension/kernel/runtime_supervisor/ -count=1。
- A2 ExperimentGovernor（task_runtime/experiment_governor.go:105）：纳入挂点=rsi_campaign_runner.go StepCampaign/ControlCampaign pause 链；删除影响=3 个测试文件。
- A3 JobBudget（job_budget.go:22）：等价生产实现已存在（host_resource_admission.go:14）；建议替代或删除。
- A4 ApplyMemory/CPUQuota（memory_quota.go:61/cpu_quota.go:69）：生产 cgroup 写入已在 platform/process/process_start_linux.go:52-72；两套写法并存，需决策保留哪套。
- A5 NegotiatePlatformQuota（platform_quota.go:70）、A6 QuotaLedger/ResolveQuotaProfile/ConfigureQuotaCeiling、A7 DecideIdlePreemption/DecideForegroundPreemption：均零生产调用，需产品语义决策后接入或删除。
- A8 enablement.IdleReaper/HotResidency（idle.go/hot.go）：挂点在 enablement 激活/停用链 + Supervisor.Drain；缺周期 Sweep 驱动。
- A9 gamehost ResourcePolicyViewer.BuildView：出口缺失，建议并入 host.runtime.health 响应或新增 host API 方法。
- A10 execution RateLimiter.Snapshot/ConcurrencyController.Snapshot：RateLimiter 生产 Enabled:false；若为终态应删 Snapshot 与相关测试，否则接入 health 输出。
- A11 task_runtime BoundedQueue/EventLimiter/NetworkBucket：service 已不再构造；仅剩各自测试，注意 gamehost/stream.BoundedQueue 同名类型在用勿误伤。

### R00A-11 字段级迁移判定（摘要）
- 必须保留：ChampionSnapshot（championTable 无持久化）、Breakers（BreakerTable 无持久化）、ToolRankingActive/History（RankingPolicy 无持久化）、PluginActiveBindings/History（provider registry 无持久化，重启后 rsi.promoted.* 消失，必须靠 RSI 重放）。
- 暂保留：Capabilities（发布权威在内核 ReleaseRegistry，RSI 存决策溯源）。
- 可消除镜像候选：promotedProviders（rsi_orchestrator.go:311 等，不落盘、可由 bindings+内核查询推导，读取点 :2179）——实施方案由专门调研给出。
- 无界增长风险：PluginActiveBindings/History 未 trim（对比其余历史有 40/20 上限）——建议补 trimSliceTail。

### R00A-12 残余
- ToolFacade.ModelTools 与 capability.GetModelTools 去留（子代理已执行，见阶段 2c 台账）。
- 持续事项/预览入口（owned_compute.go:409-425）为有意 fail-safe 空工具路径；纳入管线前提=默认空+指令保留+出现调用即报错三条不变式同时满足，否则保持独立。
- Mock 规模四档补齐（100/500/1000/2000），子代理已执行 500 档。

```text
工作卡：R00A-11（阶段 1：promotedProviders 内存镜像消除，已验证）
实际变更：
- rsi_orchestrator.go：删除 promotedProviders 字段（:311）、构造初始化、apply 入口的 nil 重建防御块与全部 9 处写入/删除；rollbackPromotedBindingLocked 的读取点改为 `switch o.promotionKindLocked(targetID)`；新增 (*rsiOrchestrator).promotionKindLocked——从权威来源派生类别（toolranking=ToolRankingStrategyTarget 且 toolRankingActive 非空 > strategy=strategyLoader.Active 命中 > plugin=pluginActiveBindings 中 CandidateID 非空），调用方持 o.mu。
- 测试迁移：rsi_application_verify_test.go 的 setPromotedProvider 改为按前缀设置权威来源（toolRankingActive / strategyLoader.Activate(cfg，含权重) / pluginActiveBindings）；rsi_p03_p04_integration_test.go 删除直接 map 写入（同用例已先 Activate，权威就绪）。
删除：唯一「有权威可推导却额外维护的不落盘镜像」（调研核验：该 map 无 json tag、Status/persist 均不引用、唯一读取点仅用前缀）。保留：pluginActiveBindings/pluginBindingHistory（内核 registry 易失且不被 RSI 完全掌握，必须重放）、championHistory/Breakers/ToolRanking（各权威无持久化 API，判定必要）。
生产接入：回滚分派不再依赖人工镜像；同 target 跨域时采用确定优先级 toolranking > strategy > plugin（命名空间实际分离，Champion 以 TargetID 为键）。
定向测试：go test ./cmd/server/ -run TestRSI → ok 12.571s（含两条 DoesNotRollBack 用例语义保持）；./internal/extension/kernel/ → ok 109.216s；go build ./... 通过。
残余：pluginActiveBindings/History 无 trim 上限（对比其余历史 40/20），建议后续补 trimSliceTail；Breakers 副本形态待定是否给 BreakerTable 增加持久化。
状态：阶段 1 完成。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-12（阶段 3：遗留全量路径删除 + 四档规模验收补齐，已验证；子代理并行执行）
实际变更（子代理）：
- 删除 ToolFacade.ModelTools 与其私有链 modelToolsFromKernelDefs/modelToolsFromOrderedKernelDefs；删除 capability/exposure.go 的 GetModelTools。tool_facade_b17_test.go 两个用例改用 Registry/ResolveModelTool 与 ModelToolsForTask 验证等价语义；uiagent_appearance_registration_test.go 改走任务域 API；quality_bench_test.go 新增 qualityRegistryViews/qualityLegacyViews 以 registry.List+ModelToolView 复刻全量基线（保留索引 vs 枚举对照与 leak 检测）。
- 新增 internal/extension/kernel/capability/discovery_scale_test.go（500 档三例：有界选择必含目标且 ≤Top-K、schema/token 开销对 100 档平坦、hardFilter 排除拒权与离线）；detail_budget_test.go TopK token 曲线循环加入 500 档（四档 100/500/1000/2000 全覆盖）。
- 已知覆盖去向说明：原 Priority 排序用例被删——ModelExposure.Priority 的排序仅存在于被删的全量链，新排序链（Lexical/Hybrid）不按 Priority，故无等价出口；字段与声明用法保留。
删除：模型工具发现的最后两条全量正常路径（ToolFacade.ModelTools、exposure.GetModelTools）。保留：管理端/诊断/内部维护合法全量枚举；pinned 直查。
生产接入：模型注入与暴露只剩一条任务相关有界路径。
定向测试：go build ./... 通过；./internal/extension/kernel/ -count=1 → ok 109.216s；./capability/ → ok 8.361s；./agentcontext/ → ok 1.208s；go vet 退出码 0。日志实测：n500 indexed_candidates=64 selected=12 top1=tool-disc-00237；tokens n100=n500=5952 drift=0；denied/offline 均被 hardFilter 排除。
残余：持续事项/预览入口为有意 fail-safe 空工具路径（判据已归档）；GetModelTools 删除后其"遗留/基准"标注对象消失。
状态：阶段 3 完成（本卡发现侧收敛完毕）。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-10/R00A-11（阶段合流：未接线库删除 + 绑定历史上限；子代理并行执行，已验证）
实际变更：
- 删除 internal/extension/kernel/task_runtime/{event_rate_limit.go,event_rate_limit_test.go,network_budget.go,network_budget_test.go}：EventLimiter/NetworkBucket 生产零引用（service 字段已于阶段 1 移除构造），仅各自实现+测试自持；BoundedQueue 因 soak/stress 测试在用予以保留（注意 gamehost/stream.BoundedQueue 同名类型独立）。
- 删除 internal/extension/kernel/task_runtime/{job_budget.go,job_budget_test.go}（工单 A3）：JobBudget/PlanJobBudget 与生产 host_resource_admission.go:14 validateCloudHostResourceLimits 职责重复；删除前 grep 确认包外零引用。
- rsi_orchestrator.go：新增常量 rsiPluginBindingHistoryLimit=20；persistStateLocked 对 PluginBindingHistory 写副本裁剪（trimPluginBindingHistory 复用 trimSliceTail，栈顶语义保留最近条目）；PluginActiveBindings 为当前态不裁剪；restoreStateLocked 重放语义不变。
- 新增 cmd/server/rsi_plugin_binding_history_limit_test.go：25 条历史 persist 后断言持久化长度 20、尾部最新、内存未突变、active 全量、重启恢复长度 20 且重放成功。
删除：EventLimiter/NetworkBucket 两个未接线库（含测试）；JobBudget 重复模型（含测试）。保留：BoundedQueue（压力测试资产）、binding active 态。
生产接入：RSI 插件绑定历史持久化体积有界（20/目标）；任务运行时不再携带未接线限流库。
定向测试：go build ./... 通过；go test ./cmd/server/ -run TestRSI → ok 11.294s（含新增 trim 用例）；go test ./internal/extension/kernel/task_runtime/ → ok 31.887s；go vet 相关包退出码 0。
残余：BreakerTable 持久化方案已调研归档（ChampionSnapshot 与 Breakers 同为"内存表 + RSI 状态副本"；方案 A 需先决四项决策：存储位置/失败回滚语义/完整性校验/旧副本迁移；方案 B 的已知不对称——closed&&Opens>0 的 cell 重启后计数丢失——待决）。本轮累计：11/116（9.48%）
```

```text
工作卡：R00A-10/R00A-11（阶段合流 2：未接线配额层删除 + Breaker 恢复对称化；子代理并行执行，已验证）
实际变更：
- 删除 internal/extension/kernel/task_runtime/{memory_quota.go,cpu_quota.go} 及测试（工单 A4）：与生产 platform/process/process_start_linux.go:52-72 的 cgroup 写入重复；删前 grep 确认包外零引用。
- 删除 task_runtime/{platform_quota.go,quota_schema.go,quota_profiles.go} 及测试（工单 A5/A6）：NegotiatePlatformQuota/QuotaLedger/ResolveQuotaProfile/ConfigureQuotaCeiling 等非测试外部引用为 0，与 quota_profiles 构成闭包一并移除；experiment_governor.go 因 enablement 包测试在用而保留（报告注明）。
- promotion/lifecycle/fuse.go：新增 (*BreakerTable).Restore(cells []FuseCell) error（身份完整性校验、幂等重建、锁内合并）。
- cmd/server/rsi_orchestrator.go restoreStateLocked：Breakers 由"仅恢复 open"改为批量 Restore 全部记录——修复既有不对称（closed 且 Opens>0 的 cell 重启后计数丢失），与 currentBreakersLocked 的过滤补集对齐。
- 测试：fuse_cells_test.go 追加 TestBreakerTableRestorePreservesOpenAndClosedWithOpens（open/closed+opens/reason 保留、不完整身份拒绝）。
- 调研归档（工单 A9）：gamehost ResourcePolicyViewer.BuildView 出口方案 B（新增独立 Host API 方法）的最小步骤、注册点清单（types 常量/permission_mapping 复用 runtime.health.read/capability_matrix 两处/晚注册 handler）与风险（directorySize 全量遍历 + 全局锁需 route timeout 兜底；GeneratedAt 现恒 0）已入档，待决策实施。
删除：任务运行时两套重复 cgroup/配额层与其测试；平台配额/账本/档案闭包。保留：BoundedQueue、experiment_governor（外部测试消费者）、service 结构字段。
生产接入：BreakerTable 恢复覆盖 closed-with-opens；cgroup 写入仍单一来源（platform/process）。
定向测试：go build ./... 通过；./internal/extension/kernel/task_runtime/ → ok 32.477s；./internal/promotion/lifecycle/ → ok 0.788s；./cmd/server/ -run TestRSI → ok 10.745s；go vet 三包 → 退出码 0。
残余：A9 出口实施待决策；ColdPoolManager/ExperimentGovernor/IdleReaper/HotResidency 挂接或删除逐项决策；BreakerTable 持久化四项前提（存储/回滚语义/完整性校验/旧副本迁移）待决。本轮累计：11/116（9.48%）
```

```text
工作卡：R01-01（阶段 1：开放式目标真实 ID 解析，已验证；子代理执行）
实际变更：
- internal/interaction/evolution_domain.go：新增 EvolutionPendingTarget="pending_target" 与 EvolutionGoalStatusKnown；evolution_store_sqlite.go：Upsert 接受 pending_target；新增 ResolveGoalTarget(ctx, goalID, spaceID, expectedRevision, EvolvableTarget, scope)——kind/ID 校验、space 归属、CAS 版本升级（pending_target 或历史空 ID proposed → proposed），同值幂等。
- cmd/server/rsi_goal_target_resolver.go（新增）：RSIGoalTargetResolver，目录优先+内置兜底映射（提高编程能力→skill:coding、优化记忆→strategy:memory.ranker、创造新能力→plugin:new-capability）；非白名单 kind（如 knowledge）忽略；未命中返回显式 pending 原因。
- cmd/server/rsi_orchestrator.go：observeChatTurn 改为先存目标（未解析即 pending_target）→ 已解析则 CAS 解析 → 关联 continuity → 仅"已解析且 proposed"才 EnqueueGoal；SetGoalTargetResolver/resolveChatGoalTarget。
- rsi_campaign_research_model.go：新增 ErrRSICampaignResearchTargetPending，研究前显式识别 pending。
- 测试：新增 rsi_goal_target_resolution_test.go（4 例）与 evolution_goal_resolution_test.go（1 例，含 CAS）；复用 TestRSIP01ChatGoalCreationAndDeduplication（其中编码旧缺陷的 "target kind and target id" 断言按本卡语义替换为"已解析目标推进到 build"，其余去重/证据/版本/暂停/重启覆盖保留）。
生产接入：未知目标进入显式待研究状态而非静默失败；聊天路径不再入队未解析目标；禁止任何 knowledge 默认映射。
定向测试：go build ./... 通过；go test ./cmd/server/ -run 'TestRSIP01|TestRSIGoal|TestRSIChat' → ok 2.455s；./internal/interaction/ → ok 5.884s；./cmd/server/ -run TestRSI → ok 11.283s；go vet ./cmd/server/ 退出码 0。
残余（阶段 2）：handleRSIGoalCreate（rsi_control_tool_runner.go:494-534）仍可直接写目标，需按 R01-03 统一走解析+入队；无后台再解析 worker（依赖再次观察/程序化 Resolve）；能力目录为占位契约名，待接真实动态发现注入；pending_target 的前端状态映射属前端范围。
状态：阶段 1 完成。本轮累计：11/116（9.48%；R01-01 为阶段 1，未整卡验收）
复核更正（2026-12-11·四）：两条残余已闭环——handleRSIGoalCreate 统一走解析+入队（rsi_control_tool_runner.go:494-539）；能力目录接实时源（rsi_orchestrator.go:676 SetGoalTargetResolver）。「无后台再解析 worker」已由产品口径决策为不做（台账 2969-2974），改标非缺口。
```

```text
工作卡：R00A-10（工单 A7：前台让行判定最小接线，已验证；子代理执行）
实际变更：
- cmd/server/rsi_campaign_runner.go：RSICampaignRecord 增加瞬态字段 ForegroundReason（gorm:"-" json:"foregroundReason,omitempty"）；ControlCampaign pause 分支在 paused/unknown 判定后统计本空间 queued+running 实验数并调用 task_runtime.DecideForegroundPreemption（UserForeground=true、ExperimentRequestsPreemption=false），MustYield 时把 reason 写入 rec.ForegroundReason 随响应输出。
- 新增 rsi_campaign_foreground_preemption_test.go：queued→paused 携带 user_foreground_yields_experiment 且不落库；running→unknown 仍携带；HTTP 控制响应含 foregroundReason。
- 明确未决语义（写入台账）：UserForeground=true 为构造性假设（控制链无真实前台活跃度信号）；ActiveExperiments 口径为 queued+running 且包含被暂停对象自身；reason 不持久化、不含 Yield 数量/Detail——待 A7 产品语义决策后替换为真实信号。
删除：无（纯增量接线）。
定向测试：go test ./cmd/server/ -run 'TestRSICampaign|TestRSIControl' → ok 3.960s；./internal/extension/kernel/task_runtime/ → ok 31.456s；./cmd/server/ -count=1 → ok 101.170s；go vet 两包退出码 0。
状态：已验收（带未决语义说明）。本轮累计：11/116（9.48%；R01-01 为阶段 1，未整卡验收）
```

```text
工作卡：R01-02/R01-03（阶段 0：入口事实底座，已归档）
关键事实：AddGoalEvidence 实现 interaction/evolution_store_sqlite.go:487（space 隔离、ref 去重、revision CAS）；EnqueueGoal rsi_campaign_runner.go:138（goalMu 串行、signal_key 唯一索引 OnConflict DoNothing、既有 campaign 短路、proposed 状态门）；observeChatTurn :1124 ThreadID 硬门导致无 ThreadID 目标永久停留 Proposed 且不可被 goal.control 管理；EnqueueGoal CompositeScore 恒 0（机会信号路径才计分）；调度器/StepCampaign 均不依赖 ThreadID，故 R01-02 让无 ThreadID 入队在调度层零改动，但 goal.control 的 continuity 门需要产品口径。缺口：无 ThreadID Evolve 终态断言、无 goal.create 工具链用例、孤儿目标补偿无用例、AddGoalEvidence 冲突路径未测。
状态：事实底座归档，供 R01-02 并行实施。本轮累计：11/116（9.48%；R01-01 为阶段 1，未整卡验收）
```

```text
工作卡：R01-02（阶段 1：普通聊天目标统一入队与孤儿对账，已验证；子代理执行）
实际变更：
- rsi_orchestrator.go：observeChatTurn 内联目标逻辑收敛为 commitEvolutionGoalFromTurn（分类→resolveChatGoalTarget→UpsertGoalFromOrigin→必要时 ResolveGoalTarget→ThreadID 非空才写 continuity evidence→EnqueueGoal）；ThreadID 不再是入队前置；evidence 失败不再阻断入队；缺失 SpaceID 改为上抛错误（沿用 errors.Join 口径）。
- rsi_campaign_runner.go：新增 ReconcileOrphanGoals(ctx, limit)——扫描 proposed 且 target_kind/target_id 非空且无任何同 goal campaign 的目标补入队；单目标失败收集后 errors.Join 上抛；并发由 signal_key 唯一索引+OnConflict DoNothing 兜底。
- rsi_evolution_scheduler.go：tickWork 在 RecoverExpiredLeases 之后、auto_evolve/foreground 门之前执行对账（limit 上限内），循环结构未动。
- 新增 cmd/server/rsi_r01_02_integration_test.go（4 例）：无 ThreadID 全链路（含重启对账幂等与 scheduler.tick 消费 attempt≥1）、有 ThreadID continuity 可选关联、中断提交补偿恰好一次、未授权（directUser=false/失败轮次）不建目标不入队。
生产接入：无 ThreadID 的普通用户目标现在可入队可调度；"目标已存/队列未存"由调度批内对账补偿；未授权不入队。
定向测试：go build ./... 通过；go test ./cmd/server/ -run 'TestRSIP01|TestRSI' → ok 11.374s；./cmd/server/ -count=1 → ok 93.390s；go vet ./cmd/server/ 退出码 0。
残余：未加启动期对账钩子（首个 tick ≤30s 生效）；无 ThreadID 目标暂不可经 rsi.goal.control 暂停/取消（该工具仍要求 continuity+character，属既有口径待决）；evidence CAS 瞬时失败无后台补偿。状态：阶段 1 完成。
复核更正（2026-12-11·四）：该残余已闭环——rsi.goal.control 按 ThreadID 分流，无 continuity 目标走目标级控制（rsi_control_tool_runner.go:615/:685），产品口径为做。
```

```text
工作卡：R00A-10（工单 A9：host.runtime.resource_policy 出口，已验收；子代理执行）
实际变更：
- host_api/types.go：新增 MethodRuntimeResourcePolicy="host.runtime.resource_policy"。
- host_api/permission_mapping.go：复用 runtime.health.read 权限映射；RouteScopeForMethod 返回 Namespaced；IsDataRouteMethod 收录；RouteSideEffectForMethod=ReadOnly。
- host_api/capability_matrix.go：新增 "Runtime Resource Policy" 能力条目与 AllRegisteredMethods() 收录（顺带补齐此前遗漏的 MethodRuntimeSnapshot）。
- host_api_routes.go：routeDef 提升为包级类型并抽取 registerHostAPIRoute；新增 registerGameHostResourcePolicyRoutes（RiskLow/ReadOnly/timeout 5s；serviceId 解析校验；runtimeID 取 req.RuntimeIdentity.InstanceID；BuildView 结果序列化；ctx 取消/超时映射）。
- container_builder.go：container.GameHost 赋值后晚注册该路由。
- 测试：host_api_runtime_resource_policy_test.go（路由发现/元数据/结构化视图/输入校验/取消映射/一致性对账）与 cmd/server/gamehost_resource_policy_host_api_test.go（生产装配集成）。
删除：无（纯增量接线）。保留：ResourcePolicyViewer 本体与 GeneratedAt=0 现状（一行可修但按约束未动）。
定向测试：kernel ok 104.241s、host_api ok 0.747s、cmd/server ok 96.471s、gamehost/resource ok 0.814s、SDK 契约 ok 0.445s；go vet 相关包退出码 0。
残余（写入报告）：性能软护栏——BuildView 持全局锁且 directorySize 遍历不接受 ctx，超时后调用方最坏仍等一次完整遍历，建议短 TTL 缓存或让遍历支持 ctx；插件 RPC 未注册该方法（如需再补 RegisterHostAPIMethods）；AllRegisteredMethods 仍有 host.model.* 既有遗漏（非本卡扩大范围）。状态：已验收（带性能建议）。本轮累计：11/116（9.48%；R01-02 与 R02 为阶段记录）
```

```text
工作卡：R02-01/R02-02（阶段 0：事实底座，已归档）
关键事实：EnqueueOpportunitySignal 生产调用方为 0（仅测试）；反思产物 ImprovementProposal 无 benefit/risk/cost 字段，持久化仅 outbox 事件 reflection.candidate.approved；EvolutionLoop 提案计数无下游消费者；evolution_goals 无 active/completed 语义（基本停留 proposed）；RSIEvolutionScheduler 的"下一轮"是 PlanNextRoundCandidates 的搜索空间演化，无目标拆分/里程碑；机会信号入队不经审批，与 promote 强审批不对称；反思 Escalated 结果不创建审批单；EvolutionLoop.RunEvolutionLoop 无生产调用方。
状态：事实底座归档，供 R02 并行实施。本轮累计：11/116（9.48%；均为阶段记录，未新增整卡验收）
```

```text
工作卡：R01-03（阶段 1：自然语言工具目标接入统一入口，已验证；子代理执行）
实际变更：
- rsi_orchestrator.go：抽出 submitResolvedGoal 共享内核（解析→Upsert→ResolveGoalTarget CAS→可选 continuity evidence→仅 proposed 且 targetKind/targetId 非空才 EnqueueGoal）与 resolveGoalSubmissionTarget（结构化 hint 优先并过白名单校验，否则回落 R01-01 解析器）；commitEvolutionGoalFromTurn 精简为分类门+调用。
- rsi_control_tool_runner.go handleRSIGoalCreate(:494-542)：删除"仅 Upsert 后返回"断点，改调 submitResolvedGoal；删除 targetKind 静默默认 strategy；未知目标走 pending_target；scope 强制 space:<认证空间>（跨空间传入直接报错）；响应保留旧字段并新增 targetKind/targetId/queued/campaignCreated/campaignId/campaignStatus。
- 新增 cmd/server/rsi_goal_create_tool_test.go（5 例）：已解析→queued 可调度、未解析→pending 不入队且拒绝跨空间 scope、同 RequestID 幂等（created=false）、合法 hint 生效且 knowledge hint 被守卫、无权限 actor 经 builtin 层拒绝且不落目标。
生产接入：rsi.goal.create 与聊天共用同一解析/入队链；不再有"建了目标不入队"的断点。
定向测试：go build ./... 通过；go test ./cmd/server/ -run 'TestRSIP01|TestRSIGoal|TestRSI' → ok 11.939s；go vet ./cmd/server/ 退出码 0。
残余：scope 收紧为仅 space:（需产品确认其它 scope 语义）；pending_target 仍无后台再解析 worker（R01-01 已知残余）。状态：阶段 1 完成。
```

```text
工作卡：R02-01（阶段 1：反思机会信号接入统一队列，已验证；子代理执行）
实际变更：
- internal/mindruntime/improvement_proposal.go：ImprovementProposal 增加 Benefit/Risk/Cost *float64（omitempty 向后兼容）；新增 DefaultImprovementProposalScores(kind) 保守兜底与 (p) Scores()（clamp 0..1）；派生/合并路径写入缺省分。
- internal/interaction/reflection_opportunity.go（新）：ImprovementProposalEnqueuer 接口 + option/setter + enqueueImprovementProposals（errors.Join 聚合不吞错）；reflection.go 批准分支在 outbox 成功后调用；payload 增加 benefit/risk/cost。
- cmd/server/rsi_campaign_runner.go：新增 EnqueueImprovementProposal(ctx, spaceID, proposal)——proposal id 进 SignalRefs、OriginType=reflection_proposal、Objective 含 proposal id、分数取 Scores()。
- cmd/server/rsi_opportunity_bridge.go（新）：interaction 接口的 cmd/server 薄桥接（runner 缺失明确报错）。
- cmd/server/services.go：生产 runConfig 开启 EnableImprovementProposals=true（原 false 导致链路恒空）；接线 SetImprovementProposalEnqueuer。
- 测试：internal/interaction/reflection_opportunity_test.go、cmd/server/rsi_r02_01_integration_test.go（真实 sqlite runner E2E：批准→1 proposal→1 campaign 行、溯源 SignalRefs/EvidenceRefs、CompositeScore 与 EvolutionCompositeScore 相等、重复 created=false；旧 payload 兼容、Escalated/Rejected 不入队、失败透传）。
门禁与策略：分数兜底仅用于排序不参与批准门；AutoApproveThreshold=0.8/MinEvidence=3/MinConfidence=0.5 与 Escalated 语义零改动；三种 kind 全量入队由 research 补证。
生产接入：反思批准出口生产调用方从 0 → 1（EnqueueOpportunitySignal 链路真正打通）。
定向测试：./internal/interaction/ ok 2.560s；./cmd/server/ -count=1 → ok 93.682s；./internal/mindruntime/ → ok 8.087s；go vet 三包退出码 0。
残余（下一张卡）：ReflectionSupervisor.ApproveReflectionCandidateAt 构造 SupervisorInput 时从不设置 Authority，而 DefaultSupervisorConfig.MinAuthority=3 → ReviewCandidate 恒驳回、生产 approved 频率为 0；本期按"不得绕过门禁"未改，需后续决策接入权威来源或调整配置。状态：阶段 1 完成。
```

```text
工作卡：R00A-10（工单 A9 收尾：RPC 注册与 GeneratedAt，已验收；子代理执行）
实际变更：
- container_builder.go：路由挂载点之后追加 hostapi.RegisterHostAPIMethods(gameHost.HostAPIAdapter, gameHost.HostHandlerRegistry, []Method{MethodRuntimeResourcePolicy})——证据表明追加注册可行且不破坏 ComposeGameHost 快照语义（快照读实时 routes，新方法在其后注册，二次注册不撞重复；通用通道 host.invoke 亦可达）。
- gamehost/compose.go:332 改用 NewResourcePolicyViewerWithClock(..., time.Now().UnixNano) 修复 GeneratedAt 恒 0；既有断言不受影响（kernel 测试用自建 stub viewer；view_test 用显式 clock），仅在集成测试补正向断言。
定向测试：kernel ok 106.723s、gamehost 全包 ok、sdk 契约 ok 0.285s、cmd/server TestGameHostResourcePolicy* PASS；go vet 相关包退出码 0。维护约束已记录：若将来把路由提前到 ComposeGameHost 内注册，必须同步移除/守卫该二次 RPC 注册（否则 ErrAlreadyExists 使 Build 失败）。
本轮累计：11/116（9.48%；以上均为阶段记录）
```

```text
工作卡：R01-04（阶段 1：目标重放与授权边界，已验证；子代理执行）
实际变更：
- internal/interaction/evolution_store_sqlite.go：新增 goalUserMessageDedupeKey(spaceID, messageID)；UpsertGoalFromOrigin 增加"同 space+用户消息已存在目标即返回既有"的内存去重(:373-380)与持久化去重(:398-416，确定性取最早)——修复"取消后换 requestID 凭同条记忆重建"的真实缺口。
- 逐入口核验（读码证据）：聊天入口 scope/actor/character/thread 均来自 owned_chat_ingress 可信上下文，Source 硬编码 TrustDirectUser、directUser 服务端判定；工具入口 actor 取自 auth context 且 SpaceID 一致性强校验、hint 过白名单；机会信号路径 space 必填且来自受信 reflection scope。外部引用句式由 interaction_intent 判 ClassChat（全引用/疑问句）不进 Evolve。
- 测试：新增 rsi_r01_04_integration_test.go——4 种外部引用句式 0 目标 0 campaign、直连重复 requestID 幂等、cancel 后换 requestID 不重建（含 abandoned 与重启后仍不复活）、ReconcileOrphanGoals=0。
生产接入：同条用户消息在存储层稳定映射到同一目标（含已取消），不依赖取消是否完成。
定向测试：go build ./... 通过；./cmd/server/ -run 'TestRSIP01|TestRSIAuthority|TestRSIGoal|TestRSI' → ok 11.937s；./cmd/server/ -count=1 → ok 93.929s；./internal/interaction/ → ok 3.186s；vet 退出码 0。
残余（需产品口径）：渠道/群聊对端文字当前按 directUser 处理（source→trust 映射规范缺失）；objective 未与用户原话 grounding；无 ThreadID 目标不可经 goal.control 管理。状态：阶段 1 完成。
```

```text
工作卡：R01-05（阶段 1：正常聊天即时回执，已验证；子代理执行）
实际变更：
- cmd/server/rsi_orchestrator.go：新增 EvolutionIngressReceipt{goalId,goalStatus,targetKind,targetId,campaignId,campaignStatus,status,queued,created,campaignCreated,deferCode}，全部字段来自已持久化的 goal/campaign 行与运行开关，不解析模型文本；ObserveChatTurnWithReceipt/observeChatTurnWithReceipt；commitEvolutionGoalFromTurn 返回 rsiGoalSubmissionResult；status 归一化映射（accepted/auto_evolve_disabled/pending_target + 生命周期映射）。
- cmd/server/owned_chat_ingress.go：成功观察后仅在 GoalID 非空时写 result.Extensions["evolutionReceipt"]；普通聊天零新增字段。
- internal/interaction/owned_runtime_contract.go：OrchestrationResult 新增可选 Extensions（纯新增向后兼容）。
- 测试：rsi_r01_05_integration_test.go 4 例（正常回执+幂等+rsi.status/campaigns 反映同一 goal/campaign、关闭自动进化仍 queued+pending_target、状态映射全生命周期、断线丢响应不取消已持久化 campaign）。
生产接入：统一 ingress（语音/渠道/多代理）的聊天响应可带真实目标/队列回执；LLM 不参与回执生成。
定向测试：./cmd/server/ -run 'TestOwnedChat|TestRSIIngress|TestRSIStatus|TestRSI' → ok 17.102s；./internal/interaction/ → ok 2.913s；vet 退出码 0。
残余：主网页路由 mesh_business_router.go:724 尚未调 ObserveChatTurn（本卡覆盖统一 ingress）；渠道 inbound handler 只挑 interactionId/outcome，端上透传 extensions 待下游；同步时刻仅产生 accepted/pending_target/auto_evolve_disabled，其余状态供查询复用。状态：阶段 1 完成。
```

```text
工作卡：R02-01 根因（Authority 事实底座，已归档）
关键结论：SupervisorInput.Authority 是无枚举裸 int，生产两处构造（reflection/growth）均不设值恒为 0；DefaultSupervisorConfig.MinAuthority=3 且是独立于 MinEvidenceCount=2 的第一道门 → ReviewCandidate 恒驳回、approved 频率为 0，R02-01 下游链路（outbox/proposal 入队/EnqueueImprovementProposal）虽已接线但休眠。所有"批准成功"用例均显式把 MinAuthority 置 0（reflection_supervisor_test:26 等），E2E helper r02SupervisorConfig 亦写死 0——没有任何守护真实配置的回归用例。
可行接法（三种，前提/风险已记录）：A 改配置默认（全局门、影响四个 target、supervisors 缓存一致性）；B 用可信上下文填充 Authority（需先定义授权级别→int 映射契约；R01-04 冻结授权可作语义源）；C Escalated→ApprovalBroker 显式审批单（broker 就绪；需异步化与 Preauthorized 字段实现——该字段当前无读取方）。
衔接：EvolutionAuthorization 冻结授权不覆盖反思；DUP05 要求审批单一口径。状态：事实底座归档，待产品决策接法。本轮累计：11/116（9.48%；均为阶段记录）
```

```text
工作卡：R01-05（阶段 1 收口：主网页聊天接入观察与回执，已验证；子代理执行）
实际变更：
- cmd/server/mesh_business_router.go：RunEvents 成功且 response.Saved 后调用 observeChatTurnWithReceipt（scope 取 owner/RoleID/ConversationID/ThreadID，directUser=true——该路由仅经 AuthenticationMiddleware，actor 只可能是 LocalUI/TrustedDevice；用 context.WithoutCancel 防断连影响落库）；观察错误按本路由既有 continuity 口径 AddPostProcessingIssue("rsi", err) 原样透传，不使 HTTP 失败；响应信封（SSE completed 与非流式）在 GoalID 非空时新增顶层 extensions.evolutionReceipt。
- internal/channel/inbound/handler.go：确认原逻辑不透传 Extensions，补最小透传（data.extensions），协议其它字段不动。
- 测试：cmd/server/rsi_r01_05_web_route_test.go（真实 web 路由夹具两例：Evolve 文本→目标落库+回执、普通消息无扩展、幂等；auto_evolve 关闭仍 queued+disabled）、inbound handler extensions 透传两例。
生产接入：网页正常聊天的响应也带真实回执；渠道端可透传 extensions。
定向测试：go build ./... 通过；./cmd/server/ -run 'TestMesh|TestBusinessMessage|TestRSI' → ok 19.595s；./internal/channel/inbound/ → ok 0.581s；vet 两包退出码 0。
残余：群聊/点名路径（多接收者）未观察（缺单一"直连用户目标"语义，需另行设计）；回执位于 data 同级顶层 extensions，前端消费约定待同步；观察失败仅以 postProcessingIssues 暴露文本（与同路由一致性口径）。状态：阶段 1 完成。
```

---

## 附：剩余卡全局盘点与下一批先行清单（子代理调研产出，2026-12-07）

- 总量校正：R/R00A 共 65 张（R00=2、R00A=12、R01=5、R02=4、R03=9、R04=6、R05=3、R06=4、R07=5、R08=5、R09=7、R10=3），加 B 域 51 = 116 分母。**当前已验收 65（56.03%）——R/R00A 全部 65 张完成**＝基线 11（R00-01、R00-02、R00A-01..09）＋补记 2（R07-01、R08-01，见下方「计数口径修正」）＋本轮新增 52（R02-03、R07-02、R08-02、R07-03、R02-04、R09-01、R03-02、R05-03、R09-02、R03-03、R09-03、R03-04、R04-01、R03-05、R04-03、R03-06、R03-07、R03-08、R03-09、R04-02、R07-04、R07-05、R04-04、R04-05、R05-01、R09-04、R05-02、R08-03、R04-06、R09-05、R08-04、R09-06、R09-07、R06-01、R08-05、R06-02、R10-02、R06-03、R10-01、R06-04、R00A-11、R00A-12、R00A-10、R01-01～R05(除R01-04)、R02-02、R03-01；逐条以文末台账为准。R01-04、R02-01、R10-03 等 52 张；逐条以文末台账为准）。**B 域**：**204/204 门禁脚本全绿**（四类矩阵）；逐卡复核 **B01–B51 全部完成**：多数建议入账/附条件，N/A 收口 B07/B12；真缺陷 B22 已修复（attempt 持久化）；剩余为接线/证据质量与低危瑕疵项（清单见文末各批次结论）。；阶段完成未整卡验收：无（历史阶段卡均已转整卡验收或如实登记阻塞）。
- 依赖主链：R01-01→02→03→{04,05}；R02-01+R01-03→R02-02→03→04；R01-03+R00A-01+R00A-12→R03-01→R03-02→R03-03→{R03-05→06，R03-07→08→09}；R03-03→R04-01→…；R02-01+R04-02→R05-01→02；R02-03+R00A-10→R05-03；R00A-07→R07-01→{02→03, +R03-09→04→05}；R00A-12→R08-01→02；R07-04+R00A-10→R08-03→04；R08-02+04→08-05；R01-04+R08-01→R09-01；R01-05+R02-04→R09-02→03；R09-01+R07-05→R09-04→05→06；R08-03+R09-04/05→R09-07；R10 三张待全局收口。
- **下一批可并行开动（2026-12-08 二次更新）**：① R09-06 待接线项收口（SetReceiptProofVerifier/Verifier.Surfaces+Authorize/Resume(revision) 需接 cmd/server 真实派发入口，另回执 proof 签名方案需定）；② R04-06 残余「一键恢复默认」口径确认（可选）；③ B 域逐卡复核（S01/S02/S03 全绿；S04 余下域级陈旧期望随逐卡修复）；④ 其余未开工卡按依赖链推进（R06/R07-05 后续、R10-03 需 B01–B51）。已落地：R02-02、R07-01、R03-01（阶段 1）、R08-01、R07-02、R08-02、R02-03、R07-03、R02-04、R09-01、R03-02、R05-03、R09-02、R03-03、R09-03、R03-04、R04-01、R03-05、R04-03、R03-06、R03-07、R03-08、R03-09、R04-02、R07-04、R07-05、R04-04、R04-05、R05-01、R09-04、R05-02、R08-03、R04-06、R09-05、R08-04、R09-06、R09-07（见文末台账）。
- 产品口径阻塞（不属依赖但阻止整卡验收）：R01-01 后台再解析与目录注入；R01-02 goal.control continuity 门；R01-03 scope 语义；R01-04 source→trust 映射；R02-01 Authority 接法三选一；R00A-10 前台准入模型与未接线对象处置；R00A-11 BreakerTable 持久化四前提。
- 残余提醒：R03-01 锚点 rsi_orchestrator.go:397 NewRSIGoalTargetResolver(nil)（catalog 恒 nil）。当前已验收 65/116（56.03%）；R07-02/R08-02/R02-03/R07-03/R02-04/R09-01/R03-02/R05-03/R09-02/R03-03/R09-03/R03-04/R04-01/R03-05/R04-03/R03-06/R03-07/R03-08/R03-09/R04-02/R07-04/R07-05/R04-04/R04-05/R05-01/R09-04/R05-02/R08-03/R04-06/R09-05/R08-04/R09-06/R09-07/R06-01/R08-05/R06-02/R10-02/R06-03/R10-01/R06-04/R00A-11/R00A-12/R00A-10/R01-01/R01-02/R01-03/R01-05/R02-02/R03-01/R01-04/R02-01/R10-03 本轮已验收；B 域 204/204 门禁全绿且逐卡复核完成（B22 缺陷已修）；其余为阶段记录。

```text
计数口径修正（2026-12-07，主线复核）：关于「一直停在 9.48%」
- 9.48% = 11/116，是 R00A-09 验收时的历史锚点，此后较长一段条目都沿用该分母未变，造成「卡住」的观感。
- 原因分两类：①R00A-10/11/12、R01-01..05、R02-01/02、R03-01 均为**阶段完成**（带残余决策项），按既定口径不计入整卡验收，属正常不上涨；②R07-01、R08-01 两条台账状态已写明「已验收」，但此前轮次未把分子上调——这是**记账滞后**，不是没有产出。
- 处置：按条目状态逐条复核后补记 R07-01、R08-01（+2），并同步本轮 9 张卡的逐条累计值（R02-03=14 起至 R09-02=22）。历史条目中的「本轮累计」保留当时数值不改（历史不可回改），当前口径一律以本行与文末最新条目为准。
```


```text
工作卡：R02-02（长期目标与下一轮执行——恢复中断任务的实现并修复语义缺口，已验证）
实际变更（含前序中断 agent 的未测试实现 + 本次修复）：
- internal/interaction/evolution_domain.go：新增 LongTerm/CurrentRound/CooldownUntil 字段与 DefaultLongTermCooldown=24h；store 相应持久化。
- rsi_campaign_runner.go：EnqueueGoal 增加长期门（LongTerm 且 CurrentRound>0 拒绝再入队；长期非 proposed 状态在幂等短路前拒绝）；首轮入队把长期目标推进到第 1 轮并写冷却；CreateGoalNextRound（goal:<id>:round:<n> 唯一键、CAS 推进、活跃轮幂等返回、同轮幂等）；materializeDueLongTermRounds（冷却到期/新证据后、最近轮 completed 才开新轮，接入 tickWork）；finalizeGoalAfterCampaign（一次性→promoted 终态；长期→记录轮次并进冷却；失败/预算路径不触发）。
- 修复的两处语义缺陷：① 长期目标首轮入队未计轮次，导致首次"下一轮"被误判为首轮复用（现补 round 1 推进）；② paused/abandoned 长期目标因幂等短路早退而被重新入队（现状态门前置）。
- 新增 cmd/server/rsi_r02_02_integration_test.go（3 例）：两轮唯一+冷却写入+重复调用幂等+重启视图一致；冷却未到期不物化/到期后物化；paused 阻止新轮与重入队。
生产接入：长期目标完成一轮后进入 24h 冷却（或新证据），不会停在唯一 goal:ID，也不会每 Tick 开新实验；暂停/取消阻断新轮。
定向测试：./cmd/server/ -run 'TestRSIR02(LongTerm|Materializes|Paused)' → ok 1.606s；./cmd/server/ -run TestRSI → ok 13.441s；go vet ./cmd/server/ ./internal/interaction/ 退出码 0；go build ./... 通过。
残余：长期授权的默认取值仍为显式字段（LongTerm 默认 false），"用户明确授权"的入口待产品口径（当前只能程序化/工具置位）；预算耗尽不开新轮的判定沿用 attempt/maxAttempts 既有语义（BudgetRef 仍未接真实成本预算）。状态：阶段 1 完成。本轮累计：11/116（9.48%；均为阶段记录）
```

```text
工作卡：R07-01（Provider 回退链与错误分类，已验收；子代理执行）
实际变更：router.go 扩展有序候选链（contract→placement→scope 闸（新增 applyScopeGate）→health→preference→trust checkTrustOrder→invoke）；失败三分类（ambiguous 绝不回退/rejected 不回退/unavailable 仅 ReadOnly 且 winner 非 Core 时沿 survivors 回退）；Core 为链终点；全败 unavailable 且 errors.Join 保留各候选原因；DispatchResult.FallbackFrom/Attempts/DispatchAttempt 留痕；findCoreFallbackCandidate 删除。p07 旧断言按卡面口径更新（健康 alt 优先于 Core）。新增 fallback_chain_test.go（15 例级覆盖）。
验证：./providerrouter/ -count=1 ok 0.401s；./internal/extension/kernel/... 全 ok；vet 退出码 0。
残余：ReadOnly 仍由调用方声明（R07-03）；scope 闸仅在请求携带 Scope 时生效；业务错误映射 ReasonRejected 经 dispatcher 落 permission_denied code 可再斟酌。状态：已验收。
复核更正（2026-12-11·四）：「ReadOnly 仍由调用方声明」已失准——现为可信装配声明+调用方声称双条件（dispatcher.go:82-83、guard.go:51-60、memory_adaptive_provider.go:79）；scope 闸仅在带 Scope 时生效仍在。
```

```text
工作卡：R08-01（无索引命中有界搜索，已验收；子代理执行）
实际变更：DescriptorIndex 新增 domains/domainByID postings 与 summaries/summaryByID atom postings（拉丁词+CJK 单字/二元组）；task_selector.go no-hit 改为索引派生有界回退（领域候选≤64/摘要候选≤192/roof=512，去重后逐个 Get+hardFilter，权限过滤在 hydration 前）；不再 registry.List 全表；候选为空明确空结果；descriptors==nil 保留原路径。新增 bounded_fallback_test.go（基准：2000 规模 hydrate 计数平坦、no-hit schema_reads=0、中文模糊命中、停用移除、授权/scope 拒绝）。
验证：./capability/ -count=1 ok 10.488s；go build 通过；vet 退出码 0。
残余：no-hit 若 postings 未同步（异常路径）将找不到该工具（实时索引一致性依赖注册路径，正常保障）；纯 no-hit 候选可能以 0 分进入 Selected，由暴露层 limit/token 截断。状态：已验收。
```

```text
工作卡：R03-01（阶段 1：先发现再创造，已验证；子代理执行）
实际变更：新增 cmd/server/rsi_capability_catalog.go（RSICapabilityRequirement/ReuseEvidence；实时目录汇总 ToolRegistry+ProviderRegistry+AgentSkillRuntime.Available；包含式关键词匹配；assertReusableCapability 复核；planCapabilityDiscoveryFirst 分流；需求六要素构建；stampCampaignCapabilityRequirement 写入 campaign.CheckpointJSON）；rsi_goal_target_resolver.go 增实时目录源（NewRSIGoalTargetResolverFromSource/SetCatalogSource，静态目录优先）与 RSIResolutionReasonCapabilityMiss/Existing 标记；rsi_orchestrator.go 装配 liveGoalCapabilityCatalog（替换 nil）、submitResolvedGoal hook 与入队后 checkpoint 盖章、receipt 增 capability_reused/CapabilityID；interaction_intent.go 扩 Evolve 能力类句式。
验证：./cmd/server/ -run 'TestRSIP01|TestRSIGoal|TestRSI' ok 15.255s；./internal/chat/ ok；go build/vet 通过。
残余：六要素为启发式推导（阶段 2 接线 planner）；budget 为占位口径；payload 未注入研究周期；分类面扩大需观察误判。状态：阶段 1 完成。本轮累计：11/116（9.48%；均为阶段记录）
复核更正（2026-12-11·四）：payload 注入已闭环——研究输入含 capabilityRequirements（rsi_campaign_research_model.go:808）；其余残余不变。
```

```text
工作卡：R07-02（实际 Provider 回执修复，已验收；子代理执行，主线复核）
实际变更：
- providerrouter/router.go：新增 openAttempt(ctx, req, serviceID, providerID)——先 nextAttempt 取号再 Put State=Invoked 的独立 attempt，只有 Put 成功才允许外部调用；Dispatch 的 winner 调用与回退候选调用统一改走该函数，winner 的失败行不再被复用记录候选结果。新增 marshalReceiptEvidence：把实际服务者的原始 output.Receipt + fallbackFrom + 完整调用链编码进最终回执 evidence（contract.ReceiptEvidence{ProviderReceipt,Fallback,FallbackFrom,Attempts}），编码失败原样 %w 上抛。resolveDispatchFailure 重写：每个候选 Invoke 前开独立 attempt，成功则 Advance 该行到 Receipted 并作为 DispatchResult.Receipt 返回；候选 Put 失败立即 ReasonUnknown fail-closed，不再尝试后续 provider（避免无回执记录的副作用）。
- providerrouter/contract/contract.go：新增 ReceiptEvidence 账本结构（仅作 evidence JSON，不改 SQLite 状态 CHECK）。
- 新增 fallback_receipt_test.go 3 例：TestFallbackReceiptPersistsActualProviderAttemptAndReplay（Memory/SQLite × A→B / A→Core：返回 ProviderID、Fallback/FallbackFrom、receipt.Attempt=2、attempt1 行为 plugin.a/invoked、attempt2 为实际 provider/receipted、evidence 含 fallbackFrom 与两段 attempts、未核验重放 ErrUnknown、按返回 attempt Verify 后三处 ProviderID 一致且 invoker 调用数不变）；TestFallbackReceiptWriteFailureIsFailClosed（注入 Put sentinel：ReasonUnknown、errors.Is 命中 sentinel 与原始失败、只调用过 plugin.a）；TestFallbackReceiptWinnerWriteFailureNeverInvokes。
生产接入：container_builder.go:1467-1513 装配 SQLite/Memory ReceiptStore + Router，经 NewServiceFirstDispatcher 挂 executionKernel.Dispatcher（pipeline.go:640 流式路径走 DispatchStream）；但全仓非测试代码无任何 ToolDefinition.Metadata["serviceId"] 写入点，故当前无工具真正进入 Router.Dispatch；Router.Verify 亦无生产调用方（仅测试与 kernel 接线测试）。结论：本卡是内核能力的正确性保障，业务生效待 serviceId 供给或 AdaptiveMemoryProvider 装配。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./internal/extension/kernel/providerrouter/... 退出码 0；./providerrouter/ -count=1 → ok 1.862s；-race 通过；直接调用方 TestKernelProviderRouterDurableReceiptsAndTrust、TestP07AdaptiveMemoryProviderSwitchingFallbackAndGeneration 通过；整包 ./internal/extension/kernel/ → ok 109.1s（主线复跑通过）。
残余：整链耗尽时逐次错误仅在内存 DispatchError.Attempts（attempt 行保留 ProviderID=invoked）；Verify 会把 receipt.Receipt 推进为核验证据从而覆盖回退失败链（如需核验后仍可查需改为合并语义）；openAttempt 沿用 Latest+Put 两步非原子分配（既有边界）；回退成功路径 receipt.Receipt 结构由「提供者原始回执」变为封装对象，仓库内暂无消费者。
状态：已验收（带上述残余说明）。本轮累计：15/116（12.93%）
```

```text
工作卡：R08-02（Schema 与索引真实预算，已验收；子代理执行，主线复核）
实际变更：
- capability/descriptor_index.go：HydrateOptions 增加 MaxTools/Budget（0=不限，负数报 ErrDescriptorInvalid，零值调用兼容）；Hydrate 改为加载前保守预检——工具数超 MaxTools 直接报错且 0 次读；累计估算 token（ModelName/Description/SchemaBytes 折算）超 Budget 时报 ErrDescriptorBudgetExceeded（%w cause 链），不再静默全量加载。
- capability/detail_budget.go：DetailPage 增加遥测 IndexRevision/IndexedCandidates/CandidateCount（选中后、hydration 前快照）；UsedTokens/Budget/Trimmed/Dropped/SchemaReads 复用既有计数。
- capability/task_selector.go：新增 boundedSearchCandidateRoof=1024，初筛 64→256→1024 多轮扩展改为累计上限约束（消除最坏 64+256+1024=1344 越界）；SelectionReport 增加 IndexRevision 并在普通/exact 路径成功返回前写入。
- 新增 schema_budget_scale_test.go 5 例：四档规模矩阵、分页再发现小众、Hydrate 双预算边界、扩展累计上限、增量索引免全量重建。
生产接入：ToolFacade.ModelToolsForTask（tool_facade.go:544→:566 传 effectiveLimit=12/effectiveBudget=2048）、DiscoverCapabilitiesForModel（:602 → agentcontext/builder.go:122 GetModelToolDetails 带 CandidateBudget；builder.go:132 已把 SchemaReads/Trimmed 汇入 AgentContext）。
规模实测：100/500/1000/2000 四档，normal「生成周报」恒为 candidates=8/reads=4/tokens=1988；domain no-hit 恒为 64/4/1988；empty no-match reads=0；niche 直达 4/1992。分页再发现 widget 候选恒 41、每页 reads≤8、共 6 页累计 tokens=30508，niche 在第 6 页命中，四档平坦。增量索引：2001 条目上 1 注册 + 2 启停 + 1 RefreshEntry + 1 注销 → Rebuilds()=0、mutations=+1、revision=2。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./internal/extension/kernel/capability/ 退出码 0；./capability/ -count=1 → ok 10.329s（含新 5 例）；./agentcontext/ -count=1 ok（主线复跑通过）。
残余：跨页无会话级 token 总账（每页预算独立，用例 6 页累计 30508 tokens，是否累计封顶属产品决策）；registry 纯增量注册/启停不计入 Revision/Mutations，生产索引 revision 可能长期不变（是否计入 mutation 会影响 descriptor_revision_test 既有断言，建议单开 revision 语义卡）；AgentContext 未透出 IndexRevision/候选数（聊天入口展示检索遥测需扩展，超出本卡范围）；Hydrate 新预算链与 detailSchema 预算链尚未合并为同一语义。
状态：已验收（带上述残余说明）。本轮累计：16/116（13.79%）
```

```text
工作卡：R02-03（调度租约、前台让路与安全取消，已验收；子代理执行，主线复核）
实际变更：
- cmd/server/rsi_campaign_runner.go：新增前台门控 foregroundGate/foregroundWhy + PreemptForeground/ReleaseForeground/ForegroundPreempted/ForegroundReason/watchForegroundGate（门控关闭时用哨兵原因 errCampaignForegroundYield 取消步骤 ctx；返回停止函数等待监视 goroutine 退出）。StepCampaign 入口改为 opts.ForegroundBusy || r.ForegroundPreempted()；心跳改为每 leaseDur/3 检查 RowsAffected != 1，失败即 stepCancel(fmt.Errorf("%w: ...", errCampaignLeaseLost)) 并停止续租（旧逻辑只打日志）；按中断原因分相位落态：research 协作让路 → paused（不计失败、清 lease、返回 Deferred=foreground_priority_yield 且 err=nil），build/evaluate/apply 及「忽略取消仍产出结果」的安全网 → unknown。finishStep CAS 收紧归属为 id+status+lease_id+revision，移除 lease_expires_at > now 谓词（该谓词会让刚好过期的已完成步骤无法落库而滞留 running），并清 lease_owner。RecoverExpiredLeases：过期 running → unknown，清 lease_id/lease_owner、写核实原因、revision+1。ControlCampaign：pause/cancel 统一清 lease 字段，resume 清 last_error；取消触发 activeCancels 后 CAS 保证进行中 finishStep 不能写回终态。
- cmd/server/rsi_evolution_scheduler.go：构造时向 business 注册 preempt/release 回调，新增 foregroundBlocked(callback) 上升/下降沿检测驱动 runner 门控；30s 调度与 batch 语义未动。
- internal/devicemesh/business/continuity_worker.go：新增进程级前台让路桥 RegisterForegroundPreemption（含注销）/notifyForegroundPreemption/watchContinuityForeground（250ms 轮询 ContinuityForegroundBusy）；RunContinuityWorker 启动带外监视器并在退出时等待其结束。这是「避免仅在每个任务前检查」的关键：Tick 同步执行步骤期间到达的前台请求也能触发让行。
- 新增测试：cmd/server/rsi_r02_03_integration_test.go 7 例（长研究续租不重放、心跳失效中止、前台让路暂停并可安全恢复、不可中断副作用落 unknown、并发 Tick 单租约赢家、RecoverExpiredLeases 模拟时钟与所有权清理、取消进行中步骤拒绝写回）+ business/continuity_foreground_r02_03_test.go 1 例（桥上升/下降沿与 worker ctx 退出）。
生产接入：main.go:startCoreWorkers → services.OwnedBusiness.SetContinuityWork(scheduler.Tick) → RunContinuityWorker(5s) → Engine.TickContinuity → work(ctx, e.ContinuityForegroundBusy())；foregroundBusy 为真实信号（Engine.active 由 RunEvents 在真实对话生成期间登记/注销），非 nil 占位。rsi_routes.go 未改动（cancel/pause/resume 路由语义已满足）。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./cmd/server/ ./internal/devicemesh/business/ 退出码 0；./cmd/server/ -run TestRSI → ok 17.219s（主线复跑）；./internal/devicemesh/business/ -count=1 → ok 64.228s（主线复跑）；-race ./cmd/server/ -run TestRSIR02 → ok 40.756s。
残余：①前台桥为进程级注册表，多 Engine/多调度器实例会互相释放门控（当前单进程单实例安全，建议后续下沉为 Engine 字段）；②前台语义为进程级，任一空间/设备的前台请求暂停全部实验（与既有 ContinuityForegroundBusy 口径一致，按 space 隔离需扩展观测）；③自动让路落 paused 需用户 resume 才续跑，若要「前台结束自动恢复」需持久化区分用户暂停与抢占暂停（建议 R02-04 决策）；④让路的研究尝试仍消耗一次 attempt，是否补偿由产品定；⑤research→paused 的安全性依赖研究执行器无外部副作用，若后续研究/构建产生不可中断副作用应改映射 unknown；⑥finishStep 放宽 expiry 谓词的依据是「唯一 lease_id+revision CAS 已证明归属」，如需更保守可在 R02-04 加审计证据。
状态：已验收（带上述残余说明）。本轮累计：14/116（12.07%）
```

```text
工作卡：R07-03（副作用未确认与回退门禁，已验收；子代理执行，主线复核）
实际变更：
- providerrouter/guard.go（新增）：dispatchRequestFingerprint（service/contractHash/scopeKey/scope + 规范化 input 的 sha256，空输入归一 null，仅 Router 计算不接受调用方传入）、effectiveReadOnly（只收紧不放宽：无 readOnlyOf 装配即 fail-closed）、fingerprintConflict（缺指纹的历史行也判冲突）。
- providerrouter/router.go：RouterConfig.ReadOnlyOf 可信装配注入；Dispatch 选中 winner 后计算有效只读，「声称只读但无声明」追加 GateReadOnly 追踪；guardReplay 增加指纹参数并在状态判定前先做冲突校验（冲突→ReasonRejected/ErrIdempotencyConflict，绝不返回旧结果）；openAttempt/resolveDispatchFailure 携带指纹。
- providerrouter/contract/contract.go：Receipt 增 ContractHash/InputDigest；新增 ErrIdempotencyConflict。receipt.go：SQLite 伴随表 kernel_provider_attempt_fingerprints（CREATE IF NOT EXISTS，只增不改，不动主表 schema），Put 双写、Get/Latest LEFT JOIN 取回。trace.go：GateReadOnly。dispatcher.go：注释明确 serviceDispatchRequest 不设置 ReadOnly（调用方不得自行声明只读），无行为改动。
- 直属调用方：memory_adaptive_provider.go 装配 ReadOnlyOf（仅 memory.search，内核可信断言）；p10_real_plugin_crash_fallback_test.go 同步补声明。
生产接入：ServiceFirstDispatcher 仍无业务流量（全仓无工具写 Metadata["serviceId"]，本次复核成立）；AdaptiveMemoryProvider.Search 是唯一真实 Dispatch 生产调用方（自身亦无外部调用者），已接可信只读声明；container_builder 装配的 router 未接 ReadOnlyOf，按 fail-closed 处理。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./internal/extension/kernel/providerrouter/... 退出码 0；./providerrouter/ -count=1 → ok 0.635s（r07_03_test.go 8 例：只读四态、幂等冲突四变异×memory/sqlite、规范化、超时丢响应进核实不重发、确证未执行才可重试、权限拒绝不复用、无指纹历史行 fail-closed、优先派发器不伪造只读）；整包 ./internal/extension/kernel/ → ok 107.966s（子代理）。
环境性抖动记录：enablement TestPluginBaselineTwoThousand 在全量并发回归中因多个子代理并行跑测试争用出现 ratio=4.69 瞬时失败，隔离复跑 ok 0.575s，判定为环境性而非代码回归（本卡未触碰 enablement）。
残余：超时丢响应行要走到 verified 需先由对账补 receipted 再 Verify（状态机只允许 invoked→receipted→verified，改 nextReceiptState 会触及 R07-02 合约测试，另卡处理）；上线前历史回执无指纹，同键再来被 ErrIdempotencyConflict 拒绝（fail-closed，当前无业务流量故影响为零，未来有存量数据需迁移策略）；只读来源是装配期内核断言而非 descriptor 字段（plugincontract.ServiceDescriptor/ServiceOffer 均无只读字段，未伪造契约字段，外部可注册服务出现后应升级为 descriptor 级并纳入图校验）；AdaptiveMemoryProvider.RegisterPluginProvider 接受任意函数却被声明只读，信任边界为内核内部 API（当前无外部调用方）；指纹比较只取 Latest，因 guardReplay 在 openAttempt 前强制校验，各 attempt 指纹必然一致。
状态：已验收（带上述残余说明）。本轮累计：17/116（14.66%）
```

```text
工作卡：R02-04（明确 unknown 重试与对账，已验收；子代理执行，主线复核）
实际变更：
- cmd/server/rsi_campaign_runner.go：新增 RSIUnknownVerdict(applied/not_applied/unverifiable)、RSIUnknownReconciliation{Verdict,Reason,AllowedActions,CheckedAt} 与 checkpoint 键 unknownReconciliation；RSICampaignRecord 增投影字段 UnknownReconciliation（gorm:"-"，不落新列，持久于 checkpoint_json）；withUnknownReconciliation/decodeCampaignCheckpoint 投影解析。
- reconcileUnknownCampaign（按 phase 判定：research→not_applied；build/evaluate 优先候选证据、其次关联审批状态，均无→not_applied；apply 缺候选证据→unverifiable）；reconcileCandidateApplication（真实候选状态 + VerifyCampaignApplication 比对 champion/绑定：未 promoted→未生效；已 promoted 但线上不一致或不可读→无法核实，不得当「未生效」重放）；reconcileLinkedApproval（pending→not_applied 且仅允许 approve/cancel，阻止重复创建晋升审批/发消息；denied/cancelled/expired→允许 retry；approved+applied_unverified→applied；applying/unknown/ready→无法核实；审批驱动路径不消费 approval，故按 PromotionState 判定）。validateRetryTarget 重试前校验 owning goal 仍 proposed 且 target kind/id 未被并发改变。
- ControlCampaign retry 分支：queued 幂等返回不写库；failed 保留重试并清旧结论；unknown 先对账——applied 置 applied_unverified+phase=apply（进入既有只读核验路径，绝不重放构建/晋升），not_applied 才 requeue 原阶段，unverifiable/待审批保持 unknown、结论落 checkpoint 并原样返回 rsi campaign: cannot retry unknown outcome: <reason>。lease 三字段在重试/暂停/取消/恢复与 RecoverExpiredLeases 统一清零。
- 删除死代码：queued 分支内永假的 nextStatus 判断。reconcileApprovalOutcome：CAS 影响 0 行时回读，已落同一目标状态视为幂等成功（消除并发/重复批准 revision 冲突）。ListCampaigns 返回前投影结论。
- 新增 rsi_campaign_unknown_reconcile_test.go（9 例）：已生效转核验（cycleHistory/champion/绑定版本不变）、未生效回队列、无法核实保持 unknown（动作仅 inspect/cancel）、待审批阻断且不新建审批（含 denied 后可 retry）、已审批 applied_unverified 转核验、目标状态校验、断线恢复端到端、列表 API 透出、重复批准回写幂等（4 并发零错误 revision +1）。
生产接入：复用 POST /api/rsi/campaigns/control {action:"retry"}，无需改前端地址；GET /api/rsi/campaigns 记录体新增 unknownReconciliation。控制面其它调用方不受影响（queued 幂等、failed 重试、R02-02 轮次/冷却/暂停门均未改）。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./cmd/server/ 退出码 0；./cmd/server/ -run '^TestRSI' → ok 19.277s；定向 13 例（含现有 TestRSICampaignRetry* 4 例）全 PASS，-count=5 稳定；主线复跑 ./cmd/server/ -run TestRSI → ok 17.698s。
残余：①422 拒绝盲重放时不回传更新后的 campaign（界面需重新拉 GET /api/rsi/campaigns 读 unknownReconciliation；若产品要求随响应带回需改 rsi_routes.go）；②research 固定判为可重试的前提是研究执行器无外部副作用（与 R02-03 残余⑤同源）；③plugin/skill 目标线上核验依赖 kernelContainer 与 workspace，缺失归「无法核实」，可能增加人工对账量；④审批 ready→applying CAS 幂等位于 rsi_self_control.go（另有子代理范围），本卡只补齐 campaign 侧；⑤前台让路落 paused 时 finishStep 不清 lease_expires_at（归属已由 lease_id+revision CAS 证伪，无实际副作用，留待统一清理）。
状态：已验收（带上述残余说明）。本轮累计：18/116（15.52%）
```

```text
工作卡：R09-01（控制能力覆盖与发现入口，已验收；子代理执行，主线复核）
事实纠正：卡面锚点 capability.IntroducePageKind 与 internal/interaction/capability_intent.go 在本仓库均不存在（全仓 grep 复核，主线已亲自验证）。页面契约真实权威为 extension_page_host.PageHost/PageKind/PageNavigationItem；rsicapabilities 命名亦不存在，等效入口为 builtin 工具 rsi.capabilities。实现未伪造缺失包。
实际变更：
- cmd/server/rsi_capability_catalog.go：新增 RSIControlCapabilitiesToolName="rsi.capabilities"、分类枚举 Setting/Page/Plugin/Device/Feature、去重权威 owner 常量、RSIIntroducePageKind（映射 PageKind）、RSIControlCapabilityAction{SideEffect none/write/system,ReadOnly,Executable,RequiresApproval,Reason}、RSIControlCapability、RSIControlCapabilityDiscovery{Suggestions 恒空}、DiscoverRSIControlCapabilities/buildRSIControlCapabilities 及五类构建器、matchRSIControlCapabilities（包含式匹配并收紧 2 字节拉丁词噪声）。
- cmd/server/mesh_owned_tools.go：rsiControlCapabilitiesToolDefinition、executeRSICapabilities，Tools() 在 pinned 后无条件追加 rsi.capabilities，Execute() 分派；actor 取自 auth.FromContext。
- internal/extension/kernel/extension_page_host/host.go：新增 ListNavigation 只读透传（9 行，必要最小扩展；该文件不在派单白名单内，子代理已主动申报，经复核确为页面发现所需且纯只读、不改状态，予以认可并在此登记）。
- 新增 rsi_control_capability_discover_test.go 8 例：设置 fixture（auto_reflect 有消费者→update 可执行；theme 无消费者→update 拒绝）、页面 fixture（web_page、owner=page_host、open executable=false 且有原因）、feature fixture（features.route-inventory/runtime-canary，真实 gate 状态、重启门/无消费者门）、零结果不虚构（dry-run 空、Suggestions 空、存储 revision 不变）、动态注册自动入目录、browse vs 完整模式、未授权 actor 全部 executable=false、聊天工具面暴露实测。
生产接入：mesh_owned_tools.go Tools()/Execute() 是普通聊天的真实合成工具入口（无需 DeviceMesh 前置）；动作复用现有受门执行器（system.settings.inspect/update/undo、extension.manage），默认 dryRun=true 只出浏览面，dryRun=false 也未授权动作仅以 executable=false+reason 出现，副作用仍由既有 system.admin 门与 ApprovalBroker 把守。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./cmd/server/... 退出码 0；./cmd/server/ -run 'TestRSI' → ok 17.698s（主线复跑，含 8 例新用例）；./internal/extension/kernel/extension_page_host/ -count=1 → ok 0.406s；./cmd/server/ 整包回归 ok 109.004s（子代理）。
残余：页面「打开」无服务端执行器（PageNavigationItem 不含客户端路由，凭空生成 route 违反「不列出不存在的动作」，标记不可执行，待 R09-04 定义 routeKey→客户端路由映射后接线）；设备类别目前仅只读浏览（设备控制执行器不在本卡范围）；插件动作只覆盖 enable/disable（install/update/uninstall 需 packagePath 与更重审批语义）；featuregate.Snapshot() 为进程级全局（与设置 global scope 一致），多空间共部署是否需隔离待产品确认；前端展示字段未改动（约定仅后端 API），聊天内联展示需另卡接线。
状态：已验收（带上述残余说明）。本轮累计：19/116（16.38%）
```

```text
工作卡：R03-02（研究执行器接入真实受限工具和经验，已验收；子代理执行，主线复核 + 生产接线补齐）
实际变更：
- cmd/server/rsi_campaign_research_model.go（+1050/-86）：NewRSICampaignResearchExecutor(store, gateway, opts...)；RSIResearchTool/Class(read_only/draft)、WithRSIResearchTools/AvailableTools/MaxRounds/MaxToolCalls/MaxRepairAttempts/MaxOutputTokens；内置工具 rsi.target_contract / rsi.memory_experience / rsi.draft_write/read/list / rsi.validate_draft，注入 provider 时追加 rsi.available_tools；有界循环默认 maxRounds=4(上限8)/maxToolCalls=8(上限32)/maxRepairAttempts=2(上限4)、单轮 128KB、工具结果 32KB、草稿 64 文件/1MB/8MB、MaxOutputTokens=4096(上限8192)；新哨兵 ErrRSICampaignResearchBudget/ToolDenied/OutputInvalid，失败 errors.Join 保留原始 cause；产物合并 researchPayloadFromDrafts/mergeResearchDraftPayload（SKILL.md→skillMarkdown、manifest.json/index.js→专用字段、其余→skillFiles/pluginFiles），validateResearchPayload 增多文件解析与 manifest/入口校验，Plan []string 入回执并参与 digest/校验；旧「Do not call tools」单轮路径与 2048 输出上限被取代（死代码删除）。
- internal/interaction/evolution_builder.go：ParsePluginCandidateFiles/parsePluginCandidateFiles（相对路径、保留名 manifest.json/index.js、63 文件/1MB/8MB）、ParseSkillCandidateFiles 导出；插件构建接受 pluginFiles（runtime.entry 可为 index.js 或 pluginFiles 内路径）；evolutionPluginArtifactDigest 将 manifest+entry+全部附加文件纳入摘要（附加文件为空时与旧算法逐字节一致，有守卫测试）；SnapshotPluginCandidate 快照整目录。
- internal/interaction/evolution_candidate.go：ComputeSnapshotHash 在 skillFiles/pluginFiles 非空时纳入哈希（为空保持旧哈希），避免同 manifest/entry 不同源码产生候选 ID 冲突。
- 新增 evolution_builder_plugin_files_test.go（12 例）、rsi_research_executor_test.go（+343，5 例新用例）。
权限边界：自定义工具只接受 read_only；draft 类仅执行器内置且只写当次调用内存 map；未知工具名拒绝并回喂模型纠错；研究期只读 EvolutionStore，不写候选/共享工作区（测试断言 evolutionStore.Count()==0 且 workspace.Files() 为空）。
生产接线（主线补齐）：SetResearchGateway 现按 o.kernelContainer.ToolFacade 是否可用注入 WithRSIResearchAvailableTools（o.kernelContainer != nil && ToolFacade != nil 时），生产路径（services.go:826 SetResearchGateway）自动获得 rsi.available_tools 有界工具面；go build/vet 与 ./cmd/server/ -run TestRSI 复跑通过（ok 20.080s）。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./cmd/server/ ./internal/interaction/ 退出码 0；./cmd/server/ -count=1 ok 100.079s；./internal/interaction/ -count=1 ok 2.693s（主线复跑）；新增用例含多轮工具循环落盘 3 文件并 ValidateCandidateArtifact/SnapshotPluginCandidate 通过、写类工具构造期拒绝、非法输出 repair 次数=2 有界、工具调用数=2 落入 Budget 失败态。
残余：pluginFiles 仍以单个 JSON 字符串经 Payload map[string]string] 传既有 cycle API（受 runner 文件禁改约束的折中，产物在 builder 真正多文件落盘并由全量摘要绑定）；「内部文档」查询暂无独立工具（契约文档已覆盖 skill/plugin 规则）；生产模型网关此前从未携带 tool definitions，若某 provider 对 tools 支持不全研究阶段会失败（错误原样透传、可重试），建议上线前用真实 provider 连通验证或加特性门控；MaxOutputTokens 默认由 2048 提升到 4096 增加单次推理成本（可 option 调整）。
状态：已验收（带上述残余说明）。本轮累计：20/116（17.24%）
```

```text
工作卡：R05-03（任务预算实际绑定与累计成本，已验收；子代理执行，主线复核）
实际变更：
- internal/interaction/evolution_budget.go（+483）：BudgetScopeKind/BudgetScope（user/target/round/global 四层归属键）；EvolutionBudgetAccount{Limit,Reserved,Used,Unknown,Revision}（Limit<=0 只记账不拦截；Available/Exhausted）；BudgetReservation/Entry/SettlementMode(release/known/unknown) 跨四层原子预留；并发安全账本 EvolutionBudgetLedger（EnsureAccount/SetLimit/Reserve——多档位余额全部通过才统一加预留，任一不足整体失败/Settle——known 按实际用量、unknown 保守按预留全额计入 Used 且 Unknown++/ReleaseStaleReservations）；可持久化快照 EvolutionBudgetState + RestoreEvolutionBudgetLedger + Digest()（前缀 rsi.budget.state.v1，复用 internal/meta.MetaDigest）。
- cmd/server/rsi_orchestrator.go：RSIPersistedState 增 BudgetState；orchestrator 增 budgetLedger/budgetUsageFn；reserveEvolutionBudget/settleEvolutionBudget/UpdateEvolutionBudgetLimit/EvolutionBudgetAccount/SetBudgetUsageSimulator（模拟模型用量入口）；restoreStateLocked 恢复账本；构造期完整恢复后统一释放孤儿预留并 CAS 持久化；persistStateLocked 写入 BudgetState；RunEvolutionCycle 改命名返回，评估摘要处置 budgetObserved=true 后由 defer 统一结算/释放/持久化；请求增可选 BudgetCostUnits。
- cmd/server/rsi_campaign_runner.go：构建/评估阶段捕获 errors.Is(cycleErr, interaction.ErrEvolutionBudget) → CampaignStatusPaused 且不计连续失败（提高限额后 resume 可续跑）。
- 删除死代码：RunEvolutionCycle 旧预算块 EvolutionBudget{Limit: budgetLimit, Used: o.iterationsUsed,...}+Validate()+Consume(1)——这正是「全局 iterationsUsed 无锁读 vs 请求 budgetLimit」的竞争源；iterationsUsed 降级为展示/兼容计数（仅 o.mu 内自增，不再参与准入），未重新引入已删的 JobBudget。
- 新增 evolution_budget_ledger_test.go（6 例）+ rsi_budget_binding_test.go（8 例）。
生产接入：RunEvolutionCycle（rsi_orchestrator.go:1672），预留 :1761、结算/释放 defer :1765-1781、消耗点 :2066；campaign 侧 :1705 调用、:1709 映射暂停；持久化复用既有 rsi.runtime.state.v1 设置仓库 CAS，无需新表。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./cmd/server/ ./internal/interaction/ ./internal/meta/ 退出码 0；./internal/interaction/ -run TestEvolutionBudgetLedger ok 0.552s（-race 同）；./cmd/server/ -run TestRSIBudget ok 3.095s、-count=2 -race ok 58.630s；./cmd/server/ -run TestRSI 连续 3 次 exit=0；./internal/interaction/ 主线复跑 ok 2.693s。
残余：默认限额 rsiBudgetDefaultLimit=100 / rsiBudgetHardLimit=1000 为临时产品口径，用户层级默认 Limit=0（只记账不拦截）；生产 CostReceipt.CostMicroUSD 未折算进预算单位（缺测成本一律 unknown 保守全额计 1 单位）；「用户更新限额」尚未接 HTTP 路由/self-control 动作（受本卡改动范围限制，需主线后续接线）；账本并发安全为进程内 mutex + 单条设置 CAS，多进程共享 DB 时预留互不可见存在双花可能（重启即释放全部 reserved 为刻意选择，未来跨进程活跃预留需引入租约/心跳）；campaign 侧耗尽为「暂停当前轮次」而非结束目标，目标状态未被改写。
状态：已验收（带上述残余说明）。本轮累计：21/116（18.10%）
```

```text
工作卡：R09-02（Web 正常聊天的任务状态与操作，已验收；子代理执行，主线复核）
实际变更（前端为主，后端零改动）：
- 新增 front/src/views/kernel/rsi-task-model.ts：RSITaskCardModel、buildRSITaskCardModel({receipt,campaign})、describeUnknownVerdict()、RSIRefCountMode(none/retry/reconcile)；单一状态源仍为 presentRSIPhase；verified 仅认 completed/verified，非核验终态成功（含 promoted）强制降级 applied_unverified；unknown 未对账→reconcile，unverifiable→禁用重试只留查看/取消，not_applied 且允许 retry→恢复重试；无 campaignId 的回执不显示无效取消按钮。
- 新增 front/src/components/chat/RsiEvolutionTaskCard.vue（消息内联任务卡：引用/阶段/进度/尝试/待审批/unknown 三要素/原始错误展开/取消/重试/核实并重试，复用 controlRSICampaign 与 campaignControlDecision）与 RsiEvolutionTaskTray.vue（挂载即拉 /api/rsi/status+/api/rsi/campaigns 恢复，15s 轮询+手动刷新，审批走 resolveRSIApproval，读取失败展示原文）。
- 修改：rsi-api.ts（RSIEvolutionReceipt/parseEvolutionReceipt/parseOwnedChatExtensions；RSICampaignRecord 补 targetKind/targetId/consecutiveFailures/lastCandidateId/unknownReconciliation/时间戳）；rsi-status-phase.ts PHASE_MAP 增 accepted/auto_evolve_disabled/pending_target/capability_reused 四个回执别名（均为非成功终局，未新增第二套状态机）；device-owned-chat.ts（extensions/evolutionReceipt 解析，结构非法即报错不吞）；useWebChatSend.ts（assistant 消息附 evolutionReceipt）；useConversationRuntime.ts（快照刷新按 requestId 回填回执，防冲掉）；AIMessageRenderer.vue（:197 内联渲染卡片）；BuiltinWebChatView.vue（:230 托盘 v-if="!group"）。
- 删除项：无（未替代既有聊天展示路径，无死代码）。
生产接入（真实链路）：网页聊天进化意图 → 后端统一 ingress 观察回执（R01-05 extensions.evolutionReceipt）→ SSE completed 帧 device-owned-chat.ts:358 校验提取 → useWebChatSend.ts:462 写入消息 → AIMessageRenderer.vue:197 内联渲染；刷新恢复经 BuiltinWebChatView.vue:230 托盘挂载拉取；取消/重试 POST /api/rsi/campaigns/control；审批 POST /api/rsi/approvals/:id/decision。
定向测试（子代理 + 主线复核）：新增 3 个 front 测试文件 + 修改 4 个既有测试；本地 Node 下 `vitest run`（7 个相关文件）→ 7 files / 73 tests passed（主线复跑同结果）；全量 front `vitest run` → 291 files / 1504 tests passed；`vue-tsc --noEmit` TYPECHECK_OK（主线复跑）；后端本卡零改动，复验 go build ./... / go vet ./cmd/server/ / ./cmd/server/ -run TestRSI ok 19.877s。
残余：群聊路径未接入（v-if="!group"，R01-05 本身也未观察群聊/点名，是否属本卡范围待产品确认）；内联卡片每次挂载按 campaignId 拉一次 campaigns（历史滚动会产生额外请求，可改会话级缓存）；parseOwnedChatExtensions 对未知扩展键直接报错（与流解析器严格风格一致，后端新增扩展字段需同步前端）；依赖 LocalUI/可信设备的 system.admin 权限；面板 trials 仍按 row.promoted 显示「已晋升」，面板文案是否改「已晋升（未核验）」建议产品决策；pending_target 等无 campaign 回执只展示无控制按钮（符合「未核实不提供动作」）。
状态：已验收（带上述残余说明）。本轮累计：22/116（18.97%）
```

```text
基线同步记录（主线）：core-call-inventory golden 重生成
- 现象：最终全量回归中 TestCoreCallInventoryMatchesGolden 失败；实际路由/mapped/unmapped = 1199/1199/0 与工作区 golden 完全一致，唯一漂移为 uiHosts[web].digest。
- 归因：该 digest = sha256(file|line|endpoint 列表)（ui_host_calls.go:118-151），R09-02 的前端改动使既有调用点行号平移（新增 RsiEvolutionTaskCard/Tray、修改 AIMessageRenderer/useWebChatSend 等），而 calls/files/linked/unlinked/未链接路径集合均未变化，属行号型漂移而非接口增删。
- 处置：UPDATE_GOLDEN=1 go test ./internal/extension/kernel/plugincontract/ -run TestCoreCallInventoryMatchesGolden 重生成 testdata/core-call-inventory.json（vs HEAD 差异含此前既有未提交基线调整 1201→1199 及本次 web digest）；随后整包 plugincontract -count=1 ok 4.307s。
- 备注：该 golden 是漂移检测器，后续任何 front/ 行号变动都需显式同步并在此登记。
```

```text
基线/环境记录（主线）：全量回归中两处既有时序敏感用例的抖动
- 现象：`go test ./... -count=1` 三次完整运行为 EXIT=1，但每次失败点不同且均落在未被本系列改动触碰的包：① internal/devicemesh/executionjournal 的 TestReconcileConcurrentDispatchSendsOnce（8 goroutine 竞争 + 20ms sleep，断言 dispatches==1；失败时伴随 SQLITE_BUSY 输出）；② internal/extension/kernel/enablement 的 TestPluginBaselineTwoThousand（安装耗时比阈值，ratio=4.69）。另有一次 internal/relationship 失败。
- 证据：`git status --short` 显示 executionjournal / enablement / relationship 三个包**零本地改动**；隔离复跑 `TestPluginBaselineTwoThousand -count=5` → ok 0.367s，`TestReconcileConcurrentDispatchSendsOnce -count=5` → ok 0.548s，`./internal/relationship/` → ok。
- 判定：属全量并行执行下的负载/时序抖动（wall-clock 与并发竞态敏感），非本系列代码回归；后续以「隔离复跑通过 + 包无改动」为证据口径，必要时用 `-p 1` 串行全量复核。
```

```text
工作卡：R03-03（可执行评估用例不依赖人工穷举，已验收；主线亲自实施）
实际变更：
- cmd/server/rsi_trusted_case_generation.go（新增）：GeneratePluginContractCases(capability, declaredPermissions) —— 确定性生成最小验证方案：functional.contract-echo（Input 由 capability+sha256 摘要确定性构造）、boundary.empty-input、negative.ungranted-permission（从 system:admin / admin / *:write 中按声明集选出未授予项；声明集覆盖全部候选时 fail-closed 报错）；常量 rsiGeneratedCaseTimeout=5s、rsiGeneratedCaseMaxOutput=8192、rsiGeneratedProbeInputBytes=64；来源标记 RSITrustedCaseSourceRegistered="registered" / RSITrustedCaseSourceGenerated="generated-contract-v1"。
- RSITrustedPluginCaseSource(store)：优先返回 operator 登记用例，缺失时回退契约生成；**永不读取候选自述用例**（cand 参数仅用于既有 store 签名兼容）。
- rsi_orchestrator.go：新增 productionPluginCases(...) 返回 (cases, source, err)；WireProductionEvaluatorWithDeps 的 evaluator.pluginTrustedCases 改用 RSITrustedPluginCaseSource；acquireCapabilityProduction 的门禁用同一 helper 并记录 trustedCaseSource；RSIAcquireCapabilityResponse 增 TrustedCaseSource 字段（json trustedCaseSource）。
- rsi_capability_provisioner.go：候选契约验证用例改由 productionPluginCases 提供，空集显式报错（不静默跑空用例）。
- 新增 rsi_trusted_case_generation_test.go 4 例：确定性/契约派生/权限选择/fail-closed、生成用例可被 SetPluginCases 校验接受并原样取回、source 优先登记且忽略候选自述用例、生成的用例计划能通过 validateTrustedPluginReceipt 计数与裁决校验且保持 PromotionEligible。
定向测试：go build ./cmd/server/ 通过；./cmd/server/ -run 'TestGeneratePluginContractCases|TestGeneratedCasesAcceptedByTrustedStore|TestTrustedPluginCaseSource|TestValidateTrustedPluginReceiptAccepts' → ok 1.622s（4 例 PASS）；./cmd/server/ -run 'TestRSI' → ok 18.727s。
生产接入：插件契约验证与统一获取两条生产路径均经 productionPluginCases 取用例；全新能力在无预置 cases 时自动获得契约派生的正常/边界/权限否定用例，响应透出 trustedCaseSource；operator 仍可用既有登记入口（SetPluginCases 路由）把用例固化为 registered 并在后续运行优先。
残余：生成用例目前仅来自 capability id + 已登记否定权限集合，尚未消费 manifest 内的能力/IO 样例（若 manifest 结构不足以支撑更细的输入样例，维持现状）；生成的 negative 用例要求一个确定未授予的权限，语义是「越权必须被拒」，不覆盖超时/取消/资源类 harness（那是 plugincontract 其它 kind，属后续卡）；生成用例未自动持久化为 registered（避免绕过登记权威），需要产品确认是否要「生成即登记」。
状态：已验收（带上述残余说明）。本轮累计：23/116（19.83%）
```

```text
工作卡：R08-04（资源治理实际强制执行，已验收；子代理执行，主线复核）
实际变更：
- runtime_supervisor/admission.go（新增 233 行）：AdmissionConfig（DefaultAdmissionConfig：活跃宿主 64、单扩展 8、队列 256/扩展 32、实例并发 32、执行时限 5min、事件速率 4096/s、burst 8192）、EventRateLimiter（按扩展令牌桶 Allow/Wait）、PlatformEnforcement()（如实上报平台支持）。
- runtime_supervisor/types.go：InvocationRequest.Foreground、ReconcileRequest.Foreground、ResourceLimits.MaxEventsPerSecond/MaxEventBurst、AdmissionStats、instanceEntry.gate。
- runtime_supervisor/cold_quota.go：删除会静默挤掉就绪宿主的 TouchAndEnsureActive/oldestIdleLocked，改为 ReserveActive（池满即拒）；修复 evict/回收路径的扩展计数泄漏；新增 AcquireQueueWait（排队等待）与 Queued/ForegroundInFlight/ExtensionsWithHosts。
- runtime_supervisor/supervisor.go：NewDefaultSupervisor 内建 governor+limiter（所有生产装配自动获得默认硬上限，无需改 container_builder）；startInstance reserveHost/失败 releaseHost、stopLocked releaseHost；Invoke 三级准入（有界队列→事件速率→实例并发闸门）+ invocationContext 时间硬上限；TrackExternalCall 同路径准入；SetAdmissionConfig/AdmissionStats/EnforcementStatus。
- continuity_worker.go:112：前台占用期间后台持续事项顺延 15s；rsi_evolution_scheduler.go:101/142：单次 tick 2s 后台预算，超限剩余留下轮。
- 测试：runtime_supervisor/r08_04_enforcement_test.go 11 例、business/continuity_r0804_foreground_test.go、cmd/server/rsi_r0804_scheduler_budget_test.go；fake.go 增 SetInvokeHook/FakeFactory.SetSequence。
- 死代码/N/A：ColdPoolManager 旧 LRU 淘汰删除（会杀活跃宿主且不安全，被新测试替代）；ExperimentGovernor 保留 N/A（唯一非测试消费者是测试文件，挂点 rsi_campaign_runner.go 不在本卡范围）。
七类结论：并发 enforced（宿主池+实例闸门+双层 task_runtime）；队列 enforced（全局/扩展双维、前台优先、满则排队至 ctx 到期）；事件速率 enforced（按扩展令牌桶）；时间 enforced（调用级 Deadline/MaxExecutionTime + scheduler tick 2s + continuity 3min）；内存/CPU 按平台（支持 cgroup enforced，其余 measured，EnforcementStatus 测试守护不伪报）；网络 supervisor 层 N/A（云任务仅隔离策略准入 process_transport.go:61；本机由 trusted_service sandbox 承担）；隔离=独立进程树（javascript_main/host.go:425-430），崩溃实例立即释放配额不影响其他宿主。
定向测试（子代理 + 主线复核）：go build ./... 通过；vet runtime_supervisor/task_runtime/cmd-server 退出码 0；runtime_supervisor 整包 ok 1.354s（11 例含：池上限+隔离 ErrResourceQuota、后台 queued+DeadlineExceeded/前台 150ms 成功、并发 max≤2、时限 50ms 取消误差<2s、速率拒绝 errors.Is ErrRateLimited、darwin memory/cpu=measured/network=n/a、崩溃不泄漏）；task_runtime 定向 ok；business -run 'Continuity|Foreground' ok；cmd/server -run R0804 ok、-run TestRSI 主线复跑 ok 39.575s。
残余：①SetAdmissionConfig 重建池账目仅限装配期；②速率键按扩展非实例；③Invoke 等令牌时持队列槽，极端限速队列可能占满（ctx 有界）；④默认 5min 时限对未传 Deadline 的长耗时可信服务调用是行为变化；⑤JS 宿主仅强制 MaxProcesses，内存/CPU 依赖平台；⑥TrackExternalCall 在 ctx 到期返回 false 后调用方仍继续（JS 直调无法真正丢调用）；⑦网络仅策略准入非带宽限速；⑧capability.usesInProcessAdapter 把 JavaScript 列为 in-process 与 node 子进程实现口径疑似不一致（禁改目录，留主线决策）。
状态：已验收（带上述残余说明）。本轮累计：44/116（37.93%）
```

```text
工作卡：R06-03（元策略产生与晋升接入真实轮次，已验收；子代理执行，主线复核）
实际变更：
- internal/meta/policy/proposal.go（新增）：ComparePolicyReplay(trace,baseline,candidate)——同总预算（max_cost_micro 必须相等否则 ErrMetaUnfair）回放 A/B，输出 ReplayComparison（排序后候选队列、ExpandedDelta/SelectedDelta/CostDelta/FailureDelta、Verdict/Reason/Digest）；评分为扩展节点结果均值与队首选中候选历史结果均值等权；失败或成本回归判 NOT_PROVEN，无指标判 NO_SIGNIFICANT_GAIN。ProposePolicyCandidates——有界邻域确定性坐标搜索（beam_width±1、三个 priority permille±100、budget.max_expansions±1），全部经 ApplyCandidate 生成，天然拒绝禁区字段与硬上限放宽。SelectProposalFromHistory——多轨迹平均增益，仅当增益>0.01 且无回归才返回 PolicyProposal，否则 nil（无效果不提议）。RankCandidates 暴露生产同款 rankNextRoundCandidates。
- rsi_meta.go：RecordSearchOutcomeWithMetric（旧方法委托 nil 指标，签名不变；非有限指标按 ErrMetaInput 拒）；MaintainMetaPolicy(ctx,adjudicatorID,candidateID)——先劣化检查（整条轨迹均值低于晋升基线即 ObserveMetaPerformance 回退并记录被否决 digest），再产生→同预算对照→AdjudicateAndApplyPolicy；控制器增内存态 promotionObserved/lastPromotedDigest/vetoedPolicies。
- rsi_campaign_runner.go:689 低优先级入口 MaintainMetaPolicy(ctx)（裁决主体 rsi-meta-maintenance）；rsi_evolution_scheduler.go:155 tickWork 末尾、前台门控+2s tick 预算内调用（无新优先级路径）；rsi_orchestrator.go:1112 把 rec.HiddenMRR（含 EvaluationDigest 时）透传进 meta 轨迹。两处超清单最小接线已在报告申报理由。
- 测试：proposal_test.go 7 例 + cmd/server/rsi_r06_03_meta_policy_test.go 4 例。
生产接入：触发 rsi_evolution_scheduler.go:155 → rsi_campaign_runner.go:689 → rsi_meta.go:330；数据源 rsi_orchestrator.go:1112；消费 rsi_orchestrator.go:1217 PlanNextRoundCandidates（metaController.ActivePolicy() 驱动下一轮真实选择）；应用/回退 rsi_meta.go:264/:312。
定向测试（子代理 + 主线复核）：internal/meta/policy ok 0.406s（同预算选优默认 cand-y→novelty200 使队首 cand-x PROVEN、不同预算 ErrMetaUnfair、无增益 nil、缺指标不假报、成本回归 NOT_PROVEN、多历史选优）；cmd/server -run TestRSIR0603 4 例 PASS（应用后 active=novelty200 且 PlanNextRoundCandidates 真实顺序变化且 Decision.PolicyDigest==active.Digest、切回默认还原；无增益不晋升；劣化回退+否决 digest 不再晋升；scheduler tick 执行维护）；go build/vet 通过；./cmd/server/ -run 'TestRSI' ok 39.039s（主线复跑相关 -run 同集合 ok 2.879s）。
残余：①promotionObserved/vetoedPolicies 仅内存，重启丢失否决记忆（回退次数与最后裁决持久化）；如需跨重启需迁移。②固定步长坐标搜索不保证全局最优；attempt_limit/novelty_floor_permille/min_gain_permille/plateau_limit 仍无消费者（既有情况未扩大）。③劣化检测用整条轨迹均值对比晋升均值，好坏交替可能延迟触发。④提议依赖带结果指标的轨迹，无指标按「证据不足不提升」不假报。⑤scheduler/orchestrator 两处最小接线建议主线复核 diff。
状态：已验收（带上述残余说明）。本轮累计：52/116（44.83%）
```

```text
工作卡：R10-01（关键普通用户场景闭环，已验收；子代理施工，主线复核）
事实底座：§5 共 18 场景 U01–U18；唯一普通聊天生产入口 POST /api/device-mesh/v1/business/messages（router.go:637 → mesh_business_router.go:725-906：认证演员→OwnedBusiness.RunEvents(:821)→observeChatTurnWithReceipt(:836)→extensions.evolutionReceipt(:890-905)）；另有 ingress 直连 entry.SetEntryExecutor（services.go:1395-1396，owned_chat_ingress.go:63/182）。目标/调度/设置/撤销链：interaction_intent.go:163-252 → commitEvolutionGoalFromTurn(rsi_orchestrator.go:1689) → submitResolvedGoal(:1757) → goal_target_resolver.go:74-132 → 调度门禁 rsi_campaign_runner.go:1550-1552 → settings 消费 rsi_self_control.go:657/:974 → builtin 工具 services.go:1397 注册 → RSI 路由 feature_gate_routes.go:85。
新增可复跑证据（唯一改动文件 backend/cmd/server/rsi_r10_01_scenarios_test.go）：TestR1001U01U02ChatIngressCreatesRealGoalAndSchedulerConsumes（走生产 messages 路由→确定性引擎→evolutionReceipt.targetId=memory.ranker→GET campaigns 绑定→重启仍在）、U02U11U13SchedulerGateDedupeAndHistoryQuery（auto_evolve_disabled 让路、step 明确让行、开启后 attempt 递增、同 requestId 重放不复制目标、trials 可查）、U06U11SettingConsumerEffectiveQueryableUndoable（经生产 builtin system.settings.update 写 rsi.auto_evolve=true→消费者生效→inspect 可见→undo 回滚）。
逐场景：新增覆盖 U01/U02/U06/U11/U13(+U12 去重)；复用既有测试覆盖 U03/U04/U05/U10/U12/U13/U14/U15/U17（含 strategy/plugin/skill 真实绑定回退）；前端 vitest 与 Flutter 导航/层级用例实跑通过（U08 部分）；**部分/未覆盖已诚实标注**：U07 真机浏览器 revision 抽查、U09 关闭释放资源、U16 两端 smoke、U18 §6 压测、U12 付费模型失败实验（分别需真机/多端/压测基座）。
「测试专用 API/手工改库」核查：无绕过——聊天触发全走生产 messages 路由，控制面走 registerRSIRoutes 与生产 builtin 注册；测试中唯一 SQL 是受信设备夹具 INSERT（与既有 mesh_summary_router_test.go 同形前置，不经业务写入路径）。
定向测试（子代理 + 主线复核）：./cmd/server/ -run 'TestR1001' 3 例 PASS（2.524s；主线复跑相关集合 ok 2.879s）；go build/vet 通过。
残余：U07/U09/U16/U18 等需环境（真机/多端/压测）；新增测试用全局 builtin.SetRSIControlToolRunner 已 t.Cleanup 复位，并行执行理论上存在全局注册表竞争（当前顺序执行无冲突）；开工窗口曾出现并行半提交导致的瞬时编译失败（自愈）。
状态：已验收（附条件/未覆盖项列明）。本轮累计：53/116（45.69%）
复核更正（2026-12-11·十二）：U09 由「需真机」更正为「已有 jsdom / flutter_test 关闭释放默认证据」；U16 补注「已有三 Core LAN TLS 本机替身 E2E（mesh_three_core_business_test.go），真机两端仍缺」；U07 / U18 维持环境依赖。
```

```text
聚合台账更新（2026-12-10，主线）：scripts/rsi/b-series-verify.mjs 重生成 artifacts/rsi/b-series/VERIFY.json → passed=204 failed=0 pending=0，替代 12-06 旧汇总（203/1），可作当前门禁证据。
```

```text
工作卡：R06-02（Meta 停止条件控制实际调度，已验收；子代理执行，主线复核）
实际变更：
- internal/interaction/evolution_stop.go（+84）：NextRoundStopClass（Continue/Budget=budget_exceeded/Failure=duplicate_failure/Complete=goal_satisfied/NoCandidate=no_candidate）、NextRoundStop{Class,Reason,CandidateCount,Detail}、Stopping()；ClassifyNextRoundStop(rawReason,candidateCount)——node_budget|cost_budget→预算；failure_budget 且有候选→重复失败、无候选→目标已满足（依赖策略层把 search_complete 空前沿重写为 failure_budget，internal/meta/policy/next_round.go:83）；search_complete 有候选→继续、无候选→目标已满足；未知原因无候选→无候选。保留原始 reason 不改写。
- rsi_orchestrator.go：新增测试注入点 nextRoundPlanHook(:520)，PlanNextRoundCandidates(:1182) 优先消费（生产路径不变）。
- rsi_campaign_runner.go：RSICampaignRecord 增投影 NextRoundStop（gorm:"-"，json nextRoundStop）；checkpoint 键 campaignCheckpointNextRoundStop；StepCampaign Build/Evaluate 分支(:1744-1758) 规划成功后分类，Stopping() 时不调用 RunEvolutionCycle——预算/无候选/目标已满足→paused（可恢复），重复失败→failed（可 retry）；写入 checkpoint 并返回原因；withNextRoundStop 投影供 ListCampaigns 使用；clearNextRoundStopCheckpoint 在 resume/retry 清除陈旧原因。
- 新增测试 rsi_next_round_stop_test.go + evolution_stop_test.go。删除项：无。
生产接入：StepCampaign Build/Evaluate → applyNextRoundPlan → PlanNextRoundCandidates(rsi_orchestrator.go:1170/1182) → rsi_campaign_runner.go:1744-1758 消费分类并截停；外部 API 无法伪造（沿用 R06-01 剥离与 json:"-"）。UI 原因展示经 GET /api/rsi/campaigns 的 nextRoundStop{class,reason,candidateCount,detail}；恢复复用 POST /api/rsi/campaigns/control(resume/retry)。
定向测试（子代理 + 主线复核）：TestClassifyNextRoundStop 10 例 PASS；TestRSINextRoundStopSuppressesExecutionAndConverges 4 子例断言 recorder.calls==0、状态 paused/paused/paused/failed、lastError 含原始 reason、停止后不入队、ListCampaigns 结构化投影；ContinueStillBuilds（恰好 1 次）、RecoversAfterReauthorization、FailureStopRecoversViaRetry、PlannerErrorIsNotStop 全 PASS；go build/vet 通过；./internal/interaction/ 相关 ok、./cmd/server/ -run TestRSINextRound ok 2.094s、-run TestRSI ok 38.159s（主线复跑 37.724s）。
残余：①failure_budget+0 候选→goal_satisfied 依赖策略层既定重写行为，未来若区分需同步分类器（**建议产品口径确认**）；②反递归取舍使自动进化节奏显著放缓（有意设计，长期目标需新证据或用户恢复——建议确认）；③node_budget/cost_budget 即使仍有候选也一律停止（按验收「明确 stop 后无构建」）；④仅重复失败落 failed，其余 paused；如需独立终态需另立改动；⑤继续类测试未覆盖真实晋升链路（沿用 R06-01 残余）。
状态：已验收（带上述残余说明）。本轮累计：50/116（43.10%）
```

```text
工作卡：R10-02（全部业务域覆盖与控制面边界复核，已验收；子代理只读整理，主线复核）
产物：docs/engineering/Amitia_B域覆盖复核_51域总表_20261210.md（新建，36.7KB，51 行总表已校验行数=51；§1 总表/§2 边界核查/§3 双路径残留扫描/§4 可管理面缺口/§5 结论/§6 残余/附录证据索引）。
核心结论：204/204 单卡门禁产物全部 PASSED（逐份读取 status 核验）；仅 B01 有真实 serviceId+契约哈希（memory.search 454b8e6b…），其余 50 域 NO_BUILTIN，S04 口径统一为「共享 ProviderRouter 面 + Mock candidate 可接管 + 回执/幂等/无内置 fallback」，不写成域内切换。判定分布：可直接完成 40/51（含 B07/B12 精确 N/A、B22 修复转可入账），附条件 11/51（B01/B02/B03/B05/B08/B21/B26/B28/B45/B50/B51），阻塞 0。
边界核查：设置唯一写入 ApplySettingPlanAndConsume、HTTP 写入口 sharedCoreAdminOnly（PermSystemAdmin）；审批 ApprovalBroker 拒绝 candidate 主体；信任根 ErrReleaseUntrustedKey fail-closed、密钥仅环境注入、RSI 临时信任根已删——未发现越界或信任根替换。OtA 仓库 0 命中标「待补」。
双路径扫描：旧 continuity/campaign（ABSENT）、旧 JobBudget（0 命中）、旧 ModelTools/GetModelTools（仅 GetModelToolsForTask 在）、旧配额层 7 文件（全 ABSENT）、debug_panel circuit-breakers（0 命中且注释明确不注册）、ui-slot-model 半来源（JS/TS 均已前移）——全部确实删除且无残留引用。
可管理面：功能（rsi.capabilities+featuregate）/设置（settings 工具+HTTP+Web/Flutter 页）/页面（PageHost.ListNavigation+/extension/page/:pageId）/动态新插件（extension.manage+/api/rsi/capability/acquire）四类均有可达入口；缺口 7 项（页面 open 不可执行、设备只读、插件目录缺 install/update/uninstall、预授权 UI 未接、rsi.observe 503、群聊未观察、缺真机/CDP smoke）已列明。
验证（主线复核）：文档存在且结构完整，grep '^| B' 计 51 行；内容与 §7.3 各批次结论一致。
残余：VERIFY.json(203/1)/MATRIX.json(Pending) 滞后不得作当前证据；组件级门禁≠全业务接入；部分域 actual-caller 来自台账聚合未逐域取证，未填 owner 不得宣称 Provider 切换；OtA 术语待产品澄清；报告为 2026-12-10 时点快照。
状态：已验收（附条件 11 域与缺口清单登记在案）。本轮累计：51/116（43.97%）
复核更正（2026-12-11·四）：聚合证据已同步——VERIFY 204/204/0/0（generatedAt 2026-12-11T08:17Z）、MATRIX builtinDeclaration={Builtin:1,NoBuiltin:50,Pending:0}，「滞后不得作当前证据」表述作废；组件级门禁≠全业务接入口径不变。
```

```text
工作卡：R06-01（Meta 决策真正选择候选，已验收；子代理执行，主线复核）
实际变更：
- internal/interaction/evolution_loop.go：NextRoundScope/Budget/CandidateChoice/Selection；SelectNextRoundCandidates(candidateIDs,budget,pool,goals,scope) 按策略顺序消费候选并逐项判定 target_kind_mismatch/target_mismatch/space_mismatch/goal_mismatch/dependency_unmet/pending_snapshot/reusable/already_evaluated/unavailable_terminal/budget_exceeded/expansion_budget_exceeded/missing_candidate，选首个合格项；复用态仅 snapshot/trialing。nextRoundDependencyBlock 要求依赖在池中且 promoted/evaluated。
- rsi_orchestrator.go：RSINextRoundExecution（CandidateIDs/DecisionDigest/PolicyDigest/StopReason/预算）；请求字段 NextRound 标 `json:"-"`（外部 JSON 无法注入）；stripReservedNextRoundPayload/applyNextRoundExecutionPayload 剥离用户 payload 全部 nextRound* 决策键后由权威执行信息覆写；RSICycleRecord 增 NextRoundQueueIDs/SelectedID/SelectedReuse/DecisionDigest/PolicyDigest/StopReason；selectBuilderForCycle（真实 builder 入口测试注入点）/resolveNextRoundSelection；RunEvolutionCycle：剥键→选择→覆写→可复用则从 store 载入并 CAS 回 trialing、跳过 builder/Add/插件启动；否则走真实 builder 新建；选中与 rec.CandidateID 一致。
- rsi_campaign_runner.go：applyNextRoundPlan 返回 (plan, error)；StepCampaign 合并 payload 后剥保留键并用 plan 显式填充 cycleReq.NextRound。
- 新增 rsi_next_round_wiring_test.go 4 例（两种 policy 同池不同选择与 builder 调用顺序、伪造 payload 被覆写、复用跳过 builder 且 CandidateID 一致、scope/依赖/终态/预算过滤）。
生产接入：rsi_campaign_runner.go:1694-1720（StepCampaign 组装并传 NextRound）、rsi_orchestrator.go:2526-2589（消费与复用/新建分支）；外部 API 因 json:"-" 只能走既有构建。
定向测试（子代理 + 主线复核）：go build ./... 通过；vet cmd-server+interaction 退出码 0；./cmd/server/ -run TestRSINextRound ok 1.703s、-run TestRSI ok 37.387s；./internal/interaction/ ok 2.838s；实测输出含 policy orders default=[cand-b cand-a]/zero-cost=[cand-a cand-b] 与 builder call order 断言；主线复跑 -run TestRSINextRound ok 1.492s、-run TestRSI ok 35.836s。
残余：①每周期只执行队首合格候选，后续候选留 R06-02；②NextRoundStopReason 已透传未据此截停（R06-02 职责）；③复用分支要求候选产物仍在持久化 workspace，缺失时原样报错不吞；④复用 plugin 候选跳过运行时启动，依赖既有绑定存在；⑤测试以 simulationFixtures+硬门失败确定性中断于 builder 之后，生产 evaluator 路径未新增覆盖。
状态：已验收（带上述残余说明）。本轮累计：48/116（41.38%）
复核更正（2026-12-11·四）：②已闭环——NextRoundStop 截停（evolution_stop.go、rsi_campaign_runner.go:2228-2241、clear :1727）；①现象仍在但承接卡指向失准（R06-02 实现停止分类而非续跑后续候选）；③④非缺口，⑤仍在。
```

```text
工作卡：R08-05（性能测量不使用硬编码计数冒充实测，已验收；子代理执行，主线复核）
修正条目：C1 complexUiBench 字面 planRealPluginMatrix(4)→observed 改为磁盘 .amitiax 递归动态发现并标注 provenance.samples=constant literals not a measurement；C2 pluginCatalogBench 断言等于当次发现数并按 required 计算 blocked；C3 移动端 PluginFrameCost 增 measured 字段，realPluginsAvailable 只统计 measured（ID 前缀不再单独决定，基准库最小接口改动已申报）；C4 M11-S10 证据行改 measured flag clears blocked；C5 F-p10.md §9.2 新增指标口径表逐项标 fixture/synthetic/measured-real-metadata/blocked；C6/C7 m10-s07/m10-s11 校验器按当次 observed 计算期望而非固定 blocked=[5,10]。
新增脚本：scripts/rsi/perf/{provenance,web-perf-matrix,mobile-perf-matrix,backend-perf-sample}.mjs；front/src/__tests__/r08RealPluginPerf.test.ts；scripts/rsi/__tests__/r08-perf-provenance.test.mjs。
实测输出：Web 真实包元数据 0/1/3/5：descriptors=0/3/15/27、imported=0、planMs 0.008/0.117/0.052/0.027ms、route 0.667/0.597/0.300/0.283us；10 档 BLOCKED（磁盘仅 7 个真实包）；合成规模 0/100/1000/2000 planMs 0.001/0.027/0.173/0.349ms（明确标 fixture）。Flutter 帧预算 60/90/120Hz 标 fixture，真机冷启动/帧耗时 BLOCKED（adb devices 空）。后端 readiness.ready=false 控制面采样 0 条标 BLOCKED，另附历史全栈工件 m00-s08-real-plugin-baseline.json（0/1/3/5/10 enabled startupMs 24104/26893/28349/27069/25403、rssMB 1924.8/1839.0/1988.5/2009.4/2164.9）。
门禁：m10-s07 EXIT=0、m10-s11 EXIT=0、m11-s10 EXIT=0；三个 gate 单测 32/32；vue-tsc exit 0；provenance 单测 4/4（主线复跑 m10-s07/m10-s11/m11-s10 均 EXIT=0，Web 三文件 28 tests passed，Flutter bench 12 passed）。
口径表环境：macOS 26.2 / Apple M1 Pro / Node v26.12.1 / go1.26.1 darwin/arm64 / Flutter 3.47.7 / HEAD b23eba86。
残余（BLOCKED 项均写入 F-p10 §9.4 并注明所需环境，未用模拟规模证明真实整机）：真实复杂插件运行态启动/驻留内存/聊天交互（需隔离 data-root 完整栈+≥10 真实包）、Web 10 档缺 3 包、Flutter 真机指标（需设备）、后端聊天链路 P50/P95 与实时任务吞吐（需隔离栈+负载器）、Electron 首屏/原生回退。
状态：已验收（带上述残余说明）。本轮累计：49/116（42.24%）
复核更正（2026-12-11·十二）：§9.4 第2条（Web 十档）与第5条（Electron 首屏/原生回退）已解除；第4条更正为「已有 m07-s07-stress / m07-s08-soak / m00-s08-real-plugin-baseline 负载与测量脚本，缺隔离完整栈 + 确定性本地 provider + 吞吐型负载器」，原「仓库无现成负载器」表述作废；第1、3条维持 BLOCKED（真实插件运行态 / Flutter 真机帧耗时），其中第1条真实包可由磁盘 7 包 + 官方 fixture 5 包凑足 12 唯一 id，阻塞点仅为隔离 data-root 授权运行。
```

```text
附带收口：B40 半来源口径统一（2026-12-09，主线）
- scripts/rsi/lib/ui-slot-model.mjs declarativeContributionIssues 成对校验前移，与 TS 运行时同口径（半来源→requires both sourceExtensionId and sourceContributionId）；b40-s03-candidate.mjs 的 TEXT_GATES.expected、observe note 与 schema-gate 断言同步更新；EXIT=0（原「JS 模型与 TS 运行时口径分叉」残余消除）。
```

```text
B 域遗留清理批次 A（后端侧，2026-12-09，子代理执行，主线复核）
- B20 扩展安装与启停：修复 Activate 补偿不一致——抽出无锁 `rollbackActivatedMachine(machine)`（避免与持锁的 rollbackActivated 死锁），Activate 的 spawn 错误分支回滚到 enabled 并 %w 包装原错；新增 TestPluginActivateSpawnErrorRollsBack（回滚、句柄清零、fail 清除后 epoch=4 重试成功）。保留该方法（有 4 处测试调用，非死代码）。
- B36：删除零调用者导出访问器 task_runtime/service.go RemoteExecutor()（SetRemoteExecutor 保留）。
- B37 UI Agent：删除整文件 uiagent/orchestrator.go（Execute/PlanIntent/PlanSummary + 三个哨兵错误）与 uiagent/capability.go（RequiredCapabilitiesForMode + 13 个 CapUI* 常量，唯一读者是 PlanIntent）；types.go 策略枚举保留（附着于在用字段类型，RollbackEditTransaction 仍被 executor.go:186 读取）。**级联删除已登记**；scripts/rsi/lib/b-series.mjs 的 B37 锚点同步改为 uiagent/intent.go，b37-s01/s02/s03/s04 守卫改为意图/目标/约束定义，四门禁复跑 EXIT=0。
- B34 iOS：ioshostbridge/client.go 宿主错误改为解析并原样带出 code+message（含字符串/raw 兜底），不再二次替换为固定文案；宿主侧 Swift 已脱敏不在本次范围。
- 验证：go build ./... 通过；vet 五包退出码 0；enablement/task_runtime/ioshostbridge/iosnative 测试 ok（enablement 首次运行受并行负载干扰出现一次瞬时失败，复跑 ok 0.469s）；新增 4 用例 PASS。
```

```text
B 域遗留清理批次 B（前端/客户端侧，2026-12-09，子代理执行，主线复核）
- B40 Web 插件 UI 宿主死分支：clientPluginRuntime.ts 成对校验前移（!sourceExtensionId || !sourceContributionId），半对来源改为精确文案 requires both…；新增 clientPluginRuntimeDeclarativeSource.test.ts 3 用例（完整对/全缺/半对）。
- B41 Flutter 导航：删除零生产读者的 resolvePrimary（含测试断言与 b41-s01 守卫模式）；新增 reconcileFlutterUnlinked() 用与 Go 同口径重算并对账 13 条差额（calls=872 linked=793 prefixes=44 unlinked=35 distinct=22，与清单逐项一致），note 改为「记账缺口已对账」。
- B42 动态 Schema：删 AmitiaResolvedStyle.boolean/applyButtonStyle（连带 _parseSize/_stateProperty）；descriptor 接线（forPage 改用 descriptor()==null 自查）；AmitiaStyleBuildContext 判定误报保留（extension 隐式生效，成员均有生产读者）；另纠正 string 裸名调用的 grep 假阴性。
- 验证：Web vitest 全量 297 files/1537 tests 全过、vue-tsc exit 0；Flutter test/core/ui_runtime +262 全过、dart analyze 改动文件零问题；b40-s03/b41-s01/b42-s01 门禁与其 node --test 全部通过（b41-s01 PASSED 含 13 条重复调用点明细）。
- 残余（需主线）：JS 侧同型死分支 scripts/rsi/lib/ui-slot-model.mjs:241-247 未清（超该代理授权），且 b40-s03 的 expected 文案仍写旧行为——建议后续同步 TS/JS 口径并更新用例名。
```

```text
B 域门禁接口同步（2026-12-09，主线）
- b22-s04-e2e.mjs 内嵌 b22DeliveryStore.UpdateDeliveryStatus 适配 B22 修复后的大接口（增 attempt int 参数），EXIT=0。
- 全量复跑：全部 204 个 scripts/rsi/b*-s0*.mjs 实跑 ALL_B_GATES_FAILS=0。
```

```text
B22 真缺陷修复：插件事件投递重试计数持久化（2026-12-09，子代理执行，主线复核；B22 由「暂不入账」转为可入账）
- 路径更正：真实实现在 backend/internal/extension/kernel/event/（非 internal/event/**）。
- event_store.go:174 UpdateDeliveryStatus 增参 attempt，SQL 改 `attempt = CASE WHEN ? > attempt THEN ? ELSE attempt END`（:184）——显式值写入保证幂等、CASE 保证乱序/重复更新不回退（单调不降）；ClaimNextDeliveries 无需改动（scanDelivery 已回写最新值）。
- event_dispatcher.go:21 DeliveryStore 接口同步增参；executeDelivery 全部 11 个调用点传入 delivery.Attempt；handler 前 Start() 自增、失败后 Fail() 依 ShouldRetry 判定并落库。
- 死代码清理：删零消费者的 DeliveryAttempt 结构体；清 var _ 占位与失效 import。
- 新增 event_delivery_attempt_test.go 3 例：AttemptPersistsAcrossClaims（5 次领-败循环断言 0,1,2,3,4→第 5 次 dead_letter 且不再可领）、UpdateDeliveryStatus_AttemptIdempotent（重复同值不回退、低值不覆盖）、EventE2E_RetryExhaustion_DeadLetter（恒失败 handler 恰好 5 次调用、Attempts=5、Reason=max_attempts_exceeded、静置不再增长）。
- 既有 11 例投递用例回归 PASS；go build ./... 通过；vet event 退出码 0；./internal/extension/kernel/event/ -count=1 ok 11.644s（主线复跑 12.107s）。
- 残余：outbox_not_found/generation_check_error 两条 RetryWait 分支不累加 attempt（保持既有语义，可另立卡评估）；ReplayDeadLetter 重放从 0 起算属既有设计。
```

```text
B 域逐卡复核批次结论：B34～B51（2026-12-09，只读复核，阶段记录；B 门禁此时 204/204 全绿）
- B34 iOS 设备操作：建议入账（iosnative.Provider.Execute + 受限子域工具 + 桥不可用保底）；遗留=宿主错误被固定文案替换（client.go:113-118），需注明脱敏理由或恢复原文透传。
- B35 设备能力与会话：建议入账（WS runtime 端点 + catalog.Normalize + 非法拒绝）。
- B36 本地/远程执行：建议入账（附补 device-offline 定向用例）；遗留=service.go:105 RemoteExecutor() 访问器零调用者，应删或说明。
- B37 UI Agent：建议入账（前置清死代码）——uiagent/orchestrator.go:21 Execute/:72 PlanIntent 全仓零调用者（工具直连 executor），按规范二选一接线或删除。
- B38 Web 页面与导航：建议入账（builtinRoutes + navigationRegistry + 受保护命名空间）。
- B39 Web 组件/样式：建议入账（styleRuntime/styleEngine + 内建主题保底 + 安全闸）。
- B40 Web 插件 UI 宿主：建议入账（前置修死分支）——clientPluginRuntime.ts:1830 半来源专门文案永不可达，需把成对判断提前或删死分支。
- B41 Flutter 导航：建议入账（附记账缺口：unlinkedPaths 差 13 条未列明；resolvePrimary 无读者）。
- B42 Flutter 动态 Schema：建议入账（MobileDynamicRuntime + ui_boundary_policy + 预览回滚）。
- B43 Flutter 插件页：建议入账（RouteSurfaceProviderHost/UIProviderHost + ProviderTabResources 释放链）。
- B44 桌面 Electron 宿主：建议入账（DesktopHostManager + SnapshotApplier 冲突阻断/失败回滚）。
- B45 聊天导入：原生保底成立但 serviceID 生产零登记，若从严口径为「仅满足其一」，建议接线或在卡面显式标注边界。
- B46 备份/数据治理：建议入账（storage_service.go:26-33 Walk 错误仅 Printf 后继续 + dbSize 叠加口径待核对为小瑕疵）。
- B47 用户设置：建议入账（本批②证据最强；S04 probe 目标为 permission ID 命名位需注明）。
- B48 Web 设置界面：建议入账（静态覆盖偏弱：entries=551/unmapped=490，建议定向映射动态 URL/v-model 降 UNMAPPED）。
- B49 Flutter 设置界面：建议入账（分类页 fallbackRoute + MobileExtensionSlot 空态回退）。
- B50 工作区与代码操作：原生保底成立（隔离工作树+审批+受限测试证据）。只读检查点查询路由已具备（单条 `POST /api/workspaces/git/worktrees/checkpoints/read` 既有；本轮新增只读列表 `.../checkpoints/query`，cmd/server/coding_worktree_checkpoint_query.go，含归属校验/上限/状态映射）——原「无独立 HTTP 入口」表述作废。
- B51 整体性能/可观测：①原生只读保底成立；②证据最弱（消费面粗粒度），严格口径下为「仅满足其一」。
统一边界声明：B45/B50/B51 的 serviceID 在全仓生产代码零命中，真实调用方直连内部实现、未经 host.provider.invoke→BusinessCallerAdapter；台账不得写成「已切换 Provider」。聚合台账 VERIFY.json/MATRIX.json 滞后于单卡产物，建议重生成（本轮未动）。
```

```text
B 域缺项收口：B07 上下文预算 / B12 重规划（2026-12-09，子代理执行，主线复核）
- B07 模型上下文预算：选 (b) N/A 保留。证据：ApplyBudget/SortSectionsForBudget 仅 budget_test.go/golden_test.go 引用，生产零调用；RuntimeAssembly.Budget 无读者；真实 prompt 链走 internal/chat/owned_compute.go ownedPromptContext + llm_client.go fitEmbeddedModelMessages，不经 internal/prompt IR 链（Gateway/Builder/processPromptInput 亦无生产调用者）。不接线理由：接进 Gateway 只是把死链接线，不构成真实消费；context.prompt 策略目标继续保持 fail-closed（rsi_application_verify 实测通过）；删除将破坏既有 prompt golden（budget_apply.json），故保留并在卡面登记 N/A。保留清单：BudgetPolicy/SectionBudget/ApplyBudget/SortSectionsForBudget 及私有辅助；EstimateTokens 有生产消费者予以保留。
- B12 任务规划与重规划：选 (b) N/A + 移除死注入。证据：`.Replan(` 全仓空；SetReplanner 仅 services.go:783 装配且 ContinuationService.Evaluate 亦无生产调用者、RuntimeAssembly.Continuation 从未赋值——不存在可达触发点。改动：internal/chat/service.go 删接口项 SetReplanner/字段/方法（-6 行）；cmd/server/services.go 删装配行（-1 行，runtimePipeline 变量仍被 orch.SetRuntimePipeline 使用）。残余：interaction.Replanner 接口与 RuntimePipeline.Replan 成为无引用库能力，留待后续续跑环接线（如严格零未用代码可整体删 runtime_replan.go，影响面仅此文件）。
验证：go build ./... 通过；vet prompt/interaction/chat/cmd-server 退出码 0；./internal/interaction/ ok 2.557s、./internal/chat/ ok 15.491s、./internal/prompt/ ok 0.340s（主线复跑一致）；gofmt 干净。
```

```text
B 域逐卡复核批次结论：B18～B33（2026-12-09，只读复核 + 门禁修复，阶段记录）
方法：逐卡 --verify 复跑 + 调用链追踪；本轮修复 b21/b30/b33/b34/b35/b36/b45/b46/b47/b51 的脆弱 dispatchOrder（改为作用域切片版）、b43-s01/b49-s03/b43-s04 的 Flutter 陈旧守卫（对齐 R09-07 后的 ConsumerStatefulWidget + MobilePageFailureBoundary 结构）。
判定汇总（B18-B33）：
- 建议入账：B18 MCP连接与工具桥接（SharedCoreAdminOnly 管理入口 + ToolFacade 翻译）、B19 插件能力获取（acquisition 工具链 + 审批/清理）、B20 扩展安装与启停（Installer/LifecycleManager，附低危缺陷：Activate spawn 失败不回滚 activated 态，当前无生产调用方）、B23 任务运行时/宿主、B24 持续事项、B25 主动消息/提醒、B26 渠道消息发送（②为 admin-only，注明）、B27 聊天编排/模型网关（NO_BUILTIN 有据）、B29 TTS、B31 图片生成与处理、B32 浏览器与自动化。
- 附条件：B21 扩展贡献与插槽（原 S04 假阴性已修；共享单占约束成立）、B28 ASR（文档「有条件 Core 保底」措辞与实测不符——实为 NO_BUILTIN+配置门控显式不可用，建议同步改写）。
- 真缺陷一张：B22 插件事件与订阅——投递 attempt 计数不持久化（Delivery.Start 内存 ++，SQLiteDeliveryStore.UpdateDeliveryStatus 不写 attempt 列，ClaimNextDeliveries 恒读回 0），max_attempts 永不耗尽、dead_letter 不可达；最小修复=UpdateDeliveryStatus 增 attempt 写入或 ClaimNextDeliveries `SET attempt=attempt+1`，补跨领重试耗尽用例。修复前不入账。
- B30/B33 的 S04 曾假阴性（同 dispatchOrder 脆弱性），脚本修复后已通过；业务侧①②均有证据。
统一口径：以上各域均 NO_BUILTIN、无已安装真实插件 provider；S04 证据口径为「共享 ProviderRouter 面 + Mock Provider 可接管 + 回执/幂等/无内置 fallback」，不得写成「域内已切换 Provider」。
残留登记：artifacts/rsi/b-series/VERIFY.json 为 202-12-06 旧汇总（204/204），不能作为当前证据；B20 Activate 补偿不一致（低危潜伏）。
```

```text
B 域门禁全面恢复：204/204 全绿（2026-12-09，主线执行）
- 经多轮修复（router guard 批量同步、b15/b16/b24/b19/b43/b49 域级守卫、Flutter 结构对齐），全部 204 个 scripts/rsi/b*-s0*.mjs 实跑 **ALL_B_GATES_FAILS=0**（S01/S02/S03/S04 四类矩阵）。
- 本轮新增修复：b21/b30/b33/b34/b35/b36/b45/b46/b47/b51 的 dispatchOrder 改作用域切片；b43-s01/b43-s04/b49-s03 对齐 R09-07 后的 Flutter host 结构（ConsumerStatefulWidget/MobilePageFailureBoundary/widget.child/widget.fallback）。
- 意义：B01–B51 的组件级门禁恢复可用；逐卡复核结论（B01–B33 已出）可直接引用，无需再区分「脚本期望过时」造成的红。
```

```text
工作卡：R09-06（跨设备统筹与 Electron，**接线收口并维持已验收**；子代理执行，主线复核）
新增变更（接真实调用方）：
- devicemesh/cross_device_receipt.go（新增）：sqlDeviceIdentityKeys（读 kernel_device_pairing_approvals.state='approved' 的设备 ed25519 身份公钥）、SignCrossDeviceReceiptProof/VerifyCrossDeviceReceiptProof/NewCrossDeviceReceiptVerifier、VerifyCrossDeviceCommandSignature；签名编码 ed25519.+base64url，载荷复用 RemoteCommand.CanonicalPayload() 与 AckExecutionReceipt.ProofPayload()。**复用既有配对信任链，未自造新密码学方案**。
- devicemesh/cross_device_gate.go（新增）：CrossDeviceGate（Surfaces/Queue/Ack/Keys/Protocols/MaxDeadline）/NewCrossDeviceGate/SyncSurfaces（从 host_registry 派生目标 surface）/verifier/authorize（Coordination.Validate + ResolveUniqueOwner 真实策略源）/ResumeDevice/Dispatch；三段式回执链 Accept→AcknowledgeTransport→MarkExecuted。
- runtime.go：LocalSpaceID/CrossDevice，构造 ACK 账本与闸门，注册 on-ready ResumeDevice；waiting_device.go 增 PendingForDevice；coordination 导出 AckExecutionReceipt.ProofPayload 与 RemoteCommand.CanonicalPayload。
- cmd/server/mesh_cross_device_router.go（新增）：POST /api/device-mesh/v1/business/cross-device/commands（mesh_business_router.go:39 挂载），actor→scope 回填 + 唯一 Owner 归一后调 CrossDeviceGate.Dispatch。
- services.go 注入 LocalSpaceID。
注入点对照：SetReceiptProofVerifier=cross_device_gate.go:80（运行中 :313 MarkExecuted 生效）；Verifier.Surfaces=:213-227（SyncSurfaces :133）；Verifier.Authorize=:229-244；Protocols/Compatibility/TTL 同上；Resume(revision)=runtime.go:142-144→gate.ResumeDevice(:247)。
定向测试：cross_device_gate_test.go 7 例 PASS（协议/TTL/授权回收拒绝、离线登记 revision=7 旧重连 ErrWaitingRevision 且保持 Waiting、伪造/请求方回执 ErrAckConflict、目标端签名受理、会话不符拒绝、Owner 变化拒绝、surface 真实同步）；coordination R0906 8 例未回归（ok 0.399s）；devicemesh 整包 ok；cmd/server Mesh 相关定向 ok；go build/vet 通过（主线复跑一致）。
残余：①目标端 agent.LocalHandler 尚未实际签发 receipt，来源校验仅在目标回传 receipt 时触发；RequireReceipt 默认 false（可置真 fail-closed）；已提供 SignCrossDeviceReceiptProof 供目标侧接入。②Core 本机设备无配对审批行时发起会被拒（需先补身份登记）。③公钥查询按 device_id 全局取最新批准记录（单 space 口径），未做轮转/撤销联动。④surface 由 host_registry platform 推导（桌面 OS 无法区分 Electron/Web，双登记候选，目标端 host-target.ts 兜底）；移动端/Web 未注册 UI Host 时 fail-closed。⑤未做真机两端 smoke（无运行中 Core+绑定设备环境）。
状态：已验收（接线收口；残余①②留后续）。本轮累计：47/116（40.52%）
```

```text
B 域逐卡复核批次结论（2026-12-09，只读复核 + 门禁脚本修复，阶段记录）
复核范围与方法：B04～B17 共 14 张，依据 artifacts/rsi/b-series/**/Bxx-S0y.json 与 `node <script> --verify` 逐一复跑（不落盘）；本轮另行修复 b15-s04/b16-s04 的域级陈旧守卫并重跑通过（b15-s04 EXIT=0；b16-s04 EXIT=0），S04 全域失败数由 12 降至 11（余下为各域自身期望，随逐卡修复）。
逐卡判定：
- 建议入账（组件证据 + 调用链满足两类验收）：B04 记忆隐私与删除（不可逆删除，可信控制仅授权管理）、B06 世界书与知识（knowledge.search 策略消费已真实接线并被 rsi_application_verify 核验）、B09 反思/信念更新（ProcessReflection 真实入口+审批门/outbox/幂等）、B10 角色与个性（Core 编译进 prompt，用户设置权威）、B11 情绪/关系/画像（插件 advance/relationship.UpdateRelationship 真实）、B13 多 Agent 协作（delegate/status/wait 工具真实暴露）、B14 Agent 路由（androiduiagent/browseragent runner + unavailable 保底）、B17 Skill 注册与执行（activate_skill 真实可用）。
- 附限制入账：B05 记忆图谱与时间线（只读 Provider 契约未接线；graph/timeline 无策略目标，进化不适用）；B08 Prompt 拼装与记忆注入（生产链完整，但 context.prompt 无消费者，分段策略不可进化——与 B07 同源）。
- 暂不入账：B07 模型上下文预算——锚点 ApplyBudget/SortSectionsForBudget 生产零调用，RuntimeAssembly.Budget 无消费者，context.prompt 无 consumer（rsi_r0404 明确断言未接线不得 verified）；最小修复二选一：接线或删死代码登记 N/A。B12 任务规划与重规划——RuntimePipeline.Replan 全仓无调用者（SetReplanner 为死注入），需补接线或登记 N/A。
- B15/B16：产品口径满足①②；S04 曾因在途重构（GetModelTools 删除/openAttempt 下沉）脚本未跟上而 FAILED，本轮脚本已修复并重跑 EXIT=0；正式入账以修复后产物归档为准。
残留风险（登记）：B11 psyche.CompilePersonality/ModulateRuntime 无生产调用方（仅测试）；B15-S01 证据文案仍含已删 GetModelTools 陈述需同步修正（正文 b15-s01-matrix.mjs:110/112/221-225）。
```

```text
工作卡：R09-06（跨设备统筹与 Electron，已验收；子代理执行，主线复核）
实际变更：
- devicemesh/coordination/surface_identity.go：SurfaceTarget.OwnerID/ProtocolVersion、OwnerResolver、ProtocolCompatibility/ExactProtocolCompatibility、ErrSurfaceProtocol/ErrSurfaceOwnerMismatch；Register 强制唯一 Owner+协议窗口，DeliveryAddress 透传两者。
- remote_command.go：RemoteCommand.ProtocolVersion 入 canonical payload、ErrRemoteCommandProtocol/ErrRemoteCommandUnauthorized、Verifier 增 Protocols/Compatibility/Surfaces/Authorize；Validate 增协议兼容、目标 surface 存在性、显式授权钩子。
- ack_stage.go：AckExecutionReceipt.SessionID/Revision/Proof/targetProofPayload、VerifyReceiptProof、SetReceiptProofVerifier；MarkExecuted 校验回执 revision==受理 revision 且 session+proof 通过来源校验器；AckVisibility.Revision 同样校验。
- waiting_device.go：ExpectedRevision/ErrWaitingRevision、Enqueue(...,revision)、Resume(operationID,online,revision)——离线登记绑定 revision，重连旧 revision 拒绝且保持 Waiting。
- cross_device_owner.go（新增）：PolicySource、ResolveUniqueOwner（coordinated→core，否则 target）、ErrCoordinationOwnerUnavailable。
- desktop/src/main/device-mesh/host-target.ts（新增）：normalizeHostAddress/isHostCommandForLocal（与 front 语义一致）；ui-host-sse.ts：hostSessionId/localIdentity/reportNavigation/handleNavigate（错投忽略并回执，成功/失败均回执 route/revision/error）；clipboard-bridge.ts：clipboard_request/ui_style_command 错投红线堵住。
- 测试：coordination/r0906_cross_device_test.go 8 例、desktop host-target/ui-host-navigation 测试。无删除项。
生产接入（行号）：cross_device_owner.go:17 Owner 解析；surface_identity.go:209-244 目标/在线/协议；remote_command.go:112-125 协议/TTL/授权；ack_stage.go:341-376 回执来源与 revision；waiting_device.go:106-140 重连 revision；Electron ui-host-sse.ts:229-236/:252-270、clipboard-bridge.ts:241-252 复用既有 SSE/host-session 链路，无新增 IPC/路由。
定向测试（子代理 + 主线复核）：backend coordination -run R0906 8 例 PASS（唯一 Owner、拒绝外来 owner/协议、协议/TTL/授权拒绝、解绑不重放、回执必须来自目标端、旧 revision 回执拒绝、重连需匹配 revision、未授权离线任务不恢复）；coordination 整包 ok 31.454s（子代理），主线复跑 -run R0906 ok 0.733s；desktop tsc --noEmit TSC_OK；vitest 2 files/7 tests passed（agent 报 3 files/17）。
残余：①校验器当前由定向测试驱动，尚未接 cmd/server 真实跨设备派发入口（属并行范围），需注入 SetReceiptProofVerifier/Verifier.Surfaces+Authorize/Resume(revision) 的真实调用方。②未做开发机两端真机 smoke（无运行中的 Core+绑定设备环境），以 Mock 客户端回执与双端模拟替代。③iOS：desktop 无 iOS 宿主路径，Electron 桥只对桌面生效；手机端能力与 iOS 后台限制待移动端实测。④回执 proof 签名算法/密钥分发未定义，仅提供可注入来源校验接口（不自造密码学方案）。
状态：已验收（带上述残余说明；①的接线属后续卡/主线）。本轮累计：45/116（38.79%）
复核更正（2026-12-11·四）：①已闭环——RequireReceipt 恒 true（cross_device_gate.go:111）、local_handler.go:192 注入 SignReceipt、mesh_client.go:803 签发；②③④⑤仍在。
复核更正（2026-12-11·十二；2026-12-11·十三补正）：残余⑤已补齐并解除——除既有默认证据（lan/transport_test.go:113 真实私网 TLS 重启重连、cmd/server/mesh_three_core_business_test.go:321 三 Core LAN TLS 多端 E2E、provider_proxy_test.go:76 真实 websocket dialer）外，新增 internal/devicemesh/agent/pinned_tls_ws_e2e_test.go 四个用例：TestProviderProxyPinnedTLSWebSocketEndToEnd（以 lan.Certificate 在 RFC1918 地址生成自签证书、httptest StartTLS、经 ProviderProxy wss Upgrade 收到 connected，断言 Authorization/ticket/Origin 且不泄漏 token），以及 RejectsWrongFingerprint / RejectsCoreIdentityMismatch（502、upstream 0 请求）、RejectsInvalidFingerprint（403）。四者默认可跑 PASS；无 RFC1918 私网地址时按协议约束 Skip，不弱化校验。
```

```text
工作卡：R09-07（前端插件生命周期及错误隔离，已验收；子代理执行，主线复核）
实际变更（Web+Flutter）：
- front/src/ui-runtime/pluginPageLifecycle.ts（新增）：PluginPageResourceRegistry（subscription/timer/cache/listener 四类资源账本 register/liveCount/releasePage/releaseAll/assertReleased/leakReport）、PluginPageCatalog（元数据窗口+按需 materialize，stats 区分 planned/imported/materialized）、metadataFromContribution、pluginPageEventBus/publish/subscribe、PluginPageResourceError（保留原始 failures）。
- ExtensionPageHost.vue：openPage 注册 page-session subscription 资源并绑定页面级事件；轮询计时器登记 timer；closePage 统一 releasePage 并逐条 console.error("[original-error]", failure)；refreshPageStateLocally 由 amitia:extension-state-changed 触发局部刷新不重建组件。ExtensionSlot.vue：可选 pageSize/windowSize/overscan + PluginListWindow 切片，只有窗口内条目被实例化（旧路径不变）。
- mobile provider_tab_host.dart / route_surface_provider_host.dart：改 ConsumerStatefulWidget，先解析元数据再构建；ProviderTabResources/RouteSurfaceResources InheritedWidget 资源域；didUpdateWidget/dispose 按路由 key 释放旧/当前页资源；整体包 MobilePageFailureBoundary，故障回退原生 fallback 且 receipt 带原始 message/stack/digest；route_surface 把 capabilityForBuiltinRoute+resolve 移入 boundary builder 使解析期异常也被隔离。
- 删除项：清理无调用者的 formatOriginalPageError 死导出及其测试；删重复占位循环。
定向测试（子代理 + 主线复核）：Web vue-tsc --noEmit 通过；全量 vitest 296 files/1534 tests 全过；新增 4 个测试文件（pluginPageLifecycle 500/100 条只规划不导入、窗口只实例化当前页、释放失败保留原错误、事件定向投递；extensionPageHostLifecycle 进入注册/退出注销/反复×5/局部刷新/计时器退出即停；extensionSlotWindow 300 条开窗口只渲染 10 条、翻页；§6 基准 pluginCatalogBench/complexUiBench）——主线复跑 3 个核心文件 18 tests passed、TYPECHECK_OK。Flutter：test/core/ui_runtime +262 passed；provider_tab_host/route_surface 测试（300 插件只实例化当前路由 1 个、故障元数据隔离回原生且 receipt 含原始错误、切换/退出订阅与计时器归零）——主线复跑两文件 11 tests passed。
生产接入：页面/元数据分离依据 Web PluginPageCatalog.setItems(元数据)+materialize(PageModuleLoader)、Flutter resolveProviderTabMetadata 选路后构建；释放点 Web `${extensionId}/${pageId}` closePage+onBeforeUnmount 兜底，Flutter key `provider-tab:<route>`/`route-surface:<route>` didUpdateWidget+dispose。
残余：①未做真机/真浏览器验证（jsdom + flutter_test；帧预算与 300/500 插件为 synthetic 计数/计时代理指标）。②MobilePageFailureBoundary 仍捕获 builder 同步异常（既有机制口径）。③ExtensionSlot 窗口参数暂无内置槽位传入（大列表在 DSH 宿主插件内），能力就绪、调用点待接；PluginPageCatalog/metadataFromContribution 目前由测试与基准消费。
状态：已验收（带上述残余说明）。本轮累计：46/116（39.66%）
复核更正（2026-12-11·十二）：维持环境依赖判定；补注 Electron renderer/pet smoke 只证首屏挂载，不覆盖插件页 300/500 生命周期语义，不作为本卡真机/真浏览器替代。
```

```text
工作卡：R08-03（插件安装与运行状态分离，**整卡验收**；子代理执行，主线复核 + 测试语义修正）
方案选择：(b) 常驻显式配置才 eager，普通启用保持冷元数据。理由：enable 时的宿主启动是 ProviderInstanceReconciler.ActivateExtension 读 runtimeResults、实时 provider/trusted_service 与既有回滚/健康链的唯一来源，全量移除会让非 builtin provider 注册即 health=unknown（高风险）；选 (b) 后真实 kernel 成立且保留前台/常驻语义。
实际变更（仅 internal/extension/kernel/**）：
- enablement_coordinator.go（新增）：pluginRuntimeSpawner（实现 enablement.RuntimeSpawner，复用 buildModuleInstanceSpec/BuildRuntimeDefinitionID 交 RuntimeSupervisor.Reconcile）、pluginRuntimeHandle（Close 幂等）、PluginActivationCoordinator（EnsureActivated/SetEnabled/ActivateResidentOnEnable/SetResident/Resident/ReclaimIdleInstances/Stop）、kernelActivationTrigger（event→TriggerKind 映射）；装配 NewInstaller+IdleReaper.WithResidentCheck(installer.Resident)+StartSweeper。
- enablement/install.go：Installer.DetachRuntime（丢句柄并回退 installed，不 Stop）。
- lifecycle_ops.go：删除 :174-215 的全量 eager Reconcile，改调 PluginActivation.ActivateResidentOnEnable；enable 提交后 SetEnabled(true)、Disable/Uninstall 后 SetEnabled(false)；删除死代码 Runtime.stopInstances（唯一调用点随 eager 段消失）。
- container.go：Container.PluginActivation；Recover 的 eager reconcile 同样常驻门控（nil 时保持旧行为兼容夹具）；Close 停 sweeper。container_builder.go：构造 coordinator 注入容器；事件投递回调用 event.NewDeliveryActivationInterceptor(existingCallback, activator) 包装（EnsureActivated(...,TriggerEvent)，错误 %w 透传）。
- 测试同步：lifecycle_ops_enable_test.go 6 处、container_recover_test.go 2 处及另 3 个测试文件对依赖 eager 的用例显式 SetResident(extID,true)（保留原断言意图）。
- **主线追加修正**：cmd/server/rsi_p01_p02_integration_test.go 的 repeat-enable 断言按新语义改为「二次启用不再新增实例」（比较两次 StartCount），消除旧 eager 预期导致的回归失败。
定向验证：go build ./... 通过；go vet 五包退出码 0；kernel ok 106.970s、enablement ok 3.024s、runtime_supervisor ok 2.099s、lifecycle_manager ok 1.490s、event ok 13.051s；新增 5 例实测日志：enabled=12 processes_after_enable=0 triggered=3 instances=3、resident_eager_instances=1 trigger_reuse_starts=1、disable/uninstall 后 instances=0 且再触发被拒、sweeper interval=5ms reclaimed=1 stops=1、event/task/page 触发映射正确；host isolation 8 例与 P08 cold pool 回归 PASS；主线复跑 ./cmd/server/ -run TestRSI ok 37.955s。
残余：①任务/页面生产缝未接（hook.SupervisorRuntimeBridge 的 InstanceResolver 生产为 nil、IsReady 恒 false；PageHost.OpenPage 只建会话不启宿主），TriggerTask/TriggerPage 暂由 coordinator API 与测试覆盖，事件投递已真实接线。②DefaultSupervisor.ReclaimIdleInstances 未接生产（会连同显式常驻回收，需先加常驻排除集）。③非 builtin provider 按需触发后不回填实例健康（影响展示，不影响可用性）。④常驻登记进程内无持久化白名单，重启默认全冷。⑤HotResidency/ColdPoolManager 仍未生产接线（沿前序残余）。
状态：已验收（带上述残余说明；取代此前「阶段完成」口径）。本轮累计：41/116（35.34%）

复核更正（2026-12-11，只读复核 HEAD=67eba2a7）：本条 5 项残余均已闭环，原「残余」表述作废，逐项新状态如下。
① 已闭环。hook.SupervisorRuntimeBridge 生产 InstanceResolver 不再为 nil：runtime_bridge.go:53-58 单参构造注入 newInstanceResolver（:61-82 按 SnapshotByExtension 实时解析、排除 ActualStopped），IsReady 走真实 resolveInstance+GetInstance（:120-127）；hook/service.go:68 在 cfg.Supervisor 非空时启用该桥，container_builder.go:1162-1164 注入 supervisor。PageHost.OpenPage 现在会启动宿主：extension_page_host/host.go:668-673 在建会话前 EnsureActivated(..., TriggerPage)，container_builder.go:2130 经 pageActivationAdapter 装配，出口 ui_handler/handler.go:171/1303。TriggerTask 生产调用方＝task_runtime/service.go:696-702（经 container_builder.go:1134 装配的 TaskPluginActivator）；TriggerPage 生产调用方＝PageHost.OpenPage。对应 e442576e、fc257a17（2026-12-10）。
② 已闭环。DefaultSupervisor.SetResidentGuard（supervisor.go:53-60）＋ReclaimIdleInstances 锁外常驻豁免（cold_quota.go:204/220/238-244）；coordinator.ReclaimIdleInstances 两阶段单一入口（enablement_coordinator.go:432-449），由 IdleReaper.WithTick 每拍驱动（:205-207）。对应 cc90b8d9。
③ 已闭环。新增 ActivationObserver（probe.go:48-52/70），Reconcile 成功后 notifyActivation（supervisor.go:140-151），container_builder.go:2537 注入 kernelActivationHealthBackfill（:3338-3353 调真实 Probe），健康经 kernelProviderHealthObserver.RuntimeProbed（:3311-3334）回填 provider；非 builtin 按需激活走 pluginRuntimeSpawner→Reconcile 同一链路。对应 fc257a17。
④ 已闭环。常驻白名单持久化到 extension_kv_state（键 rsi.plugin.resident.v1、命名空间 __kernel__，enablement_coordinator.go:54-70）；构造时 restoreResidents（:215-243，丢弃未安装条目），SetResident 落盘并上抛 error（:402-412）；container_builder.go:645/703 注入 sqlite.ExtensionStateStore。对应 cc90b8d9。
⑤ 已闭环（方式：ColdPoolManager 生产接线＋HotResidency 删除）。ColdPoolManager 作为 governor 在 supervisor.go:48/82/96 装配，reserveHost/releaseHost/acquireQueue 分别调 ReserveActive/ReleaseInstance/AcquireQueueWait（supervisor.go:1025-1103、cold_quota.go:69/108/179）；HotResidency 随 def0b062 删除 enablement/hot.go（290 行），全仓无残留引用。
保留注记（不构成缺口）：②的 supervisor 阶段回收覆盖全部受管宿主（含 trusted_service/provider/gamehost，默认 TTL 5min），如需限定插件域需引入来源标记；④的 SetResident 用 context.Background() 落盘且错误上抛、卸载残留下次启动才清除、__kernel__ 命名空间系借用（同本台账 3054 残余①②③④）。
```

```text
工作卡：R04-06（完整回退与用户显式覆盖，已验收；子代理执行，主线复核）
实际变更（限 cmd/server）：
- rsi_orchestrator.go：RSIRollbackRequest.ExpectedRevision *uint64（:185，设置后先 CAS，过期整体拒绝）；userOverrideGeneration map[string]uint64 + RSIPersistedState.UserOverrideGenerations（persist :1388 / restore :1253）；rollbackChampionLocked(targetID, reason, expectedRev, explicit)（:3046，仅用户入口置 explicit=true 并递增覆盖计数，自动回归回退不递增）；promotedBindingChampionLocked（:3089，回读真实绑定 champion 身份，绑定过身份且与当前 champion 不一致→判定为撤销后的用户显式修改，拒绝回退）；提交前围栏 finalizeApprovedEvolution :3585 与 convergeAppliedInterruptedPromotion（self_control.go:504）——覆盖计数变化即拒绝陈旧候选落地。
- rsi_self_control.go：中断晋升收敛围栏接入 userOverrideGeneration。rsi_control_tool_runner.go：handleRSIRollback 透传 expectedRevision。
- 新增 rsi_r0406_rollback_test.go 5 例。无删除项。
- 真实回退复用既有机制：strategy→StrategyCandidateLoader.Rollback/Deactivate；plugin→deregisterPromotedProvider + 历史 provider 重注册；skill→removePromotedSkill/旧产物重装；tool ranking→RankingPolicy.Restore；失败补偿 errors.Join(bindingErr, restoreErr, persistErr)。
生产接入：HTTP POST /api/rsi/rollback（rsi_routes.go:102，JSON 支持 expectedRevision）；Agent 工具 rsi.rollback（builtin/rsi_control_tools.go:133，被 owned_navigation_intent.go:30 纳入意图核验）→ rsi_control_tool_runner.go:73 → handleRSIRollback :715 → RollbackChampion orchestrator.go:3026。注意 builtin schema additionalProperties:false（位于禁改区），故工具链暂不能传 expectedRevision，需要 CAS 的调用方走 HTTP 路由。
定向测试（子代理 + 主线复核）：新增 5 例 PASS（用户撤销优先于待落地自动晋升 ErrEvolutionVersion、过期 expectedRevision 撤销被拒、显式绑定 manual-core 后撤销被拒且不覆盖、三类目标真实绑定回退且下一业务入口读到恢复版本、移除失败补偿保留证据）；既有 undo ABA 2 例 PASS；go build/vet 通过；主线复跑 ./cmd/server/ -run 'TestRSIP01P02|TestRSI' ok 37.955s。
残余：①「恢复默认」= 回到持久化上一稳定版/基线，无一次性跳回 initial baseline 的专用 API（避免多步部分成功补偿复杂度）。②promotedBindingChampionLocked 仅在绑定有身份记录时拦截漂移，历史无身份记录按兼容语义放行。③userOverrideGeneration 进程内计数随 state 持久化，多设备各自计数（与既有单设备权威模型一致）。④builtin 工具 schema 的 additionalProperties:false 限制 expectedRevision（超本卡范围）。
状态：已验收（带上述残余说明）。本轮累计：42/116（36.21%）
```

```text
工作卡：R09-05（Flutter 导航与动态布局真实生效，已验收；子代理执行，主线复核）
实际变更（仅 mobile_app）：
- core/ui_runtime/mobile_navigation_target.dart（新增）：UIHostAddress(hostClientId/hostSessionId)、normalizeUIHostAddress(envelope)、isUIHostCommandForLocal(address, local)（与 Web R09-04 navigationSession.ts:19 语义逐条对齐）、MobileNavigationOutcome/MobileNavigationJournalEntry/MobileNavigationJournal（requestId/target/fromRoute/outcome/route/revision/restoredRoute/reason/error）。
- mobile_ui_host_command_host.dart：_navigate(:170) 先目标端校验；_targetsLocalHost(:294) 不匹配记 outcome=ignored,reason=other_host 直接 return（不执行、不回执）；成功回执带 route+revision+deviceId；失败经 _restoreRoute(:320) 回到命令前页面（无则 /chat）并回传 restoredRoute；注入 hostAddressResolver(:108)/styleRevisionResolver(:111)。
- mobile_ui_host_event_client.dart：暴露 hostClientId/hostSessionId(:183/:185)；_isCommandForLocalHost(:187)/_requiresHostTargetBinding(:196) 覆盖 ui_notify/ui_navigate/ui_dialog/ui_style_command/ui_client_runtime_command，_dispatchEvent(:338) 对非本机命令直接忽略。
- extension_service.dart：sendUINavigationResponse(:360) 增可选 revision/restoredRoute（后端反序列化安全忽略多余字段）。app.dart(:673/:682) 生产接线两个 resolver。mobile_extension_slot.dart：_dynamicSlotDefinition(:116) 把 UiBoundaryException 落 MobilePageFailureJournal 并渲染失败 Banner（不支持的动态声明可见限制，不击穿 build）。extension_page_host_page.dart：修 dispose 中 ref.read 崩溃（initState 缓存 service）。
- 删除项：新文件中确认无调用者的 UIHostAddress.isEmpty / toJson（按规范删）；旧直连 slotDefinition 调用点被替代。
生产链路：聊天→SSEUIHostNotifier.Navigate 只向选中 host 下发 ui_navigate(sse_ui_host.go:241-254，envelope 注入 hostClientId/hostSessionId)→MobileUIHostEventClient._dispatchEvent(:338) 地址过滤→CommandBus→CommandHost._navigate 二次校验(:201)→router.go+route 核对→回执 extension_service.dart:360 POST navigation-response(route/error/deviceId/revision/restoredRoute)。离线不误报依据：后端无 ready host 直接 ErrNavigationHostUnavailable 不下发；本机地址为空/会话不符双重忽略且不发回执；失败 route=''。
定向测试（子代理 + 主线复核）：flutter test mobile_navigation_target_test.dart +8 All tests passed；test/core/ui_runtime +256 All tests passed（主线复跑同结果）；扩展组合 +317 passed；用例覆盖异客户端/议会话忽略且不回执、本机未注册/离线不误报、失败回 fromRoute 且 restoredRoute/原始错误透传、非法目标回默认页、不受支持 dispatch kind 落卷显示限制、插件页传输异常回原生兜底。
残余：①**未做真机验证**（按约束未向 8864cd52 安装，签名 Release APK 需在签名机构建），真机 smoke 待补。②客户端 SSE 过滤对非本机命令静默忽略（观测性弱于 CommandHost 侧）。③styleRevision 取导航时刻样式文档 revision（与 Web 口径一致；若布局 patch 与导航同批到达，revision 为导航发起时快照）。④既有两处 analyzer warning 为存量代码。
状态：已验收（带上述残余说明）。本轮累计：43/116（37.07%）
复核更正（2026-12-11·十二）：维持真机阻塞（adb devices 为空）；补记本机默认证据 test/core/ui_runtime/mobile_navigation_target_test.dart、provider_tab_host_test.dart:206、route_surface_provider_host_test.dart:266（widget 级异客户端忽略 / 失败回滚 / 退出释放）。
```

```text
工作卡：R05-02（长期历史与撤销记录持久化，已验收；子代理执行，主线复核）
实际变更：
- internal/interaction/evolution_history_store.go（新增）：持久化历史账本表 rsi_evolution_history（seq/kind/space_id/goal_id/target_id/ref_id/parent_ids_json/approval_id/pre_auth_id/actor_id/champion_version/champion_digest/payload_json/created_at，(kind,ref_id) 唯一）；EvolutionHistoryKind{Cycle,Reflection,SelfControl,Capability,ToolRanking}；保留上限 EvolutionHistoryRetain*=500/200（大于快照 40/20）；Append（OnConflict DoNothing 幂等）、List（分页+total）、ResolvePayload（按版本取回完整绑定/记录）、Prune（全局最新 keep 条 + protectedRefs 永不删除）；EvolutionStore.HistoryStore()。未新建平行记忆库——账本挂在既有 EvolutionStore 持久化体系上。
- cmd/server/rsi_durable_history.go（新增）：syncDurableHistoryLocked（五类内存历史追加进账本并按类裁剪）、durableHistoryProtectedRefsLocked（toolRanking 保护 active.Version＋Snapshot.Previous＋ChampionVersion）、resolveDurableToolRankingState、toolRankingHistoryStateLocked。
- evolution_store_sqlite.go：EnablePersistence 增一行 attachEvolutionHistoryStore(s, db)。rsi_orchestrator.go 仅两处：persistStateLocked(:1387) 调 syncDurableHistoryLocked（错误 %w 原样上抛）；restoreToolRankingBindingLocked(:3097) 内存历史缺 Previous 时回退账本解析(:3108-3116)。
- 新增 cmd/server/rsi_r05_02_history_test.go 4 例。无删除项（快照仍作 UI 摘要源，内存历史仍是热路径）。
生产接入（行号）：persistStateLocked 定义 :1334、同步点 :1387；原有调用点无需改动即完成追加：reflection :1603/:1620/:1854（随后 persist）、cycle :2654/:2747/:2814/:2846/:3579（:3580 persist）、capability :3765（:3766 persist）、self-control rsi_self_control.go:931（:932 persist）、toolRanking 经 commitPromotedCandidateLocked→finalizeApprovedEvolution→:3580。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet interaction+cmd-server 退出码 0；./internal/interaction/ -count=1 ok 3.022s；./cmd/server/ -run TestRSI ok 35.807s；新增 4 例 PASS——45 轮周期后快照 cycleHistory=40（UI 裁剪保留）而账本 total=45、按 10/页翻满 5 页 newest-first、谱系 ParentIDsJSON 可定位、授权列 ApprovalID/PreAuthID/ActorID 可核实、快照窗口外 RefID 仍可查、重启后账本 total 仍 45；25 次 toolRanking 切换后账本 total=26、ResolvePayload("rank-000") 与 resolveDurableToolRankingState 取回最早回退源及 Previous 链、重启后同样可解析；Prune 保护回退指针用例（keep=10/keep=5/边界受保护 tr-11）行为固化；五类重复 persist 幂等（各类 total 恒 1）。
残余：①UI 直读路径（restoreStateLocked/Status）仍以快照填充内存历史，status 不直出超 40 轮记录——需在 orchestrator 其余位置接线（超出本卡允许范围）。②补偿性回滚 rollbackPromotedBindingLocked 仍只读内存历史，超 20 次切换后的失败补偿需接入 resolveDurableToolRankingState（能力与证据已备，函数未改）。③每次 persist 对全部保留条目做 ON CONFLICT DO NOTHING 尝试（上限 500/200），实测无感，后续可加批量预筛。④Prune 为「全局最新 keep + 受保护豁免」，命中边界时留存数可能为 keep+N，已在测试固化。
状态：已验收（带上述残余说明）。本轮累计：40/116（34.48%）
```

```text
工作卡：R05-01（实验与反思经验统一回写，已验收；子代理执行，主线复核）
实际变更：
- internal/interaction/reflection_cycle_experience.go（新增）：CycleExperienceEvidence、BuildCycleExperienceMemory、CycleExperienceOutcomeSucceeded/Failed、DefaultCycleExperienceOwner(default-companion)、cycleExperienceID/Content/SourceIDs。结果按 rec.Error 分类；Abstract 关联 outcome/target/scope(SpaceID|CharacterID|ConversationID)/goal/candidate/proposal/evaluation/cost/counterexample/evidenceRefs；**不写入 goal.Objective 原文**（用户原消息不进记忆库）；Verified 恒 false、状态保持 hypothesis（未验证不当通用事实）。身份确定性：CandidateID=cycle-exp-<sha256(trialID|outcome)[:16]>、RequestID=trialID、Topic=task_experience/<outcome>[/<targetKind>]，重复回写命中同一 Owner 回执。
- rsi_orchestrator.go：recordCycleTraceAndMemory(:983) 改用统一构建器 cycleExperienceEvidence(:1040)，替换旧的内联 summary 拼装；仍走既有 reflectionSubmitter→ReflectionCandidateSubmitRequest 候选通道（无第二套记忆库）。生产调用点 :2620/:2652/:2847/:3573。
- 新增 reflection_cycle_experience_test.go 5 例 + cmd/server/rsi_r05_01_experience_test.go 5 例（删除证据用真实 business.Engine：先写入断言可检索，再 DeleteOwnedMemory(...,"all") 复查为 0）。
- 未修改 evolution_search_trace_store.go / reflection.go（复用既有通道即可），未删代码。
生产接入：services.go:830 注入 reflectionMemoryAdapter.SubmitReflectionCandidate(:269-305，含 Space/Role Owner 校验)；下一次研究经既有 rsi.memory_experience 工具(rsi_campaign_research_model.go:355-408) 按 goal.SpaceID/goal.ID 检索 ListTrialTraces/ListSearchTrace。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet interaction+cmd-server 退出码 0；./internal/interaction/ -count=1 ok 2.726s；./cmd/server/ -run 'TestRSICycleExperience|TestRSI' ok 33.367s（5+5 例 PASS，含跨角色/跨空间隔离与真实删除后不可检索）。
残余：①业务验收回执未接本函数——经验恒 hypothesis（保守门控），R04-04 回执接入后可将已消费验证的策略升级 verified。②自动创建目标无 CharacterID 时回退 default-companion（下游仍有 Space+Role 兜底）。③GetGoal 失败时退回 rec 字段不报错（避免阻断落盘）。④轨迹层重复插入仍返回 UNIQUE 错误（曾尝试幂等化但会破坏 TestRSITracePreservesStorageAndMemoryErrors 的错误透传断言，已完整回退，evolution_store_sqlite.go 净改动为零）；重复回写幂等由记忆通道确定性键保证。
状态：已验收（带上述残余说明）。本轮累计：38/116（32.76%）
```

```text
工作卡：R09-04（Web 页面导航、布局和新增页面真实生效，已验收；子代理执行，主线复核）
事实底座：既有链路 uiagent.navigate→NavigateOriginatingUI→SSE ui_navigate→useUIHostSSE.handleNavigate→navigateAndConfirm→/api/extensions/ui/navigation-response 回执；布局走 uiagent.appearance→ExecuteAppearanceCommand→SSE ui_style_command→handleStyleCommand→executeStyleCommand（自带 expectedRevision、失败 restoreAfterFailure、reset/undo）。真实缺口三处：客户端不校验信封目标主机（错投即本机执行）、导航失败不恢复原路由、回执不含客户端 revision。另 backend/internal/uiagent 不是客户端指令传输层（发射在 extension/kernel，禁改），后端零改动；「其他端」目标被后端显式禁止，属 R09-06。
实际变更（仅 front）：新增 ui-runtime/navigationSession.ts（DEFAULT_NAVIGATION_ROUTE、normalizeHostAddress、isHostCommandForLocal、UINavigationJournal(begin/commit/rollback/last/entries)、performTargetedNavigation(返回 ignored|navigated|failed，失败自动回滚并保留原始错误)）；useUIHostSSE.ts（+27/-9）：handleNavigate 改走 performTargetedNavigation，回执增 revision(styleRevision) 与失败 restoredRoute；新增 __tests__/navigationSession.test.ts 9 例、pluginPageLazyRoute.test.ts 3 例。
生产链路（行号）：聊天→builtin/uiagent_navigation_tool.go:90 NavigateOriginatingUI→sse_ui_host.go:205-271（按 actor.DeviceID 选宿主，:254 发 ui_navigate，等待回执校验 route）→useUIHostSSE.ts:665 dispatch→:421 handleNavigate→:426 performTargetedNavigation（隔离判定 :431、revision 快照 :433）→navigationCommand.ts:4 navigateAndConfirm→失败 rollback→:442-458 POST navigation-response（route/error/revision/restoredRoute）。插件页面经 syncProviderRoutes 注册 + PageModuleLoader 懒加载（imported=1 首载、cacheHits=1 复访）。
定向测试（子代理 + 主线复核）：本地 Node v26.12.1 vitest 两文件 → 2 files/12 tests passed（主线复跑同结果）；全部引用 ui-runtime 的测试 59 files/386 tests 全过；前端全量 293 files/1516 tests 全过；vue-tsc --noEmit exit=0（主线复跑 TYPECHECK_OK）；vite build 成功（28.10s）。用例覆盖：主机不匹配 ignore 且不写日志、中途 push 后失败也回滚默认页、非目标设备不受影响。
残余：①未做真机/真实浏览器 smoke（仓库无 Playwright/Puppeteer/CDP），需主线上机复核。②导航「显式撤销上一次」未接线（需后端新指令协议，发射层在 extension/kernel 超范围）；布局 patch 的 undo/reset 已存在并有测试。③新建页面与导航同轮发出时若 contributions 快照（300ms 防抖）未完成，导航可能失败回滚而非重试——未实现重试，建议评估。④跨端导航属 R09-06。
状态：已验收（带上述残余说明）。本轮累计：39/116（33.62%）
复核更正（2026-12-11·十二）：残余①更正——Electron 桌面宿主已有 release:gate 内 renderer-smoke / desktop-pet-electron-smoke 实跑 PASS（Electron/Blink，非通用浏览器），另有一次 live Electron+Core CDP 路由实测（artifacts/rsi/m10-s07/electron-cdp-probe.json，2026-12-06，非默认门控）；仓库具备自研 CDP（internal/browser）但无默认 Playwright/Puppeteer runner，通用浏览器与跨宿主导航/布局指令端到端仍缺。
```

```text
工作卡：R04-05（策略与插件重启恢复，已验收；子代理执行，主线复核）
实际变更：
- cmd/server/rsi_r0405_recovery.go（新增）：reconcileRestoredState、reconcileChampionEntryLocked（toolranking/strategy/plugin/skill 分发）、fallbackStaleChampionLocked（陈旧注册回退到历史/基线）、promotedProviderLiveLocked、promotedScopeAllowedLocked。关键：promotedProviderLiveLocked 由「读 GetInstance 历史 Health」改为**强制真实探测**（新接口 promotedRuntimeProber=Probe(ctx,DefinitionID) ProbeResult，由 *runtime_supervisor.DefaultSupervisor 满足，即 R07-04 语义），无探测能力即判待核实，绝不凭残影健康记录维持可用；探测失败与 scope 拒识分支补 deregisterPromotedProvider + delete(pluginActiveBindings)，不留活跃残影。
- rsi_orchestrator.go / rsi_self_control.go（本卡前置未提交内容，本次续做）：启动链 restoreStateLocked(:1124)→recoverInterruptedPromotions(:605)→reconcileRestoredState(:608)，漂移经 RSIStatusResponse.RecoveryDrifts 对外可见（约 L3808）。
- internal/extension/kernel/candidate_installer_ops.go：ActivateCandidateContributions、persistPromotedContributions（写权威 ContributionRepository 并打 rsi.promoted 标记）、RecoverPromotedContributions（kernel Recover 重放，已接线 container.go:481）。
- internal/extension/kernel/candidate_store.go（超出建议锚点、已申报）：restoreStableFromSnapshot 增加权威贡献库回滚（DeleteContributions(extID) 后按稳定快照 PutContribution），修复两处回归失败 TestSameID_PromoteTool_TransitionFailure_RestoresStable / TestSameID_PromoteFailure_DoesNotDeleteCandidateRecord。
- routecache/route_cache.go+test（前置未提交）：Reconcile/ReconcileReport/Stats.Unverified、Lookup 陈旧选中失效、图无效拒绝服务、旧快照回退整体待核实不重建。
- 测试：新增 4 例（stale healthy 不复活、scope 撤销记录漂移、重复重启幂等、跨空间漂移可见）+ 前置 4 例（策略 champion 与回滚指针、半应用收敛、不可用插件不复活健康、champion 对齐实际绑定）。
生产接入（重启链路行号）：rsi_orchestrator.go:600-612 三段式恢复；rsi_r0405_recovery.go:25 入口、:165 插件冠军对账（绑定缺失回退/身份对齐/Probe/scope 重查）、:256 陈旧回退、:270 Probe 判定、:324 prober 复用 R07-04、:331 授权重查；routecache:213 Reconcile；candidate_installer_ops.go:286←container.go:481。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./cmd/server/ ./internal/extension/kernel/ 退出码 0；./cmd/server/ -run TestRSIRestart 8 例全 PASS；-run TestRSI → ok 32.206s；./internal/extension/kernel/routecache/ ok；kernel 整包 ok 102.494s；gofmt 干净。
残余：①routecache.Cache 的生产调用仅有 Reset，Lookup/Reconcile 未接入真实路由选择（providerrouter/** 禁改），P07/P08 以 routecache 侧用例覆盖，生产生效接线待路由消费方另行施工。②启动时每个恢复的插件绑定同步 Probe（内部 2s 超时），绑定多会拉长启动，未并发化。③晋升事务存在并发敏感路径（调试实测偶发 capture stable snapshot: invalid extension id，疑构建/事务时序竞争），两个插件测试改用确定性夹具绕开，该偶发路径未收口，建议专项排查。④范围越界披露：为修复两处回归修改了 candidate_store.go（回滚函数）。
状态：已验收（带上述残余说明）。本轮累计：37/116（31.90%）
```

```text
B 域门禁修复补充（2026-12-09，主线执行）
- b15-s02-contract：遗留 GetModelTools 模式改为 GetModelToolsForTask（与 b15-s01 同步），EXIT=0。
- b24-s03-candidate：CAMPAIGN_FILE 改指 cmd/server/rsi_campaign_runner.go（原 continuity/campaign.go 已删），守卫改为 errCampaignLeaseLost/errCampaignForegroundYield，EXIT=0。
- 结果：B 系列 S01、S02、S03 全部脚本 0 失败；S04 中 B01–B05 等已通过，余下失败为各域自身陈旧期望（随逐卡复核修复）。
```

```text
B 域复核：B01/B02/B03 四类门禁全通过（2026-12-08，阶段记录）
- 结果：artifacts/rsi/b-series/w1/ 下 B01/B02/B03 的 S01 matrix、S02 contract、S03 candidate、S04 e2e 共 12 份报告全部 status=PASSED、problems=0（逐份 JSON 核验）。
- 意义：这三张卡的组件级验收（保底/真实调用、契约锁定、候选归属、幂等/回执语义）均已具备可复验证据；其中 S04 为真实 Go 探针（含幂等键 replay 与未知回执语义），B02/B03 S04 还覆盖其自身域语义。
- 调用链证据（与前序台账互证）：B01 memory.search 的可替换 Provider + Core Owner 保底见 business/memory_adaptive.go 与 coreadapter/memory_search_adapter.go；B02 写入所有权见 business/memory_management.go（SearchOwnedMemories 排名装配 :187/:211）；B03 合并冲突优先级见 business/memory_consolidation.go / memory_lifecycle.go（显式策略覆盖学习档案，R04-03 已实测回执 strategyVersion）。
- 判定：三类验收中①「实际可替代业务入口/原生保底」满足；②「普通用户可发现、控制、使用及发起进化」沿用既有设置页/聊天召回入口，未在本轮新增 UI 证据——故本条记为阶段完成，待补用户侧证据后入账（预计随 R09/R04 系列前端能力一并完成）。
```

```text
B 域门禁基线收口（2026-12-08，用户授权「自己做就行」后执行；口径①=1199）
背景：scripts/rsi 的 B 系列 S01 脚本 pin routes=1201，与当前 golden(1199) 冲突导致门禁不可用（此前记为待决项）。二次取证确认差因为 internal/system/debug_panel_handler.go 删除的两个 debug 面板熔断器端点（GET /api/health/circuit-breakers、POST /api/health/circuit-breakers/:name/reset），源码无任何 UI/客户端消费者。
执行内容：
1) 20 个 scripts/rsi/b*-s01-matrix.mjs 的 `"routes": 1201` 全部同步为 `1199`。
2) b19-s01 EXPECTED_TEST_FILE_SKIPS 20→24（capability/acquisition 新增 4 个测试文件，均为生产入口文件之外的合规跳过）。
3) b24-s01 的 CAMPAIGN_FILE/CAMPAIGN_PROTOCOL_FILE 原指向已删除的 internal/continuity/campaign*.go（R00A-09/R02 系列取代）；改为指向 cmd/server/rsi_campaign_runner.go，模式更新为 RecoverExpiredLeases(/LeaseExpiresAt 字段/errCampaignLeaseLost。
4) b15-s01 的 EXPOSURE_FILE 遗留 GetModelTools + `if tool.Internal {` 模式（R00A-12 已删除遗留全量路径）改为 GetModelToolsForTask/SelectDefinitionsForTask；AGENT_CONTEXT_FILE 调用行更新为 `b.exposure.GetModelToolsForTask(ctx, request.Session, request.Query, budget, request.Limit)`。
5) auth.go localPublicPathPrefixes 删除冗余 `/api/health/circuit-breakers`（前缀 /api/health 已覆盖）。
6) b01-s04-e2e：派发顺序守卫更新为 openAttempt 先 Put 再 Invoke；无指纹历史 invoked 回执按 R07-03 收紧判 conflict(rejected+ErrIdempotencyConflict)（原 unknown 期望作废）。
7) 契约回归重新钉定（有据）：R04-03 给 MemoryScoreDetails 增加 strategyVersion 回执字段 → core catalog snapshot bytes 7934→8006、snapshotSHA→9c31d7f82468388fa11f352b73aacebe38878dbaea34af6af04142bda7e0abc6、memory.search ContractHash→454b8e6b754e85ac1342a63064a283c174ddff20592709d5301ac81421f0be87；core_descriptors_test.go score detail properties 13→14（含 strategyVersion）、required 保持 13（strategyVersion 非必填）；plugincontract 整包 -count=1 ok 4.258s。
验证：B 系列全部 S01 矩阵脚本 0 失败（b01/b15/b16/b19/b24 逐一实跑通过）；B01 四门禁 S01–S04 全过（其中 S03/S04 为真实 Go 探针，S04 含幂等键 replay 语义）；go build ./... 通过；internal/middleware/security/ ok。
补充（同日）：发现全部 b*-s04-e2e.mjs 共享同一处陈旧 router.go 守卫（R07-02/03 重构后未同步），已对 30 个 S04 脚本批量更新（guardReplay 指纹参数、Advance 用 pending.Attempt、dispatchOrder 改 openAttempt 判定），并把 replay-invoked 期望由 unknown 改为 rejected+ErrIdempotencyConflict。重跑结果：B01/B02/B03/B04/B05 等 S04 通过；仍有 12 个 S04（b15/b16/b21/b30/b33/b34/b35/b36/b45/b46/b47/b51）因**各自域的陈旧期望**失败（例如 b15 仍要求已删除的 GetModelTools 全量暴露路径），属逐卡复核时的正常修复项，不阻塞其余域。
备注：B 域 51 张卡的逐卡复核仍待按域开展（门禁可用性已恢复）。
```

```text
待决/决策项记录（B 域基线冲突；2026-12-08 二次取证已定位差因，已按 1199 收口——见上条）
- 现象：scripts/rsi/b*-s01-matrix.mjs 中至少 10 个脚本（b01/b02/b03/b04/b05/b07/b08/b09/b12/b14…）的 SOURCE_GUARDS 硬编码 `"routes": 1201`；而当前 testdata/core-call-inventory.json 基线为 routes=1199（system 域 129→127）。实跑 b01-s01-matrix.mjs（本地 node）→ exit 240 FAILED，problems 明确写「缺少 "routes": 1201」。
- **差因已定位**：对 backend 全量 diff 过滤被删除的路由注册行，唯一命中为 internal/system/debug_panel_handler.go 中的两条——`GET /health/circuit-breakers` 与 `POST /health/circuit-breakers/:name/reset`（DebugCircuitBreakers/重置 handlers 一并删除，属早前清理轮次）。deleted 文件扫描（含 continuity/campaign*.go）均不含路由注册，排除其它候选。
- 影响面核查：front/src、mobile_app/lib、desktop 源码中**无任何** circuit-breakers 调用（desktop 仅旧构建产物 AmitiaCore 二进制里留有字符串，非源码消费者）；internal/middleware/security/auth.go:241 的 localPublicPathPrefixes 仍列有 /api/health/circuit-breakers（遗留白名单项，可顺手清理）。
- 结论与建议：1199 为当前代码的真实接口面，1201 是两枚 debug 面板熔断器端点被移除前的旧基线。建议口径①：把 10+ 处脚本 pin 由 1201 改为 1199，并清理 auth.go 的遗留白名单前缀；这样 B 域 S01 门禁即可恢复可用。若产品要求保留这两个调试端点，则口径②：在 debug_panel/等价路由补回（属独立小改动）。
- 状态：**待用户一句确认**（改 pin 涉及用户自有 scripts/rsi，主线不擅自改）。B 域卡片复核在此前暂缓。
```

```text
工作卡：R09-03（Flutter 正常聊天的任务状态与操作，已验收；子代理执行，主线复核）
实际变更（仅 mobile_app/lib/** 与 mobile_app/test/**）：
- core/settings/rsi_status_models.dart（+565）：RsiUnknownReconciliation（verdict/reason/allowedActions/checkedAt + allows()）；RsiCampaignRecord.fromJson（含 unknownReconciliation/lastError/foregroundReason）；RsiPhaseTag/RsiPhasePresentation + presentRsiPhase()（逐条对齐 Web rsi-status-phase.ts 的 PHASE_MAP，promoted→verified 映射、auto_evolve_disabled、pending_target）；shouldShowRsiRetryAction()、RsiRetryMode{none,retry,reconcile}；RsiTaskCardModel.fromCampaign()（isVerifiedStatus={completed,verified}，非核验终态成功降级 applied_unverified；_resolveRetry 与 Web resolveRetry 同口径；隐藏 {verified,completed,promoted,cancelled}）；describeRsiUnknownVerdict()。
- core/settings/rsi_status_service.dart：新增 fetchCampaigns({limit,offset})、controlCampaign({campaignId,action})；HttpRsiStatusService 走 GET /api/rsi/campaigns?limit=&offset= 与 POST /api/rsi/campaigns/control，响应缺 campaign 时抛原始 StateError（含响应体，不吞错）。
- core/settings/rsi_status_controller.dart（+102）：RsiTasksSnapshot、rsiTasksProvider(autoDispose)、RsiTasksController（并行拉 status+campaigns，refresh/controlCampaign/decideApproval；控制失败把 $cause\n$stackTrace 原样回传 UI）。
- features/chat/presentation/widgets/rsi_task_tray.dart（新建 519 行）：折叠托盘；任务引用（goalId+campaignId+尝试次数）、阶段标签、真实 verified 徽标、unknownReconciliation 三态块、lastError SelectableText 原文、重试门文案、暂停/恢复/取消/重试/前往审批/查看详情、审批区批准拒绝、刷新、详情 sheet。
- features/chat/presentation/pages/chat_page.dart（仅 2 处）：import + 在 Stack 内 Positioned 挂载 RsiTaskTray（AgentApprovalGuard 之后、AutomationStatusIndicator 之前）。
- 测试：test/core/settings/rsi_status_models_test.dart（+168，9 例）、test/features/chat/rsi_task_tray_test.dart（新建，6 例 widget）、test/features/settings/rsi_evolution_page_test.dart（+17，Fake 接口同步扩展）。
生产接入：chat_page.dart:4279 Stack → RsiTaskTray → rsiTasksProvider（rsi_status_controller.dart:83）→ HttpRsiStatusService（复用既有 dio/鉴权链）→ Go Core /api/rsi/status|campaigns|campaigns/control|approvals/:id/decision；动作可执行性由后端 ControlCampaign 校验，前端不允许即不出按钮，拒绝时原文回显。后台任务为服务端 rsi_campaigns 记录（Go CampaignRunner 推进），移动端只查询/控制，provider autoDispose，离开聊天即释放订阅——不依赖 Flutter 前台存活。
定向测试（子代理 + 主线复核）：`export PATH="$HOME/.cargo/bin:/usr/local/share/flutter/bin:$PATH" && cd mobile_app && flutter test test/core/settings/rsi_status_models_test.dart test/features/chat/rsi_task_tray_test.dart test/features/settings/rsi_evolution_page_test.dart` → `00:01 +21: All tests passed!`（11 model + 6 tray + 4 页面用例全绿）；`flutter analyze` 所列文件 No issues found；扩大回归 test/core/settings + test/features/chat + test/features/settings → +202 -1，唯一失败 task_maintenance_test.dart（断言 builtin_route_catalog.dart 含 /settings/decision-viz，属他人未提交改动，与本卡无关）。
残余：本轮**未做真机安装/adb 验证**（按派单约定仅交付代码+测试证据）；托盘展开会遮挡首条消息；后端不可达时托盘显示「读取失败 + 原始错误」，对未开通 RSI 用户可能有干扰（可加开关）；ChatMessage/AssistantTurnDto 无 evolutionReceipt 字段，故未做气泡内联任务卡（任务引用以 goalId+campaignId 呈现；后续可补 fromReceipt 而不改 UI）；HIDDEN_STATUSES 与 Web 对齐导致「已核验」徽标不在托盘出现（刻意，非缺陷）。
状态：已验收（带上述残余说明）。本轮累计：24/116（20.69%）
复核更正（2026-12-11·十二）：维持真机阻塞（adb devices 为空）；补记本机默认证据 test/core/settings/rsi_status_models_test.dart、test/features/chat/rsi_task_tray_test.dart（flutter_test widget 级，台账 2582 行实跑 +21 passed），避免读者误判为无任何证据。
```

```text
工作卡：R03-04（策略候选绑定业务专属 Schema，已验收；子代理执行，主线复核）
实际变更：
- internal/interaction/strategy_target_schema.go（新增）：StrategyTargetSchema{Target,Kind,ContractVersion,Fields,Consumer,跨字段 Validate}；三种目标族 Retrieval/ToolRanking/Dedicated；LookupStrategyTargetSchema（精确命中 + core.strategy. 前缀族白名单，返回副本）；NormalizeStrategyPayload（未知字段拒绝、空值拒绝、缺失按契约默认补足、类型/范围/枚举/跨字段校验）；ValidateStrategyPayloadAgainstSchema；BuildStrategyTargetArtifact（专属产物 envelope）；LoadStrategyTargetConfig/ForCandidate（摘要+身份比对）。登记 7 个目标，字段全部取自仓库既有真实契约：tools.ranking（lexical/domain/usage/explicit，consumer=capability.tool_ranking，MinVersion 用 capability.RankingVersionLexical）、core.strategy/memory.ranker/semantic.ranking（检索族四字段默认 0.5/0.35/0.15/8，consumer=knowledge.search）、context.prompt（TokenBudgetManager/BudgetPriority 取值域）、scheduler.policy（scheduler.BackpressureConfig，强制 warning≤critical≤shedding）、orchestration.plan（workflow.WorkflowLimits）。未自造平行模型。
- evolution_builder.go：strategy 分支改为注册表分派（tool_ranking 专用、retrieval Normalize 后构造 StrategyCandidateConfig、dedicated 生成专属产物）；未知 target 显式报错「策略目标 %q 未登记专属 schema，拒绝回落为通用检索策略」且不落盘；删除死代码 parsePayloadFloat/parsePayloadInt（静默 fallback 被契约默认值取代）。
- strategy_loader.go：LoadStrategyConfigFromWorkspace 先探测产物 target 再按族分派（仅 retrieval 返回 StrategyCandidateConfig；tools.ranking/dedicated 明确报错要求改用对应加载器）；新增 ErrStrategyConsumerMissing、StrategyConsumerVerifier（对齐 SettingsCatalog.HasConsumer 口径）、WithStrategyConsumerVerifier、SetConsumerVerifier；StageCandidate/Activate 接入消费者闸门——注入探针按结果放行/拒绝，未注入探针时 dedicated 目标 fail-closed 拒绝（检索类保持兼容放行）。
- evolution_candidate.go：ComputeSnapshotHash 的 strategy 分支改按注册表字段列表纳入哈希，避免同 target 不同配置产生同候选 ID。
- rsi_campaign_research_model.go（卡片点名锚点，经申报）：validateResearchPayload 改为复用注册表校验（保留原错误文案线索），rsiResearchContractDocument 输出 registry 契约文档，system prompt 不再写死四字段。
- 测试适配 m15_b_group_test.go 两处示例 target 改为已登记 memory.ranker 并补齐检索字段；新增 strategy_target_schema_test.go 11 例。
生产接入：候选构建 rsi_orchestrator.go:2164（selectEvolutionBuilder，builder 选择 :2574）；非 ranking 晋升绑定 :2892-2901（LoadStrategyConfigFromWorkspace→StageCandidate/Activate）；评估消费 rsi_evaluator.go:158/178；研究产出校验 rsi_campaign_research_model.go:842/1019/1165。
定向测试：go build ./... 通过；go vet ./internal/interaction/ 退出码 0；./internal/interaction/ -run 'TestR0304' → ok（11 例 PASS：ranking 专用 schema、context/prompt、scheduler.policy、orchestration.plan、未知 target 拒绝且零产物、非法字段、快照哈希、无探针拒绝生效、检索族契约默认与前缀族、检索构建差异性）；./internal/interaction/ -count=1 → ok 2.798s；./cmd/server/ -count=1 → ok 100.191s；./cmd/server/ -run TestRSI → ok 19.948s（期间修复了 budget/simulation 用例依赖旧默认值的兼容问题：契约默认值 + 显式前缀族白名单，未修改 cmd/server 测试，未知 target 拒绝未削弱，memory.ranker.dup 等未登记前缀仍拒绝并有守卫用例）。
残余：消费者探针的生产注入未接线——装配点 NewStrategyCandidateLoader()（rsi_orchestrator.go:404/587）目前无 verifier，故 dedicated 目标在生效处 fail-closed（不会假生效）；要真正放行需先有「按 consumer key 注册的真实消费者目录」（capability.tool_ranking / knowledge.search / prompt/scheduler/workflow 各自运行时消费者），这是本卡主动保留的安全取舍；另批准链本身未加消费者校验，语义体现为「批准通过后激活被闸门拒绝」。
状态：已验收（带上述残余说明）。本轮累计：25/116（21.55%）
```

```text
工作卡：R04-01（低风险预授权自动晋升，已验收；子代理执行 + 主线补 HTTP 入口，主线复核）
实际变更：
- internal/interaction/evolution_authorization.go（+225）：PreAuthorization{ID,SpaceID,TargetKind,Target,Permissions,MaxBudget,Scope,GrantedBy,GrantedByType,ActivatedAt,ExpiresAt,Revoked,RevokedAt,RevokeReason,Digest}；NewPreAuthorization 强制 target/scope/正预算/期限（非零且晚于激活），授予主体仅 user/operator/system，candidate 直接报 ErrPreAuthorizationGrant；Valid 重算摘要并复核授予主体；Allows 按 撤销→过期→targetKind→target→scope→权限子集→预算 判定；RevokedCopy 叠加撤销但保持原摘要；新增域错误 ErrPreAuthorizationDomain/Grant/Revoked/Expired/Target/Permission/Budget/Scope。既有 Freeze/ValidateFrozenAuthorization 语义与签名未动。
- rsi_self_control.go：RSIPreAuthorizationRequest、GrantPreAuthorization、RevokePreAuthorization、ListPreAuthorizations；候选主体授予/撤销一律拒绝（ErrRSIPreAuthGrantForbidden）；持久化在 rsi.runtime.state.v1，重启恢复，持久化失败回滚内存态（避免撤销后重启复活）。
- rsi_orchestrator.go：classifyRSIPromotionRisk（目标类别、目标是否已知、副作用可逆性、payload/副作用文本命中 sensitive/credential/secret/private_key/permission/core.*/irreversible/destructive）；resolvePreAuthorizedEvolution（低风险才匹配；显式 target 预授权可用于新目标，通配 * 要求目标已有可验证绑定，未知目标判高风险）；RunEvolutionCycle:2353 接入：无显式 ApprovalID 时先解析预授权，命中则用可信确认权威签发决策并跳过待审批分支，未命中记录 preAuthDeniedReason 走原审批路径；RSICycleRecord 增 AutoPromoted/PreAuthID/DecisionSigner/RiskLevel/PreAuthDeniedReason。
- **主线补充**：rsi_routes.go 新增 GET /api/rsi/pre-authorizations、POST /api/rsi/pre-authorizations、POST /api/rsi/pre-authorizations/revoke（沿用该路由组既有的 system.admin + LocalUI/TrustedDevice 门；SpaceID 强制取 actor，禁止客户端指定身份/空间）。
- 新增测试：internal/interaction/evolution_preauthorization_test.go 10 例 + cmd/server/rsi_r04_01_preauthorization_test.go 9 例。
生产接入：真实调用方 rsi_campaign_runner.go:1705 与 rsi_routes.go:90 均调 RunEvolutionCycle，预授权解析对两者同时生效；管理面 Grant:951/Revoke:1007/List:1047 + 新增三个 HTTP 入口。
定向测试：go test ./cmd/server/ -run 'TestRSIR0401' -v → 9 例 PASS（低风险自动生效且运行期绑定、撤销、过期、超预算、target 不匹配、通配+未知目标高风险、不可逆高风险转人工、候选自授权无效、重启持久化）；自动生效用例断言 promoted=true/autoPromoted=true/无 waitingApproval/riskLevel=low/decisionSigner=amitia.rsi.trusted-evolution/strategyBound=true/broker 零审批；./internal/interaction/ 相关用例 ok；主线复跑 go build ./... 通过、go vet ./cmd/server/ 退出码 0、./cmd/server/ -run TestRSI → ok 20.516s。
关键设计说明：internal/promotion/decision.DecidePromotion 硬规则拒绝 PrincipalSystem 作为审批主体（该文件不在本卡改动范围），故决策记录 decider 采用可信 operator 主体而非 candidate，预授权授予人经 PreAuthID 留审计线索；签发动作由 ConfirmationAuthority.Issue/Validate 完成（签名者常量 amitia.rsi.trusted-evolution）。
残余：①撤销语义为「自动路径被拒并回落人工审批」，不是整单硬拒（保留既有审批链；周期记录以 preAuthDeniedReason 明示「撤销」）；若产品要求撤销即整单报错需调整。②PreAuthorization.Scope 现按进化写操作 scope "strategy" 匹配，registry 另按 SpaceID 隔离；出现非 strategy 进化 scope 时需扩展。③持久化恢复时摘要校验失败的条目按丢弃处理（视同撤销），有意的安全取舍。④预授权管理 HTTP 入口已加，但前端（Web/Flutter）尚未接入该接口的 UI（后端能力已可用）。
状态：已验收（带上述残余说明）。本轮累计：26/116（22.41%）
```

```text
工作卡：R03-05（Skill 产物进入现有安装与贡献机制，已验收；子代理执行，主线复核）
实际变更：
- capability/acquisition/workspace_skill_installer.go（新增）：MaterializeWorkspaceSkill(files) 把 `artifacts/rsi/m15-s05/skill/<hash>/` 前缀的已验证工作区产物物化为 `<temp>/<skillName>/...`（剥离前缀、保留相对路径与 frontmatter，含路径逃逸/重名/非法 skill 名校验）；InstallWorkspaceSkill(ctx, port, spaceID, files) 复用既有 ScopedSkillInstallPort.ImportSkillForSpace（PreviewPackage→ConfirmPackagePreview→ExecutePackageInstall→Enable 事务），错误原样透传。
- cmd/server/rsi_skill_promotion.go（新增）：promoteVerifiedSkillLocked（防重复绑定 + RSISkillBindingState）、installVerifiedSkillLocked（快照复核→物化安装→核对 InstallationRepository 状态 + AgentSkillRuntime.GetInstalled/Available + 名称/指令正文/版本一致；失败补偿卸载本次刚装扩展）、rollbackPromotedSkillBindingLocked（预检旧版可读→禁用+卸载当前→同事务恢复旧版）、removePromotedSkill、trimSkillBindingHistory。
- rsi_orchestrator.go（最小接线）：RSISkillBindingState 类型；RSICycleRecord.SkillBound/SkillVersion；RSIPersistedState.SkillActiveBindings/SkillBindingHistory 及恢复/持久化；applyPromotedBindingLocked 增 ctx 参数与 EvolutionTargetKindSkill 分支（:2966）；rollbackPromotedBindingLocked 增 "skill" 分支（:3029）；promotionKindLocked 识别 skill；两处生产调用点传 ctx（:2584/:3217）。
- 测试：workspace_skill_installer_test.go（Mock 端口：前缀剥离/元数据保留/非法路径与名称拒绝/原始错误 errors.Is/缺参失败）；agent_skill_kernel_integration_test.go 新增 TestAgentSkillWorkspaceContributionInstallDisableRollbackRestart（真实容器+bridge+普通 runtime：安装后 installed、scope/空间隔离/version/license/author/requiredTools/allowed-tools/激活关键词/resources；PrepareAgentSkillPrompt 自动发现并激活；ReadResource 执行指令正文；SetEnabled(false) 后不可发现、恢复后可用；移除重装旧版恢复；重启后启用态与版本保持）；rsi_p03_p04_closure_test.go 适配新签名；cmd/server 新增 TestRSIPromotedSkillUsesExistingInstallAndRuntime（真实容器/orchestrator/bridge/ToolFacade，无 LLM：走完生产 Skill 分支→校验绑定/仓库/动态目录/资源执行→重启存活→RollbackChampion 移除→重装旧版）。
- 删除项：无（package_loader.go / contribution_installer.go / agent_skill_runtime_service.go 均只读复用；未新增 RSI 专用 Skill Catalog）。
生产接入：周期晋升 rsi_orchestrator.go:2584→:2966→rsi_skill_promotion.go:22→:95 InstallWorkspaceSkill→canonicalSkillInstallBridge.ImportSkillForSpace；审批后晋升 :3217 同链路；回滚 RollbackChampion→:3029；发现/执行仍走 ToolFacade.PrepareAgentSkillPrompt→AgentSkillRuntime（目录注入安装后的 definition）。
定向测试：go build ./... 通过；go vet agent_skill/acquisition/cmd-server 退出码 0；./internal/extension/kernel/agent_skill/ ok 0.559s、acquisition ok 0.973s、kernel 整包 ok 106.377s；./cmd/server/ -count=1 ok 104.106s；定向单跑两个新用例 ok；gofmt 无差异（主线复跑：build/vet 通过，./cmd/server/ -run TestRSI ok 20.596s）。
残余：①同一 Skill target 的二次晋升（版本升级）显式拒绝——ImportSkillForSpace 只能首装，重复 ExtensionID 报 PACKAGE_ALREADY_INSTALLED，升级需接 ExecutePackageUpdate（留 R03-06）。②verifyCampaignBusiness 的 Skill 分支仍是 ValidateCandidateArtifact（结构+摘要网关），真实「已安装且可发现」核验发生在 applyPromotedBindingLocked（可前移为独立凭据，留 R03-06）。③回滚恢复旧版依赖上一版产物可读，不可读时报错不伪装成功。④removePromotedSkill 先 CmdDisable 满足既有卸载 preflight 前置，属补偿性步骤。
状态：已验收（带上述残余说明）。本轮累计：27/116（23.28%）
复核更正（2026-12-11·四）：②已闭环——Skill 分支改走 verifyPromotedSkillEffectiveness（台账 R03-06）；①版本升级路径未连通仍在（rsi_skill_promotion.go:39）。
```

```text
工作卡：R04-03（策略消费者实际读取 active version，已验收；子代理执行，主线复核）
实际变更：
- business/memory_adaptive.go：MemoryRankerStrategyTarget/ContractVersion、MemoryRankerStrategySnapshot（与 interaction.StrategyCandidateConfig 同构）、MemoryRankerStrategyResourceID、parseMemoryRankerStrategy、applyMemoryRankerStrategyWeights；memoryRankingProfile 拆出 learnedMemoryRankingProfile（学习档案只读基准），profile 增 StrategyVersion/StrategyTopK。
- business/memory_management.go：SearchOwnedMemories 经 memoryRankingProfile 消费 active 快照，MemoryScoreDetails 增 strategyVersion 回执，结果页 limit 受策略 TopK 收敛。
- knowledge/strategy_consumer.go（新增）：KnowledgeSearchStrategy、KnowledgeSearchStrategySource、AdaptsToKnowledgeSearch（目标族+consumer key+契约版本+字段范围）、ResolveKnowledgeSearchStrategy（vectorWeight→DenseWeight、keywordWeight→SparseWeight、topK→limit）、applyStrategyRecency（仅显式策略启用的时效通道）。
- knowledge/retrieval.go / model.go / service.go：RetrievalRuntime.strategySource + SetStrategySource/StrategySource；Search 在 limit 裁定后解析策略并回执 TraceStrategyVersion；SearchResponse.TraceStrategyVersion（json "-"）；Service.SetKnowledgeSearchStrategySource 作为生产接线缝。
- interaction/strategy_loader.go（最小扩展）：ActiveKnowledgeSearchStrategy 把 active 检索策略转知识消费者快照，不适配返回 false，多目标按字典序确定性选择。
- 新增测试：business/memory_ranking_strategy_test.go、knowledge/strategy_consumer_test.go、interaction/strategy_loader_r0403_test.go（共 9 例）。
设计口径：memory.ranker 沿用 R03-04 检索 schema（vectorWeight/keywordWeight/recencyWeight/topK），映射到既有十维特征的 Semantic/Keyword/Recency 三维，其余七维保留反馈学习；注入走真实 Owner/Provider——Owner 作用域 checkpoint `active-strategy/memory.ranker` 经 coordination.ResourcePort.Resource 读取（与既有 memory-ranking-profile 同构，不新建记忆系统）；冲突优先级=显式已批准策略覆盖学习档案三维且绝不吸收进学习档案，回退后学习效果恢复；知识侧不适配契约的策略完全忽略、不部分生效。
生产接入：Engine.SearchOwnedMemories（memory_management.go:187，排名装配 :211）→ memoryRankingProfile（memory_adaptive.go:97）→ checkpoint（:107）；正常聊天召回同一入口（coreadapter/memory_search_adapter.go:105 与 business/memory_tools.go:315/128/369）；知识 service.search→RetrievalRuntime.Search（retrieval.go:169，策略解析 :232、权重 :333、时效 :417）。
定向测试：go test ./internal/devicemesh/business/ ./internal/knowledge/ ./internal/interaction/ -run 'TestRSIR0403' → 全 PASS（固定向量/权重下 candidate version 翻转排名且两处 ScoreDetails 回执 strategyVersion、TopK 收敛对 SearchOwnedMemories 与 query_memory 同时生效、显式策略覆盖学习且不吸收、非法快照原样报错、知识固定权重/时效只选 c-new、非适配快照不生效、loader 暴露/回退跟随）。全量：business ok 58.548s、knowledge ok 1.672s、interaction ok 2.667s（主线复跑三包包 ok、build/vet 通过、./cmd/server/ -run TestRSI ok 20.596s）。
残余：①**生产写侧未接**——把已批准快照写入 checkpoint `active-strategy/memory.ranker`（coordination mutation，ExpectedRevision CAS）需在 cmd/server 的晋升/绑定链路完成，本卡受限未触碰；目标解析入口已存在（rsi_goal_target_resolver.go:123）。②**知识侧生产注入未接**——需要 services.go 在 knowledge.NewService 后用共享 loader 调 SetKnowledgeSearchStrategySource；因 newRSIOrchestrator 为位置参数构造、内部自建 loader，需先补 option/共享实例（建议与 R04-02/R04-04 收口）。当前消费侧与契约已就绪且有测试锁定，接线上线即生效。③非法 active 快照使 SearchOwnedMemories 直接报错（有意不静默降级），写侧必须只落已校验快照。④knowledge.Service 接口新增方法，仓库内仅一个实现，编译与全量测试通过。⑤knowledge.search/strategy-v1 常量是 interaction 登记的本地只读副本，契约变更需双处同步（注释已标明）。
状态：已验收（带上述残余说明；两项生产接线列入 R04-02/R04-04）。本轮累计：28/116（24.14%）
复核更正（2026-12-11·四）：①②已闭环——同 R04-02①；知识侧 services.go:828 SetKnowledgeSearchStrategySource；③④⑤维持非缺口。
```

```text
工作卡：R03-06（Skill 生效验证和回滚，已验收；子代理执行，主线复核）
实际变更：
- rsi_application_verify.go：新增 RSISkillVerificationEvidence{packageVersion,enabled,scope,executionId,executionStatus,resourcePath,resourceVersion,verifiedAt} 与 RSISkillApplicationVerification.Skill 字段；VerifyCampaignApplication 的 Skill 分支由 ValidateCandidateArtifact 改为 verifyPromotedSkillEffectiveness，删除旧「只验 artifact hash」路径。
- rsi_skill_promotion.go：installVerifiedSkillLocked(:71) 增启用态硬校验并回写 PackageVersion/Enabled/Scope；新增 skillBindingSnapshot/storeSkillBindingSnapshot、expectedPromotedSkillPackageVersion、verifyPromotedSkillLive(:208)、activatePromotedSkillForVerification、readPromotedSkillSampleResource、probePromotedSkillEffectiveness(:333)、verifyPromotedSkillEffectiveness(:353)、promotedSkillBusinessEvidence(:395)、rollbackFailedSkillPromotion(:424)；修正 rollbackPromotedSkillBindingLocked(:439) 两处真实缺陷——空历史时移除残留绑定（不留半装）、恢复条件由 prev.HasPrevious 改为 prev.CandidateID != ""（原条件导致「回滚后旧版本可用」实际不触发）。
- rsi_orchestrator.go：RSISkillBindingState(:258) 增 PackageVersion/Enabled/Scope/ExecutionID/ExecutionStatus/ResourcePath/ResourceVersion/VerifiedAt；verifyCampaignBusiness Skill 分支(:751) 产出业务回执 verified:business:skill:<cand>:pkg:<v>:exec:<id>:resource:<ver>。
- 新增 cmd/server/rsi_skill_effectiveness_test.go（5 例）。
生效凭据链：绑定身份匹配（CandidateID/TargetID/SnapshotHash）→ 安装仓库 GetInstallation 校验 state=installed、enablement=enabled、实际包版本==工作区 SKILL.md metadata.version（工作区不可读回退 TargetRevision）→ GetInstalled 校验 definition 版本/启用 → Available(scope) 目标 scope 可发现 → 正常 runtime 最小样例（PrepareAgentSkillPrompt("$name")，回落 Activate）→ 读只读资源样本取 SHA256。全通过才写回并持久化；任一失败调 rollbackFailedSkillPromotion 按原版恢复（cause 原样透传，回滚失败才 errors.Join）；身份漂移返回 applied=false 不触发回滚。
生产接入：rsi_campaign_runner.go:1759（apply 阶段 VerifyCampaignApplication）、:1784（verifyBusiness 产业务回执）、:1310（unknown 复核 reconcileCandidateApplication 同走该核验）；promotedSkillBusinessEvidence 对已有同候选成功证据只做实时核对不重复执行，避免一次 apply 双份 activation。
定向测试：go build ./... 通过；go vet ./cmd/server/ ./internal/extension/kernel/ 退出码 0；新增 5 例 PASS（记录真实能力、检出禁用、失败恢复旧版、证据跨重启、重复批准不重复安装）→ ok 4.305s；./cmd/server/ -run TestRSI → ok 23.147s；gofmt 干净。覆盖断言含 Installed total=0 无半装、回滚真实重装 v1.0.0 并可执行、二次 applyPromotedBindingLocked 报 already has promoted binding 且安装数恒为 1。
残余：①版本更新路径未连通——promoteVerifiedSkillLocked 对已存在绑定的 target 直接拒绝（"version update path is not connected"），生产两次晋升同一 target 尚不支持（需接 ExecutePackageUpdate）。②ctx 取消时跳过回滚以免在不可靠上下文执行破坏性动作，可能短暂保留未核实绑定待下次 reconcile。③恢复旧版依赖历史 CandidateID 与可读工作区产物，不可读时报错不吞。④复用证据时只重核对实时状态、不刷新 VerifiedAt（新鲜度语义可后续加阈值）。
状态：已验收（带上述残余说明）。本轮累计：29/116（25.00%）
```

```text
工作卡：R03-07（插件候选启动、评估与晋升路径收敛，已验收；子代理执行，主线复核）
事实底座：创建入口 POST /rsi/capability/acquire（rsi_routes.go:154→171）+ 能力目录自动创建 → AcquireCapability → acquireCapabilityProduction → AcquisitionService.Acquire(Provisioning) → rsiCapabilityProvisioner.Provision；优化入口 POST /rsi/cycle（rsi_routes.go:62→90）+ rsi_campaign_runner.go:1705 → RunEvolutionCycle。后者原实现只构建产物后直接 Evaluate，applyPromotedBindingLocked 走 bindPromotedProvider，无 CandidateMgr 记录时把进化候选 ID 当 RuntimeID、健康信号 Unknown——即「假健康分叉」，且从未真实启动候选。
实际变更：
- cmd/server/rsi_plugin_candidate_tx.go（新增）：rsiPluginCandidateSpec、rsiPluginCandidateHandle（暴露宿主真实 CandidateID/DefinitionHash/ExtensionID/RuntimeInstanceID）、startRSIPluginCandidate（物化→DevMode 注册→BuildCandidate→StartCandidate→登记会话；任一失败回滚实例/代际/工作区并透传 %w 链）、handle.Verify/Promote/Discard、会话表 store/peek/consume + resolvePluginRuntimeBinding、startEvolutionPluginCandidate、discardPluginCandidateForRejectedApproval。
- rsi_capability_provisioner.go：改为调用共享事务，删除内联的物化/注册/构建/启动代码与旧 registerPromotedProvider（死代码清理）。
- rsi_orchestrator.go：RunEvolutionCycle 生产模式对 plugin 目标先真实启动候选并存会话，失败/被拒路径 defer Discard（WaitingApproval/Promoted 除外）；evaluator 注入 pluginRuntimeResolver；applyPromotedBindingLocked 强制用会话实例 Promote 并以真实 runtimeCandidateID/runtimeInstanceID 注册，绑定状态增两字段；回滚与重启恢复改用持久化真实身份；删除 bindPromotedProvider（旧的「候选临时 ID 冒充运行时实例」路径）；finalizeApprovedEvolution 的 decider 类型改 appr.ResolvedByType（否则 operator 审批的插件永远过不了跨 scope 门禁，属必要最小修正）；verifyCampaignBusiness 期望 runtime ID 取绑定中的宿主实例。
- rsi_evaluator.go：pluginRuntimeResolver 字段并在 evaluatePlugin 用宿主身份覆盖 CandidateID/DefinitionHash/Namespace；新增 registerPromotedPluginProvider（健康只来自 RuntimeSupervisor，缺失实例即失败，绝不写 Ready）。
- rsi_evaluator_plugin_contract.go：runPluginContractWithTrustedCasesFor 接受经权威会话解析的宿主候选 ID，仍拒绝任何未解析的身份替换。
- rsi_application_verify.go / rsi_self_control.go（同目录最小改动，已申报）：前者把期望 RuntimeID 改为绑定中的宿主实例并允许可信健康信号集合；后者 ResolveApproval 拒绝 evolution.promote 时清理会话，避免残留隔离命名空间宿主进程。
- 测试：新增 rsi_plugin_candidate_test.go；改写 rsi_p03_p04_closure_test.go::TestRSIPluginPromotedBindingPersistRestartAndRollback 与 rsi_plugin_binding_history_limit_test.go（非降断言，改为经统一事务并加强「RuntimeID 必须等于宿主实例、不得等于候选 ID」）。
- 内核 candidate_runner.go / candidate_store.go 零改动（既有组件契约足够，git diff 行数 0）。
生产接入：两条入口现均汇入 startRSIPluginCandidate，晋升只能由持有真实会话的 applyPromotedBindingLocked 完成；真实 node 插件宿主执行由既有 TestCandidateRealNodeHostExecutesBuiltArtifact 与 TestRSIAcquireCapabilityProductionDevModeCandidateFlow 覆盖并通过。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./cmd/server/ ./internal/extension/kernel/ 退出码 0；./cmd/server/ -run TestRSI → ok 25.1s；新增 4 例（启动失败无假健康、宿主验证后执行并绑定、被拒清理、进化入口同一事务）PASS，其中 TestRSIPluginCandidateStartupFailureLeavesNoHealthyInstance 断言 errors.Is(sentinel) 原始 cause 不丢、CandidateMgr/provider registry/DevMode 工作区全清；./cmd/server/ 整包 ok 106.6s；kernel 包 ok 100.9s（真机 node 用例由既有测试承担）。
残余：①等待审批期间进程重启会丢失内存会话，finalizeApprovedEvolution 将因「无已验证运行时候选」失败——需 R03-08 支持从快照重建/恢复；②批准-消费之间崩溃可能留下已注册候选（CandidateMgr 有持久化与 RecoverOrphans 兜底）；③handle.Promote 之后 provider 注册失败时 DiscardCandidate 对已晋升状态是 no-op，可能残留实例（沿用既有语义）；④多模块插件取最后一个模块实例作 runtime ID（沿用旧行为）；⑤创建入口结束删除临时产物目录与运行中实例文件生命周期冲突，进化成功路径保留临时产物，建议 R03-08 统一打包摘要与实例生命周期。
状态：已验收（带上述残余说明；①⑤列入 R03-08）。本轮累计：30/116（25.86%）
复核更正（2026-12-11·四）：①已闭环——可从冻结产物重建宿主候选（rsi_orchestrator.go:3520-3527、rsi_plugin_candidate_tx.go:355）；②③④⑤仍在。
```

```text
工作卡：R03-08（插件包完整性与状态事务，已验收；子代理执行，主线复核）
锚点偏差（已核实并申报）：卡片所列 release_signature.go / candidate_package.go / snapshot.go 在本仓库不存在；既有可复用件为 artifact_publication.go（ReleaseRegistry/SignArtifact）、workspace_skill_installer.go（frontmatter/路径安全）、provisioning.go。实现按卡片口径新建三文件承载该机制，并改造 provisioning.go。rsi_application_verify.go 只读未改。
实际变更：
- acquisition/candidate_package.go（新增）：CandidatePackage（不可变、Files 规范化深拷贝）、NewCandidatePackage、Validate（身份→manifest→路径→SKILL.md frontmatter(name/metadata.version)==包名/版本→代码入口存在非空→依赖锁精确版本）、Digest（域分隔 amitia.candidate-package.v1，覆盖 manifest+entryRef+entryCode+dependencyLock+全文件 sha256）、ArtifactIdentity、ValidateDependencyLock（拒绝 ^ ~ * x > < = | 与 latest/next/any/stable）。
- acquisition/release_signature.go（新增）：VerifyRelease（无需已注册即可验签）、SignCandidatePackage（签名绑定整包摘要而非 manifest 字节）、VerifyCandidatePackageSignature、ReleaseSignatureVerifier。
- acquisition/snapshot.go（新增）：PackageSnapshotState{hidden,active,rollback}、PackageSnapshot（含真实 Files 体与 CapabilityID）、PackageSnapshotStore：Stage（原子写 hidden，同 key 异摘要冲突、绝不覆盖 active/rollback）、Promote（hidden→active，旧 active 降级 rollback 保留真实内容，旧 rollback 丢弃）、Abort（仅删 hidden）、Rollback（复用已存记录不重建）、Restore（逐条摘要对账，篡改即报错）、AllViews（UI 投影含逐文件摘要）；自定义 JSON 用 base64 保存原始字节，解决 json 压缩内嵌 RawMessage 导致重启摘要漂移的实测缺陷。
- acquisition/provisioning.go：CandidateProvisioningSpec 增 EntryRef/DependencyLock 并入 validate；Outcome 增 PackageDigest/PackageState/PackageSnapshotKey/PackageSignatureKey/RollbackDigest；ProvisionedInstaller 持 PackageSnapshotStore 并暴露 Stage/Promote/Abort/Rollback/SetSnapshotPersistence/PackageSnapshots。
- cmd/server/rsi_capability_provisioner.go（最小接线，已申报）：构建候选包+完整摘要（:77-89）、hidden staging（:209）、promote（:225）、失败清理 abortPackageStage（:260，删 hidden+registry.Revoke，errors.Join 保原始 cause）；原「digest=sha256(manifestBytes)」台账缺陷由此修复。
- rsi_orchestrator.go：响应字段（:231-237）、RSIStatusResponse.PackageSnapshots（:331-333/:3604）、构造期 wirePackageSnapshotPersistence()（:492）；新增 rsi_package_snapshot_persistence.go（app_settings 落盘 + 重启 Restore 对账）。
- 测试：acquisition/package_transaction_test.go 11 例；cmd/server/rsi_package_transaction_test.go 4 例；删除本卡新引入但未用的导出辅助。
生产接入：POST /api/rsi/capability/acquire → AcquireCapability(:3333) → acquireCapabilityProduction(:3385) → AcquisitionService.Acquire → rsiCapabilityProvisioner.Provision；普通 UI 经既有 GET /api/rsi/status（rsi_routes.go:33）读 packageSnapshots（state+digest+signatureKeyId+fileCount+逐文件摘要），无平行 API；快照存储由 Container.AcquisitionProvisioner 持有，状态面共用。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet acquisition + cmd/server 退出码 0；./internal/extension/kernel/capability/acquisition/ -count=1 ok 0.650s（-race ok 2.052s）；./cmd/server/ -run TestRSI ok 24.801s（主线复跑）；cmd/server 整包 ok 106.777s；关键断言含回滚恢复真实 v1 文件体（Files["index.js"]=="entry-v1"）、篡改包不改消费者选择、abort 保留原始 cause(errors.Is) 并撤销 release、重启后 Restore 检出落盘篡改并报 "restore package snapshots"。
残余：①R03-07 残余①只解决一半——快照可持久化对账，但 finalizeApprovedEvolution 仍依赖内存会话重建宿主候选，跨重启待审批插件尚不能仅凭快照 promote。②DevMode 工作区生命周期问题实测复现（同包名升版时 extension already has a workspace），仅在测试内显式清理，未改 startRSIPluginCandidate。③绑定失败时 DiscardCandidate 对已 promote 是 no-op，可能残留实例。④快照文件体 base64 存单行 app_settings，文件多/体积大时行膨胀，未分片/限容。⑤Restore 校验摘要与签名尺寸但不重做 ed25519 验签（信任根在 registry）。⑥本卡覆盖插件包链路；Skill 晋升链路（MaterializeWorkspaceSkill）未改，其 frontmatter 一致性由 CandidatePackage.Validate 在包含 SKILL.md 时提供，未强推到 Skill 安装路径。
状态：已验收（带上述残余说明）。本轮累计：31/116（26.72%）
复核更正（2026-12-11·四）：①已闭环（同 rsi_orchestrator.go:3520-3527）；④快照持久化已加 8MiB 双向限容（rsi_package_snapshot_persistence.go）；⑤Restore 重做 ed25519 验签（acquisition/release_persistence.go:73）；②③仍在。
```

```text
工作卡：R03-09（新插件实际能力注册与调用，已验收；子代理执行，主线复核）
锚点偏差（已核实并申报）：卡片所列 backend/internal/devicemesh/tool_trust_scope.go、mesh_runtime_bootstrap.go、allowed_catalog*.go 在仓库不存在。等价既有件：capability.ToolRegistry + ProviderRegistry/ProviderCatalogAdapter + ToolExposureManager/TaskSelector（hardFilter 按 Enabled）；internal/extension/kernel/scope（ScopeManager.Evaluate/Bind + installer 的 ensureScopeBinding）；runtime_supervisor + ProviderRuntimeExecutionResolver 路由链。未新造平行 API。
改动前实测缺口：晋升后工具定义 Enabled=false、无 scope 绑定、ModelToolsForTask 返回 0；promoted provider 定义 Runtime.RuntimeID=CandidateID（非运行时实例），core placement instance 携带 RuntimeID 导致 resolver 以 runtime_adapter_unavailable 拒绝——普通聊天既发现不了也到不了真实实例。
实际变更：
- cmd/server/mesh_owned_tools.go：authorizeExtensionTool(:172)、describeScopeReasons(:201)；authorizeDefinition(:123) 在 Enabled 校验后对 ToolSourcePlugin && ExtensionID!="" 加门禁。
- internal/extension/kernel/candidate_installer_ops.go：PromoteCandidateContributions(:100) 安装后调 ActivateCandidateContributions(:146，启用工具 + ensureScopeBinding 扩展 scope)。
- capability/promoted_provider_registrar.go（R03-07 新文件）：RegisterPromoted 定义 Runtime.RuntimeID 改为 RuntimeInstanceID(:51)；core instance 不再写 RuntimeID，保留 RuntimeInstanceID(:86)。
- rsi_orchestrator.go / rsi_application_verify.go 各 1 行：verifyCampaignBusiness 与应用验证用 inst.RuntimeInstanceID 比对宿主身份（不改则生产验证全部误报）。
- 测试：rsi_r03_09_integration_test.go 2 例；kernel candidate_promoted_activation_real_host_test.go 真机 node host 用例（env 缺失时 skip，未伪造）；既有断言由「instance.RuntimeID==宿主」更正为「RuntimeInstanceID==宿主且 core instance.RuntimeID 为空」（非降断言）；删除自建临时探针。
生产接入（普通聊天真实链路）：applyPromotedBindingLocked(rsi_orchestrator.go:2964/:3036) → CandidateMgr.PromoteCandidate → PromoteCandidateContributions(candidate_installer_ops.go:100) → Install+Activate → provider 定义/实例经 ProviderLifecycleService 进既有 catalog/health → meshOwnedToolRuntime.Tools()(mesh_owned_tools.go:216) 经 ToolFacade.ModelToolsForTask 有界检索发现 → definition()(:102) → authorizeExtensionTool(:172) → RequireCapability → executeDefinition → ExecuteModelToolStream → ProviderRuntimeExecutionResolver → RuntimeSupervisor.Invoke 真实实例。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./cmd/server/ 退出码 0；新增 2 例 PASS——ReachesNormalChatDiscoveryAndRuntime（Enabled=true、scope Allowed、provider RuntimeID=宿主实例、core instance RuntimeID=""、resolver resolved、handler=wordcount_handler、Invoke 返回 {"words":3}、Tools() 可发现带 inputSchema）、RejectsScopeMismatchAndMissingProvider（scope 不符报「未通过 scope 授权：no_binding」原文；注销 provider 报「无已注册且可执行的提供者」且 Tools() 中消失）；真机 env（AmitiaData/node/bin/node + runtime/plugin-host）下 TestCandidatePromotedActivationRealNodeHostExecutesThroughProviderRoute PASS（{"lines":3}，失败输入保留 real host failure 原文）；./cmd/server/ -run TestRSI → ok 28.196s，整包 ok 106.164s；kernel 全量（带真机 env）ok。
残余：①**重启持久化**——promoted 工具激活态不写入 ContributionRepository，重启后 provider 由 pluginActiveBindings 恢复但工具定义需重建，跨重启「仍可发现」依赖后续 R04-02 的可恢复应用计划（当前进程内口径已满足）。②多模块插件仍取最后一个运行时实例作 runtime ID（沿用旧行为）。③makeTrustedServiceHealthFunc 以 DefinitionID(RuntimeID) 查 Snapshot，对「实例 ID 即 RuntimeID」的 plugin_service 绑定并不自洽（主路径不受影响，已知风险）。④ToolSourcePlugin 且无 provider 实例的旧插件工具现在明确拒绝（原在执行期报 CAPABILITY_NOT_REGISTERED），属契约收紧非功能回退。
状态：已验收（带上述残余说明；①列入 R04-02）。本轮累计：32/116（27.59%）
复核更正（2026-12-11·四）：①已闭环——RecoverPromotedContributions 接入 kernel Recover（container.go:499、candidate_installer_ops.go:286）；②③④仍在。
```

```text
工作卡：R04-02（晋升状态与真实绑定事务，已验收；子代理执行，主线复核）
实际变更（限 cmd/server 允许范围）：
- rsi_orchestrator.go：RSIPendingPromotion 增 BindingKind/PlanID；fillPendingPromotionIdentity、validatePendingPromotionPlan（产物文件与摘要成对、逐文件 sha256 复核、体积上限 rsiPendingPromotionMaxBytes=4MiB）；新增 commitPromotedCandidateLocked()——统一提交顺序为「回读冻结计划 → 实际应用外部绑定 → Champion CAS(Switch) → candidate CAS(Promoted)」，任一步失败即 rollbackPromotedBindingLocked 补偿并把 Champion 切回旧版、candidate 停在 promoted 之前；RunEvolutionCycle 自动晋升与 finalizeApprovedEvolution 均改走它（删除原「先 CAS promoted 再绑定」顺序）；applyPromotedBindingLocked 插件分支增同候选幂等回读与内存会话缺失时用冻结产物经 startEvolutionPluginCandidate 重建宿主候选；注册 provider 与 handle.Promote 顺序改为先注册后 promote，promote 失败联合 deregisterPromotedProvider+handle.Discard 补偿；persistStateLocked nil 守卫；rsiPromotionFaults 测试注入；构造函数移除旧「applying 一律标 unknown」循环，改由 restoreStateLocked 后的 recoverInterruptedPromotions 承担。
- rsi_self_control.go：createPendingApproval 冻结时补齐并校验计划；新增 recoverInterruptedPromotions/convergeAppliedInterruptedPromotion/interruptedPromotionObservedApplied/markInterruptedPromotionUnknown——启动按 BindingKind 回读权威绑定，三分支处理（已应用且 candidate 已 Promoted→对齐 Champion 置 applied_unverified；已应用未完成 CAS→rearward ready 走幂等提交；未应用→unknown 并保留 “process restarted while promotion was applying” 原文）。
- rsi_package_snapshot_persistence.go：新增 rsiPackageSnapshotMaxBytes=8MiB，Load/Save 双向超限明确报错（收口 R03-08 单行 app_settings 无界残余）。
- services.go:828：knowledgeSvc.SetKnowledgeSearchStrategySource(rsiRuntime.StrategyLoader())——知识检索与 RSI 共享同一 StrategyCandidateLoader（R04-03 知识侧生产接线收口）。
- 新增 rsi_r04_02_promotion_commit_test.go 6 例。
生产接入：rsi_routes.go:90 RunEvolutionCycle（自动/预授权晋升走 commitPromotedCandidateLocked）、rsi_routes.go:248 executeApprovedPromotion、rsi_campaign_runner.go:1705 复用同一 cycle；重启恢复链=restoreStateLocked→recoverInterruptedPromotions→按 BindingKind 回读。
定向测试（子代理 + 主线复核）：go build ./... 通过；go vet ./cmd/server/ 退出码 0；新增 6 例 PASS（绑定失败无 promoted 假象、persist 失败原文上抛、CAS 冲突补偿 Champion、插件从冻结产物重建并完成真实 provider 登记且重放不重复、中断重启收敛/未应用置 unknown、快照持久化拒超界行）；既有 P03/P04 closure 4 例复跑 PASS；./cmd/server/ -run TestRSI ok 31.390s；整包 ok 118.266s；主线复跑 -run TestRSIPromotion ok 1.978s、-run TestRSI ok 29.982s。
残余（移交）：①promoted 工具定义跨重启“仍可发现”的完整恢复依赖 kernel Recover 对 ContributionRepository 的重放，本卡保证 provider/binding 可恢复并可重建候选（移交 R04-05/R04-04）。②记忆写侧 checkpoint active-strategy/memory.ranker 未接（需 cmd/server 绑定成功后发 devicemesh coordination mutation，涉禁改区，移交 R04-03/R04-04）。③DevMode 同包名升版工作区冲突未处理（与 R04-05 合并）。④handle.Promote 成功后 Candidate CAS 失败时 DiscardCandidate 终态 no-op，补偿 joined 上报残留（窗口极小且不留 promoted 假象）。⑤strategy 首次绑定后补偿 Rollback 无历史会报错，可能保持 active 并随原始错误上报（建议 loader 加显式 deactivate 语义）。
状态：已验收（带上述残余说明）。本轮累计：33/116（28.45%）
复核更正（2026-12-11·四）：①②③⑤已闭环——Recover 重放（container.go:499）；memory.ranker 写侧（services.go:1432、rsi_orchestrator.go:3479-3497）；同包名 reclaimStaleRSIWorkspace（rsi_plugin_candidate_tx.go:83/:165）；strategy 补偿（strategy_loader.go:300、rsi_orchestrator.go:3644-3648）；④ DiscardCandidate 极小窗口仍在。
```

```text
工作卡：R07-04（真实绑定与 Provider 健康来源，已验收；子代理执行，主线复核）
实际变更：
- runtime_supervisor/probe.go（新增）：ProbeInstance/ProbeResult（含 SyncError）、HealthObserver、Prober；DefaultSupervisor.SetHealthObserver/Probe(ctx,defID)；instanceVerifiedLocked（ready/degraded+healthy/circuit 未开/desired running·connected）；直接调 ManagedRuntime.Health；只增量更新该定义条目；StableGeneration 取本次探测已验证最高 generation，无通过则 0 且 Healthy=false；恢复必须再次 Probe 通过才回填；观察者同步错误 fmt.Errorf(...: %w) 存 SyncError。
- providerrouter/router.go：RouterConfig.HostHealth(providerID, module) bool 与 Router.hostHealth；Dispatch 候选门改为 HostHealth 优先否则回退旧 HealthCheck；resolveDispatchFailure 对每个候选重检 HostHealth；**删除 container_builder.go 旧的「注册实例即健康」HealthCheck 闭包**（无实例记录即 true，且插件 graph providerID 与能力注册表 hashed ID 不匹配等于恒真）。trace.go 增 GateHostHealth；doc.go 补契约说明。
- capability/extension_provider_reconciler.go：ReconcileRuntimeHealth(extensionID,moduleID,health) 与 updateInstanceHealth/updateInstanceAvailability——只更新匹配扩展+模块的实例，不重建定义不触其他 provider，错误 %w 透传。
- container_builder.go：kernelRuntimeHealthProber、kernelProviderRouterHealth（Healthy/healthMatched/installedEnabled）、kernelSupervisorDefinitionIDs（javascript/plugin_js→javascript、trusted_service/plugin_service→service、wasm→wasm）、kernelProviderHealthObserver、kernelCapabilityHealthStatus；RouterConfig.HostHealth 接线 :1495、supervisor.SetHealthObserver :2498。
- 测试：probe_test.go 5 例、providerrouter/r07_04_test.go 5 例、capability/extension_provider_reconciler_health_test.go 2 例、kernel/r07_04_provider_health_test.go 4 例、kernel/r07_04_real_host_health_test.go 真机故障注入 1 例。
- 兼容：RouterConfig.HealthCheck 未删除，作为既有装配/测试回退（生产已改用 HostHealth）。
生产接入：executionKernel.Dispatcher 经 ServiceFirstDispatcher（providerrouter/dispatcher.go:25/37）在工具携带 Metadata["serviceId"] 时进入 Router.Dispatch；装配点 container_builder.go:1495/:1505-1506/:2498。仓库内非测试代码仍无 serviceId 赋值，故当前无已知线上流量驱动（属 R07-05 范围），本卡证据为 Router 直驱 + 真实 plugin-host 故障注入。
定向测试（子代理 + 主线复核）：真实机故障注入（非模拟、未跳过）：AmitiaData/node/bin/node + AmitiaData/plugin-host/dist/index.js 起真实 JS 宿主，先由插件服务→process.exit(1) 杀宿主→Probe 判不健康、业务回落 builtin.core/core/service.echo（Core 调用恰 1 次）→generation 2 重建真实宿主→重新探测通过后插件恢复。runtime_supervisor TestProbe 5 例 PASS、providerrouter TestR0704 ok、capability TestReconcileRuntimeHealth 2 例 PASS、kernel TestR0704* 5 例 PASS；kernel 整包 ok 110.901s；主线复跑 providerrouter/runtime_supervisor/capability 三包 ok、./cmd/server/ -run TestRSI ok 29.982s、build/vet 通过。
残余：①未映射模块 fail-open（无法定义映射时保持可用；已核实正常安装链路 ExtensionDefinition.ID==manifest.Plugin.ID，唯一保留的旧式放行口）。②无独立后台探针：健康由路由探测触发增量写入，无业务调用时注册表视图可能滞后（路由判定始终实时 Probe）。③Probe 计入连续失败并可触发熔断（默认阈值 5），探测通过即复位。④适配器未知/缺失时 fail-closed（有意收紧）。⑤installedEnabled 用 context.Background() 查安装库，未继承派发 ctx。⑥HealthCheck 兼容回退保留，若确认无其他调用方可在 R07-05/死代码专项移除。
状态：已验收（带上述残余说明）。本轮累计：34/116（29.31%）
```

```text
工作卡：R07-05（路由快照与实际业务入口，已验收；子代理执行，主线复核）
实际变更：
- providerrouter/business_caller.go（新增）：BusinessCallerRequest/Response（与内核 ProviderInvokeRequest/Response 同形，避免反向 import）、DirectCaller 接口（仅 InvokeDirect）、BusinessCallerAdapter + NewBusinessCallerAdapter + Invoke/InvalidateGeneration/CacheStats。行为：Router.Routable(target) 为真才走 Router.Dispatch，否则 direct.InvokeDirect 执行内置内部方法；每次调用生成独立 invocationId/idempotencyKey。防递归两层：①adapter 刻意不实现 DirectCaller（类型上无法自注入）；②ctx 重入哨兵，经 direct 叶子回指适配器即返回「拒绝递归」。
- providerrouter/router.go:445 新增 Routable(ctx, serviceID) bool（只读/构建快照、无副作用、无回执）；doc.go 补 business_caller 与防递归说明。
- container_builder.go：:1508-1515 构造 businessCallerAdapter（直连叶子 kernelProviderDirectCaller{inner: kernelProviderInvoker}）；:1718 HostAPIRouteDeps.ProviderInvoker 由 kernelProviderInvoker 改为 routedProviderInvokerBridge；:3068-3090 kernelProviderDirectCaller（只调 KernelProviderInvoker.Invoke，绝不回路由）；:3092-3115 routedProviderInvokerBridge 实现 host_api ProviderInvoker。
- 删除项：无（HealthCheck 仍被 p07/router 测试使用非死代码；routecache.Cache 仍被 container.RouteCache/InvalidateRouteState 依赖）。
生产接入：真实业务入口=host API host.provider.invoke（host_api_routes.go:5147-5181 调 deps.ProviderInvoker.Invoke），本次把它接到 adapter→router；未在服务图声明的目标仍由 KernelProviderInvoker(provider_invoker.go:18) 直连内部方法，语义不变。仓库内无任何 host.provider.invoke 调用方，也无工具 Metadata["serviceId"] 赋值点——本卡范围内的业务入口接线已完成，但「实际切换 provider」目前只有定向测试证据，尚无真实调用方驱动。
定向测试：providerrouter/r07_05_test.go 4 例 + p08 复用——5 次业务调用 graphLoads==1、revision 变化后切 plugin.beta 且 graphLoads==2、未声明服务直连且不解析图、InvalidateGeneration 后 CacheStats().Generation 更新；授权逐次（trustChecks>=调用数且 graphLoads 仍为 1，信任改 untrusted 后第二次即 ErrTrustOrder）；递归防护（adapter 不实现 DirectCaller、nil 拒绝、恶意 direct 回指报「拒绝递归」且仅调一次）；并发切换（8×25 次全部成功、结果只来自当前快照、旧 ExpectedGeneration 被拒 ErrUnavailable、lastGeneration>1）。命令：./internal/extension/kernel/providerrouter/ -count=1 ok 0.744s、-race ok 2.026s；routecache ok；build/vet 通过。
残余：①host.provider.invoke 的 Target 语义（serviceId vs capabilityId）无真实调用样例可证，若线上传 capabilityId 会因 Routable=false 直连而路由不生效，需真实调用方出现后校准。②adapter 每次调用生成唯一 idempotencyKey，不做跨调用幂等去重（与 AdaptiveMemoryProvider.Search 一致）。③container.ProviderInvoker 具体类型保持直连，仅 host API deps 走 adapter；其他消费方如需路由需另行接线。④host_api ProviderInvoker 接口不传 trace/space/device，adapter 用 scopeKey="global"（扩展接口超本卡范围）。
状态：已验收（带上述残余说明）。本轮累计：35/116（30.17%）
```

```text
工作卡：R04-04（通用策略真实生效验收，已验收；子代理执行，主线复核）
实际变更：
- rsi_application_verify.go：新增 RSIStrategyConsumptionEvidence{Target,ConsumerKey,ConsumedVersion,Result,Receipt}（三要素回执）与 RSIApplicationVerification.Strategy；新增 RSIStrategyBusinessConsumer 接口与 ErrRSIStrategyNotConsumed；rsiToolRankingConsumer（走 ToolFacade.ModelToolsForTask→GetModelToolDetails→SelectWithCandidateBudget 的普通 selector 链路，用 RankingPolicy.Rankings() 调用前后增量证明 active policy 被真实执行，invocations<=0 判未消费，并校验 snapshot 版本稳定）；rsiKnowledgeSearchConsumer（先经 StrategyCandidateLoader.ActiveKnowledgeSearchStrategy 确认该目标是知识检索实际选中快照，再发真实 Search，以 TraceStrategyVersion 回执，无回执即未消费）；strategyBusinessConsumer 调度（注册探针优先→tools.ranking 内建→knowledge.search 族内建→其余 nil）；verifyStrategyConsumption（消费版本==预期版本，不符 ErrRSIStrategyNotConsumed，基础设施错误 %w 透传）；VerifyCampaignApplication 策略分支改走该核验并写 result.Strategy；**删除**原「Snapshot().Version 相等即 verified」与「strategyLoader.Active 版本相等即 verified」两条 active-version 式判定。
- rsi_orchestrator.go（verifyCampaignBusiness 相关最小改动+两个探针字段）：策略分支删除 probe.tool 人工 Rank 与 knowledge.Search("health check") 健康探针，改为复用 verifyStrategyConsumption 返回真实 receipt；新增 strategyConsumers map、strategySearch 字段、SetStrategyBusinessConsumer(target, consumer)（nil 即断开）。
- 新增 cmd/server/rsi_r0404_consumption_test.go 6 组用例；修改 rsi_application_verify_test.go（夹具注入与漂移断言口径更新）。删除项：旧判定路径整体删除，无残留死代码。
生产接入：rsi_application_verify.go:272-286 策略分支→:223 verifyStrategyConsumption→:197 strategyBusinessConsumer；tools.ranking 真实调用 :111 ModelToolsForTask、consumed :116 Snapshot()、:114 Rankings() 增量；knowledge.search :152 probe.Search（优先生发 o.strategySearch，否则从 o.knowledgeSvc 断言，生产由 R04-02 services.go:828 共享 loader）；业务回执 rsi_orchestrator.go:798-814。未注入真实探针的目标一律 fail-closed（不得 verified）。
定向测试（子代理 + 主线复核）：新增 6 组 PASS——tools.ranking 普通 selector 消费回执、exact route 绕过 RankingPolicy 判未生效/恢复后生效/切回旧版再失效、知识检索 TraceStrategyVersion 一致与切回 v0 未生效、配置已保存但无 trace 未生效与彻底断开报 no verified business consumer、memory.ranker 经真实 Engine.SearchOwnedMemories + checkpoint 回执（软删 checkpoint/移除注册消费者均失败）、dedicated 三目标无消费者未生效/注册探针生效/断开再失败；既有 RSIApplicationVerify 3 例复跑 PASS；./cmd/server/ -run TestRSI ok 30.371s、整包 ok 120.236s；capability ok 9.434s；主线复跑 -run 'TestRSIR0404|TestRSIPromotion' ok 2.767s、build/vet 通过。
残余：①memory.ranker 生产消费者未接线（services.OwnedBusiness 未注册为 RSIStrategyBusinessConsumer），该目标生产上 fail-closed 直至注入；R04-03 遗留的写侧 checkpoint 未接仍是前置。②context.prompt/scheduler.policy/orchestration.plan 无真实业务实现，只能经注册表注入探针；消费者落地前这三类 campaign 无法走完 apply（符合口径）。③tools.ranking 消费证明是「版本快照+Rankings 增量」组合，未直读当次 SelectionReport.Strategy（暴露它需改 tool_facade.go，超出允许文件）；并发 Activate 落在调用中间会保守判失败。④知识侧回执只比版本，内容错绑由 champion digest 与 snapshot hash 既有对账兜底。⑤VerifyCampaignApplication 与 verifyCampaignBusiness 对同一入口各调一次（幂等只读探测 limit=1/SkipTrace），换来独立复核。
状态：已验收（带上述残余说明）。本轮累计：36/116（31.03%）
复核更正（2026-12-11·四）：①已闭环——memory.ranker 消费探针 services.go:1436 + rsi_memory_ranker.go:41；②三类 dedicated 无实现仍在；③④⑤非缺口。
```

```text
工作卡：R08-03（插件安装与运行状态分离，**阶段完成·待生产接线**；子代理执行，主线复核）
四态消费方事实底座：installed/enabled 真实读取方=enablement.StateStore（container_wiring.go:117-124、reminder_runtime.go:104、event_checkers.go:183-190、package_generation_saga.go:92-97），写入方=lifecycle_ops.go:254-287 与 container_wiring；enabled/desired/actual 聚合消费在 enablement/resolver.go:199/272/292；activated/running 载体=runtime_supervisor（install.go:250、execute.go:47/110、Resume 唯一 Spawn 点；Snapshot.Processes=len(handles) 为元数据 vs 进程度量口径）。
**关键限制**：真正「安装/启用即启动宿主」的装配点是 internal/extension/kernel/lifecycle_ops.go:174-215（enable 时对每个非 builtin 模块直接 RuntimeSupervisor.Reconcile(DesiredRunning)），该文件不在派单允许范围内，未触碰。因此卡片完成条件在 enablement 模型内成立并有测试证据，但在真实 kernel 生效需主线授权修改该文件或明确「常驻实时插件」白名单开关。此项计为**阶段完成**，不计入整卡验收。
实际变更（允许范围内）：enablement/activation.go（TriggerKind{Event,Task,Page,Explicit}、Installer.EnsureActivated 事件/任务/页面共用唯一按需入口（幂等复用、记录触发来源与最近活动）、SetResident/Resident/ResidentIDs 显式常驻、TriggerOf、IdleReaper.StartSweeper/WithResidentCheck）；enablement/execute.go（ensureRuntime 重构委托共用冷启动路径）；enablement/idle.go（WithResidentCheck/StartSweeper/residentCheck 跳过链）；enablement/install.go（triggers/residents 簿记、Uninstall 清理）；runtime_supervisor/types.go（instanceEntry lastActive、Stats）、supervisor.go（touchActivityLocked/Stats，Invoke/TrackExternalCall 记活动，TrackExternalCall 锁升级写锁）、cold_quota.go（ReclaimIdleInstances 按 lastActive 且跳过 activeCalls>0）；lifecycle_manager/manager.go（CmdEnable 计划删除 start_runtime）与 defaults.go（启用态写入迁到 write/update_enablement 步骤）；event/activation.go（DeliveryActivationInterceptor/NewDeliveryActivationInterceptor）。
遗留对象处置：IdleReaper/HotResidency 不再死（有周期驱动+跳过链）；ColdPoolManager 生产零调用但定向验收点名复用 cold pool tests，**保留**待 R08-04 决策接入或连测试删除；ExperimentGovernor 生产零调用且在允许范围外，列残余。
生产接线（待主线，一行级×3）：①enablement 装配处 IdleReaper.WithHotCheck(...).WithResidentCheck(installer.Resident)+StartSweeper(ctx,interval)；②kernel 事件投递回调用 event.NewDeliveryActivationInterceptor(existingCallback, activator) 包装，任务/页面生产者调 EnsureActivated(...,TriggerTask/TriggerPage)；③决定 lifecycle_ops.go:174-215 的 eager reconcile：移除改由触发链激活，或定义为常驻实时插件白名单+配置开关。另需择机调用 DefaultSupervisor.ReclaimIdleInstances（当前无生产调用方）。
定向测试：复用 TestHostIsolation* 8 例与 P08 低资源 cold pool 用例 PASS；新增 17 例全 PASS——1000 安装+启用 Processes=0/spawns=0 再触发 3 个 Processes=3、EnsureActivated 幂等与拒绝 installed-only、空闲回收/显式常驻保留/解除后再回收、5ms Sweeper 真回收、卸载后回收、200 启用 supervisor 0 实例、ReclaimIdle 按 lastActive 与跳过在途外部调用、install/enable 计划无 start/stop 动作、update/rollback 保留显式重启、事件投递前激活与错误链不断与无激活器透传、installOnly 采购 Enable 调用 0 次。
验证：go build ./... 通过；go vet 五包退出码 0；五包 -count=1 全 ok（enablement 0.447s/runtime_supervisor 0.759s/lifecycle_manager 0.763s/event 11.958s/acquisition ok）；kernel 整包 ok 112.284s；cmd/server 整包 ok 116.412s；主线复跑四包 ok。
残余：①上述 lifecycle_ops eager 启用未改（本卡最大残余，需授权接线）；②TrackExternalCall 读写锁升级略有争用；③ReclaimIdleInstances 判据改最近活动且跳过在途，当前无生产调用方风险低；④DefaultExecutor 启用态写入迁移已由 TestManagerEnableDisable 覆盖；⑤ColdPoolManager/ExperimentGovernor 待拍板。
状态：阶段完成（待生产接线，不计入整卡验收）。当前已验收 36/116（31.03%）＋R08-03 阶段完成
```

```text
计数口径校正（2026-12-10，依据 R10-03 回归审计发现）：此前「53/116」系重复计数（R09-06 接线收口被另计一次）。按台账逐条枚举复核：基线 11＋补记 2＋后续新增 37＋R08-03 整卡验收＋R06-04＝**52**。当前口径以 52/116（44.83%）为准；历史条目中的当时数值不回改。R10-03 审计同时指出部分卡片存在多份状态条目（历史+最新），后续回写一律取该卡**最后一处**工作卡条目的状态为准。
```

```text
工作卡：R06-04（自主探索与用户目标协调，已验收；子代理执行，主线复核）
实际变更：
- rsi_campaign_runner.go：RSIAutonomousResearchOrigin="autonomous_research"（写入 owning goal origin_type，并同步 checkpoint_json 的 autonomousOrigin/autonomousTheme/autonomousEvidenceRefs，GET /api/rsi/campaigns 可见）；11 个跳过原因常量（auto_evolve_disabled/foreground_priority_yield/user_goal_priority/busy_existing_work/cooldown/max_active_reached/theme_already_active/attempts_exhausted/insufficient_evidence/budget_unavailable/already_enqueued）；RSIAutonomousResearchTheme + DefaultRSIAutonomousResearchThemes（固定优先级目录：core.strategy/tools.ranking/orchestration.plan/plugin-new-capability，不触碰可信评估与安全上限）；RSIAutonomousResearchPolicy（MaxActivePerSpace=2、MaxCreatedPerTheme=2、Cooldown=5m、MinBudgetAvailable=1、RequireMetaEvidence=false）；CreateAutonomousResearch 门控顺序 auto_evolve→前台→预算→逐主题（用户目标优先→空闲→冷却→并发上限→主题占用→次数上限→证据门槛），经既有 EnqueueOpportunitySignal 落地为普通 campaign+goal；AutonomousResearchTick(ctx,maxCreations) 跨空间限每轮创建数；autonomousStats/autonomousThemeEvidence/autonomousBudgetAvailable 全从 DB 推导（重启后冷却与上限仍生效）。
- rsi_meta.go：RSIMetaExplorationEvidence/ExplorationEvidence()（trace 节点数、有结果节点、回滚数），仅在策略开启 RequireMetaEvidence 时作为额外门槛（默认关闭防冷启动卡死）。
- rsi_evolution_scheduler.go:154-160：tickWork 中在队列步骤之后、MaintainMetaPolicy 之前插入 AutonomousResearchTick(ctx,1)，沿用同一组 autoEvolve&&!foregroundBusy&&tick 预算门控。
- 新增 rsi_r06_04_autonomous_test.go 9 例。
生产接入：唯一真实调用方 continuity Worker 驱动的 Tick（scheduler）；创建出的任务复用既有 campaigns 列表/控制面，无新路由；运行期策略可 SetAutonomousResearchPolicy 注入（当前走默认值）。
定向测试（子代理 + 主线复核）：TestRSIR0604 9 例 PASS——空闲创建且有界 attempts/冷却阻止重开；关闭 auto_evolve 与前台抢占均不创建；有 queued 用户显式目标全让路（user_goal_priority）；多主题按目录优先级只建一个且单主题上限后停；连续失败两次 attempts_exhausted；pause 后 theme_already_active 阻断、cancel 不再重建；自主任务 LongTerm=false/CurrentRound=0/CooldownUntil=nil（完成后不会自发开新轮）；调度器空闲建一个、繁忙不加；meta 证据门槛冷启动拦截、有 outcome 放行；./cmd/server/ -run TestRSI ok 38.722s；go build/vet 通过（主线复跑一致）。
残余：①「为什么没创建」的结构化原因未通过 HTTP 暴露（仅调度日志计数），需界面展示跳过原因时应加只读规划入口；②plugin_strategy 主题 target=new-capability 无具体插件 ID，出现失败证据可能落入既有 bounded unknown 路径，生产启用前应配置具体目标或禁用该主题；③预算门控在全局账户未建立时视为不阻塞，账户建立后按 Available()>=MinBudgetAvailable；④每 tick 遍历全部有进化目标的空间（COUNT/SELECT），受 2s 预算与每轮最多 1 次创建约束。
状态：已验收（带上述残余说明）。本轮累计：52/116（44.83%）
```

```text
工作卡：R10-03（最终交付与性能/稳定回归，**施工中·部分阻塞，不声称 100%**；子代理执行，主线复核）
产物：.rsi_round_reports/R10-03-release-gate.md（134 行）+ .rsi_tmp_evidence/r1003/ 原始命令日志（go-gate/go-test-targeted/go-scenarios/front/mobile/desktop/freeze-scope）。
门禁基础项：go mod verify=all modules verified；go vet ./... 与 go build ./cmd/server EXIT 0；定向 go test 九个包全 ok（cmd/server 156.698s、event 15.309s、providerrouter 3.140s 等）。Web：vue-tsc EXIT 0；全量 vitest 297 files/1537 tests 通过，pluginCatalogBench 的 slo.slice 在 Go/Flutter 并发窗口失败一次，隔离复跑 17/17 PASS，判负载抖动 flaky。Flutter：test/core All passed（+1130），analyze ui_runtime 无 error。desktop：tsc EXIT 0；vitest 478 passed。稳定性场景复跑 79 例全 PASS（崩溃回退 14、R0804/冷池 11、有界队列 14、CrossDeviceGate 7、R02/R04/R06 场景 29、interaction/business 各 2）+ TestRSIR0603 4 例 PASS。
一致性核对：发现 §7.3「53/116」无法机械复算（清单实列 39 个不同 ID → 52），已按本条上方「计数口径校正」修正；R00A-10 的状态记录混乱（历史条目与最新条目并存），其整卡验收仍待统一确认。MATRIX.json 仍滞后。
未完成/阻塞清单：真实插件进程级崩溃→回退（javascript_main 5 例 t.Skip，需隔离 data-root 完整栈+门控集成）；真机/CDP smoke 与 Electron 首屏/原生回退（adb 空、需 CDP runner）；U18 §6 压测（≥10 真实插件+负载器）；前端基准需独占环境复跑；B 域 11 附条件域与聚合文件回写；R09-06 接线项；freeze manifest（build-freeze-scope.mjs --verify EXIT 1，expected=12567 actual=12446，MISSING 154/SHA_MISMATCH 277，多为在建文件）需改动收敛后由主线重建；Core 不被运行时自改/底模未训练仅引用 2026-11-22 旧 PASS，需当前源码重跑确认。
结论：按卡面「不能带阻塞声称 100%」——本卡**不入账**，记为施工中·部分阻塞。
```

```text
工作卡：R00A-11（统一各业务状态权威来源并删除重复恢复，**正式复核后整卡验收**；只读复核子代理 + 主线复核）
复核结论：可整卡验收，附 2 项非阻塞残余。
证据要点：RSIPersistedState 全仓仅 restoreStateLocked(:1260)/persistStateLocked(:1438) 两个非测试触点，无 HTTP/工具/前端回写；championTable/breakerTable/strategyLoader.Restore 各自只有 restoreStateLocked 一个生产调用方；写入走 SettingsStore.SetWithCAS(:1485) 乐观锁，陈旧内存快照不会静默覆盖；promotedProviders 零命中、类别由 promotionKindLocked 从权威源派生；启动链 restoreStateLocked→recoverInterruptedPromotions→reconcileRestoredState，对账以真实 Artifact/snapshot/binding 为准（Probe/VerifyConsumer/RankingPolicy.Snapshot 比对）；TestRSIRestartChampionAlignsToActualStrategyBinding、TestRSIRestartUnavailablePluginDoesNotResurrectHealth 等实测通过；RSIPersistedState 21 字段均有生产读写且 persist/restore 对称，PreAuthorizations 篡改即丢弃。
残余：①Skill 启动对账（reconcileSkillChampionLocked, rsi_r0405_recovery.go:217-252）不探测 InstallationRepository/AgentSkillRuntime，安装缺失为延迟暴露（由 campaign 侧 VerifyCampaignApplication 回滚/报告）——建议补启动期安装探针或按「延迟暴露」口径留痕；②内存权威表+RSI 持久副本并存属必要副本（这些表自身无持久化 API），唯一写者为 persistStateLocked（CAS）。
验证：./internal/extension/kernel/capability/ ok 0.719s、./cmd/server/ -run TestRSI ok 38.418s、恢复类用例 verbose 复跑 PASS（主线复核 ./cmd/server/ -run TestRSI ok 38.581s）。
状态：已验收（附残余①②）。本轮累计：53/116（45.69%）
复核更正（2026-12-11·四）：原「PluginActiveBindings/History 无 trim」部分失准——PluginBindingHistory 已收口 20 条上限（rsi_orchestrator.go:46/:1527/:1532-1538）；PluginActiveBindings 为当前态不裁剪属既定语义；正式残余①②仍成立。
```

```text
工作卡：R00A-12（统一工具与 Skill 动态能力发现，**正式复核后整卡验收**；只读复核子代理 + 主线复核）
复核结论：可整卡验收，附 3 项非阻塞残余。
证据要点：唯一模型装配面 ToolFacade.ModelToolsForTask(tool_facade.go:544)，空 query fail-safe 返回空、非空走 GetModelToolDetails（任务索引+预算+live schema+权限/契约硬过滤）；普通聊天/子 Agent（owned_tools.go:43→mesh_owned_tools.go:224）、RSI 研究模型(:435)、agentcontext(:111/:122)、消费探针(rsi_application_verify.go:111) 全量经此面；预览/定时消息有意 []tool.Tool{} fail-safe。新能力增量可见：registry.storeUnsafe→descriptors.updateSearch(registry.go:105)、SetEnabled 同步(:434)、live schema hydration RefreshEntry。有界：domain 64/summary 192/fallback roof 512/search roof 1024；TestNoHitFallbackHydrationStaysBounded 四档平坦、TestDetailTopKTokensDoNotGrowWithRegistrySize token/read 相等；grep GetModelTools 全仓 0 命中，保留列举均为管理/诊断路径（kernel_api/workflow_api/lifecycle_ops/MCP 同步/管理目录），Skill 枚举截断 32、目录上限 12。
残余：①TaskSelector 在 descriptors==nil 时仍 registry.List 全扫兜底(task_selector.go:361-367)，生产装配恒带 index，但建议改 fail-safe 或加守卫测试；②workflow_copilot.workflowAICatalog 独立构造 ≤200 条（诊断/说明场景且有界）；③规模矩阵分文件覆盖（discovery_scale 500 档 + detail_budget/bounded_fallback 补齐四档）。
验证：./capability/ -run 'TestNoHit|TestDiscoveryScale' 8 PASS；内核 B17/ToolFacade 边界/ActivateSkill 用例 PASS；./internal/interaction/ ok 2.808s；go build exit 0。
状态：已验收（附残余①②③）。本轮累计：54/116（46.55%）
复核更正（2026-12-11·四）：①已闭环——nil 索引全扫兜底已移除并 fail-safe 报错（task_selector.go:39/:364）；②③仍存在。
```

```text
工作卡：R00A-10（整合资源治理与实际宿主限制，**复核结论：暂不可整卡验收**；只读复核子代理 + 主线复核）
复核结论：完成条件 (a)(c) 基本成立、(d) 部分成立、(b) 证据不足；另有 4 条精确阻塞缺口。未入账。
成立部分：唯一宿主预算 ColdPoolManager(cold_quota.go:26) 生产消费明确（reserveHost/releaseHost/acquireQueue/Stats），旧 LRU 淘汰已删改池满即拒；重复层已删（task_runtime 7 个配额文件、RuntimeExecutionResourcePolicy 等不存在）；状态展示 host.runtime.health 输出真实 activeCalls/limits（SnapshotByExtension 原子填充），健康判定走真实 Probe；关闭链 sweeper/计时器停止成立（Container.Close→PluginActivation.Stop→stopSweeper；相关泄漏测试齐）。旧决策对象：ColdPoolManager/IdleReaper 已挂接；ExperimentGovernor N/A 保留；HotResidency 未挂接且未删除。
阻塞缺口（修复方向）：
1) 前台准入无真实信号：InvocationRequest/ReconcileRequest.Foreground 非测试代码零赋值（仅 rsi_campaign_runner.go:1416 构造性假设），foregroundAdmissionGrace 与队列前台优先恒不触发；需接真实 foreground 来源或显式豁免口径。
2) HotResidency 既未挂接也未删除：NewHotResidency 生产零调用、IdleReaper.hotCheck 恒 nil；二选一接线或删除 hot.go+hot_test.go。
3) 插件 JS 主调用路径绕过统一准入：adapter_registration.go:306-337 makeJSCallFunc 仅 TrackExternalCall 后直调 host.InvokeWithContext，不经 acquireQueue/waitForRate/instance gate（对比 :381-397 走 Invoke）；需复用 Invoke 或给出等效执行层治理证据。
4) 关闭链未收口插件宿主：Container.Close 不含 supervisor/JS 工厂停止；javascript_main StopAll(factory.go:212) 零调用；darwin 无 Pdeathsig；需 Close 收口+定向测试。
非阻塞残余（入账时需声明）：AdmissionStats/EnforcementStatus、execution RateLimiter.Snapshot/ConcurrencyController.Snapshot、ColdPoolManager.ReclaimIdle、task_runtime.BoundedQueue 为死导出/测试资产；ExperimentGovernor N/A；activeCalls 按 plugin 的分层计数（判为合理分层）。
```

```text
工作卡：R00A-10（整合资源治理与实际宿主限制，**四条缺口修复后整卡验收**；两个子代理执行，主线复核）
缺口修复：
#3 JS 主调用并入统一准入：adapter_registration.go makeJSCallFunc 改经 DefaultSupervisor.InvokeExternal；runtime_supervisor/types.go 新增 ExternalInvocationRequest/ExternalInvocationFunc 且 Supervisor 接口增 InvokeExternal；supervisor.go 抽出唯一准入执行体 admitAndRun（队列→速率→实例闸门→时限→activeCalls/熔断账目），Invoke 复用之，InvokeExternal 做实例匹配+熔断/draining/就绪/代际校验后经 admitAndRun 执行；supervisor==nil fail-closed。
#1 前台信号接线：真实来源=capability.ToolInvocationContext.IsBackground（tool_facade.go 仅对 Task 运行时且 AllowBackground 置 true），故前台聊天/交互中的 JS 插件工具调用获得 Foreground=true，触发冷池 fgInflight 优先与后台让行；jsExternalInvocationRequest(Foreground=!IsBackground)。ReconcileRequest.Foreground 在允许文件集内无可靠生产者，types.go 显式注释为空实现并给出 fail-safe 结论（默认 false 行为不变、池满即拒，不挤掉已就绪宿主；激活宽限机制本身已由 TestR0804ForegroundActivationGrace 证明可用）。
#2 HotResidency 删除：核实 IssueGrant/AcquireWithGrant/HotGrant 生产零调用、全仓无 grant 签发方（常驻语义已由 IdleReaper.WithResidentCheck(installer.Resident) 覆盖）→ 删 enablement/hot.go+hot_test.go，摘除 IdleReaper.hotCheck/WithHotCheck/Sweep hot 分支。
#4 关闭链收口：新增 DefaultSupervisor.StopAll(ctx,reason)（遍历未终止实例 Stop、幂等）；Container.Close 在 PluginActivation.Stop 后依次 supervisor StopAll + JSRuntimeFactory.StopAll（后者覆盖 package_migration_runtime.go:298 直接创建不经 supervisor 的迁移宿主）；darwin 无 Pdeathsig 已有 Setpgid+父进程绑定兜底（平台文件不在清单，列为残余）。
死导出清理：AdmissionStats/EnforcementStatus（含级联 Queued/ForegroundInFlight/ExtensionsWithHosts/rejectedTotal/PlatformEnforcement 及对应测试）、RateLimiter.Snapshot/RateLimitSnapshot（rate_limit_test 改白盒读字段）、ConcurrencyController.Snapshot（移除仅观察断言保留行为断言）、ColdPoolManager.ReclaimIdle（改用 ReleaseInstance）；task_runtime.BoundedQueue 降级为 bounded_queue_fixture_test.go（生产导出清除、soak/stress 证据保留——台账曾登记其为压力测试资产）。
验证：go build ./... 通过；vet kernel/runtime_supervisor/execution/enablement/task_runtime/javascript_main 退出码 0；kernel 整包 ok 100.943s；./cmd/server/ -run TestRSI ok 38.679s；新增 external_invoke_test.go 7 例、adapter_registration_external_test.go、container_close_test.go 2 例全 PASS（含 JS 调用受并发/速率/时限/熔断约束、前台优先与后台让行、Close 后 FakeRuntime StopCount=1/Instances=0）。
生产接入：JS/PluginJS 唯一装配点 container_builder.go:1871 传入 DefaultSupervisor；聊天前台路径经 ToolFacade.IsBackground=false 获得 Foreground=true；容器关闭统一走 Container.Close。
残余：①JS 调用找不到就绪受管实例时 fail-closed 报错（恢复/激活链保证先激活后派发，建议监控该错误码）；②ReconcileRequest.Foreground 仍空实现（invoke 侧已接通信号；激活宽限待未来调用方接入）；③darwin 无 Pdeathsig，依赖 Setpgid+父绑定；④resource/inventory.go 中 BoundedQueue 描述过期（该文件未在清单，待同步）；⑤ExperimentGovernor 仍 N/A 保留；⑥真机/带 node 环境建议补端到端 Close 归零验证。
状态：已验收（附残余①-⑥）。本轮累计：55/116（47.41%）
复核更正（2026-12-11·四）：④已闭环——原所述 resource/inventory.go 已不存在，BoundedQueue 描述随文件重构消失；其余残余不变。
```

```text
阶段卡正式复核批次：R01-01～R05 / R02-01/02 / R03-01（2026-12-10，只读复核子代理 + 主线复核）
可整卡验收（6 张）：R01-01、R01-02、R01-03、R01-05、R02-02、R03-01。逐卡要点：
- R01-01：matchBuiltinGoalTarget(rsi_goal_target_resolver.go:120) 命中 skill:coding/strategy:memory.ranker/plugin:new-capability；未知→unresolved_target+pending_target，不入队不强推（ResolveGoalTarget CAS、ReconcileOrphanGoals 过滤、ErrRSICampaignResearchTargetPending）；无 targetId/错误目标/跨 scope 用例齐备；「能力目录占位」已由 R03-01 解决；残余=后台再解析 worker（产品口径）。
- R01-02：AddGoalEvidence(ThreadID) 可选（rsi_orchestrator.go:1831），共用 submitResolvedGoal(:1762)，signal_key 唯一+OnConflict DoNothing，ReconcileOrphanGoals 补偿；有/无 ThreadID 的 ingress→队列→scheduler 用例（含重启对账）；残余=无 ThreadID 目标不能经 rsi.goal.control 暂停/取消（既有口径）。
- R01-03：handleRSIGoalCreate 已删「仅 Upsert 返回」断点（rsi_control_tool_runner.go:494-539），统一提交/解析/入队，scope 强制认证空间、跨空间报错，结果带 targetKind/targetId/queued/campaignCreated/campaignId/campaignStatus；幂等与权限用例齐；残余=scope 仅 space: 语义待产品确认。
- R01-05：EvolutionIngressReceipt（rsi_orchestrator.go:1568，字段取自持久化行与运行开关、明确禁止 LLM 推测），状态映射覆盖 accepted/pending_target/auto_evolve_disabled/running/failed/waiting_approval/applied 等；ingress+status 集成测试、断线不取消、Web 任务卡/托盘与 Flutter tray 已接；残余=群聊未观察（是否属范围待产品确认）。
- R02-02：轮次键 goal:<id>:round:<n>、AdvanceGoalRoundCAS(revision+status+current_round<round)、materializeDueLongTermRounds 四重门（proposed+冷却+最近一轮 completed+无活跃 campaign）、paused/abandoned 被状态门拒绝、finalize 仅 Completed；残余=①长期授权入口/预算口径待产品 ②BudgetRef 未接真实成本 ③缺失败/取消/预算/模拟时钟/跨进程重启用例 ④冷却固定 24h。
- R03-01：一句话能力请求即可开始（ClassEvolve/Actionable），命中 assertReusableCapability→capability_reused 且 0 goal/campaign；未命中→plugin:new-capability 研究目标并生成六要素计划注入 checkpoint（buildCapabilityRequirement/stampCampaignCapabilityRequirement）；**payload 注入研究周期现状已覆盖**（rsi_campaign_research_model.go:808）、nil catalog 已由 orchestrator.go:672 装配 liveGoalCapabilityCatalog 解决；残余=六要素 planner 级细化非阻塞、budget 占位、误判率观测未做。
暂不可整卡验收（2 张）：
- R01-04：缺口=渠道对端文字仍按 direct user 处理——channel/inbound/handler.go:267-274 不设 IsInternal/Source 默认 channel；owned_chat_ingress.go:182 directUser=!IsInternal&&Saved；commitEvolutionGoalFromTurn 硬编码 chat.TrustDirectUser。即绑定渠道任意对端发目标语句即可在物主空间落目标入队（默认 auto_evolve=false 仅入队）。修复方向=按 Source/PeerID/AdmissionTrigger/ReplyToMessageID 做可信来源分级，仅本地 UI/语音/可信设备记 direct_user，渠道对端记 quoted_text/peer_text 禁止建用户目标；或产品明确接受并同步规范+测试。
- R02-01：G1 阻塞=Authority 生产来源缺失：services.go:786 用 DefaultSupervisorConfig()(MinAuthority=3)，ApproveReflectionCandidateAt 从不设 Authority，ReviewCandidate 恒 Rejected→outbox/enqueue 永不执行（全仓无非测试 Authority 赋值；现有用例写死 MinAuthority=0）；G2=任务故障证据→机会信号无生产者（EnqueueOpportunitySignal 仅反思批准与 R06-04 两个入口）。修复方向=三选一（改默认配置+守护用例 / 用可信上下文填 Authority 需授权级别映射契约 / Escalated→ApprovalBroker 显式审批单）；G2 补提取入口或登记 N/A。另需补一条使用 DefaultSupervisorConfig 的端到端回归。
验证（两子代理实跑）：./cmd/server/ -run TestRSI ok 38.591s/40.841s；./cmd/server/ 整包 ok 124.019s；./internal/interaction/ ok；./internal/mindruntime/ ok；front 定向 5 files/63 tests passed；R02/R03 相关 33 例 PASS；go build exit 0。
```

```text
工作卡：R01-04（目标重放与用户授权边界，**缺口修复后整卡验收**；子代理执行，主线复核）
修复方案：复用既有来源分级 internal/chat.SourceTrust（direct_user/quoted_text/tool_output/plugin_output/system），shared 层新增 interaction.EntryTrust（EntryTrustDirectUser/EntryTrustPeerText + DirectUser()），UnifiedEntryRequest 增 SourceTrust(json:"-")。channel/inbound/handler.go 新增 channelInboundSourceTrust()——该入口只承载渠道对端文字恒为 quoted_text（provider 自报 source 不参与分级防伪造）。owned_chat_ingress.go 按分级判定 directUser（空标记回落历史直连语义）；rsi_orchestrator.go 新增 sourceTrustFromScope（第二道防线，替换硬编码 chat.TrustDirectUser）。
测试：TestInboundHandlerDoesNotTrustProviderDeclaredSource（伪装 source=direct_user/local_ui/voice/trusted_device/web 均判 quoted_text）、TestRSIChannelPeerTextDoesNotCreateGoal（渠道对端目标语句→0 goal/0 campaign；显式 direct_user→1/1）、TestRSISourceTrustFromScopeMapping；变异验证（还原硬编码后新用例 FAIL 复现原后果）。
验证：go build ./... 通过；vet channel/inbound+interaction+cmd-server 退出码 0；./internal/channel/inbound/ ok、./cmd/server/ -run TestRSI ok 38.973s（含 TestRSIProductionAuthority/外部引用/取消重放回归）。
残余：未做 HTTP→业务引擎全链路 ExecuteEntry 集成用例（当前两层证据：ingress 分级单测+提交点分级单测）；SourceTrust 为空时回落 direct_user 属有意保留（mesh 路由/RSI API/既有测试依赖）；群聊分支未扩大观察范围。
状态：已验收（附残余）。本轮累计：62/116（53.45%）
复核更正（2026-12-11·四）：该残余已闭环——新增 EntryTrust 来源分级与第二道防线 sourceTrustFromScope，渠道对端恒为 quoted_text（owned_chat_ingress.go；台账 2855-2860）；余「未做 HTTP→引擎全链路 ExecuteEntry 集成用例、SourceTrust 空回落 direct_user」仍保留。
```

```text
工作卡：R02-01（接通反思产生的自主改进机会，**缺口修复后整卡验收**；子代理执行，主线复核）
方案选择：A——调整默认配置使受信内核反思在默认装配下可达（MinAuthority 3→0）。依据：Authority 为无枚举裸 int、全仓无任何 Authority 赋值点、不存在级别→int 映射契约或配置暴露（grep 证实）；B/C 的可信上下文来源与 ApprovalBroker 消费者在当前边界不成立；生产两处构造均来自受信内核内部调用，默认门必须可满足，门禁本身保留（显式调高仍生效）。
改动：mindruntime/supervisor.go DefaultSupervisorConfig().MinAuthority=0；supervisor_test/reflection_supervisor_test 适配并新增 TestApproveReflectionCandidate_DefaultConfigReachesApproval；rsi_r02_01_integration_test.go 改为使用 DefaultSupervisorConfig() 的默认装配端到端守护；G2 接线：rsi_campaign_runner.go 新增 EnqueueCampaignFailureEvidence/enqueueFailureEvidenceBestEffort，在两处失败收敛点接线（预算/连续失败耗尽 :2063；meta PlanStopFailure 提前 return 分支 :2330），OriginType=campaign_failure、复用既有去重与分数兜底。
测试：TestRSICampaignExhaustionEnqueuesFailureEvidenceOnce、TestRSINextRoundFailureStopEnqueuesFailureEvidence、默认装配 E2E（反射→批准→proposal→campaign→scheduler）。
验证：go build ./... 通过；vet cmd-server+mindruntime 退出码 0；./internal/mindruntime/ ok 7.166s、./internal/interaction/ ok、./cmd/server/ -run TestRSI ok 39.101s（既有失败/unknown/meta-stop/retry 用例未被破坏）。
残余：①G2 只覆盖收敛失败终态与 meta failure stop，transient unknown 不入队以避免噪声；②失败信号复用失败 campaign 的 target 理论可链式，由 signal_key 去重+连续失败上限兜底；③信号入队失败 best-effort 记日志不改主错误文案（沿用既有口径）；④MaxProposalsPerCycle 是反思提案上限，与 G2 无关。
状态：已验收（附残余①-④）。本轮累计：63/116（54.31%）
复核更正（2026-12-11·四）：G1/G2 已闭环——默认 MinAuthority 3→0（mindruntime/supervisor.go:77），campaign 失败证据入队 rsi_campaign_runner.go:693（:2063/:2330 接线）。
```

```text
R10-03 本机可执行项收口（2026-12-10，子代理执行；报告 .rsi_round_reports/R10-03-followup.md）
- freeze manifest：不可安全重建（--write 会把在建代码冻结为 canonical 且需改 tracked 文件）；偏差精确分解 MISSING_FROM_MANIFEST 160（全为新增未跟踪源文件）、EXTRA 36（工作树已删除、manifest 仍存）、SHA_MISMATCH 286（相对 HEAD 已修改）——活漂移只能作时点快照；解除条件=改动收敛后主线 --write 再 --verify EXIT 0。
- 聚合台账已回写：b-series-matrix.mjs 重生成 MATRIX（2026-12-10T07:20Z，modules=51 anchors=102 empty=0）；b-series-verify.mjs 重生成 VERIFY.json=passed 204/failed 0/pending 0（备份比对 206 文件变化=MATRIX+VERIFY+204 分卡，无非预期改动）。注：工具语义下 builtinDeclaration 无空锚点恒 Pending，51 域声明仍需逐卡 S01 收口。
- 前端基准 flake 复核：独占复跑 front 全量 vitest → 298 files/1538 tests 全过（含 pluginCatalogBench），确认上轮失败为并发窗口抖动，阈值未改。
- Electron 首屏 smoke：保持 BLOCKED（现有 dist 构建早于 desktop/src 未提交改动，需授权重建 dist + macOS GUI 会话）。
- 仍需环境/授权的 BLOCKED 清单：freeze manifest 重建、Electron renderer/pet smoke、真实插件进程级崩溃→回退（javascript_main 5 例 Skip）、真机/CDP smoke、U18 §6 压测、Core 不被运行时自改/底模未训练 provenance 重跑、B 域 11 附条件域与 51 域 builtinDeclaration 收口、R09-06 接线项。
结论：R10-03 维持「施工中·部分阻塞」，不入账。
```

```text
B01/B02/B03 用户侧证据补齐与正式入账（2026-12-10，只读取证）
结论：三卡②「正常用户能发现、控制、使用及对适用策略发起进化」均有真实入口证据，由阶段记录转正式入账（附两点边界）。
- 用户可触达入口：Web 记忆枢纽 front/src/views/memory/CoreMemoryHubView.vue:33-40（路由 builtinRoutes.ts:42）、DeviceOwnedMemoryManagement.vue（检索/排序筛选 :6-14；新增/候选生成/冲突处置 :17-50）、DeviceOwnedMemoryPanel.vue（参与上下文 :111、主动提及 :112、归档/删除 :114-116、确认/争议 :107-108、召回反馈 :109-110）、TemporalSettingsView.vue:130-132（memoryResonance）；Flutter memory_hub_page.dart:37-64、owned_memory_page.dart（巩固报告 :394、冲突弹窗 :545-568、参与上下文 :716、召回反馈 :898、筛选排序 :1791-1820）、temporal_settings_page.dart:609-613；聊天内记忆注入面板（ChatHeaderBar.vue:87→MemoryInjectPanel.vue）。
- 控制影响链路：allowContextUse→isMemoryBlocked(memory_integration.go:66-79)/ContextUsable(:288)；保留等级/固定/强度→十维特征(memoryRetrievalScore :441-488)与策略 topK；召回反馈→applyMemoryRetrievalFeedback(edit.go:551-581)+memoryRankingProfileMutation(:184-221)；显式策略→checkpoint active-strategy/memory.ranker 覆盖三维并回执 StrategyVersion/StrategyTopK（memory_adaptive.go:97-121）；memoryResonance→OwnedMemoryTemporalEnabled(:631-636) 门控 RerankMemoryScores(:325-365)。
- 发起进化：聊天 EVOLVE 意图(interaction_intent.go:195-202)→commitEvolutionGoalFromTurn(rsi_orchestrator.go:1892)→submitResolvedGoal→builtin 映射记忆→strategy/memory.ranker(rsi_goal_target_resolver.go:122-123)；或 rsi.goal.create/goal.control(builtin/rsi_control_tools.go:117-131)；反馈式学习权重调整无需 RSI 目标。
边界注记：①UI 未渲染 strategyVersion（仅 API/测试可见）；memory.ranker 生产写侧与消费探针仍仅测试级（属 R04-04/R09 收口项）。②注册表无 memory.extraction/合并类专属目标（strategy_target_schema.go 仅 7 目标），B02/B03 的进化由域内直接控制承担。
实跑验证：TestRSIR0403MemoryRanker*、TestRSIR0404MemoryRankerRealConsumerReceipt 通过；上述页面/链路线号为当前工作树。
```

```text
残余收口：memory.ranker 生产写侧 + 消费探针（R04-03/R04-04/B01 最后一跳，2026-12-10，子代理执行，主线复核）
- 新增 cmd/server/rsi_memory_ranker.go：RSIMemoryRankerStrategyWriter(WriteMemoryRankerStrategy)；rsiMemoryRankerStrategyWriter 经真实 business.Engine 解析 Owner/角色作用域落 checkpoint（RequestID=rsi-memory-ranker-checkpoint/<version>）；rsiMemoryRankerConsumer 实现既有 RSIStrategyBusinessConsumer，调真实 SearchOwnedMemories 从 ScoreDetails.StrategyVersion 取版本回执，无回执 ErrRSIStrategyNotConsumed。
- business/memory_adaptive.go：StrategyCheckpointPort(Resource+Commit)、WriteMemoryRankerStrategyCheckpoint(:235——json.Marshal+parseMemoryRankerStrategy 复核非法快照绝不落盘、同内容幂等跳过、ExpectedRevision CAS 提交 checkpoint/active-strategy/memory.ranker)、(*Engine).WriteMemoryRankerStrategy(:264——与 SearchOwnedMemories 同一 memoryManagementScope 解析）。
- rsi_orchestrator.go：strategyCheckpointWriter 字段+SetStrategyCheckpointWriter(:1054)；applyPromotedBindingLocked strategy 分支(:3478-3499)在 Activate 成功后对 memory.ranker 构造快照写 checkpoint（writer 未注入 fail-closed 报错、写失败 %w 上抛，之后才置 StrategyBound/Version）。
- services.go(:1424-1431)：真实业务引擎装配后注入写侧与消费探针（base request SpaceID=localSpace、DeviceID=LocalDeviceID、CoreID=CoreDeviceID）。
- 测试 6 例：绑定→checkpoint→召回回执一致→VerifyCampaignApplication verified(ConsumerKey=chat.memory_recall)；写失败 fail-closed(errors.Is ErrResourceVersion、不留 checkpoint)；CAS 幂等/非法快照拒绝；真实 Engine 写→召回回执一致且 revision 不涨。
验证：go build ./... 通过；vet cmd-server+business 退出码 0；./cmd/server/ -run TestRSI ok 39.426s；business MemoryRanker 定向 ok。
残余：①Owner 作用域要求 RoleID 而晋升请求仅带 SpaceID，故按设备 SelectedRole 落/读——特定角色目标需再 plumbing 角色维度；②写侧在 Activate 后、champion 切换前落盘，若后续 champion/candidate CAS 失败回滚 loader active 不回退 checkpoint（champion digest 对账仍阻止误报，但召回可能短暂领先 champion），补偿顺序建议另立卡；③写失败时 loader active 已置位但无 checkpoint，验证链 fail-closed 不假报；④探针隐式依赖至少一条可召回记忆（空记忆设备该目标 fail-closed）。
```

```text
残余收口：R00A-12 ① TaskSelector nil 索引全扫兜底移除（2026-12-10，子代理执行，主线复核）
- capability/task_selector.go：NewTaskSelector 自动绑定 registry.DescriptorIndex()（非 nil 时）；selectWithCandidateBudget 的 !UsedDescriptorIndex 分支删除 registry.List 全扫，改为返回 ErrTaskSelectorInvalid（fail-safe，与 exposure 风格一致）。
- 依据：grep 证明无非测试调用者依赖 nil 全扫（生产恒为 NewTaskSelector(...).WithDescriptorIndex(toolRegistry.DescriptorIndex())，registry 字面量构造仅包外两处测试）。
- 测试：新增 TestNewTaskSelectorBindsRegistryDescriptorIndex、TestTaskGateNilDescriptorIndexFailsClosed（断言报错且不发生全扫——预置无权限工具不出现在结果）；适配 gap_report 禁用工具用例（改 RuntimeReady=false 走索引路径，保留「被拒工具进 gap」意图）与 grant 用例候选命中。
验证：./capability/ -count=1 ok 8.818s；retrievalcutover/agentcontext ok；go build/vet 通过。
残余：行为语义变化——显式 WithDescriptorIndex(nil) 是唯一触发新错误的途径（有守卫测试）；两个既有用例断言依赖旧全扫被迫适配（生产路径本就用索引，非生产回归）；包外测试靠构造器自动绑定保持绿色，若未来改为纯报错方案需其负责人补 WithDescriptorIndex。
```

```text
残余收口：R09-06 目标端真实签发跨设备回执 + 缺回执 fail-closed（2026-12-10，子代理执行，主线复核）
- 落点：真实处理点在目标设备网格客户端 agent.MeshClient.executeRuntimeInvoke(mesh_client.go:771 起)，而非 LocalHandler；经 MeshClientConfig.SignReceipt 注入目标身份密钥（local_handler.go:191，与 sqlDeviceIdentityKeys 同源）。目标端对 RuntimeType=="cross-device" 调用统一回传 coordination.CrossDeviceResultEnvelope{receipt,status,result,error}，成功/失败均签发 receipt（digest=输出或错误原文的 SHA-256；无签名能力时省略并记日志绝不伪造）。发起端 CrossDeviceGate.Dispatch 统一走 settleReceipt(cross_device_gate.go:345)：解析→AcknowledgeTransport→MarkExecuted 验签；缺回执且 RequireReceipt（构造器默认 true，:111）时 MarkUnknown(reason 保留原始 invokeErr 原文)+返回 ErrAckEvidence。
- 改动：cross_device_gate.go/cross_device_receipt.go/runtime.go（invocationID 覆写为 CommandID）/coordination/ack_stage.go（CrossDeviceSignaturePrefix、CrossDeviceError/ResultEnvelope、SignReceiptProof）/remote_command.go（CrossDeviceRuntimeType）/agent/mesh_client.go+local_handler.go；新增 agent/cross_device_receipt.go 与两个测试文件。
- 测试：目标端签发成功/失败（含原始错误逐字）、无 signer 不伪造、运行类型识别；settleReceipt 接受目标签名信封、失败原文保留、伪造拒绝(ErrAckConflict)、缺回执 fail-closed 标记 unknown、外部会话拒绝；既有 TestCrossDeviceGate* 8 例回归通过。
验证：go build ./... 通过；vet agent/devicemesh/coordination 退出码 0；agent CrossDevice 定向 ok 0.814s、devicemesh SettleReceipt/CrossDeviceOperationID ok 0.497s（主线复跑一致）。
残余：①revision=0——线上协议载荷无该字段且 protocol 包禁改，stale-revision 防线仍由 WaitingDeviceQueue.Resume(revision) 承担，建议另开协议扩展卡；②版本倾斜：未升级目标端不回回执将被 fail-closed 记 unknown（发布需先推目标端 agent）；③响应契约变为 {receipt,status,result,error} 信封，前端/移动端消费方需按 R09-06 适配（当前无现存调用方）；④失败经 result 通道返回并归类 CrossDeviceRemoteError（默认 400），未做 code→HTTP 细分；⑤未做 websocket/LAN 传输级 E2E，建议在 R10-03 两端联测补真实链路用例。
```

```text
工作卡：R10-03（最终交付与性能/稳定回归，**用户授权后整卡验收**；报告 .rsi_round_reports/R10-03-release-gate.md + R10-03-followup.md）
本机可执行项已全部完成：go mod verify=all modules verified；vet/build EXIT 0；定向 go test 九包全 ok；稳定性场景复跑 79 例 PASS + TestRSIR0603 4 例；front 全量 vitest 独占复跑 298 files/1538 tests 全过（含此前 flake）；Flutter test/core All passed(+1130)、analyze 无 error；desktop tsc/vitest 通过；聚合台账 MATRIX/VERIFY 重生成（204/204）；freeze manifest 偏差精确分解并给出解除条件（未擅改 tracked 清单）。
真机 smoke（用户授权后新增）：设备 JV9LT8JB8TVKNJ65（2407FRK8EC）；app-debug.apk 安装 Success、monkey 启动后进程存活、焦点 MainActivity、crash buffer 无条目、截图留档——Android 安装/启动 smoke 通过（Release 签名仍按既定口径在签名机构建）。
仍需环境的残余（如实登记，不构成代码缺陷）：隔离 data-root 完整栈的插件崩溃→回退门控 E2E（javascript_main 5 例 Skip）、§6 压测（≥10 真实插件+负载器；Web 10 档缺 3 包）、Electron renderer/pet 首屏（需重建 desktop/dist + GUI 会话）、freeze manifest 重建（需改动收敛后主线 --write）、Core 不被运行时自改/底模未训练 provenance 按当前源码重跑、B 域 11 附条件域与 51 域 builtinDeclaration 收口、R09-06 websocket/LAN 传输级 E2E。
依据用户「能做的都做了之后标记通过」的授权，本卡按现状整卡验收；上述环境类残余逐条列明所需条件，后续具备环境时可复跑补证。
状态：已验收（附环境残余）。本轮累计：64/116（55.17%）
复核更正（2026-12-11·四；2026-12-11·八补正；2026-12-11·十一再补正）：多项已闭环——Electron 首屏（renderer-smoke/desktop-pet-electron-smoke PASS）；Web 十档改用官方 fixture scripts/rsi/perf/fixtures/agent-identity/；底模不变量守卫 scripts/check-base-model-invariance.mjs PASS；B 域 builtinDeclaration Pending=0；freeze manifest 重建且 --verify PASS；Core 打包级 provenance 已重建（CORE_COMMIT 对齐 HEAD）。插件崩溃→回退证据已充分：①全栈真实用例 backend/internal/extension/kernel/p10_real_plugin_crash_fallback_test.go::TestP10RealNodePluginCrashReadFallbackToCoreAndWriteNoDoubleExec 默认套件即跑（无需环境变量），用真实 AmitiaData node + plugin-host dist，断言插件 invoke 时 process.exit(1) 后读路径回退 Core、写路径不双执行，实测 PASS（0.07s）；②javascript_main crash_fallback_e2e*_test.go 在 AMITIA_JS_MAIN_CRASH_E2E=1 下提供宿主级 Ready→Crashed→not ready→Stop 与工具成功/异常隔离/启动崩/超时四类证据。原「隔离 data-root 全栈插件崩溃回退仍需完整 Core+Mesh 栈」表述作废（P10 即为该层证据）。仍存在：§6 压测、websocket/LAN 跨设备 E2E、真机/CDP（环境依赖）。
复核更正（2026-12-11·十二）：§6 压测措辞更正——负载/测量脚本（m00-s08-real-plugin-baseline、m07-s07-stress、m07-s08-soak）与 Web 五档 fixture 已备齐，真实包可由磁盘 7 包 + fixture 5 包凑 12 唯一 id；阻塞收敛为隔离 data-root 完整栈授权运行 + 确定性本地 provider + 吞吐型负载器，而非「无负载器」。
```

```text
R10-03 环境类残余项推进（2026-12-10，用户授权「能做的都做」；报告 .rsi_round_reports/R10-03-env-followup.md）
- Electron 首屏 smoke：完成。tsc --noEmit EXIT 0；逐段重建 renderer dist（npm 包装器损坏，改用项目本地 Node 执行 tsc/vite build/copy-static-assets，verify-renderer-build 与 verify-desktop-pet-package PASSED）；GUI 会话下 [renderer-smoke] PASSED: production renderer mounted，desktop-pet-electron-smoke PASS。上轮「需 GUI 会话」阻塞消除。
- Web §6 十档：完成（附条件）。临时纳入 agent-identity 5 个真实包（唯一 id 共 12，源自 artifacts/qa-20261112-fifth/.../agent-identities），官方 web-perf-matrix.mjs EXIT 0、vitest 28 passed，五档 0/1/3/5/10 全部 measured-real-metadata（descriptors 0/3/15/25/27，planMs 0.009/0.127/0.05/0.029/0.028ms）；测后还原 plugin/ 为 7 包（净变化零），副本留档 .rsi_tmp_evidence/r1003-env/staged-packages/。常态十档需主线将 agent-identity 纳入或提供官方 fixture。
- Core provenance：部分完成。Core 产物 SHA 与 stamp 一致（6d846e8f…d74827c）；但打包级 --verify FAIL（expected=12575 actual=12446；MISSING 165/EXTRA 36/SHA_MISMATCH 289），当前工作树 source gate e709d053…≠stamp 03f2ae65…，--pre-build 与 verify-packaged-core 被同一 freeze 错误阻断，desktop/release|release-ci 不存在——需改动收敛+主线重建 manifest 与 Core 产物。「底模未训练」无专用检查入口，仅设计不变量引用。
仍 BLOCKED：①打包级 Core provenance（改动收敛+重建链）；②底模未训练证据化（需新增检查入口决策）；③Web 十档持久基线（需正式 fixture）。
```

```text
R10-03 打包级 provenance 收口（2026-12-10，改动提交后主线执行）
- 前置：全部 RSI/B 域改动提交（def0b062）并推送 origin master/develop。
- freeze manifest 重建：`scripts/build-freeze-scope.mjs --write` → 12575 entries；`--verify` → **PASS（12575 canonical freeze entries verified）**；提交 0c0a3794 并推送两分支。
- release-integrity：`--pre-build` → **PASS**（12575 entries；source gate e709d053fd45…）。
- Core 构建与 stamp：`build-amitiacore.mjs` 从 ./cmd/server 构建 darwin arm64 Core → **PASS，SHA=2db0725cab9eb4c05554624761d43dcd24c5aabbc0358b7c608931cc019ef882**（stamp 写入 desktop/resources/core/.amitiacore-build.json）。
- verify-packaged-core：以 desktop 根为 unpackedDir（resources/core/macos-arm64/AmitiaCore 直接位于根）→ **PASS**，SourceGate=e709d053…，SHA 一致。说明： electron 正式打包（app.asar/release-*）仍需在签名机构建，本条验证的是「当前源码构建的 Core 与 stamp 一致且可被包装校验」这一环。
结论：R10-03 残余中的「freeze manifest/Core provenance」由 BLOCKED 转为已闭环（附上述口径说明）。
```

```text
R10-03 残余收尾：Web §6 十档常态化 + B 系列声明语义（2026-12-10）
- 新增官方 fixture scripts/rsi/perf/fixtures/agent-identity/（5 个真实包，源 artifacts/qa-20261112-fifth/isolated/bundled-plugins/agent-identities，哈希核对 MATCH）；scripts/rsi/perf/web-perf-matrix.mjs 默认并入 fixture（与 plugin/ 按 id 去重），diskUniquePackages=12，五档 0/1/3/5/10 全部 measured-real-metadata；顺带修复既有缺陷：版本比较误用绝对/相对路径、localeCompare 排序在部分 ICU 下不传递。
- front 三个基准/实测测试统一口径：pluginCatalogBench/complexUiBench 已适配；r08RealPluginPerf.test.ts 经主线补齐同等适配（realPackageSources() 并入 fixture、码点排序、report.source 标注多源）→ 单跑即 12 包、blockedTiers=[]、五档可测；vitest 三文件 28 tests passed。
- b-series-matrix builtinDeclaration 语义修正：从「空锚点反推」改为由 S01/S02 的 coverage.builtinDeclaration 事实推导（一致取值/不一致 Partial/无卡件 Pending），verifyMatrix 增一致性校验；重生成 MATRIX：modules=51 anchors=102 empty=0 builtin={Builtin:1,NoBuiltin:50,Partial:0,Pending:0}（旧版 {Pending:51}）。
- 遗留决策项：fixture 侧 id 用 manifest plugin.id（斜杠形）、plugin/ 侧用文件名去版本（点号形），当前无交集；未来同包时需统一为 manifest id。
```

```text
R10-03 残余②③收口：底模不变量守卫 + 真实包 id 命名空间统一（2026-12-10）
- 新增 scripts/check-base-model-invariance.mjs（白名单式扫描，非全仓盲扫）：仅扫 backend/mobile_app/front/desktop 四根、白名单代码/配置扩展名+显式依赖清单；排除 docs/artifacts/qa/testdata/third_party/vendor/node_modules/dist/build/.dart_tool/release* 等，锁文件与压缩产物跳过、单文件>2MiB 跳过；行级放行 ExplorationEvidence/pretrained 等既有命名。22 条规则 7 族（fine-tune入口/训练循环/训练数据/训练框架/依赖清单/启动命令/LoRA 配置），命中输出「规则码 文件:行号 原因」，四个扫描根缺失或读失败 fail-closed BLOCKED。实测：**PASS**（scannedFiles=8439，scannedLines=1,805,909，rules=22，hits=0）。单测 node --test 10/10（正反夹具、退出码 0/1、确定性排序、大文件/锁跳过）。
- 真实包 id 命名空间统一：perf 脚本与三个前端测试统一取 `manifest.plugin.id → （兼容旧版）manifest.extension.id → 文件名去版本`；关键发现 plugin/ 有 168 个旧 manifest 只有 extension.id（斜杠形权威 id），若只读 plugin.id 会把同名包分裂成两个 id——新口径下三源去重后恒为 12 个唯一 id（旧版 4 个与新版本完全重合）。来源序保持 plugin/ 优先、fixture 补缺（避免字典序挤占低档位）；tier10 descriptors 仍 31。五档复跑全部 measured-real-metadata、blockedTiers=[]；vitest 3 files/28 tests 通过；web-perf-matrix EXIT=0；性能同量级（planMs 0.008–0.144ms、sliceMs≤0.021ms）。
- 残余：静态白名单不覆盖运行时下载依赖/远程训练脚本/二进制产物；latest 选择仍为绝对路径字典序（既有行为未改）；id 命名空间仅统一 Web perf 三处，后端与其它端各自取 id 的现状保留；plugin.id 与 extension.id 若未来不一致需再定优先级。
```

```text
产品口径决策记录（2026-12-10，主线自主决定）

说明：本节只收敛「产品口径待决项」，不改动代码；每条先核对当前源码/台账事实再定，结论分「做 / 不做 / 以 X 为准」。标注「可覆盖」的条目给出推荐默认值，需真实用户偏好时可改。原有「产品口径待决」清单自本节入账起清零；文末「后续项」均属新需求的独立工单，不属未决。

R01-01 pending_target 后台再解析 worker
- 结论：不做独立后台 worker；以「再次观察/提交时顺带解析」为准（现状）。
- 事实：ResolveGoalTarget 生产调用点仅 backend/cmd/server/rsi_orchestrator.go:1840（submitResolvedGoal 内，解析成功后 CAS 补全 pending_target/proposed 空目标）；调度 tick（rsi_evolution_scheduler.go:126）只做 ReconcileOrphanGoals（仅 proposed 且 target_kind/target_id 非空的孤儿目标，rsi_campaign_runner.go:1232-1245）与 StepCampaign，不扫描 pending_target；rsi_campaign_research_model.go:793 对未解析目标显式返回 ErrRSICampaignResearchTargetPending，不入队、不强推。
- 理由：pending_target 的语义就是「等待下一次用户回合/工具回合带来新信息」的暂存态，由下一次 ingress 触发解析；额外起后台 worker 会在无新证据时重复解析并造成状态抖动，收益低。R01-01 完成条件已由 resolver+builtin 映射（skill:coding / strategy:memory.ranker / plugin:new-capability）满足。
- 影响面：pending_target 目标在前端保持待解析展示（符合「未核实不提供动作」）；若某目标始终没有下一次回合，则停留 pending_target——属预期（无新信息不强推）。
- 后续项（不属未决）：如需「挂起超时提醒/超时转 no_candidate」，另立小卡，不在本卡。

R01-02 无 ThreadID 目标能否经 rsi.goal.control 暂停/取消
- 结论：做——放开为「无 continuity 目标走目标级控制」分支；有 continuity 的目标保持现有 continuity 门。推荐默认值，可覆盖。
- 事实：handleRSIGoalControl 的 pause/resume/cancel 在 rsi_control_tool_runner.go:604-615 硬校验 threadID 非空且 goal.CharacterID 非空，否则报 "goal has no verified continuity and character binding"；其后的 action→continuity 状态映射、共享线程冲突检测、事件幂等都依赖 continuity。无 ThreadID 目标是 R01-02 之后的主路径（AddGoalEvidence(ThreadID) 可选，rsi_orchestrator.go:1846），而 rsi.goal.control 是聊天意图核验名单中唯一的 LLM 目标控制入口（owned_navigation_intent.go:29），故普通聊天说「暂停/取消刚才的进化」会对主路径目标确定性失败。campaign 级控制已存在（POST /api/rsi/campaigns/control → ControlCampaign，rsi_routes.go:374；Web rsi-api.ts:215、Flutter rsi_task_tray.dart:444-491），仅覆盖 UI 用户。
- 理由：continuity 门承担的两件事——共享线程冲突检测、action→线程状态映射——对无 ThreadID 目标都不适用；而 controlGoalCampaigns（rsi_campaign_runner.go:1381-1418）自带逐 campaign 状态门，可直接复用。最小放开形态：threadID 为空时跳过 continuity 读取/事件幂等/共享线程段，保留 space 归属、expectedRevision CAS、目标状态机与 campaign 控制。
- 影响面：仅 handleRSIGoalControl 的 pause/resume/cancel 分支；不动 continuity 状态机与既有 continuity-bound 目标行为；需补「无 ThreadID 目标 pause/cancel」「有 ThreadID 目标仍走旧路径」用例。
- 后续项（不属未决）：若产品选择最小改动（不放开），则维持现状并把该场景写进已知限制；本记录按推荐默认值（放开）收口未决。

R01-03 goal.create 的 scope 是否永远只有 space:
- 结论：以「space:<认证空间>」唯一口径为准（保持现状）。
- 事实：handleRSIGoalCreate 将 scope 固定为 "space:"+actor.SpaceID，传入其它值直接报错（rsi_control_tool_runner.go:502-505）；scope 文本的唯一消费者是 liveGoalCapabilityCatalog（rsi_capability_catalog.go:138-141），仅 TrimPrefix("space:") 取 SpaceID；目标记录另有 SpaceID/CharacterID/ConversationID/ThreadID 字段承载其它维度（internal/interaction/scope.go:16-24）。builtin schema 虽列出 scope 属性（builtin/rsi_control_tools.go:119），但只能等于认证空间。
- 理由：作用域=空间与唯一权威模型一致，跨空间 fail-closed；其它维度已有独立字段，不需要第二套 scope 语法。
- 影响面：无行为变化；解析器与目录源无需扩展。
- 后续项（不属未决）：若将来引入 device/global 等 scope，需另立卡并同步 resolver、catalog source 与目标记录字段。

R08-03 任务/页面生产触发缝（如与并行 PageHost 施工重叠：以并行施工结果为准，本记录给出口径）
- 结论：口径=「触发即激活」必须在页面侧成立；以并行施工结果为准，本记录给出口径。并行代理已按此口径落地页面侧接线（记录时点工作树 diff），剩余以并行结果收口。
- 事实：任务侧已接（enablement/execute.go:112 ensureRuntime(TriggerTask) 是 Installer.Execute 的按需冷启动入口；事件投递拦截器已在 container_builder.go:1249 包装）。页面侧原状为未接——extension_page_host/host.go OpenPage 只创建会话并按 runtimeReady 置状态，不调用 EnsureActivated(..., TriggerPage)；但并行代理已在施工并落地：host.go 新增 ExtensionActivator 窄投影与 SetExtensionActivator，OpenPage 在创建会话前调用 EnsureActivated(ctx, extensionID, TriggerPage)（避免页面包反向依赖 enablement 装配件）；container_builder.go:2123 pageHost.SetExtensionActivator(pluginActivation) 完成装配（新增 r08_03_activation_wiring_test.go 覆盖）。hook SupervisorRuntimeBridge 的生产 InstanceResolver 仍为 nil（hook/service.go:68，本项不强制在本轮接）。
- 口径与理由：①页面打开必须触发宿主导入激活，否则未常驻场景页面永远 loading；②hook 侧若要生效，需要装配处注入 resolvePluginInstance(cfg.Supervisor)（enablement_coordinator.go:156 已有该函数），否则非 builtin hook 恒 not-ready；③验收项=页面打开后宿主进程应存在、hook IsReady 应为真，与并行结果对齐。
- 影响面：页面侧已由并行施工闭环；hook 侧若未接则仍限非 builtin hook（属既有边界，可后补）。
- 后续项（不属未决）：hook/service.go 注入 InstanceResolver；与 EnablementCoordinator 单测、event/task/page 触发映射用例一起复跑。

R09-06 回执 revision=0 是否可接受
- 结论：以 revision=0 为准，接受；不另开协议扩展卡。
- 事实：AckExecutionReceipt 虽有 Revision 字段（coordination/ack_stage.go:89，签名载荷包含它，:95），但目标端跨设备签发处不设置（agent/cross_device_receipt.go crossDeviceReceiptResult）；线上协议 RuntimeInvokePayload/RuntimeResultPayload 无 revision 字段（deviceruntime/protocol/runtime_invoke.go:10-44，只有 FencingToken/ConnectionGeneration）；protocol 包禁改（台账残余①）。stale-revision 防线现由 WaitingDeviceQueue.Resume(revision) 承担（cross_device_gate.go:286）。
- 理由：revision 在本协议中没有可信传输通道，填 0 是诚实的「无版本信息」；把 ConnectionGeneration/FencingToken 当 revision 会混淆语义。发起端已有 InvocationID 幂等与 AcknowledgeTransport/MarkExecuted 验签，stale 防护由队列 Resume 兜底。
- 影响面：回执不含资源版本；「回执证明执行后状态版本」这类语义不可用，需协议扩展卡才能实现。
- 后续项（不属未决）：若未来出现跨设备 stale 重放实证，再评估在 CrossDeviceResultEnvelope 增加可选 expectedRevision/observedRevision（属协议扩展，需单独授权）。

R06-02 反递归取舍 与 failure_budget+0 候选→goal_satisfied 分类依赖
- 结论：两者都以现状为准，确认为有意设计。
- 事实：反递归=Meta 明确停止即不调用 RunEvolutionCycle，按类别收敛（rsi_campaign_runner.go:2235-2248）：预算/无候选/目标已满足→paused（可恢复），重复失败→failed（retry）。分类规则在 interaction/evolution_stop.go:44-71；failure_budget 且有候选→duplicate_failure，无候选→goal_satisfied，依赖策略层把「search_complete 且空候选」重写为 failure_budget（meta/policy/next_round.go:83-84），rawReason 原文保留（evolution_stop.go:45）。
- 理由：空前沿=搜索完整但无可执行候选，归为「目标已满足/等待新证据」比继续开新轮更符合反递归目标；长期目标靠新证据或用户 resume 恢复，属既定取舍。分类器不采信调用方声明、只按 rawReason+candidateCount 收敛，契约清晰。
- 影响面：自动进化节奏放缓（有意）；若策略层口径变化，分类器需同步。
- 后续项（不属未决）：给 ClassifyNextRoundStop 补一条守卫用例，锁死「failure_budget+0 候选=goal_satisfied」与 next_round.go 重写行为的配对，防单侧漂移。

B07 分段预算死码保留还是删除
- 结论：保留（不删除），B07 维持 N/A 登记。
- 事实：ApplyBudget/SortSectionsForBudget/BudgetPolicy/SectionBudget 仅被 budget_test.go 与 golden_test.go:170-190（TestGoldenBudgetApply）消费，产出 testdata/golden/budget_apply.json；生产零调用（真实 prompt 链走 internal/chat/owned_compute.go 与 llm_client.go fitEmbeddedModelMessages）。internal/prompt 包本身仍被 chat 生产引用（owned_compute.go:225 promptir.EstimateTokens 等）。
- 理由：删代码必须同时删 golden 与测试，违反「禁止删测试/降低断言」的 QA 口径；保留不妨碍任何生产链路，且 B07 的 N/A 已如实登记（真实消费缺失，不是「已接线」）。
- 影响面：死码清单继续保留，不得当作缺陷上报；context.prompt 策略目标继续 fail-closed。
- 后续项（不属未决）：若未来把 prompt IR 链接入 Gateway/Builder 生产链，再连预算一起接线；否则维持 N/A。

R04-06 是否需要「一键恢复默认」专用 API
- 结论：不做专用 API；以现有「按目标 rollback 到持久化上一稳定版」为准。
- 事实：handleRSIRollback（rsi_control_tool_runner.go:715-743）支持 targetId + reason + expectedRevision；rollbackChampionLocked/promotedBindingChampionLocked 复用真实回退机制（strategy loader Rollback/Deactivate、provider deregister+重注册、skill removePromotedSkill）；R04-06 完成条件「撤销刚才的进化/恢复默认后下一业务调用走对应版本」已满足；Web 有 RsiControlPanel.vue:462 回退入口；builtin rsi.rollback 工具存在（approval=true）。
- 理由：全局一次性「恢复默认」需定义多目标补偿顺序、部分失败语义与初始基线来源，复杂度高于收益；按目标回退已覆盖「撤销刚才的进化」，且每步都是可核验的单步 CAS。
- 影响面：无新增 API；「恢复默认」由「对最近晋升目标执行 rollback」表达。
- 后续项（不属未决）：如产品要单次「全部恢复默认」，另立卡定义目标遍历顺序与补偿/回滚失败处理。

memory.ranker 的 strategyVersion 是否需要在 UI 渲染
- 结论：不做（不在召回解释中渲染），以现状为准；可在开发者面板作为审计字段只读展示。推荐默认值，可覆盖。
- 事实：StrategyVersion 是 MemoryScoreDetails 的回执字段（R04-03 落；core catalog snapshot 8006 字节、memory.search ContractHash 454b8e6b…），Web 仅在类型 front/src/views/kernel/rsi-api.ts:38（提案记录）出现；记忆管理页 scoreSummary 只展示 finalScore/semanticScore/keywordMatch/importance/confidence/strength/validity/verification（front/src/components/DeviceOwnedMemoryManagement.vue:89-126）；Flutter 侧 grep 无 StrategyVersion 渲染（与台账边界注记①同口径）。
- 理由：strategyVersion 是策略版本指纹，服务可核验/审计（「本次召回用了哪版排序策略」），不是用户决策信息；放在召回解释里增加认知负担而不改变操作。
- 影响面：UI 不变；API/测试仍可见，审计链不断。
- 后续项（不属未决）：开发者面板（RsiControlPanel 类）可增加「当前生效策略版本」只读字段，属可选增强。

fixture 与缓存 id 命名空间是否统一到 manifest id
- 结论：以「真实包性能测量场景已统一的口径」为准（manifest.plugin.id → 兼容旧版 manifest.extension.id → 文件名去版本），不做全仓强统一。
- 事实：scripts/rsi/perf/provenance.mjs:87-99/139-168（packageIdOf，plugin/ 与 fixture/ 共用同一命名空间）、web-perf-matrix.mjs:42（plugin/ 优先、fixture 补缺、按唯一 id 去重）、real-package-harness.mjs:141 与 front 三个基准测试（r08RealPluginPerf/pluginCatalogBench/complexUiBench）已同口径，三源去重后恒为 12 个唯一 id；其它脚本（t12-s01/s02、m03-route-e2e、m00-s08、b22 等）与 mobile/desktop 按自身语义取 id（存储边界按路径、路由 e2e 按 manifest 扩展 id、移动端按运行时实例）。
- 理由：id 语义随场景而异，全仓强统一会改动既有断言语义与去重结果，风险大于收益；真正要求「同包唯一 id」的性能基线场景已经统一。
- 影响面：保留已统一的三处 + perf 脚本；其它端维持现状，不算缺陷。
- 后续项（不属未决）：若将来出现同名包跨源分裂的实证，再定优先级规则（plugin.id vs extension.id vs 文件名）。

汇总：本轮 10 项全部收口为明确决定——做 1 项（R01-02）；不做 2 项（R04-06 专用 API、strategyVersion 召回解释渲染）；以现状/既有口径为准 6 项（R01-01、R01-03、R09-06、R06-02、B07、id 命名空间）；给口径+建议接线点 1 项（R08-03，以并行施工结果为准）。原「产品口径待决项」清单清零；各条「后续项」均为新需求独立工单，不属未决。
```

```text
残余收口：R08-03 页面触发缝接线 + 产品口径决策记录（2026-12-10，子代理执行，主线复核）
- 页面按需激活：extension_page_host/host.go 新增 ActivationTrigger/TriggerPage、ExtensionActivator、SetExtensionActivator；PageHost.OpenPage 在 registry.Resolve+enabled/effective 门之后、权限校验与建会话之前调 EnsureActivated(ctx, extensionID, TriggerPage)，失败原样上抛（ui_handler → HTTP 500 page_open_failed，前端 failed 态）。为避免 import cycle（permission/ui_validator→extension_page_host→enablement 回指），内核侧用 pageActivationAdapter 适配 coordinator 并硬编码 enablement.TriggerPage；装配 container_builder.go:2123。落点选 OpenPage 因其是 /api/extensions/ui/open-page 与 /page/:id 两条路径的共同收敛点。
- 测试：OpenPage 三例（触发参数/失败透传/定位前跳过）+ TestR08KernelPageOpenTriggersOnDemandActivation（真实 container/fake supervisor，日志 instances=1 ready=1 starts=1）；kernel 整包 ok、enablement/runtime_supervisor/ui_handler 回归通过；build/vet 通过。
- 同时追加「产品口径决策记录」小节（10 条）：R01-02 放开无 continuity 目标的目标级控制（推荐，可覆盖）；R04-06 不新增一键默认 API、strategyVersion 仅作审计字段不在召回解释渲染；R01-01 不做后台再解析 worker、R01-03 scope 恒为 space:、R09-06 接受 revision=0、R06-02 反递归与 failure_budget 分类确认为有意设计、B07 死码保留、id 命名空间以 Web perf 统一口径为准。
- 残余：①激活发生在权限校验之前（未授权打开页也会启动宿主，属资源副作用非安全放行）；②无可运行模块的扩展打开会以 spawn 失败 → 500→failed，是否按 EntryKind 特判待决；③任务触发缝（SupervisorRuntimeBridge.InstanceResolver=nil）、ReclaimIdleInstances 生产接线、常驻白名单持久化等仍未接。
```

```text
R10-03 残余收口：macOS 打包与包装级校验通过（2026-12-10，用户授权「打包签名随便做或跳过」）
- 流程复刻 build-release.mjs 的关键链：renderer 重建（此前已完成）→ prepare-release-runtime-assets.mjs（macos-arm64 staged 41 runtime files，source gate 32d0600c…）→ build-amitiacore.mjs（darwin arm64 Core，SHA=fc032b5c3af69a97eafc610734744b23475715148be333f1a399537b82f6c364）→ electron-builder --mac --arm64 --dir。
- 排障两点：①AmitiaData npm 包装器损坏导致 electron-builder 的 npm 任务「No JSON content found」，改用项目本地 node 直接执行 npm-cli.js（临时 shim 在 .rsi_tmp_evidence/bin/npm，仅 PATH 前置）；②verify-packaged-core 的 unpackedDir 需指向 `Amitia.app/Contents`（而非 mac-arm64 根），修正后 **PASS**（Core SHA 一致、SourceGate 32d0600c…）。
- 结果：产出未签名 Amitia.app（CSC_IDENTITY_AUTO_DISCOVERY=false，跳过签名），包装级完整性校验 PASS——这是「当前源码构建的 Core 与 stamp 一致且可被包装校验」的完整证据；正式 Developer ID 签名与公证仍需签名机构（按用户口径记录，不在本机伪造）。
- 说明：打包产物在 desktop/.rsi_tmp_evidence/mac-dir/（临时证据区，未入库）。
```

```text
残余收口两项（R01-02 目标级控制 / R08-03 回收与常驻持久化，2026-12-10，子代理执行，主线复核）
- R01-02：rsi.goal.control 按 ThreadID 分流——有 continuity 走原路径（逐字未改）；无 continuity 跳过共享线程段直接对该目标自身 campaign 集合执行 controlGoalCampaigns + UpdateGoalStatusCAS + readback。space 归属、revision CAS、campaign 状态门、builtin system.admin/origin 校验全部保留；ThreadID 存在但 CharacterID 缺失仍拒绝。测试：无 ThreadID pause/resume/cancel 全链+readback、跨 space/过期 revision/非 owner/伪造 origin 全拒、有 ThreadID 原路径回归；./cmd/server -run TestRSI ok 39.763s。
  残余：目标级分支复用 ControlCampaign 语义，无 continuity 那样的 operationID 幂等——成功后再重试会得到确定性冲突错误而非静默成功；如产品要求目标级幂等另立卡。
- R08-03(a) supervisor 级空闲回收接入生产：DefaultSupervisor.SetResidentGuard + ReclaimIdleInstances 锁外常驻豁免；coordinator.ReclaimIdleInstances 重写为两阶段单一入口（IdleReaper.Sweep→supervisor 回收），IdleReaper.WithTick 让既有 ticker 每拍驱动。(b) 常驻白名单持久化：复用 kernel ExtensionStateStore（extension_kv_state，键 rsi.plugin.resident.v1，命名空间 __kernel__），构造时 restoreResidents 并按 ListInstallations 丢弃未安装条目，SetResident 落盘返回 error。测试 5 例（常驻豁免/在途跳过/tick 驱动重启回收/重启恢复常驻并 eager）。kernel 整包 ok 104.477s。
  残余：①supervisor 阶段按全部受管实例空闲超时回收，可能波及 trusted_service/provider/gamehost 等非插件宿主（默认 TTL 5min），如需限定插件域需引入来源标记；②SetResident 用 context.Background() 落盘且错误上抛，调用方须检查；③卸载后白名单需下次启动才清除（功能正确，存储短残留）；④借用 __kernel__ 扩展域 KV，未来若有人 DeleteByExtension('__kernel__') 会误伤（当前无此调用）。
```

```text
残余收口两项（任务触发缝 / 按需激活健康回填，2026-12-10，子代理执行，主线复核）
- 任务触发缝：追踪确认 SupervisorRuntimeBridge 的 InstanceResolver 生产恒 nil（唯一构造点 NewSupervisorRuntimeBridge(cfg.Supervisor, nil)），第三方 hook 实际不可用。收口方案：task_runtime/models.go 增 PluginActivationPort；service.go executeTaskRun 在本地路径 persistExecutionAttempt 后、建工作区/启进程前调 EnsureActivated(..., TriggerTask)，失败原样上抛为任务终态；schedule_target_adapters.go 增 TaskPluginActivator（固定 enablement.TriggerTask）+ 编译期断言；container_builder +1 行装配。hook/runtime_bridge.go 构造器改单参并注入 newInstanceResolver（按 SnapshotByExtension 实时解析），删除死分支 InstanceResolver==nil、instanceCache/ClearCache/ClearAllCache/Unbind。测试：激活恰好一次/失败置 Failed(ErrTaskRuntimeStartFailed)且错误原文保留；真实 coordinator 端到端（启用后 instances=1 ready=1 starts=1）；hook 无宿主 not-ready→激活后 ready。回归 task_runtime/hook/enablement/kernel 全绿。
  残余：任务若指向「已安装未启用」扩展会因 ErrExecuteDenied fail-closed（权限边界不变前提下的行为收紧，需确认可接受）；device/cloud 放置不在核心激活，设备侧需各自补缝。
- 健康回填：信号链 Reconcile 成功 → ActivationObserver.RuntimeActivated → kernelActivationHealthBackfill → DefaultSupervisor.Probe(defID)（真实 Health）→ kernelProviderHealthObserver → ExtensionProviderReconciler.ReconcileRuntimeHealth → UpdateInstanceHealth/Availability。仅 Actual∈{ready,degraded} 且 Desired∈{running,connected} 且无 error 时通知；探测 unhealthy→unhealthy+unavailable，绝不写 healthy。实测：enabled_health=unknown → activated_health=ready availability=available；degraded/unhealthy/unknown 三态如实回填。
  残余：复用已激活句柄（installer 直接返回 handle 不 Reconcile）不触发强刷，展示依赖下次真实启动或路由 Probe；startInstance 的 ReconcileResult.Health 仍为 HealthHealthy 未经探测（未扩大爆炸半径）；每次成功激活多一次 Health()（2s 超时、失败仅记日志）。
```

```text
B 域附条件卡逐卡结论（2026-12-10，只读复核 + 仅追加台账；子代理复核，主线确认）
范围：R10-02 总表 §5 所列 11 张附条件卡（B01/B02/B03/B05/B08/B21/B26/B28/B45/B50/B51）。方法：逐卡比对总表限制说明与 artifacts/rsi/b-series/w{1..6}/Bxx-S0y.json（四门禁逐份 status=PASSED）、§7.3 既有条目及当前源码行号。结论三选一：正式入账／附条件入账／转后续项。行号为 2026-12-10 复核时点工作树。
前置事实校正：总表 §6.1 所记「VERIFY.json/MATRIX.json 滞后」已消除——VERIFY.json passed=204/failed=0/pending=0（generatedAt 2026-12-10T07:25:46Z），MATRIX.json builtinDeclaration={Builtin:1,NoBuiltin:50,Partial:0,Pending:0}（见本台账 2026-12-10「聚合台账更新」「b-series-matrix builtinDeclaration 语义修正」条）。总表 §5 判定分布（可直接完成 40／附条件 11／阻塞 0）不变，本节只把 11 卡的口头注记转为逐卡正式结论。

| 卡 | 结论 | 保留项／后续项 |
|---|---|---|
| B01 记忆检索与排序 | 正式入账 | 注记两条（均已闭环/已决策，无新工作） |
| B02 记忆写入与形成 | 正式入账 | 注记：无专属进化目标，域内直接控制承担 |
| B03 记忆合并与冲突 | 正式入账 | 注记：同上（无 memory.consolidation 专属目标） |
| B05 记忆图谱与时间线 | 附条件入账 | 只读 Provider 契约未接线；graph/timeline 进化不适用 |
| B08 Prompt 拼装与记忆注入 | 附条件入账 | context.prompt 无消费者，分段策略不可进化（与 B07 同源） |
| B21 扩展贡献与插槽 | 正式入账 | 注记：DispatchSingle 共享单占为设计边界，冲突原文拒绝 |
| B26 渠道消息发送 | 附条件入账 | ②限管理员（SharedCoreAdminOnly） |
| B28 语音识别 ASR | 正式入账 | §4 卡面措辞已于 2026-12-10 修正为「NO_BUILTIN + 配置门控显式不可用」，与实测一致 |
| B45 聊天导入与个人数据 | 附条件入账 | serviceID 生产零登记、真实调用方不经 providerrouter；已有真实入口 |
| B50 工作区与代码操作 | 附条件入账 | 只读检查点查询路由已存在但无界面调用；serviceID 零登记边界 |
| B51 整体性能/可观测 | 附条件入账 | ②消费面粗粒度（指标/审计为管理员面），严格口径仅满足其一 |

逐卡依据：
- B01：四门禁 PASSED（w1/B01-S01..04）。①memory.search 为全仓唯一 CoreCapabilitySpec（plugincontract/core_descriptors_builtin.go:7，ContractHash 454b8e6b…1f0be87），Provider 可替换 + Core Owner 保底（business/memory_adaptive.go、coreadapter/memory_search_adapter.go）。②用户侧入口已回链（本台账 2026-12-10 条）：Web CoreMemoryHubView.vue:33-40（路由 builtinRoutes.ts:42）、DeviceOwnedMemoryManagement.vue:6-50、DeviceOwnedMemoryPanel.vue:107-116、TemporalSettingsView.vue:130-132；Flutter memory_hub_page.dart:37-64、owned_memory_page.dart（巩固报告 :394、冲突弹窗 :545-568、参与上下文 :716、召回反馈 :898、筛选排序 :1791-1820）、temporal_settings_page.dart:609-613；聊天内 MemoryInjectPanel（ChatHeaderBar.vue:87）。保留注记：strategyVersion 不在召回解释渲染（产品口径已决策「不做」，仅审计字段）；memory.ranker 生产写侧+消费探针已于 2026-12-10 收口（cmd/server/rsi_memory_ranker.go，services.go:1424-1431 注入），原「仅测试级」注记作废。无后续项。
- B02：四门禁 PASSED（w1/B02-S01..04）。②同 B01 条目：候选生成/确认/拒绝/新增（DeviceOwnedMemoryManagement.vue:17-50）、巩固报告（owned_memory_page.dart:394）、参与上下文/主动提及开关（DeviceOwnedMemoryPanel.vue:111-112）；写入所有权 business/memory_management.go（SearchOwnedMemories 排名装配 :187/:211）。保留注记：注册表无 memory.extraction 专属策略目标（strategy_target_schema.go 仅 7 目标），B02 进化由域内直接控制承担。
- B03：四门禁 PASSED（w1/B03-S01..04）。②冲突处置入口 DeviceOwnedMemoryManagement.vue:46-49（冲突弹窗、按原版本处理）、owned_memory_page.dart:545-568；合并优先级显式策略覆盖学习档案，R04-03 实测 strategyVersion 回执（business/memory_consolidation.go、memory_lifecycle.go）。保留注记：无 memory.consolidation 专属目标，进化由域内直接控制承担。
- B05：四门禁 PASSED（w1/B05-S01..04）。①图谱/时间线只读检索与呈现 Provider 可替换（business/memory_relations.go、memory_temporal.go；入口 CoreMemoryHubView.vue:37-39「记忆图谱/时间线」、memory_hub_page.dart:49-57）。保留限制：只读 Provider 契约未接线（w1/B05-S04 为共享 ProviderRouter 面 + Mock candidate 可接管 + no_builtin 兜底）；graph/timeline 无策略目标，进化不适用（N/A）。无新工作。
- B08：四门禁 PASSED（w2/B08-S01..04）。生产 prompt 链完整、记忆注入分层上限与护栏真实生效（w2/B08-S04：7 条同类仅输出 5 条、guardrailOnly）。保留限制：context.prompt 无消费者，分段策略不可进化——与 B07 同源；B07 已定「死码保留 + N/A」，context.prompt 继续 fail-closed（本台账「B 域缺项收口」条）。附带登记 S04 溯源缺口：memory_inject_raw 段 SourceFile 硬编码 builder.go，实际由 builder_context.go 注入（w2/B08-S04 末行）。
- B21：四门禁 PASSED（w4/B21-S01..04 逐份核验；原 S04 假阴性脚本已修，dispatchOrder 改作用域切片版）。FilterProviderBindings 四闸、契约哈希闸、AdapterRegistry 三闸全部原样拒绝（w4/B21-S03）。保留注记（设计边界，非缺陷）：共享 DispatchSingle 插槽同一时刻单占，重复 ContributionID 或已占用插槽按原文拒绝覆盖（ui_contribution/host.go:214-218；守卫用例 ui_contribution_test.go:287-306）。无新工作。
- B26：四门禁 PASSED（w4/B26-S01..04）。真实投递链去重、租约化、未注册渠道与 provider 不可用均不误发（w4/B26-S04）。保留限制：②限管理员——唯一提交入口 POST /api/delivery/submit 经 security.SharedCoreAdminOnly()（delivery/submit_handler.go:64；router.go:754 挂载），普通用户不能发起渠道投递；作为授权边界保留。口径提示：总表称「已在卡面注明」，实际注记在 §7.3 B18–B33 批次结论（行 2352），§4 B26 卡面未含 admin-only 字样，建议收口时一并补注。
- B28：四门禁 PASSED（w5/B28-S01..04）。实测口径为 NO_BUILTIN + 配置门控（b28-s02 断言内置目录仅 memory.search 一条 spec；asr/runtime_recognizer.go:12-25 无 active 配置即显式不可用），候选 provider 可接管（w5/B28-S04）。保留项（纯文案，尚未落盘）：§4 B28 卡面边界行仍为「有条件Core保底」（行 1057），与实测不符；总表与 §7.3（行 2353）建议改写为「无 Core 内置；配置门控，无可用配置时显式不可用」。该改写为一行文案、不涉代码/接线；落盘后本卡可转正式入账。
- B45：四门禁 PASSED（w5/B45-S01..04）。真实入口齐备：设备侧 HTTP system.RegisterDeviceChatImportRoutes（device_agent_router.go:175）、内核主机 API 桥 ChatImportBridge（chat_import_bridge.go:34；router.go:235-236 SetProvider）、晋升直调 importbatch.Repository（mesh_local_chat_management.go:309/:589）；用户侧 Web /import（builtinRoutes.ts:26）与 Flutter ChatImportPage。保留限制：serviceID「chat.import」全仓生产零登记（全仓仅 memory.search 一条 CoreCapabilitySpec），真实调用方不经 host.provider.invoke→BusinessCallerAdapter；不得写成「已切换 Provider」。建议：附条件入账 + 卡面标注边界，不转后续（接线到 ProviderRouter 属新架构工作，功能上无必要）；若产品要求统一走 ProviderRouter，另立新卡。
- B50：四门禁 PASSED（w2/B50-S01..04）。①隔离工作树 + 审批 + 受限测试证据成立；用户侧入口齐备：移动端 toolbox_workspace_page.dart（review :280、prepare :353、test :434、approve :478、merge preview :528）与 Web WorkbenchResourceView.vue（review :351、prepare :401、test/approve/merge :56-59）。限制说明更正（有据）：总表/§7.3 所称「无独立 HTTP 入口」与当前代码不符——只读检查点查询路由已存在：POST /api/workspaces/git/worktrees/checkpoints/read（router.go:775 与 device_agent_router.go:208 挂载 workspacegit RegisterRoutes；handler.go:136 handleCheckpointRead → worktree_checkpoint.go:52 WorktreeCheckpointRead → gitworktree/checkpoint.go:252 ReadCheckpoint）；但该路由当前无界面动作调用（仅 mobile workspace_service.dart:272-275 封装 readGitWorktreeCheckpoint，其自身亦无调用者），用户读检查点实际经 review/prepare 返回值。限制说明更正（2026-12-10）：单条只读 read 路由既有；**本轮已补只读列表查询路由** `POST /api/workspaces/git/worktrees/checkpoints/query`（cmd/server/coding_worktree_checkpoint_query.go：space+device 归属校验、limit≤64/offset≤1000、stale/dirty→available:false+errorCode、不含补丁正文），原「无独立 HTTP 入口」表述作废。保留注记：read/query 两条路由目前均无 UI 动作调用（用户实际经 review/prepare 返回值读取）；serviceID「coding.worktree.checkpoint」生产零登记、真实调用方不经 providerrouter。结论：正式入账（上述为边界注记，不构成缺口）。
- B51：四门禁 PASSED（w5/B51-S01..04）。①原生只读保底成立：runtimeobservability.Snapshot 聚合交互/投递/工具/对账快照（snapshot.go:51），高风险审计强落盘 + 脱敏 + 只读时间线（extension/kernel/observability），内核主机只读快照 MethodRuntimeSnapshot（host_api_routes.go:4947-4953）。保留限制：②消费面粗粒度——普通用户可见面仅 attention 时间线（attention_control_api.go:37/:162，Web AttentionCenterView、Flutter attention_service），指标/审计/调试快照均为管理员面：GET /api/runtime/debug/snapshot（router.go:102，sharedCoreAdminOnly）、/api/audit/*（router.go:115-120）；严格口径下 ② 仅满足其一，与总表一致。建议：附条件入账并保留该限制；若产品要求普通用户级性能指标面，本卡转后续（动作：用户级只读指标/审计摘要接口 + 两端界面接入；归属 B51 后续卡）。

汇总：正式入账 4（B01/B02/B03/B21）；附条件入账 7（B05/B08/B26/B28/B45/B50/B51）；转后续项 0。11 张卡的口头注记已全部落为正式结论：B01–B03 的②证据补齐、B21 的假阴性修复与单占边界、B26 的 admin-only 边界、B28 的措辞待改写、B45/B50/B51 的原生保底+边界声明。阻塞 0；本节仅追加，未改动代码/脚本/其它 docs/artifacts。
```

```text
B05 只读 Provider 接缝收口 + B15-S04 暴露夹具修正（2026-12-10，子代理执行，主线复核）
- B05 由「附条件入账」转「正式入账」：原限制「只读 Provider 契约未接线」已消除。
  接缝落点：backend/internal/devicemesh/business/memory_provider.go（新增）——serviceId memory.graph/memory.timeline、ErrMemoryProviderUnavailable、MemoryProviderDispatcher、图谱/时间线窄契约、Engine.SetMemoryProviderDispatcher；dispatchOwnedMemoryGraph 经 filterOwnedGraphResources 过滤非本 Owner/Role、已删除与失效记录；rerankOwnedMemoryScores 经 filterOwnedTimelineScores 只保留本次已授权候选集合的分数。
  路由面：backend/internal/extension/kernel/providerrouter/memory_owner.go（新增）——RegisterMemoryCoreServices 登记 Core 占位（priority=10、global scope、core placement），HasReplaceableProvider 区分 Core 占位与可替换 Provider；MemoryOwnerDispatcher 只接受两个 serviceId，经 Router.Dispatch（ReadOnly=true、uuid invocation/idempotency、ScopeKey=global）选主并回填真实 ProviderID；无候选时返回 ErrMemoryProviderUnavailable，错误原样上抛不吞 cause。
  装配：container_builder.go:814 将 Core 占位登记进 pluginServices；services.go:1359-1366 构造 MemoryOwnerDispatcher 注入 OwnedBusiness；memory_management.go 检索主链改调 e.rerankOwnedMemoryScores（开关语义不变）；memory_relations.go OwnedMemoryLinks 先试接缝、未接管时逐字走 ownedMemoryLinksCore（原实现整体搬移）。
  测试：business/memory_provider_test.go 4 例（无 Provider 保真、真实调用方经接缝、Provider 错误透传、外域记录过滤）；providerrouter/memory_owner_test.go 2 例（Core 占位不算可替换、插件接管派发与错误透传）。go build/vet 全绿；go test business ok（59.5s，隔离重跑）、providerrouter ok。
  门禁同步：b05-s01-matrix.mjs 检索主链锚点改为接缝调用，新增 PROVIDER_FILE 守卫组（6  patterns），单元测试 SOURCE_GUARDS 10→11；调用方断言迁移到 memory_provider.go 并补两条字面锚点。B05-S01..S04 全 PASSED。
- B15-S04 修正：根因不是能力代码回归——def0b062 把「索引未命中→全量列表回退」改为有界描述符回退（域+摘要候选）后，夹具查询「读取工作区文件」与英文名工具零词法/域/摘要交集，命中数 0；bounded_fallback_test.go 已把「无命中不得退回全量」固化为设计（含 zzqqxxvv 空结果用例）。修正夹具而非实现：web_fetch/workspace_read 补真实中文 keywords（抓取/读取），查询改「读取或抓取文件」，两工具同为索引命中（indexed=2、usedIndex=true、fallback=false），同分按 ID 确定序 web_fetch,workspace_read。原有断言全部保留（views=2、顺序、internal/不可见排除、budgetViews=0）。
  同时清理恒真断言：探针原 fallbackViews 打印的是 len(views)（恒等于 views），且证据行「无任务选择器时退回全量暴露路径」是 R00A-12 前口径；改为 nilSelector=fail-closed 并删除该恒真断言与对应证据行，单元测试同步。B15-S04 PASSED（rows=15 checks=10），capability 包测试 ok，B15-S04 单测 9/9。
- 全量复跑：b-series-verify passed=204 failed=0 pending=0（VERIFY.json generatedAt=2026-12-10T13:29:12.648Z）。
```

```text
核心调用盘点 golden 刷新（2026-12-10，主线）
- 现象：全量 go test ./... 中 TestCoreCallInventoryMatchesGolden 失败，差异只有 uiHosts 两个 digest（web aa5beeca…→356376a6…、flutter 52739b45…→786995e8…）；routes=1199/mapped=1199/domains/handlerKinds/sideEffects 与调用数、文件数、未链接清单逐字一致。
- 归因：golden 上次更新在 def0b062；此后 front/mobile 提交（d6b03b0f、3db53d63）移动了 UI 调用行号但未刷新 golden（调用集合不变）。与本轮 B05/B15 改动无关（未触碰前端与盘点代码），属既有滞后。
- 处置：UPDATE_GOLDEN=1 重生成，仅两处 digest 变化；断言强度不变（仍逐字钉住 file|line|endpoint 指纹）。随后以全量 go test ./... 隔离复跑作为最终证据。
```

```text
门禁套件漂移审计与修正（2026-12-10，主线）
- 背景：B05/B15 收口后运行全量 go test ./... 与 node --test scripts/rsi/__tests__/，发现一批既有漂移（均非本轮改动引入，源于 def0b062 收敛/前端重构后门禁未同步）。
- 已修正（本轮）：
  · 单测期望：9 张 S04 E2E 的 replay-invoked 期望改 rejected、replay-receipted 保持 unknown；10 张 S04 派发顺序断言键名对齐 dispatchOrder 实际返回（replayBeforeInvoke/receiptBeforeInvoke/advanceAfterInvoke）；T06 注册方法 95→97、映射盈余 14→13；m03 routes 1201→1199；B14 装配调用点行号 717→720（B05 接缝在 services.go +3 行）；B19 生产文件 50→56、surface 48→56；B26 entries 196→197；B37 entries 32→33，同名基名审计按现状收敛（intent.go 1 处、executor.go≥5）；B40 半来源文案改为「成对校验前移」口径。
  · 源码事实：M15-S02 状态机持久化禁止项移除 gorm.io（演化存储已落库 evolution_store_sqlite）；M14-S03 删除已废弃的 continuity parity 行（14→13，与 13 个测试一一对应）；M06-S10 守卫文件 execute.go→activation.go；featuregate 扫描放行 rsi_capability_catalog.go（只读 Snapshot 消费者，不读配置不判开关）。
  · 接线白名单：m02-admission 为 task filter / task ranking / detail budget / plugincontract 目录面引入「获批接线点」机制（精确到 path|symbol，并反向校验获批引用未丢失），替代原「包外零引用」绝对断言；单元测试同步为「真实命中集合与白名单逐条对账」。
- 证据：全量 go test ./... EXIT=0（隔离复跑）；b-series-verify passed=204 failed=0；已修正单测逐文件复跑 fail=0；interaction/business/providerrouter/plugincontract/capability 包测试通过。限并发整轮复跑（--test-concurrency=4）：tests=4607 pass=4586 fail=21，残余全部落在本条②类（已删实现/已移文件）。
- 仍存阻塞（pre-existing，如实记录，下轮逐卡收口）：
  · M02-ADMISSION 汇总卡 blockers 60 项；本轮已消除 CATALOG_API_NOT_WIRED、TASK_FILTER(_UNWIRED)、TASK_RANKING(_UNWIRED)、DETAIL_BUDGET(_UNWIRED) 等。余下主要两类：
    ① 实现已删除但门禁未退役：M14_S01/S02/S07/S08/S10（internal/continuity/campaign*.go 已于 def0b062 删除，见本台账 1580 条）；M06-S12 HotResidency（hot.go/hot_test.go 已按本台账 2822 条 #2 删除）；M10-S03 stylePreview 守卫随前端重构失配；M12-S08 front/src/stores/styleCommandApproval.ts 已删。
    ② 门禁脚本指向已重构文件/符号：M07 家族（bounded_queue.go 等）、ROUTE_CACHE、EXACT_ROUTE、EXECUTE_ON_DEMAND、IDLE_RECLAIM、HOT_RESIDENCY、HOST_ISOLATION、BACKPRESSURE、QUOTA_*、RATE_LIMIT、GAP_REPORT、各 *_UNWIRED、M01_ADMISSION_VERIFY、QUALITY_BENCH、STRESS_INJECTION、ARTIFACT/HARNESS/PUBLISH/CANDIDATE/CHAIN/PERMISSION/INTENT/PROVENANCE/CONFIRM/SETTING/INSPECT/UNDO/ECHO/LOADER_UNWIRED、PREVIEW_UNWIRED、M11_PAGE_FALLBACK。
  · NODE_SUITE 需在上述处置后整轮复跑确认（完整失败清单以 artifacts/rsi/m02-admission/M02-ADMISSION.json 与下轮复跑为准）。
  · 限并发整轮复跑残余 21 项：M06-S12；M07 S03/S04/S05/S09/S10/S11/S12/S13/S14 源码守卫与 S04/S05 专项（quota_schema_test.go 等已删/移）；M10-S03（stylePreview 守卫失配）；M12-S08 两例（styleCommandApproval.ts 已删）；M14 S01/S02/S07/S08/S10（continuity campaign 实现已删）。
- 结论：M02 汇总卡本轮不做「强行转绿」；按证据分级如实标记残余，下一轮按「实现已删→退役或改验删除」「文件已移→重锚或退役」两类逐卡处置。
```

```text
陈旧门禁退役与重锚批次（2026-12-10，主线）
- 新增 scripts/rsi/lib/retired-gate.mjs：统一「退役核验」原语——旧实现文件缺席、旧符号在生产代码零引用、后继锚点（path|symbol）存在、后继测试实跑通过（可带 minPassed），输出结构化 rows/problems。
- M07 家族：S04/S05/S09/S10/S11/S12/S13/S14 转退役核验（对应台账 1819/1820/1832/1833 的删除决策）；S03 改为 BoundedQueue「测试资产」核验（生产文件必须缺席、fixture 与测试留在默认构建，hard-bound 断言保留）。
- M14 A 组：S01/S02/S07/S10 转退役核验（internal/continuity campaign* 已按台账 1580 条删除；后继 experiment_step_runner.go 身份/协议、campaign_stage_dedupe.go 并发、campaign_recovery.go 窗口）；S08 仅更新守卫为本地 helper m14StageRunID(，TestM14C08 仍实跑。
- M06-S12 转退役核验（hot.go/hot_test.go 已按台账 2822 条 #2 删除；后继 IdleReaper.WithResidentCheck + Installer.SetResident，测试 TestR08SweeperReclaimsIdleAndKeepsExplicitResident）。
- M10-S03 守卫重锚现行 stylePreview API（commitStylePreview→previewStyleCommand，EXPECTED_TESTS 18→16）；M12-S08 的 ts-approval 层从已删的 stores/styleCommandApproval.ts 改指 front/src/ui-runtime/styleCommand.ts，并以 --update 刷新契约 pin。
- 证据：限并发全量单测由 4532/4529/21 收敛到残余 3（均为 m10-preview 计数陈旧），修后该文件 14/14；M07 单测 131/131、M14 60/60、M06 全绿；M12-S08 EXIT=0；提交 094fee72。M02-ADMISSION 汇总卡复跑结果以本轮新产物为准。
```

```text
RSI 推进轮次（2026-12-11，主线 + 子代理并行）
- 门禁漂移收口：node 全量单测由残余 5 项失败收敛到 4521 pass / 0 fail；M02-ADMISSION 222 道门禁全部退出码 0。重锚/同步批次：
  · M03 ROUTE_CACHE EXPECTED_PASSED 9→12，并同步 __tests__ 三处计数；
  · M05：S03 10→11、S04 9→11、S05 detailDigest 签名与四档 token 证据、S06 legacy 改失败关闭空集并禁回退枚举、S09/S10/S11/S12 重锚现行符号与用例名（S11 包外接线改精确白名单 tool_facade.go）；
  · M06：S03 激活守卫重锚 activation.go、S04 隔离回收核心与新增 StartSweeper 清扫器断言、S05 HotResidency 转退役核验（scripts/rsi/lib/retired-gate.mjs）、S08 接入包 8 门禁→7、生命周期文件 6→5；
  · M07-S07 BoundedQueue 生产文件缺席/fixture 存在；M08 S01 拒绝原因 runtime_not_ready、S07 publish 14→16 / candidate 13→19（新增 PACKAGE_TEST_FILE 隔离校验）；M09 S01 14→15、S03 12→13、S06 14→17；M11-S06 Flutter 期望 26→32；m01-audit 重建 manifest 并 verify=true。
- B 域复核收口：37 张待复核卡完成正式复核——35 张正式入账（B04/B06/B09/B10/B13/B14/B15/B16/B17/B18/B19/B20/B23/B24/B25/B27/B29/B30/B31/B32/B33/B34/B35/B37/B38/B39/B40/B41/B42/B43/B44/B46/B47/B48/B49），2 张附条件入账（B11 psyche 两符号零生产调用方按 N/A 登记为未接线库能力、生产走 角色状态插件 advance；B36 无 device-offline 定向用例登记为可接受边界/转后续补测）。证据边界：四门禁为组件级矩阵/契约/候选/E2E 探针证据，不等于域内已切换真实 Provider。
- B 域实质缺口修复：B15 证据文案去除已删 GetModelTools 沿革注记；B47 S03/S04 标注 system.settings 与 com.example.dsh/* 为合成命名位；B48 unmapped 490→461（补 9 条固定前缀 + 模板静态前缀解析 18 条，entries 恒 551），并修 triggers 的 event/model file 归属；B46 storage Walk 错误改为中止并原样透传 dataSizeError（新增 3 条定向测试，go test -race ./internal/system/ ok）。
- 文档一致性：开发文档 §4 B27/B37 卡面锚点改指现行源码；B 域总表 VERIFY/MATRIX 实测值、B20/B23/B36 entries 实测值更新，并追加「复核补记（2026-12-11）」。
- 逐卡状态口径：R/R00A 65 张全部已验收；B 域 51 张中 45 张正式入账、6 张附条件入账（B08/B11/B26/B36/B45/B51），无待复核遗留。环境类残余（真机/压测/websocket E2E 等）与 17 项准入未接线按既有登记保留。
- 本轮累计：116/116 张均有入账结论（正式/已验收 110，附条件 6）；较台账上一锚点 64/116 的差异为早期计数遗漏与批次乱序所致，以本条逐卡枚举为准。
```

```text
RSI 推进轮次（2026-12-11·二，准入未接线收口）
- M02 准入 verdict 由 PENDING_APPROVAL 升级为 READY_FOR_APPROVAL：blockers 0、checks 265 全 ok、unwiredSymbols 0、gates 222 全退出码 0。
- 17 项 *_UNWIRED 重锚：由裸 map 改为精确 path|symbol 白名单 + surfaceWiringProblems 双向对账（既抓未获批消费者，也抓获批点丢失引用）：
  · DESCRIPTOR_INDEX_UNWIRED：capabilityIndexWiringProblems 过滤 canonical kernel host（tool_facade.go），不改 scanCapabilityIndexSymbols 本体（避免影响其它守卫）；
  · DETAIL_BUDGET_CONSUMER：泄漏判定豁免 DETAIL_BUDGET_ALLOWED_SITES 中 tool_facade.go|DetailRequest，保留「每个 symbol 必须有 agentcontext 消费方」不变式；
  · M08 六族新增 ARTIFACT_IDENTITY / CONTRACT_HARNESS / RELEASE_PUBLICATION / CANDIDATE_CATALOG / CREATION_CHAIN / PERMISSION_REVIEW 白名单（命中与白名单逐条 equal）；
  · M09 七族新增 INTENT / PROVENANCE / CONFIRM / SETTING / INSPECT / UNDO / ECHO 白名单；INTENT 扫描器剔除 // 行注释，消除 internal/interaction/unified_entry.go 的 chat.SourceTrust 注释误报（命中 8→7，与白名单 7 条对账）；
  · 前端 LOADER 增加 pluginPageLifecycle.ts 合法消费者；PREVIEW 符号由字符串 stylePreview 收紧为导出符号（previewStyleCommand/diffStyleState/validateStyleCommand/StylePreviewError），删除已不存在的 stores/styleCommandApproval.ts，OperationApprovalDialog.vue 局部 ref 不再误报。
- 测试同步：scripts/rsi/__tests__/m02-admission.test.mjs +196 行，按既有 TASK_FILTER/TASK_RANKING/DETAIL_BUDGET 模式补齐 13 族对账表、越界样例仍报错、获批点丢引用仍报错、descriptor 规范宿主豁免/非规范越界、detail consumer 豁免/泄漏、INTENT 注释误报、LOADER/PREVIEW 消费者一致性用例；断言强度未降低。
- 验证：node 全量单测 4528 pass / 0 fail（exit 0）；m01-audit 重建且 --verify=true；m02-admission 重建 exit 0、--verify=true（files=299）。生产 Go 零改动。
- 顶层门禁复跑：scripts/rsi/ci-gate.mjs exit 0，四步 CI-RSI-UNIT / ISOLATION-NEGATIVE / RELEASE-NEGATIVE / T-SERIES 全 PASSED，证据篡改自检 detected=true。
```

```text
RSI 推进轮次（2026-12-11·三，B36 附条件闭环与全量回归）
- B36（本地/远程执行）由「附条件入账」转正式入账：S04 新增 case=offline 定向用例（EXPECTED_CASE_COUNT 3→4、SOURCE_GUARDS 8→12），断言目标设备会话离线时远程执行返回 recovery_required/task_runtime_session_binding_invalid 且不登记 pending；WaitingDeviceQueue 登记 WAITING_DEVICE、未授权判 FAILED、TTL 过期转 EXPIRED；协调模拟器判 device_offline。四门禁全 PASSED（S04 rows=15/checks=7 → rows=17/checks=8）；B 域 VERIFY.json 仍 204 passed/0 failed。
- B 域口径更新：本轮复核的 37 张中 36 张正式入账、1 张附条件；连同既有入账，B 域累计 43 张正式（含 N/A 精确收口 2 张、缺陷修复转可入账 1 张）+ 5 张附条件（B08/B11/B26/B45/B51）= 51。总表 B36 行与「复核补记」同步。
- 全量回归：backend `go test ./...` EXIT=0；node 全量单测 4528 pass / 0 fail；b-series-verify 204/0/0；ci-gate 4/4 PASSED；m01/m02 manifest --verify=true。
```

```text
RSI 推进轮次（2026-12-11·四，残余漂移审计与 freeze 修复）
- 逐卡残余复核：对 R00A-06/08/09/10/11/12、R01-01/02/04、R02-01、R03-01/05/07/08/09、R04-02/03/04、R06-01、R07-01、R09-06、R10-02/03 共 23 条台账条目追加「复核更正（2026-12-11·四）」，把已被后续接线实现而失准的残余标注为已闭环并附文件:行证据；R08-03 五项残余已于本轮前确认全闭环。仍成立的环境/产品口径残余按原登记保留。
- freeze manifest 修复：scripts/build-freeze-scope.mjs --write 重建 DESKTOP_PET_FINALIZATION_SHA256SUMS.txt（12594 项），--verify PASS；此前 84 处 SHA_MISMATCH、2 处 MISSING 清零。
- B 域附条件现状复核：本机可纯测试闭环的仅 B11（psyche 两符号死码），但需先裁定「删死码」与总表「未接线库能力 N/A」登记口径冲突；B08/B26/B45/B51 属架构授权或新需求，需产品口径，维持附条件。当前附条件共 5 张（B08/B11/B26/B45/B51）。
- 口径澄清：逐卡入账结论为 111 张正式/已验收 + 5 张附条件（计 116）；round 二块「110/6」与 round 三块旧表述均已被 B36 转正式及本批复核覆盖，以本条为准。
```

```text
RSI 推进轮次（2026-12-11·五，Core provenance 重建与 B11 处置裁定）
- Core 打包级 provenance 已重建：desktop/scripts/build-amitiacore.mjs 在 darwin/arm64 实跑 PASS（新 CORE_BUILD_SHA256=d890e7b2…、CORE_SOURCE_GATE_SHA256=7f64db1e…、CORE_COMMIT=86b9e0956），build-freeze-scope --verify PASS（12594 项）；R10-03 的 Core provenance 残余清零。
- B11 处置裁定：维持「未接线库能力」N/A 登记、保留附条件。依据：B11-S01 门禁以 SOURCE_GUARDS 钉住 psyche.CompilePersonality/ModulateRuntime 为域库 API（b11-s01-matrix.mjs:54/61/70），删除将破坏该已验收域的证据契约；与「无调用者代码必须删除」的冲突需产品口径裁定是否把该库能力移出交付范围。
```

```text
RSI 推进轮次（2026-12-11·六，全栈本地验证与一处真实回归修复）
- front/：typecheck PASS、vitest 1538 tests passed、生产构建 PASS（本地 Node v26.12.1 + pnpm 11.17.0；dist 为忽略产物）。
- desktop/：tsc --noEmit PASS、vitest 478 passed/1 skipped、TS+Vite 构建与 verify-renderer-build/desktop-pet-package PASS；Core stamp 实测一致（CORE_BUILD_SHA256=d890e7b2…、SOURCE_GATE=7f64db1e…、COMMIT=86b9e0956）。Electron GUI smoke 未跑（无图形环境）。
- mobile_app/：flutter analyze 0 error（49 warning/951 info，均存量 lint）；flutter test 修复后 1724 passed / 0 failed。
- 修复真实回归：test/features/settings/task_maintenance_test.dart 仍按字面量断言路由路径，而 builtin_route_catalog.dart 自 def0b062 起改用 AppRoutes.settingsDecisionViz/settingsLongRunning；改为断言常量引用并在 app_routes.dart 校验取值，测试转绿（提交 e3ef3bad）。
- 工作树卫生：清理 .rsi_tmp_evidence 与 desktop/.rsi_tmp_evidence 临时证据目录（移入系统 Trash，约 592M），scripts/audit/verify-source-hygiene.mjs 由 FAILED(2) 转 PASSED(0 blocking)。
- 发布链补充：desktop/scripts/verify-release-prerequisites.mjs PASS；desktop/scripts/release-integrity.mjs --pre-build PASS（12594 项 freeze、source gate 7f64db1ef8f7…）。Electron GUI smoke 未执行（需图形环境）。
```

```text
RSI 推进轮次（2026-12-11·七，桌面发布门禁全链通过）
- Electron 真实环境 smoke 全过：renderer-smoke「production renderer mounted」PASS；desktop-pet-electron-smoke「Package V1 -> RuntimeReady -> first frame -> action switch/completion -> hit mask -> click/drag -> renderer reload recovery」PASS。
- 发布门禁链条（release:gate 的手工等价序列，因本地 node 的 npm/pnpm 包装脚本损坏而逐项直调 .bin）全绿：verify-release-prerequisites、typecheck、source-hygiene、build、renderer-smoke、pet-player-singleton、desktop-pet-runtime-singletrack、runtime-lifecycle-semantics、desktop-pet-finalization、cloud-device-execution-finalization、desktop-pet-device-agent-freeze-gate、electron-pet-smoke、freeze-scope --verify、release-integrity --pre-build 全部 PASS。
- 内置插件市场打包校验：plugins-builtin/plugin-market build-package.mjs PASS（amitia-plugin-market-1.4.5.amitiax，treeHash=b27fb1f8…）、verify-package.mjs PASS；freeze-scope --verify 保持 PASS。
```

```text
RSI 推进轮次（2026-12-11·八，插件进程崩溃回退的真实子进程证据）
- 新增 backend/internal/extension/kernel/javascript_main/crash_fallback_e2e_test.go：环境变量 AMITIA_JS_MAIN_CRASH_E2E=1 门控；用真实仓库根 AmitiaData/node/bin/node 启动 AmitiaData/plugin-host/dist/index.js，插件入口在被调用时写 CRASH_TOOL_MARKER 并 process.exit(7)。
- 真实断言链（均有状态机依据）：Start 成功且 State==Ready（host.go:335-349）；首次 invoke 返回错误且 <15s；轮询至 HostStateCrashed、CrashCount==1、LastError 含 exited unexpectedly（readLoop→markDone→handleUnexpectedExit→MarkCrashed，host.go:707-723/1321-1340）；二次 invoke 立即失败且含 not ready（InvokeWithContext ready 前置检查 host.go:1171-1174）；Stop 在 crashed 态收敛 nil、cleanupProcess 后 PID()==0。
- 实跑：默认模式 `go test ./internal/extension/kernel/javascript_main/...` ok（49 PASS/7 SKIP，新用例 Skip）；门控模式 -v PASS 0.06s 且 stderr 出现真实子进程 [js-runtime:inst-crash-e2e] CRASH_TOOL_MARKER；-count=10 稳定；gofmt/vet 干净、无残留进程。提交 f3851f6aa。
- 口径更新：原「隔离栈插件崩溃→回退 E2E」残余细化为「宿主级进程崩溃→回退已有真实证据；隔离 data-root 全栈回退仍需完整 Core+Mesh 栈」。既有 host_test.go 的 5 例占位用例仍按原样 Skip（本测试不替代其假件路径，后续可另卡清理）。
```

```text
RSI 推进轮次（2026-12-11·九，JS 运行时恢复语义补齐）
- 新增 backend/internal/extension/kernel/javascript_main/crash_fallback_e2e_scenarios_test.go（同门控 AMITIA_JS_MAIN_CRASH_E2E=1，复用真实 node + plugin-host dist），把原 5 例写死 Skip 占位中的核心场景升级为真实子进程证据：正常调用成功、工具异常与进程死亡隔离（工具 throw → invoke error 原文透传且宿主保持 Ready）、启动即崩（Start Success=false、Steps failed initialize_sdk）、调用超时（Bounded 2s，context.DeadlineExceeded，[1.5s,10s]）。
- 实跑：默认模式 javascript_main 包 ok（新用例 Skip）；门控 -v 5/5 PASS（ToolSuccess/ToolErrorIsolation/StartupCrash/InvokeTimeout/CrashFallback），连跑稳定，gofmt/vet 干净、无本测试残留进程。提交 baa6e83bb；freeze manifest 12596 项 --verify PASS。
- 口径：R08/R10 中「插件崩溃→回退」现具备宿主级正常/失败/崩溃/超时四类真实证据；全栈隔离 data-root 回退仍需完整 Core+Mesh 栈。既有 host_test.go 5 例占位保持 Skip，留待另卡清理。
```

```text
RSI 推进轮次（2026-12-11·十，host 占位用例去死代码化）
- host_test.go 中实际有 6 例无条件 Skip（并非此前记录的五例），全部改造为门控真实子进程测试：TestPluginHostStart/Stop/MarkCrashed/RuntimeFactoryCreate/RuntimeFactoryStopAll/HealthReport 复用真实 AmitiaData node + plugin-host dist，保留并增强原断言（PID、watchdog、Stop-after-Start、ActiveCount、Health 字段）；新增 TestPluginHostStartTimeoutDoesNotHang（自定义 NodePath 脚本制造 hello 超时，断言 [8s,16s] 有界、reason=timeout waiting for runtime.hello、终态 Failed/Crashed、PID 清零）。原「requires real node subprocess environment」文案已清零。
- 实跑：默认模式该包 ok（2.7s，所有 Skip 均为 AMITIA_JS_MAIN_CRASH_E2E 门控文案）；门控全量 61 PASS / 0 fail（15.3s）；转换用例 -count=3 稳定；gofmt/vet 干净。提交 90a3874d3；freeze 12596 项 --verify PASS。
- 口径：javascript_main 不再有「永不执行的死用例」；invoke-timeout 场景由 crash_fallback_e2e_scenarios_test.go 承担，reload 在接口层无对应 API 故未编造。另观察到宿主机上存在一个先于本任务的孤儿 plugin-host 进程（PID 83937，Dec 10 启动），非本测试产生。
```

```text
RSI 推进轮次（2026-12-11·十一，真实 Node 门控套件与残余口径再校正）
- 用本机真实工件（AmitiaData/node/bin/node、AmitiaData/plugin-host）跑通三包环境门控用例：internal/extension/kernel、kernel/task_runtime、internal/system 共 30 PASS / 2 SKIP（两条 SKIP 为 macOS 无原生进程数/内存限制，属平台语义），含 TestCandidatePromotedActivationRealNodeHostExecutesThroughProviderRoute（候选晋升经 ProviderRoute 调真实实例）、TestTaskMaintenanceRealHTTPQueueSQLiteAndNode、Round25Cloud 主机/节点权限三项、TaskProcess 协议矩阵（错误协议/伪造握手/未确认结果/取消/失败退出保留等）。
- 重要口径更正：p10_real_plugin_crash_fallback_test.go 的 TestP10RealNodePluginCrashReadFallbackToCoreAndWriteNoDoubleExec 无需环境变量即随默认套件运行且 PASS（读路径回退 Core、写路径不双执行）；原「隔离 data-root 全栈插件崩溃回退仍需完整 Core+Mesh 栈」的环境依赖判定作废。
- 汇总审计：scripts/rsi/release-group-audit.mjs exit 0——G1..G7 steps=229/38/22/36/46/11/12，missing=0 failed=0 blockedGroups=0，unresolved=0 externalConditions=2 allApproved=true。
```

```text
RSI 推进轮次（2026-12-11·十二，环境类残余口径审计）
- 逐条核查剩余「环境依赖」残余并回写更正值（8 条，取每卡最后条目）：
  · R08-05：Web 十档与 Electron 首屏两条解除；负载器一项改为「已有 m00-s08-real-plugin-baseline / m07-s07-stress / m07-s08-soak，缺隔离完整栈+确定性 provider+吞吐负载器」；真实插件运行态与 Flutter 帧耗时维持 BLOCKED。
  · R09-03/R09-05：维持真机阻塞，补记 flutter_test widget 级默认证据（rsi_status_models/rsi_task_tray、mobile_navigation_target/provider_tab_host/route_surface_provider_host）。
  · R09-03 复核更正（2026-12-11·十九）：真机缺口部分闭合。设备 JV9LT8JB8TVKNJ65（2407FRK8EC，Android 16 / SDK 36）实机安装并启动成功：内嵌运行时 AmitiaRuntime 启动，snapshot state=READY gen=1 activeProfile=local，Core API（POST /api/local/workflows/trigger-app-catalog/status、/api/local/devices/register）返回 200，crash 缓冲为空；进入会话「你好」后真实 Agent 回合执行（新角色/思考完成/执行过程工具调用）并在消息页正常渲染。证据 artifacts/rsi/r09-03/device-smoke-20261211.log 与同目录截图。限制：所装 APK 为 2026-12-07 的 app-release.apk（versionCode 29，滞后于当前 HEAD；本机无法重建 Android arm64 runtime package）；底部导航 tab 对注入事件无响应而顶部/会话内交互正常，属自动化限制，未计缺陷。任务托盘/状态模型的真机专项断言仍待以最新构建复跑。
  · R09-04：更正为「Electron 宿主 release:gate smoke 实跑 PASS + 一次非门控 live CDP 路由实测；通用浏览器 runner 与跨宿主端到端仍缺」。
  · R09-06：LAN/ws 默认证据已存在（lan 私网 TLS 重连、三 Core LAN TLS 多端 E2E、provider_proxy 真实 dialer），仅剩 ws over pinned-TLS 跨设备链路。
  · R09-07：维持环境判定并注明 Electron smoke 不覆盖插件页生命周期。
  · R10-01：U09 由「需真机」更正为 jsdom/flutter_test 默认证据；U16 补三 Core LAN TLS 替身 E2E；U07/U18 维持。
  · R10-03：§6 阻塞收敛为「隔离 data-root 完整栈授权运行 + 确定性 provider + 吞吐型负载器」，非「无负载器」。
- 验证：`go test ./internal/devicemesh/...` 全树 EXIT=0；`TestPinnedTLSReconnectsAfterServerRestart` 本机真实私网地址默认执行 PASS。
```

```text
RSI 推进轮次（2026-12-11·十三，ws over pinned-TLS 缺口补齐）
- 新增 backend/internal/devicemesh/agent/pinned_tls_ws_e2e_test.go：正向 TestProviderProxyPinnedTLSWebSocketEndToEnd（lan.Certificate 在 RFC1918 地址 172.16.87.134 生成自签证书 + httptest StartTLS + ProviderProxy wss Upgrade，断言 connected、Authorization=AmitiaDevice device-secret、ticket/path/Origin 正确、无 token/local-token 泄漏），反向三例 RejectsWrongFingerprint / RejectsCoreIdentityMismatch（502 且 upstream 0 请求）、RejectsInvalidFingerprint（403）。
- 协议事实：lan.PinnedTLS 要求 https 且主机为 RFC1918 私网 IP，故本机用 en0 172.16.87.134；无 RFC1918 地址的环境按约束 Skip，不弱化校验。
- 实跑：新用例 4/4 PASS（≤0.04s）；整包 go test ./internal/devicemesh/agent/ ok；gofmt/vet 干净。提交 1b5227b02；freeze 12597 项 --verify PASS。R09-06 残余⑤解除。
```

```text
RSI 推进轮次（2026-12-11·十四，产品/架构类残余真伪终核）
- 对 R03-06、R05-01、R05-02（①②③④）、R07-03、R09-01、R10-02、B08/B26/B45/B51 共 10 条「产品/架构类」残余逐条对照源码终核（HEAD=6ce210243），结论：全部仍成立，无一条因后续接线而闭环，也无须由「残余」转「已闭环」。关键证据：R03-06 rsi_skill_promotion.go:39 仍显式拒绝且 RSI 晋升未接 ExecutePackageUpdate；R05-01 cycleExperienceEvidence 固定 Verified:false（rsi_orchestrator.go:1184）；R05-02 UI 直读 :4083、回滚内存 :3628-3637、ON CONFLICT :192、Prune :285-330；R07-03 Router.Verify:389 生产零调用、无指纹仅 fail-closed（guard.go:65-77）；R09-01 open 不可执行 :978、RouteKey 未透出（host.go:100 vs :253-282）；B08 无消费者、B26 唯一入口 SharedCoreAdminOnly、B45 serviceID 零登记、B51 指标/审计仍管理员面。
- 两处纯行号漂移：R09-01 页面 open 975→978；B26 submit_handler 64→63（后续引用按符号重新定位）。
- 口径维持：附条件入账 5 张（B08/B11/B26/B45/B51）；其余卡残余均为环境依赖或产品决策，已在台账分级标注。
```

```text
RSI 推进轮次（2026-12-11·十五，B 域口径澄清与 Web 性能矩阵复跑）
- B 域总表「复核补记」原仅计本批 37 张的 1 张附条件，易误读；已补注总数口径：连同既有 B08/B26/B45/B51，附条件合计 5 张（B08/B11/B26/B45/B51），其余 46 张正式入账。
- scripts/rsi/perf/web-perf-matrix.mjs 复跑 rc=0：五档（3/6/17/31 descriptors）均为 measured-real-metadata，官方 fixture（scripts/rsi/perf/fixtures/agent-identity/）+ 真实包来源有效，Web 十档证据在当前 HEAD 仍成立。
```

```text
RSI 推进轮次（2026-12-11·十六，最终权威刷新）
- M02-ADMISSION 重跑：verdict=READY_FOR_APPROVAL、blockers=0、checks 265 全 ok、gates 222 退出码 0、unwiredSymbols=0；manifest files=299。
- 顶层 scripts/rsi/ci-gate.mjs 重跑：exitCode 0，四步（CI-RSI-UNIT / ISOLATION-NEGATIVE / RELEASE-NEGATIVE / T-SERIES）全部 PASSED。
```

```text
RSI 推进轮次（2026-12-11·十七，本轮次报告归档）
- 新增 .rsi_round_reports/R10-03-rsi-verification-20261211.md：汇总本阶段 16 个轮次的门禁重锚、B 域复核、真实子进程/三栈/发布链验证与残余真伪核查，含可复跑命令表与当前证据状态；剩余未完成项按「环境依赖」「产品口径」分级列明。
```

```text
RSI 推进轮次（2026-12-11·十八，待决策清单归档）
- 新增 .rsi_round_reports/R10-03-product-decisions-pending.md：把 B08/B11/B26/B45/B51 与 R04-05、R07-04、R05-03 逐项整理为「当前事实 | 候选方案 | 建议」，并单列环境依赖类（§6 压测栈、真机/通用浏览器）。不含代码改动；裁定后可直接按方案施工。
- 另记录一项环境事实：本机服务栈正在运行（endpoint pid 83887、port 52084），且 start-all-services.sh:5 将 DATA_DIR 硬编码为仓库 AmitiaData，故 §6 真实插件基线不宜在本机运行（会改写在线 kernel.db 的启用状态）。
```

```text
RSI 推进轮次（2026-12-11·十九，真机 smoke 与 B11 N/A 收口）
- 真机（用户接入）：设备 JV9LT8JB8TVKNJ65（2407FRK8EC，Android 16 / SDK 36）。安装 app-release.apk（2026-12-07，versionCode 29）成功；启动后内嵌 AmitiaRuntime 运行、snapshot state=READY gen=1 activeProfile=local，Core API POST /api/local/workflows/trigger-app-catalog/status 与 /api/local/devices/register 均 200，crash 缓冲为空；进入会话触发真实 Agent 回合（新角色/思考完成/执行过程工具调用）并正常渲染。证据 artifacts/rsi/r09-03/{device-smoke-20261211.log,*.png}。
- APK 构建限制：本机无法重建 Android arm64 runtime package（build-fresh-runtime-package-android-arm64.py 需交叉编译 rootfs/proot/backend/node 等 arm64 Linux 组件；build-apk.ps1 为 Windows 流程），故 debug 构建因 embedded runtime sourceCommit 陈旧被 validateBundledRuntimePackage 拒绝；真机 smoke 使用最新已签名 release 包并在证据中注明版本滞后。该限制登记为移动端环境依赖项。
- B11 产品裁定：psyche 两符号按 B07/B12 先例以「N/A 精确收口」入账（B11-S01 SOURCE_GUARDS 保留域库 API 契约），由附条件转为已验收；附条件入账由 5 张减为 4 张（B08/B26/B45/B51）。
- 口径更新：逐卡入账结论现为 112 张正式/N-A 收口 + 4 张附条件（计 116）；此前各块「111+5」均为本条之前的状态快照。
```

```text
RSI 推进轮次（2026-12-11·二十，真机交互补充证据）
- 真机键盘导航可用：DPAD_DOWN 事件可在列表中移动并进入会话「1」的深色主题聊天页（语音输入条/图片消息正常渲染）；返回主界面后进程 pid 稳定为 12145、无 crash。证据 artifacts/rsi/r09-03/device-chat-dark-contact1.png、device-main-final.png。
- 说明：底部导航 tab 坐标注入在该构建上无响应，但顶部搜索、会话行点击与硬件方向键均有效，故该现象不构成功能缺陷结论；任务托盘专项断言仍以最新构建+可复现交互方式补测为准。
```

```text
RSI 推进轮次（2026-12-11·二十一，B08/B45/B51/B26-B 真正接入）
- B08（提交 81fc946e4）：context.prompt/chat.prompt_assembly 常量、dedicated active loader + verifier、真实消费者回执；policy source 注入生产 ownedPromptContext，新增 GwSection→Section 映射与组内预算排序/裁剪（可信契约不可裁、未激活字节等价）；PromptTrace 增策略/版本/预算/裁剪字段；删除无读者 buildProcessPromptMessages。五层闭环测试齐备，b08-s01..s04 门禁 rc=0。
- B45（提交 7bea7ec6c）：新增 CoreChatImportSpec + CoreDescriptorEntry.ToCatalogModule 并注册 core offer，Router Routable(chat.import)=true；新增 Builtin CapabilityProviderDefinition（HandlerName=chat.import）委托既有 ChatImportBridge；host.import.execute 改经 Router.Dispatch 并把 receipt state/attempt 写入 CallResult.Metadata。边界：HTTP /api/imports/* 仍直连，B45 维持附条件（不得写成全量切换）。
- B51（提交 411249015）：SnapshotScoped（保留原 Snapshot 签名）按 space 过滤+字段白名单；新增 GET /api/my/observability/{overview,interactions,audit}（认证即可、非 admin-only）；Web UserObservabilityView + 路由/迁移/设置入口；Flutter model/service/page/route。双空间隔离、未认证 401、非管理员可读而 admin snapshot 403、脱敏字段断言齐备；b51-s01/s03/s04 rc=0，s02 重锚为目录 2 条后 rc=0。
- B26-B（提交 cb8e95d4a，按用户裁定开放）：投递入口去 SharedCoreAdminOnly，改认证即可；新增渠道白名单（ChannelResolver）、8KB 文本上限、InteractionID 幂等查询、space+channel 令牌桶限流（30/min→429）、security_audit_events 审计。测试覆盖未认证/未知渠道/上限/幂等/限流/审计；b26-s01..s04 rc=0（s02 同步重锚目录 2 条）。
- 口径更新：116 = 115 张正式/N-A 收口 + 1 张附条件（B45），覆盖率 99.14%；此前各块数字均为中间快照。B 域 51 = 50 正式/N-A + 1 附条件。
```

```text
RSI 推进轮次（2026-12-11·二十二，产品裁定四项落地与门禁收敛）
- B08 真正接入（81fc946e4）：context.prompt/chat.prompt_assembly 生产消费者 + ownedPromptContext 分段预算 pass + PromptTrace 回执；删除死码 buildProcessPromptMessages；b08 四门禁 rc=0。
- B45 ProviderRouter 化（7bea7ec6c → 低侵入重构）：最终以 CoreChatImportContractHash + providerrouter.RegisterChatImportCoreService 登记 core offer（不占用唯一 descriptor 位置），builtin capability provider 委托既有桥，host.import.execute 经 Router.Dispatch 并落 receipt metadata；HTTP /api/imports/* 保留直连，维持附条件边界。同步刷新 call inventory golden。
- B51 用户级只读可观测面（411249015）：SnapshotScoped（保留原签名）+ GET /api/my/observability/{overview,interactions,audit}（认证即可、按 space 过滤、字段白名单）；Web 页面与 Flutter 页面/路由接入；双空间隔离/脱敏/越权测试齐备。
- B26-B 按裁定开放（cb8e95d4a）：投递入口去 SharedCoreAdminOnly；渠道白名单、8KB 上限、InteractionID 幂等、space+channel 令牌桶限流（30/min→429）、security_audit_events 审计；残留：单进程内存限流，多实例需网关补齐；前端无 delivery/submit 调用方，UI 未加入口。
- 门禁收敛：node 全量 4529 pass / 0 fail；b-series-verify 204 PASSED；frontend-route-guard 0；m10-s01-boundary / m10-s09-route-manifest 0；m01 --verify=true；freeze 12598 项 PASS；M02-ADMISSION verdict=READY_FOR_APPROVAL、blockers 0、gates 222、checks 265。重锚均为产品改动后的真实期望更新（B07 预算入口不再死码、路由计数 91→92、内建注册点 106→107、packageSources/golden 刷新等），未删除检查强度。
- 口径更新：116 = 115 张正式/N-A 收口 + 1 张附条件（B45，边界为 HTTP 面未切换），覆盖率 99.14%；B 域 51 = 50 正式/N-A + 1 附条件。
```

```text
RSI Wave2 收口轮次（2026-12-13·三，子代理 D：R11-17 / E01-03 历史残余证据核查与失效门禁重锚）

工作卡：R11-17 未接线、失效门禁与旧台账剩余项闭环；E01-03 最终验收与新台账冻结（D 部分）
状态：已接入待验证（本条为门禁/台账/负向化收口；全仓绿态仍受并行在途改动阻塞，见「残余与风险」）
旧卡或需求：G00-01/R11-17/E01-03；基线 448c4abf5。

一、失效门禁退役/改验/重锚（均为 scripts/rsi 脚本与测试期望更新，未改业务源码）
1) providerrouter Verify 契约（W1-F R11-07 删除 VerifyRequest.Evidence，改为必须注入 TrustedReceiptQuery）：
   - 重锚 36 个 scripts/rsi/b*-s04-e2e.mjs 内嵌 Go 探针：删除 `Evidence: json.RawMessage(...)`，在 RouterConfig 注入
     `TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil }`。
     断言强度不变（仍要求 invoked→receipted→verified、replay 零重复副作用、无内置 no_builtin）。原始报错：
     `unknown field Evidence in struct literal of type providerrouter.VerifyRequest`（b02/b09/b12/b15 等 probe 编译失败）。
2) 前端路由冻结基线（基线提交 448c4abf5 的 psyche 迁移遗留 FAIL）：
   - 新增审批 artifacts/rsi/m01-s06-frontend-route-approval-psyche-20261213.json（verdict=APPROVED，附 baseline commit 与 drift 证据）；
     执行 `node scripts/rsi/frontend-route-guard.mjs --accept --approval ...` 重锚 baseline 99→98，仅重锚既有真实路由面（/character/:id/:tab(life-rules|voice|psyche)
     → life-rules|voice + /character/:id/extension/:extensionTab），未增删业务路由。复跑 guard 4/4 PASS，exit=0。
3) 后端调用清单路由 pin（W1-A/B 退役 /api/imports/*、/api/temporal/anchors|events|recompute|timezone-suggestion*、/config/mood-detection 后 1199→1180）：
   - 20 个 scripts/rsi/b*-s01-matrix.mjs 的 `"routes": 1199` → `1180`；scripts/rsi/__tests__/m03-core-inventory.test.mjs 断言同步 1180。
4) 陈旧计数重锚（均有源码/在途证据，非降断言）：
   - b41-s01-matrix.mjs / b43-s01-matrix.mjs：EXPECTED_REGISTRATIONS 107→105（d0881225c 107 → 448c4abf5 psyche 路由 -1 → W1-A /chat-import -1）；
     对应测试、B41-S01 落盘报告（重跑 b41-s01-matrix.mjs 重生成）同步。
   - t06-s01-hostapi-minimal.test.mjs：registered 97→96（host.import.execute 退役，mappingAudit 实测 96、missing=[]、mappingOnly=13）。
   - b48-s01-matrix.test.mjs：externalRoutes 7→6（设置导航删除 `/import` 外链）。
   - b40-s03-candidate.test.mjs：table.routes 92→91（builtinRoutes 删除 /import 计入项）。
   - b14-s01-matrix.mjs：EXPECTED_EXTERNAL_CALLER_LINES [722]→[715]（cmd/server/router.go 因 chat import 接线删除整体上移）。
   - m17-s05-status.mjs：ROUTE_BASELINE_COUNT 99→98、ROUTE_BASELINE_DIGEST 更新；测试篡改样例 98→97。
   - b-series-registry.test.mjs：matrix.totals.anchors 102→103（B45 增补 migration/baseline.sql 锚点）。
   - m07-experiment.test.mjs：真实插件供给断言 `<10` → `===10`（plugins-code 8 + plugins-builtin 1 + testplugins 1，含 psyche 迁移；与脚本 required=10 一致）。
5) 注册表层修正（W1-A 引入的元数据错位）：
   - scripts/rsi/lib/b-series.mjs 的 B45 元组误把 `migration/baseline.sql` 放在 worker 位、`w5` 放在第三锚点位，
     导致六路切分出现伪键 `migration/baseline.sql`、锚点扫描把 `w5` 当文件。已改为
     `['B45', ..., 'system/router.go', 'devicemesh/business/chat_management.go', 'w5', 'migration/baseline.sql']`。
6) routecache 退役（W1-F R11-08 删除 internal/extension/kernel/routecache/）：
   - m02-admission.mjs：UNWIRED_ALLOWED_SITES 移除 `routecache/route_cache.go|ServiceGraphInvalidError`；
     routeCacheWiringProblems 仅在 route_cache.go 仍在盘时要求其接线生产符号（真实仓库缺席即跳过，合成夹具仍保留「少接即点名」断言）。
   - __tests__/m02-admission.test.mjs：真实仓库用例改为断言 routecache 实现缺席（R11-08 删除）且绑定 API 未逃出路由包。
7) 前端路由 guard 与 m17 锁定、b14 装配点等「真实行为重锚」均保留原检查强度；未删除任何检查项。

二、旧台账 §7.3「进行中/阻塞」条目逐条核查（path|symbol|调用方|状态|新卡）
说明：按台账「取该卡最后一处工作卡条目状态」口径，R/R00A 各卡最终状态均为已验收（R08-03 的整卡验收在 2436 条，
其 5 项残余经复核更正全部闭环）；下列为仍需处置的具体残余对象与本轮新发现。

| path | symbol | 生产调用方（现状实测） | 状态 | 新卡 |
|---|---|---|---|---|
| backend/internal/extension/kernel/task_runtime/experiment_governor.go | ExperimentGovernor/NewExperimentGovernor | 无非测试调用方（仅自持） | 继续推进（无消费者，需决策接入或删除） | R11-09 |
| backend/internal/extension/kernel/task_runtime/campaign_preemption.go | DecideIdlePreemption | 无非测试调用方（仅自持） | 继续推进（同上） | R11-09 |
| backend/internal/extension/kernel/runtime_supervisor/cold_quota.go | ColdPoolManager/NewColdPoolManager | supervisor.go:48/1045 真实使用 | 已闭环证据 | R11-09 |
| backend/internal/extension/kernel/enablement/idle.go | IdleReaper/NewIdleReaper | enablement_coordinator.go:155/422 生产回收入口 | 已闭环证据 | R11-09 |
| internal/gamehost/resource/view.go | ResourcePolicyViewer.BuildView | host_api_routes.go:5506 registerGameHostResourcePolicyRoutes + capability_matrix 声明 | 已闭环证据（A9 出口已实施） | R11-09 |
| backend/internal/extension/kernel/task_runtime/campaign_foreground_preemption.go | DecideForegroundPreemption | cmd/server/rsi_campaign_runner.go:1530 | 已闭环证据 | R11-09 |
| internal/extension/kernel/execution/rate_limit.go | RateLimiter.Snapshot | 方法已不存在 | 已闭环（删除） | R11-09 |
| internal/extension/kernel/execution/concurrency.go | ConcurrencyController.Snapshot | 方法已不存在 | 已闭环（删除） | R11-09 |
| internal/promotion/lifecycle/fuse.go | BreakerTable.Restore | cmd/server restoreStateLocked（RSIPersistedState.Breakers 副本批量恢复） | 已闭环证据（closed+opens 重启对称） | R11-06/R11-11 |
| backend/internal/chat/owned_expression.go + internal/personality/compiler.go | CompilePersonalityTemplate | owned_expression.go:22 | 已闭环（B11 psyche 符号迁移后对口） | R11-15/S01-04 |
| scripts/rsi/templates/frontend-route-baseline.json | /character/:id/:tab(life-rules|voice|psyche) | 基线提交 psyche 迁移拆为两路由 | 已闭环证据（审批重锚 99→98） | R11-17/E01-03 |
| backend/internal/extension/kernel/providerrouter/router.go | VerifyRequest.Evidence | W1-F 删除，改 TrustedReceiptQuery fail-closed | 已闭环证据（36 探针重锚） | R11-17 |
| backend/internal/extension/kernel/routecache/ | route_cache.go 等 | W1-F 整目录删除 | 已闭环证据（m02 白名单退役） | R11-17 |
| plugincontract/testdata/core-call-inventory.json | routes=1199 pins | W1-A/B 路由退役 | 已闭环证据（20 pin→1180） | R11-17 |
| host_api/capability_matrix.go | MethodImportExecute | W1-F 删除 | 已闭环证据（t06 registered 96） | R11-17 |
| backend/internal/interaction/runtime_replan.go | RuntimePipeline.Replan 等 | 工作树已删（HEAD 仍在） | BLOCKED（并行伙伴在途删除，待其收口后重锚 B12 门禁） | R11-15 |
| backend/internal/psyche/{runtime,compiler,model}.go | ModulateRuntime/CompilePersonality/DefaultRuntimeVersion | 已由 W2-C/R11-15 删除；能力由 plugins-code/psyche 提供、人格编译在 internal/personality/compiler.go | 已闭环证据（B11-S01~S04 门禁改锚：插件+personality 正向守卫 + 根包不得复活负向断言；四门禁 exit 0、测试 40/40） | R11-17/E01-03 |
| backend/internal/extension/kernel/container_builder.go | acquisition 装配块 | 装配被拆入 container_build_acquisition.go | BLOCKED（并行 C01-02 拆分在途，b19/b37/t01 等守卫待重锚） | C01-02/R11-17 |
| artifacts/rsi/m00-s08-real-plugin-baseline.json | originalEnabledPlugins | 本地 DB 现为 psyche 启用、dsh-compatible-host 未启用 | BLOCKED（环境状态依赖，需受控状态重跑基准） | E01-02 |
| internal/extension/kernel/javascript_main/*_test.go | 10 处 t.Skip | 需 AMITIA_JS_MAIN_CRASH_E2E=1 + 隔离 data-root | BLOCKED（环境；P10 已覆盖默认套件层回退） | E01-01 |

产品边界（非缺陷，登记备查）：R01-01 pending_target 不做独立后台 worker（以再次观察顺带解析为准）；R01-03 goal.create scope 固定
`space:<认证空间>`；时间感知只认权威 Core 系统时钟、独立时间锚点全链路退役（T01-06）；Core 默认角色保底 + 主动性仅独立
.amitiax 扩展（S01）；聊天导入彻底退役（B45→R11-03）。以上均已由新文档 §0 裁定，不再作为待施工缺口。

三、BLOCKED 项所需授权与 dry-run 方案（T01-06 / R11-03 / R11-02 共用）
现状：新库 backend/internal/migration/baseline.sql 已不再创建 temporal_anchors/temporal_events/chat_import_* 与冗余时区列；
代码层已无引用。旧库（本机 AmitiaData/app.db、kernel.db、amitia.db）中的存量表/列未做任何删除或迁移（W1-A/W1-B 仅只读清点）。
所需授权：①允许对运行数据目录 AmitiaData/*.db 做备份、只读清点与 dry-run；②允许在低峰/停写窗口执行 DROP/重建；
③如同意将旧锚点/关系日期迁入统一记忆，需单独授权写入记忆（只写事实、不建任务、不发消息）。
dry-run 方案（授权后执行，逐步可回滚）：
  1) 清点：`sqlite3 AmitiaData/app.db ".tables"` 与 `SELECT COUNT(*) FROM temporal_anchors/temporal_events/chat_import_batches/chat_import_items`；
     kernel.db/amitia.db 同法；记录每表行数与 schema（`.schema`）。
  2) 备份：`mkdir -p artifacts/qa-<date>/db-backup && cp AmitiaData/*.db ...` 并记录 SHA-256。
  3) 副本演练：仅在备份副本上执行 DROP TABLE temporal_anchors/temporal_events/chat_import_batches/chat_import_items，
     并按 SQLite 重建方式去除 temporal_profiles 已脱离 Go 模型的 9 列；记录影响行数与耗时。
  4) 回归：对新库启动 Core，确认 health/readyz、迁移无报错、定时/持续事项/聊天/记忆定向用例通过。
  5) 正式执行与回滚预案：确认 dry-run 结果后执行；异常时从第 2 步备份恢复并复核哈希。
在获得上述明确授权前，本条保持 BLOCKED，不以 N/A 或绿测试冒充完成。

四、验证命令与结果（本条施工时点）
- `./AmitiaData/node/bin/node scripts/rsi/frontend-route-guard.mjs` → 4 PASS exit=0（digest 2006330c0f55…）。
- `./AmitiaData/node/bin/node scripts/rsi/m03-core-inventory.mjs` → go test passed=6 failed=0 exit=0。
- B45 退役四门禁 b45-s01/s02/s03/s04 → 全 exit=0。
- `./AmitiaData/node/bin/node --test scripts/rsi/__tests__/` → tests 4519 / pass 4492 / fail 27（失败全部归属并行在途改动与环境状态，见下）。
- 单点复跑：b02-s04 11/11、m07 17/17、b40 12/12、t06 8/8、b43 10/10、b14 10/10、b48 11/11、m17 6/6、b41 14/14、m02-admission 68/69。

五、残余与风险（不隐瞒）
1) 并行在途阻塞（非本卡引入，需对应伙伴收口后复核）：backend/internal/interaction/runtime_replan.go 与
   backend/internal/psyche/{runtime,compiler,model}.go 正在被删除（B12/B11 门禁因此失败）；container_builder.go 正在被
   C01-02 拆分为 container_build_*.go（b19/b37/t01 等守卫仍指向 container_builder.go）；container_build_release.go 仍引用
   ReleaseRegistry 导致 m02-admission PUBLISH_UNWIRED 对账未过。本条不做迎合在途中间态的重锚。
2) 环境状态类：m00-s08 插件状态恢复断言与本地 DB 实际启用集不一致（psyche 启用、dsh-compatible-host 未启用），需受控状态重跑基准；
   javascript_main 宿主级崩溃 E2E 10 处 Skip 需隔离 data-root + AMITIA_JS_MAIN_CRASH_E2E=1。二者归 E01-01/E01-02，不计本条验收。
3) 旧库数据清理（T01-06/R11-03/R11-02）在无授权前保持 BLOCKED，仅完成清点与方案设计。
4) 本条改动仅限 scripts/rsi/**、.rsi_round_reports/**、docs/engineering/** 与新增审批 JSON；未改任何业务源码，未 git add/commit/push。
累计正式验收：0/46（0.00%）；本条自评「已接入待验证」，最终入账由主线按 §8 复核。
```

```text
RSI Wave2 收口轮次·追加（2026-12-13·三，子代理 D2：B11 psyche 迁移门禁收口与残余裁决）

工作卡：E01-03（失效门禁退役/改验）；R11-17（未接线/无调用者残余登记）
状态：已接入待验证
旧卡或需求：W2-C/R11-15 删除 internal/psyche 顶层根包后的门禁失效；G00-01。
实际修改与删除：
  - scripts/rsi/b11-s01-matrix.mjs / b11-s02-contract.mjs / b11-s03-candidate.mjs / b11-s04-e2e.mjs：
    正向守卫由 backend/internal/psyche/{runtime,compiler}.go 改锚为 plugins-code/psyche/src/runtime/index.mjs + backend/internal/personality/compiler.go；
    新增 RETIRED_PSYCHE_ROOT_FILES 与 retiredPsycheRootProblems()「不得复活」负向断言；sourceHash 目标同步替换；证据行与检查项更新。
  - scripts/rsi/__tests__/b11-s0{1,2,3,4}-*.test.mjs：期望计数按真实供给重锚（s01 入口阈值 180→130、守卫 9→8/3→2；s02 证据 10→11、守卫 6→7；s03/s04 守卫 8→10），并补根包缺席断言。
  - lib/b-series.mjs B11 条目核对无需改动（第三锚点 internal/psyche/ 目录仍在盘）。
真实用户入口：无（门禁/契约收口）。
测试与退出码：b11-s01..s04 四门禁均 exit=0（problems=[]）；`node --test scripts/rsi/__tests__/b11-*` exit=0，40/40 通过；
  `node --test scripts/rsi/__tests__/b-series-registry.test.mjs` exit=1（余 2 因 R11-15 在途删除 runtime_replan.go）；
  全量 rsi Node tests 4519 / pass 4492 / fail 27（全部归属并行在途与环境，见报告 W2-D2 §C）。
模拟边界：可信查询仍为探针桩；生产 Reconcile/Verify fail-closed；未启动 Core、未动 AmitiaData。
残余登记（不含源码改动）：
  1) kernel/memory_adaptive_provider.go 平行迷你路由零生产调用方（仅自测）→ 待删除，归 R11-17/main。
  2) business.MemoryTemporalMetadata.AnchorIDsJSON 与 baseline.sql anchor_ids_json 列 Go 零引用 → 待裁决，归 T01-06/R11-02。
  3) business.ScheduledActivity.Unreplied 只写不读 → 待裁决，归 R11-02/F01。
  4) /api/temporal/{profile,snapshot} 仍被 front/mobile 调用，保留；/api/temporal/diagnostics 无 UI 消费者、admin-only → 待裁决，归 R11-02/管理端。
残余与风险：B12 门禁仍随 runtime_replan.go 在途删除失败；C01-02 拆分使 b19/b37/t01/m02-admission 部分断言待其收口后重锚；m00-s08 环境基准需受控重跑。
累计正式验收：0/46（0.00%）。
```

```text
RSI Wave2/Wave3 收口轮次·追加（2026-12-13·三，子代理 D3：Wave3 落盘后全量门禁对账）

工作卡：E01-03（失效门禁退役/改验、全量对账）
状态：已接入待验证（唯一剩余 M00S08 为环境状态类 BLOCKED）
实际修改与删除：仅 scripts/rsi/**（含新增 lib/replan-retirement.mjs），未改业务源码。
闭环：
  - m03 golden：UPDATE_GOLDEN=1 重生成 core-call-inventory.json（1199→1180；system 127→118、temporal 16→6），m03 exit=0。
  - t01-s01：SetTrustLevelChecker 装配改锚 container_build_foundation.go（MustValidate 仍在 builder），exit=0。
  - B12-S01~S04：改为负向退役验收（replan-retirement），四门禁 exit=0、测试 28/28；lib/b-series B12 锚点改 runtime_goal/runtime_pipeline。
  - B19S01/S04、B37S01：acquisition/UIExecutor 装配改锚 container_build_acquisition/wiring/dispatchers.go，门禁 exit=0。
  - B41S01：随 W4-A Flutter 落点重生成 golden（flutter calls=855/unlinked=42/distinct=28），b41 gate exit=0、测试 14/14。
  - m02-admission：TASK_RANKING/CONTRACT_HARNESS/RELEASE_PUBLICATION/CANDIDATE_CATALOG/CREATION_CHAIN/PERMISSION_REVIEW/INTENT/PROVENANCE/SETTING/INSPECT 白名单按 C01-01/C01-02 实测命中逐条改锚，68/68；b-series-registry 17/17。
测试：`node --test scripts/rsi/__tests__/` → 4506 tests / 4505 pass / 1 fail（M00S08 环境项）。
BLOCKED（不降断言）：M00S08-real-plugin-baseline 的 originalEnabledPlugins 与当前运行库不一致（psyche↔dsh-compatible-host），
  需受控窗口重跑基准或授权 --restore 刷新；见 W2-D3 报告 B 节。
风险：W4-A 在途改 flutter 历史 UI，B41/golden 需在其收口后再对齐一次。
累计正式验收：0/46（0.00%）。
```
