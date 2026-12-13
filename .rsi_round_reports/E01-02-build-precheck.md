# E01-02 构建预检与同版本对照（W6 子代理 B）

工作卡：E01-02「最新源码同版本全端真实使用验收」
轮次：RSI Wave6，子代理 B（构建证据与一致性标识方法）
基线：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`（`feat(rsi): 角色心理状态迁移至官方插件并推进 B 系列门禁`，author date 2026-12-12T23:20:37+08:00）
时间：2026-12-13 20:30–20:40 (+0800) / 12:30–12:40Z
状态：**Web PASS / Desktop PASS / Go PASS / Android(debug APK) PASS / iOS BLOCKED**

## 0. 卡文定位说明（如实记录）

任务书给出的 `sed -n '697,708p'` 在当前工作树文档 `docs/engineering/Amitia_Harness_RSI_继续推进开发文档_20261207.md` 中实际是 R09-03/R09-04 两段，并非 E01-02 正文；全仓检索 `E01-02` 仅命中 `.rsi_round_reports/E01-03-acceptance-ledger.md`、`W2-D-r11-17-e01-03-report.md`、`G00-01-baseline-ledger-20261213.md` 与主文档 §Wave2 附录表格。本卡语义按台账口径执行：**E01-02 = 同版本（同一源码指纹）跨端构建/使用证据；手机项已按用户 2026-12-13 裁定视为通过，整卡需补齐「本次构建标识与源码一致」的可验证手段与可行端证据。** 台账所引「W5-E 预检」文件在仓库中不存在（仅 W5-A 报告存在），故本报告为第一份 E01-02 构建预检。

## 1. 环境与工具链（全部实测读取）

```text
$ cd /Users/untrammelled/Desktop/Project/U-AI
$ git rev-parse HEAD
448c4abf52bb1be2aeeb660bc790a94a448f4d0e
$ ./AmitiaData/node/bin/node --version
v26.12.1
$ /usr/local/go/bin/go version          # GOTOOLCHAIN=local
go version go1.26.1 darwin/arm64
$ /usr/local/share/flutter/bin/flutter --version
Flutter 3.47.7 • channel stable • Framework revision abaf9c5237 (9 weeks ago) 2026-10-08
Engine • hash d8a2d6c768c334d53e16277f837970ffa1e2de81
$ /usr/local/cargo/bin/rustc --version   # 注意：实际路径是 /usr/local/cargo/bin，不是 ~/.cargo/bin
rustc 1.99.1 (58cf8f9c3 2026-10-13)
$ cargo --version
cargo 1.99.1 (5f94df478 2026-08-27)
$ java -version                          # JAVA_HOME=/Library/Java/JavaVirtualMachines/temurin-17.jdk/Contents/Home
openjdk version "17.0.20.1" 2026-08-18  OpenJDK Temurin-17.0.20.1+1
$ xcodebuild -version
xcode-select: error: tool 'xcodebuild' requires Xcode, but active developer directory '/Library/Developer/CommandLineTools' is a command line tools instance
```

## 2. 源码指纹方法（同版本对照基础）

方法（可复现命令，全部只读）：

```bash
cd /Users/untrammelled/Desktop/Project/U-AI
TS=$(date -u +%Y-%m-%dT%H:%M:%SZ)
git rev-parse HEAD
git diff | shasum -a 256                 # 已跟踪文件的未提交差异（含删除）
git status --porcelain | shasum -a 256   # 工作树全量状态（含未跟踪条目名）
git ls-files --others --exclude-standard | shasum -a 256   # 未跟踪文件名清单
# 构建相关源码逐文件哈希（9184 个文件，见 §2.2）
```

### 2.1 指纹值（2026-12-13T12:30:23Z 采集）

| 项 | 值 |
|---|---|
| run_ts_utc | 2026-12-13T12:30:23Z |
| run_ts_local | 2026-12-13T20:30:23+0800 |
| head_commit | 448c4abf52bb1be2aeeb660bc790a94a448f4d0e |
| head_subject | feat(rsi): 角色心理状态迁移至官方插件并推进 B 系列门禁 |
| branch | master |
| diff_lines | 41550 |
| **diff_sha256** | **06afcfa17b1c1648caf047eb8d707e9fc1338b43e20d42ec668dddc5b7688adb** |
| diff_cached_sha256 | e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855（空，无暂存改动） |
| status_porcelain_count | 404（采集时） |
| status_porcelain_sha256 | 8c73d424dd1cf65beceb582cc37427f0547db8f742384d061da69605c5f4d878 |
| untracked_count | 92 |
| untracked_names_sha256 | 5fe56ebe460cb70287c0c1fac66c790ef9482da42442a2830f0bd5936d52cc91 |

注：`git diff` 只覆盖已跟踪文件的未提交改动；工作树另有 92 个未跟踪新文件（Wave 各轮新增源码），故补充 status/untracked 两个哈希。20:39 复核时 status 计数变为 407，增量来自并行代理（如 `artifacts/rsi/w6a-e01-01/`）写入的未跟踪文件，**tracked 差异哈希保持 06afcfa… 不变**。

### 2.2 构建相关源码逐文件哈希（补充锚点）

范围：`front/src`、`front/index.html`、`front/package.json`、`desktop/src`、`desktop/package.json`、`desktop/vite.config.ts`、`backend/**`、`mobile_app/lib`、`mobile_app/pubspec.yaml`、`mobile_app/android/app/build.gradle.kts`、`scripts/rsi`（排除 node_modules/.git）。

```text
files_hashed=9184
combined_sha256=c8663f098e4a8c46cc996cab93baded92f536c7af35834a992443c0ae1aff844
（逐文件清单：/tmp/e01-02/source-files.sha256）
```

## 3. Web 生产构建（PASS）

命令（产物写临时目录，未触碰仓库 front/dist）：

```bash
cd front
export PATH=/Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin:$PATH
./node_modules/.bin/vue-tsc --noEmit                      # vue_tsc_exit=0
./node_modules/.bin/vite build --outDir /tmp/e01-02-web --emptyOutDir
```

原始结果（`/tmp/e01-02/web-build.log`）：

```text
== web typecheck ==
vue_tsc_exit=0
== vite build ==
vite v5.4.21 building for production...
...
✓ built in 22.82s
vite_exit=0
（仅有既有 chunk >500kB 与 @vueuse #__PURE__ 注释两类警告，无错误）
```

产物指纹：

| 项 | 值 |
|---|---|
| outDir | /tmp/e01-02-web |
| build_ts_utc | 2026-12-13T12:31:50Z |
| file_count | 554 |
| total_bytes | 22,571,490 |
| manifest_sha256 | 3e49f1655f5869b52ffeb64467134d6cef46e82c87828e3b9eaab1c23273e44d |
| tarball_sha256（/tmp/e01-02-web.tar.gz） | 86e5b9a83df1761b14991136df8ca07b0fa640740fc35b9bc1b6dc407f41b637 |
| sw.js sha256 | 4b02da34cd965ac979b321212e23ad3c743ff8c921b2b762a0936d48eb9e3f44 |
| index.html 入口 | `/assets/index-CMvABkcJ.js` |

仓库内既有 `front/dist`（2026-12-11 17:15）未被修改（构建走 `--outDir`）。

## 4. Desktop 类型检查与构建（PASS，/tmp 沙盒）

### 4.1 类型检查（仓库内执行，无产物）

```bash
cd desktop
export PATH=/Users/untrammelled/Desktop/Project/U-AI/AmitiaData/node/bin:$PATH
./node_modules/.bin/tsc -p tsconfig.json --noEmit    # tsc_exit=0
```

原始日志：`/tmp/e01-02/desktop-typecheck.log`（内容即 `tsc_exit=0`）。

### 4.2 生产构建（/tmp 沙盒，避免覆盖仓库 dist）

desktop 的 `vite.config.ts` 把 renderer/main/preload 的 outDir 硬编码到 `desktop/dist/{renderer,main,preload}`，CLI `--outDir` 无法重定向 electron 插件输出。为守住「不动仓库内构建产物」，采用沙盒副本构建：

```bash
rsync -a --exclude node_modules --exclude dist --exclude build desktop/ /tmp/e01-02-desktop-build/desktop/
ln -s .../desktop/node_modules /tmp/e01-02-desktop-build/desktop/node_modules
rsync -a --exclude node_modules --exclude dist --exclude .vite front/ /tmp/e01-02-desktop-build/front/
ln -s .../front/node_modules /tmp/e01-02-desktop-build/front/node_modules
ln -s .../U-AI/tsconfig.base.json /tmp/e01-02-desktop-build/tsconfig.base.json
cd /tmp/e01-02-desktop-build/desktop && ./node_modules/.bin/vite build    # vite_exit=0
```

沙盒搭建过程中出现过两次**环境性失败**（非产品缺陷，原文保留）：

```text
① 首次（缺仓库根 tsconfig）：
Tsconfig not found /private/tmp/e01-02-desktop-build/tsconfig.base.json
② 二次（front 用符号链接导致 HTML 绝对路径）：
Error: The "fileName" or "name" properties of emitted chunks and assets must be strings that are neither absolute nor relative paths, received "../../../../Users/untrammelled/Desktop/Project/U-AI/front/index.html".
```

修复（补 tsconfig.base.json 符号链接；front 改为实体复制）后成功：

```text
dist/main/index.cjs  377.76 kB │ gzip: 100.88 kB
dist/preload/index.cjs              9.71 kB
dist/preload/animation-preload.cjs  3.50 kB
✓ built in 115ms / 8ms
vite_exit=0
```

产物指纹：

| 项 | 值 |
|---|---|
| outDir | /tmp/e01-02-desktop-build/desktop/dist |
| file_count | 666 |
| total_bytes | 21,916,782 |
| manifest_sha256 | 95d312524c7fa4f0f04b9c6052c79bc8fdbc081f454aea462add2ce65cdb8d3e |
| main/index.cjs | 25cf16d36c329fb1b7250a2cede3c503cfd88231e9ac78db6f2a4714888125b2 |
| preload/index.cjs | 95e6ab6a071d9f385351671c61ea045ae7188c0dafe05ea2d66f2b28a5dc7898 |
| renderer/index.html | 4dee80251db48d2a24b01ef8c79ac311bb8b48d4884517fcdffbfea14d2406d4 |
| renderer 入口 | `assets/main-jZJj6Tvv.js` |

仓库内 `desktop/dist/renderer/index.html`（2026-12-11 16:58）与 `front/dist/index.html`（2026-12-11 17:15）mtime 均未变化。

## 5. Go 构建（PASS）

```bash
cd backend
export PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local
go build ./...            # go_build_exit=0
go build -o /tmp/e01-02-go/server ./cmd/server                       # exit=0
go build -o /tmp/e01-02-go/admin-server ./cmd/admin-server           # exit=0
go build -o /tmp/e01-02-go/amitia-ext ./cmd/amitia-ext               # exit=0
go build -o /tmp/e01-02-go/extension-registry-keygen ./cmd/extension-registry-keygen  # exit=0
```

二进制指纹：

| 二进制 | SHA-256 |
|---|---|
| server | 02177999a24360d0906c2c53b03edf70746ee568a7f3d8fc73454429a14f65ab |
| admin-server | 739abef374118ef9ae1999295e78a9522275846add3e18daabbcd603af2af961 |
| amitia-ext | c0af433ddf0910d152ea55caee7854b96b29c3e59ad1ad982549cb36b6c705db |
| extension-registry-keygen | 6d5fd81d7b07aec2358de5cc1cd5351e9ffa53dad3e5f3e4f69dcc641a79df8d |

备注：`backend/cmd/` 下只有 `server`、`admin-server`、`amitia-ext`、`extension-registry-keygen` 四个 main 包；尝试 `./cmd/worker`、`./cmd/migrate` 返回 `stat ...: directory not found`（该布局属 between 项目，非本仓库），不影响 `go build ./...` 全绿。

## 6. Flutter/Android debug APK（PASS，实测与任务书预期相反）

任务书预期「因 runtime package 缺失失败」。实测：仓库已存在内嵌 runtime 资产 `mobile_app/android/app/src/main/assets/runtime-package/amitia-runtime-1.0.0.zip`，其 `metadata/package-index.json` 的 `sourceCommit` 与 HEAD 完全一致，Gradle 门禁校验通过后正常出包。

前置核验：

```text
HEAD=448c4abf52bb1be2aeeb660bc790a94a448f4d0e
bundled zip sourceCommit=448c4abf52bb1be2aeeb660bc790a94a448f4d0e  runtimeVersion=1.0.0
zip sha256=e05e044ba0c4bbffc0ba68a7f72cd15047a40756de5b82e9e67462511ddb8418
```

构建（未设置 FROZEN_RUNTIME_PACKAGE_PATH / AMITIA_RUNTIME_CANDIDATE_BUILD / AMITIA_ALLOW_RUNTIMELESS_APK，未做 release 签名）：

```bash
cd mobile_app
export JAVA_HOME=/Library/Java/JavaVirtualMachines/temurin-17.jdk/Contents/Home
export PATH="$HOME/.cargo/bin:/usr/local/cargo/bin:/usr/local/share/flutter/bin:$PATH"
flutter build apk --debug
```

原始结果（`/tmp/e01-02/android-build.log`）：

```text
Running Gradle task 'assembleDebug'...                         
（Gradle 输出运行时校验 JSON，关键字段：）
{
  "packageSha256": "e05e044ba0c4bbffc0ba68a7f72cd15047a40756de5b82e9e67462511ddb8418",
  "runtimeVersion": "1.0.0",
  "sourceCommit": "448c4abf52bb1be2aeeb660bc790a94a448f4d0e",
  "expectedSourceCommit": "448c4abf52bb1be2aeeb660bc790a94a448f4d0e"
}
Running Gradle task 'assembleDebug'...  15.4s
✓ Built build/app/outputs/flutter-apk/app-debug.apk
flutter_build_exit=0
```

复跑验证可复现性（`/tmp/e01-02/android-build-rerun.log`）：

```text
Running Gradle task 'assembleDebug'...  9.6s
✓ Built build/app/outputs/flutter-apk/app-debug.apk
flutter_build_exit=0
apk_sha256=6263503272c16f9539b41f06d9314e390b1266f0f7459d02dd94adf7b6561bda
```

APK 及其内嵌 runtime 指纹：

| 项 | 值 |
|---|---|
| APK | mobile_app/build/app/outputs/flutter-apk/app-debug.apk |
| 大小 | 306,883,535 bytes |
| APK SHA-256（两次独立构建一致） | 6263503272c16f9539b41f06d9314e390b1266f0f7459d02dd94adf7b6561bda |
| APK 内 assets/runtime-package/amitia-runtime-1.0.0.zip SHA-256 | e05e044ba0c4bbffc0ba68a7f72cd15047a40756de5b82e9e67462511ddb8418 |
| runtime sourceCommit | 448c4abf52bb1be2aeeb660bc790a94a448f4d0e（与 HEAD 相等） |

口径说明（不夸大）：APK 的 Dart/Flutter 层由当前工作树编译；内嵌原生 runtime 是既有的预构建资产，**本轮未从源码重新生成 arm64 runtime**（本机确实不具备重建条件，符合历史约束），其与源码的一致性由 `package-index.json.sourceCommit == HEAD` 声明、且 Gradle 在每次构建时强制校验该等值（不等即 `Embedded Runtime Package validation failed`）。若卡片要求「runtime 二进制本身也从当前源码新构建」，该项仍为不可做端；但按现有门禁设计，同版本一致性已可被机器验证。

真机状态更新：任务书假设 adb 离线，实测设备已在线：

```text
$ /usr/local/share/android-sdk/platform-tools/adb devices -l
List of devices attached
JV9LT8JB8TVKNJ65       device usb:17825792X product:rothko model:2407FRK8EC device:rothko transport_id:1
```

本轮按授权边界未执行安装/真机操作（用户已裁定手机项通过）；设备在线可作为后续真机 smoke 的可利用条件。

## 7. iOS（BLOCKED）

无条件，未尝试构建。证据：

```text
$ xcodebuild -version
xcode-select: error: tool 'xcodebuild' requires Xcode, but active developer directory '/Library/Developer/CommandLineTools' is a command line tools instance
```

即本机仅有 Command Line Tools、无 Xcode，iOS 构建/签名链不可执行；与 W3-D 记录一致。

## 8. 同版本对照表（本次构建标识 ↔ 源码指纹）

| 端 | 命令 | 结果 | 产物 SHA-256 / 关键哈希 | 对应源码指纹 |
|---|---|---|---|---|
| Web | `vue-tsc --noEmit && vite build --outDir /tmp/e01-02-web` | PASS（typecheck 0；built 22.82s） | tar 86e5b9a8…；manifest 3e49f165… | HEAD 448c4abf5 + diff 06afcfa… + tree c8663f09… |
| Desktop | `tsc -p tsconfig.json --noEmit`；`vite build`（/tmp 沙盒） | PASS（0；0） | manifest 95d31252…；main/index.cjs 25cf16d3… | 同上 |
| Go | `go build ./...`；四个 main 包 `-o /tmp/e01-02-go/*` | PASS（exit 0） | server 02177999…；admin-server 739abef3…；amitia-ext c0af433d…；keygen 6d5fd81d… | 同上（backend 源码树） |
| Android | `flutter build apk --debug` ×2 | PASS（exit 0，字节可复现） | APK 62635032…；内嵌 runtime e05e044b…（sourceCommit=HEAD） | HEAD 448c4abf5（runtime 声明并强校验）；Dart 层同 diff 06afcfa… |
| iOS | — | BLOCKED | — | 无 |

结论：**Web/Desktop/Go 三端可在本机以同一份脏工作树源码完成生产构建；Android 可在本机产出与 HEAD 声钥一致的 debug APK（内嵌 runtime 由机器校验 sourceCommit）；iOS 无条件。** 「本次构建标识与源码一致」的可验证手段为：构建前后各采一次 §2 指纹（commit+diff+status+逐文件哈希），再对各端产物取 manifest/tarball/二进制哈希，构建本身不写仓库 tracked 文件（已核验 `git diff` 哈希不变、dist mtime 不变）。

## 9. 可做端 / 阻塞端清单

**PASS（本机可复现构建证据）**：Web、Desktop（typecheck+renderer/main/preload 沙盒构建）、Go（全量编译+四个二进制）、Android debug APK（含 sourceCommit 强校验、字节可复现）。

**BLOCKED**：iOS（无 Xcode，无条件）；Android「runtime 二进制从当前源码全新重建」（本机无 arm64 重建条件，本轮依赖既有 sourceCommit 匹配资产，非新构建）；真机使用验收（本轮未安装；设备现已在线，可后续补测）。

## 10. 约束遵守与证据索引

- 未执行 git checkout/stash/commit/pull/push；未改业务源码；未改 scripts/rsi 门禁；未覆盖仓库内 tracked 或既有 dist/build 产物（Web/Desktop 均写 /tmp；Android 按官方构建路径写 ignored 的 mobile_app/build，属正常出包）。
- 构建期间仓库 `git diff | sha256` 保持 `06afcfa1…` 不变；`front/dist`、`desktop/dist` mtime 仍为 2026-12-11。
- 原始证据（/tmp）：`fingerprint.txt`、`source-manifest.txt`、`source-files.sha256`、`source-tree-hash.txt`、`web-build.log`、`web-artifact.txt`、`web-files.sha256`、`e01-02-web.tar.gz`、`desktop-typecheck.log`、`desktop-build.log`、`desktop-artifact.txt`、`desktop-files.sha256`、`go-build.log`、`go-binaries.log`、`go-binaries-extra.log`、`android-build.log`、`android-build-rerun.log`。
- 本报告为唯一新增仓库文件；并行代理的未跟踪 artifacts 写入不计入本卡证据。
