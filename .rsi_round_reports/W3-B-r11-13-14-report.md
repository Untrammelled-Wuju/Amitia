# W3-B 报告：R11-13 自我控制真实发现/页面打开/渠道投递 与 R11-14 Meta-RSI 消费链

- 子代理：B（Wave3）
- 基线提交：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`（工作树含 Wave1/2 未提交改动）
- 施工日期：2026-12-13
- 权威依据：《Amitia_Harness_RSI_继续开发与主动任务收敛文档_20261213》R11-13（589-597 行）、R11-14（599-607 行）、§8（746-764 行）；旧台账 R09-01、R06-01～04；`docs/engineering/Amitia_B域覆盖复核_51域总表_20261210.md` G1/G2。
- 工具链：Go `/usr/local/go/bin/go` + `GOTOOLCHAIN=local`（backend/ 内）；Node `./AmitiaData/node/bin/node`；Flutter `/usr/local/share/flutter/bin` + `$HOME/.cargo/bin` 前置。
- 边界：未改 `rsi_orchestrator.go`、`rsi_routes.go`、`RsiControlPanel.vue`、`rsi_evolution_page.dart`、`scripts/rsi/**`；未执行 git checkout/stash/commit/pull/push；未改构建产物与运行中服务。

## 0. 一句话结论

R11-13 的两个点名缺口已修复：页面能力条目现在暴露注册键 `routeKey` 与 Web/Flutter 共用的真实路由 `route`，`open` 动作由「不可执行的只读目录」改为指向真实存在的 `uiagent.navigate`（有效页面 `executable=true`，未生效/禁用页面仍带原因拒绝）。R11-14 的 META 否决历史从纯内存升级为持久化（含旧库迁移），`min_gain_permille`/`plateau_limit` 两个「只写不读」参数接入真实裁决决策，`attempt_limit`/`novelty_floor_permille` 两个无读者参数删除；Meta 快照经既有 `/api/rsi/status` 成为被客户端状态服务真实读取的载荷。全量 `go build ./...`、`go test ./cmd/server`、受影响内部包、vue-tsc、flutter analyze 均通过。

## 1. 实际修改与删除（完整路径、符号）

### 1.1 R11-13 页面 open 与 RouteKey

- `backend/internal/extension/kernel/extension_page_host/host.go`
  - `PageNavigationItem` 新增 `RouteKey string \`json:"routeKey"\``；`pageRegistry.ListNavigation` 从 `def.PageSpec.RouteKey` 填充（该字段自注册起只写不读，现真正透出）。
- `backend/cmd/server/rsi_capability_catalog.go`
  - `RSIControlCapability` 新增 `RouteKey`、`Route` 两个 JSON 字段。
  - 新增 `rsiPageRoute(item)`：把页面注册键映射为 `/extension/page/{pageId}?extensionId={ext}`（Web 路由 `/extension/page/:pageId` 与 Flutter `AppRoutes.extensionPage` 同路径，查询参数两端均支持）。
  - 新增 `rsiPageOpenAction(item)`：`Tool=builtin.UIAgentNavigationToolName`；`item.Effective && !item.Disabled` 时 `Executable=true`，否则 `Reason="页面未生效或已禁用，打开由客户端导航执行且不会报成功"`。原「页面发现为只读目录」占位文案删除。
  - 页面条目同时写入 `RouteKey`、`Route`。
- `backend/cmd/server/rsi_control_capability_discover_test.go`
  - `TestRSIControlCapabilitiesDiscoverPageFixture` 断言反向更新：`routeKey=="plugin.demo/memory"`、`route=="/extension/page/memory?extensionId=plugin.demo"`、`open.Executable==true && open.Tool==builtin.UIAgentNavigationToolName && open.Reason==""`。
- 导航真实性核验（未改代码）：`uiagent.navigate` 已在正常聊天工具面注册（`container_build_dispatchers.go:187`），`mesh_owned_navigation_test.go` 证明其可在普通会话执行；SSE UI Host 以来源设备会话寻址，跨设备误投返回 `ui_navigate_ignored`，离线/超时返回 `navigationOutcomeUnknown`（unknown 结果，不报成功）。

### 1.2 R11-13 入口/渠道核查（只读核查，无死链需删）

- Web：`front/src/navigation/settings-navigation.ts`、`appSections.ts` 全部路径在 `front/src/router/builtinRoutes.ts` 有对应路由（`/settings/*` 为 children 相对路径）；`front/src/__tests__/settingsNavigation.test.ts`、`sectionNavigation.test.ts` 11 项通过。
- Flutter：`mobile_app/test/app/route_coverage_test.dart` 2 项通过，覆盖 `settings_navigation.dart` 全部 `AppRoutes.*` 静态/动态路由解析。
- 审批/观察入口：`/api/rsi/approvals`、`/pre-authorizations`、`/self-control/execute|undo|inspect` 均被 Web `front/src/views/kernel/rsi-api.ts` 与 Flutter `rsi_status_service.dart`/`rsi_status_controller.dart` 真实调用。
- B26 渠道投递：`/api/delivery/submit` 保留认证、`MapChannelResolver.Has` 白名单、`MaxSubmitTextBytes=8KB`、`interactionId` 幂等、`SpaceChannelRateLimiter` 30/min、审计 sink（`delivery_submit_open_test.go` 门禁仍在，未改动）。

### 1.3 R11-14 Meta-RSI 持久化与参数接线

- `backend/cmd/server/rsi_meta.go`
  - `RSIMetaStateRecord` 新增 `VetoedPoliciesJSON`、`NoGainRounds` 两列；`NewRSIMetaController` 加载并解码否决映射，持久化时写回。
  - `RSIMetaSnapshot` 新增 `VetoedPolicies`、`NoGainRounds`，`Snapshot()` 复制否决映射后返回。
  - `MaintainMetaPolicy`：回退、无提案、命中否决、晋升未通过四条路径调用 `bumpNoGainRounds`（失败原样上抛，不再吞异常）；裁决停滞值 `metaStagnation(noGainRounds, plateauLimit)` 传入 `AdjudicateAndApplyPolicy`。
  - `AdjudicateAndApplyPolicy`：显著性阈值由硬编码 `0.01` 改为活动策略的 `early_stop.min_gain_permille/1000`（缺失时回退常量 25）；晋升成功时 `noGainRounds=0`；非 PROVEN 分支持久化错误原样返回。
  - `RecordSearchOutcomeWithMetric`：新增带结果指标或失败原因的节点视为新证据，重置 `noGainRounds`。
- `backend/internal/meta/policy/meta_policy.go`
  - `DefaultMetaPolicy().Selection` 删除无读者的 `attempt_limit`、`novelty_floor_permille` 及其边界。
  - 新增 `MetaPolicy.PruneUnknownKeys()`：旧库持久化策略加载时剔除无边界字段，避免历史 JSON 让 `Validate()`/规划器直接失败。
- `backend/internal/meta/policy/m18_a_group_test.go`：`TestM18AS01DefaultsWithinBounds` 的「每组恰 3 字段」改为「每组至少 1 字段」（保留边界一致性守卫，移除与参数清单耦合的硬编码）。
- `backend/internal/migration/baseline.sql`：`rsi_meta_states` CREATE TABLE 增加 `vetoed_policies_json text NOT NULL DEFAULT ''`、`no_gain_rounds integer NOT NULL DEFAULT 0`。
- `backend/internal/migration/baseline.go`：新增 `ensureRSIMetaStateColumns`，在全新库与既有库两条 `ApplyBaseline` 路径都调用（幂等 `HasColumn` 检查 + ALTER）。
- `backend/internal/migration/baseline_test.go`：新增 `TestEnsureRSIMetaStateColumns`（旧表结构升级 + 幂等）。
- `backend/cmd/server/rsi_models.go`、`rsi_status.go`：`RSIStatusResponse` 新增 `Meta *RSIMetaSnapshot`，`Status()` 在既有锁内读取 `o.metaController.Snapshot()`，使 `/api/rsi/status`（Web/Flutter 状态服务真实轮询）承载自指审计状态。
- `backend/cmd/server/rsi_evolution_scheduler.go`：自主探索 tick 在 `Created>0 || Skipped>0` 时逐条打印被跳过主题与原因（补上仅打印数量的缺口）。
- 新增 `backend/cmd/server/rsi_meta_veto_persistence_test.go`：
  - `TestRSIMetaStagnationDerivedFromPlateauLimit`（纯函数边界）。
  - `TestRSIMetaMinGainPermilleGatesPromotion`（3% 增益被 5% 阈值拒绝、10% 增益晋升）。
  - `TestRSIMetaStagnationBlocksPromotion`（停滞期 PROVEN 被降级为 NO_SIGNIFICANT_GAIN 且不落地）。
  - `TestRSIMetaVetoHistorySurvivesRestart`（同一 DB 重建控制器后否决仍在，且被否决策略不得再次晋升）。

### 1.4 登记而未删除的写路径

- `RSIMetaController.PlanNextSearch` / `RSIMetaSnapshot.LastPlan`：生产无调用者（仅 `rsi_p05_p06_integration_test.go` 读取）。本次未强行接线，原因是自动刷新在轨迹深度超限等情况下会让维护路径失败；已明确登记，供 R11-14 后续或主线决定接线路径。
- 自主研究主题的「跳过原因」目前仅进入调度日志（本次新增）与内存 `RSIAutonomousResearchPlan.Decisions`，未落入用户可见界面；campaign 级失败/停止原因已经 `/api/rsi/campaigns` → 移动端进化页 `lastError` 展示。

## 2. 真实用户入口

- 普通聊天打开真实页面：用户要求打开页面 → Agent 调用 `uiagent.navigate`（route 来自 `/api/rsi/self-control/inspect` 同批能力发现面发现的 `route`/`routeKey`）→ `SSEUIHostNotifier.NavigateOriginatingUI` → 来源设备 Web `ExtensionPageHost.vue`（`/extension/page/:pageId?extensionId=`）或 Flutter `extensionPage` → 真实扩展页会话；目标端回执为准，跨设备/离线不报成功。
- 设置/工具/审批：Web/Flutter 设置与 RSI 面板 → `/api/rsi/self-control/*`、`/approvals*`、`/pre-authorizations*` → 既有 CAS/消费者校验/审批链（未改）。
- Meta 自指审计：`/api/rsi/status` 响应新增 `meta`（active/baseline 策略、traceNodes、lastPlan/lastAdjudication、vetoedPolicies、rollbacksCount、noGainRounds、revision）；Web/Flutter 状态服务轮询该接口。`/api/rsi/meta` 保留为同名快照 operator 入口。
- 渠道投递：认证用户/扩展 → `/api/delivery/submit`（白名单+8KB+幂等+30/min+审计），未开放任意未授权渠道。

## 3. 测试（命令、退出码、结果）

| 命令 | 结果 |
|---|---|
| `cd backend && GOTOOLCHAIN=local go build ./...` | exit 0（多轮，含最终复跑） |
| `cd backend && go test ./cmd/server -count=1` | `ok github.com/u-ai/backend/cmd/server 128.397s`（最终全量） |
| `go test ./cmd/server -run 'RSI\|Control\|Meta\|SelfControl'` | ok（多轮，含新增用例） |
| `go test ./internal/meta/... ./internal/migration/... ./internal/extension/kernel/extension_page_host/... -count=1` | 全 ok（accept/measure/policy/release、migration、page_host） |
| `go vet ./cmd/server ./internal/meta/... ./internal/migration/... ./internal/extension/kernel/extension_page_host/...` | exit 0 |
| `flutter test test/app/route_coverage_test.dart` | 2/2 通过 |
| 前端 vitest `settingsNavigation.test.ts`、`sectionNavigation.test.ts` | 11/11 通过 |
| `./AmitiaData/node/bin/node node_modules/vue-tsc/bin/vue-tsc.js --noEmit`（front） | exit 0 |
| `flutter analyze lib/core/settings lib/features/settings` | 74 条 info（均为既有 lint），无 error |

新增用例单独运行：`go test ./cmd/server -run 'TestRSIMeta' -count=1` → ok。

## 4. 模拟边界

- 新增持久化用真实 SQLite（`openTestRSIDB` 临时库）验证重启加载与旧库 ALTER；未使用内存 Mock 代替落盘。
- `uiagent.navigate` 的真实回执链路（SSE 宿主、Electron/Flutter 客户端）未做整机点击验证；本轮证据为源码接线 + 既有 `mesh_owned_navigation_test.go`/导航测试与路由覆盖测试。
- 未启动 Core、未连接真机、未触碰运行中服务与 AmitiaData。

## 5. 残余与风险（不隐瞒）

1. `PlanNextSearch`/`LastPlan` 生产无调用者（已登记，见 §1.4）；`/api/rsi/meta` 无客户端消费者，仅 operator 入口。
2. 自主研究跳过原因仅调度日志可见，未进用户界面；如需端上可见需新增持久化/展示面，超出本卡安全边界。
3. `noGainRounds` 在「无候选提案」等路径每 tick 落盘一次；`persistLocked` 不递增 revision，单行 SQLite upsert，量可控但非零写入。
4. 删除 `attempt_limit`/`novelty_floor_permille` 后，旧库持久化策略由 `PruneUnknownKeys` 兜底；若旧策略整组字段被清空导致 `Validate` 失败，当前实现会继续沿用默认策略（未额外告警），建议后续在加载处补一条迁移日志。
5. 设备能力仍只有只读 `view`（旧 G2 残余），未新增设备控制动作；是否属于本卡范围由主线裁定。
6. 工作树存在多伙伴并行改动（`rsi_evolution_scheduler.go`、`rsi_models.go`、`rsi_status.go` 等），上述结论取自本卡完成时点；最终全量回归需待全部伙伴收口后复跑。

## 6. §8 工作卡

```text
工作卡：R11-13 / R11-14
状态：已接入待验证
旧卡或需求：R09-01/B26/B37～44；R06-01～04；G00-01；旧台账 R09-01、R06-01～04、B 域总表 G1
实际修改与删除：
  - R11-13：host.go PageNavigationItem 增 RouteKey 并填充；rsi_capability_catalog.go 增 RouteKey/Route/rsiPageRoute/rsiPageOpenAction，open 指向 builtin.uiagent.navigate（有效可执行、无效带原因）；删除「只读目录」占位文案；discover 用例反向更新
  - R11-14：rsi_meta.go 否决映射与 noGainRounds 持久化、min_gain_permille/plateau_limit 接线、RecordSearchOutcome 重置证据计数、持久化错误原样上抛；meta_policy.go 删除 attempt_limit/novelty_floor_permille、新增 PruneUnknownKeys；baseline.sql/baseline.go/baseline_test.go 增列与幂等迁移；rsi_models.go/rsi_status.go 状态响应携带 meta 快照；scheduler 打印自主跳过原因；新增 rsi_meta_veto_persistence_test.go
真实用户入口：普通聊天→uiagent.navigate→来源设备真实扩展页（回执为准）；设置/审批/Web+Flutter 既有 API；/api/rsi/status.meta；/api/delivery/submit（白名单/8KB/幂等/30min/审计）
测试：go build ./... exit 0；go test ./cmd/server -count=1 ok 128.397s；内部 meta/migration/page_host 全 ok；vet exit 0；flutter route_coverage 2/2；前端导航 11/11；vue-tsc exit 0；flutter analyze 无 error
模拟边界：未做真机/真浏览器整机点击；持久化用真实 SQLite；未启动 Core
残余与风险：见 §5（PlanNextSearch/LastPlan 登记、跳过原因仅日志、noGainRounds 写入频率、旧策略剪除兜底、设备只读 view、并行在途）
累计正式验收：0/46（0.00%，不自计入口径 N）
```
