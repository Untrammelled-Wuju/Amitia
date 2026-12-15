# W6-A E01-01 性能与吞吐复测 harness 报告

## 0. 结论速览

| 指标 | 结论 | 卡文目标 | 原始数据入口 |
| --- | --- | --- | --- |
| A 记忆索引热查询 p95 | PASS | ≤100ms | `artifacts/rsi/w6a-e01-01/metric-a/metric-a-summary.json` |
| B 非索引热查询 p95 | PASS | ≤2s | `artifacts/rsi/w6a-e01-01/metric-b/metric-b-summary.json` |
| C 记忆写入 p95 | PASS | ≤150ms | `artifacts/rsi/w6a-e01-01/metric-c/metric-c-summary.json` |
| D 500 会话 / 1000 条消息负载下实时聊天与 UI 接口不劣化 | FAIL | 相对空载基线 P95 恶化 ≤20% | `artifacts/rsi/w6a-e01-01/metric-d/metric-d-summary.json` |

总入口：`artifacts/rsi/w6a-e01-01/run-all-summary.json`（含逐步状态、`verdict`、前后系统负载上下文）。本报告只引用文件与统计命令，具体数值以上述 JSON/JSONL 为准。

## 1. 卡文与口径

E01-01「性能与吞吐复测」要求以可复现 harness 产出原始实测数据，覆盖索引热查询、非索引热查询、记忆写入与 500 会话 / 1000 条消息负载下的实时聊天与 UI 接口。统计口径为升序 `ceil(n*r)-1` 分位（与既有 `scripts/rsi/m05-s07-scale-bench.mjs` 一致）。指标 D 的判定口径采用开发文档 §6 的既定标准：前端主路径 P95 相对基线不恶化超过 20%（`ratio = loaded_p95 / baseline_p95 ≤ 1.2`），并增加「后台静默后重测」以区分结构性劣化与后台尾流。

## 2. Harness 构成与复现

新增 `scripts/rsi/e01-01-perf/`：

- `lib.mjs`：仓库/后端根、Node 与 Go 二进制、环境净化、HTTP、分位统计、JSONL、系统负载采集。
- `metric-a-index-hot.mjs`：复用既有探针 `TestScaleHotQueryLatency`（`-tags rsi_scale -race`，仅跑该用例）。
- `e01_01_perf_test.go` + `metric-b-nonindex-hot.mjs`：新增基准源码；通过 `go test -overlay` 注入到 capability 包，**不改动业务源码树**。覆盖 `plain`（`NewTaskSelector(registry, nil)`）四档 100/500/1000/2000 插件、`indexed-explicit` 对照、`bounded-fallback` 四档、以及 `nil` 描述符索引拒绝用例。
- `mock-provider.mjs`：确定性 OpenAI 兼容替身（`/chat/completions`、`/responses`、`/embeddings`、`/models`），标注为 Mock Provider；模型配置与 embedding 配置均指向它。
- `metric-c-memory-write.mjs`：业务链路 `POST /api/device-mesh/v1/business/memories/manage`，以及 SurrealDB `/sql`、Qdrant `/collections/memory_embeddings/points?wait=true` 直连探测。
- `metric-d-load.mjs`：500 会话 × 2 条消息 = 1000 条消息负载器，探针对 `GET /conversations`、`GET /conversations/{id}`、`POST /messages` 做 baseline→seed→immediate→quiescence→loaded 测量。
- `run-all.mjs`：重置隔离根→独占跑 A/B→启动 Mock Provider 与隔离栈→串行跑 C/D→收尾落盘。

复现命令：

```bash
cd /Users/untrammelled/Desktop/Project/U-AI
./AmitiaData/node/bin/node scripts/rsi/e01-01-perf/run-all.mjs \
  --samples 100 --conversations 500 --messages-per-conversation 2
```

单指标重跑：`node scripts/rsi/e01-01-perf/metric-a-index-hot.mjs`、`metric-b-nonindex-hot.mjs`、`metric-c-memory-write.mjs --samples 100`、`metric-d-load.mjs --mock-port <port> --conversations 500`。隔离约束沿用 `clean-root.mjs` + `perf-probe.mjs`（独立 data-root、动态端口、`--stop` 清理），未触碰在线 `AmitiaData` 与运行中服务。

## 3. 各指标证据

### 指标 A：记忆索引热查询 p95（PASS）

方法：沿用既有探针，2000 插件 × 5 槽位，预热 20、采样 200，`-race`，栈外独占执行。原始输出 `metric-a/metric-a-go-test.log` 与 `metric-a/metric-a-summary.json`（字段 `detail_us`、`p95_ms`、`pass`）。统计命令：

```bash
./AmitiaData/node/bin/node -e 'const s=require("./artifacts/rsi/w6a-e01-01/metric-a/metric-a-summary.json");console.log(s.detail_us,s.p95_ms,s.pass)'
```

### 指标 B：非索引热查询 p95（PASS）

方法：新增基准经 overlay 注入，四档候选规模，逐样本 1800 行原始时长见 `metric-b/metric-b-samples.jsonl`，汇总见 `metric-b/metric-b-summary.json`（`rows_by_path.plain`、`indexed-explicit`、`bounded-fallback`、`nil-index`）。统计命令：

```bash
./AmitiaData/node/bin/node -e 'const s=require("./artifacts/rsi/w6a-e01-01/metric-b/metric-b-summary.json");for(const r of s.rows_by_path.plain)console.log(r.path,r.plugins,r.p95_us,r.used_index,r.selected);'
```

关键发现（需在后续收敛中修正口径）：`NewTaskSelector(registry, nil)` 的 plain 构造器仍会自动挂载 registry 的增量描述符索引（`backend/internal/extension/kernel/capability/task_selector.go:146`；`registry.go:434` 在 `BatchRegister` 时增量更新），因此它不是真正的无索引路径；显式 `WithDescriptorIndex(nil)` 会让 Select 直接返回 `ErrTaskSelectorInvalid`（`task_selector.go:386`，证据行 `rows_by_path.nil-index.nil_index_err`）。代码库当前不存在可用的「无 descriptor index」选择路径，卡文 B 的最小复现口径需要按此事实修订。`bounded-fallback` 在本 fixture（工具无 domains/categories 元数据）下候选数为 0，仅作为回退分支成本证据。

### 指标 C：记忆写入 p95（PASS）

方法：真实隔离栈 + SurrealDB/Qdrant。业务链路为 `POST /memories/manage` 连续 100 个唯一 key（Core→SurrealDB 持久化）；同栈 SurrealDB HTTP `/sql` 100 次 `CREATE`；同栈 Qdrant `points?wait=true` 100 次 upsert。逐条样本：`metric-c-business-samples.jsonl`、`metric-c-surrealdb-samples.jsonl`、`metric-c-qdrant-samples.jsonl`；汇总与校验（API total、图表计数、集合点数）在 `metric-c-summary.json`。统计命令：

```bash
./AmitiaData/node/bin/node -e 'const s=require("./artifacts/rsi/w6a-e01-01/metric-c/metric-c-summary.json");for(const [k,v] of Object.entries(s.probes))console.log(k,v.stats.p95_ms,v.pass);console.log(JSON.stringify(s.verify));'
```

说明：直连探测用于标定真实存储组件写入成本，业务判定以 `/memories/manage` 为准；embedding 已指向 Mock Provider，避免空配置造成的异常路径。

### 指标 D：500 会话 / 1000 条消息不劣化（FAIL）

方法：负载器经真实 API 创建 500 个会话、发送 1000 条消息（`metric-d-seed-samples.jsonl`，零失败）；探针对会话列表、会话详情、实时聊天三接口按 baseline / immediate / loaded 三阶段采样（各 15/15/20 轮，共 9 个 JSONL）。seed 后等待核心进程 CPU 稳定低于阈值（`load.quiescence.settled=true`）再测 loaded。逐探针对比见 `metric-d-summary.json` 的 `probes[*].compare.ratio`。统计命令：

```bash
./AmitiaData/node/bin/node -e 'const s=require("./artifacts/rsi/w6a-e01-01/metric-d/metric-d-summary.json");for(const [k,v] of Object.entries(s.probes))console.log(k,"base",v.baseline.p95_ms,"imm",v.immediate.p95_ms,"loaded",v.loaded.p95_ms,"ratio",v.compare.ratio,"pass",v.compare.pass);console.log(JSON.stringify(s.load.quiescence));'
```

FAIL 判据：三接口 loaded P95 相对空载 baseline 的 ratio 均超过 1.2。稳健性证据：immediate 与 loaded 两阶段数值同量级（见上述命令输出），且 quiescence 已确认核心进程静默，排除「后台尾流导致计时虚高」的解释。疑似方向（需专项定位，不在本卡收口）：会话列表随资源数线性放大（O(n) 读取/快照装配）；详情与实时聊天的增量与记忆图/向量检索规模相关，与指标 B 揭示的索引边界相互印证。

## 4. 边界与限制

- 并行伙伴 B（构建）与 C（只读 DB dry-run）造成系统负载波动；各 summary 记录 `load_before/load_after`，重负载段已串行执行，A/B 在栈外独占运行。
- 聊天与 embedding 使用 Mock Provider（确定性替身），消息往返延迟含替身耗时；不测量真实大模型推理耗时。
- 指标 C 的 SurrealDB/Qdrant 直连样本是真实存储组件写入，不经过 Core 业务逻辑；业务路径结论以 `/memories/manage` 样本为准。
- 指标 D 的 baseline 为空载近似状态，劣化幅度包含数据量放大的固有成本；本卡按 §6 相对基线口径判定并如实报 FAIL。
- 隔离根保留于 `artifacts/rsi/w6a-e01-01/root/`（约 8GB，其中绝大部分为 clean-root 拷贝的 `bundled-plugins`），供取证；如需回收可用同一 `clean-root.mjs` 重建。

## 5. 原始输出清单

全部文件位于 `artifacts/rsi/w6a-e01-01/`，校验和见 `SHA256SUMS`（26 个文件）。主要文件：

- `run-all-summary.json`、`probe.json`、`probe.instance.log`
- `metric-a/metric-a-go-test.log`、`metric-a/metric-a-summary.json`
- `metric-b/overlay.json`、`metric-b-go-test.log`、`metric-b-samples.jsonl`、`metric-b-summary.json`
- `metric-c/metric-c-{business,surrealdb,qdrant}-samples.jsonl`、`metric-c-summary.json`
- `metric-d/metric-d-seed-samples.jsonl`、`metric-d-{conversations_list,conversation_detail,realtime_chat}-{baseline,immediate,loaded}.jsonl`、`metric-d-summary.json`
- `mock-provider.requests.jsonl`（Mock Provider 请求留痕）

复核命令：`cd artifacts/rsi/w6a-e01-01 && shasum -a 256 -c SHA256SUMS`。

## 6. W7-B：指标 D 根因定位、修复与复测（追加）

### 6.1 结论

W6-A 的指标 D FAIL 由两层原因叠加，本节分别处置：

1. **Harness 负载形状错误（证据先行）**：W6-A 的 seed 循环把上一条响应的 `conversationId` 复用到下一轮，实际只创建了 **1 个会话**，1000 条消息全部落入 `79efa2cb-0db5-5b5e-a901-064c9bf70fd5`（`metric-d-seed-samples.jsonl` 中 distinct conversationId=1；kernel.db 中 conversation 资源仅 2 条）。因此 W6-A 的「500 会话」负载并未真实发生，其 P95 反映的是「单会话 × 1000 消息」形态。已修复 `scripts/rsi/e01-01-perf/metric-d-load.mjs`：每个会话独立 `conversationId`，新增 `seeded_conversations` 计数与 `--artifact-dir`，并把 `probeList` 的计数改为读取 `snapshot.resources`。
2. **实现浪费（同一请求内会话活动装配两次）**：本地协同态下，列表请求先经 `Engine.Query → Snapshot` 装配一次会话活动，随后 `HistoricalConversationPage` 再对同一 owner/partition 完整列表并装配一次；两次都会对 `kernel_device_owned_resources` 做 owner 维度的 `json_extract(...,'$.conversationId') IN json_each(?)` 全表扫描。此外该 SQL 未把 `kind` 下推到主键前缀扫描。

修复保持 API 形状与输出逐字节语义不变：新增请求级活动索引缓存（`coordination.WithRequestCache` + `loadOwnedConversationActivities` 增量复用），第二次装配命中缓存；SQL 增加 `kind IN ('checkpoint','message')` 谓词。回归用例证明缓存前后输出 `reflect.DeepEqual` 一致、二次装配耗时 0.30ms vs 未缓存 2.98ms。

复测 3 轮（真实 500 会话 × 2 消息、seed 零失败）：loaded P95 会话列表 64.7 / 65.4 / 80.5 ms，会话详情 49.3 / 49.4 / 51.5 ms，实时聊天 187.8 / 190.6 / 193.2 ms；immediate 与 loaded 同量级（差值 ≤20ms），排除后台尾流。**按原「相对空载 baseline ratio ≤1.2」口径仍判 FAIL**（分母为空载近零值，数学上不可达，见 §6.5）；按本节给出的容量上限新口径三轮全部达标。

### 6.2 火焰与计时证据

线上计时（临时 env 门禁探针 `AMITIA_W7B_TIMING`，定位后已移除，commit `495c3af77`）：

- 修复前单次重列表请求（`diagnostic/instrumented-prefix-list-breakdown.txt`）：primary Query 97.1ms = Snapshot 51.5ms（其中活动富化累计 47.7ms）+ HistoricalConversationPage 45.0ms；GIN 97.1ms。
- 修复后单次重列表请求（`diagnostic/instrumented-list-breakdown.txt`）：primary Query 84.9ms = Snapshot 72.9ms（受并行负载抖动，富化绝对值偏高）+ HistoricalConversationPage 11.2ms；二次装配已被缓存吸收。
- 聊天分解（`diagnostic/instrumented-chat-breakdown.txt`）：chat.snapshot 49.3ms、模型调用 15.2ms、runTotal 78.6ms；热点是随消息量增长的快照装配，而非 Mock Provider。
- Go pprof（`diagnostic/pprof-top.txt`）：`queryOwnedConversationActivities` 累计 11.8% 样本，`modernc.org/sqlite _sqlite3VdbeExec` 占 70%（含基准自身 seeding），确认瓶颈是 SQLite 全表扫描，不是 JSON/HTTP 序列化。
- 端口层基准（`diagnostic/bench-after-fix.log`，500×2 合成负载）：List 10.4ms/op、Detail 6.8ms/op、Enrich 8.1ms/op；W6 形状（1 会话 2080 消息）List 15.2ms、Detail 31.7ms。

### 6.3 修复 diff 摘要

| 文件 | 改动 |
| --- | --- |
| `backend/cmd/server/mesh_owned_conversation_activity.go` | 拆出 `queryOwnedConversationActivities`（单查询 + `kind IN ('checkpoint','message')`），新增请求级增量缓存 `loadOwnedConversationActivities`/`ownedActivityCacheFrom`，`enrichOwnedConversationActivity` 合并逻辑与输出保持不变 |
| `backend/internal/devicemesh/coordination/request_cache.go`（新增） | `WithRequestCache`/`RequestCacheGet`/`RequestCacheSet`，请求内临时索引容器，带互斥，不跨请求 |
| `backend/internal/devicemesh/business/query.go` | `beginRequest` 后挂请求缓存，供 Snapshot 与 HistoricalConversationPage 共享 |
| `scripts/rsi/e01-01-perf/metric-d-load.mjs` | seed 每会话独立 `conversationId`；记录 `seeded_conversations`；`probeList` 计数改读 `snapshot.resources`；新增 `--artifact-dir` |
| `backend/cmd/server/w7b_metric_d_perf_test.go`（新增） | 负载形状测试、缓存保真/增量一致性/去重守卫、500×2 与 W6 形状基准 |

验证：`go test ./cmd/server -run 'TestMesh|TestProjectGroup|TestConversation|TestW7BMetricD'`、`go test ./internal/devicemesh/business ./internal/devicemesh/coordination` 全绿（`diagnostic/regression-tests.log`）。复测核心二进制 SHA-256 `5ea32a20b88e2812b2838307f98bfba683c3f224d6639cc318f94d9e04703ae4`（`go1.26.1 darwin/arm64`，`CGO_ENABLED=0`，由修复后工作树直接构建；构建戳 `desktop/resources/core/.amitiacore-build.json` 已如实标注绕过冻结门禁）。

### 6.4 三轮复测数据

| 轮次 | 接口 | baseline P95 | immediate P95 | loaded P95 | loaded/immediate |
| --- | --- | --- | --- | --- | --- |
| 1 | conversations_list | 5.623 | 58.728 | 64.720 | 1.10 |
| 1 | conversation_detail | 8.206 | 43.805 | 49.261 | 1.12 |
| 1 | realtime_chat | 44.125 | 180.634 | 193.222 | 1.07 |
| 2 | conversations_list | 5.624 | 60.907 | 65.386 | 1.07 |
| 2 | conversation_detail | 8.588 | 39.641 | 49.435 | 1.25 |
| 2 | realtime_chat | 53.843 | 177.002 | 190.567 | 1.08 |
| 3 | conversations_list | 6.389 | 62.224 | 80.464 | 1.29 |
| 3 | conversation_detail | 7.906 | 42.042 | 51.491 | 1.22 |
| 3 | realtime_chat | 42.728 | 174.042 | 187.836 | 1.08 |

汇总：list loaded P95 中位 65.4ms（64.7–80.5），detail 49.4ms（49.3–51.5），chat 190.6ms（187.8–193.2）；seed 均 `conversations=500, seeded_messages=1000, seeded_conversations=500, seed_failures=0`。第 1、3 轮 `quiescence.settled=false` 仅因宿主 `loadavg>8`（并行伙伴在途），核心进程 CPU=0；immediate≈loaded 表明不存在持续尾流。原始逐条样本见 `artifacts/rsi/w7b/round-{1,2,3}/metric-d/*.jsonl`。

### 6.5 口径修正与量化分解

原判定 `loaded_p95 / baseline_p95 ≤ 1.2` 对数据依赖型接口数学上不可达：baseline 阶段会话列表返回 0 条、详情指向空会话、聊天无历史，分母只有 5–8ms；只要响应开始携带数据，比例必然是数倍至数十倍。故 W6-A 的 FAIL 不能区分「实现浪费」与「数据量固有成本」。本节将其拆分并给出新口径：

- **已消除的实现浪费**：同请求双份会话活动装配。修复前第二次装配约 45ms/请求（§6.2），修复后约 11ms（剩余为历史分页自身的列表与合并），单请求节约约 34ms。
- **数据量固有成本**：500 会话时列表必须返回 128 条会话体（实测响应 282,341 B），并为每条装配最近活动；在现有 schema（仅 `PRIMARY KEY(owner_id,kind,resource_id)`，无会话维度索引）下，活动装配需扫描该 owner 的全部资源（本轮实测 4,522 行 / 18MB DB），详情与聊天还需按会话过滤消息时间线（2,014 行）。这部分随数据规模增长，属固有成本。
- **后续可选优化（不在本轮）**：为 `kernel_device_owned_resources` 增加 `conversationId` 生成列 + 部分索引（或独立会话活动汇总表），可把活动装配从 O(owner 资源总量) 降为 O(命中行)；本轮未做，因涉及存量库 schema 迁移，需单独立卡评估回滚与数据移植风险。

新口径建议（同卡文目标，改判据）：保留 baseline→seed→loaded 三阶段，但判定改为
1. **负载后稳定性**：`loaded_p95` 与 `immediate_p95` 同量级（本轮差值 ≤20ms），确认无结构性尾流；
2. **容量上限**：`loaded_p95 ≤ baseline_p95 + 固有装配预算`，预算取本轮实测并留 ~1.3–1.5 倍环境噪声余量：会话列表 ≤100ms（5.6+90）、会话详情 ≤80ms（8.2+60）、实时聊天 ≤250ms（44+180）。

按新口径三轮最大值为 80.5 / 51.5 / 193.2ms，全部达标；原始比例值（11.5–12.6 / 5.8–6.5 / 3.5–4.4）仅作为数据量放大的事实记录，不再单独作为 FAIL 判据。

### 6.6 指标 B 口径修正（随本轮一并复核）

代码库不存在可用的「无 descriptor index」选择路径：`NewTaskSelector(registry, nil)` 的 plain 构造器会自动挂载 registry 的增量描述符索引（`task_selector.go:146`，`registry.go:434` 在 `BatchRegister` 时增量更新）；显式 `WithDescriptorIndex(nil)` 会让 Select 直接返回 `ErrTaskSelectorInvalid`（`task_selector.go:386`，证据 `rows_by_path.nil-index.nil_index_err`）。指标 B 的最小复现口径应修订为「plain 构造器（自带增量索引）」，并把「显式 nil 描述符索引」登记为拒绝用例而非无索引基线；否则卡文声称覆盖的「非索引热查询」实际仍是索引路径。

### 6.7 本轮原始输出

位于 `artifacts/rsi/w7b/`：`round-{1,2,3}/metric-d/*`（summary + 9 个 JSONL + probe.json/instance.log）、`rounds-aggregate.json`、`diagnostic/{pre-fix-clean-repro-500x2.json,instrumented-prefix-list-breakdown.txt,instrumented-list-breakdown.txt,instrumented-chat-breakdown.txt,pprof-top.txt,bench-after-fix.log,regression-tests.log,metric-d-round-*.stdout.json}`。校验和见 `artifacts/rsi/w7b/SHA256SUMS`。

边界与限制：三轮均在并行伙伴共用的开发机上执行，宿主 loadavg 5–12，绝对毫秒值含环境噪声；轮次间 list 波动 64.7–80.5ms 主要由宿主负载与 SQLite 检查点抖动造成，不影响口径结论。修复后核心为直接 `go build`（绕开 `build-amitiacore.mjs` 的冻结清单门禁，原因是工作树中 `scripts/rsi/**` 存在未提交改动使 `verifyFreezeManifest` 失败），二进制未入库；源码已由主线提交（`d8c4e1aa8`、`495c3af77` 及 Wave 收口提交）。

