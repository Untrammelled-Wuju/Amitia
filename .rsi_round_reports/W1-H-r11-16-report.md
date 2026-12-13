# W1-H / R11-16 跨设备状态、权限与插件页面生命周期（2026-12-13）

范围：按《Amitia_Harness_RSI_继续开发与主动任务收敛文档_20261213》R11-16 卡（`sed -n '623,633p'`）与 §8 口径执行；基线提交 `448c4abf5`。本卡以核查为主，保留已通过 pinned-TLS/签名回执证据，不重复开发，只修仍成立缺口。

## 1. 结论速览

- 本卡状态：**已接入待验证**（组件/契约层全绿；双设备与最新构建真机实测受环境阻塞，不计入正式验收）。
- 核查覆盖：本机身份登记、公钥/撤销、目标 surface、目标 revision、插件页面生命周期/按需宿主、任务托盘、群聊触发范围、错投/离线/撤销、目标端回执可验证、普通任务状态跨端一致。
- 发现并修复 1 处仍成立缺口：设备回执验签的公钥源只认 `state='approved'`，而配对完成后审批行状态为 `completed`，导致真实已配对设备的回执验签必然失败（真实制品库样本实测确认）。改为 `state IN ('approved','completed')` 并加回归测试。
- 未改 `scheduled.go`、`chat_management.go`、`chat_import`、`reminders`（分属伙伴 C/A/D）。所有改动仅限 `backend/internal/devicemesh/cross_device_receipt.go` 与新增同包回归测试。

## 2. 三档清单

### 2.1 已通过证据

**A. 本机身份登记（space 内 UI Host 注册）**

- 链路：`front/src/composables/useUIHostSSE.ts` → `POST /api/extensions/ui/host-session`（`actor.SpaceID` 注入）→ `host_registry.RegisterHost`（按 space 落库）；桌面侧 `desktop/src/main/ui-host-sse.ts` 以 `hostClientId=electron-ui-host` 注册并心跳；`desktop/src/main/device-mesh/coordinator.ts` 上报系统设备名（`reportDeviceName`）。
- 测试：`cd desktop && ../AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run src/main/device-mesh src/main/ui-host-sse.test.ts src/main/ui-host-navigation.test.ts` → exit 0，4 文件 18 passed（含 device-mesh 6、ui-host-sse 10、ui-host-navigation 2）。证据 `/tmp/r11h_desktop.log`。

**B. space 范围公钥 / 撤销**

- 配对审批全部按 `space_id` 过滤（`pairing/approval.go`、`pairing/service.go`）；设备身份全局唯一绑定 `kernel_device_identity_keys`（`proof/binding.go` 对 `device_id` 与 `public_key` 双向唯一校验，含 `revoked` 判定）。
- 撤销：`server/router.go:makeRevokeDeviceHandler` 在同一事务内 `DeviceReg.RevokeDeviceTx`（trust=revoked）+`CredentialSvc.RevokeAllForDeviceTx`+`PairingSvc.RevokeDevicePairingTx`，随后 `Hub.CloseDevice`；`coordination.Validate` 复核 `kernel_devices.trust_state='trusted'` 与权限/模式版本，撤销后发起与目标均拒绝。
- 修复（本次）：`cross_device_receipt.go` 的 `sqlDeviceIdentityKeys.DevicePublicKey` 由 `state='approved'` 改为 `state IN ('approved','completed')`。真实样本 `artifacts/qa-20261112-seventh/db-snapshot/kernel.db` 中 `kernel_device_pairing_approvals` 两行均为 `completed|2`，原查询对已配对设备返回 `没有已批准的设备身份`。
- 回归测试：新增 `backend/internal/devicemesh/cross_device_identity_keys_test.go`（`TestSQLDeviceIdentityKeysUseCompletedPairingState`、`TestSQLDeviceIdentityKeysPreferLatestApprovedOrCompleted`），修复前失败（completed 取不到密钥、顺序断言取到旧 approved），修复后通过；`rejected`/`pending` 仍拒绝。

**C. 目标 surface 区分**

- `coordination/surface_identity.go`：`SurfaceKind` 区分 `electron/web/flutter`；选择器缺 surface 且多活跃 surface 时报 `ErrSurfaceAmbiguous`；`PlanSingle` 只含单个地址；`SyncSurfaces` 按平台映射候选并由目标端做最终校验。
- 测试：`go test ./internal/devicemesh/coordination/ -run Surface` 全绿（surface_identity_test.go 20 项，含 Electron/Web 相异、设备级选择器歧义、撤销/过期不可解析、去重）。

**D. 目标 revision**

- `RemoteCommandVerifier.Validate`：`revision>0` 且 `>= Scope.RoleRevision`；`WaitingDeviceQueue.Enqueue/Resume` 强制 `ExpectedRevision` 一致；回执 `Revision` 与受理记录冲突即 `ErrAckConflict`。
- 测试：`coordination/r0906_cross_device_test.go`（含 `TestR0906StaleRevisionReceiptRejected`、`TestR0906ReconnectRequiresMatchingRevision`）、`waiting_device_test.go` 14 项全绿。

**E. 插件页面生命周期 / 按需宿主**

- Web：`front/src/components/extension/ExtensionPageHost.vue` 用 `PluginPageResourceRegistry` 逐页登记订阅/计时器/监听，`onBeforeUnmount` → `closePage()` + `releaseAll()`，`openExtensionPage`/`closePageSession` 真实开关会话；`PluginPageCatalog` 元数据与实例化分离（翻页只物化当前窗口）。
- 后端：`extension_page_host.SessionManager`（idle/maxAge 过期、Destroy/DestroyByExtension/DestroyByContribution）+ `enablement` 按需激活（`TriggerPage`）。
- 移动端：`core/ui_runtime/mobile_page_disposal.dart` 逐页资源 token；`provider_tab_host`/`route_surface_provider_host` 在路由变更时 `disposePage`；各 renderer `dispose` 释放 bridge/session。
- 测试：front `pluginPageLifecycle.test.ts` 11、`extensionPageHostLifecycle.test.ts` 5（反复进入退出释放、轮询停止）、`r08RealPluginPerf.test.ts` 1（真实磁盘 `.amitiax` 0/1/3/5/10 档，3462ms）；mobile `mobile_page_disposal_test.dart`、`rsi_task_tray_test.dart`、`mobile_plugin_frame_bench_test.dart` 合计 29 passed；后端 `extension_page_host`/`enablement`/`runtime_supervisor` 全绿。

**F. 任务托盘**

- Web `views/web-chat/BuiltinWebChatView.vue` 集成 `RsiEvolutionTaskTray`（非群聊）；移动端 `features/chat/presentation/pages/chat_page.dart` 集成 `RsiTaskTray`；数据来自服务端 `/api/rsi/status` 与 `/api/rsi/campaigns`，`autoDispose` 页面离开重进重新拉取。
- 测试：front `rsi-evolution-task-tray.test.ts` 3 passed；mobile `test/features/chat/rsi_task_tray_test.dart` 6 passed（刷新恢复、原文错误、审批动作走 decision 端点）。

**G. 群聊触发范围（不自动扩权）**

- `business/group_chat.go`：成员 `RoleOwnerID` 必须等于 `state.RoleOwnerID`（`Validate` 与 mention 解析双重校验）；子请求复用 `scope.RoleOwnerID`；触发范围由 `AllowCharacterMentions`/`MaxAutoReplies` 显式门控，不因触发扩大权限。
- 测试：front `device-owned-group-chat.test.ts` 5 passed（拒绝跨投递复用执行范围、拒绝同一投递流内更换执行范围、拒绝冒充其他轮次）；后端 `TestExecutionScopePreservesTrustedGroupRole`、`TestConversationExecutionScopeChecksGroupMembership` 等 Group 定向 7 项通过。

**H. 错投 / 离线 / 撤销不执行，目标端成功回执可验证**

- `CrossDeviceGate.Dispatch`：协议/TTL/surface/授权/签名闸门 → 在线校验连接 session 一致 → ACK Accept → 目标执行 → `settleReceipt` 传输确认 + 回执验签 + 执行登记；离线进入 `WaitingDeviceQueue`（未授权直接 FAILED，不重放）；session 不符拒绝；缺回执且 `RequireReceipt` 时 `MarkUnknown` 并 fail-closed。
- 回执由目标端设备私钥签发（`agent/cross_device_receipt.go` + `local_handler.go` 生产接线 `SignReceipt`），发起端用目标设备公钥验签并比对连接 session。
- 测试：`cross_device_gate_test.go` 7、`cross_device_receipt_settle_test.go` 6、`coordination/r0906_cross_device_test.go` 8 全绿；本轮修复使真实 SQL 公钥源对 completed 配对可用（B 项）。

**I. 普通任务状态跨端一致**

- 任务定义/状态存放于业务权威 Core 的同一份数据，按 `actor.SpaceID` 读写（`cmd/server/rsi_routes.go` campaigns/status）；已接入统筹的设备共享 Core space，各端只读同一来源并在重进时刷新。组件级证据见 F。

### 2.2 仍成立缺口

1. **回执公钥源未按 space 联查、未联查信任状态**：`sqlDeviceIdentityKeys.DevicePublicKey` 仍以 `device_id` 全局取最新 approved/completed 公钥，未按 space 过滤、未校验 `kernel_devices.trust_state`。当前安全性依赖「设备身份密钥全局唯一绑定 + 授权/票据/凭据撤销 + 连接关闭」共同成立；属纵深防御残余（低危）。修正需扩展 `deviceIdentityKeySource`/回执验签回调签名以携带 space，改动面较大，建议单独立项并按方案确认后施工。
2. **`isHostCommandForLocal` 空地址 fail-open**：目标地址为空时视为本机并执行（既定设计，`host-target.test.ts` 有固化用例）。若后续出现无 target 字段的生产信封，需重新评估错投风险。
3. **并发中间态竞态**：本轮工作期间另有并行代理改动 132 个文件（chat_import/reminders 删除中间态），曾导致 mobile 全量编译失败（`builtin_route_catalog.dart`、`mobile_native_page_host.dart` 仍引用已删 `chat_import_page.dart`，`reminders_page.dart` 引用缺失 provider）。该问题非本卡缺陷，最终复跑已恢复；本卡证据以最终复跑为准。

### 2.3 BLOCKED

1. **双设备端到端**（手机控制 Web / Web 控制手机 / Electron 指定宿主操作）：缺第二台设备与 iOS 环境，无法真实执行，仅有组件/Mock 契约证据。
2. **最新构建真机实测**：`adb devices` 为空，`JV9LT8JB8TVKNJ65 not found`（USB 未连接），按只读 smoke 口径亦无法执行。
3. 上述两项解除后需补：真实两端 surface/revision/回执链路与任务托盘真机专项断言。

## 3. §8 工作卡

```text
工作卡：R11-16
状态：已接入待验证
旧卡或需求：R09-03～07 / R10-01（跨设备状态、权限与插件页面生命周期）
实际修改与删除：
  - 改 backend/internal/devicemesh/cross_device_receipt.go :: sqlDeviceIdentityKeys.DevicePublicKey
    （kernel_device_pairing_approvals 查询 state='approved' → state IN ('approved','completed')）
  - 增 backend/internal/devicemesh/cross_device_identity_keys_test.go
    （TestSQLDeviceIdentityKeysUseCompletedPairingState / ...PreferLatestApprovedOrCompleted）
真实用户入口：
  - 配对/登记：前端 useUIHostSSE → POST /api/extensions/ui/host-session → host_registry（space 内）
  - 跨设备控制：POST /api/device-mesh/v1/cross-device/commands → CrossDeviceGate.Dispatch → 目标 Runtime handler → 签名回执 → ACK 账本
  - 插件页面：/extensions/:pageId → openExtensionPage → 按需激活 → closePageSession（退出释放）
  - 任务托盘：正常聊天 RsiEvolutionTaskTray / RsiTaskTray → GET /api/rsi/status、/api/rsi/campaigns
测试：
  - 后端：cd backend && GOTOOLCHAIN=local /usr/local/go/bin/go test ./internal/devicemesh/ ./internal/devicemesh/coordination/ ./internal/devicemesh/pairing/ ./internal/devicemesh/server/ ./internal/devicemesh/business/ -count=1 → EXIT=0（证据 /tmp/r11h_go.log）
  - 后端全树：GOTOOLCHAIN=local go test ./internal/devicemesh/... -count=1 → 全 ok（executionjournal 偶发 SQLITE_BUSY 单独复跑通过，非缺陷）
  - 桌面：cd desktop && ../AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run src/main/device-mesh src/main/ui-host-sse.test.ts src/main/ui-host-navigation.test.ts → EXIT=0，18 passed
  - 前端：cd front && ../AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run <设备/插件/托盘 10 文件> → EXIT=0，52 passed
  - 移动端：cd mobile_app && PATH="$HOME/.cargo/bin:/usr/local/share/flutter/bin:$PATH" flutter test <页面释放/托盘/渠道插件 3 文件> → 29+9 passed
  - 新增回归：修复前 2 项 FAIL（completed 公钥不可用/顺序错误），修复后通过
模拟边界：跨设备派发/回执/离线队列使用内存 SQLite + 假 Hub/连接与内存签名密钥；surface/registry/ACK 为真实实现。真机与第二台设备未参与。
残余与风险：见 §2.2；双设备与真机实测 BLOCKED，公钥源 space/信任联查为低危纵深防御残余。
累计正式验收：0/46（0.00%）。本卡为已接入待验证，按 §8 不计入 N；其他卡由主线另行入账。
```

## 4. 复现命令

```bash
cd /Users/untrammelled/Desktop/Project/U-AI/backend
GOTOOLCHAIN=local /usr/local/go/bin/go test ./internal/devicemesh/ ./internal/devicemesh/coordination/ ./internal/devicemesh/pairing/ ./internal/devicemesh/server/ ./internal/devicemesh/business/ -count=1

cd /Users/untrammelled/Desktop/Project/U-AI/desktop
../AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run src/main/device-mesh src/main/ui-host-sse.test.ts src/main/ui-host-navigation.test.ts

cd /Users/untrammelled/Desktop/Project/U-AI/front
../AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run \
  src/__tests__/pluginPageLifecycle.test.ts src/__tests__/extensionPageHostLifecycle.test.ts \
  src/__tests__/rsi-evolution-task-tray.test.ts src/__tests__/deviceSyncTrust.test.ts \
  src/__tests__/deviceRoleDefault.test.ts src/__tests__/mySpaceDevices.test.ts \
  src/__tests__/device-owned-group-chat.test.ts src/__tests__/devicePresence.test.ts \
  src/__tests__/deviceNotifications.test.ts src/__tests__/r08RealPluginPerf.test.ts

cd /Users/untrammelled/Desktop/Project/U-AI/mobile_app
PATH="$HOME/.cargo/bin:/usr/local/share/flutter/bin:$PATH" /usr/local/share/flutter/bin/flutter test \
  test/core/ui_runtime/mobile_page_disposal_test.dart test/features/chat/rsi_task_tray_test.dart \
  test/core/ui_runtime/mobile_plugin_frame_bench_test.dart \
  test/core/ui_runtime/channel_plugin_navigation_test.dart test/features/channels/channel_plugin_settings_feedback_test.dart
```
