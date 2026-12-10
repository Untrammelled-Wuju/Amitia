# R10-03 仍需环境残余项跟进（Electron 首屏 / Web §6 十档 / Core provenance）

生成时间：2026-12-10 17:13 (+0800)
执行角色：RSI 收口子代理
范围：仅处理 R10-03 阻塞清单中「仍需环境」的 3 项（Electron 首屏 smoke、Web §6 十档真实插件、Core provenance 复核）。
环境：macOS；Node v26.12.1（`AmitiaData/node/bin/node`）；Electron v43.0.0；git HEAD `b23eba86`。
约束遵守：未改 backend/mobile_app/front/desktop/src/scripts 源码，未改台账文档，未执行 git pull/push/commit；允许范围内写入了 `.rsi_round_reports/**`、`artifacts/rsi/**`、`desktop/dist/**`（构建产物）与 `.rsi_tmp_evidence/r1003-env/**`。

## 0. 结论速览

| 项 | 结论 |
|---|---|
| 1 Electron 首屏 smoke | **完成**。tsc `--noEmit` EXIT 0；按 package.json 构建链重建 `desktop/dist`（EXIT 0，含 verify-renderer-build / verify-desktop-pet-package PASSED）；`renderer-smoke` 与 `desktop-pet-electron-smoke` 均 PASS（EXIT 0）。 |
| 2 Web §6 十档真实插件 | **完成（附条件）**。从仓库内真实包来源临时装配至 12 个唯一 `.amitiax`，官方 `scripts/rsi/perf/web-perf-matrix.mjs` 跑出 0/1/3/5/10 全五档 `measured-real-metadata`（vitest 28/28）；测量后已还原 `plugin/` 为原 7 包。 |
| 3 Core provenance 复核 | **部分完成 + 打包级 BLOCKED**。Core 产物 SHA 与构建 stamp 一致（PASS）；但当前工作树冻结门失败，无法重算 source gate，打包级校验不可复跑（缺发布产物 + manifest 滞后）。 |

## 1. Electron 首屏 smoke（完成）

### 1.1 前置：desktop 现有 dist 早于未提交改动

快照时 `desktop/dist/renderer` 构建于 2026-11-30 17:10，而 `desktop/src` 存在晚于它的未提交改动（`main/clipboard-bridge.ts`、`main/ui-host-sse.ts`、`main/device-mesh/host-target.ts` 等）。要得到有效首屏证据必须先重建生产产物。

### 1.2 类型检查

```
$ cd desktop && PATH="/Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin:$PATH" \
    ./node_modules/.bin/tsc -p tsconfig.json --noEmit
TSC_EXIT=0
```

### 1.3 构建链（按 package.json 的 build 脚本逐段执行）

`package.json` 的 `build` 为 `tsc -p tsconfig.json && vite build && node scripts/copy-static-assets.mjs && node scripts/verify-renderer-build.mjs && node scripts/verify-desktop-pet-package.mjs`。执行时发现 `AmitiaData/node/bin/npm` 自身损坏（`Error: Cannot find module '../lib/cli.js'`），故改用项目本地 Node 逐段执行同一条构建链，未修改任何脚本或配置：

```
$ node ./node_modules/typescript/bin/tsc -p tsconfig.json   → TSC_EMIT_OK
$ node node_modules/vite/bin/vite.js build                  → VITE_EXIT=0
$ node scripts/copy-static-assets.mjs                       → COPY_EXIT=0
$ node scripts/verify-renderer-build.mjs                    → [verify-renderer-build] PASSED
$ node scripts/verify-desktop-pet-package.mjs               → [verify-desktop-pet-package] PASSED
```

重建后产物时间：`desktop/dist/main/index.cjs` 与 `desktop/dist/preload/index.cjs` = 2026-12-10 17:05:55，`desktop/dist/renderer` = 2026-12-10 17:06:02（含 `index.html`/`pet.html`/`splash.html`/`core-error.html`/`assets`）。

### 1.4 smoke（GUI 会话可用，实测通过）

```
$ ./node_modules/.bin/electron scripts/renderer-smoke.cjs
[renderer-smoke] PASSED: production renderer mounted
SMOKE_EXIT=0

$ ./node_modules/.bin/electron scripts/desktop-pet-electron-smoke.cjs
[desktop-pet-electron-smoke] PASS: real Package V1 -> RuntimeReady -> first frame -> action switch/completion -> hit mask -> click/drag -> renderer reload recovery verified
PET_SMOKE_EXIT=0
```

即：上轮「需 GUI 会话」的阻塞已不存在，renderer 首屏与 pet 两条 smoke 均在**当前源码对应的重建 dist** 上通过。

### 1.5 证据

- 日志：`.rsi_tmp_evidence/r1003-env/{r1003-desktop-build.log,r1003-vite.log,r1003-renderer-smoke.log,pet-smoke.log}`
- 构建产物：`desktop/dist/**`（构建输出，已允许修改）

## 2. Web §6 十档真实插件（完成，附条件）

### 2.1 缺口与来源排查

`scripts/rsi/perf/provenance.mjs` 的 `discoverRealPackages()` 只递归扫描仓库根 `plugin/` 下的 `.amitiax`，按文件名去版本取唯一 id。实测 `plugin/` 只有 **7** 个唯一 id：`amitia-dsh-compatible-host`、`amitia-emote`、`amitia-lifestyle`、`amitia-plugin-market`、`com.amitia.channel-qq`、`com.amitia.channel-qq-personal`、`com.amitia.channel-wechat`，因此 tier 10 必然 `blocked`。

全仓 `.amitiax` 清单排查（解析每个包 manifest 的 `plugin.id`）结果：其余大量文件都是上述 7 个 id 的多版本副本（`AmitiaData/bundled-plugins`、`AmitiaData/extensions-v2/artifacts/sha256`、各 QA 工件目录）；唯一新增的真实包来源是 **agent-identity 系列 5 个**：

| 文件（源） | manifest id |
|---|---|
| `artifacts/qa-20261112-fifth/isolated/bundled-plugins/agent-identities/browser-profile-1.0.0.amitiax` | `com.amitia.agent-identity-browser-profile` |
| 同目录 `calendar-1.0.0.amitiax` | `com.amitia.agent-identity-calendar` |
| 同目录 `email-1.0.0.amitiax` | `com.amitia.agent-identity-email` |
| 同目录 `phone-1.0.0.amitiax` | `com.amitia.agent-identity-phone` |
| 同目录 `wallet-1.0.0.amitiax` | `com.amitia.agent-identity-wallet` |

这 5 个包未引入任何新依赖，均来自仓库内既有工件（同源副本亦见于 `artifacts/qa-20261119/desktop-data/bundled-plugins/agent-identities/`）。

### 2.2 临时装配与复跑

`plugin/` 为 gitignore 的包缓存（`git check-ignore plugin` 命中，`git ls-files plugin` 为空）。为让官方 harness 看到 ≥10 个真实包，临时把 5 个 agent-identity 包以规范文件名复制进 `plugin/`（唯一 id 达到 **12**），跑完官方脚本后立即删除、还原为 7。复制件留档于 `.rsi_tmp_evidence/r1003-env/staged-packages/`。

单跑真实插件用例：

```
$ cd front && PATH="…/AmitiaData/node/bin:$PATH" node node_modules/vitest/vitest.mjs run src/__tests__/r08RealPluginPerf.test.ts
 Test Files  1 passed (1)
      Tests  1 passed (1)
EXIT=0
```

官方矩阵脚本：

```
$ cd /Users/untrammelled/Desktop/Project/U-AI && PATH="…/AmitiaData/node/bin:$PATH" node scripts/rsi/perf/web-perf-matrix.mjs
MATRIX_EXIT=0
{
  "output": ".../artifacts/rsi/r08-05/web-perf-matrix.json",
  "vitest": { "passed": 28, "total": 28, "failed": 0 },
  "metrics": 19,
  "diskUniquePackages": 12
}
```

五档结果（取自 `artifacts/rsi/r08-05/web-real-plugin-perf.json`，均由官方 vitest 用例写出）：

| tier | kind | descriptors | planMs | sliceMs | navigationAverageUs | blockedReason |
|---:|---|---:|---:|---:|---:|---|
| 0 | measured-real-metadata | 0 | 0.009 | 0.0226 | 0.667 | null |
| 1 | measured-real-metadata | 3 | 0.127 | 0.0027 | 0.611 | null |
| 3 | measured-real-metadata | 15 | 0.05 | 0.0024 | 0.292 | null |
| 5 | measured-real-metadata | 25 | 0.029 | 0.002 | 0.288 | null |
| 10 | measured-real-metadata | 27 | 0.028 | 0.003 | 2.863 | null |

（上表为 `web-perf-matrix.mjs` 这次运行的最终落盘值；此前单跑用例的数值略有出入，如 tier 10 planMs 0.021、navigationAverageUs 0.933，属同机时序噪声，两个原始日志均在证据目录。）

`web-perf-matrix.json` 中 `realPackage.plan` 档位为 `[0,1,3,5,10]`，全部 `measured-real-metadata`。

### 2.3 还原与复现口径

```
$ rm -f plugin/com.amitia.agent-identity-*.amitiax
unique_ids_after_restore 7
['amitia-dsh-compatible-host','amitia-emote','amitia-lifestyle','amitia-plugin-market',
 'com.amitia.channel-qq','com.amitia.channel-qq-personal','com.amitia.channel-wechat']
```

因此**直接重跑官方脚本会回到 7 包 / tier 10 = blocked**。复现十档测量需先执行 §2.2 的临时装配（命令与留档副本均已给出）。若需永久性十档基线，应由主线裁决是否把这 5 个 agent-identity 包正式纳入 `plugin/` 或提供官方 fixture 集；本代理按授权未持久改动 `plugin/`。

### 2.4 证据

- 脚本日志：`.rsi_tmp_evidence/r1003-env/web-perf-matrix.log`、`.rsi_tmp_evidence/r1003-env/r1003-r08-single.log`
- 产物：`artifacts/rsi/r08-05/web-real-plugin-perf.json`、`artifacts/rsi/r08-05/web-perf-matrix.json`
- 临时包留档：`.rsi_tmp_evidence/r1003-env/staged-packages/*.amitiax`

## 3. Core provenance 复核（部分完成 + 打包级 BLOCKED）

### 3.1 定位到的既有检查入口

| 入口 | 作用 |
|---|---|
| `scripts/build-freeze-scope.mjs --verify` / `scripts/lib/freeze-scope.mjs#computeFreezeSourceGateHash` | 以当前工作树为 canonical 校验 `DESKTOP_PET_FINALIZATION_SHA256SUMS.txt`，并据此计算 source gate 哈希 |
| `desktop/scripts/build-amitiacore.mjs` | 从 `./cmd/server` 构建 Core，写 `resources/core/.amitiacore-build.json`（`CORE_BUILD_SHA256` + `CORE_SOURCE_GATE_SHA256`），构建前后各算一次 source gate，不一致即失败 |
| `desktop/scripts/release-integrity.mjs --pre-build` | 打包前门禁：freeze manifest 校验 + source gate |
| `desktop/scripts/verify-packaged-core.mjs [unpackedDir]` | 比对打包内 Core SHA 与 stamp，并重算 source gate |
| `LATEST_RELEASE_GATE_REPORT.md` | 2026-11-22 旧 PASS（本轮需按当前源码复跑的对象） |

现有 stamp：`desktop/resources/core/.amitiacore-build.json`，`CORE_BUILD_SHA256=6d846e8f136cb0b0ffa209cf02036235850e6d9e37dcaf8527053a3c9d74827c`，`CORE_SOURCE_GATE_SHA256=03f2ae65022b1c3298b6fad54472b91a359d98c20a41f7c0a27ec0ad37dc0b81`，`CORE_COMMIT=8f6d434d`，构建时间 2026-12-06T16:01:52Z。

### 3.2 复跑结果（真实输出）

（a）Core 产物 ↔ 构建 stamp：**PASS**

```
$ shasum -a 256 desktop/resources/core/AmitiaCore desktop/resources/core/macos-arm64/AmitiaCore
6d846e8f136cb0b0ffa209cf02036235850e6d9e37dcaf8527053a3c9d74827c  desktop/resources/core/AmitiaCore
6d846e8f136cb0b0ffa209cf02036235850e6d9e37dcaf8527053a3c9d74827c  desktop/resources/core/macos-arm64/AmitiaCore
$ stamp.CORE_BUILD_SHA256 = 6d846e8f…d74827c   （一致）
```

（b）当前工作树 source gate：**与 stamp 不一致**。官方 `computeFreezeSourceGateHash()` 因 manifest 偏差直接抛错；用最小临时脚本 `.rsi_tmp_evidence/r1003-env/source-gate-current.mjs`（复用 `collectFreezeEntries`/`serializeFreezeEntries`，只做哈希不做校验）算出：

```
{ "entries": 12575, "sourceGateHash": "e709d053fd45eec217c4b02d497720c7e7ba292ae03abb108c12c15455a4866a" }
```

与 stamp 的 `03f2ae65…` 不同，即**当前工作树不是产出该 Core 的冻结源码**（在建的 RSI/B 域改动未回写冻结清单）。

（c）官方 `--verify`：**FAIL**（时点快照）

```
$ node scripts/build-freeze-scope.mjs --verify
[freeze-scope] FAILED: Error: freeze manifest does not match canonical scope (expected=12575, actual=12446)
FREEZE_EXIT=1
计数：MISSING_FROM_MANIFEST=165，EXTRA_IN_MANIFEST=36，SHA_MISMATCH=289
```

（d）`release-integrity.mjs --pre-build`：**FAIL**

```
[release-integrity] FAILED: freeze manifest does not match canonical scope (expected=12575, actual=12446)
PREBUILD_EXIT=1
```

（e）`verify-packaged-core.mjs`（默认 `release/win-unpacked`）：**FAIL**，且尚未走到打包 hash 比较即被同一 freeze 错误阻断：

```
[verify-packaged-core] FAILED: freeze manifest does not match canonical scope (expected=12575, actual=12446)
VPC_EXIT=1
$ ls -d desktop/release desktop/release-ci
ls: desktop/release: No such file or directory
ls: desktop/release-ci: No such file or directory
```

（f）「底模未训练」：**无专用自动检查入口**。全仓检索不到「底模」以外的训练/微调管线：`grep -rniE "train|finetune|fine-tune|lora"` 在 `backend/cmd/server/rsi_*.go`、`scripts/rsi/m0*` 仅命中 `ExplorationEvidence`/`parse database model` 等假阳性；无 `TrainingJob`/LoRA/SFT 代码。该完成条件目前只有设计层表述（台账第 112 行「保持底模固定作为推理服务，不进入模型训练」），缺乏可执行断言。

### 3.3 判定与所需环境

- 「Core 不被运行时自改」的已有机械证据是 Core 构建 stamp 与产物 SHA 一致（本轮 PASS）；但「打包级」provenance（当前源码 ↔ stamp source gate ↔ 打包内 Core）**不可复跑**，需同时满足：① 在建设定并提交/收敛；② 主线执行 `node scripts/build-freeze-scope.mjs --write` 重建 manifest 且 `--verify` EXIT 0；③ 重新执行 `node desktop/scripts/build-amitiacore.mjs` 生成新 stamp；④ 有打包产物目录（`desktop/release*/win-unpacked` 或 `release-ci/...`）供 `verify-packaged-core.mjs` 使用。
- 「底模未训练」若要证据化，需新增一个专门检查入口（本代理未获授权新增生产检查脚本）；当前只能作为设计不变量引用。

### 3.4 证据

- 日志：`.rsi_tmp_evidence/r1003-env/{freeze-verify.log,prebuild.log,verify-packaged-core.log,source-gate-current.json}`
- 临时脚本：`.rsi_tmp_evidence/r1003-env/source-gate-current.mjs`
- 参照：`desktop/resources/core/.amitiacore-build.json`、`LATEST_RELEASE_GATE_REPORT.md`

## 4. 本轮改动面

新增/更新仅限：本报告 `.rsi_round_reports/R10-03-env-followup.md`；`artifacts/rsi/r08-05/{web-perf-matrix.json,web-real-plugin-perf.json}`（官方脚本重生成）；`desktop/dist/**`（构建产物重建，属允许范围）；`.rsi_tmp_evidence/r1003-env/**`（日志、临时脚本、临时包留档）。`plugin/` 临时增删已还原（净变化为零）。未改任何生产源码、台账文档，未改测试阈值，未执行 git pull/push/commit。

## 5. 仍 BLOCKED 项与所需环境（精确）

1. **打包级 Core provenance**：需改动收敛 → 主线 `--write` 重建 freeze manifest → `--verify` EXIT 0 → `build-amitiacore.mjs` → 打包产物 → `verify-packaged-core.mjs`。当前缺 release/unpacked 产物，且 manifest 滞后。
2. **「底模未训练」证据化**：缺专用检查入口；需主线决定是为其新增断言脚本还是仅作设计不变量引用。
3. **Web 十档的持久基线**：`plugin/` 已还原为 7 包；如需常态十档，需主线将 agent-identity 5 包正式纳入 `plugin/` 或提供官方 fixture 集。临时装配与留档已可复现单次测量。

## 6. 证据文件索引

- 报告：`/Users/untrammelled/Desktop/Project/U-AI/.rsi_round_reports/R10-03-env-followup.md`
- 性能产物：`artifacts/rsi/r08-05/web-real-plugin-perf.json`、`artifacts/rsi/r08-05/web-perf-matrix.json`
- 日志/脚本：`.rsi_tmp_evidence/r1003-env/`（freeze-verify.log、prebuild.log、verify-packaged-core.log、source-gate-current.{mjs,json}、web-perf-matrix.log、r1003-*.log、staged-packages/）
