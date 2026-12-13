# Wave1 主线整合报告（2026-12-13）

- 基线：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`（干净工作树开工，175 个文件变更落盘）
- 并行子代理：A(R11-03) / B(T01-01~06) / C(提醒域后端 A01-01+F01-01~03+T01-04/05+S01-01/02) / D(A01-02~05+F01-04 前端) / E(R11-01/06) / F(R11-07/08+内核导入退役) / G(R11-10) / H(R11-16)
- 各卡详细证据见 `.rsi_round_reports/W1-{A..H}-*.md`

## 一、跨流集成修复（主线执行）

1. 路由快照重锚：`artifacts/rsi/baseline/final-1.json` 删除 19 条已退役路由（9 条 `/api/imports/*`、8 条 `/api/temporal/anchors|events|recompute|timezone-suggestion*`、2 条早已无 handler 的 `/api/config/mood-detection`），1199→1180；`UPDATE_GOLDEN=1` 重生成 `backend/internal/extension/kernel/plugincontract/testdata/core-call-inventory.json`，并将 `core_call_inventory_test.go` 路由 pin 1199→1180。依据：旧台账 R00A-07 先例（同步更新路由基线与 inventory pin）。
2. `backend/internal/migration/baseline.sql`：`temporal_profiles` 删除已脱离 Go 模型的 9 列（timezone_mode/timezone/auto_detect_timezone/travel_mode/awareness_level/source/confidence/pending_timezone/anniversary_awareness）；整表删除 `temporal_anchors`、`temporal_events`（仅新库生效，旧库清理仍 BLOCKED）。
3. `scripts/test/qa-data-management-recovery.py`：移除 timezoneMode 配置用例；`/api/temporal/anchors|events|recompute` 断言改为「路由退役应 404」负向用例（5 条），计数同步。
4. 复核 `front/src/__tests__/settingsNavigation.test.ts`：6/6 通过（A/B 观察到的在途不一致已收口）。

## 二、跨流验证结果（本机实跑）

- `go build ./...`：exit 0。
- `go test ./internal/reminder/... ./internal/temporal/... ./internal/devicemesh/... ./internal/system/... ./internal/character/... -count=1`：20 包全 ok。
- `go test ./cmd/server -count=1`：ok 127.686s（A/C/F/G/E 大量改动后全量绿）。
- `go test ./internal/extension/kernel/... -count=1`：仅 plugincontract 曾失败，重锚后该包 ok 4.602s；其余全 ok。
- `node scripts/rsi/m03-core-inventory.mjs`：go test passed=6 failed=0，exit 0。
- B45 s01~s04 退役门禁：4/4 exit 0。
- 前端 `vue-tsc --noEmit`：exit 0。
- Flutter `flutter analyze lib`：0 error（921 条既有 info）。

## 三、登记残余（不虚计验收）

- T01-06 / R11-03 / R11-02：历史数据迁移与旧库表清理需备份+dry-run+授权，当前 BLOCKED；新库基线已收口。
- F01-05、S01-03~06、R11-04/05/09/11~15/17、C01-01~03、E01-*：Wave2/3 推进。
- `frontend-route-guard`：基线条目 `/character/:id/:tab(life-rules|voice|psyche)` 已拆为 life-rules|voice + extensionTab（源自基线提交 448c4abf5 的 psyche 迁移），非本轮引入；交 R11-17/E01-03 按流程重锚。
- 运行中服务栈（plugin-host、52084 等）全程未动；无 git pull/push/commit；构建产物未改。

## 四、进度口径

Wave1 八卡均达「已接入待验证」，无一卡虚报「已验收」；正式验收 N 仍为 0/46，待 Wave2/3 收口后按 §8 逐卡复核入账。
