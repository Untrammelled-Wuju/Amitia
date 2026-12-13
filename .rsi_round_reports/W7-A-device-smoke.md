# W7-A 报告：F01-05 / E01-02 真机 smoke（debug 包）

工作卡：F01-05（主动任务两 kind 真机回归）、E01-02（最新源码同版本真机使用验收）
轮次：RSI Wave7，子代理 A
基线：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`（工作树含前序未提交改动，本轮未做任何 git 写操作）
设备：Redmi K70 至尊版 2407FRK8EC，ADB `JV9LT8JB8TVKNJ65`（USB）
时间：2026-12-13 21:37–21:58 (+0800)
状态：**部分实测 PASS + 关键链路 FAIL（UI 创建被运行时版本错位阻断）+ 尾段 BLOCKED（设备掉线）**

## 0. 一句话结论

APK 复用核对通过、安装通过、启动 READY/Core API 200 通过、创建表单无频率字段且两 kind 齐全；
但**在 UI 里创建主动任务一律失败**：`POST /api/reminders` 稳定返回 `400 {"code":400,"msg":"所属角色不能为空"}`。
根因是 APK 内嵌 runtime 由 HEAD 构建（含「所属角色必填」早退），而当前脏工作树已删除该校验、改由
默认角色解析接管，且移动端新建 payload 从不携带 `characterId`——即**真机 APK 的原生 runtime 与工作树后端不同源**。
设备随后被其它应用占用并掉线，编辑/立即执行/历史/无重复消息等项未能执行。

## 1. 构建产物复用核对（PASS）

| 项 | 值 | 与 E01-02 记录 |
|---|---|---|
| HEAD | 448c4abf52bb1be2aeeb660bc790a94a448f4d0e | 一致 |
| `git diff \| sha256` | 06afcfa17b1c1648caf047eb8d707e9fc1338b43e20d42ec668dddc5b7688adb | 一致 |
| APK | mobile_app/build/app/outputs/flutter-apk/app-debug.apk，306,883,535 B | — |
| APK SHA-256 | 6263503272c16f9539b41f06d9314e390b1266f0f7459d02dd94adf7b6561bda | 一致 |
| 内嵌 runtime sourceCommit | 448c4abf52bb1be2aeeb660bc790a94a448f4d0e | 与 HEAD 相等 |
| runtime zip SHA-256 | e05e044ba0c4bbffc0ba68a7f72cd15047a40756de5b82e9e67462511ddb8418 | 一致 |

结论：复用 W6-B 产物，未重新构建（hash 与源码指纹均匹配），符合任务书「复用需先核对」要求。

## 2. 安装 / 启动 READY（PASS）

- 安装前设备在线；已装 `com.amitia.amitia_app.debug`（versionName 26.2.0-beta.23，lastUpdateTime 2026-12-13 00:06:49，早于本轮构建）。
- **未发现 release 包 `com.amitia.amitia_app`**；本轮只对 debug 执行 `install -r`，未卸载任何应用、未动用户数据。
- `adb install -r` → `Success`；lastUpdateTime 变为 2026-12-13 21:37:37。
- 启动后 Core：`所有服务已就绪，开始监听 127.0.0.1:43869`；`snapshot: state=READY gen=1 activeProfile=local lastError=null:null`。
- `GET /api/reminders/status`（adb forward + 本地回环凭据）→ HTTP 200，`schedulerRunning=true`、`total=0`。

## 3. 真机回归最小集结果

| # | 项 | 结果 | 证据 |
|---|---|---|---|
| 1 | 进入 任务→主动任务→新建任务 表单 | **PASS** | UI dump：调度器运行中 / 总计 0 / 新建任务 |
| 2 | 两 kind 均在（提醒 / 主动消息） | **PASS** | 下拉展开 content-desc="提醒"、"主动消息" |
| 3 | 全表单无频率字段残留 | **PASS（限创建表单）** | 仅 执行时间/执行内容/触发规则/时区/结束时间/最多执行次数/系统通知；无 0–100、每日上限、最小间隔、降频、安静时段、发送上限 |
| 4 | UI 创建定时提醒（user_reminder） | **FAIL** | 5 次点击均 `POST /api/reminders` → 400「所属角色不能为空」，表单不关闭、列表仍为空 |
| 5 | UI 创建主动消息（proactive_task） | **BLOCKED** | 同 #4 根因（未单独重试，避免无谓失败） |
| 6 | 编辑触发规则（重复/时区/结束/次数）保存 | **未做** | 依赖 #4 成功创建的条目；设备掉线 |
| 7 | 暂停 → 恢复 | **未做** | 同上 |
| 8 | 立即执行 | **未做** | 同上 |
| 9 | 执行历史回读 | **未做** | 同上 |
| 10 | 连续两次立即执行无重复消息 | **未做** | 同上 |
| 11 | 发送者=默认角色（非来源角色） | **部分** | 直连 API 以默认角色 `新角色`(50ea7429…) 创建成功，binding.roleId=该角色；但未观测实际下发消息的发送者 |
| 12 | 系统通知 / SSE 事件 | **未做** | 设备掉线 |
| 13 | 重启 App 后状态一致 | **未做** | 设备掉线 |
| 14 | 后端 reminders 链路（绕过 UI） | **PASS** | 直连 API：缺 characterId→400；补默认角色→200 且 GET 回读命中 |

## 4. 关键缺陷/风险（原样证据见 logs/w7a-smoke-ui-and-api.txt）

### 4.1 UI 创建失败（新增发现，非历史登记项）

logcat 原文（多次）：
```
12-13 21:46:14.417 E/AmitiaRuntime(12500): stdout: [GIN] 2026/12/13 - 13:46:14 | 400 | 7.79ms | 127.0.0.1 | POST "/api/reminders"
12-13 21:46:38.624 E/AmitiaRuntime(12500): stdout: [GIN] 2026/12/13 - 13:46:38 | 400 | 1.18ms | 127.0.0.1 | POST "/api/reminders"
12-13 21:46:43.126 ... | 400 | 1.61ms | POST "/api/reminders"
12-13 21:46:53.746 ... | 400 | 1.6ms  | POST "/api/reminders"
12-13 21:49:09.146 ... | 400 | 6.66ms | POST "/api/reminders"
```

接口原文（adb forward + 本地凭据）：
```
POST /api/reminders  {} 
→ {"code":400,"data":null,"msg":"创建任务必须提供有效请求编号"}

POST /api/reminders  {"title":"w7a-probe","requestId":"w7a-probe-1","kind":"user_reminder","remindAt":"2026-12-13T22:00:00+08:00","timezone":"Asia/Shanghai"}
→ {"code":400,"data":null,"msg":"所属角色不能为空"}

POST /api/reminders  同上 + "characterId":"50ea7429-8a3e-4946-b7b7-0d40a2cbe5be"
→ {"code":200,...,"id":"reminder-b6f9dd7b-6e58-53ca-b09f-4153009240d6","kind":"user_reminder","state":"enabled","generation":1,...}
```

源码比对（只读）：
- `git show HEAD:backend/internal/reminder/service.go` 第 345 行：`errors.New("所属角色不能为空")`（HEAD 强制必填）。
- `git diff -- backend/internal/reminder/service.go` 显示工作树**删除了**该早退校验；当前源码改由 `devicemesh/business.AuthorizeScheduledMessage`（scheduled.go L108-114）在 `RoleID==""` 时 `resolveTrustedDefaultRole`。
- 移动端 `mobile_app/lib/features/reminders/presentation/pages/reminders_page.dart` 新建 payload（L1709-1741）**不含 characterId**。

判定：真机 APK 的 runtime=HEAD 后端，工作树后端的「默认角色解析」修复尚未进入该 APK 的原生 runtime。
因此在本机上无法用该 APK 完成 F01-05 的 UI 全链；需一个内嵌 runtime 与当前工作树同源的 APK（本机无 arm64 runtime 重建条件），
或在后端仍保留必填校验的前提下由 UI 显式携带默认角色 ID（属业务源码改动，本卡未做）。

### 4.2 环境中断（非缺陷）

掉线前设备被抖音/微信等反复切前台；21:53:49 系统把本 App（uid 10437）冻结（`setUidState allow=false`），Core 短时无响应。
21:58 前后 USB 设备消失，重启 adb server 与轮询均未回连。

## 5. 未做 / 阻塞清单

- 编辑触发规则、暂停/恢复、立即执行、历史回读、无重复消息断言、通知/SSE、重启一致性：**全部未做**（设备掉线；且 UI 创建已失败，缺少可操作条目）。
- proactive_task 的 UI 创建：**未单独执行**（与 user_reminder 同根因）。
- 默认角色发送的实际下发验证：**未做**（仅 API 层确认 binding 指向默认角色）。
- 数据副作用：直连 API 创建的 `w7a-probe3`（reminder-b6f9dd7b-6e58-53ca-b09f-4153009240d6，计划 2026-12-13 22:30）留在设备库中，设备掉线未能清理；如需可后续经 `DELETE /api/reminders/:id` 处理（本卡未执行任何删除）。

## 6. 约束遵守与证据索引

- 未执行任何 git 写操作；未改业务源码；未改 scripts/rsi 门禁；未覆盖仓库内 tracked/dist 产物。
- 未卸载应用、未动 release 安装与用户数据；仅对 debug 执行 `install -r`。
- 临时文件：/tmp/w7a_*.png、/tmp/.w7a_tok（本地凭据，权限 600，未入库、未外泄）。
- 证据文件：
  - `.rsi_round_reports/logs/w7a-smoke-device-install.txt`（设备/指纹/安装/READY）
  - `.rsi_round_reports/logs/w7a-smoke-ui-and-api.txt`（UI 转储 + API 返回原文 + 根因）
  - `.rsi_round_reports/logs/w7a-smoke-logcat-key-lines.txt`（logcat 关键行过滤：READY、监听、reminders 请求、冻结证据；完整抓取约 68MB 且含大量其它应用噪声，未入库）
- 截图（非交付，按需）：/tmp/w7a_home.png、w7a_tasks.png、w7a_proactive.png、w7a_newtask.png、w7a_kind.png、w7a_created.png。

累计正式验收：0/46（0.00%）。本卡为真机 smoke，不等同正式验收入账。
