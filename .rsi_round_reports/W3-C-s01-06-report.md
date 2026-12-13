# W3-C 报告：S01-06 主动性扩展专属设置页、双模式切换与生命周期验收（含 S01-04 残留复核）

- 子代理：C（Wave3）
- 基线提交：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`
- 施工日期：2026-12-13
- 权威依据：《Amitia_Harness_RSI_继续开发与主动任务收敛文档_20261213》§0 裁定、S01-04（398-410 行）、S01-05（412-425 行）、S01-06（427-441 行）、§8（746-764 行）；AGENTS.md 插件目录规则；`.rsi_round_reports/W2-A-s01-03-05-04-report.md`、W2-C 报告。
- 工具链：Node `./AmitiaData/node/bin/node` v26.12.1；Go `/usr/local/go/bin/go` + `GOTOOLCHAIN=local`（backend/ 内）；Flutter `/usr/local/share/flutter/bin` + PATH 前置 `$HOME/.cargo/bin`；未用系统 Node/3000 端口；未改构建产物与运行中服务；未 git add/commit/checkout/stash/pull/push。
- 边界：未改 `rsi_orchestrator.go`/`rsi_self_control.go`/`rsi_campaign_runner.go`（A/B）、`scripts/rsi/**`（D）、`reminder_runtime.go`/`scheduled.go` 等 reminder/temporal 核心。本报告记录的发送者缺口仅提出方案，未落盘修改。

## 0. 一句话结论

S01-06 已落地：独立扩展 `plugins-code/proactive-initiative` 以 Manifest `ui_page`（desktop/mobile，`schema_renderer` + `extension.detail.tab`）提供专属设置页，配置（启用/显式授权/两种互斥模式）持久化于宿主扩展状态并经 CAS 重启保留；三种真实事件改为 Manifest 静态 `event_subscription` 贡献，由宿主生命周期统一激活/停用/卸载；候选经既有 `host.proactive_task.create` 进入 Reminder/Schedule 执行链，单触发单结果、按事件 ID 去重、停用时撤销未开始候选。 UI Runtime 宿主装配、Web/Flutter schema 解析、真实 Node 子进程事件回退均已定向验证。**唯一实质缺口是多角色模式选中的非默认角色在 Core 执行时被 Wave1 的“默认发送者保底”覆盖**（reminder 核心契约，越界，见 §5.1），因此本卡判定为「已接入待验证（含 1 项真实 BLOCKED 验收）」，累计验收不计。

## 1. 交付物与实际修改

### 1.1 扩展制品（全部新增/修改，页面与配置均来自制品）

- `plugins-code/proactive-initiative/amitia-extension.json`（版本 1.0.0 → 1.1.0）
  - 新增 `proactive-settings-desktop` / `proactive-settings-mobile` 两个 `ui_page`（adapter `ui`，`kind=schema_page`，`slot.extension.detail.tab`，`entry.type=schema_renderer`，`schema_path=modules/proactive-initiative-ui/{desktop,mobile}/schema.json`，visibility 按平台互斥，动作 `config` 指向 `com.amitia/proactive-initiative/config`）。
  - 新增 3 个 `event_subscription`（adapter `event`，`spec.entry="evaluate"`）：`conversation.created`、`character.updated`、`workflow.completed`。未订阅 `message.created`：其订阅策略要求尚未注册的 `message.read` 权限（见 §5.3）。
  - 权限新增 `conversation.read`、`message.send`；保留 `storage.state.read/write`、`event.subscribe`、`character.read`、`proactive_task.create`、`tool.invoke`。均经中央权限注册表校验存在。
- `plugins-code/proactive-initiative/ui/schema/desktop.json`、`ui/schema/mobile.json`（schema-ui/1）
  - `lifecycle.onMount` 调 `config get` 写入 `state.config`；key_value 展示“扩展状态/自主推送授权/发送范围/可用角色数/默认角色”；按钮组提供「启用扩展」「停用扩展」「授权自主推送」「取消授权」及互斥的「仅默认角色」「所有启用且获授权的角色」；危险动作带确认文案；移动端 columns=1。
- `plugins-code/proactive-initiative/src/runtime/index.mjs`
  - `defaultConfig()` 初始 `{enabled:false, authorized:false, mode:"default"}`（安装不自动启用/授权，初始仅默认角色）。
  - `evaluateCandidate`：未启用/未授权/不支持事件/无唯一默认/无可用启用角色分别拒绝；`default` 只选唯一启用 `IsDefault`；`roles` 在全部启用角色中按 `0.6*主动性+0.4*事件亲和度` 选一个（并列取 id 小者），单次只产一个候选，不广播。
  - `dispatchEvent`：兼容宿主事件包络 `{eventId,eventTypeId,payload,occurredAt}` 与内部形状；先按 `v1/dispatched/` 去重，再评估、`submitCandidate`、标记已派发。
  - `submitCandidate`：`requestId=proactive-initiative/<type>/<eventId>`，`kind=proactive_task`，`characterId=候选角色`，`remindAt=max(事件时间, now+2s)`（满足 Core “未来时间”约束），`policy={enabled:true,ruleType:"none"}`，`systemNotification=false`。
  - `setConfig`：校验 mode ∈ {default,roles}、enabled/authorized 必须为布尔；CAS 持久化。
  - `config get`：附带 `summary` 供页面展示；角色目录不可用时评估返回 `role_catalog_unavailable` 并原样携带 message。
  - `deactivate`：列出本插件 proactive_task，对无历史（未开始）的任务逐个 `cancel`；有历史（已开始/未知副作用）跳过，留待既有对账。
  - 移除运行时 `host.event.subscribe` 调用，改用 Manifest 静态订阅，避免停用/启用产生重复订阅与泄漏。
- 构建产物：`plugin/proactive-initiative/amitia-proactive-initiative-1.1.0.amitiax`（treeHash `f6a17c3e…`）；旧 1.0.0 制品已删除。
- 未修改 `scripts/build-marketplace-plugins.mjs`/`publish-marketplace-plugins.mjs`/`desktop/scripts/build-release.mjs`，宿主打包不依赖本扩展，市场脚本仍为显式白名单（不含本扩展，符合“不得自动发布/预装”）。

### 1.2 宿主最小改动（通用契约，无插件 ID 特判）

- `backend/internal/extension/kernel/javascript_main/event_adapter.go:20-70`：`HandleDelivery` 在 Go `HandlerRegistry` 无 `event:<entry>` 绑定时，回退为对就绪 JS 运行时执行 `Invoke(entryName, EventDeliveryInput)`。原因：plugin-host SDK 仅暴露 `handlers.bindTool`（`runtime/plugin-host/src/runtime-context.ts`），JS 扩展的 `host.event.subscribe` 订阅此前没有可用投递路径。回退是通用分支，不影响已有 Go 事件绑定。
- `backend/cmd/server/kernel_host_adapters.go:113-140`：`characterCatalogItems` 在宿主 `host.character.list` 只读 DTO 中补充 `isDefault` 与归一化 `initiative`（0-100 → 0-1），使扩展能在授权域内识别默认角色与按主动性评分。仅新增字段，不改语义。
- `backend/internal/prompt/templates.go`、`backend/internal/prompt/textlib/proactive_texts.go`：删除零引用死码 `ProactivePersonalityHarassHeader`（常量与包装函数，S01-04 登记项）。
- 删除孤立脚本 `backend/internal/interaction/_cleanup.py`（引用的 `internal/interaction/orchestrator.go` 不存在，属 S01-04 残留）。
- 未修改 `front/src/views/extensions/packages/PackageManagerView.vue` 与任何前端静态路由：`extension.detail.tab` 槽位、`/extension/page/:pageId` 与 `ExtensionPageHost` 均为既有通用 UI Runtime；页面完全由上述 ui_page + schema 提供。

## 2. 真实用户入口

安装（扩展管理器/本地 `.amitiax`）→ 详情页出现「主动性扩展」标签（或贡献点表「打开页面」）→ 启用 → 显式授权 → 选择「仅默认角色 / 所有启用且获授权的角色」→ 保存即持久化 → 真实事件（会话创建/角色更新/工作流完成）到达 → `evaluate` 候选 → `host.proactive_task.create` → 既有 Reminder/Schedule 到期执行 → `SendScheduledMessage` → 消息/会话/checkpoint；停用/卸载由宿主移除静态订阅与扩展自有 schedule，未开始候选另由 `deactivate` 主动撤销，事件级去重集合跨重启保留。

## 3. 测试与证据

- `cd plugins-code/proactive-initiative && ../../AmitiaData/node/bin/node --test scripts/runtime.test.mjs` → tests 10 / pass 10 / fail 0（门控、默认唯一性、多角色选择且不广播、持久化与去重、任务 payload 含未来时间与策略且关闭系统通知、配置校验、停用撤销未开始/保留已开始、不支持事件、角色目录失败透传）。
- `node scripts/build-package.mjs` → 产出 1.1.0，treeHash `f6a17c3eb207f3262e0687dc431065bfae3ce7833822686636eb715d560fbfec`。
- `go test ./internal/extension/kernel/amitiax -run ProactiveInitiative -count=1` → ok。断言：Manifest 合法、权限已声明且注册、2 个 schema_page、3 个 event_subscription（`Validate()` 通过）、归档完整性、必需文件存在、运行时含 `defineExtension`/`host.proactive_task.create`、桌面与移动 schema 不同且通过 `schema_ui.Validator`、`content_hash` 与归档内容 sha256 一致。
- `go test ./internal/extension/kernel -run 'ProactiveInitiative|UIContribution' -count=1` → ok。其中 `TestProactiveInitiativeSchemaPagesInstallIntoUIHost` 用真实 manifest + 临时 bundle（含真实 schema 文件）走 `buildUIContributionOp → doInstall`，验证 schema 资源加载校验、UIHost 注册与 PageHost 注册。
- `AMITIA_JS_MAIN_EVENT_E2E=1 go test ./internal/extension/kernel/javascript_main -run TestEventDeliveryFallsBackToRuntimeTool -count=1 -v` → PASS。真实本地 Node + plugin-host 子进程，验证事件回退把 `{eventId,eventTypeId,payload}` 投递到 JS `evaluate` 处理器（错误原文含 `EVENT_RECEIVED:event-1:workflow.completed:任务完成`）；未设门禁变量时该用例 skip。`go test ./internal/extension/kernel/javascript_main -count=1` → ok。
- `go test ./cmd/server -run TestCharacterCatalogItemsExposeDefaultAndInitiative -count=1` → ok（新增只读字段的归一化）。
- `front && ../AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run src/__tests__/proactiveInitiativeSchema.test.ts` → 3/3 通过（校验 desktop/mobile、挂载读配置、两种模式操作存在、摘要渲染）。
- `cd mobile_app && flutter test test/features/extensions/proactive_initiative_schema_test.dart` → All tests passed（Flutter schema 解析、onMount config、两种模式、桌面/移动不同）。
- 回归：`go test ./internal/prompt/... ./internal/interaction/... -count=1` → ok；`go build ./...` → 通过；`go vet`（amitiax/javascript_main/cmd/server/prompt）→ 退出码 0。
- D 侧门禁抽查（未修改 scripts/rsi）：`node --test scripts/rsi/__tests__/m07-experiment.test.mjs` → 17/17；`m08-artifact.test.mjs` → 14/14。
- 干净构建边界核查：`grep` 宿主源码/脚本/预装清单无 `proactive-initiative` 自动安装引用；`plugins-builtin/` 仅 creative-workshop-hub、plugin-market。

## 4. 模拟边界

- 模型未涉及：真实生成由 Core 链路完成；扩展只做决策与提交，测试用内存 Host 替身（state CAS/character.list/proactive_task.*）与真实 Node 子进程。
- 真机/Electron/Web 宿主页面未实际启动：本机禁止改运行中服务，未执行完整安装/重启/升级实测；以「真实 manifest → 宿主 UI 装配测试 + Web/Flutter schema 渲染测试 + 真实 Node 事件投递测试」替代。
- 事件回退 e2e 需 `AMITIA_JS_MAIN_EVENT_E2E=1`（默认 skip，避免 CI 强依赖本地插件宿主）。

## 5. 残余与风险（不隐瞒）

### 5.1 BLOCKED：多角色模式选中的非默认角色未被 Core 实际采用（reminder 核心契约）

证据：`backend/cmd/server/reminder_runtime.go:189` 的 `deliver` 构造 `business.Request` 时不带 `RoleID`（Wave1/S01-02 已把基线中的 `RoleID: item.CharacterID` 删除）；`business/scheduled.go` 的 `SendScheduledMessage` 因此走 `defaultSender=true` 分支，`selectDefaultScheduledRole` 强制使用唯一默认角色。扩展创建任务时的 `characterId=候选角色` 只影响授权 scope 与通知元数据，不改变真实生成身份。因此验收「多角色模式只有授权角色可发且每次触发一个结果」在“实际发送 Scope”层面未达成；默认模式与单结果、不广播已成立。

建议最小改法（未落盘，超出本人边界）：在 `deliver` 中对 `item.Kind==proactive_task && item.Source=="plugin"` 传入 `RoleID: item.CharacterID`（或新增显式 `senderRoleId` 字段），复用既有非默认路径（`sameScheduledOwner`、`ValidateRoleRevision`、checkpoint 幂等），并继续由 `authorize` 的 ScopeManager/权限校验限制只能提交已授权角色。需 A/B 或主线确认后实施并重跑 S01-02 回归。

### 5.2 系统通知不可用（权限作用域缺口）

`reminder` 执行授权会对 `SystemNotification=true` 的任务追加 `ui.notify`（extension scope）要求，而 `ui.notify` 的 AllowedScopes 仅 global/session（`permission/definition.go`/`host_api/permission_mapping.go`），插件任务必然被拒。扩展因此设置 `systemNotification=false`，候选只在应用内会话产生消息，无操作系统通知。是否将 `ui.notify` 开放到 extension 作用域属宿主安全策略，未擅自修改。

### 5.3 未订阅 `message.created`

其订阅策略要求 `message.read`，该权限未在中央注册表定义，声明会使用例不可安装。已改用 `conversation.created`、`character.updated`、`workflow.completed`。若产品要求消息事件触发，需先由权限所有者补充 `message.read` 定义。

### 5.4 其他

- `deactivate` 撤销未开始候选为尽力而为：若任务正处于执行中（无历史但副作用未知），`cancel` 可能失败并仅记日志；已开始任务一律跳过，符合“先对账”，但缺少与 Core unknown 对账的直接联动。
- 扩展未加入 marketplace 发布白名单（刻意：不得自动发布/预装）；当前需用户经扩展管理器本地安装 `.amitiax`。
- `source_a_texts.go` 中 proactive 相关 Raw 语料仍注册于 textlib 目录，属内容资产而非可执行 Core 决策，未删除。
- Electron/Flutter 真机页面与完整安装/升级/卸载链路未实测（见 §4）。

## 6. S01-04 残留复核结论

- `backend/internal/psyche/` 仅剩 `appraisal/`、`budget/`，均被 `interaction/runtime_pipeline.go`、`runtime_appraisal.go`、`cmd/server/services.go` 真实消费。
- W2-C 已删的 `Replanner`/`ClaimExecution`/`NewSupersedeResolver`/`executionLeaseTracker`/`ResolveExcluding` 全仓零生产引用；本次未发现新的 psyche/interaction 后台决策残留。
- 本次清掉：`ProactivePersonalityHarassHeader`（两处）、孤立脚本 `_cleanup.py`。
- `internal/interaction/runtime_decision.go` 仍被运行时管线真实调用（`runDecision`），非死码，保留。
- 普通对话 initiative、安静时段、temporal 系统时间来源按裁定保留。

## 7. 累计正式验收

**0/46（0.00%）**。S01-06 判定为「已接入待验证（含 1 项真实 BLOCKED 验收：多角色实际发送者）」，不计入 N；S01-04 残留清理属复核，不单独计卡。
