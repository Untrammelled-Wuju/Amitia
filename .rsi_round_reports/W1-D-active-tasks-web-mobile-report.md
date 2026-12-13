# W1-D 主动任务前端合并（Web / Flutter）收敛报告

工作卡：A01-02、A01-03、A01-04、A01-05、F01-04、S01-02（UI 部分）
状态：已接入待验证（前端改造与定向测试完成；未与 C/B 的后端新契约联调）
旧卡或需求：定时提醒与主动消息前端合并为一个主动任务页面；触发规则与执行内容在表单内分离；删除消息频率表单与发送角色/会话选择；持续事项保持独立。

## 实际修改与删除

### Web

`front/src/views/tasks/ActiveTasksView.vue`
- 删除页面级 `kind` ref 与「定时提醒/主动消息」下拉及 `@change="loadTasks"`；`loadTasks` 固定 `GET /api/reminders` 不带参数（默认全部）。
- `ExtensionSlot` 上下文删除 `taskKind`，仅保留 `route: '/tasks'`。
- 删除 `useDeviceOwnedConversation`、`roles`、`loadingRoles`、`formCoreId` 及所属角色表单项；创建/编辑不再传 `characterId`、`conversationId`、`policy`。
- 表单新增局部「执行内容」（`form.kind`：提醒 `user_reminder` / 主动消息 `proactive_task`）；触发规则与执行内容分离：触发规则下拉含 不重复/每天/每周/每月/指定星期/自定义间隔/Cron，并按规则显示星期多选、间隔秒数、Cron 表达式；补齐时区、结束时间、最多执行次数、系统通知。
- 新增编辑弹窗（`PUT /api/reminders/:id`，带 `generation` 与既有 `enabled`）；新增删除（`DELETE /api/reminders/:id`，带 `generation`，ElMessageBox 确认）；操作入口统一为 执行历史/编辑/暂停恢复/立即执行/删除；列表增加轻量类型标识（定时提醒/主动消息 tag）。
- 保留 `sourceTarget`（本机/统筹中心）来源切换、`trigger-history` 按真实 `id/kind` 查询、错误原文回显。

`front/src/__tests__/activeTasksRole.test.ts`（重写为合并页面用例）
- 覆盖：默认一次加载两类且不按 kind 过滤；同一表单分别创建提醒/主动消息且 payload 不含 characterId/policy/conversationId/activeLevel/maxPerDay；编辑沿用真实 kind 并提交 PUT 与既有启用状态；删除走 DELETE 且只带 generation；加载失败与立即执行失败原样回显、暂停走统一 action 接口。

### Flutter

`mobile_app/lib/core/models/reminder.dart`
- 新增 `kind` 字段（fromJson/toJson，默认 `user_reminder`）；删除 `policy` 字段（频率策略旧契约）。

`mobile_app/lib/core/services/reminder_service.dart`
- `list/status/prospective/queueSummary/triggerHistory/clearBackpressure` 的 `kind` 改为可选；为空时不发送 `kind` 查询参数（默认全部），显式传入时仍透传。

`mobile_app/lib/features/reminders/presentation/pages/reminders_page.dart`
- 删除 `initialCharacterId` 构造参数与其对列表的默认过滤；删除 `_taskKind`、`_isProactiveTask`、`_setTaskKind` 与「定时任务/主动消息」分段控件；列表默认加载全部（保留「全部/待触发/已停用」非强制筛选）。
- 编辑器删除所属角色、来源会话选择及 `owned.refresh()`/核心校验分支；删除主动频率 0–100、每日上限、最小间隔、未回复降频、规则发送上限、每日调用上限、随机延迟、安静时段、ruleType 等 controller/默认值与 policy payload。
- 表单新增局部「执行内容」下拉；触发规则下拉标签改为「触发规则」，Cron 字段改为按 `repeatRule == 'cron'` 显示，与 interval/weekdays 条件一致；保留渠道目标、时区、结束时间、最多执行次数、系统通知、错误详情、启停/暂停恢复/立即触发/编辑/删除/历史。
- 列表增加类型徽标（提醒/主动消息）；调度面板与历史查询去掉 kind 参数；修复编辑器控制器在底部弹层退出动画期间被 dispose 的 use-after-dispose（控制器改由页面 State 持有并在页面 dispose 释放）。

`mobile_app/test/reminder_service_contract_test.dart`
- 更新为：默认 list/status/history 不携带 kind 且能解析两类记录；显式 kind 透传；create/update 按传入 kind 提交且不含角色/频率字段；保留损坏记录与空回执拒绝用例。

`mobile_app/test/reminders_page_contract_test.dart`（新增）
- 覆盖：默认同屏展示两类且无「定时任务」分段、无所属角色/来源会话；新建表单提交 `user_reminder` 且不带 characterId/policy/conversationId/频率字段；切换任务来源后重新加载且仍显示全部条目；加载异常原文回显且不渲染成空列表成功态。

### 持续事项隔离

`front/src/views/long-running/LongRunningView.vue` 检查后未修改：该页没有重复创建 reminder 的入口，仅以 `GET /api/reminders/status?kind=proactive_task` 读取「回复时机判断」统计；持续事项目标/长期执行/暂停恢复/进化事项均未合并、未改动。移动端 `/continuity`、`/continuity/:id` 路由与页面未改动。

## 真实用户入口

- Web：`/reminders`（`/tasks` 二级入口）→ ActiveTasksView → `GET /api/reminders`（全量）、`POST/PUT/DELETE /api/reminders[/:id]`、`POST /:id/action|trigger`、`GET /trigger-history?id&kind`。
- Flutter：`/reminders` → RemindersPage → ReminderService → 同一 `/api/reminders` 契约。
- 两端正向提交均为：局部 `kind`、title、content、channel、remindAt、timezone、repeatRule/recurrence、endAt、maxOccurrences、systemNotification、channelTargets、requestId、generation（更新/删除）；不再提交 `characterId`、`conversationId`、`policy` 及任何频率字段。

## 测试

前端（Node 固定 `./AmitiaData/node/bin/node`，vitest 2.1.9）
- `PATH="/Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin:$PATH" ./node_modules/.bin/vitest run src/__tests__/activeTasksRole.test.ts` → 退出码 0，5/5 通过。
- 相关回归：同命令追加 `activeTaskPluginMigration/builtinRouteMigration/coreModuleBoundary/roleManagementTarget/sectionNavigation/chatSidebarReadiness` → 退出码 0，7 文件 28/28 通过。
- `PATH=... ./node_modules/.bin/vue-tsc --noEmit` → 退出码 0。

Flutter（`/usr/local/share/flutter/bin`，PATH 前置 `$HOME/.cargo/bin`）
- `flutter test test/reminder_service_contract_test.dart test/reminders_page_contract_test.dart` → 退出码 0，9/9 通过（日志 `/tmp/fl_test_final.log`）。
- 相关回归：`test/app/app_routes_test.dart test/app/chat_navigation_test.dart test/core/ui_runtime/active_task_provider_migration_test.dart test/core/backend_transport/routed_backend_service_api_test.dart test/core/services/extension_routing_test.dart` → 退出码 0，63/63 通过（`/tmp/fl_test6.log`）。
- `flutter analyze` → 退出码 1，共 983 条均为既有 info/warning（warning 49，error 0）；本次改动文件 0 error，仅既有风格类 info（curly_braces/avoid_print/deprecated value 等）。

## 模拟边界

- Web 单测使用 `vi.mock("@/composables/useApi")` 与 element-plus（ElMessage/ElMessageBox）确定性替身；未运行真实后端 HTTP。
- Flutter service 契约测试用 `BackendServiceApi` 的 `_Api`/`_NoopApi` 替身；页面测试用 ReminderService/AttentionService 假实现与伪部署配置/协调状态。未连接真实 Core、未发送真实通知。
- 真实执行部分仅限本地测试运行器与静态分析；没有真实触发提醒、没有持久化数据变更。

## 残余与风险

1. 后端契约依赖：本代理按「不再传 CharacterID、删频率字段、kind 局部选择」提交；当前仓库后端仍在改造中（伙伴 C/B）。若前端先于后端上线，创建/更新会因缺少 CharacterID 或多余/缺失字段被拒；必须与 C/B 同步发布并做一次真实 API 联调。
2. A01-01 的后端 List 空 kind、status/queueSummary/prospective/triggerHistory 全量语义未由本代理验证，属伙伴范围。
3. F01-04 中插件/Agent 工具 schema、备份 DTO、诊断文案的旧字段清理不在本代理可改文件范围，需主线/对应代理复核；本代理已确保 Web/Flutter 客户端不再产生这些字段。
4. Web 首次引入 weekdays/interval/cron 编辑能力，跨端口径以 Flutter 既有 recurrence 语义为准；未做真实 DST/时区回归（文档要求的 recurrence/Cron/DST 既有后端测试归伙伴）。
5. 编辑器 TextEditingController 改为页面生命周期持有（修复退弹动画 use-after-dispose）；每次打开编辑器会保留控制器至页面销毁，属有界驻留。
6. 工作树含其他并行代理改动（后端/聊天导入等），本报告仅声明上述 6 个改动文件与 1 个新增测试文件；未执行任何 git 提交/拉取/推送。

累计正式验收：0/46（本子代理无独立验收；卡片状态为「已接入待验证」，待与 C/B 后端契约联调后由主线复核计入）。
