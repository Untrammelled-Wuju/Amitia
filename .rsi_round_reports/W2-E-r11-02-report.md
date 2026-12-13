# W2-E 报告：R11-02 Core 业务能力契约目录与真实入口覆盖

工作卡：R11-02（来源 R10-02/B01–B51，B45 已取消；依赖 G00-01、R11-03、T01-06）
状态：已接入待验证（盘点与退役核查完成；契约目录经评估维持既有口径，仅新增退役负向守卫；跨边界项已登记）
旧卡或需求：R10-02「全部业务域覆盖与控制面边界复核」；用户裁定「聊天导入彻底移除」「独立时间锚点彻底退役」「消息频率控制移除」

## 1. 结论摘要

1. **B45 聊天导入**：内核侧已彻底退役，契约目录、宿主能力矩阵/方法、共享服务图、插件清单均无 `chat.import` / `host.import.execute`；`internal/extension/kernel/chat_import_retired_test.go` 负向验收存在。本轮复核未发现复活点。
2. **T01-06 独立时间锚点**：`/api/temporal/anchors|events|recompute|timezone-suggestion*` 8 条路由已在 Wave1 从路由基线删除；`temporal_anchors`/`temporal_events` 专用表已从 `migration/baseline.sql` 移除；锚点专用 Go 模型/扫描器不在内核契约面。遗留 6 条 `/api/temporal/{profile,snapshot,diagnostics}` 属「角色/用户时间来源设置」（T01-02 范围），见 §6 登记。
3. **消息频率控制（F01）**：提醒/调度域已无每日上限/任务级频控字段；但 `business.ScheduledActivity.Unreplied`（未回复计数）零消费者，疑似「未回复降频」残留，见 §6 登记。
4. **契约目录**：`core_descriptors_builtin.go` 仍只声明 `memory.search`；`memory.graph`/`memory.timeline` 保持 NoBuiltin（其 Core 保底在 `business.Engine` 内部，共享服务图只登记可替换占位）。本轮实测：把这两个域补进目录会让 `b05-s01/s02/s03` 历史门禁直接判「内置已被伪造」并失败（B05-S02 报 10 项问题），故**未采纳扩充**，改为固化现状并加退役负向守卫。这是需要产品/D 裁决的口径分歧，不是可单方修改项。
5. **50 个原编号业务域**：均有既定结论（正式/N-A/附条件入账），本轮逐域复核关键锚点并登记证据（§5）。204 份历史组件门禁仅作组件证据，未当作生产覆盖。

## 2. 退役能力核查（命令证据）

### 2.1 B45 聊天导入

```
$ grep -rn --include='*.go' 'ChatImport|chat\.import|host\.import' backend/
backend/internal/extension/kernel/chat_import_retired_test.go:14,17,19,20,24,45,69,70   # 仅负向断言字符串
（生产 Go 代码 0 命中）

$ grep -rn --include='*.go' 'conversation.import|host.import.execute|Conversation Import' backend/internal/extension/kernel/host_api/
（0 命中）

$ ls backend/internal/extension/kernel/plugincontract/chat_import_contract.go
ls: No such file or directory
$ ls backend/internal/extension/kernel/providerrouter/chat_import_owner.go
ls: No such file or directory
```

`host_api.AllRegisteredMethods()`（capability_matrix.go:232 起）与 `CapabilityMatrix` 中无导入条目；`ServicePlacementCore` 的生产声明只剩 `providerrouter/memory_owner.go:66/74`（记忆图谱/时间线）。

### 2.2 T01-06 独立时间锚点

```
$ python3 - <<'PY'
import json
d=json.load(open('artifacts/rsi/baseline/final-1.json'))
for e in d['routes']['entries']:
    p=e.get('path','')
    if 'anchor' in p.lower():
        print(e.get('method'), p)
PY
（0 命中；final-1.json 已重锚为 1180 条路由）

$ grep -n -i 'temporal_anchors|temporal_events' backend/internal/migration/baseline.sql
（0 命中）

$ grep -rn --include='*.go' 'AnchorOccurrence|SalientAnchors|anchor_schedule|AnchorSchedule' backend/
（0 命中）
```

剩余 temporal 路由为 profile/snapshot/diagnostics（时间来源设置，非锚点调度），见 §6。

### 2.3 消息频率控制

```
$ grep -rn --include='*.go' -i 'dailyLimit|maxPerDay|sendLimit|perDayLimit' backend/internal backend/cmd
（0 命中）

$ grep -rn --include='*.go' -i 'frequency_control|FrequencyControl|daily_limit' backend/internal backend/cmd
（0 命中）
```

`internal/reminder/` 无 cooldown 字段；`internal/scheduler/backpressure.go` 的 `CooldownDuration` 是调度背压（状态切换迟滞），不是消息频率策略，保留。

### 2.4 契约/宿主 API/市场记录

- `host_api.CapabilityMatrix` 34 条能力条目无 anchor/import/frequency；`AllRegisteredMethods` 无退役方法。
- 插件清单（`plugins-code/*/amitia-extension.json`、`plugins-builtin/*/amitia-extension.json`）无 `chat.import`/anchor/主动性扩展条目；`plugins-builtin/plugin-market/src/runtime/index.mjs` 仅做插件列表/安装，无能力记录。
- `host_api/types.go` 无 `MethodImportExecute`；`permission_mapping.go` 无 `conversation.import`。

## 3. 契约目录评估（本卡核心分歧）

现状事实：

- `plugincontract/core_descriptors_builtin.go` 仅 `CoreMemorySearchSpec`（`memory.search`，placement=device，scopes=conversation+device，permission `memory.read:low`，输入输出为 `business.MemoryManagementQuery/Response`）。
- 生产共享服务目录另有两个 `builtin.core/core` offer：`RegisterMemoryCoreServices`（`providerrouter/memory_owner.go:53-78`）登记 `memory.graph`/`memory.timeline`，placement=core、priority=10、hash `sha256:memory-graph-v1`/`sha256:memory-timeline-v1`；容器装配见 `container_build_foundation.go:139` 附近注释。
- B 系列门禁把该状态钉死：`scripts/rsi/b05-s02-contract.mjs` 断言 `EXPECTED_SPEC_COUNT = 1`、目录 ServiceID 仅为 `memory.search`、`memory.graph` 必须 NoBuiltin；`b05-s03-candidate.mjs` 对 SPEC_FILE 做 ABSENT 守卫（不得出现 `"memory.graph"`）；`b05-s01-matrix.mjs` 记录 `builtinDeclaration=NoBuiltin`。

本轮做了可逆实测：临时把 `memory.graph`/`memory.timeline` 补进 `DefaultCoreDescriptorCatalog`（新增 spec + 更新 golden），结果 `b05-s02` 失败并明确报「图谱域必须是 NoBuiltin」「内置已被伪造」等 10 项问题（`b05-s01/s03` 亦会被 ABSENT/声明守卫拒绝）。随后已完整回退（golden 逐字节复原、plugincontract 全绿、B05 四门禁 PASSED）。

判定：是否把这两个「Core 占位 + Engine 内部保底」的域升格为 Builtin 描述符，属于产品/架构口径决策，且会重开已入账的 B05;在未获裁定前不单方修改。已按 §6 登记，建议由主线/D 统一裁决（若升格，需要同步改 b05-s01..s04 与 MATRIX 聚合）。

## 4. 实际修改与删除

新增（仅测试，无生产行为变更）：

- `backend/internal/extension/kernel/plugincontract/core_descriptors_builtin_test.go`
  - `TestDefaultCoreDescriptorCatalogPinsWiredBuiltinCore`：固定 builtin.core 契约目录服务集合为 `{memory.search}`，并断言 `memory.graph`/`memory.timeline` 保持 NoBuiltin、不占用 descriptor 位置。
  - `TestCoreDescriptorCatalogExcludesRetiredCapabilities`：退役负向守卫，禁止 `chat.import` 及 `anchor`/`temporal.`/`frequency` 前缀、`import`/`anchor` 标签与描述再进 builtin 目录。

未改：`core_descriptors_builtin.go`（维持既有契约）、catalog golden（`id-stability.json`/`core-call-inventory.json` 均无 diff）。

## 5. 51 域逐域结论（证据分级）

证据口径：**A=本轮实跑/实测源码**；**B=2026-12-10/11 已入账复核（`docs/engineering/Amitia_B域覆盖复核_51域总表_20261210.md` + `artifacts/rsi/b-series/w*/Bxx-S0y.json`）**。Provider Router 调用点只列真实存在者；其余域为内部调用链（`BusinessCallerAdapter`/`Router.Dispatch` 仅 serviceID 进入共享服务图时才可达）。

| 域 | 结论 | serviceID / 内置 | 当前权威实现（锚点） | PR 调用点 / fallback | 证据 |
|---|---|---|---|---|---|
| B01 记忆检索与排序 | 正式 | `memory.search` / Builtin（唯一 CoreCapabilitySpec，hash 454b8e6b…1f0be87） | `business/memory_adaptive.go`、`coreadapter/memory_search_adapter.go` | Router.Dispatch（AdaptiveMemory/routee2e）+ Core Owner 保底 | A+B |
| B02 记忆写入与形成 | 正式 | NO_BUILTIN | `business/memory_candidates.go`、`memory_observation.go`、`memory_management.go` | 内部调用；无路由 | B |
| B03 记忆合并与冲突 | 正式 | NO_BUILTIN | `business/memory_consolidation.go`、`memory_lifecycle.go` | 内部；strategyVersion 回执 | B |
| B04 记忆隐私与删除 | 正式 | NO_BUILTIN | `business/memory_privacy.go`、`memory_deletion.go` | 内部；越权原文保留 | B |
| B05 记忆图谱与时间线 | 正式 | NO_BUILTIN（Core 占位 + Engine 内部保底） | `business/memory_relations.go`、`memory_temporal.go`、`memory_provider.go` | `RegisterMemoryCoreServices`→`MemoryOwnerDispatcher`；无 Provider 时 ErrMemoryProviderUnavailable→Engine 默认 | A+B |
| B06 世界书与知识 | 正式 | NO_BUILTIN | `business/worldbook.go`、`internal/knowledge` | 内部；knowledge.search 已接线 | B |
| B07 模型上下文预算 | N/A（精确） | prompt.budget 不入服务图 | `internal/prompt/budget.go` | 内部 prompt IR 链；保留死链不接线 | B |
| B08 Prompt 拼装与记忆注入 | 正式 | NO_BUILTIN | `internal/prompt/builder_context.go`、`memory_inject.go` | 内部；context.prompt/chat.prompt_assembly 常量 + 生产消费者回执 | B |
| B09 反思/信念更新 | 正式 | NO_BUILTIN | `internal/interaction/reflection.go`、`mindruntime/reflection_run.go` | 内部交互链；outbox/幂等 | B |
| B10 角色与个性 | 正式 | NO_BUILTIN | `internal/character`、`internal/personality` | 编译进 prompt；用户设置为权威 | B |
| B11 情绪/关系/画像 | N/A（精确） | psyche 两符号零生产调用 | `plugins-code/psyche`→`advance`/`relationship.UpdateRelationship` | 生产走 chat.role.state→advance | B |
| B12 任务规划与重规划 | N/A（精确） | interaction.replan 不入服务图 | `internal/interaction/runtime_replan.go`、`runtime_goal.go` | 无可达触发点（Replan 0 调用者） | B |
| B13 多 Agent 协作 | 正式 | NO_BUILTIN | `internal/interaction/multi_agent.go`、`multi_agent_dependency_plan.go` | 聊天工具面 delegate/status/wait | B |
| B14 Agent 路由 | 正式 | NO_BUILTIN | `internal/agent/router.go`、`service.go` | 内部路由 + unavailable 保底 | B |
| B15 工具注册与选择 | 正式 | NO_BUILTIN | `capability/registry.go`、`exposure.go`、`mesh_owned_tools.go` | 聊天工具面；唯一模型注入 | B |
| B16 工具执行与回执 | 正式 | NO_BUILTIN | `capability/executor.go`、`invocation.go` | invoke→receipt→verify 三段证据 | B |
| B17 Skill 注册与执行 | 正式 | NO_BUILTIN | `extension/kernel/agent_skill`、`skill` | activate_skill 真实可用（Enum ≤32 有界） | B |
| B18 MCP 连接与工具桥接 | 正式 | NO_BUILTIN | `extension/kernel/mcp`、`mcpruntime`、ToolFacade | SharedCoreAdminOnly 管理入口 | B |
| B19 插件能力获取 | 正式 | NO_BUILTIN | `capability/acquisition`；acquire_capability/use_package | 聊天工具 + HTTP；审批/清理 | B |
| B20 扩展安装与启停 | 正式 | NO_BUILTIN | `lifecycle_manager`、`enablement`（Installer/LifecycleManager） | 生命周期真入口 | B |
| B21 扩展贡献与插槽 | 正式 | NO_BUILTIN | `contribution`、`ui_contribution` | 前端/UI 宿主；共享单占约束 | B |
| B22 插件事件与订阅 | 正式 | NO_BUILTIN | `event/event_dispatcher.go`、`event_subscription.go` | 事件总线；attempt 持久化已修 | B |
| B23 任务运行时/宿主 | 正式 | NO_BUILTIN | `task_runtime`、`internal/scheduler` | 内核任务运行时；租约/隔离 | B |
| B24 持续事项 | 正式 | NO_BUILTIN | `business/continuity_worker.go`、`internal/continuity` | RSIEvolutionScheduler.Tick 注册为 continuity work | B |
| B25 主动消息/提醒 | 正式 | NO_BUILTIN | `business/scheduled.go`、`internal/reminder` | 后台调度；外发副作用记账 | B（频率控制已删，见 §2.3） |
| B26 渠道消息发送 | 正式 | NO_BUILTIN | `internal/channel`、`internal/delivery` | 渠道 Provider 可替换；无 Core 内置时 UNAVAILABLE；30/min·space+channel 限流 | B |
| B27 聊天编排/模型网关 | 正式 | NO_BUILTIN | `internal/chat/model_gateway.go` | Harness 调用流程可进化 | B |
| B28 语音识别 ASR | 正式 | NO_BUILTIN（配置门控显式不可用） | `internal/asr/service.go`、`runtime_recognizer.go` | 无 active 配置即失败 | B |
| B29 语音合成 TTS | 正式 | NO_BUILTIN | `internal/tts/service.go`、`router.go` | 无默认可用时显式失败 | B |
| B30 实时通话 | 正式 | NO_BUILTIN | `business/realtime.go`、`realtime_invitation.go` | 编排/信号策略可替换 | B |
| B31 图片生成与处理 | 正式 | NO_BUILTIN | `internal/imagegen`、`internal/imageprovider` | 输出存储权威不外移 | B |
| B32 浏览器与自动化 | 正式 | NO_BUILTIN | `internal/browseragent`、`agent/browser_agent.go` | 外部操作受审批 | B |
| B33 Android 设备操作 | 正式 | NO_BUILTIN | `internal/androidnative`、`androidsystem` | 系统权限边界保留 | B |
| B34 iOS 设备操作 | 正式 | NO_BUILTIN | `internal/iosnative`、`ioshostbridge` | 按 iOS 限制协商；错误原文透传 | B |
| B35 设备能力与会话 | 正式 | NO_BUILTIN | `devicemesh/capabilities`、`protocol` | WS runtime + catalog.Normalize | B |
| B36 本地/远程执行 | 正式 | NO_BUILTIN | `task_runtime/mesh_remote_executor.go`、`devicemesh/agent` | 离线 fail-closed + 等待队列 | B |
| B37 UI Agent | 正式 | NO_BUILTIN | `uiagent/intent.go`、`executor.go` | 只生成合法候选，不越验证 | B |
| B38 Web 页面与导航 | 正式 | NO_BUILTIN（内建视图渲染） | `front/src/router/builtinRoutes.ts`、`ui-runtime/navigationRegistry.ts` | 动态 UI Provider 可替换，原生保底 | B |
| B39 Web 组件/样式 | 正式 | NO_BUILTIN（内建主题保底+安全闸） | `styleRuntime.ts`、`pageProviderRegistry.ts` | Schema 样式 Provider 可替换 | B |
| B40 Web 插件 UI 宿主 | 正式 | NO_BUILTIN（惰性加载+异常隔离） | `clientPluginRuntime.ts`、`ExtensionPageHost.vue` | 半来源成对校验 | B |
| B41 Flutter 导航 | 正式 | 无（动态路由注册表） | `ui_navigation_registry.dart`、`mobile_ui_host_command_host.dart` | 动态路由 + 原生构建 | B |
| B42 Flutter 动态 Schema | 正式 | 无（descriptor 运行时） | `mobile_dynamic_runtime.dart`、`mobile_style_runtime.dart` | 合法 Schema 可替换，失败恢复原 UI | B |
| B43 Flutter 插件页 | 正式 | 无（宿主按需构建） | `provider_tab_host.dart`、`route_surface_provider_host.dart` | 失败边界 + 资源释放链 | B |
| B44 桌面 Electron 宿主 | 正式 | 无（宿主实现） | `desktop/src`（DesktopHostManager + SnapshotApplier） | 冲突阻断/失败回滚 | B |
| B45 聊天导入与个人数据 | **已取消→R11-03 全链路退役** | 无（生产零登记） | 已删除（`internal/chat/importbatch`、`business/chat_import.go`、`kernel/chat_import_bridge.go` 等） | 旧 host.import.execute 返回 method_not_found，无副作用 | A（§2.1） |
| B46 备份/数据治理 | 正式 | NO_BUILTIN | `system/data_portability_handler.go`、`storage_service.go` | 导出插件可扩展 | B |
| B47 用户设置 | 正式 | NO_BUILTIN | `system/settings_store.go`、`setting_apply.go` | CAS expectedRevision；sharedCoreAdminOnly | B（R11-10 复推中） |
| B48 Web 设置界面 | 正式 | NO_BUILTIN（内建设置页） | `front/src/views/settings`、`model-config` | 写入口鉴权 | B |
| B49 Flutter 设置界面 | 正式 | NO_BUILTIN（分类页 fallbackRoute） | `mobile_app/lib/features/settings` | 同上 | B |
| B50 工作区与代码操作 | 正式 | NO_BUILTIN | `gitworktree/checkpoint.go`、`multi_agent_coding_worktree.go` | 只读 read/query 路由；工作树不直接部署 Core | B |
| B51 整体性能/可观测 | 正式 | NO_BUILTIN | `internal/runtimeobservability`、`extension/kernel/observability` | 用户级只读面 /api/my/observability/* | B |

结论统计：50 域全部有既定结论（含 B07/B11/B12 精确 N/A），B45 有彻底退役证据。本轮未发现「原生可接管业务被随意标 N/A」的新增反例；B05 的「Core 占位未纳入契约目录」为已登记口径分歧（§3/§6）。

## 6. 跨边界登记（需 D/B/C/主线收口）

1. **`internal/extension/kernel/memory_adaptive_provider.go` + `memory_adaptive_provider_test.go`**：平行迷你路由，自建 `ServiceGraphRequest` 且只含 `memory.search`，绕过共享服务目录；全仓生产零调用方（仅自身测试引用）。符合「无调用者代码必须删除」，建议删除或并入共享 `ServiceCatalog`。属 kernel 包，超出本卡边界。
2. **`plugincontract.CoreServicePriority`**：B45 时期 `ToCatalogEntry.ToCatalogModule` 删除后已无读者；`providerrouter/memory_owner.go` 硬编码 `Priority: 10`。建议 memory_owner 复用该常量，或删除常量（二选一，避免契约常量说谎）。
3. **`host_api.CapabilityMatrix` 重复条目**：`Name:"Conversation Archive"` 出现两次（`MethodConversationLogsRead/Manage/Export` 的 NEW_MINIMAL 与 `MethodConversationArchive` 的 REUSE_EXISTING），建议合并或改名区分。属 host_api 包。
4. **`business.MemoryTemporalMetadata.AnchorIDsJSON` + `baseline.sql` `anchor_ids_json` 列**：Go 字段全仓零引用，疑似锚点系统残留（T01-06 范围）。需确认是否随统一记忆时间元数据契约保留。
5. **`business.ScheduledActivity.Unreplied` / `ScheduledConversationActivity`**：零消费者，语义为「上次用户消息后的主动消息数」，疑似「未回复降频」残留（F01 范围）。
6. **`/api/temporal/{profile,snapshot,diagnostics}` 6 条路由**：仍在 `cmd/server/router.go:903` 经 `temporal.RegisterRouter` 注册，属角色/用户级独立时间来源设置，按 T01-02 应退役或收敛；本卡仅登记。
7. **B05 门禁口径**：若产品裁定把 `memory.graph`/`memory.timeline` 升格为 Builtin 描述符，需要 D 同步重锚 `scripts/rsi/b05-s0{1,2,3,4}*` 与 MATRIX 聚合；否则维持现状（本报告采用）。
8. **`scripts/rsi` 未改动**：本卡未触碰门禁脚本，符合边界约定。

## 7. 测试与证据

实跑命令与结果：

```
$ cd backend && GOTOOLCHAIN=local /usr/local/go/bin/go test ./internal/extension/kernel/plugincontract/ -count=1
ok  github.com/u-ai/backend/internal/extension/kernel/plugincontract  4.3s

$ go test ./internal/extension/kernel/{plugincontract,providerrouter,host_api,routee2e,coreadapter,routeconformance}/... -count=1
全部 ok

$ cd /Users/untrammelled/Desktop/Project/U-AI && node scripts/rsi/b01-s02-contract.mjs
"status": "PASSED"
$ node scripts/rsi/b05-s0{1,2,3,4}*.mjs   （逐张）
b05-s01-matrix PASSED / b05-s02-contract PASSED / b05-s03-candidate PASSED / b05-s04-e2e PASSED
```

新增守卫测试：`TestDefaultCoreDescriptorCatalogPinsWiredBuiltinCore`、`TestCoreDescriptorCatalogExcludesRetiredCapabilities` 均 PASS。

受限说明：`go test ./internal/extension/kernel/...` 当前无法整体跑通——并行伙伴正在拆分 `container_builder.go`（C01-02），`internal/extension/kernel` 与 `pet_center` 处于中间态编译错误（如 `container_build_acquisition.go:12:69: expected ';', found "os"`、`container_build_storage.go:137:43: undefined: context`）。该失败与本卡改动无关；`plugincontract` 及其依赖子包全绿。

模拟边界：本卡为盘点/契约核查，未启动 Core、未连数据库、未发起真实 HTTP；退役负向证据为源码级 + 既有内核负向测试（W1-F 已落盘），未做运行中服务的实网探针。

## 8. 残余与风险

1. B05 契约口径分歧未决（§3）：目录只覆盖 `memory.search`，而生产存在两个 `builtin.core` Core offer；现状由历史门禁钉死，需产品/D 裁决。
2. `memory_adaptive_provider.go` 这类「平行路由」若不定期清理，会继续绕过共享目录形成第二套路由语义。
3. `AnchorIDsJSON`、`ScheduledActivity.Unreplied` 是否为退役残留需业务确认；删除前需排除序列化兼容诉求。
4. 本卡 50 域证据主要沿用 2026-12-10/11 已入账复核结论，本轮只对关键锚点与退役面做了源码级抽查；「逐入口证据」粒度仍不如 204 门禁的组件级矩阵，不宜据此宣称生产覆盖。
5. 工作树含多代理并行改动，本卡改动仅 `core_descriptors_builtin_test.go` 一个新增测试文件；未改生产代码、未改 golden、未改 scripts/rsi、未动构建产物与运行中服务。
