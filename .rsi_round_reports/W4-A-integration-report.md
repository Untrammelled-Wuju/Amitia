# W4-A 报告：S01-06 插件来源主动任务真实发送角色收口 / R11-05 进化历史 UI 接线

- 子代理：A（Wave4 集成）
- 基线提交：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`
- 施工日期：2026-12-13
- 权威依据：《Amitia_Harness_RSI_继续开发与主动任务收敛文档_20261213》§0 裁定、S01-06（427-441 行）、R11-05（491-501 行）、§8（746-764 行）；`.rsi_round_reports/W3-C-s01-06-report.md` §5.1、W3-A R11-05 工作卡残余 1。
- 工具链：Go `/usr/local/go/bin/go` + `GOTOOLCHAIN=local`（backend/ 内）；Node `./AmitiaData/node/bin/node`；Flutter `/usr/local/share/flutter/bin` + PATH 前置 `$HOME/.cargo/bin`；未用系统 Node/3000 端口；未改构建产物与运行中服务；无 git 写操作。
- 边界：任务 2 未改任何后端文件（`rsi_orchestrator.go`/`rsi_routes.go` 等），后端已有 `GET /api/rsi/history`、`POST /api/rsi/rollback`、`Status.rollbackStates`，无需补撤销 API。

## 0. 一句话结论

两项收口均落地并定向验证通过：S01-06 的 BLOCKED 已解除——`deliver` 对 `kind=proactive_task` 且既有来源标记 `Source=="plugin"` 的任务把候选 `item.CharacterID` 作为 `RoleID` 传入 `SendScheduledMessage`，复用既有非默认发送路径（checkpoint 幂等、owner/revision 校验、绑定校验），默认角色保底与 S01-01/02 契约不变；R11-05 的历史列表与撤销入口已在 Web `RsiControlPanel.vue` 与 Flutter `rsi_evolution_page.dart` 同构接出，未新建路由/服务。

## 1. 任务 1：S01-06 BLOCKED 收口

### 1.1 来源语义核实（未新增字段）

- `reminder.Reminder.Source` 为既有字段，取值仅三处：`internal/reminder/handler.go` → `"manual"`（Web/API 手工创建）、`cmd/server/reminder_runtime.go` 聊天工具 → `"chat"`、`internal/extension/kernel/reminder_host_routes.go` → `"plugin"`（扩展 Host API）。`archive.go` 另有不变量 `(task.Source == "plugin") == (task.Origin.PluginID != "")`，因此 `Source=="plugin"` 即「来源为插件/扩展」的明确标记，无需新增 `senderRoleId` 之类重复字段。
- `CharacterID` 是任务创建时插件经 `host.proactive_task.create.characterId` 提交的候选角色；`authorize` 早已用它构造授权 scope 并写入 `Binding`，但 Wave1 的 `deliver` 构造 `business.Request` 时删除了 `RoleID`，导致 `SendScheduledMessage` 走 `defaultSender=true` 分支并被 `selectDefaultScheduledRole` 强制改为唯一默认角色。

### 1.2 实际修改

- `backend/cmd/server/reminder_runtime.go` `deliver`：在解出 `binding` 后按既有字段计算

  `roleID := ""`；当 `item.Kind == reminder.ProactiveTask && item.Source == "plugin"` 时 `roleID = strings.TrimSpace(item.CharacterID)`，并传入 `business.Request{... RoleID: roleID ...}`。

  效果：插件来源主动任务使用候选角色进入既有非默认路径（`findScheduledCheckpoint` 之外的 `port.Resource(...,"checkpoint",...)` 幂等账本、`validateScheduledOwner` 全字段 owner 校验、`ValidateRoleRevision`、模型按该角色生成并保存消息）。插件未指定角色（`CharacterID` 为空）时 `roleID=""`，仍走默认角色解析；非插件来源、非主动任务（含用户提醒）行为逐字不变。
- `backend/cmd/server/reminder_runtime_integration_test.go`：新增 `TestReminderRuntimeProactivePluginTaskUsesCandidateRoleAsSender`。用例用 `Reminders.Create(..., "plugin")` 真实创建 `kind=proactive_task`、`characterId=two`（非默认角色，默认角色为 `one`）的任务，经 `TriggerNow` + 真实 Schedule executor 执行 `deliver`，断言 OwnershipStore 中 `message` 的 `characterId=="two"` 且默认角色 `one` 零消息（防止静默回退默认）。

### 1.3 不破坏既有契约的证据

- `TestReminderRuntimeSendsAsTrustedDefaultRoleNotInSource`（S01-02：用户提醒即便填写非默认 `characterId=two` 也强制默认角色）保持通过，因其 `Kind=user_reminder`，新分支不生效。
- `TestReminderRuntimeFreezesSenderPerTriggerAndSwitchesDefaultForNext`（同触发重放复用、默认切换后新触发跟随新默认）通过：其任务同为 user_reminder，走原默认路径。
- `TestReminderRuntimeFailsExplicitlyWhenDefaultRoleMissingOrAmbiguous` 通过：默认解析失败仍显式报错且不调用模型。

## 2. 任务 2：R11-05 历史 UI 接线

### 2.1 Web（`front/src/views/kernel/`）

- `rsi-api.ts`：新增 `RSIRollbackState`、`RSIHistoryRecord` 类型与 `fetchRSIHistory({kind, goalId?, targetId?, refId?, limit?, offset?})`（`GET /api/rsi/history`）；`RSIStatusResponse` 增加 `rollbackStates?: RSIRollbackState[]`；既有 `rollbackRSIChampion` 载荷补充可选 `expectedRevision`（对应后端 CAS）。
- `RsiControlPanel.vue`：在试验历史轨迹之后新增「进化历史」面板。条目列：周期/记录 `refId`、类型、目标（targetId/goalId）、Champion 版本、状态（由 payload 推导：promoted/error/suppressed/changed）、撤销状态（按 `status.rollbackStates` 聚合：可撤销·N 快照 / 绑定已修改 / 无可撤销快照）、记录时间、操作；支持五种 kind（cycle/reflection/selfControl/capability/toolRanking）切换与上一页/下一页分页。面板底部提供独立撤销入口：选择可撤销目标 + 原因输入 + 「撤销该目标」，以 `expectedRevision=status.championRevision` 调 `POST /api/rsi/rollback`；行内亦对可撤销目标显示「撤销」。读取失败/写入失败原文进既有「原始错误信息」alert 或面板内 alert，不改写。

### 2.2 Flutter（`mobile_app/lib/`）

- `core/settings/rsi_status_models.dart`：新增 `RsiRollbackState`、`RsiHistoryRecord`（含 `statusLabel` 由 payload 推导）、`RsiHistoryPage`；`RsiStatusSnapshot` 解析既有 `rollbackStates`。
- `core/settings/rsi_status_service.dart`：新增可选能力接口 `RsiHistoryService`（`fetchHistory` / `rollbackTarget`），由既有 `HttpRsiStatusService` 实现，复用既有 `BackendServiceApi`，未新建服务或路由；不实现该接口的 Fake 会收到明确 `StateError`，由页面原样展示。
- `core/settings/rsi_status_controller.dart`：新增 `loadHistory(kind, limit, offset)` 与 `rollbackTarget(targetId, {reason, expectedRevision})`，成功/失败均刷新状态，错误原样返回。
- `features/settings/presentation/pages/rsi_evolution_page.dart`：在「手动反思」之后同页追加「进化历史」（类型下拉、总数、分页、条目卡含周期/类型/目标/Champion/状态/撤销状态/记录时间，可撤销条目带撤销按钮）与「可撤销目标」（按 `snapshot.rollbackStates.available` 列出，带撤销按钮）。两个新段位置经调整，保证既有测试依赖的段落与按钮布局位置不变。
- 新增 `test/features/settings/rsi_evolution_history_test.dart`：Fake 同时实现 `RsiStatusService`+`RsiHistoryService`，验证历史条目渲染（refId、状态、rollback 状态）与点击撤销后 `rollbackTarget(targetId:'core.strategy', expectedRevision:7)` 被真实调用。

## 3. 真实用户入口

- 任务 1：插件事件 → `evaluate` 选出候选角色 → `host.proactive_task.create(characterId=候选)` → Reminder/Schedule 到期 → `deliver` 以候选角色 `RoleID` 调 `SendScheduledMessage` → 会话/消息/checkpoint 均以候选角色归属；停用/卸载仍由宿主撤销未开始候选。
- 任务 2 Web：RSI 控制台 → 进化历史面板选类型/翻页 → 行内或底部「撤销」→ `POST /api/rsi/rollback`（CAS expectedRevision + 绑定校验）→ 刷新后 `rollbackStates`/历史同步更新。
- 任务 2 移动端：设置 → 进化中心 → 进化历史/可撤销目标 → 「撤销」→ 同一 `/api/rsi/rollback`。

## 4. 测试与验证证据（本机实跑）

- `go build ./...`：exit 0。
- `go test ./cmd/server -count=1`：ok 129.486s（全量绿）。
- `go test ./internal/reminder/... ./internal/devicemesh/... ./cmd/server -run 'Reminder|Schedule|Proactive|Default' -count=1`：全部 ok（reminder 5.045s、business 5.573s、cmd/server 13.438s 等）。
- 新增单测单独运行：`TestReminderRuntimeProactivePluginTaskUsesCandidateRoleAsSender` PASS（0.73s）。
- `vue-tsc --noEmit`：exit 0。
- 前端相关单测：`vitest run src/__tests__/rsi-api-error.test.ts src/__tests__/rsi-task-model.test.ts` → 2 files / 15 tests passed。
- `flutter analyze lib/core/settings lib/features/settings/presentation/pages/rsi_evolution_page.dart`：0 error / 0 warning（17 条为相邻文件既有 info，与本次改动无关）。
- `flutter test test/features/settings/rsi_evolution_page_test.dart test/features/settings/rsi_evolution_history_test.dart test/features/chat/rsi_task_tray_test.dart`：All tests passed（10）。
- 干净边界：未新建第二套路由/服务；未改 `rsi_orchestrator.go`/`rsi_routes.go`；未改构建产物；未动运行中服务；无 git pull/commit/push。

## 5. 模拟边界与残余风险（不隐瞒）

1. 任务 1 中候选角色在创建后被禁用/删除时，非默认路径会在连续性/角色校验处显式失败（不再静默改用默认角色），符合「插件显式指定即权威」语义；若产品希望此时回退默认需在 S01-06 复盘中另行裁定。
2. 任务 1 仅覆盖 `Source=="plugin"` 的主动任务；经聊天工具（`source="chat"`）创建的主动任务仍走默认发送者保底（维持 Wave1/S01-02 口径），未一并改动。
3. 任务 2 Web 未新增组件级单测（面板交互依赖后端与 Element Plus 运行环境），以 `vue-tsc` + 既有 rsi-api 单测覆盖；移动端已补 widget 测试。
4. `GET /api/rsi/history` 在持久化未启用时返回 `rsi: evolution history unavailable`；UI 已按原样文案展示，不虚构空数据。
5. Web 撤销携带的 `expectedRevision` 取 `status.championRevision`（当前全局 champion 修订），若状态拉取到点击之间存在并发晋升会被后端 CAS 拒绝并原样回传错误，不会覆盖后续修改。
6. 移动端旧 Fake（未实现 `RsiHistoryService`）下历史区显示「当前 RSI 服务不支持进化历史查询」原文；真实 `HttpRsiStatusService` 已实现，不影响生产路径。

## 6. 累计正式验收

本子代理不代为计数。S01-06 的「多角色模式真实发送者」BLOCKED 已具备解除证据（非默认插件候选角色真实发送 + 幂等/owner 校验复用 + 回归用例），是否将 S01-06 由「已接入待验证」改判「已验收」由主线按台账复核；R11-05 的「UI 接线」残余已闭合，是否入账同样由主线按 §8 复核。
