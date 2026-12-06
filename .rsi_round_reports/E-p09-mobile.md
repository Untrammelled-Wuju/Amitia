# E-p09-mobile：P09-04 / P09-05 / P09-06 移动端 UI Runtime 与设置接入

执行日期：2026-12-05　范围：仅 `mobile_app/**`　只读台账副本：`.rsi_doc_tmp.md`

## 一、结论摘要

三张卡均已落地并有定向测试证据。P09-04 补上了「按导航注册表解析自然语言/地址/id 目标」与「回执携带 device/session」，未知事件改为本地留痕原始错误；P09-05 的实现此前已存在，本轮补齐了修改边界（schema/kind/layout）与 Provider 回退的守卫测试；P09-06 是真正的空白点——移动端此前完全没有 RSI 接入，本轮新增状态/控制服务、Provider、设置页入口，并把阶段、待审批、原始错误和实际生效的开关接进普通设置。

回归基线：`test/core/ui_runtime` 248 通过 / 0 失败；`test/features/settings` 56 通过 / 0 失败；`test/app/router_test.dart` 5 通过；`test/widget_test.dart` 1 通过（覆盖 app.dart 装配）。最终定向套件 19 通过。

## 二、变更文件清单（绝对路径）

代码：

- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/core/ui_runtime/mobile_ui_host_command_host.dart`
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/core/ui_runtime/ui_navigation_registry.dart`
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/core/services/extension_service.dart`
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/core/services/providers.dart`
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/app/app.dart`
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/core/settings/rsi_status_models.dart`（新增）
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/core/settings/rsi_status_service.dart`（新增）
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/core/settings/rsi_status_controller.dart`（新增）
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/features/settings/presentation/pages/rsi_evolution_page.dart`（新增）
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/core/settings/settings_navigation.dart`
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/app/app_routes.dart`
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/lib/core/ui_runtime/routing/builtin_route_catalog.dart`

测试：

- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/test/core/ui_runtime/mobile_ui_host_command_host_test.dart`（新增，5 项）
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/test/core/ui_runtime/mobile_dynamic_guard_test.dart`（新增，7 项）
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/test/core/ui_runtime/mobile_navigation_receipt_test.dart`（回执 fake 适配新 deviceId 可选参数）
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/test/core/settings/rsi_status_models_test.dart`（新增，3 项）
- `/Users/untrammelled/Desktop/Project/U-AI/mobile_app/test/features/settings/rsi_evolution_page_test.dart`（新增，3 项）

未提交、未 push；未改动任何共享台账文档。`git diff --stat`：9 个已跟踪文件 +181/-3，另有 5 个未跟踪新文件。

## 三、逐卡证据

### P09-04 Flutter 自然语言导航和回执

实现要点：

1. `_navigate` 先经 `_resolveNavigationTarget` 解析：`UINavigationRegistry.resolveByAddress`（id/route/tabLabel/label）→ `resolveById` → 合法字面 route；解析不到时如实抛错，不伪造成功。payload 兼容 `target|route|address` 别名。
2. 回执扩展为 `requestId/hostClientId/hostSessionId/route/error/deviceId`；`deviceIdResolver` 在 `app.dart` 注入 `UIDeviceIdentity().getOrCreate()`，测试可注入确定值。
3. 未识别 `ui.*` 事件进入 `MobileUIUnhandledEventJournal`（保留事件类型、requestId、原始错误文本、堆栈，上限 100 条），不做任何网络侧成功回执。

证据（`flutter test ... --reporter expanded`，节选真实输出）：

```
00:00 +0: ... mobile_ui_host_command_host_test.dart: MobileUIHostCommandHost 字面 route 导航返回实际 route 与 device/session 回执
00:00 +5: ... MobileUIHostCommandHost 按注册表 id 解析目标并返回解析后的实际 route
00:00 +6: ... MobileUIHostCommandHost 自然语言地址（label）解析到实际 route
00:00 +7: ... MobileUIHostCommandHost 不可达目标如实回执，不伪造成功
00:00 +8: ... MobileUIHostCommandHost 未识别事件记录原始错误与堆栈，且不产生成功回执
```

断言包括：解析后 `routerDelegate.currentConfiguration.uri == '/chat'`、回执含 `deviceId == 'ui-test-device'`、非法 scheme 目标 location 保持不变且 error 原文含 `https://example.com`、未知事件 `journal.records().single.error` 含 `ui_unknown` 且 `stackTrace` 非空。

原测试 `mobile_navigation_receipt_test.dart` 仍通过（fake 增加同名可选参数，不放宽任何断言）。

限制：后端 `/api/extensions/ui/navigation-response` 只接受 requestId/hostClientId/hostSessionId/route/error，`deviceId` 会随 JSON 一起发送但被后端忽略（后端结构体无该字段）；因此设备身份目前只是「发出」，尚未进入后端持久化。未知事件无专用回执端点，只能本地留痕，这是平台现状而非手机端规避。

### P09-05 Flutter 动态布局与 Provider 回退

实现层面已具备：`parseDynamicPageDeclaration` 拒绝未知字段与未实现 kind，`normalizeLayoutName` 只接受 stack/list/grid/keyed/row/column/flexible，`nativeSurfaceReplaceable`/`layoutRequiresSourcePatch` 如实返回原生限制；`mobile_extension_slot.dart` 在 Provider 快照不可用时回退原生 Widget；`mobile_page_failure_boundary.dart` 已做故障回落。

本轮补充守卫测试 `mobile_dynamic_guard_test.dart`（7 项），真实输出片段：

```
00:00 +0: ... mobile_dynamic_guard_test.dart: P09-05 动态修改边界 受支持的 dispatch kind 才能解析为动态页面声明
00:00 +2: ... 未实现的 dispatch kind 如实报 unsupported_kind，不静默降级
00:00 +3: ... 未知动态页面字段被拒绝并列出原始字段名
00:00 +4: ... 不受支持的 layout 触发 unsupported_layout
00:00 +5: ... 原生表面不可被 Provider 动态替换，限制如实返回
00:00 +7: ... Provider 快照不可用时导航项仍保留内置兜底（Provider 回退）
00:00 +7: All tests passed!
```

说明：`test/core/ui_runtime` 既有 236 项全绿，含动态 runtime apply/revoke、disposal、failure boundary、style runtime 等；本轮只新增边界守卫，没有删改或降低既有断言。

### P09-06 Flutter 用户可查看进化事项

此前移动端对 RSI 零接入。本轮新增：

- `rsi_status_models.dart`：`/api/rsi/status` 容错解析（ready、championRevision、selfSettings、pendingApprovals、cycleHistory、scopeLimitations、persistenceError、raw），`phaseText` 汇总任务阶段，`rawErrors()` 逐条保留持久化/周期/审批的原始错误文本。
- `rsi_status_service.dart`：`fetchStatus`、`executeSelfControl`、`decideApproval`、`reflect`，全部走 `BackendServiceApi`，返回体原样透传。
- `rsi_status_controller.dart`：`AsyncNotifierProvider` + 刷新；写入失败时返回 `'cause\nstackTrace'` 形式原文，不吞不改写。
- `rsi_evolution_page.dart` + `AppRoutes.settingsRsiEvolution` + 路由注册 + 设置「AI 与对话」组入口「进化中心」。页面展示阶段、待审批（批准/拒绝）、原始错误（SelectableText）、可写布尔开关、手动反思。

证据（`rsi_status_models_test.dart` + `rsi_evolution_page_test.dart`）：

```
00:00 +3: ... rsi_status_models_test.dart: RsiStatusSnapshot 未就绪与无审批时阶段来自开关状态
00:00 +4: ... rsi_evolution_page_test.dart: P09-06 页面展示阶段、审批与原始错误，开关实际生效
00:00 +5: ... rsi_evolution_page_test.dart: 后端拒绝时原样显示 error 文本，不改写不吞掉
00:01 +6: ... rsi_evolution_page_test.dart: 刷新动作触发一次新状态拉取
00:01 +6: All tests passed!
```

关键断言：点击开关后 fake service 记录到 `executeSelfControl(key:'rsi.autoEvolve', value:'false'|'true')` 且 `statusCalls > 1`（开关真的调用了后端并重新拉取）；注入后端 `error: 'backend refused: unauthorized'` 时页面 SnackBar 出现同文字符串。

## 四、命令与真实输出摘要

统一前置：`export PATH="$HOME/.cargo/bin:/usr/local/share/flutter/bin:$PATH"`（syntax_highlighter_plus 的 Rust 原生资产需要 cargo 在 PATH）。

1. `flutter test test/core/ui_runtime --reporter expanded` → `00:08 +248: All tests passed!`，`EXIT=0`。
2. `flutter test test/features/settings --reporter expanded` → `00:05 +56: All tests passed!`，`EXIT=0`。
3. `flutter test test/app/router_test.dart` → `00:00 +5: All tests passed!`（覆盖 router.dart 与新路由编译）。
4. `flutter test test/widget_test.dart` → `00:00 +1: App renders without error`（覆盖 app.dart 中新增 deviceId/navigation resolver 装配）。
5. 最终定向套件（4 个文件）→ `00:01 +19: All tests passed!`。

过程中出现过一次自伤并已修复：给 `settings_navigation.dart` 加入口时误用 `const SettingItem(...)`（构造器非 const），导致 `device_add_endpoint_test`、`settings_navigation_test` 等整批 loading 编译失败；改为非 const 后重跑上述两目录恢复全绿。该失败与已修复证据一并保留在此，不掩盖。

## 五、未解决 / 阻塞

- RSI 开关与审批目前只在手机端新页面可用；未做聊天消息内的「持续事项卡片」，也未接入统筹中心设备协同视角。卡片要求是「复用普通设置/持续事项与聊天展示」，本轮完成了设置侧，聊天侧未动。
- 未知 `ui.*` 事件没有后端回执通道，只有本地 journal；若产品要求插件可见未知事件错误，需要后端新增端点（超出 mobile_app 边界）。
- 导航回执里的 `deviceId` 后端结构体暂不接收，属协议待补。
- `mobile_navigation_adapter` 侧的 Provider 回退未新增测试（其回退语义由 ui_runtime 既有用例覆盖），本轮没有扩大该文件的断言范围。
- 环境提示：本机 PID 39740 `plugin-host`（`AmitiaData/plugin-host/dist/index.js`）常驻运行中，未做任何干预；多次命令中出现 `File modified during build. Build must be rerun.`，疑为并行代理同时触碰工程文件，最终全量重跑后为绿。

## 六、建议追加到主台账的条目文本

```markdown
- 2026-12-05 E-p09-mobile｜P09-04/05/06｜已完成（有代码与定向测试证据）：
  - P09-04：ui.navigate 支持导航注册表解析（id/address/label → 实际 route），回执新增 device/session（deviceId 当前后端未落库），不可达目标如实回执，未知事件本地留痕原始错误+堆栈。新增 mobile_ui_host_command_host_test.dart（5 项）。
  - P09-05：补齐动态修改边界守卫测试 mobile_dynamic_guard_test.dart（7 项），锁定 schema/kind/layout 白名单与 Provider 不可用回退；既有 dynamic/disposal/failure-boundary 用例未改动。
  - P09-06：从 0 接入 RSI——新增 rsi_status_models/service/controller、设置「进化中心」页与路由；阶段/待审批/原始错误可见，布尔开关实际调用 /api/rsi/self-control/execute 并回拉状态，失败原文透传。新增 rsi_status_models_test.dart（3 项）、rsi_evolution_page_test.dart（3 项）。
  - 回归：test/core/ui_runtime 248 通过/0 失败；test/features/settings 56 通过/0 失败；router_test 5 通过；widget_test 1 通过；最终定向套件 19 通过。
  - 遗留：RSI 聊天侧展示、未知 ui 事件回执端点、导航回执 deviceId 后端字段、Provider 回退在 navigation_adapter 侧的独立断言。
```

## 七、状态行（供主台账引用）

`P09-04 | DONE（本轮）`; `P09-05 | DONE（守卫测试补齐，实现早已存在）`; `P09-06 | DONE（设置侧完成；聊天侧与后端 deviceId/未知事件回执为遗留）`
