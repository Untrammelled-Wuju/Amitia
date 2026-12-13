# W1-A R11-03 聊天导入功能全链路退役（非内核部分）报告

```text
工作卡：R11-03（子代理 A：除 backend/internal/extension/kernel/ 以外的全部部分；内核由伙伴 F 负责）
状态：已接入待验证（A 部分完成；整卡收口依赖 F 的内核侧负向验收与既有库专用数据清理授权）
旧卡或需求：用户最新产品裁定「聊天导入彻底移除，不再作为产品能力保留」；替代原 B45 附条件与旧 R11-03 导入路由补齐任务
```

## 实际修改与删除

### 删除（整体目录）

- `front/src/views/chat-import/`（ChatImportView.vue、api.ts、useImportWizard.ts、utils.ts、components/ImportHistoryPanel.vue、ImportInputPanel.vue、ImportPreviewPanel.vue）
- `mobile_app/lib/features/chat_import/`（presentation/pages/chat_import_page.dart）
- `backend/internal/chat/importbatch/`（model.go、repository.go、repository_test.go）

### 删除（单文件）

- 后端：`backend/internal/system/chat_import_routes.go`、`chat_import_domain.go`、`chat_import_test.go`、`import_service.go`、`import_handler.go`；`backend/cmd/server/chat_import_runtime.go`、`mesh_local_chat_import_test.go`；`backend/internal/devicemesh/business/chat_import.go`、`chat_import_test.go`
- 前端关联死码：`front/src/views/dashboard/components/RecentImportsPanel.vue`

### 修改（后端）

- `backend/internal/system/handler.go`：移除 `importbatch` 依赖、`Handler.importRepo` 字段与构造注入。
- `backend/internal/system/router.go`：删除 `registerChatImportRoutes` 调用及其 profile 分支，移除 `runtimeprofile` 导入；`/api/imports/*` 不再注册。
- `backend/cmd/server/router.go`：删除 `KernelContainer.ChatImport.SetProvider(chatImportHostAdapter{...})` 启动接线（内核符号已由 F 移除）。
- `backend/cmd/server/device_agent_router.go`：删除 `system.RegisterDeviceChatImportRoutes(deviceStorage, ctx, services.Chat)` 与注释中的 import 语义。
- `backend/cmd/server/mesh_chat_management_router.go`：操作集合删除 `from-import`、`import-promoted`。
- `backend/cmd/server/mesh_local_chat_management.go`：删除 `manageImportBatch`、`from-import`/`import-promoted` 分支与 `importbatch` 导入。
- `backend/internal/devicemesh/business/chat_management.go`：删除 `ImportBatchID` 校验项与 `commitImportedChat` 提交链。
- `backend/internal/devicemesh/coordination/chat_management.go`：删除 `ChatManagementRequest.ImportBatchId` 字段。
- `backend/internal/migration/baseline.sql`：删除 `chat_import_batches`、`chat_import_items` 两张表及 4 个专用索引（仅影响新库）。

### 修改（Web）

- `front/src/router/builtinRoutes.ts`：删除 `/import`（chatImport）与 `/chat-import` 重定向。
- `front/src/router/builtinRouteMigration.ts`：删除两条迁移条目。
- `front/src/navigation/settings-navigation.ts`：删除「聊天导入」设置项。
- `front/src/navigation/appSections.ts`：设置区路由集合删除 `/import`。
- `front/src/components/SearchModal.vue`：删除「导入记录」搜索项及 `Upload` 图标导入。
- `front/src/runtime/runtime-adapter.ts`：`DEVICE_LOCAL_ROUTE_PREFIXES` 删除 `/api/imports`。
- `front/src/types/index.ts`：删除 `IMPORT_ERROR..IMPORT_SUMMARY_FAILED`（70000-70007）、`ImportResult`、`Message.importedItemId`、`Conversation.importBatchId`；保留 80005 `IMPORT_FAILED`（属 8xxxx 数据可移植/备份恢复错误段，非聊天导入）。
- `front/src/views/dashboard/composables/useDashboardData.ts`：删除 `recentImports` 状态、`fetchRecentImports`、刷新编排与导出。
- `front/src/views/dashboard/RunView.vue`：移除 RecentImportsPanel 渲染与引用。
- `front/src/views/privacy-scan/utils.ts`、`components/ScanHistoryPanel.vue`：仅删除已退役的 `import_batches` 标签；保留 `import_items`（它过滤的是正式消息中 source=import 的历史导入消息，属口径明确不删除的既有正式数据）。
- `scripts/rsi/templates/frontend-route-baseline.json`：删除 `/chat-import` 与 `/import` 两个基线条目。
- `contracts/ui-runtime/v1/provider-route-consistency.json`：受保护路由删除 `/chat-import`。

### 修改（Flutter）

- `mobile_app/lib/app/app_routes.dart`：删除 `chatImport` 常量。
- `mobile_app/lib/core/settings/settings_navigation.dart`：删除「聊天导入」项。
- `mobile_app/lib/core/ui_runtime/routing/builtin_route_catalog.dart`：删除 ChatImportPage 导入与 `/chat-import` GoRoute。
- `mobile_app/lib/core/ui_runtime/mobile_native_page_host.dart`：删除 ChatImportPage 导入与 `/chat-import` 映射。
- `mobile_app/lib/core/ui_runtime/ui_route_registry.dart`：删除 `AppRoutes.chatImport`。
- `mobile_app/lib/core/backend_transport/routed_backend_service_api.dart`：设备本地前缀删除 `/api/imports`。
- `mobile_app/lib/features/dashboard/presentation/pages/dashboard_page.dart`：概览并发请求删除 `/api/imports/batches`（索引重排为 0..6），删除 `imports` 解析与「最近导入」卡片。
- `mobile_app/lib/shared/models/memory_models.dart`：删除无调用者的死模型 `ImportBatch`。

### 门禁与测试改写

- `scripts/rsi/lib/b-series.mjs`：B45 标题改为「聊天导入全链路退役（负向验收）」，锚点改为 `system/router.go`、`devicemesh/business/chat_management.go`、`migration/baseline.sql`；保留 B45 编号与 S01-S04 结构。
- 新增 `scripts/rsi/lib/chat-import-retirement.mjs`：退役负向扫描公共库（退役路径清单、按生产文件的禁用标识组、必需标识组、插件 Manifest 扫描）。
- 重写 `scripts/rsi/b45-s01-matrix.mjs`（退役资产与禁用标识矩阵）、`b45-s02-contract.mjs`（HTTP/宿主/跨设备协议/契约负向）、`b45-s03-candidate.mjs`（插件源码与 Manifest 不得重建导入能力）、`b45-s04-e2e.mjs`（入口→路由→协议→数据表端到端负向追踪 + NotFound 兜底）。四卡任何命中即失败，不返回假成功。
- 同步重写四个对应 `__tests__`；更新 `coreModuleBoundary.test.ts`、`coreBusinessRoutes.test.ts`、`sectionNavigation.test.ts`、`settingsNavigation.test.ts`、`schemaEditableTable.test.ts`；更新 Flutter `app_routes_test.dart`、`routed_backend_service_api_test.dart`、`builtin_provider_route_migration_test.dart`、`settings_navigation_test.dart`；更新 `desktop/scripts/verify-cloud-device-execution-finalization.mjs` 首条断言为「四端均无导入注册」的负向断言。

## 真实用户入口

- Web：设置导航、搜索、概览卡片、`/import` 与 `/chat-import` 路由均已删除；访问旧链接由既有 `/:pathMatch(.*)*` NotFound 兜底。
- Flutter：设置页、内建路由目录、原生页面宿主、UI 路由注册表、设备本地传输前缀与概览请求均已删除；`/chat-import` 不再是注册路由。
- HTTP：`/api/imports/batches|parse-text|confirm|batches/:id*` 与设备代理 `/api/imports/*` 均未注册（gin 落到通用 404）。
- 跨设备：`from-import`、`import-promoted` 不再注册，协调协议无 `importBatchId` 字段。
- 扩展内核：`chat.import`/`host.import.execute`/`ChatImport*` 已在内核侧删除（F），`cmd/server` 不再引用任何已删符号。
- 数据：新库 baseline 不再创建专用表/索引；既有库未做任何删除（见残余与风险）。

## 测试

工具链：Node `./AmitiaData/node/bin/node` v26.12.1；Go `/usr/local/go/bin/go` + `GOTOOLCHAIN=local`，均在 `backend/` 内执行。

- Go 构建：`go build ./internal/system/... ./internal/chat/... ./internal/devicemesh/... ./cmd/server` → exit 0。
- Go 定向：`go test -count=1 ./internal/system/... ./internal/chat/... ./internal/devicemesh/... ./cmd/server -run 'Import|ChatManagement|Reminders'` → exit 0（20 个包 ok，cmd/server 6.865s）。
- Go 全包回归：`go test -count=1 ./internal/devicemesh/business ./internal/devicemesh/coordination` → exit 0（business 66.6s、coordination 33.3s）；`./internal/migration/... ./internal/configwrite/...` → exit 0。
- Go 内核对齐确认：`go test -count=1 ./internal/extension/kernel -run 'ChatImport'` → ok（F 的 `TestChatImportCapabilityFullyRetired`）。
- 前端类型检查：`vue-tsc --noEmit` → exit 0。
- 前端定向 vitest：`coreModuleBoundary / coreBusinessRoutes / sectionNavigation / settingsNavigation / schemaEditableTable / privacyScan` → 6 文件 22 用例全过。
- B45 负向门禁：`b45-s01-matrix / s02-contract / s03-candidate / s04-e2e` 四脚本 exit 0、status=PASSED；对应 `__tests__` 30 用例全过。
- Electron 冻结校验：`node desktop/scripts/verify-cloud-device-execution-finalization.mjs` → PASSED。
- Flutter：`flutter analyze --no-pub` 无 error（983 条均为既有 info/warning，改动文件仅 1 条既有 `avoid_print` info）；`flutter test` 四个受影响测试文件 → All tests passed（53 项）。
- 数据清点（只读）：`AmitiaData/app.db` 中 `chat_import_batches`、`chat_import_items` 表存在但均 0 行；conversations/messages 各 0 行，无 source=import 记录；`kernel.db`、`amitia.db` 无这两张表。

## 模拟边界

- B45 四卡为静态源码/契约/baseline 负向断言，不启动 Core、不连数据库、不发起真实 HTTP；「不可执行」以路由/协议/符号未注册 + 内核负向测试（F）为证据，未做运行中服务的实网 404 探针。
- 数据清点为只读 SQLite 查询，未执行任何 DROP/DELETE。
- 未运行真实插件安装/卸载与真机 UI 演练。

## 残余与风险

1. 既有库专用表未清理：本地 `app.db` 仍存在两张空表（0 行）。按口径需先备份/清点再经明确授权处理；本轮仅清点并记录，未删表，登记为待处理（不阻塞新库验收）。
2. 构建产物 `front/dist/assets/ChatImportView-*.js`、`desktop/dist/renderer/assets/ChatImportView-*.js` 仍含旧 chunk：按禁令未改构建产物，下次构建自然替换；如线上仍部署旧产物，需重新构建发布。
3. `scripts/rsi/frontend-route-guard.mjs` 仍报 FAIL：差异是既有 `characterTab(life-rules|voice)` 与基线 `(life-rules|voice|psyche)` 的漂移，基线提交即存在，与本次无关；本卡涉及的 `/import`、`/chat-import` 在基线与源码中已同步删除（diff 已核）。
4. `settingsNavigation.test.ts` 在基线提交即存在计数不一致（26 个导航项 vs 期望 25 链接）；退役后实际 25 与断言一致，测试转绿。已用临时 stash 对照验证（HEAD 版本实测 26 链接），未降低断言数值。
5. 历史文档（`docs/architecture|audits/*`）与 `artifacts/` 历史快照仍含旧标识，按卡文属允许保留的历史证据，不作为活跃生产功能。
6. 内核侧能力索引/绑定清理由 F 负责；本侧已确认 `cmd/server`、system、devicemesh 对 `ChatImport*` 零引用，符号名对齐无冲突。

累计正式验收：0/46（本卡未整卡验收；A 部分完成，整卡待内核负向验收合并与既有库数据授权）
