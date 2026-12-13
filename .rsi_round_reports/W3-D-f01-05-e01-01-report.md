# W3-D 报告：F01-05 频率移除后真机/回归验证 与 E01-01 吞吐性能复测

工作卡：F01-05、E01-01（Wave3 子代理 D）
状态：F01-05 **BLOCKED**（真机设备离线，非代码缺陷）；E01-01 **部分实测通过 + 部分 BLOCKED**（隔离栈环境可用；索引热查询已实测，非索引/记忆写入/并发吞吐无仓库负载器，未测量）
旧卡或需求：RSI 继续开发与主动任务收敛文档 §F01-05、§E01-01；来源 R08-05/R10-03/U18
基线：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`（工作树含 Wave1/2/3 未提交改动；本轮未做任何 git 操作）

## 一、F01-05 当前数据与主动任务端到端回归（BLOCKED）

### 1.1 阻塞证据（本机实测，2026-12-13）

```text
$ /usr/local/share/android-sdk/platform-tools/adb version
Android Debug Bridge version 1.0.41
Version 37.0.1-15733141

$ adb kill-server; adb start-server; adb devices -l
* daemon not running; starting now at tcp:5037
* daemon started successfully
List of devices attached
（空）

$ system_profiler SPUSBDataType | grep -i -E "xiaomi|redmi|2407|adb|android"
（无任何 Android USB 设备；目标 Redmi K70 至尊版 2407FRK8EC / JV9LT8JB8TVKNJ65 未接入）

$ ~/Library/Android/sdk/emulator/emulator -list-avds
（无输出：本机无可用 AVD，无法用模拟器替代）

$ grep -a "adb connect" ~/.zsh_history
（无记录：未配置过无线调试地址，无可重连目标）
```

结论：ADB 服务端正常（重启后仍为空）、USB 物理层无设备、无 AVD、无历史无线地址。按「不谎报」口径，F01-05 的「构建并安装最新 debug 包 → 真实用户回归」整链未执行，**不产生任何通过性结论**。

### 1.2 已确认的前置条件（设备恢复后可直接执行）

- debug 签名流程无需签名机构：`mobile_app/android/app/build.gradle.kts` 中 `debug` 构建类型仅 `applicationIdSuffix = ".debug"`，使用标准 debug 证书；`release` 才强制要求 `AMITIA_KEYSTORE_*` 四项输入，缺失即中止（L194-205）。因此目标包名 `com.amitia.amitia_app.debug` 可纯本机构建。
- 现有构建产物 `mobile_app/build/app/outputs/flutter-apk/app-debug.apk` 时间戳为 2026-12-12 23:58，**早于本轮工作树状态**，不能代表 Wave3 源码；必须重新构建。
- F01-01~04 的频率字段移除已由 W1-C（后端）/W1-D（Web/Flutter）落盘并自测，属本卡被测对象而非本卡施工内容。

### 1.3 待办步骤（设备上线后逐项执行并回填本节）

1. `adb devices -l` 确认 `JV9LT8JB8TVKNJ65 device`（如需授权弹窗，在手机上允许 USB 调试）。
2. `cd mobile_app && PATH="$HOME/.cargo/bin:/usr/local/share/flutter/bin:$PATH" flutter build apk --debug`。
3. `adb install -r build/app/outputs/flutter-apk/app-debug.apk`，核对包名 `com.amitia.amitia_app.debug`。
4. 真实用户回归清单（两 kind 各做一遍）：创建定时提醒（`user_reminder`）与主动消息（`proactive_task`）；编辑触发规则（重复周期/时区/结束时间/最多执行次数）并保存；暂停→恢复；立即执行；执行历史回读。
5. 断言：全表单无频率字段（0–100/每日上限/最小间隔/降频/安静时段/发送上限）；连续两次立即执行均成功且**无重复消息**；发送者=默认角色而非来源角色；系统通知与 SSE 事件正常；重启 App 后历史与任务状态一致。
6. 若发现缺陷：先登记（不改业务源码符号），附原始报错原文与复现路径。
7. 同步补 W1-H 遗留的「最新构建真机实测」与 S01-05「扩展真机安装链」（同一次设备会话完成）。

## 二、E01-01 隔离栈真实插件与吞吐性能复测

### 2.1 隔离环境可行性（实测通过）

使用既有隔离工具链创建干净数据根并启动真实 Electron+Core 栈（未触碰在线 AmitiaData，端口动态，结束后优雅关闭）：

```bash
cd /Users/untrammelled/Desktop/Project/U-AI
./AmitiaData/node/bin/node scripts/rsi/clean-root.mjs --root artifacts/rsi/w3d-e01-01/root
./AmitiaData/node/bin/node scripts/rsi/perf-probe.mjs \
  --data-root artifacts/rsi/w3d-e01-01/root \
  --label w3d-e01-01-isolated \
  --out artifacts/rsi/w3d-e01-01/probe.json --sample-seconds 20
```

结果（原始文件 `artifacts/rsi/w3d-e01-01/probe.json`、`probe.instance.log`）：启动 9526ms；健康就绪 ready=true（readyCount=8，database=ok，deployMode=desktop-local，耗时 24.9s）；进程树峰值 21 进程，RSS 峰值/均值 1952.9/1948.1 MB，CPU 均值 16.96%；内核 provider 55 个（core 47 / remote 8），运行实例 0；pet 插件 1（未启用）；空闲事件吞吐 0 次/秒（采样窗 18s）。即：**隔离 data-root 全栈在本机可真实启动与采样，E01-01 的阻塞点不是「环境不可达」，而是仓库缺少对应指标的可复用负载器/基准。**

### 2.2 索引热查询 p95（实测）

`node scripts/rsi/m05-s07-scale-bench.mjs`（内部执行 `go test -tags rsi_scale -race -count=1 -run TestScale ./internal/extension/kernel/capability`，2000 插件×5 工具=10000 描述符档）：

- 复跑门禁：`passed=6 failed=0 exit=0 race=true`（日志 `artifacts/rsi/w3d-e01-01/m05-s07-gate-rerun.log`）。
- 关键数值（全量 `TestScale` 六用例，`artifacts/rsi/w3d-e01-01/scale-bench-full.log`）：`hot p50_us=29750 p95_us=38736 p99_us=50999 max_us=57923` → **p95=38.7ms ≤ 100ms 达标**；同档单用例独占复跑（`go test -run TestScaleHotQueryLatency -v`，输出未归档）为 `p95_us=92766`，同样达标但更贴近阈值。
- 冷索引构建：register 3274ms + index 3507ms；schema_reads=0；token 恒定 1988；权限切换拒绝生效。
- 负载敏感观察（不隐瞒）：首次全量运行时曾出现 `passed=5 failed=1`、缺 `m05-s07 hot ...` 证据行（该次输出经管道截断未留存失败原文）；随后全量复跑 6/6 通过、单测独占亦通过。判定为并行负载下的时序抖动，但说明 100ms 阈值裕度不足以承诺「任意负载下稳定达标」，需独占环境复测确认。

档位覆盖：仓库基准固定 2000 档；100/500/1000 档无延迟基准脚本（`discovery_scale_test.go` 只有 100/500 的选择质量与 token 曲线，不测 p95），卡文要求的四档复测**仅完成 2000 档**。

### 2.3 未测量项（BLOCKED，附原因与最小复现命令）

1. **非索引热查询延迟（目标放宽 ≤2s）**：仓库无对应基准或断言；唯一历史数值来自 F-p10（非索引 23.7–24.0ms；`-race` 129.5ms），非本轮实测，不能充数。最小复现需新增基准：对 `capability.NewTaskSelector(registry, nil)`（不带 `WithDescriptorIndex`）在 100/500/1000/2000 档采样 200 次取 p95，命令骨架：
   `go test -tags rsi_scale -race -count=1 -run <新用例> ./internal/extension/kernel/capability`（需先在 `scale_bench_test.go` 增加用例，属增改基准，按边界未由本代理实施）。
2. **记忆写入 p95≤150ms**：全仓未找到记忆写入延迟基准/负载器（`grep "写入.*p95|write.*latency"` 无命中）；无确定性本地模型 provider 条件下的写入链路负载。需在隔离栈上定义写入入口（如 `POST /api/device-mesh/v1/business/...memory-candidates/manage` 或直接存储写入 API）并写负载脚本，当前不可执行。
3. **500 并发会话 / 1000 条消息不破坏实时聊天与 UI**：仓库无 HTTP 级并发负载生成器（`backend-perf-sample.mjs` 的 blocked 段亦自述 “no load generator or benchmark present in repo”）。需隔离栈 + 并发发消息脚本 + UI 帧耗采集，当前不可执行。
4. **`javascript_main` 10 处 `t.Skip`**：W2-D 登记需隔离 data-root + `AMITIA_JS_MAIN_CRASH_E2E=1`；本轮隔离栈虽已验证可启动，但未运行该套件（属 E01-01 定向测试范围，未纳入本轮计时）。

### 2.4 环境与证据边界

- 实测：索引热查询 p95、隔离栈启动/健康/内存/CPU/事件计数，均为本机真实执行。
- 合成/构造：2000×5 描述符为程序化生成的基准数据（既有 m05-s07 设计如此，非合成冒充整机）。
- 未执行：真实插件宿主并发压测、语音、主动任务与后台进化并发场景、真实模型对话链路。
- 磁盘卫生：隔离根内 7.6GB `bundled-plugins` 运行产物已移入废纸篓（可经 `clean-root.mjs` 复现），保留 `probe.json`、两个日志与精简 root（约 391MB）。

## 三、Wave1-3 BLOCKED / 待验证总表

口径：仅列各报告中明确标注 BLOCKED、待决、待验证收口或需外部条件的事项；「已接入待验证」为 Wave1/2 全部 46 卡的统一状态（N=0/46），不再逐卡重复。

| # | 波次 | 来源报告 | 责任卡 | 事项 | 状态 | 解锁条件 / 下一步 |
|---|------|----------|--------|------|------|--------------------|
| 1 | W1/W2 | W1-B、W1-integration、W2-D | T01-06、R11-03、R11-02 | 旧库 `temporal_anchors/events`、`temporal_profiles` 旧列、`chat_import_*` 空表的事实迁移/删除 | BLOCKED | 需备份 + dry-run + 用户明确授权；新库基线已收口，不阻塞新库验收 |
| 2 | W1 | W1-C | F01-05/T01-06 交叉 | 旧任务 `activeLevel<=0` 等隐性停用数据未做运行时守卫，迁移后可能被意外启用 | BLOCKED（随 #1） | 迁移时清点并显式禁用；需生产/运行库访问授权 |
| 3 | W1 | W1-C | T01-05/S01 交叉 | 安静策略依赖伙伴 B 的 temporal 契约；temporal 默认 23:00–07:00 硬编码未除时，未配置空间可能默认免打扰 | 待复核 | B 收口 T01-05 后联调复核 |
| 4 | W1 | W1-C | S01-02 | 跨角色回执探测要求发送角色仍在目录且启用；角色被删/禁用后重放返回 `ErrUncertainExecution` | 残余（需人工对账） | 定义对账流程或补探测降级 |
| 5 | W1 | W1-E | R11-01/06 | `verifyPromotedSkillLive` 要求 `definition.Enabled`，「升版后手动禁用即回退」边界未改 | 产品口径待确认 | 主线裁定语义后处理 |
| 6 | W1 | W1-E | R11-06 | providerrouter `makeTrustedServiceHealthFunc` 以 RuntimeID 查 Snapshot 不自洽；rollback 路径会清除用户禁用覆盖 | 残余 | 立独立卡/后续清理 |
| 7 | W1 | W1-F | R11-07/R11-08 | 生产未注入可信 `TrustedReceiptQuery`，生产 Reconcile/Verify 一律 fail-closed；空 `Scope` 放行口径 | 待接线/待裁决 | 定义权威可信查询源并装配；scope 口径需产品决策 |
| 8 | W1 | W1-G | R11-10 | `setAppSetting` fire-and-forget；`verified` 语义（存储回读 vs RuntimeConsumed）需主线明确 | 待确认 | 主在线程明确口径 |
| 9 | W1 | W1-H | R11-16 | 双设备端到端（手机↔Web↔Electron）缺第二台设备/iOS | BLOCKED | 提供第二台设备与 iOS 环境 |
| 10 | W1 | W1-H | R11-16 | 最新构建真机实测（`adb devices` 为空） | BLOCKED | 同 F01-05 设备上线后补测 |
| 11 | W1 | W1-H | R11-16 | 回执公钥源未按 space 联查、未校验 trust_state（低危纵深防御） | 残余 | 建议单独立项，方案确认后施工 |
| 12 | W1 | W1-A | R11-03 | 旧构建产物 `front/dist`、`desktop/dist` 仍含 `ChatImportView-*.js` chunk | 发布依赖 | 下次重新构建自然替换；若线上仍部署旧产物需重新发布 |
| 13 | W1/W2 | W1-H、W2-integration | executionjournal | 并发用例并行负载下偶发 `SQLITE_BUSY` | 环境敏感 flake | 隔离复跑可通过；固定独占环境复测 |
| 14 | W2 | W2-E/W2-integration | R11-02/b05 | `core_descriptors_builtin` 仅声明 `memory.search`，生产登记 graph/timeline；补声明触发 b05 十项冲突 | 待产品/架构裁决 | 需 D/产品裁决是否纳入 builtin.core 目录 |
| 15 | W2 | W2-B/W2-integration | C01-03 | `NewAppServices` 仍有约 990 行 P1–P6 内联初始化未拆 | 部分完成（可接受残余） | 强拆收益风险不匹配，维持现状或后续立项 |
| 16 | W2 | W2-A | S01-03 | 报告失败只记日志不重试、续跑/续传未实现；非默认角色体量需产品确认 | 待验证/待确认 | 纳入未知副作用对账；产品确认体量 |
| 17 | W2 | W2-A | S01-05 | proactive-initiative 扩展真机安装/启用/授权链未验；`host.event.subscribe`/`host.proactive_task.create` caller 解析按契约推断 | 待验证 | F01-05/S01-06 真机联调时验证 |
| 18 | W2 | W2-A | S01-04 | interaction/temporal/psyche 交叉死码待 R11-15 收口后复核；`ProactivePersonalityHarassHeader` 等死码候选未删 | 施工中/待复核 | R11-15 完成后按迁移清单复核 |
| 19 | W2 | W2-C | R11-11 | 前台让路标记为内存态，进程在让路后重启保持 paused 需人工 resume | 既定保守取舍 | 如需持久化需新增字段/迁移（不在卡内） |
| 20 | W2 | W2-C | R11-15 | `maxPerRound` 不再输出 JSON（行为不变）；adapterprovider 生命周期用例并行负载偶发 deadline | 残余/flake | 独占环境复测 |
| 21 | W2 | W2-D | E01-03 | 剩余 27 个失败用例全部归因并行在途删除（runtime_replan/B12）或环境（本地 DB 启用集、`javascript_main` Skip） | 待伙伴收口后复核 | B12 归属 R11-15；javascript_main 见 #24 |
| 22 | W2 | W2-D | m02-admission | `container_build_release.go` 引用 `acquisition.ReleaseRegistry` 不在发布白名单，`PUBLISH_UNWIRED` 余 1 项 | 待修 | 接线或按退役流程处理 |
| 23 | W2 | W2-D | R11-02 | 50 域证据为源码级抽查，粒度低于 204 组件级矩阵，不宜据此宣称生产覆盖 | 证据粒度声明 | 后续逐入口补证 |
| 24 | W3 | 本报告 | E01-01 | 非索引热查询、记忆写入 p95、500 并发/1000 消息、`javascript_main` 10 处 Skip | BLOCKED（无 harness） | 需新增负载器/基准（见 §2.3 复现命令骨架） |
| 25 | W3 | 本报告 | F01-05 | 真机回归整链（两 kind 创建/编辑/启停/立即执行/历史、无频率、默认角色、无重复） | BLOCKED（设备离线） | 设备上线后执行 §1.3 清单 |
| 26 | W3 | W1/W2 全线 | 全部 46 卡 | 正式验收计数仍为 0/46；各卡「已接入待验证」未经主线逐卡复核 | 待收口 | Wave3 收口后按 §8 复核入账 |

## 四、约束遵守与证据索引

- 未执行 git checkout/stash/commit/pull/push；未修改业务源码符号；未改进 `scripts/rsi` 门禁（本报告为唯一新增文档）；未改构建产物；在线 AmitiaData 与运行中服务全程未触碰。
- 临时文件位于 `/tmp/w3d_scale_full.log`、`/tmp/w3d_m05s07_rerun.log`（副本已归档）。
- 本轮证据文件：`artifacts/rsi/w3d-e01-01/probe.json`、`probe.instance.log`、`scale-bench-full.log`、`m05-s07-gate-rerun.log`。
- 模拟边界：隔离栈为真实 Core/Electron/Qdrant/SurrealDB 进程，采样为真实读数；2000×5 描述为程序化基准数据；未接真实模型/推送厂商。

累计正式验收：0/46（0.00%）。F01-05 为 BLOCKED、E01-01 为部分实测+部分 BLOCKED，均不计入 N。
