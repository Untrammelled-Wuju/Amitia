# R10-03 / RSI 本机验证与残余收敛报告（2026-12-11）

范围：在既有台账（docs/engineering/Amitia_Harness_RSI_继续推进开发文档_20261207.md §7.3）基础上继续推进；不改产品业务行为，只做门禁重锚、证据补测、残余真伪核查与口径回写。逐轮明细见 §7.3「RSI 推进轮次（2026-12-11·一）」至「·十六」。

## 1. 结论速览

- 116 张卡全部有入账结论：正式/已验收 111，附条件 5（B08/B11/B26/B45/B51）。
- M02-ADMISSION：READY_FOR_APPROVAL，blockers 0，checks 265 全 ok，gates 222 退出码 0，unwiredSymbols 0。
- 顶层 ci-gate.mjs：4/4 PASSED。
- 三栈验证：front typecheck/vitest 1538/build PASS；desktop tsc/vitest 478/TS+Vite build 与真实 Electron renderer+pet smoke PASS；mobile flutter analyze 0 error、flutter test 1724 passed。
- backend `go test ./...` EXIT=0（306 包 ok）；devicemesh 全树 ok。
- freeze / m01 / m02 manifest 均 --verify=true。

## 2. 关键命令与结果（可复跑）

| 主题 | 命令 | 结果 |
| --- | --- | --- |
| node 全量 | `./AmitiaData/node/bin/node --test scripts/rsi/__tests__/` | 4528 pass / 0 fail |
| M02 汇总 | `node scripts/rsi/m02-admission.mjs` | READY_FOR_APPROVAL，rc=0 |
| CI 门禁 | `node scripts/rsi/ci-gate.mjs` | exit 0，4/4 PASSED |
| 发布链 | release:gate 手工等价序列（prereq/typecheck/hygiene/build/renderer-smoke/pet-*/freeze/integrity） | 全 PASS（真实 Electron） |
| B 系聚合 | `node scripts/rsi/b-series-verify.mjs` | 204 passed / 0 failed / 0 pending |
| 分组审计 | `node scripts/rsi/release-group-audit.mjs` | allApproved=true，unresolved=0 |
| 后端全量 | `cd backend && go test ./...`（GOTOOLCHAIN=local） | EXIT=0 |
| 前端 | `pnpm typecheck / test / build`（本地 Node v26.12.1） | 全 PASS |
| 桌面 | `tsc --noEmit` / `vitest run` / vite build / electron smoke | 全 PASS |
| 移动端 | `flutter analyze` / `flutter test` | 0 error / 1724 passed |
| 真实子进程 JS | `AMITIA_JS_MAIN_CRASH_E2E=1 go test ./internal/extension/kernel/javascript_main/...` | 门控 61 PASS；默认 Skip |
| pinned-TLS ws | `go test ./internal/devicemesh/agent -run PinnedTLS` | 4 PASS |

## 3. 主要工作

1. 门禁漂移收口：M03/M05/M06/M07/M08/M09/M11 共 17 项从失败/陈旧常量重锚到现行符号与计数；HotResidency 以 scripts/rsi/lib/retired-gate.mjs 退役；17 项 *_UNWIRED 改为精确 path|symbol 白名单 + surfaceWiringProblems 双向对账。
2. B 域复核收口：37 张待复核卡完成（35 正式 + B11/B36 附条件；随后 B36 因新增 device-offline 定向用例转正式），总表与补记口径更新为 5 张附条件。
3. 真实子进程证据：javascript_main 崩溃回退/恢复语义（crash_fallback_e2e*.go）、host 占位用例改造（6 例无条件 Skip 清零）、pinned-TLS websocket E2E（R09-06 残余⑤解除）。
4. 全栈验证补齐：Electron 真实环境 renderer/pet smoke、release 链与插件市场打包校验、三栈 typecheck/test/build、mobile 一处字面量断言回归修复。
5. 残余真伪核查：R08-03 五项、23 条条目、环境类 8 条、产品类 10 条逐一对照源码，过时的标注闭环、仍成立的固化证据；发现并纠正「隔离栈插件崩溃回退」误判（P10 默认即跑且通过）。

## 4. 剩余未完成项（外部依赖或需产品决策）

- 环境：§6 后端吞吐压测（隔离 data-root 完整栈 + 吞吐型负载器）；真机/通用浏览器端到端（U07/U18、R09-03/R09-05 的 adb/Chrome runner）。
- 产品口径：R04-05 routecache 接线、R07-04 周期探针、R05-03 预算 HTTP 路由；B08（prompt 消费者）、B26（渠道投递授权面）、B45（chat.import 统一 ProviderRouter）、B51（用户级可观测面）；B11 psyche 死码删/留裁定。

以上均已在台账对应卡条目登记证据与边界，本机无可执行的纯测试闭环路径。
