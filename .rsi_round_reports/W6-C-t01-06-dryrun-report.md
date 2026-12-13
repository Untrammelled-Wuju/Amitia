# W6-C 报告：T01-06 / R11-03 / R11-02 旧库数据迁移与清理（只读备份 + dry-run）

- 子代理：C（Wave6）
- 基线提交：`448c4abf52bb1be2aeeb660bc790a94a448f4d0e`
- 施工日期：2026-12-13
- 权威依据：`.rsi_round_reports/W2-D-r11-17-e01-03-report.md`（§三「BLOCKED 项所需授权与 dry-run 方案」）、`W1-A-r11-03-report.md`（旧库清点）、`docs/engineering/Amitia_Harness_RSI_继续推进开发文档_20261207.md:3436-3449`、W1-B T01-06 卡文（`W1-B-t01-report.md:109-126`）。
- 工具链：SQLite `/usr/local/share/android-sdk/platform-tools/sqlite3` 3.50.6；Node `./AmitiaData/node/bin/node` v26.12.1（内置 `node:sqlite`）；所有写操作仅发生在 `/tmp` 副本。
- 边界：未改业务源码，未改在线 `AmitiaData/*.db`，未执行 git 写操作；新增 3 个脚本落在 `scripts/rsi/t01-06-migration/`，未触碰既有门禁脚本。

## 0. 一句话结论

本机旧库中全部目标对象**均为 0 行**：`temporal_anchors`/`temporal_events`/`chat_import_batches`/`chat_import_items` 空表，`conversations`/`messages` 空表且无 `source=import`，`temporal_profiles` 0 行（其 9 个脱离 Go 模型的旧列无填充率可言）。因此**没有任何锚点事实需要迁入统一记忆**，迁移 dry-run 全零通过；清理演练在副本上成功 DROP 4 张专用表 + 9 个旧列，耗时 108–148 ms，`integrity_check=ok`，清理后 `temporal_profiles` 列集合与新库 baseline 逐列一致；回滚演练从备份恢复哈希一致。线上库自始至终未被写入（`app.db` 哈希前后一致）。剩余动作仅为用户授权窗口下的正式执行。

## 1. 备份位置与校验

备份根目录：`/tmp/w6c-backup-20261213-202259/`（时间戳 `20261213-202259`）。

| 文件 | 大小(bytes) | SHA-256 |
|---|---|---|
| `sqlite/app.db`（`.backup` 逻辑一致性副本） | 310575104 | `847787378c765b99a6ef986ab98f30276da41af90ace9ffaa94fa1be6ff9129e` |
| `sqlite/kernel.db` | 0 | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |
| `sqlite/amitia.db` | 0 | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` |
| `sqlite-raw/app.db`（原始字节） | 310525952 | `17819c4e2608af21f36581ab71463237863a856739c0d986feae369c7069b232` |
| `sqlite-raw/app.db-wal` | 285310032 | `1e47cf144c570079e2e9b8e9ad22bfedf04eeef0dc70ce07c34e55ed28c43039` |
| `sqlite-raw/app.db-shm` | 32768 | `478dd094c1e21efaa48a054ec5d91f4a4ab89af6945965acf5635c7c35a37d86` |

向量/图库：`qdrant/`（93M，7 个文件，其中 `qdrant/qdrant` 为 arm64 可执行文件而非存储数据，见 §2.4）、`surrealdb/`（88M，`data/clog` + `data/manifest`），哈希清单见 `meta/sha256-vector-graph.txt`。元数据清单：`meta/sha256-sqlite.txt`、`meta/sha256-sqlite-raw-restored.txt`。

校验结果：`sqlite/app.db` 与 `sqlite-raw/*` 总行数均为 **394632**；`PRAGMA integrity_check` = `ok`；`PRAGMA foreign_key_check` 无输出。

异常登记（原样透传）：清点过程中曾用 `sqlite3 sqlite-raw/app.db` 直接只读查询，SQLite 在关闭时把 WAL checkpoint 进主库并删除 `-wal/-shm`，导致该副本哈希由 `17819c4e…` 变为 `9604e688…`。已立即从在线库重新复制原始字节并复算，恢复后哈希与首次记录完全一致（见 `meta/sha256-sqlite-raw-restored.txt`）。该事件仅涉及 `/tmp` 副本，在线库未受影响。后续对 `sqlite-raw` 不再做写打开。

在线库不变证据：`AmitiaData/app.db` 大小 310525952、mtime `Dec 12 22:49`、SHA-256 `17819c4e2608af21f36581ab71463237863a856739c0d986feae369c7069b232`，与备份前一致；`app.db-wal` mtime 未变。`app.db-shm` mtime 因只读连接锁记账变为 `Dec 13 20:23`，无数据页改动。

## 2. 清点（schema / 行数 / 样例）

### 2.1 目标表行数（在线库与备份副本一致）

| 表 | 行数 | 处置口径 |
|---|---|---|
| `temporal_anchors` | 0 | 退役（DROP） |
| `temporal_events` | 0 | 退役（DROP） |
| `chat_import_batches` | 0 | 退役（DROP） |
| `chat_import_items` | 0 | 退役（DROP） |
| `temporal_profiles` | 0 | 保留表，仅删 9 个旧列 |
| `conversations` | 0 | 不动 |
| `messages` | 0 | 不动 |
| `memories` | 0 | 迁移目标，当前为空 |
| `memory_temporal_metadata` | 0 | 迁移目标，当前为空 |

`source='import'` 统计：`conversations` 0 条、`messages` 0 条。

### 2.2 保留不动的 temporal_* 关系时间系列（实测非空，不在本条范围）

`temporal_interaction_receipts` 133、`temporal_cadence_samples` 13、`temporal_reunion_episodes` 6、`temporal_relationship_presence_states` 3、`temporal_effect_ledger` 2、`temporal_global_presence_states` 1、`temporal_relationship_time_settings` 0。这些属关系时间/记忆时间线能力，W1-B 已明确不误删，本条未触碰。

### 2.3 `temporal_profiles` 旧列（27 列 vs 新库 18 列）

旧库列：`id, owner_type, owner_id, timezone_mode, timezone, locale, calendar_system, week_start, holiday_region, hemisphere, daypart_config_json, quiet_hours_json, auto_detect_timezone, travel_mode, awareness_level, source, confidence, pending_timezone, enabled, holiday_awareness, daypart_awareness, anniversary_awareness, memory_resonance, allow_shared_date_mention, version, created_at_utc, updated_at_utc`。

新库 baseline（`backend/internal/migration/baseline.sql:1997`，18 列）缺失的 9 列即待删列：`timezone_mode, timezone, auto_detect_timezone, travel_mode, awareness_level, source, confidence, pending_timezone, anniversary_awareness`。

旧列填充率：**N/A（表 0 行，无样本）**。历史基线备份 `AmitiaData/backups/rsi-baseline-20261205/app-before-rsi-schema.db` 中该表同为 0 行。依赖检查：无任何视图/触发器引用上述表或列，无外键 `REFERENCES` 指向待删表。

### 2.4 schema 与样例

目标表全部 0 行，故无真实样例可脱敏。schema 摘录：

```
CREATE TABLE temporal_anchors ( id TEXT PRIMARY KEY, scope_type TEXT NOT NULL DEFAULT 'space', space_id TEXT NOT NULL DEFAULT '', character_id TEXT NOT NULL DEFAULT '', anchor_type TEXT NOT NULL DEFAULT 'custom', title TEXT NOT NULL DEFAULT '', description TEXT NOT NULL DEFAULT '', time_kind TEXT NOT NULL, instant_at_utc DATETIME, end_at_utc DATETIME, local_date TEXT NOT NULL DEFAULT '', local_time TEXT NOT NULL DEFAULT '', timezone TEXT NOT NULL DEFAULT 'Asia/Shanghai', rrule TEXT NOT NULL DEFAULT '', duration_seconds INTEGER NOT NULL DEFAULT 0, pre_window_seconds INTEGER NOT NULL DEFAULT 0, post_window_seconds INTEGER NOT NULL DEFAULT 0, importance INTEGER NOT NULL DEFAULT 0, confidence INTEGER NOT NULL DEFAULT 0, sensitivity_level TEXT NOT NULL DEFAULT 'internal', allow_prompt_mention INTEGER NOT NULL DEFAULT 0, allow_proactive_mention INTEGER NOT NULL DEFAULT 0, requires_confirmation INTEGER NOT NULL DEFAULT 0, source TEXT NOT NULL DEFAULT 'manual', source_ref TEXT NOT NULL DEFAULT '', payload_json TEXT NOT NULL DEFAULT '{}', status TEXT NOT NULL DEFAULT 'active', next_occurrence_at_utc DATETIME, last_occurrence_at_utc DATETIME, created_at_utc DATETIME NOT NULL, updated_at_utc DATETIME NOT NULL );

CREATE TABLE temporal_events ( id TEXT PRIMARY KEY, event_type TEXT NOT NULL, space_id TEXT NOT NULL DEFAULT '', character_id TEXT NOT NULL DEFAULT '', anchor_id TEXT NOT NULL DEFAULT '', occurred_at_utc DATETIME NOT NULL, effective_local_date TEXT NOT NULL DEFAULT '', timezone TEXT NOT NULL DEFAULT 'UTC', salience REAL NOT NULL DEFAULT 0, source TEXT NOT NULL DEFAULT 'temporal-runtime', source_event_id TEXT NOT NULL DEFAULT '', idempotency_key TEXT NOT NULL, payload_json TEXT NOT NULL DEFAULT '{}', created_at_utc DATETIME NOT NULL, UNIQUE(idempotency_key) );
```

`chat_import_batches` / `chat_import_items` schema 见 W1-A 报告与在线库 `.schema`，含 4 个专用索引（`idx_chat_import_batches_space_status`、`idx_chat_import_batches_promoted`、`idx_chat_import_batches_idempotency`、`idx_chat_import_items_batch_sequence`），随表 DROP 自动消失。

### 2.5 其他库与数据目录

- `AmitiaData/kernel.db`、`AmitiaData/amitia.db`：均 0 字节、无表。
- `AmitiaData/extensions-v2/kernel.db`（1.4 GB，171 表）：无 `temporal_*`/`chat_import_*` 相关表（仅 `extension_conversation_event_sequences` 等扩展表命中关键字），不在本条范围，未备份（超出任务给定范围）。
- Qdrant：目录内仅有二进制 `qdrant`（Mach-O arm64）与 `qdrant.zip`，无 collection 存储数据。
- SurrealDB：`data/clog` 20 MB，记录空间为 `amitia_owned_graph_v1`（图记忆），`strings` 扫描 `temporal_anchor|chat_import` 命中 0。
- 备份过程未启动 Core/插件宿主/数据库服务；仅做文件复制与只读查询。

## 3. 迁移 dry-run（锚点事实 → 统一记忆）

新增脚本：`scripts/rsi/t01-06-migration/migrate-anchors-to-memory.mjs`。运行：

```bash
./AmitiaData/node/bin/node scripts/rsi/t01-06-migration/migrate-anchors-to-memory.mjs \
  --db /tmp/w6c-backup-20261213-202259/sqlite/app.db \
  --json /tmp/w6c-migration-dryrun.json
```

对真实备份副本的结果（`--dry-run`，只读连接 `mode=ro`）：

```json
{
  "mode": "dry-run",
  "counters": {
    "anchorsRead": 0, "eventsRead": 0,
    "filteredInactive": 0, "filteredCandidate": 0, "filteredMissingOwner": 0,
    "duplicateInBatch": 0, "conflictExistingDerivationKey": 0, "conflictExistingKeyValue": 0,
    "sensitiveDowngraded": 0, "writable": 0, "existingMemories": 0
  },
  "conflictCount": 0,
  "plannedMemoryCount": 0,
  "plannedTemporalMetadataCount": 0,
  "distinctEventAnchorIds": 0,
  "applied": false
}
```

将写入的目标记忆形态（若存在数据时）：`memories` 行 `id=mem_<sha256(derivationKey)[:32]>`、`memory_type=fact`、`memory_subtype=temporal_anchor`、`verified_status=unverified`，保留原 `sensitivity_level` 与 `allow_context_use/allow_proactive_mention/requires_confirmation`，去重键 `derivation_key=temporal-anchor:{scope_type}:{space_id}:{character_id}:{source}:{source_ref}:{local_date}`；同时写 `memory_temporal_metadata` 行，保留 `occurred_at_utc/ended_at_utc/timezone/local_date/daypart/temporal_precision`。`candidate`、非 `active`、缺归属记录被过滤；`secret/restricted` 记录降权（confidence≤30、两类允许位清零）。`temporal_events` 只统计锚点关联、不单独建记忆。冲突清单为空。

由于真实数据为 0 行，映射逻辑另以合成夹具验证：`scripts/rsi/t01-06-migration/selftest-fixture.mjs` 构造 7 条锚点（含归档、候选、重复推导键、敏感、区间、缺归属）+ 1 条事件，断言过滤/去重计数全部符合预期、`--apply` 后 3 条记忆与 3 条时间元数据正确落盘且敏感降权与精度映射正确。结果：`SELFTEST PASS`（exit 0）。夹具运行于 `/tmp` 临时目录并在结束时删除。

## 4. 清理 dry-run 与回滚演练

新增脚本：`scripts/rsi/t01-06-migration/cleanup-old-schema.mjs`。

在主备份副本上 dry-run（事务内执行后 `ROLLBACK`）：

```bash
./AmitiaData/node/bin/node scripts/rsi/t01-06-migration/cleanup-old-schema.mjs \
  --db /tmp/w6c-backup-20261213-202259/sqlite/app.db \
  --json /tmp/w6c-cleanup-dryrun.json
```

结果：`rolledBack=true`，`droppedTables=[]`、`droppedColumns=[]`（回滚后 schema 不变），`elapsedMs=108`，证明 DROP/ALTER 全程事务化且可回滚。

在一次性副本上提交演练（`/tmp/w6c-cleanup-apply-20261213-202259/app.db`）：`droppedTables=[temporal_anchors, temporal_events, chat_import_batches, chat_import_items]`、`droppedColumns=[timezone_mode, timezone, auto_detect_timezone, travel_mode, awareness_level, source, confidence, pending_timezone, anniversary_awareness]`、`elapsedMs=148`、`PRAGMA integrity_check=ok`，清理后 `temporal_profiles` 列集合与新库 baseline **逐列一致**（`diff` 为空），4 张旧表在 `sqlite_master` 中归零。

回滚演练：删除已清理副本后从 `sqlite/app.db` 重拷，SHA-256 恢复为 `847787378c…`，4 张旧表全部回归。

可执行正式命令（授权后，在线库，低峰停写窗口）：

```bash
# 1) 前置快照与哈希留存
mkdir -p artifacts/qa-<date>/db-backup
cp AmitiaData/app.db artifacts/qa-<date>/db-backup/app.db
shasum -a 256 artifacts/qa-<date>/db-backup/app.db

# 2) 迁移（可选，本机数据为零时可跳过）——先 dry-run
./AmitiaData/node/bin/node scripts/rsi/t01-06-migration/migrate-anchors-to-memory.mjs \
  --db /absolute/path/to/authorized-copy/app.db --json artifacts/qa-<date>/migrate-plan.json
# 确认计划后再 --apply

# 3) 清理——事务内提交
./AmitiaData/node/bin/node scripts/rsi/t01-06-migration/cleanup-old-schema.mjs \
  --db /absolute/path/to/authorized-live/app.db --apply --json artifacts/qa-<date>/cleanup.json

# 4) 异常回滚：用第 1 步备份覆盖并复核哈希
```

风险说明：`ALTER TABLE … DROP COLUMN` 要求 SQLite ≥ 3.35（本机 CLI 3.50.6；若经 Go 驱动执行需确认其链接的 SQLite 版本）。列上无索引/约束/视图/触发器/外键依赖（已核查），DROP 不会级联。所有目标表 0 行，DROP 影响行数为 0、无数据丢失风险；真正需要授权的是对在线运行库的执行窗口。

## 5. 所需授权清单

以下授权均未获得，本条保持 BLOCKED（仅完成只读备份、清点、副本 dry-run）：

1. **在线库备份与只读清点授权**：允许对运行数据目录 `AmitiaData/app.db`（及 `kernel.db`/`amitia.db`）做文件级备份、哈希留存与只读 SQL 清点；本条已在「不写入」前提下完成同等内容，但正式窗口内建议重复一次并留存产物。
2. **低峰/停写窗口执行授权**：允许在停止写入（退出应用/暂停 Core）的维护窗口内对在线库执行 `DROP TABLE temporal_anchors/temporal_events/chat_import_batches/chat_import_items` 与 `temporal_profiles` 9 个旧列的 `ALTER TABLE DROP COLUMN`，并接受 100–150 ms 级 DDL 耗时与 VACUUM/备份空间开销。
3. **事实迁移写入授权**（如适用）：允许把旧锚点按 §3 口径写入统一记忆（只写事实、不建任务、不发消息、`verified_status=unverified`、敏感降权）。本机数据为 0 行，若无额外环境数据可视为 N/A。
4. **回滚受理授权**：允许在异常时用事前备份覆盖在线库并复核 SHA-256；接受短暂服务中断。
5. **范围外确认**（可选）：`AmitiaData/extensions-v2/kernel.db`（1.4 GB）未纳入清点/备份，需确认其不含退役对象后再决定是否扩大范围（实测无相关表）。

## 6. 模拟边界与残余风险

1. 本机旧库所有目标对象为 0 行，故「锚点事实迁入统一记忆」在本机无实际数据可迁；若其它部署环境存在非空旧库，必须先执行同一清点脚本再套用 §3 口径，不能沿用本机零值结论。
2. Qdrant/SurrealDB 未发现旧锚点/导入数据（分别为无存储、clog 字符串 0 命中）；但未启动服务做在线 API 级核对，仅静态取证。
3. 迁移目标字段映射依据现库 `memories`/`memory_temporal_metadata` 契约与 W1-B 建议制定；若主线对 `memory_type/subtype` 归一化另有口径，可在 `--apply` 前调整脚本常量后重跑 dry-run。
4. 本报告仅改 `scripts/rsi/t01-06-migration/**` 与 `.rsi_round_reports/**`，未改业务源码与既有门禁，未 git add/commit/push。
5. 并行伙伴在途改动（`backend/cmd/server/*`、`interaction/runtime_replan.go`、`psyche` 等）与本条无关，本条未触碰。

## 7. §8 工作卡

```text
工作卡：T01-06 / R11-03 / R11-02（C：旧库数据迁移与清理只读备份 + dry-run）
状态：已接入待验证（数据面仍 BLOCKED，等待用户授权）
实际修改与新增：
  - 新增 scripts/rsi/t01-06-migration/migrate-anchors-to-memory.mjs（锚点→统一记忆，dry-run/--apply）
  - 新增 scripts/rsi/t01-06-migration/cleanup-old-schema.mjs（DROP 4 表 + 9 旧列，事务化，可回滚）
  - 新增 scripts/rsi/t01-06-migration/selftest-fixture.mjs（合成夹具自测，SELFTEST PASS）
  - 备份 /tmp/w6c-backup-20261213-202259/（sqlite 逻辑副本 + 原始字节副本 + qdrant + surrealdb + 哈希清单）
  - .rsi_round_reports/logs/w6c-{migration-dryrun,cleanup-dryrun,cleanup-apply}.json
真实用户入口：无（数据维护窗口动作）
清点：temporal_anchors/events、chat_import_batches/items、conversations/messages、temporal_profiles 均 0 行；source=import 0 条
dry-run：迁移全零；清理在副本 DROP 4 表 + 9 列、108–148 ms、integrity ok、列集合与新库 baseline 一致；回滚恢复哈希一致
测试：selftest-fixture SELFTEST PASS（exit 0）；备份完整性 integrity_check=ok、双副本总行数 394632 一致
模拟边界：未启动 Core/插件宿主；Qdrant/SurrealDB 仅静态取证；未改在线库（哈希前后一致）
残余与风险：见 §6；线上执行需授权清单 §5
累计正式验收：0/46（0.00%）
```
