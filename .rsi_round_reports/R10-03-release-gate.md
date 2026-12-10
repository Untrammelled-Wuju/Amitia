# R10-03 最终交付与性能/稳定回归——release gate 证据与收口判断

生成时间：2026-12-09（本地）
执行角色：RSI 回归/交付证据子代理（只读为主，未改生产代码）
卡片：R10-03 最终交付与性能/稳定回归（依赖 R10-01、R10-02、R08-05、R09-06、R09-07）
源码锚点：§6「性能、跨端与发布验收」；backend / front / mobile_app / desktop

## 0. 收口判断（先给结论）

本轮把 release gate 的可执行项全部真实跑了一遍，结果是**基础项通过、若干完成条件未满足**，因此 R10-03 **不能整卡声称「已验收 / 100%」**。定向验收口径内：Go 四项（mod verify / vet / build / 变更包 test）全绿；Web typecheck 绿、全量 vitest 有 1 个负载敏感失败（隔离复跑通过）；Flutter `test/core` 全绿但 `analyze lib/core/ui_runtime` 退出码非零（仅 warning/info）；desktop tsc + vitest 全绿；稳定性/回归场景用例复跑 79 例全 PASS。但下列硬条件仍未闭环：

1. **真实插件进程级崩溃→回退仍 BLOCKED**：`javascript_main` 的 5 个真实 node 子进程用例为 `t.Skip`（需真实子进程环境），逻辑层（providerrouter/supervisor Mock）不能替代进程级证据。
2. **真机 / CDP smoke、Electron 首屏/路由/原生回退、U18 §6 压测未执行**（无 Android/iOS 真机、无完整隔离栈、无负载器）。
3. **仓库源码冻结门禁当前不绿**：`scripts/build-freeze-scope.mjs --verify` 退出码 1（manifest 落后于在建的 RSI/B 域改动）。
4. **台账计数无法机械复算**：§7.3 声称 53/116，但其自身枚举 11+2+39=52，且「本轮新增 40」清单实际只有 39 个 ID；R00A-10 同时存在「已验收」与「阶段完成未整卡验收」两种记录。
5. **Core 不被运行时自改 / 底模未训练**：本轮未重跑打包级 provenance 校验，仅能引用 2026-11-22 的旧 PASS 报告，需以当前源码重跑确认。

结论：R10-03 状态建议记为**「施工中 / 部分阻塞」**（定向基础项通过，完成条件未满足），不得写入「已验收」。

## 1. 命令与真实输出（四栏）

环境：macOS；go1.26.1 darwin/arm64；Node v26.12.1（`AmitiaData/node/bin/node`）；Flutter 3.47.7 / Dart 3.13.5（`/usr/local/share/flutter/bin`，PATH 含 `$HOME/.cargo/bin`）。原始日志：`.rsi_tmp_evidence/r1003/{go-gate.log,go-test-targeted.log,go-scenarios.log,front.log,mobile.log,desktop.log,freeze-scope.log}`。

### 1.1 Go（backend）

| 命令 | 真实输出 | 结果 |
|---|---|---|
| `cd backend && go mod verify` | `all modules verified` | EXIT 0 |
| `go vet ./...` | 无输出 | EXIT 0 |
| `go build ./cmd/server` | 无输出 | EXIT 0 |
| `go test ./cmd/server/ ./internal/interaction/ ./internal/meta/... ./internal/extension/kernel/providerrouter/ ./internal/extension/kernel/event/ ./internal/extension/kernel/enablement/` | `ok cmd/server 156.698s`；`ok internal/interaction 4.137s`；`? internal/meta [no test files]`；`ok internal/meta/accept 4.449s`；`ok internal/meta/measure 2.495s`；`ok internal/meta/policy 3.523s`；`ok internal/meta/release 4.873s`；`ok providerrouter 3.140s`；`ok event 15.309s`；`ok enablement (cached)` | EXIT 0 |

### 1.2 Web（front，本地 Node）

| 命令 | 真实输出 | 结果 |
|---|---|---|
| `node_modules/vue-tsc/bin/vue-tsc.js --noEmit` | 无输出 | TSC_EXIT 0 |
| `node_modules/vitest/vitest.mjs run`（全量 298 文件） | `Test Files 1 failed \| 297 passed (298)`；`Tests 1 failed \| 1537 passed (1538)` | VITEST_EXIT 1 |
| 同上，单独复跑失败文件 | `Test Files 1 passed (1)`；`Tests 17 passed (17)`（Duration 685ms） | PASS |

失败用例原文：`FAIL src/__tests__/pluginCatalogBench.test.ts > 插件规模基准 > 基准报告同时记录 SLO 与真实插件阻塞`，断言 `expect(emptyReport.slo.slice).toBe(true)` 收到 false（`src/ui-runtime/pluginCatalogBench.ts` 中 `SLO.maxSliceMs = 2`，`slo.slice` 要求全部档位 `sliceMs <= 2ms`）。该失败发生在本轮 Go 整包测试、Flutter 全量测试并发的窗口内；隔离复跑 17/17 通过，判定为**并行负载下的时序抖动（flaky）**，非稳定可复现回归。注意该文件本身亦处于未提交修改状态（`git status` 显示 `M front/src/__tests__/pluginCatalogBench.test.ts`），不能排除同为其他子代理在建改动所致。

### 1.3 Flutter（mobile_app）

| 命令 | 真实输出 | 结果 |
|---|---|---|
| `flutter analyze lib/core/ui_runtime` | `24 issues found` = 6 warning + 18 info，无 error；典型：`mobile_conversation_projection.dart:192 unnecessary_null_comparison`、`mobile_dynamic_runtime.dart:467 unused_element _requiredText`、`ui_icon_registry.dart:24/30/31/32 non_const_argument_for_const_parameter`、多处 `avoid_print` | ANALYZE_EXIT 1 |
| `flutter test test/core`（151 个测试文件） | `All tests passed!`（`01:01 +1130`） | FLUTTER_TEST_EXIT 0 |

说明：analyze 退出码非零来自既有 warning/info（含一个未引用私有字段 `_requiredText`，与用户「删除无用代码」偏好相关，属独立瑕疵，本轮未改）。`flutter test` 启动时出现 `File modified during build. Build must be rerun.`，为构建期文件变动提示，最终测试全通过。

### 1.4 desktop

| 命令 | 真实输出 | 结果 |
|---|---|---|
| `node_modules/typescript/bin/tsc -p tsconfig.json --noEmit` | 无输出 | TSC_EXIT 0 |
| `node_modules/vitest/vitest.mjs run` | `Test Files 57 passed \| 1 skipped (58)`；`Tests 478 passed \| 1 skipped (479)` | VITEST_EXIT 0 |

### 1.5 仓库规则：源码冻结门禁（§6「按实际发布范围执行仓库规则」）

| 命令 | 真实输出 | 结果 |
|---|---|---|
| `node scripts/build-freeze-scope.mjs --verify` | `[freeze-scope] FAILED: freeze manifest does not match canonical scope (expected=12567, actual=12446)`；`MISSING_FROM_MANIFEST` 154 条（含 `backend/cmd/server/rsi_capability_catalog.go`、`mesh_cross_device_router.go` 等新建 RSI 文件）；`SHA_MISMATCH` 277 条（含 `backend/cmd/server/rsi_*.go` 与 `scripts/rsi/*`） | EXIT 1 |

判定：该门禁在当前工作树**不绿**，成因是在建的 RSI/B 域改动尚未回写冻结清单（manifest 滞后），不是某个测试失败；按约束本轮未改 `scripts/**` 与 manifest。发布前必须由主线在改动收敛后重建冻结清单并复跑。

## 2. 稳定性 / 回归场景复核（引用既有用例复跑）

统一命令前缀 `cd backend && go test ... -count=1 -v`。命中数按日志 `--- PASS:` 计。

| 场景（卡片/台账出处） | 用例 | 命中 | 结果 |
|---|---|---|---|
| 真实插件崩溃→回退（逻辑层，R07-01/04） | providerrouter `FallbackChain*` 9 + `R0704*` 5 | 14 | PASS（ok 0.541s） |
| 资源治理/前台让路/崩溃不泄漏（R08-04） | runtime_supervisor `P08ColdPool*` 2 + `R0804*` 9（含 `PluginCrashDoesNotLeakHostQuota`、`ForegroundPriorityAndBackgroundYield`、`ForegroundActivationGrace`） | 11 | PASS（ok 1.248s） |
| 队列有界/用户抢占（Perf-C/R08-04） | task_runtime `BoundedQueue*` 14（含 `UserPreemptsExperiment`、`PressureAndShed`） | 14 | PASS（ok 0.612s） |
| 两端统筹（R09-06 CrossDeviceGate） | devicemesh `CrossDeviceGate*` 7 | 7 | PASS（ok 0.829s） |
| 调度租约/前台让路/安全取消（R02-03） | cmd/server `TestRSIR02*` 12 + business `Foreground*` 2 | 14 | PASS（cmd/server 子集 ok 5.406s；business ok 1.665s） |
| 重启恢复（R04-05） | cmd/server `TestRSIRestart*` 8 | 8 | PASS |
| 长期任务/下一轮/元策略（R02-02/R06-01/R06-02/R06-03） | `TestRSIR02LongTerm*/Materializes/Paused` 3、`TestRSINextRoundStop*` 5、`TestRSINextRound*` 5、`TestClassifyNextRoundStop*` 2、`TestRSIR0603*` 4 | 19 | PASS |
| **真实插件进程级崩溃→回退** | javascript_main `TestPluginHostStart/Stop/MarkCrashed`、`TestRuntimeFactoryCreate/StopAll` | **SKIP ×5** | **BLOCKED**（`requires real node subprocess environment`） |

合计场景复跑 **79 例 PASS**（providerrouter 14 + runtime_supervisor 11 + task_runtime 14 + devicemesh 7 + cmd/server 29 + interaction 2 + business 2，其中 cmd/server 子集 29 含 R02/重启/下一轮），外加 `TestRSIR0603*` 4 例单独复跑 PASS。真实进程级崩溃回退仍为 SKIP，与 `.rsi_round_reports/F-p10.md` §3.4/§6.3 的 BLOCKED 结论一致。

## 3. 一致性核对（台账 §7.3）

### 3.1 「已验收 53/116」

按 §7.3 文本逐块解析（取每张卡最后一次出现的「状态：」行）：以「已验收」结尾/开头的记录可数出 49 张；即便补上措辞为「已修正并验证」的 R00A-07、以及没有独立状态行的 R07-01/R08-01，也只有 52 张。更直接地，台账自己的算术是 **11（基线 R00-01、R00-02、R00A-01..09）＋2（补记 R07-01、R08-01）＋「本轮新增 40」**，而该 40 清单实际只列出 **39** 个不同 ID（R02-03…R10-01），故 11+2+39=**52**，与 53 相差 1。另一处「残余提醒」清单同样列 39 个 ID。

另发现两处自相矛盾：R00A-10 先有「阶段 2 进行中/整体验收待……」的阶段记录，后又出现一条「状态：已验收（带未决语义说明）」；R08-03 的状态写「阶段完成（待生产接线，不计入整卡验收）」，却又被列入「本轮新增」清单。

结论：**53/116 无法从 §7.3 现有文本机械复算为 53，最接近的可复算值为 52**；差异来源是清单标注 40 与实际 39 项、以及 R00A-10/R08-03 的状态口径不一致。建议主线在回写时统一口径后再定分子。

### 3.2 B 域状态

`artifacts/rsi/b-series/VERIFY.json` 当前为 `passed=204 failed=0 pending=0 total=204`（generatedAt 2026-12-09T14:14Z），与台账「204/204 门禁脚本全绿」一致。`MATRIX.json` 仍为 2026-12-01、`builtinDeclaration=Pending`，确为滞后，不可作当前证据。B 域复核总表（`docs/engineering/Amitia_B域覆盖复核_51域总表_20261210.md`）判定分布为 **可直接完成 40/51、附条件 11/51（B01/B02/B03/B05/B08/B21/B26/B28/B45/B50/B51）、阻塞 0**；这与台账「B01–B51 全部完成」字面一致（指复核完成，非全部入账），但台账同段「B 域 51 张三张『待复核』」一句与前后矛盾（疑为笔误），且与 B07/B12 已 N/A 收口、204/204 恢复的后续记录冲突。B07「死码保留」已在 2026-12-09 批次按 N/A 收口（ApplyBudget/SortSectionsForBudget 生产零调用，删除会破坏 prompt golden），故**不应再列为未完成项**。

### 3.3 完成条件逐条

| 完成条件 | 本轮证据 | 判定 |
|---|---|---|
| 全部有效卡验收或明确未完成 | R10-03 自身未完成（见 §0）；其余卡沿用台账 | 部分 |
| 不能带阻塞声称 100% | 本报告已显式列出阻塞 | 满足（本报告口径） |
| 实际使用与报告一致 | 未做真实整机使用；仅测试级 | 不满足（缺真机/整机） |
| Core 不被运行时自改 | 未重跑打包 provenance；仅引用旧报告 | 未本轮证据化 |
| 底模未训练 | 未涉及/未证据化 | 未本轮证据化 |
| go mod verify / vet / build + 变更包 test | 全绿 | 满足 |
| 项目指定 Node / Flutter | Node typecheck 绿、vitest 1 失败(负载)；Flutter test 绿、analyze 非零 | 部分 |
| 按实际发布范围执行仓库规则 | freeze-scope FAIL | 不满足（需主线重建清单） |

## 4. 未完成 / 阻塞清单与所需环境

1. **真实插件进程崩溃→回退**：需隔离 data-root 的完整栈 + 环境门控的真实 plugin-host 集成测试（最小方案见 F-p10 §3.4：`AmitiaData/node/bin/node` 拉起 `AmitiaData/plugin-host/dist/index.js` + invoke 即 `process.exit` 的最小 JS 插件，断言 Core 仍 Ready、默认路由可用、副作用只发生一次）。当前 5 个相关用例 SKIP。
2. **真机 / CDP smoke（含 Electron 首屏、路由、原生回退、U16 两端 smoke）**：需 Android/iOS 真机或模拟器（`adb devices` 当前为空）与 Chrome/CDP runner；本轮桌面 renderer-smoke / electron-pet-smoke 未执行（需 Electron 运行环境）。
3. **U18 §6 压测（Perf-A 0/1/3/5/10、Perf-C 事件风暴/并发、Perf-E 帧耗时）**：需隔离 data-root 完整栈、预置 ≥10 个真实 `.amitiax/.petx`、确定性本地 provider 与可复跑负载器；本轮共享栈未运行，未执行。
4. **前端基准负载敏感**：`pluginCatalogBench` 的 `maxSliceMs=2ms` 在并行全量负载下会抖动失败；需固定独占环境复跑或加宽/标注为负载敏感（改动需主线决定，本轮未动）。
5. **B 域 11 个附条件域**（B01/B02/B03/B05/B08/B21/B26/B28/B45/B50/B51）与 S04 域级陈旧期望、聚合文件 VERIFY/MATRIX 回写：需主线在改动收敛后重生成聚合与 S04 期望（本轮按约束未动 `scripts/rsi/**`）。
6. **R09-06 接线项**（SetReceiptProofVerifier / Verifier.Surfaces+Authorize / Resume(revision) 接 cmd/server 真实派发入口、回执 proof 签名方案）：台账标注属后续卡/主线，本轮未施工。
7. **源码冻结门禁**：需改动收敛后由主线重建 freeze manifest 并复跑 `--verify`。
8. **R00A-10/11/12、R01-01..05、R02-01/02、R03-01 仍是阶段完成**，按既定口径不计入整卡验收。

## 5. 残余与风险

- 本轮改动面仅新增本报告，未触碰生产代码、`scripts/rsi/**`、其他 docs/artifacts，未执行 git pull/push/commit，未改构建产物。
- front/mobile/desktop 三端当前分别有未提交改动（`git status` 三端合计 82 项），其中包含多个测试文件；因此 Web 单测失败与 Flutter「File modified during build」都可能受并行施工影响，结论已按「负载/在建」标注而非判为回归缺陷。
- 另有子代理正在改 `cmd/server/rsi_evolution_scheduler.go`、`rsi_meta.go`、`rsi_campaign_runner.go`（R06-04），本轮只读；若其在测试窗口内写入，理论上可能造成瞬时编译/行为波动，但本轮所有 Go 测试最终均通过。
- 台账计数口径不一致（§3.1）与 B 域措辞矛盾（§3.2）属于**证据质量风险**，会影响 R10-03「唯一台账」的可信度，建议优先校准。
- 性能数据方面，本轮未产生新的实测整机指标；§6 阈值对照继续沿用 F-p10（synthetic/measured-real-metadata/blocked 分类），不得引用 synthetic 证明真实整机达标。

## 6. 证据文件

- 本报告：`/Users/untrammelled/Desktop/Project/U-AI/.rsi_round_reports/R10-03-release-gate.md`
- 原始命令日志：`/Users/untrammelled/Desktop/Project/U-AI/.rsi_tmp_evidence/r1003/`（go-gate.log、go-test-targeted.log、go-scenarios.log、front.log、mobile.log、desktop.log、freeze-scope.log）
- 既有参考：`.rsi_round_reports/F-p10.md`（性能/故障抽查）、`docs/engineering/Amitia_Harness_RSI_继续推进开发文档_20261207.md`（台账，未改）、`docs/engineering/Amitia_B域覆盖复核_51域总表_20261210.md`、`LATEST_RELEASE_GATE_REPORT.md`（2026-11-22 旧 provenance PASS）
