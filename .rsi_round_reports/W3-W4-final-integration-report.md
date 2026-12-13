# Wave3 + Wave4 主线整合与全量回归报告（2026-12-13）

## 一、本轮完成卡片（代码/门禁层）

- C01-01：rsi_orchestrator.go 4219→949 行，按职责拆为 13 个文件（符号集 123=123 纯搬迁，行为等价）。
- R11-04：经验回执仅在有真实业务证据时升级 verified（strategy/plugin/skill 三路径），否则保持 hypothesis。
- R11-05：GET /api/rsi/history + Status.rollbackStates + Prune 活跃候选保护；Web/Flutter 历史与撤销 UI 已接出（W4-A）。
- R11-12：rsi.budget.global_limit 设置写入走统一 CAS 路径；GET/PUT /api/rsi/budget；Web/Flutter 预算卡。
- R11-13：页面导航 routeKey 暴露；无效页面 open 指向真实 `uiagent.navigate`；入口死链清零。
- R11-14：meta 否决持久化（含旧库 ALTER）、min_gain/plateau 参数真实接线、meta 快照上端；删除无读者参数。
- S01-06：proactive-initiative 1.1.0（双 ui_page + schema-ui、互斥双模式、CAS、deactivate 生命周期）；宿主最小通用改动（JS 事件回退 Invoke、host.character.list isDefault）。
- F01-05/E01-01：真机不可用（设备离线）；E01-01 隔离栈实测索引热查询 p95=38.7ms 达标，其余指标无 harness 记 BLOCKED。
- S01-06 BLOCKED 解除（W4-A）：插件来源 proactive_task 真实使用候选角色发送，默认保底不变，新增回归用例通过。
- 门禁对账（W2-D2/D3/D4）：m03 golden 重生成（routes 1180/system 118/temporal 6）；t01-s01 改锚 container_build_foundation.go；B12-S01~S04 负向退役（runtime_replan 已删）；B19/B37/S04/M08/M09/m02 白名单逐条改锚；b11-s01..s04 改锚至 plugins-code/psyche + personality/compiler；b41 uiHosts golden 两次重生成对齐 W4-A 后的 flutter/web 调用点；unified_entry_guard 适配 services_device_mesh_startup.go。

## 二、最终验证（本机实跑）

- `go build ./...` exit 0。
- `go test ./internal/... ./cmd/... -count=1`：除一处守卫锚点漂移（unified_entry_guard，已修）外全绿；复跑 internal/system ok。
- `node --test scripts/rsi/__tests__/`：4506 tests / 4505 pass / 1 fail（唯一失败 M00S08 环境状态类，裁决 BLOCKED，未降断言）。
- `m03-core-inventory` exit 0；`frontend-route-guard` exit 0。
- vue-tsc exit 0；定向 vitest 31/31；Flutter analyze 0 error，RSI 历史/页面测试通过。
- 变更规模：379 个路径条目，304 个跟踪文件，+6912 / −25971 行（删除远大于新增，符合退役/重构性质）。

## 三、进度口径

- 46 张卡中：G00-01 已验收；R11-03/T01-01~05/F01-01~04/A01-01~05/S01-01/02/R11-01/02/04/05/06/07/08/10/11/12/13/14/15/C01-01/02 等约 30 张达「代码与门禁完成、待正式验收复核」；C01-03 部分完成（残余登记）；F01-05/E01-01/R11-16 部分受环境阻塞；T01-06/S01-06/R11-02 含数据迁移/真机/口径待决项。
- 正式验收 N 仍按 0/46 保守计（各卡均未自报验收）；建议由用户授权后逐卡复核入账。

## 四、待用户决策/授权

1. `core_descriptors_builtin` 是否纳入 memory.graph/memory.timeline（现生产登记 builtin.core offers，但描述符仅 memory.search，补声明会触发 b05 十项冲突）。属产品/架构口径。
2. 旧库数据迁移与清理授权（T01-06 锚点事实、chat_import 空表、temporal 旧表/列）：需备份 + dry-run + DROP 授权。
3. F01-05/R11-16 真机与双设备复验（当前 adb 离线）；E01-01 非索引/写入 p95 与并发指标缺负载器，需补 harness 或授权服务器资源。
4. M00S08 插件状态基准需受控窗口重跑或授权刷新基准 artifact。

## 五、约束遵守

全程未 git pull/push/commit/checkout/stash；未改构建产物；在线 AmitiaData 与运行中服务未动。
