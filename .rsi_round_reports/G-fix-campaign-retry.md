# G 战线报告：campaign 暂停信号收口与 retry 动作

日期：2026-12-06
范围：严格限定 `backend/cmd/server/**`。
约束遵守：未执行任何 git commit/push/pull/reset/checkout；共享台账未修改，阅读副本为 `/Users/untrammelled/Desktop/Project/U-AI/.rsi_doc_tmp.md`；错误原样完整透传；只做定向测试，未运行 `go build ./...`。

## 一、结论

问题一（真实回归，已修复）：`StepCampaign` 原本先判定 `campaignSteppable(rec)`，再加载 owning goal 并检查其状态。新状态机下 research 不可用会把 campaign 置为 `unknown`，于是 `StepCampaign` 在 `status_unknown` 处提前 defer，把用户已 paused 这一信号完全掩盖。现已将 owning-goal 状态闸整体前置到 `campaignSteppable` 之前（仍保留在 `auto_evolve_disabled` 与 `foreground_priority_yield` 两个全局闸之后），使得 `goal_status_paused` / `goal_status_cancelled` 不再被 `status_unknown` 覆盖。Attempt / Lease / CAS 语义未改动，未删除或跳过任何既有断言；`rsi_p01_p02_integration_test.go:245` 指定用例真实通过。

问题二（P09-03 收尾，已实现）：`ControlCampaign` 新增 `retry` 动作。语义为：`failed` 与 `unknown` 可重试，置回 `queued` 并重置 `attempt=0`、`consecutive_failures=0`、`lease_id=""`、`lease_owner=""`、`last_error=""`，保留 `phase` / `checkpoint_json` / `last_candidate_id` / `last_cycle_id`，按原有 CAS 惯例 `revision+1`；`queued` 视为幂等成功，直接返回当前记录且不写库、不递增 revision；其余状态一律拒绝并原样返回 `rsi campaign: cannot retry status <status>`。`/api/rsi/campaigns/control` 原样透传 action，路由无需改动。

## 二、变更文件清单（绝对路径）

- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_campaign_runner.go`
  - `StepCampaign`：把 owning goal 的加载与非 `proposed` 状态 defer（`goal_status_<goal.Status>`）移到 `!campaignSteppable(rec)` 之前；仅当 `rec.GoalID` 非空时查询，避免历史空 goal 记录直接报 `record not found`。顺序变为：runner/ctx/space 校验 → `auto_evolve_disabled` → `foreground_priority_yield` → owning goal 状态闸 → `campaignSteppable` → executor 可用性 → 预算/CAS/lease → 各阶段执行。
  - `ControlCampaign`：新增 `case "retry"`，引入 `retryResetCounters` 标志；对 `queued` 幂等返回，对 `failed` / `unknown` 走重试重置，其他状态返回原始拒绝错误；更新 DB 后同步内存态字段（status/revision/updated_at，重试时另同步 attempt/consecutive_failures/lease_id/lease_owner/last_error）。
- `/Users/untrammelled/Desktop/Project/U-AI/backend/cmd/server/rsi_campaign_retry_test.go`（新增）
  - `TestRSICampaignRetryResetsFailedAndUnknownCampaigns`：`failed` 与 `unknown` 两个子用例，断言重试后 `status=queued`、`attempt=0`、`consecutive_failures=0`、`lease_id/lease_owner/last_error` 清空、`phase` 保留，并回读数据库确认持久化与 `revision` 一致。
  - `TestRSICampaignRetryQueuedIsIdempotent`：连续两次对 `queued` 重试，断言第二次不写库（`revision` / `updated_at` 均不变）。
  - `TestRSICampaignRetryRejectsNonRetryableStatuses`：`running` / `waiting_approval` / `completed` / `cancelled` / `applied_unverified` / `paused` 六个子用例，断言错误原文包含 `rsi campaign: cannot retry status <status>`，且记录状态与 revision 均未被改动。
  - `TestRSICampaignRetryControlEndpointContract`：经 `POST /api/rsi/campaigns/control` 验证 200 响应体 `campaign.status=queued`、计数归零、`leaseId` 缺省/为空；二次调用 revision 不变；`running` 时 422 且 `error` 为原文 `rsi campaign: cannot retry status running`。

## 三、语义说明

### 3.1 为什么 goal 状态闸必须前置

goal 记录回答的是“这个进化目标现在是否允许被执行”，campaign 记录回答的是“这次执行走到哪一步、结果如何”。`ListQueuedCampaigns` 早已用 `EXISTS (... rsi_evolution_goals.status = 'proposed')` 过滤可调度任务，`EnqueueGoal` 也拒绝非 `proposed` 目标，说明目标状态本来就是执行权威闸；`StepCampaign` 里的这条检查只是同一权威闸的单任务入口版本。前置之后：

- 目标 `paused` / `cancelled`（abandoned）时，无论 campaign 是 `queued`、`unknown`、`failed` 还是别的状态，都明确 defer 为 `goal_status_<goal.Status>`，暂停/取消意图不会被执行结果掩盖。
- 目标仍为 `proposed` 时，`status_unknown` / `status_failed` / `status_waiting_approval` 等 campaign 自身状态仍按原样 defer（例如 `rsi_campaign_reconcile_test.go:93` 依旧得到 `status_failed`），既有断言语义未被削弱。
- `auto_evolve_disabled` 与 `foreground_priority_yield` 保持最前：它们是平台级 kill-switch / 前台让路，与目标、campaign 状态无关，且既有测试要求其优先级。

### 3.2 retry 状态机映射

| 当前 status | retry 行为 | 说明 |
| --- | --- | --- |
| `failed` | 置 `queued`，重置计数与 lease，`revision+1` | 终态失败（如晋升绑定被拒、预算耗尽）由人工显式重试 |
| `unknown` | 置 `queued`，重置计数与 lease，`revision+1` | 人工显式重试当前阶段；不是自动重试 |
| `queued` | 幂等返回，不写库、不增 revision | 重复点击无害 |
| `running` | 拒绝 | 有活跃 lease，需先 pause/cancel |
| `waiting_approval` | 拒绝 | 必须走审批决定或 cancel |
| `applied_unverified` | 拒绝 | 已有待验证副作用，应继续 verify / 对账 |
| `paused` | 拒绝 | 专用动作为 `resume` |
| `completed` / `cancelled` | 拒绝 | 终态 |

保留 `phase` / `checkpoint_json` / `last_candidate_id` / `last_cycle_id` 的理由：retry 的语义是“从中断阶段继续”，而不是抹掉证据重开；`StepCampaign` 会按既有阶段分支继续执行。重置 `attempt` 的理由：`failed` 可能来自 `Attempt >= MaxAttempts` 的预算耗尽，若不归零则重试后下一步会立即再次失败，retry 等于无效。

## 四、命令与真实输出

命令 1（问题一指定回归命令）：

```
cd backend && go test ./cmd/server -run '^(TestRSIEvolutionScheduler|TestRSIP01ChatGoalCreationAndDeduplication)$' -count=1
ok  	github.com/u-ai/backend/cmd/server	1.374s
```

命令 2（RSI 全量定向套件）：

```
cd backend && go test ./cmd/server -run '^TestRSI' -count=1
ok  	github.com/u-ai/backend/cmd/server	8.465s
```

命令 3（retry 新增测试，verbose 摘要）：

```
cd backend && go test ./cmd/server -run '^TestRSICampaignRetry' -count=1 -v
--- PASS: TestRSICampaignRetryResetsFailedAndUnknownCampaigns (0.09s)
    .../failed (PASS)
    .../unknown (PASS)
--- PASS: TestRSICampaignRetryQueuedIsIdempotent (0.08s)
--- PASS: TestRSICampaignRetryRejectsNonRetryableStatuses (0.09s)
    .../running、/waiting_approval、/completed、/cancelled、/applied_unverified、/paused (全部 PASS)
--- PASS: TestRSICampaignRetryControlEndpointContract (0.09s)
PASS
ok  	github.com/u-ai/backend/cmd/server	2.018s
```

`git diff --check` 对两个文件返回 0。原始日志：`/Users/untrammelled/Desktop/Project/U-AI/.rsi_round_reports/logs/g-fix-problem1.log`、`g-fix-testrsi-full.log`、`g-fix-retry-v.log`。

## 五、retry 接口契约（供 D 战线前端接线）

接入点复用现有路由，无需新增 endpoint：`POST /api/rsi/campaigns/control`，认证空间取 actor（请求体不传 spaceId）。

请求字段：

```json
{"campaignId": "cmp-xxxxxxxx-xxxx", "action": "retry"}
```

成功响应（HTTP 200）：`{"campaign": { ...RSICampaignRecord JSON... }}`。retry 后的关键字段：`status = "queued"`、`attempt = 0`、`consecutiveFailures = 0`、`leaseId` 与 `leaseOwner` 因 `omitempty` 缺省或为空串、`lastError` 因 `omitempty` 缺省、`revision = 原值 + 1`、`phase` / `checkpointJson` / `lastCandidateId` / `lastCycleId` / `maxAttempts` 保持不变。对已是 `queued` 的 campaign 重复提交同样返回 200，且 `revision` / `updatedAt` 不变。

错误响应（HTTP 422，`{"error": "<原文>"}`，不做包装改写）：

- 非法状态：`rsi campaign: cannot retry status running`（将 `running` 替换为 `waiting_approval` / `completed` / `cancelled` / `applied_unverified` / `paused`）。
- 未知动作：`rsi campaign: unsupported control action "<action>"`。
- CAS 冲突：`rsi campaign: control cas conflict`。
- 存储失败：`rsi campaign: control cas failed: <原始 cause>`。
- 跨空间或不存在：`record not found`（gorm 原文）。

前端展示建议：仅在 `failed` 与 `unknown` 两个状态下提供“重试”按钮；`queued` 下点击应静默成功（幂等），`running` / `waiting_approval` / `applied_unverified` / `paused` / `completed` / `cancelled` 应禁用并提示对应处置动作（pause/resume/cancel/审批）。列表数据沿用既有 `GET /api/rsi/campaigns`。

## 六、建议追加到主台账的条目文本

```text
工作卡：P09-03 / P05-08（campaign 重试收尾）
状态：后端已验收；前端接线待 D 战线（本轮按边界未改 front）
本步内容：修复 StepCampaign 中 owning goal 暂停/取消信号被 campaign status_unknown 掩盖的真实回归：把目标状态闸前置到 campaignSteppable 之前（仍位于 auto_evolve_disabled / foreground_priority_yield 之后），DeferCode 恢复为 goal_status_paused / goal_status_cancelled，Attempt / Lease / CAS 语义不变。ControlCampaign 新增 retry 动作：failed / unknown 可重试，置回 queued 并重置 attempt / consecutive_failures / lease_id / lease_owner / last_error，保留 phase / checkpoint / 候选证据并按 CAS 递增 revision；queued 幂等返回不写库；running / waiting_approval / completed / cancelled / applied_unverified / paused 拒绝并原样返回 rsi campaign: cannot retry status <status>。/api/rsi/campaigns/control 透传 action，路由无需改动。
验证：`go test ./cmd/server -run '^(TestRSIEvolutionScheduler|TestRSIP01ChatGoalCreationAndDeduplication)$' -count=1` ok（1.374s）；`go test ./cmd/server -run '^TestRSI' -count=1` ok（8.465s）；新增 4 个 retry 测试（含端点契约与幂等/非法态拒绝）-v 12/12 PASS；git diff --check 通过。证据日志 .rsi_round_reports/logs/g-fix-problem1.log、g-fix-testrsi-full.log、g-fix-retry-v.log。
接入：POST /api/rsi/campaigns/control {campaignId, action:"retry"}；200 返回 requeued campaign（attempt=0、consecutiveFailures=0、leaseId 空、revision+1、phase/checkpoint 保留）；非法状态 422 原文 rsi campaign: cannot retry status <status>；queued 重复调用幂等。前端 RsiControlPanel.vue 可在 failed / unknown 状态展示“重试”并消费同一接口。
限制：retry 未读取 owning goal 状态——goal 已 paused/cancelled 时 campaign 会被置 queued，但下一次 StepCampaign 会立即 defer 为 goal_status_*；unknown 属人工显式重试（非自动重试），UI 应提示将重新执行当前阶段；未清理 lease_expires_at（queued 下无副作用）；未跑 go build ./...；front 接线不在本轮。
```

## 七、未解决 / 阻塞

- 前端接线未做（本轮边界明确排除 `front/`）。D 战线需按第五节契约把 failed / unknown 状态的“重试”入口接到 `POST /api/rsi/campaigns/control`。
- `retry` 不校验 owning goal 状态，是有意的分层（campaign 控制不越权读目标存储），但 UI 层需要提示用户目标暂停时重试不会真正推进。
- `unknown` 的人工重试存在潜在副作用语义风险：账本原则是 unknown 不自动重试；本实现仅允许用户显式触发，并保留 phase/checkpoint 从当前阶段继续。建议前端文案明确“重新执行当前阶段”，不要暗示“从零重跑”。
- `lease_expires_at` 未随 retry 清空（只清 `lease_id` / `lease_owner`）。该列仅在 `status=running` 时被 `RecoverExpiredLeases` 与 `finishStep` 使用，queued 状态下无副作用；如需彻底清理可在后续统一处理。
- 按约束未执行 `go build ./...`，仅运行定向测试；未做任何 git 写操作。
