# W1-B 施工报告：T01-01 ～ T01-06（系统时间统一与时间锚点退役）

- 子代理：B（并行）
- 基线提交：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`
- 施工日期：2026-12-13
- 权威依据：《Amitia_Harness_RSI_继续开发与主动任务收敛文档_20261213》§0、§2、T01 六卡、§8
- 工具链：Go `/usr/local/go/bin/go` + `GOTOOLCHAIN=local`（backend/ 内）；Node `./AmitiaData/node/bin/node`；Flutter `/usr/local/share/flutter/bin/flutter`（PATH 前置 `$HOME/.cargo/bin`）
- 工作树说明：并行伙伴 A（聊天导入退役/baseline）、C（reminder 时区与通知策略）在同一工作树施工，本文只登记本人改动与其接口面。

## 0. 一句话结论

TemporalService 已切换为“唯一系统时间来源 = Core 操作系统本地时钟（`time.Local`）+ 同一快照派生民用时间”，锚点/事件/候选发布器/Scheduler/设备与角色时区覆盖全链路删除，前端与移动端时间来源入口退役，psyche/lifestyle 改用 Core 传入时间戳内嵌偏移计算本地时段。代码级改造完成且本机测试通过；**历史锚点数据迁移与旧库表清理未执行（未授权、无生产库访问），T01-06 记 BLOCKED**。

## 1. 逐卡结果

### T01-01 确定全系统唯一系统时间来源

状态：已接入待验证

实际修改与删除：

- `backend/internal/temporal/service.go`：`resolveSnapshot` 删除空间/角色 Profile 时区、`TimezoneFollowDevice/Fixed/FollowUser`、设备会话时区、`Source/Confidence/PendingTimezone` 等时间来源分支；改为一次 `s.clock.Now()` 快照后对 `time.Local` 生成 UserTime 与 CharacterTime；`Signals` 仅保留 `QuietHours`；`Policy.AllowProactive` 改由系统本地安静时段决定。
- `backend/internal/temporal/model.go`：`Profile` 删除 `TimezoneMode/Timezone/AutoDetectTimezone/TravelMode/Source/Confidence/PendingTimezone/AwarenessLevel/AnniversaryAwareness`；`Snapshot` 删除 `SalientAnchors`；`TemporalSignals` 收敛为 `{quietHours}`；删除 `Anchor/AnchorOccurrence/Event/AnchorQuery/NarrativeClock*` 等类型。
- `backend/internal/temporal/context.go`：删除（设备上报时区上下文不再是时间来源）。
- `backend/internal/interaction/context_loader_temporal.go`、`internal/interaction/owned_runtime.go`：移除 `DeviceTimezone`/`ContextWithDeviceTimezone` 注入（最小适配，见 §4 越界登记）。
- `backend/internal/system/tool_route_service.go`：系统时间路由结果改为 `source=temporal-runtime`、`timezoneConfirmed=true`、`timezone=<系统本地>`，不再读取已删除的 `UserTimezoneConfirmed`。
- `backend/cmd/server/mesh_owned_runtime_context.go`：删除设备时区上下文写入（最小适配）。
- `backend/internal/agent/tool/system_time.go`：无需改结构，消费同一 Snapshot。

真实用户入口：设置「时间与地区」页只读展示系统本地时间/时区/时段/UTC（`front/src/views/settings/TemporalSettingsView.vue`）；Agent 工具 `get_current_time`、系统工具路由 `system_time`、普通聊天时间上下文加载器均取同一 Snapshot。

测试：`go test ./internal/temporal/... -run 'Temporal|Anchor|Scheduler'` 与 `./cmd/server` 同过滤 → `ok`（temporal 6.922s、cmd/server 12.209s，退出码 0）。新增用例：系统本地时区唯一源、同次快照一致性、FakeClock 跨午夜、安静时段跨午夜、DST（America/New_York 墙钟与偏移）、无效 Profile 拒绝、`SystemLocationName` 可用。

模拟边界：跨午夜/DST/快照一致性使用 `FakeClock` 与显式 `civilSnapshot`；生产装配仍只有 `SystemClock`（`services.go` 装配行未改）。

残余与风险：`DeviceTimezone` 字段仍在 chat/devicemesh DTO 中透传但已无任何时间消费者（可后续清字段）；未做真机与云端 Core 时区实测。

### T01-02 退役系统及角色级独立时间来源设置

状态：已接入待验证

实际修改与删除：

- 前端：`front/src/api/temporal/index.ts` 删除 anchors CRUD/confirm、timezone-suggestion 三接口、character profile 两接口；`types.ts` 删除 `TemporalAnchor/AnchorOccurrence/TemporalTimezoneMode` 及 Profile 时区字段、`signals.timezoneDiffers/dayChanged`、diagnostics 锚点指标。
- `front/src/views/settings/TemporalSettingsView.vue` 重写：删除时区模式/IANA 选择/自动检测/设备时区建议 alert/纪念日感知/锚点 Tab，保留系统时间只读展示与仍有业务价值的非时钟策略（时间感知开关、语言地区、每周起始日、半球、节日地区、安静时段、节日/时段/记忆共振/共享日期提及）。
- `front/src/views/ai-character-settings/components/TemporalAwarenessSection.vue` 删除，并从 `AiCharacterSettingsView.vue` 摘除引用；`RelationshipTimeSection.vue` 核查后确认不含生日/时间配置，未改动（普通对话间隔能力保留）。
- 移动端：`mobile_app/lib/core/services/temporal_service.dart` 删除 anchors/confirm、timezone suggestion、character profile 方法；`temporal_settings_page.dart` 重写为系统时间说明 + 非时钟策略表单，无 `Divider(`，导航与路由保留。
- 后端：`/temporal/profile` 仅保留空间级非时钟偏好 GET/PUT；`/temporal/characters/:id/profile`、`/temporal/timezone-suggestion*` 路由与 handler 删除；角色级时间 Profile 读写删除。

真实用户入口：Web `/settings/temporal`、移动 `/settings/temporal` 仍可打开，但只能看系统时间与改非时钟策略；角色详情页不再有时间感知/生日锚点区。

测试：前端 `vue-tsc --noEmit` 退出码 0；`flutter analyze lib` 0 error（921 条均为既有 info）；`flutter test test/features/settings/settings_divider_test.dart` 5 passed。定向 `vitest run relationshipTimeOwner.test.ts settingsNavigation.test.ts`：relationshipTimeOwner 与多数断言通过；`settingsNavigation` 有 1 条失败（导航链接 25 vs 期望 24），经核对为伙伴 A 正在进行的聊天导入导航删除导致的在途不一致（本人未改导航/侧栏），详见 §5。

模拟边界：页面/API/schema 审计为静态与 typecheck；未连接真实 Core 做端到端保存回读。

残余与风险：`baseline.sql` 仍创建旧列/旧表（归伙伴 A，建议见 §3）；移动端 `DeviceTimezone` 相关原生桥缓存文件未在本轮范围内清理（已无时间消费者）。

### T01-03 聊天、记忆、时间事件及全部扩展统一读取系统时间

状态：已接入待验证

实际修改与删除：

- 记忆时间语义：`internal/temporal/memory_time_resolver.go` 全文件删除——该相对时间解析器经全仓 grep 确认零调用者/零读者（死码）。
- 扩展：`plugins-code/psyche/src/runtime/index.mjs`、`plugins-code/lifestyle/src/runtime/index.mjs` 新增 `coreClock(value)`，从 Core 传入的 RFC3339 时间串提取 UTC 偏移并换算 Core 本地年/月/日/时/分/星期；psyche 的 `advance` 由 `new Date(at).getUTCHours()` 改为 `coreClock(at).hour`；lifestyle 的 `context` 入口保留原始时间串（不再提前 `new Date()` 丢失偏移），`dateKey/realtimeContext/calculateEnergy` 改用 Core 偏移，休息/日程/精力判定按 Core 本地时段。
- 聊天、反思、持续事项、RSI、系统/Agent 时间工具经核查复用 `ResolveSnapshot` 或各自注入的 `SystemClock`，无 Profile/设备时区分支可删。

全扩展时间调用盘点（排除 node_modules/.build/dist）：

| 扩展/目录 | 时间调用 | 分类证据 | 本轮动作 |
|---|---|---|---|
| psyche/src/runtime | `toLocaleString`（展示）、`new Date(at).getUTCHours()` | 感知时段 | 改为 coreClock |
| lifestyle/src/runtime | `Date.now()` 兜底、`getHours/getMinutes/getDay`、`atMinutes/localISO` | 感知时段 + 内部日程 wall-clock | 入口与感知点改 coreClock；内部 schedule wall-clock 保留 |
| emote/src | `new Date().toISOString()`、`Date.now()` 裁剪 | 持久化时间戳/保留期，非感知 | 不改 |
| channels/*/ui | 注入式 `now = Date.now` | 测试/客户端时序，非感知 | 不改 |
| dsh-compatible-host/src | `Date.now()` 未来性校验、Intl timeZone 校验、schedule tz | 任务显式时区/调度，合法 | 不改 |
| qa-desktop-pet-plugin | 无 | — | 不改 |

真实用户入口：任意端同一次聊天的 `temporal` 上下文来自同一 Snapshot；插件经宿主 Context Provider 拿到 `at`（RFC3339Nano，含 Core 偏移），本地时段按 Core 偏移计算。

测试：`TZ=America/New_York` 进程下，Core 传入 `2026-07-18T23:30:00+08:00`：lifestyle `realtime.context` 命中「休息时段」（若按进程本地 11:30 会漏判）；psyche 夜间疲劳增量 0.355 > 白天 0.34，证明 `getUTCHours` 误判已修正。psyche `node --test` 3 pass，lifestyle `test-runtime` ok。

模拟边界：差异校验用 stub host 与指定 `TZ` 子进程，非真实宿主；真实插件宿主接线未在本机跑通（需完整 Core 运行环境）。

残余与风险：lifestyle 内部日程 timeline 仍用进程本地 Date 构造 wall-clock 条目（配置字符串语义），极端跨时区部署下日程边界可能整体平移；已登记，建议后续以 civil-time 抽象重构（见 §6 风险）。

### T01-04 主动任务默认时区读取系统时区

状态：已接入待验证（TemporalService 侧完成；reminder 侧由伙伴 C 实施）

实际修改：`backend/internal/temporal/clock.go` 新增 `SystemLocation() *time.Location`（返回 `time.Local`）与 `SystemLocationName() string`（TZ 环境变量 → `time.Local` 名称 → `/etc/localtime`、`/var/db/timezone/localtime` 符号链接解析 zoneinfo 名），作为主动任务默认时区的统一契约。`resolveSnapshot` 同步使用 `time.Local`。

契约对齐证据：伙伴 C 已将 `internal/reminder/service.go` 创建路径的默认时区改为 `systemTimezoneName()`（工作树可见），与本人提供的系统位置契约一致；未改 reminder 目录。

测试：`TestSystemLocationNameIsAvailable` 断言名称非空且 `SystemLocation()==time.Local`；temporal + cmd/server 过滤测试通过。

残余与风险：`time.Local.String()` 在 TZ 未设置时可能为 `"Local"` 而非 IANA 名；`SystemLocationName` 已做符号链接兜底，但未在 Linux 云 Core 上实测。历史任务执行锚点未重排（未触碰 reminder 调度）。

### T01-05 既有通知策略按系统时间判断

状态：已接入待验证

实际修改：安静时段继续以 `Profile.QuietHoursJSON` 为唯一配置，`inQuietHours(local, raw)` 的 `local` 现为系统本地时间（`userCivil.LocalTime`），跨午夜逻辑保留；`snapshot.Policy.AllowProactive = Enabled && !QuietHours`。主动任务内重复 Quiet 字段与硬编码默认的移除属 reminder 目录，由伙伴 C 处理，本人未改。

测试：`TestQuietHoursWrapAcrossMidnight`（23:30/03:00 true，07:00/12:00/22:59 false）、`TestQuietHoursGateUsesSystemLocalTime`（00:00–23:59 全时段命中时 `AllowProactive=false`）。

残余与风险：安静时段与提醒触发跨午夜的端到端行为依赖 C 的 `reminder_runtime`，本机以 temporal 层测试覆盖判断逻辑，未做真实提醒投递验证。

### T01-06 独立时间锚点系统全链路退役

状态：BLOCKED（代码级退役完成；历史数据迁移与旧库清理未授权，见下）

实际修改与删除：

- 后端删除：`scheduler.go`（ProcessDueAnchors/RecomputeAnchorOccurrences/CandidatePublisher/SetCandidatePublisher/Scheduler/day_changed）、`recurrence.go`、`context.go`、`memory_time_resolver.go`、`scheduler_test.go`；`model.go` 删除 Anchor/Event/AnchorOccurrence/AnchorQuery/SalientAnchors；`repository.go` 删除全部 anchor/event 方法与 InitSchema 中的 AutoMigrate；`handler.go` 删除 anchors CRUD/confirm、events、recompute、timezone-suggestion handler；`router.go` 删除 `/temporal/anchors*`、`/temporal/events`、`/temporal/recompute`、`/temporal/timezone-suggestion*`、角色 profile 路由；`validation.go` 删除锚点与 RRULE 校验；`diagnostics.go` 删除锚点专用计数。
- `backend/cmd/server/main.go` 删除 `temporal.NewScheduler(...)` 启动与 `defer Stop()`（day_changed 全仓 grep 仅存在于已构建产物 `backend/dist/.../amitia-server`，无真实消费者，故 Scheduler 一并删除）。
- 前端删除锚点 API/类型/入口（T01-02 已列）；移动端删除锚点服务与页面锚点区。
- 关系时间与记忆时间线未误删：`relationship_time_*`、`calendar.go`（节日事件）、`RelationshipTimeSection.vue`、移动端关系时间状态页均保留。

真实用户入口（负向）：`/api/temporal/anchors*|events|recompute|timezone-suggestion*` 路由已不存在；Web/移动设置页无生日、纪念日、周年感知与锚点列表入口；`character_detail_page.dart` 经核查本就无生日锚点入口，仅保留关系时间状态。

测试：`grep -rn "Anchor\|anchor" internal/temporal` 仅剩 CalendarEvent（节日）；`grep day_changed` 源码 0 命中（构建产物除外）；temporal/cmd/server 过滤测试 ok。

BLOCKED 项与原因：文档要求“先清点现有锚点及引用，隔离备份并 dry-run，再按明确授权清理”；本代理无生产/运行库访问授权，且不得操作运行中服务与用户数据，故未执行任何事实迁移、表/列删除。旧库 `temporal_anchors`、`temporal_events` 的备份/dry-run/清理均列为 BLOCKED，不计正式验收。

数据迁移建议（供主线合并，未实施）：通过既有统一记忆写入服务按 space/character 归属迁移，保留原日期精度（`instant_at_utc`/`local_date`+`local_time`）、来源、敏感度与可信状态，复用现有去重键（如 `source+source_ref+local_date`）；`candidate`、过期与敏感记录不自动提升可信；迁移只写记忆，不建任务、不发消息；可读回并 dry-run 审计后才允许清理旧表。

## 2. baseline.sql 收口建议（文件归伙伴 A，本人未编辑）

`backend/internal/migration/baseline.sql` 第 2019 行 `temporal_profiles.anniversary_awareness`、第 2029 行 `CREATE TABLE IF NOT EXISTS temporal_anchors`、第 2064 行 `CREATE TABLE IF NOT EXISTS temporal_events` 及各自索引：新库不应再创建；`temporal_profiles` 的时区/模式/自动检测/旅行/来源/置信/待确认/感知级别/周年纪念等列建议同步移除（当前 Go 模型已不再映射）。`memory_temporal_metadata` 等仍有真实职责的表不动。旧库表清理须先备份、dry-run 并单独授权（当前 BLOCKED）。

全仓残留扫描的其余命中均非源码：`backend/dist|server`、`desktop/resources/core/*`、`runtime/out/*`、`mobile_app/.dart_tool/*` 为构建产物（按禁令未改）；`scripts/test/qa-data-management-recovery.py` 见 §5。

## 3. 越界最小改动登记（严格必要，否则编译失败）

以下文件不在任务给定可改清单，但删除设备时区时间源后必须同步，改动为纯删除/单行替换，无行为扩展：

- `backend/internal/interaction/context_loader_temporal.go`：去掉 SnapshotInput 的 DeviceTimezone 赋值。
- `backend/internal/interaction/owned_runtime.go`：去掉 `ContextWithDeviceTimezone` 注入与未用 import。
- `backend/cmd/server/mesh_owned_runtime_context.go`：去掉 ChatRuntime.DeviceTimezone 上下文写入。
- `backend/internal/system/tool_route_service.go`：系统时间结果改用新 Signals 契约（`timezoneConfirmed=true` + `timezone`）。

## 4. 验证命令与证据

| 命令 | 结果 |
|---|---|
| `cd backend && GOTOOLCHAIN=local /usr/local/go/bin/go test ./internal/temporal/... ./cmd/server -run 'Temporal\|Anchor\|Scheduler'` | `ok temporal 6.922s`、`ok cmd/server 12.209s`（退出码 0） |
| `go test ./internal/interaction/... ./internal/system/...` | 全 ok |
| `go build ./...`（backend） | 退出码 0 |
| `gofmt -w internal/temporal/*.go` | 完成，无差异残留 |
| 前端 `vue-tsc --noEmit` | 退出码 0 |
| 前端 `vitest run relationshipTimeOwner.test.ts settingsNavigation.test.ts` | relationshipTimeOwner 通过；settingsNavigation 1 条失败（25 vs 24，伙伴 A 在途导航不一致，非本人改动） |
| `flutter analyze lib` | 0 error（921 条既有 info） |
| `flutter test test/features/settings/settings_divider_test.dart` | 5 passed |
| `node --test plugins-code/psyche/scripts/runtime.test.mjs` | 3 pass / 0 fail |
| `node plugins-code/lifestyle/scripts/test-runtime.mjs` | `lifestyle-runtime=ok` |
| `TZ=America/New_York node /tmp/t01_plugin_tz.mjs lifestyle/psyche` | 均通过（Core +08 偏移 vs 进程纽约时区差分验证） |

模拟边界汇总：FakeClock 仅测试；生产仅 SystemClock。DST/跨午夜用例使用固定 `time.Location` 或直接构造本地时间；系统本地时区用例以 `time.Local` 为基准，未硬编码 Asia/Shanghai/UTC。

## 5. 其他观察（非本卡，交主线）

1. `scripts/test/qa-data-management-recovery.py` 仍调用 `/api/temporal/anchors` 并期望 400/404，路由退役后该断言会失败；该脚本不在本代理可改范围，请主线安排负向用例更新。
2. `front/src/__tests__/settingsNavigation.test.ts` 期望 24 个导航链接而当前渲染 25，和伙伴 A 的聊天导入导航删除在途状态不一致；请 A 收口。
3. 构建产物 `desktop/dist/renderer/assets/temporal-*.js`、`desktop/resources/core/*`、`backend/dist/linux-arm64/amitia-server` 仍含旧锚点 API 字样，属构建产物，按禁令未改，随下次构建自然更新。

## 6. 残余与风险

- T01-06 数据面完全未动：无迁移代码、无清理、无 dry-run；旧锚点若含真实生日/纪念日，当前仍只存在于旧库，统一记忆中尚无对应事实。这是本轮最大缺口。
- lifestyle 内部日程 timeline 仍以进程本地 Date 构造 wall-clock 条目；跨时区远程插件下日程边界可能不随 Core 偏移，建议单列后续重构。
- 设备时区 DTO 字段仍在传输链中，虽无时间消费者，属噪声契约。
- 本组未做真机/云端 Core/完整插件宿主 E2E；所有“已接入待验证”均基于本机单测与静态检查。

累计正式验收：0/46（0.00%）。本组六卡状态：T01-01～T01-05 已接入待验证，T01-06 BLOCKED（数据迁移未授权）；无一卡达到“已验收”，不虚计。
