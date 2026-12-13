# Wave2 主线整合报告（2026-12-13）

## 一、验证结果（本机实跑）

- `go build ./...`：exit 0。
- `go test ./internal/extension/kernel/... -count=1`：全绿（container_builder 拆分后 kernel 主包 ok ~110s）。
- `go test ./cmd/server ./internal/devicemesh/business -count=1`：ok 126.5s / 59.7s。
- `go test ./internal/devicemesh/... ./internal/personality/... ./internal/chat/... ./internal/interaction/... ./internal/psyche/... ./internal/prompt/... ./internal/temporal/... ./internal/reminder/...`：除 `executionjournal` 一项并发用例在并行负载/-count=3 下 SQLITE_BUSY 偶发外全绿；该用例隔离复跑 2/2 通过（与 Wave1-H 观察一致，非本轮引入）。
- 前端 `vue-tsc --noEmit`：exit 0；Flutter `flutter analyze lib`：无 error（既有 info）。

## 二、W2 卡片结论

- S01-03 已接入待验证：continuity_report.go 复用 SendScheduledMessage + 默认角色解析 + 事项/事件/回执幂等；深链两处修复（ContinuityThreadsView params.id；attention ControlAPI Route 改 `/continuity/:id`）。
- S01-05 已接入待验证：plugins-code/proactive-initiative 独立扩展（manifest/runtime/产物），宿主制品零引用、无预装；真机安装链未验（风险已登记）。
- S01-04 施工中：personality/chat 侧死参数清理完成；interaction/psyche/temporal 交叉由 R11-15 收敛后复核。
- C01-02 已完成：container_builder.go 3370→176 行 + 15 个职责文件，行为等价。
- C01-03 部分完成：services.go 1977→1567 行（wireDeviceMeshAndStartup）；残余 P1–P6 内联初始化 ~990 行登记（强拆收益风险不匹配）。
- R11-09 已完成：删除重复 ResourceGovernor 账本，保留 Supervisor 计量权威 + fail-closed 用例。
- R11-11 已完成：确认单一调度权威；新增前台让路自动续跑（内存态）。
- R11-15 已完成：删 psyche 根包/execution_lease/supersede/replan/MaxPerRound 等死码；b11 门禁失效移交 W2-D 追加处理。
- R11-17/E01-03 已完成：frontend-route-guard 经审批重锚 PASS；36 个 e2e 探针适配 TrustedReceiptQuery；多处陈旧计数重锚；台账追加 Wave2 收口轮次。
- R11-02 已接入待验证：退役核查全绿；发现 `core_descriptors_builtin` 仅声明 memory.search 而生产登记 graph/timeline 的口径分歧，实测补声明会触发 b05 十项冲突，已回退并登记为**待产品/架构裁决**（未单方修改）。

## 三、登记残余 / 待决

1. b11-s01..s04 门禁退役（psyche 根包删除）——W2-D 追加处理中。
2. memory.graph/timeline 是否纳入 builtin.core 目录——待裁决；影响 b05 门禁与 R11-02 最终验收。
3. T01-06/R11-03/R11-02 旧库数据迁移与清理——BLOCKED（需备份+dry-run+授权）。
4. executionjournal 并发用例负载敏感——既有 flake，隔离可过。
5. Wave1/2 各卡仍按「已接入待验证」计，正式验收 N=0/46，待 Wave3 收口后逐卡复核。

## 四、约束遵守

无 git pull/push/commit/checkout/stash；未改构建产物；运行中服务栈未动。
