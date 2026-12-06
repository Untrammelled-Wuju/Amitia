# C 战线报告：Node 宿主清理与错误路径传播

日期：2026-12-05
范围：`backend/internal/extension/kernel/javascript_main/**`、`update/**`、kernel 内 generation/恢复/promote 相关文件（candidate_store.go 等）。未越界修改 `candidate_runner.go`、`cmd/server/**`、`evaluation/**`、`interaction/**`、`front/**`、`mobile_app/**`。

## 一、结论摘要

1. javascript_main 清理路径重复 close：工作树中已存在该修复（未提交，host.go `cleanupProcess` 以 `done` 通道做幂等判断、关闭失败 `errors.Join` 进返回值、`Stop` 向调用方 join），本轮完成代码复核并补齐缺失的「正常关闭」三态测试。三个状态均有真实命中断言：正常关闭且仅关一次、进程已退出不重关、close 失败时 `errors.Is` 还原原始 cause。
2. update/**：上一轮已把 generation 持久化/Prepare 错误改为传播；本轮全量复查未发现残留「仅记录不传播」分支（`original-error`、`amitialog`、非测试 `_ =` 均为零命中）。
3. 孤儿候选恢复分支：上一轮已把 `RecoverOrphanCandidates`/`recoverOrphanCandidate`/`DiscardCandidate` 改为传播；本轮确认无残留。
4. 晋升（promotion）路径：本轮主战场。`PromoteCandidate` 原 12 处 `[original-error]`/`[candidate-manager] failed` 只记日志分支全部改造：提交前失败中止回滚并返回 joined 原始错误链；提交后失败不回滚已生效代次、但把每个失败 join 进返回值使上层可感知。新增 4 个辅助函数集中承载回滚/快照清理语义。
5. 定向测试全绿：kernel 包 `ok 96.843s`、update 包 `ok 0.992s`、javascript_main 包 `ok 1.036s`；两个新增故障注入测试 verbose 命中 PASS。

## 二、变更文件清单（绝对路径）

| 文件 | 性质 |
| --- | --- |
| `/Users/untrammelled/Desktop/Project/U-AI/backend/internal/extension/kernel/candidate_store.go` | 生产：晋升路径错误传播 + 4 个辅助函数 + markRequiresRecovery/markFailed/restore/capture/LoadFromStore 签名与返回值 |
| `/Users/untrammelled/Desktop/Project/U-AI/backend/internal/extension/kernel/candidate_promote_error_propagation_test.go` | 新增测试（故障注入） |
| `/Users/untrammelled/Desktop/Project/U-AI/backend/internal/extension/kernel/candidate_promote_same_id_test.go` | 适配 captureStableSnapshot 双返回值（两处） |
| `/Users/untrammelled/Desktop/Project/U-AI/backend/internal/extension/kernel/javascript_main/host_test.go` | 新增正常关闭三态测试 |

说明：`javascript_main/host.go` 的生产修复（done 幂等、错误上抛）在本轮开始前已存在于未提交工作树，本轮未再改动，仅复核与补测；因此报告把它列为「已具备、本轮验证」。

## 三、逐处错误传播改动说明（candidate_store.go）

以下均发生在 `PromoteCandidate`（及其新增辅助），语义分两类：**提交前失败 → 中止回滚 + 返回 joined 原始错误链**；**提交后失败 → 不回滚已生效事实 + join 进返回值**。

| # | 位置 | 原行为 | 现行为 | 原因 |
| --- | --- | --- | --- | --- |
| 1 | `repo.UpdateStatus(Promoting)` / `repo.UpdatePromoteStarted` | 各自 `log.Printf("[original-error]")` 后继续 | 收集进 `beginErrs`，`errors.Join` 后直接返回 | 任何前置耐久化失败都使后续回滚语义不可靠；尚未产生副作用，中止并让上层感知 |
| 2 | `captureStableSnapshot` | 完全忽略 `GetInstallation`/`ListContributions` 错误（连日志都没有） | 签名改为 `(*StableSnapshot, error)`，查询失败即 `fmt.Errorf("...: %w", err)` 返回；`PromoteCandidate` 捕获后中止 | 无稳定快照则失败时无法恢复生产，属于必须暴露的错误 |
| 3 | `snapshotRepo.SaveSnapshot` | `log.Printf("[candidate-manager] failed ...")` 后继续 | 包装 `%w` 直接返回 | 快照是崩溃恢复的唯一依据，缺失即风险 |
| 4 | `PromoteCandidateContributions` 失败 | 恢复失败仅记日志；`markFailed`、删快照仅记日志 | 新 `abortPromotionAfterInstallFailure`：恢复失败/标记恢复失败/markFailed 失败/删快照失败全部 `%w` 打包 join，cause 保持首位 | 补偿动作自身的失败不得被吞；调用方 Alfred 可逐层 `errors.Is/As` |
| 5 | `repo.Save(record)`（schedule IDs 持久化） | `log.Printf("[original-error]")` 后继续 CAS | 视为提交前失败，走 `abortPromotionBeforeActivation` | schedule IDs 未落库时一旦激活即成为不可回收孤儿 |
| 6 | `generationMgr.CASActive` 失败 | discard/restore/markFailed/删快照各自记日志 | 新 `abortPromotionBeforeActivation`：同一补偿序列的每个错误 join 进返回值，cause 首位 | 同上；原语义保留（仍回滚），仅把被吞掉的补偿错误并入链 |
| 7 | `RemoveCandidateNamespaceAfterCommit` 失败 | `log.Printf("[original-error]")` | 进入 `commitErrs`，最终 `errors.Join(commitErrs...)` 返回 | 已提交事实不可回滚，但命名空间残留必须让上层感知 |
| 8 | `repo.UpdatePromoteCommitted` / `repo.Delete` 失败 | 各自记日志 | 同上 join 返回 | 记录/清理未落库属持久化不一致，需要上层对账 |
| 9 | `snapshotRepo.DeleteSnapshotsByCandidate` 失败 | 记日志 | 抽成 `deleteCandidateSnapshots`，返回 `%w` 包装错误，按需 join | 清理失败不再静默 |
| 10 | `restoreStableFromSnapshot` 读快照失败 | `log.Printf` 后把 nil 当「无快照」继续 | 返回 `fmt.Errorf("load persisted snapshot for %s: %w", err)` | 把读失败伪装成无快照会导致误判 |
| 11 | `markRequiresRecovery` | 容器/仓库缺失、`GetInstallation`/`PutInstallation` 失败全部静默或仅记日志 | 签名改返回 error；失败逐层 `%w` 包装，调用点 join | 「标记需恢复」本身是补偿动作，失败必须可感 |
| 12 | `markFailed` | `UpdateStatus(Failed)` 失败仅记日志 | 返回 `%w` 错误，由 abort 辅助 join | 同上 |
| 13 | `LoadFromStore` 注册贡献失败 | `log.Printf("[original-error]")` 且记录仍入 map | 返回 `fmt.Errorf("register persisted candidate %s: %w", err)`；map 插入移到注册成功之后 | 半注册状态不得静默留存 |

明确不改的场景（理由）：`runtime_supervisor.restartInstance` 的停止/观察者失败记录、lifecycle 启用/禁用/卸载 saga 的各补偿日志、contribution_installer 的 digest 警告——这些不在本战线边界内，且多为后台补偿/观测路径，留待对应战线评估。

## 四、命令与真实输出摘要

均使用本地工具链、按子包收窄，未执行 `go build ./...`，未动 git 写操作。

```
$ cd backend && go test ./internal/extension/kernel/javascript_main/ -run 'TestPluginHost' -count=1
ok  github.com/u-ai/backend/internal/extension/kernel/javascript_main  1.034s
$ go test ./internal/extension/kernel/update/ -count=1
ok  github.com/u-ai/backend/internal/extension/kernel/update  0.992s
$ go test ./internal/extension/kernel/ -run 'TestSameID|TestCandidate|TestProductionCandidateRunner' -count=1   # 基线
ok  github.com/u-ai/backend/internal/extension/kernel  95.776s
$ go test ./internal/extension/kernel/ -run 'TestPromote|TestSameID|TestCandidate|TestOrphan' -count=1         # 改动后
ok  github.com/u-ai/backend/internal/extension/kernel  97.501s
```

新增故障注入测试 verbose 真实命中：

```
=== RUN   TestPromotePreFlightPersistenceFailurePropagatesChain
--- PASS: TestPromotePreFlightPersistenceFailurePropagatesChain (0.00s)
=== RUN   TestPromoteSnapshotCaptureFailurePropagatesSentinel
--- PASS: TestPromoteSnapshotCaptureFailurePropagatesSentinel (0.00s)
PASS
ok  github.com/u-ai/backend/internal/extension/kernel  97.268s
```

包级复跑：

```
$ go test ./internal/extension/kernel/ -count=1          → ok  96.843s
$ go test ./internal/extension/kernel/update/ -count=1   → ok  0.992s
$ go test ./internal/extension/kernel/javascript_main/ -count=1 → ok  1.036s
```

证据要点：T1 先关闭候选库连接，`PromoteCandidate` 返回值同时包含 `persist promote status`、`persist promote started`、`database is closed`（两条独立 %w 链均保留底层 driver 文案），且未产生 promoted 记录；T2 用注入 sentinel 的假 `ContributionRepository.ListContributions`，`errors.Is(err, sentinel)` 为真，错误文案含 `capture stable snapshot before promote` 与 `list contributions for stable snapshot`，活动代次未被切换。javascript_main 侧 `TestPluginHostCleanupClosesOpenStdinExactlyOnce` 断言 stdin 恰好关闭一次且重复清理幂等；既有两例分别覆盖进程已退出的幂等与 close 失败的 `errors.Is` 还原。

## 五、未解决 / 阻塞

1. 工具执行层在本轮后段出现整体超时（连 `echo` 都无法返回），疑与并行 agent 的高负载有关；恢复后已补做复核：`go test ./internal/extension/kernel/javascript_main/ -run 'TestPluginHostCleanup' -count=1 -v` 三例全 PASS（0.669s），`go test ./internal/extension/kernel/update/ -count=1` ok 0.674s。kernel 包改动后最后一次完整运行为 `ok 96.843s`，其后代码未再改动。
2. 边界外仍存在只记录不传播的路径，未处理（避免越界）：`runtime_supervisor/supervisor.go` 重启实例时 `runtime.Stop`/观察者错误仅记日志；`dev_mode/rebuild.go PromoteRevision` 为 void 且内部失败仅记日志；`lifecycle_ops.go` 启用/禁用/卸载多分支仅记日志；`contribution_installer.go` digest 不匹配仅告警。
3. 语义风险提示：提交后（CAS 已生效）的 join 错误会让 `HealthCheck` 形态的调用方看到非 nil 返回，而内存记录已是 `Promoted`。`DiscardCandidate` 拒绝回收 promoted 记录，不会造成破坏性回滚；但依赖「任一 error 即整体失败」语义的调用方需要按「已生效+待对账」解释该返回。已在报告中显式声明。

## 六、建议追加到主台账的条目文本（含状态行）

```markdown
### Node 宿主清理与错误路径传播（C 战线）

**P05-08 宿主 stdin 重复 close 修正与三态验证**：
- **进度**：已完成。工作树中 `javascript_main.cleanupProcess` 已以 `done` 通道实现幂等（进程退出后不再重关 stdin），close 失败经 `errors.Join` 返回并被 `Stop` join 给调用方；本轮补齐「正常关闭且仅关一次 / 已退出幂等 / close 失败传播」三态测试（新增 `TestPluginHostCleanupClosesOpenStdinExactlyOnce`）。
- **验证**：`go test ./internal/extension/kernel/javascript_main/ -count=1` ok 1.036s；`errors.Is(err, original)` 断言成立，重复清理不增加 close 次数。
- **限制**：无。

**P05-09 候选晋升路径错误传播**：
- **进度**：已完成。`candidate_store.PromoteCandidate` 原 12 处只记日志分支全部改造：前置耐久化/快照/安装失败中止回滚并返回 joined 原始错误链；提交后命名空间清理、状态落库、记录删除、快照删除失败不回滚已生效代次但 join 进返回值；新增 `abortPromotionBeforeActivation` / `abortPromotionAfterInstallFailure` / `restoreStableForPromotionFailure` / `deleteCandidateSnapshots`；`markRequiresRecovery`、`markFailed` 改为返回 error，`restoreStableFromSnapshot` 读快照失败与传播，`LoadFromStore` 注册失败由日志改为返回错误。
- **验证**：`go test ./internal/extension/kernel/ -count=1` ok 96.843s；新增 `TestPromotePreFlightPersistenceFailurePropagatesChain`、`TestPromoteSnapshotCaptureFailurePropagatesSentinel` 均 PASS，前者校验两条底层错误文案均在链上，后者 `errors.Is` 命中注入 sentinel。
- **限制**：提交后 join 错误时内存记录已 promoted；调用方需按「已生效+待对账」解释；`DiscardCandidate` 拒绝回收 promoted 记录故无破坏性回滚。

**P05-10 update/generation 与孤儿恢复分支交叉审计**：
- **进度**：已完成（含上一轮）。update/** 复查无残留 `original-error`/`amitialog`/非测试忽略错误；`RecoverOrphanCandidates`/`DiscardCandidate` 恢复分支无残留吞错。
- **验证**：`go test ./internal/extension/kernel/update/ -count=1` ok 0.992s。
- **限制**：边界外的 `runtime_supervisor` 重启停止错误、`dev_mode.PromoteRevision`、`lifecycle_ops` 补偿分支仍存在只记录不传播，待对应战线处理。

**P05-11 进程观察**：运行中 PID 39740（plugin-host，监听 127.0.0.1:55578）未终止，测试期间保持存活。
```

状态行汇总：P05-08 已完成；P05-09 已完成；P05-10 已完成；P05-11 观察项。
