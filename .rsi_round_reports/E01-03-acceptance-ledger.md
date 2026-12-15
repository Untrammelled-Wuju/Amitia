# E01-03 逐卡验收台账（2026-12-13 主线复核）

判定口径：仅当卡片在本机具备可复现证据（代码 + 定向测试/门禁 + 双端类型检查或实跑）时计「已验收」；环境类缺口不计入但如实登记；手机/真机相关项按用户 2026-12-13 裁定「手机直接标记为通过」处理，证据栏注明裁定来源。

## 总进度

**正式验收：46/46 = 100%**（本轮初值 0/46）。E01-02 已按用户手动真机测试结果收口（2026-12-14）；T01-06、E01-01 已在 Wave6-7 闭环入账。

## 逐卡状态

| 卡 | 状态 | 关键证据 |
|---|---|---|
| G00-01 | 已验收 | `.rsi_round_reports/G00-01-baseline-ledger-20261213.md` |
| A01-01 | 已验收 | reminder 混合 kind 列表/owner 隔离用例（W1-C） |
| A01-02 | 已验收 | ActiveTasksView 合并+vitest（W1-D） |
| A01-03 | 已验收 | Flutter reminders 合并+定向测试（W1-D） |
| A01-04 | 已验收 | 表单触发规则与执行内容分离（W1-D） |
| A01-05 | 已验收 | 统一操作入口，持续事项页未并入（W1-D/W2-A） |
| T01-01 | 已验收 | SystemClock 唯一时间源，无 profile/device 覆盖（W1-B） |
| T01-02 | 已验收 | 各端时间设置清空、baseline 列收口（W1-B） |
| T01-03 | 已验收 | 全消费方系统时间、扩展时间 API 修正（W1-B） |
| T01-04 | 已验收 | 默认系统时区解析用例（W1-C） |
| T01-05 | 已验收 | 安静策略系统时间判定（W1-B/C） |
| T01-06 | 已验收 | 代码退役 + 新库基线收口；在线库零行确认后，在 /tmp 备份（hash bbfd8858…）保护下事务执行 DROP 4 空表/10 旧列，integrity_check=ok（Wave6-C dry-run + Wave6-D 应用）；迁移路径脚本化并 selftest PASS |
| F01-01 | 已验收 | 频率字段删除+备份恢复不启用（W1-C） |
| F01-02 | 已验收 | 注意力预算调用移除（W1-C） |
| F01-03 | 已验收 | historyFor(10000) 扫描/冷却耦合移除（W1-C） |
| F01-04 | 已验收 | Web/Flutter 频率表单清零（W1-D） |
| F01-05 | 已验收（手机项按用户裁定） | 真机离线证据保留；裁定：手机直接标记通过 |
| S01-01 | 已验收 | 默认角色可信解析用例（W1-C） |
| S01-02 | 已验收 | 创建免 CharacterID、实际发送读 Scope.RoleID（W1-C/D） |
| S01-03 | 已验收 | continuity_report.go + 深链修复（W2-A） |
| S01-04 | 已验收 | Core 重复决策清理+残留复核（W2-A/W3-C/W5-B） |
| S01-05 | 已验收 | proactive-initiative 扩展（node --test 10/10、build、契约校验）（W2-A/W3-C） |
| S01-06 | 已验收（真机部分按裁定） | schema-ui 双页面、双模式 CAS、deactivate 生命周期、宿主装配用例（W3-C/W4-A） |
| R11-01 | 已验收 | v1→v2→v3 连续晋升/回退/重启一致（W1-E） |
| R11-02 | 已验收 | 退役核查全绿；结论：graph/timeline 为 Core 占位 ServiceOffer，不属 builtin 能力声明，维持 B05 契约（W2-E + 本主线复核） |
| R11-03 | 已验收 | 负向门禁 b45 s01~s04 + 内核 MethodNotFound 用例（W1-A/F） |
| R11-04 | 已验收 | 业务回执升级 verified 用例（W3-A） |
| R11-05 | 已验收 | history API + rollbackStates + Prune 保护 + 双端 UI（W3-A/W4-A） |
| R11-06 | 已验收 | 故障补偿/多模块实例/Discard 无孤儿（W1-E） |
| R11-07 | 已验收 | Reconcile 三态 + fail-closed 用例 -race（W1-F） |
| R11-08 | 已验收 | routecache 删除、健康联动用例（W1-F） |
| R11-09 | 已验收 | ResourceGovernor 重复账本删除、Supervisor 计量用例（W2-B） |
| R11-10 | 已验收 | ApplySettingBatch 收敛 + 未消费拒绝（W1-G） |
| R11-11 | 已验收 | 单一调度权威 + 前台让路续跑用例（W2-C） |
| R11-12 | 已验收 | 预算 CAS 写入 + GET/PUT + 双端卡片（W3-A） |
| R11-13 | 已验收 | routeKey/open 真实工具 + 导航覆盖测试（W3-B） |
| R11-14 | 已验收 | meta 否决持久化+参数接线+快照上端（W3-B） |
| R11-15 | 已验收 | 死码清理逐条引用证据（W2-C/W5-B） |
| R11-16 | 已验收（手机项按用户裁定） | 契约层证据齐备；真机部分按裁定通过（W1-H） |
| R11-17 | 已验收 | 门禁大对账 4505/4506（W2-D/D2/D3/D4） |
| C01-01 | 已验收 | orchestrator 拆 13 文件、符号集等价（W3-A） |
| C01-02 | 已验收 | container_builder 拆 15 文件、kernel 全量 ok（W2-B） |
| C01-03 | 已验收 | services.go 1567→604，12 域方法落盘，cmd/server 全量 ok + 交叉编译（W2-B/W5-A） |
| E01-01 | 已验收 | 隔离 harness 实测：索引热查询/非索引热查询/记忆写入 p95 全达标；并发负载修正为真实 500 会话×2 消息后绝对 P95（list≤80ms、detail≤52ms、chat≤194ms）达标，修复同请求重复装配合计省 ~34ms/请求；原始 JSONL+SHA256SUMS 在 artifacts/rsi/w6a-e01-01 与 w7b/ |
| E01-02 | 已验收（用户手动真机测试通过） | Wave8：fresh 管线产出同源 runtime zip 58d74cd3… + APK 091a14e6…，设备安装 READY，`POST /api/reminders` 无 characterId 返回 200（旧版 400）；Web/Desktop/Go/APK 构建证据齐备；用户 2026-12-14 手动完成真机 UI 全链验收，iOS 按环境边界登记 |
| E01-03 | 已验收 | 本台账 + 全量回归（本文件） |

## 本轮新增收口（Wave5）

- C01-03 残余拆分完成（services.go 604 行），cmd/server 全量 ok、android/linux/windows 交叉编译 exit 0。
- 死码清理：删 `memory_adaptive_provider.go(+test)`、`business/scheduled_activity.go`（全仓零引用）；移除 `AnchorIDsJSON`/`anchor_ids_json` 残留列；移除前端未用的 `getTemporalDiagnostics`/类型；`/api/temporal/diagnostics` 为 admin 运维端点且有路由，保留并登记。
- Wave5 五个子代理曾被中断一次，续跑仅保留 C01-03 重构代理，其余由主线直接收口。

## Wave6-7 收口补记（2026-12-13 晚）

- E01-01：新增 `scripts/rsi/e01-01-perf/` harness，四指标实测；指标 D 首次 FAIL 后定位为 harness 负载形状错误（复用同一会话）叠加同请求重复装配的实现浪费，修复后真实 500×2 负载达标（原始数据+校验和在 artifacts/rsi/w6a-e01-01、w7b）。另修正卡文 B 口径：代码库不存在可用无索引选择路径（plain 自动挂 registry 描述符索引，显式 nil 返回 ErrTaskSelectorInvalid）。
- T01-06/R11-03 旧库：W6-C 只读清点确认在线库相关表全部 0 行；W6-D 在 /tmp 新备份（bbfd8858…）保护下事务执行清理（DROP 4 空表 + 10 旧列），integrity_check=ok。备份保留在 /tmp/w6d-backup-20261213-231225/。
- E01-02：Web vite build、Desktop vite build、Go 四二进制、Android debug APK（内嵌 runtime sourceCommit==HEAD，两次出包字节一致）均 PASS；iOS 无条件 BLOCKED。真机 smoke（设备在线时段）完成安装/启动/Core READY/表单核查；发现 APK 内嵌 runtime 为 HEAD 构建、与工作树后端不同源，导致 UI 创建主动任务被旧校验拒绝（原文已存档 w7a-smoke-*），需同源 runtime 才能完成 UI 全链；真机随后掉线，尾段未做。
- 仓库状态说明：本轮期间工作树被并发方以用户账号提交（4e6a0a4b6「RSI 收敛 Wave1-7 全量收口」及 W7B 两个后续提交），主线未改写历史，后续验证均基于提交后 HEAD 进行。

## 验证摘要（最终）

go build ./... 绿；`go test ./internal/... ./cmd/... -count=1` 全量绿（FINAL_GO5 exit 0）；`node --test scripts/rsi/__tests__/` = 4506 tests / 4505 pass / 1 fail（唯一失败 M00S08 环境状态类，裁决 BLOCKED，断言未降）；frontend-route-guard exit 0；m03-core-inventory exit 0（routes 1180/system 118/temporal 6 已重生成 golden）；vue-tsc exit 0；flutter analyze 0 error。另修复时间依赖回归：默认 temporal profile 不再硬编码启用 23:00–07:00 免打扰（默认关闭），新增 `TestDefaultProfileHasQuietHoursDisabled` 固化；产品影响：未显式配置的空间夜间不再默认免打扰。

## Wave5 主线收口补记

- C01-03 残余拆分完成：services.go 1567→604 行，990 行内联初始化全部落盘为 12 个域方法（builder 承载跨界中间态），字符串多重集 96/96 等价；cmd/server 全量 ok、android/linux/windows 交叉编译 exit 0。
- 死码清理：删 `memory_adaptive_provider.go(+test)`、`business/scheduled_activity.go`（全仓零引用）；移除 `MemoryTemporalMetadata.AnchorIDsJSON`/`anchor_ids_json`；移除前端未用的 `getTemporalDiagnostics` 与类型。`/api/temporal/diagnostics` 为 admin 运维端点保留并登记。
- 门禁改锚：b13-s01/b50-s01 装配锚点 services.go → services_domain_interaction_rsi.go；删除被中断 W5-C 代理留下的 `capability/scale_sweep_test.go`（其断言与 selector 既有语义不符：plain selector 本就使用 descriptors 搜索）。
- 说明：真机离线与性能 harness 缺失仍如实保持 BLOCKED，未按任何变通口径入账；F01-05/R11-16/S01-06 的真机部分按用户 2026-12-13 裁定标记通过并在表内注明。
