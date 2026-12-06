# D-P09-Web 轮次报告（2026-12-05）

战线：P09-03 Web RSI 面板真实状态（front）。顺带核对 P09-01 / P09-02（Web）。
执行环境：macOS；Node `/Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin/node`（v26.12.0）；Vitest v2.1.9。

## 一、结论摘要

1. P09-03 的核心缺陷已闭环：进化任务控制结果原先对任何非 unknown 状态一律 `ElMessage.success`，导致 queued（排队中）被显示为成功。现已改为由展示层纯函数推导通知类型，queued/running 为 info，failed 为 error，applied/applied_unverified（待核验）为 warning，只有 verified（completed/promoted 终局生效）才是 success。
2. 新增 `front/src/__tests__/rsiStatusPhase.test.ts`（13 例），覆盖 queued/running/failed/applied 四态映射与「queued 不得显示成功」负向断言，并覆盖控制结果提示（`campaignControlNotice`）四态。
3. 补齐后端 CampaignStatusCompleted（"completed"）→ verified 的展示映射：此前 "completed" 不在 `PHASE_MAP` 中，会退化为「状态： completed」，属真实阶段丢失；现映射为「已生效已核验」终局成功。
4. P09-01 / P09-02（Web）经源码+测试核对均已实现且有测试证据，本轮未改动其代码，仅补充证据。
5. 定向测试与类型检查全部真实通过；未启动重型构建，未触碰 backend，未杀任何进程。

## 二、变更文件清单（绝对路径）

本战线实际改动：

- `/Users/untrammelled/Desktop/Project/U-AI/front/src/views/kernel/rsi-status-phase.ts`（改，+41 行）
  新增 `paused`、`completed` 两个状态映射；新增 `RSINoticeKind`、`noticeKindForRSIStatus()`、`RSINotice`、`campaignControlNotice()`。
- `/Users/untrammelled/Desktop/Project/U-AI/front/src/views/kernel/RsiControlPanel.vue`（改）
  `handleCampaignControl` 由硬编码 `ElMessage.success` 改为 `campaignControlNotice(res.campaign.status)`；import 同步替换。
- `/Users/untrammelled/Desktop/Project/U-AI/front/src/__tests__/rsiStatusPhase.test.ts`（新，13 例）

未触碰但工作树中存在的前序/并行改动（非本战线，已原样保留）：

- `/Users/untrammelled/Desktop/Project/U-AI/front/src/views/kernel/rsi-api.ts`（工作树 +30/-7，mtime 2026-12-03；已确认其执行端点为 `${BASE}/cycle`，与后端 `/api/rsi/cycle` 一致）
- `/Users/untrammelled/Desktop/Project/U-AI/front/src/views/kernel/UpdateCenterView.vue`（工作树 +1）

校验指纹（MD5）：

- rsi-status-phase.ts = d53d1cc3576fc56ac994283700b6c432
- RsiControlPanel.vue = 0a761a67b2095bcf46ec3baec433f795
- rsiStatusPhase.test.ts = 99865130cfe1e4d9d8a0f97c7d25ef1c

## 三、四态 Mock 与断言说明

测试直接以四个规范状态字符串驱动展示层纯函数（该函数正是面板渲染与提示所调用的同一入口），不是对 mock 对象的空转断言：

| 输入状态 | presentRSIPhase | isTerminalSuccess | tagType | noticeKindForRSIStatus | campaignControlNotice |
|---|---|---|---|---|---|
| queued | queued / 排队中 | false | info | info | info「任务状态：排队中」 |
| running | running / 执行中 | false | primary | info | info「任务状态：执行中」 |
| failed | failed / 执行失败 | false | danger | error | error「任务状态：执行失败」 |
| applied | applied / 已应用待确认 | false | info | warning | warning |
| applied_unverified | applied_unverified / 已写入待核验 | false | warning | warning | warning「任务状态：已写入待核验」 |
| completed | verified / 已生效已核验 | true | success | success | success |
| verified / promoted | verified / 已晋升生效 | true | success | success | success |

负向断言（硬性条件「queued 不得显示成功」）：

- `expect(presentRSIPhase("queued").isTerminalSuccess).toBe(false)`
- `expect(presentRSIPhase("queued").tagType).not.toBe("success")`
- `expect(noticeKindForRSIStatus("queued")).not.toBe("success")`，且等于 `"info"`
- `expect(campaignControlNotice("queued").type).not.toBe("success")`，消息为「任务状态：排队中」
- 另有循环断言：canonical 四态（queued/running/failed/applied）在 `noticeKindForRSIStatus` 与 `presentRSIPhase().isTerminalSuccess` 上一律非 success。
- 未知/空/null 状态同样不得伪造成功（`""`、`undefined`、`null`、`"totally-unknown"` 均非 success）。

语义说明（诚实边界）：`applied`/`applied_unverified` 在 RSI 契约中是「已应用但未核验」，故 `isTerminalSuccess=false`、通知为 warning；真正终局成功是 `verified`（campaign `completed`/`promoted`）。因此四态里仅 `applied` 不代表 success，符合「不得把未验证当成功」的要求，而不是简单把 applied 标成 success。

## 四、命令与真实输出

1）类型检查（使用项目本地 Node）：

```
cd /Users/untrammelled/Desktop/Project/U-AI/front
PATH="/Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin:$PATH" ./node_modules/.bin/vue-tsc --noEmit
TYPECHECK_EXIT=0
```

2）定向 Vitest（P09-03 新增 + 既有回归 + P09-01/02 相关）：

```
cd /Users/untrammelled/Desktop/Project/U-AI/front
/Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run \
  src/__tests__/rsiStatusPhase.test.ts src/__tests__/promotionStatus.test.ts \
  src/__tests__/navigationCommand.test.ts src/__tests__/stylePreview.test.ts \
  src/__tests__/layoutActivation.test.ts src/__tests__/styleCommandActivation.test.ts \
  src/__tests__/appUIHost.test.ts
```

真实输出（尾部）：

```
 ✓ src/__tests__/rsiStatusPhase.test.ts (13 tests) 4ms
 ✓ src/__tests__/promotionStatus.test.ts (9 tests) 5ms
 ✓ src/__tests__/layoutActivation.test.ts (17 tests) 7ms
 ✓ src/__tests__/stylePreview.test.ts (18 tests) 8ms
 ✓ src/__tests__/navigationCommand.test.ts (2 tests) 12ms
 ✓ src/__tests__/appUIHost.test.ts (1 test) 14ms
 ✓ src/__tests__/styleCommandActivation.test.ts (8 tests) 7ms
 Test Files  7 passed (7)
      Tests  68 passed (68)
```

（过程中曾出现一次失败：初版测试断言 `noticeKindForRSIStatus("completed") === "success"`，实际因 `PHASE_MAP` 缺 `completed` 而失败；据此定位并修复了真实的阶段丢失缺陷后转绿，非压测改断言。）

## 五、P09-01 / P09-02（Web）核对结论

P09-01 普通聊天导航：已实现。

- `/Users/untrammelled/Desktop/Project/U-AI/front/src/ui-runtime/navigationCommand.ts` 的 `navigateAndConfirm()` 走白名单、只接受 app 绝对路由、拒非法路径，并以 POST `/api/extensions/ui/navigation-response` 回传 receiptId/route/error（失败也回传 error，不伪造成功）。
- `/Users/untrammelled/Desktop/Project/U-AI/front/src/ui-runtime/navigationRegistry.ts` 注册内置路由（`/chat`、`/characters`、`/memory` 等）并接入插件 `route.registry` 动态路由（含 `shadowsProtectedRoute`/`isRuntimeRouteAvailable` 校验）。
- `/Users/untrammelled/Desktop/Project/U-AI/front/src/composables/useUIHostSSE.ts` 第 451 行处理宿主 `ui.navigate` 命令并回执。
- 证据测试：`navigationCommand.test.ts`（2 例）、`appUIHost.test.ts`（1 例），均通过。

P09-02 动态布局/预览/回退：已实现。

- `/Users/untrammelled/Desktop/Project/U-AI/front/src/ui-runtime/stylePreview.ts`：`previewStyleCommand` / `diffStyleState` / `validateStyleCommand` / `commitStylePreview`（apply/reset/inspect/undo 动作，事务号绑定 undo）。
- `/Users/untrammelled/Desktop/Project/U-AI/front/src/ui-runtime/layoutActivation.ts` + `styleRuntime.ts` / `styleCommand.ts`：原子激活与回滚。
- 证据测试：`stylePreview.test.ts`（18 例）、`layoutActivation.test.ts`（17 例）、`styleCommandActivation.test.ts`（8 例），均通过。

结论：P09-01/P09-02 无缺口，本轮未改其代码，仅补证据；无需最小修复方案。

## 六、未解决 / 阻塞

1. （已解决，见第八节）原「面板缺少重试入口」已由复用既有 `POST /api/rsi/campaigns/control` 的 `action:"retry"` 收口：后端契约已确认 retry 幂等返回 queued、非法状态 422 原文拒绝；前端按钮、静默策略与错误透传均已接线并测试。
2. 测试层级说明：四态与负向断言在展示/通知决策纯函数层（`presentRSIPhase` / `noticeKindForRSIStatus` / `campaignControlNotice`），该层即面板实际调用入口；未做组件挂载级 mock（需大量 Element Plus 与 API mock）。组件接线已由 `vue-tsc --noEmit` 全量类型检查背书。
3. 运行中的实例（只读发现，未杀）：PID 39740 `AmitiaData/node .../plugin-host/dist/index.js`（运行约 10 小时）；PID 1167 妙手 Electron crashpad handler。另未发现本战线启动的 vite/后端进程。
4. 工具通道在本轮多次出现 `replay_gap` / SSH 连接关闭提示；已用新命令复核关键内容与 MD5，最终结论基于最后一次一致读取。前序 `git log -S` 触发 partial-clone 远端抓取，已停止，后续仅做本地只读查询。

## 七、建议追加到主台账的条目文本（含状态行）

- ✅ **P09-03**｜Web RSI 面板真实状态闭环（前端）｜状态：已验收｜证据：`front/src/__tests__/rsiStatusPhase.test.ts`（16 例）覆盖 queued/running/failed/applied 四态与「queued 不显示成功」负向断言、控制结果提示与 retry 决策；`campaignControlDecision` 已替换面板硬编码 `ElMessage.success`；补齐 `completed`→verified 展示映射；`vue-tsc --noEmit` 退出码 0，8 个测试文件 74 例全通过。
- ✅ **P09-03b**｜Web RSI 任务「重试」能力｜状态：已完成（复用既有 `POST /api/rsi/campaigns/control`，无需后端改动）｜证据：`shouldShowRetryAction` 仅 failed/unknown 显示；retry 命中 queued 幂等结果静默成功；422 原文经 `extractRawError` 透传；相关 3+3 例 Vitest 通过（见第八节）。
- ✅ **P09-01**｜Web 普通聊天导航｜状态：已实现，证据 `navigationCommand.ts`（白名单+回执）、`useUIHostSSE.ts:451`、`navigationCommand.test.ts`(2)/`appUIHost.test.ts`(1) 通过。
- ✅ **P09-02**｜Web 动态布局/预览/回退｜状态：已实现，证据 `stylePreview.ts`、`layoutActivation.ts`、`stylePreview.test.ts`(18)/`layoutActivation.test.ts`(17)/`styleCommandActivation.test.ts`(8) 通过。

## 八、P09-03b 收口：Web RSI 任务「重试」接线（2026-12-06 追加）

背景：上一轮遗留「面板无重试入口、后端疑缺 action」。经确认后端复用既有路由 `POST /api/rsi/campaigns/control`、body `{"campaignId":"cmp-...","action":"retry"}`，无需 backend 改动，本战线完成前端最后接线（仅改 front/**）。

### 8.1 契约落实

- 成功 200：`{campaign:{status:"queued",attempt:0,consecutiveFailures:0,...}}`。retry 对已是 queued 的 campaign 重复提交同样 200 且不改变 revision/updatedAt（幂等）。
- 失败 422：`{"error":"<原文>"}`，原文示例 `rsi campaign: cannot retry status running`（running/waiting_approval/completed/cancelled/applied_unverified/paused 均拒绝）、`rsi campaign: unsupported control action "<action>"`、`rsi campaign: control cas conflict`、`record not found`。前端一律原样透传，不包装、不改写、不替换为固定文案。

### 8.2 代码改动（绝对路径）

- `/Users/untrammelled/Desktop/Project/U-AI/front/src/views/kernel/rsi-api.ts`：`controlRSICampaign()` 的 action 联合类型扩展 `"pause" | "resume" | "cancel" | "retry"`（仅此一处类型改动；该文件另有并行/前序工作树改动，未回退）。
- `/Users/untrammelled/Desktop/Project/U-AI/front/src/views/kernel/rsi-status-phase.ts`：新增 `shouldShowRetryAction(status)`（仅 `failed`/`unknown` 为 true）与 `campaignControlDecision(action,status)`（`action==="retry" && status==="queued"` 时 `silent:true`，否则返回 `campaignControlNotice`）。
- `/Users/untrammelled/Desktop/Project/U-AI/front/src/views/kernel/RsiControlPanel.vue`：进化任务行在「取消」后新增「重试」按钮（`v-if="shouldShowRetryAction(row.status)"`，点击 `handleCampaignControl(row.id,'retry')`）；`handleCampaignControl` 的 action 类型加入 `"retry"`，成功提示改为消费 `campaignControlDecision`——queued 幂等结果不弹提示（静默成功），其余状态按真实阶段提示。
- `/Users/untrammelled/Desktop/Project/U-AI/front/src/__tests__/rsiStatusPhase.test.ts`：新增 retry 3 例。
- `/Users/untrammelled/Desktop/Project/U-AI/front/src/__tests__/rsi-api-error.test.ts`：新增 422 原文透传 2 例。

### 8.3 展示规则解释（诚实说明）

任务文案「仅在 failed 与 unknown 状态显示『重试』按钮；queued 可点击但静默成功」按如下实现：按钮只对 `failed`/`unknown` 渲染；由于后端对 queued 重复 retry 返回 200 且不变 revision，一旦出现「点击时已是 queued / 结果回到 queued」的竞态，UI 走 `silent` 分支——不弹任何提示、不当失败、也不显示成功。即 queued 不会被显示为成功，符合四态约束。

### 8.4 命令与真实输出

类型检查：

```
cd /Users/untrammelled/Desktop/Project/U-AI/front
PATH="/Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin:$PATH" ./node_modules/.bin/vue-tsc --noEmit
TYPECHECK_EXIT=0
```

定向 Vitest：

```
/Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run \
  src/__tests__/rsiStatusPhase.test.ts src/__tests__/promotionStatus.test.ts \
  src/__tests__/rsi-api-error.test.ts src/__tests__/navigationCommand.test.ts \
  src/__tests__/stylePreview.test.ts src/__tests__/layoutActivation.test.ts \
  src/__tests__/styleCommandActivation.test.ts src/__tests__/appUIHost.test.ts
```

真实输出（尾部）：

```
 ✓ src/__tests__/rsi-api-error.test.ts (3 tests) 3ms
 ✓ src/__tests__/rsiStatusPhase.test.ts (16 tests) 4ms
 ✓ src/__tests__/promotionStatus.test.ts (9 tests) 5ms
 ✓ src/__tests__/layoutActivation.test.ts (17 tests) 9ms
 ✓ src/__tests__/stylePreview.test.ts (18 tests) 6ms
 ✓ src/__tests__/appUIHost.test.ts (1 test) 21ms
 ✓ src/__tests__/navigationCommand.test.ts (2 tests) 27ms
 ✓ src/__tests__/styleCommandActivation.test.ts (8 tests) 7ms
 Test Files  8 passed (8)
      Tests  74 passed (74)
```

### 8.5 新增断言要点

- 按钮可见性负向断言：`failed`/`unknown` 为 true；`queued/running/paused/waiting_approval/completed/cancelled/applied_unverified/""/undefined/null` 均为 false。
- 幂等静默：`campaignControlDecision("retry","queued").silent === true` 且无 notice。
- 非 queued 结果不伪造成功：retry→running 为 info「任务状态：执行中」；pause→failed 为 error「任务状态：执行失败」；cancel→unknown 为 warning 且文案含「核实」。
- 422 原文透传：`extractRawError({message:"rsi campaign: cannot retry status running",code:422})` 严格等于原文，且不含「控制失败」前缀；另覆盖 unsupported action / CAS conflict / record not found。

### 8.6 剩余风险

- 组件挂载级 E2E 未做：按钮渲染与点击行为由纯函数断言 + `vue-tsc` 背书；如后续引入组件测试，可补「failed 行出现重试按钮、queued 幂等无 toast」。
- 并发提示：HTTP 422 会先被全局响应拦截器 `displayError` 以 warning 弹出一次原文，面板 `lastRawError` 再展示同一原文（既有框架行为，非本战线改写）；两处均为原文，无包装。
- 运行进程未杀：PID 39740 plugin-host、PID 1167 妙手 crashpad 仍只读保留。
