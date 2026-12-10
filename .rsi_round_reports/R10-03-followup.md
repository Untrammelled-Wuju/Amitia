# R10-03 收口跟进（本机可执行项）——freeze manifest / B 系列聚合 / 前端基准 / Electron 首屏

生成时间：2026-12-10 15:26 (+0800)
执行角色：RSI 收口子代理
范围：仅处理 R10-03 阻塞清单中本机可执行的 4 项；未触碰 backend/**、mobile_app/**、desktop/**（除读取与运行测试）、`docs/engineering/Amitia_Harness_RSI_继续推进开发文档_20261207.md`；未执行 git pull/push/commit。
输入：`.rsi_round_reports/R10-03-release-gate.md`、开发文档 R10-03 条目（§工作卡 R10-03）。
环境：macOS；Node v26.12.1（`AmitiaData/node/bin/node`）；B 系列脚本用同一 Node。

## 0. 结论速览

| 项 | 结论 |
|---|---|
| 1 freeze manifest 偏差 | **不可安全重建，保留 BLOCKED**。脚本自身提供 `--write`/`--manifest` 重建入口，但当前工作树处于大量未提交 WIP（快照时 `git status --porcelain` 共 499 项：163 untracked / 36 deleted / 300 modified），manifest 本身与 HEAD 一致且干净；现在重建等于把在建的 RSI/B 域代码冻结成 canonical，且需改 tracked 文件，超出本代理授权。根因已分类为 160 个新增未跟踪源文件 + 36 个已删除文件仍留在 manifest + 286 个工作树已修改文件。 |
| 2 聚合台账回写 | **完成**。`b-series-matrix.mjs` 重生成 MATRIX.json（EXIT 0，51 模块/102 锚点/empty=0，旧版 empty=2）；`b-series-verify.mjs` 重生成 VERIFY.json（passed=204 failed=0 pending=0，EXIT 0）。原文件已备份。注意：MATRIX 的 `builtinDeclaration` 按工具语义在无空锚点时恒为 `Pending`，重生成不等于声明收口。 |
| 3 前端基准 flake 复核 | **通过**。负载正常时独占复跑 front 全量 vitest：298 文件 / 1538 用例全过，EXIT 0，32.04s。上轮失败确认为并发窗口抖动；本轮未改阈值、未删断言（`maxSliceMs` 仍为 2）。 |
| 4 Electron 首屏 smoke | **保持 BLOCKED**。desktop 有 `test:renderer-smoke` / `test:electron-pet-smoke`，但都需要当前源码对应的 `desktop/dist/renderer` 生产构建；现有 dist 构建于 2026-11-30，早于 desktop/src 的 5 项未提交改动，有效测量需先 `pnpm run build`（会改 desktop/**，超出本代理允许范围）。 |

## 1. freeze manifest 偏差分析

### 1.1 脚本用法与产物位置（实读）

脚本：`scripts/build-freeze-scope.mjs`，逻辑库 `scripts/lib/freeze-scope.mjs`。参数语义：

- `--verify`：以当前工作树为 canonical，与 manifest 逐条比对，不一致抛错退出 1；
- `--write` 或 `--manifest`：调用 `writeFreezeManifest()` 用当前工作树重写 manifest；
- `--list` / `--sha`：只列举路径 / 序列化哈希，不写盘；
- 无参数：打印 `Freeze scope files: <count>` 与全部条目。

manifest 固定位于仓库根：`/Users/untrammelled/Desktop/Project/U-AI/DESKTOP_PET_FINALIZATION_SHA256SUMS.txt`（常量 `FREEZE_MANIFEST_NAME = "DESKTOP_PET_FINALIZATION_SHA256SUMS.txt"`），当前 12446 行、mtime 2026-12-07 00:01。`git status --porcelain -- DESKTOP_PET_FINALIZATION_SHA256SUMS.txt` 无输出，即 manifest 与 HEAD 一致且未被修改；其最后提交为 `ecd71c68`（2026-12-07 00:14:56 +0800）。

### 1.2 真实命令与输出

```
$ node scripts/build-freeze-scope.mjs --verify
[freeze-scope] FAILED: Error: freeze manifest does not match canonical scope (expected=12570, actual=12446)
MISSING_FROM_MANIFEST: ...
EXTRA_IN_MANIFEST: ...
SHA_MISMATCH: ...
EXIT=1
```

快照时点为 2026-12-10 15:19–15:26；两次独立 `--verify` 均得到 `expected=12570, actual=12446`。用最小分析脚本（`.rsi_tmp_evidence/r1003-followup/analyze-freeze.mjs`，复用 `collectFreezeEntries`/`readFreezeManifest`，并用 `git ls-files`/`git diff HEAD` 分类）得到精确分解：

| 类别 | 数量 | 分类结果 |
|---|---|---|
| MISSING_FROM_MANIFEST | 160 | 100% `untracked-new`（存在于工作树、不在 manifest、未被 git 跟踪） |
| EXTRA_IN_MANIFEST | 36 | 100% `tracked-deleted-in-worktree`（manifest 里有、工作树已删除、HEAD 中仍跟踪） |
| SHA_MISMATCH | 286 | 100% `modified`（相对 HEAD 内容已变，manifest 仍是 HEAD 版本的哈希） |

按顶层目录分布（前三）：

- missing：backend/internal 86、backend/cmd 49、front/src 15、scripts/rsi 5、desktop/src 3、mobile_app/lib 2；
- extra：backend/internal 32、front/src 2、mobile_app/lib 2；
- changed：backend/internal 136、scripts/rsi 78、backend/cmd 27、front/src 23、mobile_app/lib 20、desktop/src 2。

明细清单：`freeze-missing.txt`（160 行，格式 `kind<TAB>path`）、`freeze-extra.txt`（36 行）、`freeze-changed.txt`（286 行），均在 `.rsi_tmp_evidence/r1003-followup/`。

### 1.3 判定与 BLOCKED 条件

与上轮 R10-03 报告的数字（expected=12567、MISSING 154、SHA_MISMATCH 277，且未提 EXTRA）不同，原因不是结论冲突，而是工作树在其他子代理并行施工下持续变化（本次同时段 `git status` 从 499 项波动）；因此该门禁数值只能作为**时点快照**引用。三类偏差全部指向同一根因：manifest 停留在 HEAD 快照，而工作树包含未收敛的 RSI/B 域新建、删除与修改。

**不执行 `--write` 的原因**：`writeFreezeManifest` 会把当前工作树（含 160 个未跟踪新文件与 286 个在建修改）写成 canonical 清单，属于「改动未收敛即冻结」，会让后续发布门禁把 WIP 当基线；且该文件是 tracked 文件，不在本代理可修改清单内。

**解除条件（需主线）**：① 本轮所有在建设定/提交完成、工作树相对目标发布提交不再漂移；② 由主线执行 `node scripts/build-freeze-scope.mjs --write` 重建 manifest；③ 复跑 `--verify` 应 EXIT 0。所需环境仅本地 Node，无额外设备依赖。

## 2. 聚合台账回写（B 系列 VERIFY/MATRIX）

### 2.1 备份

重生成前完整备份 `artifacts/rsi/b-series/`（391 个文件）到 `.rsi_tmp_evidence/r1003-followup/bseries-backup/`，并记录 `MATRIX.json`/`VERIFY.json` 原始 SHA-256（`bseries-backup-sha256.txt`）：MATRIX `af7329f7…a6a3230c`，VERIFY `0470930c…a233130`。

### 2.2 MATRIX.json（官方工具重生成）

```
$ node scripts/rsi/b-series-matrix.mjs
b-series matrix: modules=51 anchors=102 empty=0 noBuiltin=0 path=.../artifacts/rsi/b-series/MATRIX.json
MATRIX_EXIT=0
```

对照备份：旧版 `generatedAt=2026-12-01T10:15:37.973Z`、`emptyAnchors=2`；新版 `generatedAt=2026-12-10T07:20:49.106Z`、`anchors=102`、`emptyAnchors=0`。即此前滞后的两个空锚点已被新源码填上。注意工具逻辑为「仅当存在空锚点时才置 NoBuiltin/Partial，否则 Pending」，因此 51 个模块的 `builtinDeclaration` 仍全为 `Pending`；这是待逐卡 S01 声明收口的独立事项，重生成 MATRIX 不能代替。

### 2.3 VERIFY.json（官方脚本重生成）

```
$ node scripts/rsi/b-series-verify.mjs
b-series verify: passed=204 failed=0 pending=0 artifact=.../artifacts/rsi/b-series/VERIFY.json
BSERIES_EXIT=0
```

新 VERIFY 摘要：`total=204 passed=204 failed=0 pending=0 requireComplete=false generatedAt=2026-12-10T07:25:46.684Z`，与预期 204/204 一致。

### 2.4 产物差异核对

`diff -qr` 备份 vs 现状：共 206 个文件变化 = `MATRIX.json` + `VERIFY.json` + 204 个分卡 `B*-S0*.json`（各卡由官方脚本重新生成），无日志类文件之外的非预期改动。新哈希：MATRIX `97e863b6…17331a`，VERIFY `3730f28d…c43d7f`。

## 3. 前端基准 flake 复核

命令与输出：

```
$ cd front && /Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin/node node_modules/vitest/vitest.mjs run
 Test Files  298 passed (298)
      Tests  1538 passed (1538)
   Duration  32.04s
VITEST_EXIT=0
```

本次为本代理不并发启动其他重任务的独占复跑（系统 load average 约 4.4，来自其它进程，但未叠加 Go/Flutter 整包测试）。结果 298 文件全过，包括此前失败的 `src/__tests__/pluginCatalogBench.test.ts`（其所属 17 用例全过）。据此确认上轮 `slo.slice` 失败是 Go 整包测试 + Flutter 全量测试并发窗口内的时序抖动，而非稳定回归。

关于阈值：`front/src/ui-runtime/pluginCatalogBench.ts` 中 `SLO.maxSliceMs` 仍为 2，测试第 137 行 `expect(emptyReport.slo.slice).toBe(true)` 断言意图完好。`front/src/__tests__/pluginCatalogBench.test.ts` 当前确有未提交改动，但 diff 仅涉及 `realPlugins.observed/blocked` 口径（2 增 1 删），与 slice 阈值无关，且非本代理所改。**本轮不做任何阈值调整**（无失败即无修正依据），符合「不得删除断言意图」约束。

## 4. Electron 首屏 smoke 可执行性

desktop `package.json` 提供两个 smoke：`test:renderer-smoke`（`electron scripts/renderer-smoke.cjs`）与 `test:electron-pet-smoke`（`electron scripts/desktop-pet-electron-smoke.cjs`）。实读脚本与目录后判定当前不可形成有效测量：

- 两个脚本都加载 `desktop/dist/renderer` 下的生产构建（renderer-smoke 需要 `dist/renderer`，pet smoke 还需要 `dist/preload/animation-preload.cjs`）；
- `desktop/dist/renderer` 构建于 2026-11-30 17:10，而 `desktop/src` 现有 5 项未提交改动（`main/clipboard-bridge.ts`、`main/ui-host-sse.ts` 修改；`main/device-mesh/host-target.ts`、对应 test、`ui-host-navigation.test.ts` 未跟踪）晚于该构建；
- 要得到有效证据必须先在 desktop 运行 `pnpm run build`（含 vite build 写 `dist/`），这属于修改 `desktop/**` 构建产物，超出本代理「desktop 仅运行测试」的授权；且 pet smoke 还依赖打包 runtime 资源。

因此保持 **BLOCKED**。解除条件：desktop 源码改动收敛后，由获授权角色执行 `pnpm run build`，再在 macOS GUI 会话中运行 `node_modules/.bin/electron scripts/renderer-smoke.cjs`（20s 挂载超时，自带本地 API mock 与截图）。环境需求：已安装 Electron（`desktop/node_modules/.bin/electron` 存在）+ 可交互 GUI 会话，无 DISPLAY 变量依赖（原生 AppKit 窗口）。

## 5. 仍需环境 / 授权的 BLOCKED 清单

1. **freeze manifest 重建**：非环境阻塞，属流程/授权阻塞。条件：在建设定并收敛 → 主线 `--write` → `--verify` EXIT 0（本地 Node 即可）。
2. **Electron 首屏 / renderer / pet smoke**：需先重建 `desktop/dist` 生产产物（`desktop/**` 写入授权）+ macOS GUI 会话中运行 Electron smoke。
3. **真实插件进程级崩溃→回退**：需隔离 data-root 的完整栈 + 环境门控的真实 plugin-host 集成测试（`javascript_main` 5 例仍 `t.Skip`）。
4. **真机 / CDP smoke（含路由、原生回退、U16 两端 smoke）**：需 Android/iOS 真机或模拟器（`adb devices` 当前为空）与 Chrome/CDP runner。
5. **U18 §6 压测（Perf-A/C/E）**：需隔离 data-root 完整栈、≥10 个真实 `.amitiax/.petx`、确定性本地 provider 与可复跑负载器。
6. **Core 不被运行时自改 / 底模未训练**：需按当前源码重跑打包级 provenance 校验（上轮仅引用 2026-11-22 旧 PASS）。
7. **B 域声明收口（非环境）**：MATRIX 已重生成且空锚点归零，但 `builtinDeclaration` 51 域仍 Pending（工具设计使然），需逐卡 S01 声明/主线裁决；另有 11 个附条件域与 S04 陈旧期望待收口。
8. **R09-06 接线项**：SetReceiptProofVerifier / Verifier.Surfaces+Authorize / Resume(revision) 接 cmd/server 真实派发入口与回执 proof 签名方案，属后续卡/主线。

## 6. 本轮改动面与证据文件

改动仅限：`.rsi_round_reports/R10-03-followup.md`（本报告）；`artifacts/rsi/b-series/**`（仅官方脚本重生成，含 MATRIX/VERIFY/204 分卡 JSON，原件备份于 `.rsi_tmp_evidence/r1003-followup/bseries-backup/`）；`.rsi_tmp_evidence/r1003-followup/` 下新增验证脚本与日志。未改 backend/mobile_app/desktop/docs/scripts 源码，未做阈值调整，未执行 git pull/push/commit。

证据文件：

- 报告：`/Users/untrammelled/Desktop/Project/U-AI/.rsi_round_reports/R10-03-followup.md`
- 日志：`.rsi_tmp_evidence/r1003-followup/{freeze-verify.log, freeze-verify-final.log, analyze-freeze.mjs, freeze-missing.txt, freeze-extra.txt, freeze-changed.txt, b-series-matrix.log, b-series-verify.log, front-vitest.log, bseries-backup-sha256.txt, bseries-backup/}`
- 重生成产物：`artifacts/rsi/b-series/{MATRIX.json, VERIFY.json}` 及 204 个 `w*/B*-S0*.json`

## 真机 smoke 补充（2026-12-10，用户授权后执行）
- 设备：JV9LT8JB8TVKNJ65（ro.product.model=2407FRK8EC），已接入。
- 操作与结果：`adb install -r build/app/outputs/flutter-apk/app-debug.apk` → Success；`monkey -p com.amitia.amitia_app.debug -c android.intent.category.LAUNCHER 1` → 进程 pid=4196 存活；`dumpsys window` 焦点=com.amitia.amitia_app.debug/com.amitia.amitia_app.MainActivity；`logcat -b crash` 无条目；截图存 `.rsi_tmp_evidence/r1003-device/launch.png`。
- 结论：Android 真机安装/启动 smoke 通过（debug 构建；Release 签名仍按既定口径需在签名机构建）。
