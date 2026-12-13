# W1-F kernel 报告（R11-07 / R11-08 / R11-03 内核侧）

工作卡：R11-07 未知副作用与可信对账入口；R11-08 真实故障证据、路由缓存与健康联动；R11-03 聊天导入全链路退役（extension/kernel 内核部分）
状态：已接入待验证（内核侧完成；全仓收口依赖并行伙伴 A 的后端路由/DeviceMesh/系统层删除）
旧卡或需求：R07-03；R00A-07/R04-05/R07-04；用户最新裁定「聊天导入彻底移除」

## 1. R11-03 内核侧：chat.import / host.import.execute 退役

### 实际修改与删除（完整路径、符号）
删除：
- `backend/internal/extension/kernel/providerrouter/chat_import_owner.go`（`RegisterChatImportCoreService`）
- `backend/internal/extension/kernel/chat_import_bridge.go`（`ChatImportBridge`/`ExecuteRouted`/`DispatchChatImportRouted` 等）
- `backend/internal/extension/kernel/chat_import_capability_provider.go`（`registerChatImportCapabilityProvider`/`dispatchChatImportViaBridge`）
- `backend/internal/extension/kernel/plugincontract/chat_import_contract.go`（`CoreChatImportServiceID`/`CoreChatImportContractHash`）
- 仅服务于旧功能的测试：`chat_import_bridge_test.go`、`chat_import_routed_b45_test.go`、`providerrouter/chat_import_b45_test.go`、`plugincontract/core_chat_import_b45_test.go`

修改：
- `container_builder.go`：移除 `RegisterChatImportCoreService` 登记、`registerChatImportCapabilityProvider` 注册、`chatImportBridge` 构造与 `HostAPIRouteDeps.ChatImport`/`Container.ChatImport` 赋值、`builtinDispatcher` 的 `ChatImportHandlerName` 分支、`BuiltinHandlerVerifier` 中的 chat import 放行。
- `host_api/types.go`：删除 `MethodImportExecute = "host.import.execute"`。
- `host_api/capability_matrix.go`：删除 “Conversation Import” 能力条目与 `AllRegisteredMethods` 中的该方法。
- `host_api/permission_mapping.go`：删除该方法的权限映射（`conversation.import`）、ScopePolicy、`IsDataRouteMethod`、`RouteRiskForMethod`、`SideEffectLevel` 分支。
- `host_api_routes.go`：删除 `HostAPIRouteDeps.ChatImport` 字段与 `host.import.execute` 路由块。
- `container.go`：删除 `Container.ChatImport` 字段。

保留共享能力：`RegisterMemoryCoreServices`、摘要/权限/普通会话创建/消息存储、DeviceMesh 相关均未改动；`core_descriptors_builtin.go` 未改（属 R11-02）。

### 真实用户入口
旧入口已全部不可达：`host.import.execute` 路由不再注册（`setupDefaultHostAPIRoutes`）；`chat.import` 不再进入共享服务目录，`Router.Routable(ctx,"chat.import")==false`，无候选即无法派发；builtin dispatcher 不再识别该 handler；能力索引/矩阵不再列出。HTTP `/api/imports/*`、DeviceMesh `from-import`、`cmd/server/chat_import_runtime.go` 由伙伴 A 负责（其已在删除中，见「残余与风险」）。

### 测试
- 新增负向验收 `internal/extension/kernel/chat_import_retired_test.go::TestChatImportCapabilityFullyRetired`：断言 `AllRegisteredMethods`/`CapabilityMatrix` 无旧项；网关调用 `host.import.execute` 返回 `StatusFailed + ErrorCodeMethodNotFound` 且无输出；仅登记 memory core 后 `Routable("chat.import")==false`。通过。
- `GOTOOLCHAIN=local /usr/local/go/bin/go test ./internal/extension/kernel/ -run TestChatImportCapabilityFullyRetired -v` → PASS。
- `go test ./internal/extension/kernel/`（全量主包）→ ok 110.304s。
- grep 审计：`internal/extension/kernel/` 内 `chat\.import|host\.import\.execute|ChatImport|CoreChatImport` 仅剩上述负向测试中的断言字符串（必要旧标识，无活跃生产功能）；`routecache` 关键字在 kernel 内零命中。

### 模拟边界
无 Mock 宿主参与；负向测试使用真实 Gateway 路由表与真实 ServiceCatalog/Router。

## 2. R11-07 未知副作用与可信对账入口

### 复查结论
`Router.Verify` 在基线 448c4abf5 时**没有任何生产调用者**，仅被 providerrouter 测试与 kernel 接线测试调用（grep 全仓确认）。原实现只校验 `Evidence` 非空即把 `receipted→verified`，存在「人工提交任意证据即可放行」的绕过面。

### 实际修改与删除
- 新增 `providerrouter/reconcile.go`：`ReceiptVerdict{applied,not_applied,unverifiable}`、`TrustedReceiptQuery` 可信查询接缝、`ReconcileRequest`/`ReconcileResult`、`ErrNoTrustedReceiptQuery`、结构化证据 `receiptVerdictEvidence{source:"trusted-receipt-query"}`。
- `Router.Reconcile`：必须注入 `TrustedReceiptQuery`，否则 fail-closed；回执缺少请求指纹 fail-closed；结论 applied→落原始输出并推进 verified；not_applied→持久化结论到回执证据并允许重试；unverifiable/查询出错/非法结论→明确 unknown 且不推进。
- `Router.Verify`：改为只接受可信查询判定的 applied 结论；删除 `VerifyRequest.Evidence` 字段（结构上杜绝无指纹/模拟证据）。
- `guardReplay`：`latest.state==receipted && 证据为可信 not_applied` 时才允许同键开新 attempt 重试；其余未核验状态继续 `ErrUnknown` 禁止重试。
- `RouterConfig`/`Router` 新增 `TrustedReceiptQuery`；生产装配未注入可信查询源，因此生产环境 Reconcile/Verify 一律 fail-closed（符合「无可信查询 fail-closed」）。

### scope 为空核查（登记差异，未擅自改动）
生产两个真实调用方（`BusinessCallerAdapter` 与 `serviceDispatchRequest`）都**不设 `Scope`**，只设 `ScopeKey`。`applyScopeGate` 对空 `Scope` 直接放行，因此 provider 的 `Scopes` 声明在生产路径中实际不生效（仅测试显式设置 Scope 时才生效）。这是既有行为，若收紧为「空 scope 视为 global」会改变全部业务路由，属产品口径决策，已登记为差异；本轮只新增 `TestDispatchEmptyScopeStillRequiresScopeKey` 固定现状：空 Scope + 非空 ScopeKey 允许，空 ScopeKey 拒绝。

### 测试
`providerrouter/reconcile_test.go` 新增并全部通过：
- `TestReconcileWithoutTrustedQueryFailsClosed`：无查询→unknown，状态停留 invoked，重试仍被拒，零额外副作用。
- `TestReconcileThreeStatesWithSQLiteStore`：applied（SQLite，回放原结果、零重复副作用）、not_applied（只允许一次有界重试，attempt=2，之后再同键仍 unknown）、unverifiable、query_error。
- `TestReconcileAppliedSurvivesRouterRestart`：两个独立 `SQLiteReceiptStore` 实例复用同一 DB，第二个 Router 可核验并回放，证明跨重启一致。
- `TestReconcileRefusesReceiptWithoutFingerprint`：无指纹历史行 fail-closed。
- `TestReconcilePermissionDenialRemainsRejected`：权限拒绝保持 rejected，对账无可信查询时 fail-closed，不重试。
- `TestVerifyRejectsNotAppliedVerdict`：not_applied 不得通过 Verify 变 verified。
同步更新 `r07_03_test.go`、`fallback_receipt_test.go`、`router_test.go`、`providerrouter_and_exposure_wiring_test.go` 以注入可信查询；`TestRouterVerifyRequiresEvidence` 改写为 `TestRouterVerifyFailsClosedWithoutTrustedQuery`。
`go test ./internal/extension/kernel/providerrouter/` → ok；`go test -race ./internal/extension/kernel/providerrouter/` → ok。

### 模拟边界
可信查询为测试注入的确定性桩；真实生产尚无权威查询源，故生产路径按 fail-closed 处理，未伪造“可用”。

## 3. R11-08 路由缓存与健康联动

### 证据与决策
基线实查：`routecache.Cache` 仅 `Reset` 有生产调用（`InvalidateRouteState`），`Lookup`/`Reconcile` 只被自身测试引用；它是基于 `BindingSnapshot`/`BindingRequest` 的另一套选择缓存，与 `Router` 内部的 `(graphRevision,generation)` 图快照重复，接进真实路由会造成重复路由。按卡片「无收益或不适用则删除闲置缓存」执行删除。

### 实际修改与删除
- 删除 `backend/internal/extension/kernel/routecache/`（`route_cache.go`、`doc.go`、`route_cache_test.go`）。
- `container.go`：删除 `Container.RouteCache` 字段、`InvalidateRouteState` 中的 `RouteCache.Reset()`、`routecache` import。
- `container_builder.go`：删除 `RouteCache: routecache.New(...)` 装配与 import。

健康联动复核（沿用现有机制，未新建第二套权威）：`Router.Dispatch` 每次都用装配注入的 `HostHealth`（真实 Supervisor Probe + readiness/熔断/稳定 generation + 安装启用状态）过滤候选；宿主崩溃经 `kernelProviderHealthObserver.RuntimeProbed` 增量同步能力实例健康；`InvalidateGeneration`/catalog revision 使图快照失效。冷池不唤醒：`Supervisor.Probe` 只探测已存在实例（`byDefinition`），不启动冷实例。

### 测试
- 新增 `providerrouter/p08_health_cache_test.go::TestRouterCachedGraphStillEvaluatesRealHostHealth`：图缓存命中（graphLoads 恒为 1）前提下，宿主由健康转崩溃立即被 `GateHostHealth` 拒绝且不计旧选择，恢复后立即重新可服务——证明缓存命中不会带来陈旧健康误路由。
- 新增 `TestDispatchFailureClassification`：覆盖 timeout/cancel/idempotency_indeterminate/deadline→ambiguous(unknown)，permission/scope_denied→rejected，validation→business(rejected)，普通错误→infrastructure(unavailable)，并验证样本可编码。
- 既有 `p08_router_cache_test.go`（版本/generation 失效）与 `r07_04_test.go`（真实宿主健康过滤/回退）继续通过。
- `go test ./internal/extension/kernel/providerrouter/` 与 `-race` 均 ok；`go vet` 变更包 0 退出。

错误样本观察：dispatcher 将 `Reason` 映射为 `capability.ToolError`（含 `Cause`）上传，执行管线 `observability.ExecutionHook.FinishAttempt/FinishInvocation`（`internal/extension/kernel/observability/hook.go:454/519`、`StatusForExecutionError:1014`）记录状态与错误码，未新建平行观察系统。

## 4. 全量测试与残余风险

命令：`cd backend && GOTOOLCHAIN=local /usr/local/go/bin/go test ./internal/extension/kernel/...`
结果：除 `internal/extension/kernel/plugincontract` 的 3 个 inventory 用例外，其余全部 ok（含 kernel 主包 110.3s、providerrouter、host_api、runtime_supervisor 等）。

残余与风险（不隐瞒）：
1. `plugincontract` 的 `TestCoreCallInventoryCoversEveryBusinessDomain/MatchesGolden/RecordsSideEffects` 失败，原因是并行伙伴 A 正在删除 `internal/system/chat_import_*`、`cmd/server/chat_import_runtime.go`，而路由基线快照 `artifacts/rsi/baseline/final-1.json` 仍列 `/api/imports/*`，同时 temporal anchors、mood-detection 也在并航班次中。清单显示 unmapped 全部是 `/api/imports/*`、`/api/temporal/*`、`/api/config/mood-detection`，与本人删除的 kernel 符号无关；待 A 收口基线后复跑。
2. `cmd/server` 当前编译失败于 `rsi_skill_promotion.go:334`（另一并行 agent 的 `verifyInstalledSkillState` 签名调整中），非本人改动；本人删掉的 `KernelContainer.ChatImport` 引用已由伙伴 A 同步移除（`cmd/server/router.go` 现为 `ChatLogs`），对齐完成。
3. 生产尚未提供 `TrustedReceiptQuery` 实现，`Reconcile/Verify` 在生产为 fail-closed；要真正自动对账需后续补权威查询源（属新增能力，未在本轮虚构）。
4. 空 `Scope` 使 provider `Scopes` 声明在生产不生效，已登记差异（见 R11-07）。
5. `plugincontract/source_manifests_test.go` 的 core-only 静态清单仍含 `"com.amitia/chat-import"`（该文件不在本卡可改范围），仅作守卫不影响生产。

累计正式验收：R11-07、R11-08、R11-03（内核侧）三卡达到「已接入待验证」；全局 N/46 由主代理按台账汇总，本报告不代为计数。
