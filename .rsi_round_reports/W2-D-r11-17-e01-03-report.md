# W2-D 报告：R11-17 历史残余证据核查 与 E01-03 失效门禁退役/改验

- 子代理：D（Wave2）
- 基线提交：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`
- 施工日期：2026-12-13
- 权威依据：《Amitia_Harness_RSI_继续开发与主动任务收敛文档_20261213》R11-17（635-641 行）、E01-03（707-715 行）、§8（746-764 行）；G00-01 基线索引；旧台账 §7.3。
- 工具链：Node `./AmitiaData/node/bin/node` v26.12.1；Go `/usr/local/go/bin/go` + `GOTOOLCHAIN=local`（backend/ 内）。
- 边界：只改 `scripts/rsi/**`、`.rsi_round_reports/**`、`docs/engineering/**` 与新增审批 JSON；未改业务源码，未 git add/commit/push/checkout/stash/pull。

## 0. 一句话结论

R11-17 的门禁漂移已按「真实行为重锚、不降断言」处理：36 个 b*-s04 探针适配 W1-F 的 fail-closed Verify 契约、前端路由冻结基线经自带审批流程重锚（psyche 迁移遗留）、20 处路由 pin 1199→1180、一批陈旧计数按实测重锚、B45 注册表元数据错位修正、routecache 白名单退役；全量 rsi Node 由开工时 295 条失败行降至 27 个失败用例，剩余失败全部可归因于**并行伙伴在途改动**（runtime_replan.go / psyche 文件删除、container_builder C01-02 拆分）或**环境状态**（本地 DB 启用集、javascript_main Skip），本条不做迎合中间态的重锚。T01-06/R11-03/R11-02 旧库清理保持 BLOCKED，已补授权与 dry-run 方案。

## 1. 实际修改与删除（完整路径、符号）

### 1.1 providerrouter Verify 契约重锚（W1-F R11-07 引入）
- 修改 36 个 `scripts/rsi/b*-s04-e2e.mjs`（b01-b18、b21、b24、b25、b27-b37、b46、b47、b50、b51）：
  - 删除内嵌 Go 探针中的 `Evidence: json.RawMessage("...")`（`VerifyRequest.Evidence` 已在 W1-F 移除）。
  - 在 `providerrouter.NewRouter(providerrouter.RouterConfig{...})` 注入
    `TrustedReceiptQuery: func(context.Context, providerrouter.Receipt) (providerrouter.ReceiptVerdict, json.RawMessage, error) { return providerrouter.ReceiptVerdictApplied, nil, nil }`，
    与生产测试 `reconcile_test.go::trustedAppliedQuery` 同口径。
  - 断言未减：仍要求 `invoked>receipted>verified`、verified replay 零重复调用/同输出、无内置 no_builtin 拒绝理由逐字保留。
- 原始报错（b02 例）：`unknown field Evidence in struct literal of type providerrouter.VerifyRequest`，`go test ./internal/extension/kernel/providerrouter [build failed]`。

### 1.2 前端路由冻结基线重锚（基线提交 psyche 迁移遗留）
- 新增 `artifacts/rsi/m01-s06-frontend-route-approval-psyche-20261213.json`（verdict=APPROVED，reason 记录基线提交 448c4abf5 的 psyche 拆分与 drift 证据，scope=front/src/router/builtinRoutes.ts）。
- 执行 `node scripts/rsi/frontend-route-guard.mjs --accept --approval artifacts/rsi/m01-s06-frontend-route-approval-psyche-20261213.json`；
  门禁自身重写 `scripts/rsi/templates/frontend-route-baseline.json`（99→98，digest `2006330c0f55…`，approvedBy 指向新审批）。
- 复跑：`PASS FRONTEND_ROUTE_SURFACE_UNCHANGED / DIGEST_MATCH / COUNT_MATCH / BASELINE_HAS_APPROVAL`，exit=0。
- 证据（重锚前）：baseline 条目 `/character/:id/:tab(life-rules|voice|psyche)` 对当前源码 `/character/:id/:tab(life-rules|voice)` + `/character/:id/extension/:extensionTab`；
  `git show d0881225c:front/src/router/builtinRoutes.ts` 为 psyche 单条，`git show 448c4abf5:...` 已是拆分（基线 JSON 未随提交更新）。

### 1.3 路由 inventory pin 与计数重锚
- 20 个 `scripts/rsi/b*-s01-matrix.mjs`：`"routes": 1199` → `"routes": 1180`；`scripts/rsi/__tests__/m03-core-inventory.test.mjs`：`inventory.routes, 1199` → `1180`。
- `scripts/rsi/b41-s01-matrix.mjs`、`b43-s01-matrix.mjs`：`EXPECTED_REGISTRATIONS = 107` → `105`；对应 `__tests__` 字面量同步；重跑 `b41-s01-matrix.mjs` 重生成 `artifacts/rsi/b-series/w6/B41-S01.json`（routeRegistrations=105）。
- `scripts/rsi/__tests__/t06-s01-hostapi-minimal.test.mjs`：`audit.registered, 97` → `96`（mappingAudit 实测 96、missing=[]、mappingOnly=13）。
- `scripts/rsi/__tests__/b48-s01-matrix.test.mjs`：`externalRoutes.length, 7` → `6`。
- `scripts/rsi/__tests__/b40-s03-candidate.test.mjs`：`table.routes.length, 92` → `91`。
- `scripts/rsi/b14-s01-matrix.mjs`：`EXPECTED_EXTERNAL_CALLER_LINES = [722]` → `[715]`（cmd/server/router.go 实测调用点 715）。
- `scripts/rsi/m17-s05-status.mjs`：`ROUTE_BASELINE_COUNT = 99` → `98`、`ROUTE_BASELINE_DIGEST` → `2006330c…`；`__tests__/m17-s05-status.test.mjs` 篡改样例 routeCount 98→97。
- `scripts/rsi/__tests__/b-series-registry.test.mjs`：`matrix.totals.anchors, 102` → `103`。
- `scripts/rsi/__tests__/m07-experiment.test.mjs`：真实插件供给 `<10` → `===10`（实测 plugins-code 8 + plugins-builtin 1 + testplugins 1；脚本自身 required=10）。

### 1.4 B45 注册表层元数据修正
- `scripts/rsi/lib/b-series.mjs` B45 元组误把 `migration/baseline.sql` 置于 worker 位、`w5` 置于第三锚点位，导致
  `B 系列六路并行切分合计 204 卡` 出现伪键 `migration/baseline.sql: 4`、`B 系列每个锚点在真实仓库存在` 报 `B45 锚点异常`。
  已改为 `['B45','聊天导入全链路退役（负向验收）','system/router.go','devicemesh/business/chat_management.go','w5','migration/baseline.sql']`。

### 1.5 routecache 退役（W1-F R11-08 删除整目录）
- `scripts/rsi/m02-admission.mjs`：`UNWIRED_ALLOWED_SITES` 清空（原 `routecache/route_cache.go|ServiceGraphInvalidError`）；
  `routeCacheWiringProblems` 增加 `existsSync(ROUTE_CACHE_ENTRY_FILE)` 前置，真实仓库缺席即不再要求旧文件接线；合成夹具（仍创建 route_cache.go）保留「少接一个 API 即点名」。
- `scripts/rsi/__tests__/m02-admission.test.mjs`：真实仓库用例改为「绑定/选择 API 只在路由包内被引用且 routecache 已退役」，新增 `existsSync(ROUTE_CACHE_ENTRY_FILE)===false` 负向断言。

### 1.6 旧台账回写
- `docs/engineering/Amitia_Harness_RSI_继续推进开发文档_20261207.md` §7.3 追加「RSI Wave2 收口轮次（2026-12-13·三）」：门禁重锚清单、旧台账「进行中/阻塞」逐条核查表（path|symbol|调用方|状态|新卡）、BLOCKED 授权与 dry-run 方案、验证命令与残余风险。

未删除任何检查项；未改业务源码。

## 2. 真实用户入口（本轮为门禁/台账，无新用户入口）

- 前端路由面：`/character/:id/:tab(life-rules|voice)` 与 `/character/:id/extension/:extensionTab`（psyche 已迁官方插件），guard 现在与源码一致。
- Core 业务路由清单：`/api/imports/*`、`/api/temporal/anchors|events|recompute|timezone-suggestion*`、`/api/config/mood-detection` 已退役，inventory 1180 与新库 baseline 对齐。
- host API：`host.import.execute` 已退役，注册方法 96 全部有权限映射。

## 3. 测试（命令、退出码、通过/失败、证据位置）

| 命令 | 结果 |
|---|---|
| `./AmitiaData/node/bin/node scripts/rsi/frontend-route-guard.mjs` | 4 PASS，exit=0（`/tmp/w2d-node-rsi-tests-final.log` 同期） |
| `./AmitiaData/node/bin/node scripts/rsi/m03-core-inventory.mjs` | go test passed=6 failed=0，exit=0 |
| `node scripts/rsi/b45-s01/s02/s03/s04` | 四卡均 exit=0 |
| `./AmitiaData/node/bin/node --test scripts/rsi/__tests__/` | tests 4519 / pass 4492 / fail 27（详见 §5；最终快照 `/tmp/w2d-node-rsi-tests-final2.log`） |
| 单点：b02-s04 / m07 / b40-s03 / t06 / b43 / b14 / b48 / m17 / b41 | 11/11、17/17、12/12、8/8、10/10、10/10、11/11、6/6、14/14 |
| m02-admission | 68 pass / 1 fail（余 1 为在途 PUBLISH_UNWIRED） |

日志：`/tmp/w2d-node-rsi-tests.log`（开工）、`/tmp/w2d-node-rsi-tests-2.log`、`/tmp/w2d-node-rsi-tests-3.log`、`/tmp/w2d-node-rsi-tests-final.log`；探针备份 `/tmp/w2d-backup/`。

## 4. 模拟边界

- b*-s04 探针的可信查询为确定性桩（返回 applied），与生产 `reconcile_test.go` 一致；生产装配尚未提供权威 TrustedReceiptQuery，故生产 Reconcile/Verify 仍 fail-closed（W1-F 结论，本轮未改变）。
- 门禁均为静态源码/契约/探针证据，不启动 Core、不读写 AmitiaData、不触碰运行中服务。
- 旧库清点为只读设计；dry-run 仅在有授权后于备份副本执行，本轮未执行任何 DROP/DELETE。

## 5. 残余与风险（不隐瞒）

1. **并行在途阻塞（非本条引入，需对应伙伴收口后复核）**：
   - `backend/internal/interaction/runtime_replan.go` 正在被删（HEAD 仍在）→ `b-series-registry` 的 B12 锚点异常与 `emptyAnchors=1`、b12-s01/s02/s03/s04 全组失败。归属 R11-15。
   - `backend/internal/psyche/{runtime,compiler,model}.go` 正在被删（HEAD 仍在）→ b11-s01 报 `缺少锚点文件 backend/internal/psyche/runtime.go / compiler.go`。归属 R11-02/S01-04。
   - `container_builder.go` 正被拆分为 `container_build_*.go`（C01-02）→ b19/b37/t01 守卫仍指向 container_builder.go 的旧装配行；期间内核多次瞬态编译失败（如 `undefined: mcp.MCPLifecycle`、`imageprovider/backgroundremoval/local` 缺失、未用 import）。
   - `container_build_release.go` 引用 `acquisition.ReleaseRegistry` 未在 `RELEASE_PUBLICATION_ALLOWED_SITES` 白名单 → m02-admission `PUBLISH_UNWIRED` 余 1 项。
2. **环境状态类**：`m00-s08-real-plugin-baseline.test.mjs` 的 `originalEnabledPlugins` 取自本地 DB，现值为 psyche 启用、dsh-compatible-host 未启用，与历史基准 artifact 不一致；需受控状态重跑基准（E01-02）。`javascript_main` 10 处 `t.Skip` 需隔离 data-root + `AMITIA_JS_MAIN_CRASH_E2E=1`（E01-01；默认套件层回退已由 P10 覆盖）。
3. **旧库清理 BLOCKED**：T01-06/R11-03/R11-02 未做任何事实迁移或表删除；所需授权与 dry-run 步骤见台账条目。
4. 开工时全量 295 条失败行主要来自 Wave1 已落地改动（Verify 契约、路由 pin、psyche/chat-import 退役）与两处基线遗留；本条完成后仅剩上述在途/环境项。若伙伴收口后仍存在同类失败，应按同一口径重锚或由所属卡退役。
5. 本条未做真机/真浏览器验证；门禁证据为静态 + 探针 + 单测。

## 6. §8 工作卡

```text
工作卡：R11-17 / E01-03（D：历史残余证据核查、失效门禁退役/改验）
状态：已接入待验证
旧卡或需求：G00-01；旧台账 §7.3「进行中/阻塞」条目；W1-A/B/F 已落地改动后的门禁漂移
实际修改与删除：
  - 36 个 scripts/rsi/b*-s04-e2e.mjs：去 VerifyRequest.Evidence，注入 TrustedReceiptQuery
  - scripts/rsi/templates/frontend-route-baseline.json 经审批重锚 99→98；新增 psyche 审批 JSON
  - 20 个 b*-s01-matrix.mjs 路由 pin 1199→1180；m03/m07/b41/b43/b48/b40/t06/b14/m17/b-series-registry 测试与常量重锚
  - scripts/rsi/lib/b-series.mjs：修正 B45 元组 worker/锚点错位
  - scripts/rsi/m02-admission.mjs(+test)：routecache 白名单与生产接线断言退役，保留负向断言
  - docs/engineering/Amitia_Harness_RSI_继续推进开发文档_20261207.md：追加核查表与 BLOCKED dry-run 方案
真实用户入口：前端 /character/:id/:tab(life-rules|voice) 与 /character/:id/extension/:extensionTab；Core 路由清单 1180；host API 96
测试：见 §3（frontend-route-guard 4 PASS、m03-core-inventory 6/6、b45 四卡 exit=0、全量 4519/4492/27）
模拟边界：可信查询为测试桩；生产 Reconcile/Verify 仍 fail-closed；门禁不启动 Core、不动数据
残余与风险：见 §5（并行在途 4 项、环境状态 2 项、旧库 BLOCKED）
累计正式验收：0/46（0.00%）
```

---

# 追加（W2-D2）：B11 psyche 迁移门禁收口与其余残余裁决

触发：W2-C 的 R11-15 已删除 `backend/internal/psyche` 顶层根包（compiler.go/compiler_test.go/model.go/runtime.go/runtime_test.go），`scripts/rsi/b11-s01..s04` 四门禁随即失效（退出码 240/241/242/243，首错 `sourceHash 目标不存在：backend/internal/psyche/compiler.go` / `runtime.go`）。按 E01-03「失效门禁退役或改验删除」流程处理，不恢复文件、不降断言。

## A. B11-S01~S04 改锚内容与证据

统一改法（四个脚本同构）：
- 常量层：删除 `PSYCHE_RUNTIME_FILE=backend/internal/psyche/runtime.go`；新增
  `PSYCHE_PLUGIN_RUNTIME_FILE=plugins-code/psyche/src/runtime/index.mjs`、`PERSONALITY_COMPILER_FILE=backend/internal/personality/compiler.go`、
  `RETIRED_PSYCHE_ROOT_FILES=[backend/internal/psyche/{compiler,runtime,model}.go]`。
- 正向守卫：把原「internal/psyche 运行时/编译器」守卫替换为
  - `backend/internal/personality/compiler.go`：`Version: "personality-compiled-v1"`、`SchemaVersion: "v1"`、`func CompilePersonalityTemplate(...)`
  - `plugins-code/psyche/src/runtime/index.mjs`：`function advance(state, appraisal, at) {`
- 负向断言：`checkAbsent` 对缺席文件静默跳过，故新增显式函数 `retiredPsycheRootProblems(root)`，任一 retired 根包文件仍在盘即报「应按 psyche 迁移删除，不得复活」；并作为独立 check（`retired-psyche-root`）。
- `sourceHash` 目标列表移除已删文件，改挂 personality/plugin 运行时，digest 随之更新（报告重跑重生成）。
- 证据行同步改写（B11-S02 由 10→11 行）；测试期望计数按真实供给重锚：
  - s01：EVIDENCE 8、SOURCE_GUARDS 9→8、ABSENT 3→2；入口扫描阈值 `entries>=180`→`>=130`（psyche 根包删除后实测 entries=133、unmapped=73、scannedFiles=15）。
  - s02：EVIDENCE 10→11、SOURCE_GUARDS 6→7；渲染 `rows=10`→`rows=11`。
  - s03：SOURCE_GUARDS 8→10。
  - s04：SOURCE_GUARDS 8→10。
- `lib/b-series.mjs` B11 条目核对：第三锚点 `psyche/` 目录仍在盘（appraisal/budget 子包保留），无需调整；未改动注册表。

退出码与结果（本机 `./AmitiaData/node/bin/node`）：
- `node scripts/rsi/b11-s01-matrix.mjs` → exit 0（problems=[]）
- `node scripts/rsi/b11-s02-contract.mjs` → exit 0（problems=[]）
- `node scripts/rsi/b11-s03-candidate.mjs` → exit 0（problems=[]）
- `node scripts/rsi/b11-s04-e2e.mjs` → exit 0（problems=[]）
- `node --test scripts/rsi/__tests__/b11-s01-matrix.test.mjs scripts/rsi/__tests__/b11-s02-contract.test.mjs scripts/rsi/__tests__/b11-s03-candidate.test.mjs scripts/rsi/__tests__/b11-s04-e2e.test.mjs` → exit 0，tests 40 / pass 40 / fail 0
- `node --test scripts/rsi/__tests__/b-series-registry.test.mjs` → exit 1，tests 17 / pass 15 / fail 2（余 2 全部因 B12 的 runtime_replan.go 仍被 R11-15 在途删除，见 C）

结论：B11「情绪与关系画像」卡本身按台账为 N/A（心理状态已迁官方插件），四门禁已从「锚定已删根包」改为「锚定 plugins-code/psyche + internal/personality，并负向锁定根包不得复活」，语义连续、断言未减。

## B. 其余残余逐条裁决（证据 + 归属）

| 残余 | 实测证据 | 裁决 | 归属 |
|---|---|---|---|
| `internal/extension/kernel/memory_adaptive_provider.go` 平行迷你路由 | `NewAdaptiveMemoryProvider` 全仓仅被自身 `memory_adaptive_provider_test.go` 引用，生产零调用方；自建 `ServiceGraphRequest` 只含 memory.search，绕过共享服务目录 | 登记为待删除项（无调用者代码必须删除）；未改业务源码 | R11-17/main 内核无调用者清理 |
| `business.MemoryTemporalMetadata.AnchorIDsJSON` + `baseline.sql` `anchor_ids_json` | Go 字段仅声明处 1 处、全仓零读写；但新库 baseline.sql:2030 仍 `anchor_ids_json TEXT NOT NULL DEFAULT '[]'` | 登记为待裁决：确认是否随统一记忆时间元数据契约保留；若退役需同步删列（旧库删列属 T01-06 授权范围） | T01-06 / R11-02 |
| `business.ScheduledActivity.Unreplied` | 声明 + `scheduled_activity.go:58 activity.Unreplied++` 只写，无任何读取/序列化消费者 | 登记为待裁决（疑似 F01 未回复降频残留） | R11-02 / F01 |
| `/api/temporal/profile`(GET/PUT)、`/api/temporal/snapshot` | 后端 router.go:13-15 保留；前端 `front/src/api/temporal/index.ts:12-26` 与 `mobile_app/lib/core/services/temporal_service.dart` 仍在调用，`TemporalSettingsView.vue` 仍消费 profile/snapshot | 保留（活 API，非死路由）；其时间来源读写待设置页按 T01-06 迁移后另行退役 | T01-06 / 前端卡 |
| `/api/temporal/diagnostics` | 后端 admin-only 路由存在；`front/src`/`mobile_app/lib` 均无消费者（仅 API 包装定义） | 登记为待裁决（管理端调试入口是否保留） | R11-02 / 管理端 |

以上均为登记项，不含源码改动；旧库数据层（anchor_ids_json 列等）在无授权前保持 BLOCKED。

## C. 全量复跑（W2-D2 时点）与失败归因

`./AmitiaData/node/bin/node --test scripts/rsi/__tests__/` → tests 4519 / pass 4492 / fail 27（日志 `/tmp/w2d-node-rsi-tests-w2d2-final.log`）。

失败全部可归因，无本条引入：
- R11-15 在途删除 `backend/internal/interaction/runtime_replan.go`（HEAD 仍在）：b-series-registry 2、b12-s01(5)/s02(1)/s03(5)/s04(4)=15，共 17。
- C01-02 在途拆分 `container_builder.go`/`rsi_orchestrator.go`（新文件 rsi_models.go 等）：b19(2)、b37(1)、t01(1)、m02-admission 2（S04 排序面、M08/M09 PUBLISH_UNWIRED 白名单指向旧文件/符号）。
- 环境状态：m00-s08-real-plugin-baseline 1（本地 DB 启用集与历史基准不一致）。
- 并发波动：clean-root 2、isolation-guard 1 在全量并发下失败，单独复跑 13/13 通过（`node --test ... clean-root isolation-guard` → exit 0）。

对照：开工时全量 295 条失败行 → 27 个失败用例，且其中 17 个集中于同一在途删除（B12）。B11 四项由失败转为 4 门禁 exit 0 + 40/40 测试通过。

## D. 本追加未做/边界

未恢复任何已删 psyche 根包文件；未改 `lib/b-series.mjs`（B11 锚点仍有效）；未改业务源码；未 git add/commit/push。B11 四门禁的报告已由各自脚本重跑重生成于 `artifacts/rsi/b-series/w2/B11-S0{1,2,3,4}.json`。

---

# 追加（W2-D3）：Wave3 落盘后全量门禁对账

触发：C01-01/C01-02 拆分落盘与 R11-15 删除重规划后的全量门禁对账；范围 E01-03。基线提交 448c4abf5，工具链 `./AmitiaData/node/bin/node`、`GOTOOLCHAIN=local go`。

## A. 逐条闭环（含命令与退出码）

| 项 | 根因（实测证据） | 处理 | 结果 |
|---|---|---|---|
| 1. `TestCoreCallInventoryMatchesGolden` | C01-01 将 `rsi_orchestrator.go` 拆为 `rsi_models.go`/`rsi_promotion.go` 等，golden 位置漂移；且路由快照已 1199→1180 | `UPDATE_GOLDEN=1 go test ./internal/extension/kernel/plugincontract -run TestCoreCallInventoryMatchesGolden` 重生成 `testdata/core-call-inventory.json`（routes 1199→1180、system 127→118、temporal 16→6） | `node scripts/rsi/m03-core-inventory.mjs` exit=0，go test passed=6 failed=0 |
| 2. T01S01 源码守卫 | `permBroker.SetTrustLevelChecker(newRepositoryPermissionTrustChecker(...))` 由 container_builder.go 迁至 `container_build_foundation.go`；`authority.MustValidate()` 仍在 builder | 守卫拆为两条：foundation（SetTrustLevelChecker）+ builder（authority.MustValidate()）；ABSENT nil 检查改指 foundation；sourceHash 增补 foundation | t01-s01 gate exit=0；测试 7/7 |
| 3. B12-S01~S04 | R11-15 删除 `interaction/runtime_replan.go`（休眠零调用），B12 台账 N/A | 新增 `scripts/rsi/lib/replan-retirement.mjs`（退役路径/孤儿符号/禁用标识/后继锚点），四卡改为负向退役验收；`lib/b-series.mjs` B12 锚点改指 `runtime_goal.go`/`runtime_pipeline.go`，标题注明「重规划休眠入口已退役」；报告重生成 | 四门禁 exit=0；`node --test scripts/rsi/__tests__/b12-*` 28/28 |
| 4. B19S01/B19S04/B37S01 源码守卫 | C01-02 装配拆分：acquisition 接线迁至 `container_build_acquisition.go`/`container_build_wiring.go`/`container_build_dispatchers.go`；UIExecutor 迁至 dispatchers | 守卫逐条改指新文件；sourceHash 增补新装配文件 | 三门禁 exit=0；b19s01 测试 14/14（SOURCE_GUARDS 8→10） |
| 5. B41S01 uiHosts flutter | W4-A 在途修改 Flutter UI，调用数 853→860→855 波动；golden 与源码复核需同点对齐 | 在 W4-A 当前落点重生成 golden（flutter calls=855/unlinked=42/distinct=28）并重跑 B41 报告 | m03 exit=0；b41 gate exit=0；测试 14/14 |
| 6. S04 排序 / M08/M09 表面族 / B 系列锚点 / 覆盖矩阵 | C01-01/C01-02 使多处生产调用点位移（rsi_models/rsi_promotion/rsi_capability/rsi_chat_ingress/container_build_* 等） | `m02-admission.mjs` 白名单按实测命中逐条改锚：TASK_RANKING、CONTRACT_HARNESS、RELEASE_PUBLICATION、CANDIDATE_CATALOG、CREATION_CHAIN、PERMISSION_REVIEW、INTENT、PROVENANCE、SETTING、INSPECT | m02-admission 68/68；b-series-registry 17/17 |

## B. M00S08 裁决（环境状态类，保持 BLOCKED，不降断言）

隔离复跑稳定复现（非并发波动）：`artifacts/rsi/m00-s08-real-plugin-baseline.json`（未跟踪，生成于 12-01 23:14）记录 `originalEnabledPlugins` 含 `com.amitia/dsh-compatible-host`、不含 `com.amitia/psyche`；而本机实时库现为 psyche 启用、dsh-compatible-host 未启用，故第三条断言 `originalEnabled(repoRoot) == data.originalEnabledPlugins` 失败。该断言把「基准运行时点」与「当前运行库状态」强绑定，在活库上不可长期稳定。

裁决：登记为 **BLOCKED（环境状态依赖）**，测试与断言原样保留，不弱化。解除条件：在受控/获批窗口执行 `node scripts/rsi/m00-s08-real-plugin-baseline.mjs` 重新采集基准（会启停项目进程并临时切换插件启用态），或经批准后用 `--restore` 刷新 restored 字段。所需授权与 dry-run 同 T01-06 条目。

## C. 最终实跑（W2-D3 时点）

- `./AmitiaData/node/bin/node --test scripts/rsi/__tests__/` → tests 4506 / pass 4505 / fail 1（唯一失败为 B 节 M00S08 环境项）。
- `node scripts/rsi/m03-core-inventory.mjs` → exit=0（passed=6 failed=0）。
- `node scripts/rsi/frontend-route-guard.mjs` → exit=0（4/4 PASS）。
- 定向门禁全 exit=0：t01-s01、b12-s01/s02/s03/s04、b19-s01/s04、b37-s01、b41-s01、b45-s01/s02/s03/s04。
- b-series-registry 17/17；m02-admission 68/68；b12-* 28/28；b41 14/14。

## D. 残余与风险

1. **W4-A 在途敏感**：B41S01 与 core-call-inventory golden 均随 Flutter 调用点变化。本轮在 W4-A 某落点对齐通过；若其继续改动 flutter 历史 UI，需要再次 `UPDATE_GOLDEN=1` 重生成 golden、重跑 `b41-s01-matrix.mjs`，并复跑 m03。本条未触碰 W4-A 的 reminder_runtime/flutter 文件。
2. **M00S08** 保持 BLOCKED（见 B）。
3. C01-02 新装配文件目前仍为工作树未跟踪文件；本条仅改 scripts/rsi 锚点，未改业务源码，未 git add/commit/push。

---

# 追加（W2-D4）：W4-A 收口后的最终对齐

触发：W4-A 的 Flutter 历史 UI 改动已落盘，需重新对齐 b41 uiHosts golden。

## 最终计数与结果

- `UPDATE_GOLDEN=1 go test ./internal/extension/kernel/plugincontract -run TestCoreCallInventoryMatchesGolden` → exit=0；golden `routes=1180`，uiHosts：web files=181 calls=852 linked=770 prefixes=65 unlinked=17（paths=17）；flutter files=100 calls=855 linked=770 prefixes=43 unlinked=42（paths=28）。
- `node scripts/rsi/m03-core-inventory.mjs` → exit=0（passed=6 failed=0）。
- B41 全部门禁：`b41-s01-matrix`/`b41-s02-contract`/`b41-s03-candidate`/`b41-s04-e2e` 均 exit=0。
- `node --test scripts/rsi/__tests__/b41-*` → tests 48 / pass 48 / fail 0，exit=0。
- 全量 `node --test scripts/rsi/__tests__/` → tests 4506 / pass 4505 / fail 1（仍为 M00S08 环境状态项，见 W2-D3 §B）。

结论：W4-A 收口后 b41 golden 已稳定对齐（855/42/28），B41 四门禁与 48 条测试全部通过；全仓仅剩 M00S08 一项已书面裁决的环境 BLOCKED。
