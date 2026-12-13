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
